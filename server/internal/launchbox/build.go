package launchbox

import (
	"archive/zip"
	"bufio"
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"game-db/internal/barcode"
)

const indexSchema = `
CREATE TABLE meta (version INTEGER NOT NULL, built_at INTEGER NOT NULL);
CREATE TABLE games (id INTEGER PRIMARY KEY, name TEXT NOT NULL, platform TEXT NOT NULL);
CREATE TABLE names (game_id INTEGER NOT NULL, key TEXT NOT NULL, main INTEGER NOT NULL);
CREATE TABLE fronts (game_id INTEGER NOT NULL, file TEXT NOT NULL, region TEXT NOT NULL, kind INTEGER NOT NULL);`

// frontKinds are LaunchBox's image types that can show a box front.
var frontKinds = map[string]Kind{
	"Box - Front":                 Scan,
	"Box - Front - Reconstructed": Reconstructed,
	"Fanart - Box - Front":        Unverified,
}

type xmlGame struct {
	Name     string `xml:"Name"`
	ID       string `xml:"DatabaseID"`
	Platform string `xml:"Platform"`
}

type xmlAlternateName struct {
	Name string `xml:"AlternateName"`
	ID   string `xml:"DatabaseID"`
}

type xmlImage struct {
	ID     string `xml:"DatabaseID"`
	File   string `xml:"FileName"`
	Type   string `xml:"Type"`
	Region string `xml:"Region"`
}

func buildIndex(ctx context.Context, archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("launchbox metadata: %w", err)
	}
	defer zr.Close()
	var entry *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(filepath.Base(f.Name), "Metadata.xml") {
			entry = f
		}
	}
	if entry == nil {
		return errors.New("launchbox metadata: no Metadata.xml in the archive")
	}
	r, err := entry.Open()
	if err != nil {
		return err
	}
	defer r.Close()

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dest)+"?_pragma=journal_mode(OFF)&_pragma=synchronous(OFF)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(indexSchema); err != nil {
		return err
	}
	if err := fillIndex(ctx, db, r); err != nil {
		return err
	}
	return db.Close()
}

func fillIndex(ctx context.Context, db *sql.DB, r io.Reader) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	addGame, err := tx.Prepare(`INSERT OR IGNORE INTO games (id, name, platform) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	addName, err := tx.Prepare(`INSERT INTO names (game_id, key, main) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	addFront, err := tx.Prepare(`INSERT INTO fronts (game_id, file, region, kind) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}

	wanted := map[string]bool{}
	for _, p := range platforms {
		wanted[barcode.FoldName(p.name)] = true
	}
	dec := xml.NewDecoder(bufio.NewReaderSize(r, 1<<20))
	fronts := 0
	for n := 0; ; n++ {
		if n%4096 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("launchbox metadata: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "Game":
			var g xmlGame
			if err := dec.DecodeElement(&g, &start); err != nil {
				return err
			}
			id, err := strconv.ParseInt(g.ID, 10, 64)
			platform := barcode.FoldName(g.Platform)
			if err != nil || !wanted[platform] {
				continue
			}
			if _, err := addGame.Exec(id, g.Name, platform); err != nil {
				return err
			}
			if _, err := addName.Exec(id, nameKey(g.Name), 1); err != nil {
				return err
			}
			if short := plainName(g.Name); short != g.Name {
				if _, err := addName.Exec(id, nameKey(short), 0); err != nil {
					return err
				}
			}
		case "GameAlternateName":
			var a xmlAlternateName
			if err := dec.DecodeElement(&a, &start); err != nil {
				return err
			}
			id, err := strconv.ParseInt(a.ID, 10, 64)
			key := nameKey(a.Name)
			if err != nil || key == "" {
				continue
			}
			if _, err := addName.Exec(id, key, 0); err != nil {
				return err
			}
		case "GameImage":
			var img xmlImage
			if err := dec.DecodeElement(&img, &start); err != nil {
				return err
			}
			id, err := strconv.ParseInt(img.ID, 10, 64)
			kind, isFront := frontKinds[img.Type]
			if err != nil || img.File == "" || !isFront {
				continue
			}
			if _, err := addFront.Exec(id, img.File, img.Region, kind); err != nil {
				return err
			}
			fronts++
		}
	}
	if fronts == 0 {
		return errors.New("launchbox metadata: no box fronts found")
	}
	if _, err := tx.Exec(`
		DELETE FROM names WHERE game_id NOT IN (SELECT id FROM games);
		DELETE FROM fronts WHERE game_id NOT IN (SELECT id FROM games);
		CREATE INDEX idx_names_key ON names (key);
		CREATE INDEX idx_names_game ON names (game_id);
		CREATE INDEX idx_fronts_game ON fronts (game_id);
		CREATE INDEX idx_fronts_file ON fronts (file);`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO meta (version, built_at) VALUES (?, ?)`, indexVersion, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func openIndex(path string) (*sql.DB, time.Time, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return nil, time.Time{}, err
	}
	var version, built int64
	if err := db.QueryRow(`SELECT version, built_at FROM meta`).Scan(&version, &built); err != nil {
		_ = db.Close()
		return nil, time.Time{}, err
	}
	if version != indexVersion {
		_ = db.Close()
		return nil, time.Time{}, fmt.Errorf("launchbox index version %d", version)
	}
	return db, time.Unix(built, 0), nil
}
