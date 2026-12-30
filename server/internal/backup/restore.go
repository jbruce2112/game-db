package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"game-db/internal/store"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type Restored struct {
	Items   int    // in all libraries
	Saved   string // the backup made of what was replaced
	Damaged string // where an unreadable database was moved
}

var errDamaged = errors.New("the database is damaged")

// Restore puts a backup in place of the current library. It refuses while the
// server is running. The current library is backed up first.
func Restore(ctx context.Context, dataDir, name string) (Restored, error) {
	var res Restored
	list, err := List(dataDir)
	if err != nil {
		return res, err
	}
	var from *Backup
	for i := range list {
		if list[i].Name == name {
			from = &list[i]
		}
	}
	if from == nil {
		return res, fmt.Errorf("there is no backup named %q", name)
	}

	live := filepath.Join(dataDir, store.DBName)
	haveLive := true
	switch err := claim(ctx, live); {
	case errors.Is(err, os.ErrNotExist):
		haveLive = false
	case errors.Is(err, errDamaged):
		haveLive = false
		res.Damaged = live + ".damaged-" + time.Now().UTC().Format(nameLayout)
	case err != nil:
		return res, err
	}
	if haveLive {
		saved, err := create(ctx, dataDir, beforeRestore, time.Now())
		if err != nil {
			return res, fmt.Errorf("back up the current library first: %w", err)
		}
		res.Saved = saved.Name
	}

	staged := filepath.Join(dataDir, tmpPrefix+"restore"+fileExt)
	defer removeDB(staged)
	removeDB(staged)
	data, err := os.ReadFile(from.path)
	if err != nil {
		return res, err
	}
	if err := writeFile(staged, data); err != nil {
		return res, err
	}
	db, err := store.OpenFile(staged)
	if err != nil {
		return res, err
	}
	defer db.Close()
	if err := quickCheck(ctx, db); err != nil {
		return res, fmt.Errorf("this backup can't be used: %w", err)
	}
	if err := restoreCovers(ctx, db, dataDir); err != nil {
		return res, fmt.Errorf("restore covers: %w", err)
	}
	if haveLive {
		if err := store.WinOver(ctx, db, live); err != nil {
			return res, err
		}
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_items WHERE deleted_at IS NULL`).Scan(&res.Items); err != nil {
		return res, err
	}
	// Leaves one complete file, with no log next to it.
	if err := setRollbackJournal(ctx, db); err != nil {
		return res, err
	}
	if err := db.Close(); err != nil {
		return res, err
	}

	if !haveLive {
		// Logs of a lost or damaged database must not be applied to this one.
		aside := res.Damaged
		if aside == "" {
			aside = live + ".damaged-" + time.Now().UTC().Format(nameLayout)
		}
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if err := os.Rename(live+suffix, aside+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return res, err
			}
		}
	}
	return res, moveSynced(staged, live)
}

// claim checks that nothing else has the database open, and folds its log into
// it. SQLite only allows leaving WAL mode on the last connection.
func claim(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn(path, "mode=rw&_pragma=busy_timeout(2000)"))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	err = setRollbackJournal(ctx, db)
	if err == nil {
		err = quickCheck(ctx, db)
		if err == nil {
			// Brings a library from an older version up to date.
			_ = db.Close()
			if db, err = store.OpenFile(path); err != nil {
				return err
			}
			defer db.Close()
			return setRollbackJournal(ctx, db)
		}
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return errors.New("the server is still running; stop it first")
		case sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT:
			return errDamaged
		}
		return err
	}
	return err
}

func setRollbackJournal(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode=DELETE`).Scan(&mode); err != nil {
		return err
	}
	if mode != "delete" {
		return fmt.Errorf("journal mode is %s", mode)
	}
	return nil
}

// restoreCovers puts back the pictures of the backup in db. Pictures that can't
// be put back are forgotten, so the server downloads them again.
func restoreCovers(ctx context.Context, db *sql.DB, dataDir string) error {
	dir := filepath.Join(dataDir, coversDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stored, err := pairs(ctx, db, `SELECT filename, stored FROM backup_covers`)
	if err != nil {
		return err
	}
	for file, name := range stored {
		data, err := os.ReadFile(filepath.Join(dataDir, dirName, coversDir, name))
		if err != nil || storedName(data) != name {
			continue
		}
		path := filepath.Join(dir, filepath.Base(file))
		if have, err := os.ReadFile(path); err == nil && storedName(have) == name {
			continue
		}
		if err := writeFile(path, data); err != nil {
			return err
		}
	}
	covers, err := pairs(ctx, db, `SELECT id, filename FROM covers`)
	if err != nil {
		return err
	}
	for id, file := range covers {
		if _, err := os.Stat(filepath.Join(dir, filepath.Base(file))); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM covers WHERE id = ?`, id); err != nil {
			return err
		}
	}
	_, err = db.ExecContext(ctx, `DROP TABLE backup_covers`)
	return err
}

func pairs(ctx context.Context, db *sql.DB, q string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func removeDB(path string) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(path + suffix)
	}
}
