package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"game-db/internal/model"
)

// catalogLookupTTL is how long to wait before asking again for what a catalog
// didn't have.
const catalogLookupTTL = 30 * 24 * time.Hour

// CatalogLookups maps items to the catalog id they were last looked up under.
type CatalogLookups map[string]string

// Done reports whether item needs no lookup, because it had one.
func (c CatalogLookups) Done(item model.Item) bool {
	id, ok := c[item.ID]
	return ok && item.CatalogID != nil && id == *item.CatalogID
}

func (s *Store) CatalogLookups(ctx context.Context) (CatalogLookups, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item_id, catalog_id FROM catalog_lookups WHERE fetched_at > ?`,
		model.FormatTime(time.Now().Add(-catalogLookupTTL)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := CatalogLookups{}
	for rows.Next() {
		var item, id string
		if err := rows.Scan(&item, &id); err != nil {
			return nil, err
		}
		out[item] = id
	}
	return out, rows.Err()
}

func (s *Store) SaveCatalogLookup(ctx context.Context, itemID, catalogID string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO catalog_lookups (item_id, catalog_id, fetched_at) VALUES (?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET catalog_id=excluded.catalog_id, fetched_at=excluded.fetched_at`,
		itemID, catalogID, model.FormatTime(time.Now()))
	return err
}

// ForgetCatalogLookup lets an item be looked up again.
func (s *Store) ForgetCatalogLookup(ctx context.Context, itemID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM catalog_lookups WHERE item_id = ?`, itemID)
	return err
}

// FillAlbum adds what a catalog has on an item to its details, leaving what is
// already there. It reports false, changing nothing, when the item was deleted or
// is no longer linked to that catalog entry.
func (s *Store) FillAlbum(ctx context.Context, itemID, catalogID string, found model.AlbumDetails) (bool, error) {
	raw, err := json.Marshal(found)
	if err != nil {
		return false, err
	}
	return s.updateDetails(ctx, itemID, catalogID, func(details json.RawMessage) json.RawMessage {
		return model.FillDetails(details, raw)
	})
}

// SetFilms replaces the films that a catalog says are in a box, or removes them
// when there are none. It reports false as FillAlbum does.
func (s *Store) SetFilms(ctx context.Context, itemID, catalogID string, films []model.Film, at time.Time) (bool, error) {
	changes := map[string]any{"films": nil, "films_at": nil}
	if len(films) > 0 {
		changes = map[string]any{"films": films, "films_at": model.FormatTime(at)}
	}
	raw, err := json.Marshal(changes)
	if err != nil {
		return false, err
	}
	return s.updateDetails(ctx, itemID, catalogID, func(details json.RawMessage) json.RawMessage {
		return model.MergeDetails(details, raw)
	})
}

func (s *Store) updateDetails(ctx context.Context, itemID, catalogID string, change func(json.RawMessage) json.RawMessage) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := getItemTx(ctx, tx, itemID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if item.DeletedAt != nil || item.CatalogID == nil || *item.CatalogID != catalogID {
		return false, nil
	}
	if item.SyncSeq, err = nextSeq(ctx, tx); err != nil {
		return false, err
	}
	item.Details = change(item.Details)
	if err := updateItem(ctx, tx, item); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// SetCatalogCover saves the cover of a catalog entry. It reports false, changing
// nothing, when the item is no longer linked to it or got a cover by hand.
func (s *Store) SetCatalogCover(ctx context.Context, itemID, catalogID, coverID string) (bool, error) {
	return s.updateIf(ctx, `
		UPDATE library_items SET cover_id = ?, sync_seq = ?
		WHERE id = ? AND catalog_id = ? AND deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM box_cover_matches m WHERE m.item_id = library_items.id AND m.status = ?)`,
		func(seq int64) []any { return []any{coverID, seq, itemID, catalogID, BoxChosen} })
}

func sameText(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// catalogKeys are the details that only the server gets from a catalog.
var catalogKeys = []string{"discs", "films", "films_at"}

// keepCatalogDetails carries tracks and films over to an edit that lacks them.
func keepCatalogDetails(edited, stored json.RawMessage) json.RawMessage {
	var have map[string]json.RawMessage
	if json.Unmarshal(stored, &have) != nil {
		return edited
	}
	found := map[string]json.RawMessage{}
	for _, key := range catalogKeys {
		if v, ok := have[key]; ok {
			found[key] = v
		}
	}
	raw, err := json.Marshal(found)
	if err != nil || len(found) == 0 {
		return edited
	}
	return model.FillDetails(edited, raw)
}
