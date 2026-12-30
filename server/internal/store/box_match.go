package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"game-db/internal/model"
)

const (
	BoxFound  = "found"
	BoxMiss   = "miss"
	BoxChosen = "chosen"
)

// boxMissTTL is how long to wait before looking again for a box front that no
// source had. Editing the copy's title, platform, or region retries at once.
const boxMissTTL = 30 * 24 * time.Hour

const chosenCoverIDs = `
	SELECT i.box_cover_id FROM library_items i
	JOIN box_cover_matches m ON m.item_id = i.id
	WHERE m.status = ? AND i.box_cover_id IS NOT NULL`

// BoxMatch records how a copy got its box art, or that no source had any.
type BoxMatch struct {
	QueryKey  string
	Status    string
	FetchedAt time.Time
}

func (m BoxMatch) Chosen() bool { return m.Status == BoxChosen }

// Current reports whether the match still answers key.
func (m BoxMatch) Current(key string) bool {
	switch m.Status {
	case BoxChosen:
		return true
	case BoxFound:
		return m.QueryKey == key
	case BoxMiss:
		return m.QueryKey == key && time.Since(m.FetchedAt) < boxMissTTL
	}
	return false
}

// BoxMatches holds every match by item id.
func (s *Store) BoxMatches(ctx context.Context) (map[string]BoxMatch, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item_id, query_key, status, fetched_at FROM box_cover_matches`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]BoxMatch{}
	for rows.Next() {
		var id, fetched string
		var m BoxMatch
		if err := rows.Scan(&id, &m.QueryKey, &m.Status, &fetched); err != nil {
			return nil, err
		}
		m.FetchedAt, _ = model.ParseTime(fetched)
		out[id] = m
	}
	return out, rows.Err()
}

// BoxMatch is the match of one item; the zero value when there is none.
func (s *Store) BoxMatch(ctx context.Context, itemID string) (BoxMatch, error) {
	var m BoxMatch
	var fetched string
	err := s.DB.QueryRowContext(ctx, `SELECT query_key, status, fetched_at FROM box_cover_matches WHERE item_id = ?`, itemID).
		Scan(&m.QueryKey, &m.Status, &fetched)
	if err == sql.ErrNoRows {
		return BoxMatch{}, nil
	}
	if err != nil {
		return BoxMatch{}, err
	}
	m.FetchedAt, _ = model.ParseTime(fetched)
	return m, nil
}

// SaveBoxMatch stores the result of an automatic search. An empty coverID is a
// miss and removes the art that was there. It reports false, changing nothing,
// when the art was picked by hand in the meantime.
func (s *Store) SaveBoxMatch(ctx context.Context, itemID, key, source, coverID string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if chosen, err := coverChosenTx(ctx, tx, itemID); err != nil || chosen {
		return false, err
	}
	status := BoxFound
	if coverID == "" {
		status = BoxMiss
	}
	if err := putBoxMatchTx(ctx, tx, itemID, key, status, source); err != nil {
		return false, err
	}
	seq, err := nextSeq(ctx, tx)
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE library_items SET box_cover_id = ?, sync_seq = ?
		WHERE id = ? AND COALESCE(box_cover_id, '') <> ?`, nullStr(coverID), seq, itemID, coverID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ChooseCover makes a cover the copy's art in both poster and box view, and
// keeps automatic searches from replacing it.
func (s *Store) ChooseCover(ctx context.Context, itemID, source, coverID string) error {
	return s.setBothCovers(ctx, itemID, coverID, func(tx *sql.Tx) error {
		return putBoxMatchTx(ctx, tx, itemID, "", BoxChosen, source)
	})
}

// UnchooseCover goes back to automatic art.
func (s *Store) UnchooseCover(ctx context.Context, itemID string) error {
	return s.setBothCovers(ctx, itemID, "", func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM box_cover_matches WHERE item_id = ?`, itemID)
		return err
	})
}

func (s *Store) setBothCovers(ctx context.Context, itemID, coverID string, also func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := also(tx); err != nil {
		return err
	}
	seq, err := nextSeq(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE library_items SET cover_id = ?, box_cover_id = ?, sync_seq = ? WHERE id = ?`,
		nullStr(coverID), nullStr(coverID), seq, itemID); err != nil {
		return err
	}
	return tx.Commit()
}

func putBoxMatchTx(ctx context.Context, tx *sql.Tx, itemID, key, status, source string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO box_cover_matches (item_id, query_key, status, source, fetched_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			query_key=excluded.query_key,
			status=excluded.status,
			source=excluded.source,
			fetched_at=excluded.fetched_at`,
		itemID, key, status, nullStr(source), model.FormatTime(time.Now()))
	return err
}

func coverChosenTx(ctx context.Context, tx *sql.Tx, itemID string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM box_cover_matches WHERE item_id = ? AND status = ?`, itemID, BoxChosen).Scan(&n)
	return n > 0, err
}

// keepStoredTx fills an imported item with what a CSV has no columns for: art
// picked by hand, and catalog details.
func keepStoredTx(ctx context.Context, tx *sql.Tx, kind string, item *model.Item) error {
	existing, err := getItemTx(ctx, tx, item.ID)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if existing.Kind != kind {
		return fmt.Errorf("%q has the id %s, which is %w", item.Title, item.ID, ErrOtherLibrary)
	}
	if item.CatalogID == nil {
		item.Catalog, item.CatalogID = existing.Catalog, existing.CatalogID
	}
	item.Details = model.MergeDetails(existing.Details, item.Details)
	chosen, err := coverChosenTx(ctx, tx, item.ID)
	if err != nil || !chosen {
		return err
	}
	item.CoverID, item.BoxCoverID = existing.CoverID, existing.BoxCoverID
	return nil
}

func (s *Store) chosenCoverFiles(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT filename FROM covers WHERE id IN (`+chosenCoverIDs+`)`, BoxChosen)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}
