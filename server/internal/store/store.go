package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"game-db/internal/model"
	"game-db/internal/syncmerge"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// DBName is the library database's file name inside the data directory.
const DBName = "game-db.sqlite"

type Store struct {
	DB      *sql.DB
	DataDir string
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "covers"), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir %s: %w", dataDir, err)
	}
	probe := filepath.Join(dataDir, ".write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return nil, fmt.Errorf("data dir %s is not writable: %w", dataDir, err)
	}
	_ = os.Remove(probe)

	db, err := OpenFile(filepath.Join(dataDir, DBName))
	if err != nil {
		return nil, err
	}
	return &Store{DB: db, DataDir: dataDir}, nil
}

// OpenFile opens a library database and brings its tables up to date.
func OpenFile(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", sqliteDSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

func sqliteDSN(dbPath string) string {
	p := filepath.ToSlash(dbPath)
	q := "?mode=rwc&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if filepath.IsAbs(dbPath) || strings.HasPrefix(p, "/") {
		return "file://" + p + q
	}
	return "file:" + p + q
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) CreateToken(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO tokens (token, created_at) VALUES (?, ?)`, token, model.FormatTime(time.Now()))
	return err
}

func (s *Store) ValidToken(ctx context.Context, token string) bool {
	if token == "" {
		return false
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM tokens WHERE token = ?`, token).Scan(&n)
	return err == nil && n == 1
}

