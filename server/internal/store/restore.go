package store

import (
	"context"
	"database/sql"
	"time"

	"game-db/internal/model"
)

// WinOver prepares a database restored from a backup to replace the one at
// livePath, which must not be in use. Devices keep whichever row was edited last
// and upload games the server doesn't know, so without this they would undo the
// restore at their next sync. Games added since the backup become deleted, and
// signed-in devices stay signed in. Edits a device hasn't synced yet still win.
func WinOver(ctx context.Context, restored *sql.DB, livePath string) error {
	if _, err := restored.ExecContext(ctx, `ATTACH DATABASE ? AS live`, livePath); err != nil {
		return err
	}
	if err := winOver(ctx, restored); err != nil {
		_, _ = restored.ExecContext(ctx, `DETACH DATABASE live`)
		return err
	}
	_, err := restored.ExecContext(ctx, `DETACH DATABASE live`)
	return err
}

func winOver(ctx context.Context, restored *sql.DB) error {
	tx, err := restored.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(
		(SELECT COALESCE(MAX(sync_seq), 0) FROM main.library_items),
		(SELECT COALESCE(MAX(sync_seq), 0) FROM live.library_items))`).Scan(&seq); err != nil {
		return err
	}
	changed, err := queryItems(ctx, tx, `SELECT `+itemCols+` FROM live.library_items AS l
		WHERE NOT EXISTS (SELECT 1 FROM main.library_items AS m WHERE m.id = l.id AND m.sync_seq = l.sync_seq)
		ORDER BY sync_seq`)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, live := range changed {
		item, err := getItemTx(ctx, tx, live.ID)
		added := err == sql.ErrNoRows
		if added {
			item = live
			if item.DeletedAt == nil {
				item.DeletedAt = &now
			}
		} else if err != nil {
			return err
		}
		if !item.UpdatedAt.After(live.UpdatedAt) {
			item.UpdatedAt = live.UpdatedAt.Add(time.Second) // stored to the second
		}
		seq++
		item.SyncSeq = seq
		if added {
			err = insertItem(ctx, tx, item)
		} else {
			err = updateItem(ctx, tx, item)
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM main.tokens`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO main.tokens (token, created_at) SELECT token, created_at FROM live.tokens`); err != nil {
		return err
	}
	return tx.Commit()
}

func queryItems(ctx context.Context, tx *sql.Tx, q string) ([]model.Item, error) {
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanItems(rows)
}
