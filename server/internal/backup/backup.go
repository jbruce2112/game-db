// Package backup keeps dated copies of the library next to it, in
// DATA_DIR/backups. Each backup is one SQLite file. Cover pictures are shared
// between backups in backups/covers, named by their content, so a picture that
// doesn't change is stored once.
package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"game-db/internal/store"

	_ "modernc.org/sqlite"
)

const (
	dirName    = "backups"
	coversDir  = "covers"
	fileExt    = ".sqlite"
	tmpPrefix  = ".tmp-"
	nameLayout = "2006-01-02-150405" // UTC
	// beforeRestore marks what a restore replaced.
	beforeRestore = "before-restore-"

	// minFree is what a backup must leave free on the disk.
	minFree = 512 << 20
)

type Backup struct {
	Name string
	At   time.Time
	path string
}

func (b Backup) saved() bool { return strings.HasPrefix(b.Name, beforeRestore) }

// List returns the backups, newest first.
func List(dataDir string) ([]Backup, error) {
	dir := filepath.Join(dataDir, dirName)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), fileExt)
		if !ok {
			continue
		}
		at, err := time.Parse(nameLayout, strings.TrimPrefix(name, beforeRestore))
		if err != nil {
			continue // not one of ours
		}
		out = append(out, Backup{Name: name, At: at, path: filepath.Join(dir, e.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// Items counts what is in a backup, in all libraries.
func (b Backup) Items() (int, error) {
	db, err := openReadOnly(b.path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var n int
	err = db.QueryRow(`SELECT COUNT(*) FROM library_items WHERE deleted_at IS NULL`).Scan(&n)
	return n, err
}

// covers maps each cover file in a backup to the name it is stored under.
func (b Backup) covers() (map[string]string, error) {
	db, err := openReadOnly(b.path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT filename, stored FROM backup_covers`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var file, stored string
		if err := rows.Scan(&file, &stored); err != nil {
			return nil, err
		}
		out[file] = stored
	}
	return out, rows.Err()
}

// create backs up the library as it is at now. The server may be running.
func create(ctx context.Context, dataDir, prefix string, now time.Time) (Backup, error) {
	dir := filepath.Join(dataDir, dirName)
	pool := filepath.Join(dir, coversDir)
	if err := os.MkdirAll(pool, 0o755); err != nil {
		return Backup{}, err
	}
	live := filepath.Join(dataDir, store.DBName)
	info, err := os.Stat(live)
	if err != nil {
		return Backup{}, err
	}
	if err := checkSpace(dir, info.Size()); err != nil {
		return Backup{}, err
	}

	name := prefix + now.UTC().Format(nameLayout)
	for exists(filepath.Join(dir, name+fileExt)) { // never replace one made in the same second
		now = now.Add(time.Second)
		name = prefix + now.UTC().Format(nameLayout)
	}
	tmp := filepath.Join(dir, tmpPrefix+name)
	defer os.Remove(tmp)
	_ = os.Remove(tmp) // VACUUM INTO needs a new file
	if err := copyDB(ctx, live, tmp); err != nil {
		return Backup{}, fmt.Errorf("copy database: %w", err)
	}

	db, err := sql.Open("sqlite", dsn(tmp, "mode=rw&_pragma=secure_delete(1)"))
	if err != nil {
		return Backup{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := quickCheck(ctx, db); err != nil {
		return Backup{}, err
	}
	// Backups get copied to other places, and sign-ins don't belong there.
	if _, err := db.ExecContext(ctx, `DELETE FROM tokens`); err != nil {
		return Backup{}, err
	}
	if err := copyCovers(ctx, db, filepath.Join(dataDir, coversDir), pool); err != nil {
		return Backup{}, fmt.Errorf("copy covers: %w", err)
	}
	if err := db.Close(); err != nil {
		return Backup{}, err
	}
	b := Backup{Name: name, At: now, path: filepath.Join(dir, name+fileExt)}
	return b, moveSynced(tmp, b.path)
}

func copyDB(ctx context.Context, from, to string) error {
	db, err := sql.Open("sqlite", dsn(from, "mode=rw&_pragma=busy_timeout(5000)"))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, to)
	return err
}

// copyCovers stores the pictures that games in db use, and lists them in db.
func copyCovers(ctx context.Context, db *sql.DB, from, pool string) error {
	files, err := usedCovers(ctx, db)
	if err != nil {
		return err
	}
	var need int64
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(from, f))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !isStored(pool, storedName(data), len(data)) {
			need += int64(len(data))
		}
	}
	if err := checkSpace(pool, need); err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `CREATE TABLE backup_covers (filename TEXT PRIMARY KEY NOT NULL, stored TEXT NOT NULL)`); err != nil {
		return err
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(from, f))
		if errors.Is(err, os.ErrNotExist) {
			continue // cleared in the meantime; it downloads again after a restore
		}
		if err != nil {
			return err
		}
		stored := storedName(data)
		if !isStored(pool, stored, len(data)) {
			if err := writeFile(filepath.Join(pool, stored), data); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO backup_covers (filename, stored) VALUES (?, ?)`, f, stored); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func usedCovers(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT filename FROM covers WHERE id IN (
		SELECT cover_id FROM library_items WHERE deleted_at IS NULL AND cover_id IS NOT NULL
		UNION SELECT box_cover_id FROM library_items WHERE deleted_at IS NULL AND box_cover_id IS NOT NULL)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func storedName(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) + ".img"
}

func isStored(pool, name string, size int) bool {
	info, err := os.Stat(filepath.Join(pool, name))
	return err == nil && info.Size() == int64(size)
}

func quickCheck(ctx context.Context, db *sql.DB) error {
	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("the database is damaged: %s", res)
	}
	return nil
}

func dsn(path, query string) string {
	// SQLite reads these as part of the URI.
	p := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(filepath.ToSlash(path))
	return "file:" + p + "?" + query
}

func openReadOnly(path string) (*sql.DB, error) {
	return sql.Open("sqlite", dsn(path, "mode=ro&immutable=1"))
}

// freeBytes is a variable for tests.
var freeBytes = func(dir string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return uint64(s.Bavail) * uint64(s.Bsize), nil
}

func checkSpace(dir string, need int64) error {
	free, err := freeBytes(dir)
	if err != nil {
		return err
	}
	if free < uint64(need)+minFree {
		return fmt.Errorf("not enough disk space: %d MB free, and a backup needs %d MB", free>>20, (uint64(need)+minFree)>>20)
	}
	return nil
}

// writeFile writes data so that path never holds part of it.
func writeFile(path string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(path), tmpPrefix+filepath.Base(path))
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return moveSynced(tmp, path)
}

// moveSynced renames a finished file once its content is safely on disk.
func moveSynced(from, to string) error {
	if err := syncPath(from); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return syncPath(filepath.Dir(to))
}

func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