func (s *Store) DeleteToken(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tokens WHERE token = ?`, token)
	return err
}

// RegionUnset lists the items that have no region.
const RegionUnset = "unset"

type ListFilter struct {
	Kind     string // empty means games
	Platform string
	Region   string // RegionUnset for those without one
	Query    string
	Sort     string
}

func (s *Store) List(ctx context.Context, f ListFilter) ([]model.Item, error) {
	q := `SELECT ` + itemCols + ` FROM library_items WHERE deleted_at IS NULL AND kind = ?`
	args := []any{kindOrGame(f.Kind)}
	if f.Platform != "" {
		q += ` AND platform = ?`
		args = append(args, f.Platform)
	}
	if f.Region == RegionUnset {
		q += ` AND COALESCE(region, '') = ''`
	} else if f.Region != "" {
		q += ` AND region = ?`
		args = append(args, f.Region)
	}
	if f.Query != "" {
		like := "%" + strings.ToLower(f.Query) + "%"
		// Songs, artists, labels and catalog numbers find their album too.
		q += ` AND (lower(title || ' ' || COALESCE(edition, '')) LIKE ? OR EXISTS (
			SELECT 1 FROM json_tree(library_items.details) d
			WHERE d.key IN ('artist', 'title', 'label', 'catalog_number', 'director', 'creator') AND lower(d.atom) LIKE ?))`
		args = append(args, like, like)
	}
	switch f.Sort {
	case "added":
		q += ` ORDER BY created_at DESC, title COLLATE NOCASE, edition COLLATE NOCASE`
	case "artist":
		// An artist's albums in the order they came out, those without an artist last.
		q += ` ORDER BY COALESCE(details ->> '$.artist_sort', details ->> '$.artist') IS NULL,
			COALESCE(details ->> '$.artist_sort', details ->> '$.artist') COLLATE NOCASE,
			COALESCE(details ->> '$.first_released', details ->> '$.released', '9999'),
			title COLLATE NOCASE, platform, edition COLLATE NOCASE`
	default:
		q += ` ORDER BY title COLLATE NOCASE, platform, edition COLLATE NOCASE, region`
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	s.attachCoverURLs(ctx, items)
	return items, nil
}

func (s *Store) Get(ctx context.Context, id string) (model.Item, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+itemCols+` FROM library_items WHERE id = ?`, id)
	item, err := scanItem(row)
	if err != nil {
		return model.Item{}, err
	}
	s.attachCoverURL(ctx, &item)
	return item, nil
}

// ErrOtherLibrary means that an import has the id of an item in another library.
var ErrOtherLibrary = errors.New("already used by an item in another library")

// ReplaceAll makes items the whole library of one kind. Other kinds stay as they are.
func (s *Store) ReplaceAll(ctx context.Context, kind string, items []model.Item) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var maxSeq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sync_seq), 0) FROM library_items`).Scan(&maxSeq); err != nil {
		return err
	}
	now := model.TimeUTC(time.Now())
	for i, item := range items {
		if err := keepStoredTx(ctx, tx, kind, &items[i]); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM library_items WHERE id = ?`, item.ID); err != nil {
			return err
		}
	}
	// Everything the import leaves out becomes a tombstone, so that devices
	// can tell a deleted game from one this server has never seen.
	if _, err := tx.ExecContext(ctx, `
		UPDATE library_items SET deleted_at = ?, updated_at = ?, sync_seq = ?
		WHERE deleted_at IS NULL AND kind = ?`, model.FormatTime(now), model.FormatTime(now), maxSeq+1, kind); err != nil {
		return err
	}
	for i, item := range items {
		item.Kind = kind
		item.SyncSeq = maxSeq + int64(i) + 2
		item.UpdatedAt = now
		item.DeletedAt = nil
		if item.CreatedAt.IsZero() {
			item.CreatedAt = now
		}
		if err := insertItem(ctx, tx, item); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Insert(ctx context.Context, item model.Item) (model.Item, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return model.Item{}, err
	}
	defer func() { _ = tx.Rollback() }()
	seq, err := nextSeq(ctx, tx)
	if err != nil {
		return model.Item{}, err
	}
	item.Kind = kindOrGame(item.Kind)
	item.SyncSeq = seq
	if err := insertItem(ctx, tx, item); err != nil {
		return model.Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.Item{}, err
	}
	s.attachCoverURL(ctx, &item)
	return item, nil
}

func (s *Store) Replace(ctx context.Context, item model.Item) (model.Item, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return model.Item{}, err
	}
	defer func() { _ = tx.Rollback() }()
	seq, err := nextSeq(ctx, tx)
	if err != nil {
		return model.Item{}, err
	}
	item.SyncSeq = seq
	if err := updateItem(ctx, tx, item); err != nil {
		return model.Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.Item{}, err
	}
	s.attachCoverURL(ctx, &item)
	return item, nil
}

// switchedGame reports an edit that moved a copy to another IGDB entry, such as
// the Collector's Edition of the same game, so that its cover is out of date.
func switchedGame(before, after model.Item) bool {
	return after.IGDBGameID != nil && (before.IGDBGameID == nil || *before.IGDBGameID != *after.IGDBGameID)
}

type SyncResult struct {
	Cursor  int64        `json:"cursor"`
	Changes []model.Item `json:"changes"`
}

// Sync saves a device's changes and returns what is new since cursor. kinds are
// the libraries the device knows. An older app names none and gets only games,
// since it would show anything else as a game.
func (s *Store) Sync(ctx context.Context, cursor int64, incoming []model.Item, now time.Time, kinds ...string) (SyncResult, error) {
	if len(kinds) == 0 {
		kinds = []string{model.KindGame}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SyncResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	echoIDs := map[string]struct{}{}
	for i := range incoming {
		item := incoming[i]
		item.UpdatedAt = syncmerge.ClampUpdatedAt(item.UpdatedAt, now)
		item.CreatedAt = model.TimeUTC(item.CreatedAt)
		if item.CreatedAt.IsZero() {
			item.CreatedAt = item.UpdatedAt
		}
		item.Completeness = model.NormalizeCompleteness(item.Completeness)
		if item.Region != nil {
			item.Region = model.NormalizeRegion(*item.Region)
		}
		existing, err := getItemTx(ctx, tx, item.ID)
		if err == sql.ErrNoRows {
			seq, err := nextSeq(ctx, tx)
			if err != nil {
				return SyncResult{}, err
			}
			item.SyncSeq = seq
			if err := insertItem(ctx, tx, item); err != nil {
				return SyncResult{}, err
			}
			continue
		}
		if err != nil {
			return SyncResult{}, err
		}
		if syncmerge.IncomingWins(existing, item) {
			seq, err := nextSeq(ctx, tx)
			if err != nil {
				return SyncResult{}, err
			}
			item.Kind = existing.Kind
			item.CreatedAt = existing.CreatedAt
			item.SyncSeq = seq
			// A device that hasn't seen the server's IGDB match yet doesn't mean to
			// remove it.
			if item.IGDBGameID == nil {
				item.IGDBGameID = existing.IGDBGameID
			}
			if item.IGDBPlatformID == nil && item.Platform == existing.Platform {
				item.IGDBPlatformID = existing.IGDBPlatformID
			}
			// Art belongs to the server; a device may still hold an older id.
			item.CoverID, item.BoxCoverID = existing.CoverID, existing.BoxCoverID
			if switchedGame(existing, item) {
				if chosen, err := coverChosenTx(ctx, tx, item.ID); err != nil {
					return SyncResult{}, err
				} else if !chosen {
					item.CoverID = nil
				}
			}
			if item.ManualPriceOmitted {
				item.ManualPriceCents = existing.ManualPriceCents
			}
			if item.EditionOmitted {
				item.Edition = existing.Edition
			}
			if item.CatalogOmitted {
				item.Catalog, item.CatalogID = existing.Catalog, existing.CatalogID
			}
			if item.DetailsOmitted {
				item.Details = existing.Details
			} else if sameText(item.CatalogID, existing.CatalogID) {
				// The device may have been edited before it got the tracks or films.
				item.Details = keepCatalogDetails(item.Details, existing.Details)
			}
			if err := updateItem(ctx, tx, item); err != nil {
				return SyncResult{}, err
			}
			continue
		}
		echoIDs[item.ID] = struct{}{}
	}

	out := []model.Item{}
	seen := map[string]struct{}{}

	rows, err := tx.QueryContext(ctx, `SELECT `+itemCols+` FROM library_items WHERE sync_seq > ? ORDER BY sync_seq`, cursor)
	if err != nil {
		return SyncResult{}, err
	}
	pulled, err := scanItems(rows)
	rows.Close()
	if err != nil {
		return SyncResult{}, err
	}
	for _, it := range pulled {
		if !slices.Contains(kinds, it.Kind) {
			continue
		}
		out = append(out, it)
		seen[it.ID] = struct{}{}
	}
	for id := range echoIDs {
		if _, ok := seen[id]; ok {
			continue
		}
		it, err := getItemTx(ctx, tx, id)
		if err != nil {
			return SyncResult{}, err
		}
		if slices.Contains(kinds, it.Kind) {
			out = append(out, it)
		}
	}

	var maxSeq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sync_seq), 0) FROM library_items`).Scan(&maxSeq); err != nil {
		return SyncResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SyncResult{}, err
	}
	s.attachCoverURLs(ctx, out)
	return SyncResult{Cursor: maxSeq, Changes: out}, nil
}

func (s *Store) SaveCover(ctx context.Context, id, igdbImageID, contentType, filename string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO covers (id, igdb_image_id, content_type, filename, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			igdb_image_id=excluded.igdb_image_id,
			content_type=excluded.content_type,
			filename=excluded.filename`,
		id, nullStr(igdbImageID), contentType, filename, model.FormatTime(time.Now()))
	return err
}

func (s *Store) GetCover(ctx context.Context, id string) (contentType, absPath string, err error) {
	var filename string
	err = s.DB.QueryRowContext(ctx, `SELECT content_type, filename FROM covers WHERE id = ?`, id).
		Scan(&contentType, &filename)
	if err != nil {
		return "", "", err
	}
	return contentType, filepath.Join(s.DataDir, "covers", filename), nil
}

// CoverSource is where a cover came from, such as "barcode:https://..." or an
// IGDB image id. Empty when there is no such cover.
func (s *Store) CoverSource(ctx context.Context, id *string) (string, error) {
	if id == nil {
		return "", nil
	}
	var source sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT igdb_image_id FROM covers WHERE id = ?`, *id).Scan(&source)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return source.String, err
}

func (s *Store) CoverExists(ctx context.Context, id *string) bool {
	if id == nil || *id == "" {
		return false
	}
	_, path, err := s.GetCover(ctx, *id)
	if err != nil {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// LinkIGDB saves a background match for item. It reports false, changing nothing,
// when the copy was linked, renamed, or deleted since the search began.
func (s *Store) LinkIGDB(ctx context.Context, item model.Item, gameID int64) (bool, error) {
	return s.updateIf(ctx, `
		UPDATE library_items SET igdb_game_id = ?, igdb_platform_id = COALESCE(?, igdb_platform_id), sync_seq = ?
		WHERE id = ? AND igdb_game_id IS NULL AND title = ? AND platform = ? AND deleted_at IS NULL`,
		func(seq int64) []any {
			return []any{gameID, nullInt(item.IGDBPlatformID), seq, item.ID, item.Title, item.Platform}
		})
}

// SetIGDBCover saves the cover of an IGDB entry. It reports false, changing
// nothing, when the copy is no longer linked to that entry or got a cover by hand.
func (s *Store) SetIGDBCover(ctx context.Context, itemID string, gameID int64, coverID string) (bool, error) {
	return s.updateIf(ctx, `
		UPDATE library_items SET cover_id = ?, sync_seq = ?
		WHERE id = ? AND igdb_game_id = ? AND deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM box_cover_matches m WHERE m.item_id = library_items.id AND m.status = ?)`,
		func(seq int64) []any { return []any{coverID, seq, itemID, gameID, BoxChosen} })
}

// updateIf runs an update with the next sync number and reports whether it
// changed a row.
func (s *Store) updateIf(ctx context.Context, q string, args func(seq int64) []any) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	seq, err := nextSeq(ctx, tx)
	if err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, q, args(seq)...)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) SetCoverID(ctx context.Context, itemID, coverID string) error {
	return s.setCoverColumn(ctx, itemID, "cover_id", coverID)
}

func (s *Store) SetBoxCoverID(ctx context.Context, itemID, coverID string) error {
	return s.setCoverColumn(ctx, itemID, "box_cover_id", coverID)
}

func (s *Store) setCoverColumn(ctx context.Context, itemID, column, coverID string) error {
	if itemID == "" || coverID == "" {
		return nil
	}
	if column != "cover_id" && column != "box_cover_id" {
		return fmt.Errorf("unknown cover column")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var current sql.NullString
	q := `SELECT ` + column + ` FROM library_items WHERE id = ?`
	if err := tx.QueryRowContext(ctx, q, itemID).Scan(&current); err != nil {
		return err
	}
	if current.Valid && current.String == coverID {
		return nil
	}
	seq, err := nextSeq(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE library_items SET `+column+` = ?, sync_seq = ? WHERE id = ?`, coverID, seq, itemID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) attachCoverURLs(ctx context.Context, items []model.Item) {
	for i := range items {
		s.attachCoverURL(ctx, &items[i])
	}
}

func (s *Store) attachCoverURL(ctx context.Context, item *model.Item) {
	if s.CoverExists(ctx, item.CoverID) {
		item.CoverURL = model.CoverURL(item.CoverID)
	} else if item.IGDBGameID != nil {
		u := "/v1/library/" + item.ID + "/cover"
		item.CoverURL = &u
	} else {
		item.CoverURL = nil
	}
	if s.CoverExists(ctx, item.BoxCoverID) {
		item.BoxCoverURL = model.CoverURL(item.BoxCoverID)
	} else {
		item.BoxCoverURL = nil
	}
}

type Platform struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Slug         *string `json:"slug"`
	Abbreviation *string `json:"abbreviation"`
}

func (s *Store) ListPlatforms(ctx context.Context) ([]Platform, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, name, slug, abbreviation FROM igdb_platforms ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Platform
	for rows.Next() {
		var p Platform
		if err := rows.Scan(&p.ID, &p.Name, &p.Slug, &p.Abbreviation); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) PlatformsStale(ctx context.Context, maxAge time.Duration) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM igdb_platforms`).Scan(&n); err != nil {
		return true, err
	}
	if n < 20 {
		return true, nil
	}
	var raw sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT MAX(updated_at) FROM igdb_platforms`).Scan(&raw)
	if err != nil {
		return true, err
	}
	if !raw.Valid {
		return true, nil
	}
	t, err := model.ParseTime(raw.String)
	if err != nil {
		return true, nil
	}
	return time.Since(t) > maxAge, nil
}

func (s *Store) UpsertPlatforms(ctx context.Context, platforms []Platform) error {
	now := model.FormatTime(time.Now())
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO igdb_platforms (id, name, slug, abbreviation, category, updated_at)
		VALUES (?, ?, ?, ?, NULL, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name,
			slug=excluded.slug,
			abbreviation=excluded.abbreviation,
			updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range platforms {
		var slug, abbr any
		if p.Slug != nil {
			slug = *p.Slug
		}
		if p.Abbreviation != nil {
			abbr = *p.Abbreviation
		}
		if _, err := stmt.ExecContext(ctx, p.ID, p.Name, slug, abbr, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) PlatformName(ctx context.Context, id int64) (string, error) {
	var name string
	err := s.DB.QueryRowContext(ctx, `SELECT name FROM igdb_platforms WHERE id = ?`, id).Scan(&name)
	return name, err
}

type TGDBPlatform struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Alias string `json:"alias"`
}

func (s *Store) ListTGDBPlatforms(ctx context.Context) ([]TGDBPlatform, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, alias FROM tgdb_platforms ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TGDBPlatform
	for rows.Next() {
		var p TGDBPlatform
		var alias sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &alias); err != nil {
			return nil, err
		}
		if alias.Valid {
			p.Alias = alias.String
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) TGDBPlatformsStale(ctx context.Context, maxAge time.Duration) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tgdb_platforms`).Scan(&n); err != nil {
		return true, err
	}
	if n < 20 {
		return true, nil
	}
	var raw sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT MAX(updated_at) FROM tgdb_platforms`).Scan(&raw); err != nil {
		return true, err
	}
	if !raw.Valid {
		return true, nil
	}
	t, err := model.ParseTime(raw.String)
	if err != nil {
		return true, nil
	}
	return time.Since(t) > maxAge, nil
}

func (s *Store) UpsertTGDBPlatforms(ctx context.Context, platforms []TGDBPlatform) error {
	now := model.FormatTime(time.Now())
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO tgdb_platforms (id, name, alias, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name,
			alias=excluded.alias,
			updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range platforms {
		if _, err := stmt.ExecContext(ctx, p.ID, p.Name, nullStr(p.Alias), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const itemCols = `id, title, platform, igdb_platform_id, region, edition, completeness, notes, igdb_game_id, cover_id, box_cover_id, barcode, manual_price_cents, created_at, updated_at, deleted_at, sync_seq, kind, catalog, catalog_id, details`

type scanner interface {
	Scan(dest ...any) error
}

func scanItem(row scanner) (model.Item, error) {
	var (
		it                                                       model.Item
		igdbPlat, igdbGame, manualPrice                          sql.NullInt64
		catalogN, catalogIDN, detailsN                           sql.NullString
		created, upd                                             string
		regionN, editionN, coverN, boxCoverN, barcodeN, deletedN sql.NullString
	)
	err := row.Scan(
		&it.ID, &it.Title, &it.Platform, &igdbPlat, &regionN, &editionN, &it.Completeness, &it.Notes,
		&igdbGame, &coverN, &boxCoverN, &barcodeN, &manualPrice, &created, &upd, &deletedN, &it.SyncSeq,
		&it.Kind, &catalogN, &catalogIDN, &detailsN,
	)
	if err != nil {
		return model.Item{}, err
	}
	if catalogN.Valid {
		it.Catalog = &catalogN.String
	}
	if catalogIDN.Valid {
		it.CatalogID = &catalogIDN.String
	}
	if detailsN.Valid {
		it.Details = json.RawMessage(detailsN.String)
	}
	if manualPrice.Valid {
		v := int(manualPrice.Int64)
		it.ManualPriceCents = &v
	}
	if igdbPlat.Valid {
		v := igdbPlat.Int64
		it.IGDBPlatformID = &v
	}
	if igdbGame.Valid {
		v := igdbGame.Int64
		it.IGDBGameID = &v
	}
	if regionN.Valid {
		region := regionN.String
		it.Region = &region
	}
	if editionN.Valid {
		it.Edition = model.NormalizeEdition(editionN.String)
	}
	if coverN.Valid {
		coverID := coverN.String
		it.CoverID = &coverID
	}
	if boxCoverN.Valid && boxCoverN.String != "" {
		boxID := boxCoverN.String
		it.BoxCoverID = &boxID
	}
	if barcodeN.Valid && barcodeN.String != "" {
		b := barcodeN.String
		it.Barcode = &b
	}
	it.CreatedAt, err = model.ParseTime(created)
	if err != nil {
		return model.Item{}, err
	}
	it.UpdatedAt, err = model.ParseTime(upd)
	if err != nil {
		return model.Item{}, err
	}
	if deletedN.Valid {
		t, err := model.ParseTime(deletedN.String)
		if err != nil {
			return model.Item{}, err
		}
		it.DeletedAt = &t
	}
	it.CoverURL = model.CoverURL(it.CoverID)
	return it, nil
}

func scanItems(rows *sql.Rows) ([]model.Item, error) {
	var out []model.Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	if out == nil {
		out = []model.Item{}
	}
	return out, rows.Err()
}

func getItemTx(ctx context.Context, tx *sql.Tx, id string) (model.Item, error) {
	return scanItem(tx.QueryRowContext(ctx, `SELECT `+itemCols+` FROM library_items WHERE id = ?`, id))
}

func nextSeq(ctx context.Context, tx *sql.Tx) (int64, error) {
	var seq int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sync_seq), 0) + 1 FROM library_items`).Scan(&seq)
	return seq, err
}

func insertItem(ctx context.Context, tx *sql.Tx, item model.Item) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO library_items (
			id, title, platform, igdb_platform_id, region, edition, completeness, notes,
			igdb_game_id, cover_id, box_cover_id, barcode, manual_price_cents, created_at, updated_at, deleted_at, sync_seq,
			kind, catalog, catalog_id, details
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.Title, item.Platform, nullInt(item.IGDBPlatformID), nullStrPtr(item.Region), nullStrPtr(item.Edition),
		item.Completeness, item.Notes, nullInt(item.IGDBGameID), nullStrPtr(item.CoverID),
		nullStrPtr(item.BoxCoverID), nullStrPtr(item.Barcode), nullIntPtr(item.ManualPriceCents),
		model.FormatTime(item.CreatedAt), model.FormatTime(item.UpdatedAt),
		nullTime(item.DeletedAt), item.SyncSeq,
		kindOrGame(item.Kind), nullStrPtr(item.Catalog), nullStrPtr(item.CatalogID), nullStr(string(item.Details)),
	)
	return err
}

// updateItem saves everything but the kind, which never changes.
func updateItem(ctx context.Context, tx *sql.Tx, item model.Item) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE library_items SET
			title=?, platform=?, igdb_platform_id=?, region=?, edition=?, completeness=?, notes=?,
			igdb_game_id=?, cover_id=?, box_cover_id=?, barcode=?, manual_price_cents=?, created_at=?, updated_at=?, deleted_at=?, sync_seq=?,
			catalog=?, catalog_id=?, details=?
		WHERE id=?`,
		item.Title, item.Platform, nullInt(item.IGDBPlatformID), nullStrPtr(item.Region), nullStrPtr(item.Edition),
		item.Completeness, item.Notes, nullInt(item.IGDBGameID), nullStrPtr(item.CoverID),
		nullStrPtr(item.BoxCoverID), nullStrPtr(item.Barcode), nullIntPtr(item.ManualPriceCents),
		model.FormatTime(item.CreatedAt), model.FormatTime(item.UpdatedAt),
		nullTime(item.DeletedAt), item.SyncSeq,
		nullStrPtr(item.Catalog), nullStrPtr(item.CatalogID), nullStr(string(item.Details)), item.ID,
	)
	if err != nil {
		return err
	}
	return keepQuote(ctx, tx, item)
}

func kindOrGame(kind string) string {
	if kind == "" {
		return model.KindGame
	}
	return kind
}

func nullInt(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullStrPtr(v *string) any {
	if v == nil || *v == "" {
		return nil
	}
	return *v
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullTime(v *time.Time) any {
	if v == nil {
		return nil
	}
	return model.FormatTime(*v)
}
