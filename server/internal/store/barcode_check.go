package store

import (
	"context"
	"database/sql"
	"time"

	"game-db/internal/model"
)

// BarcodeCheck is what a product catalog said about a barcode. The title is
// empty when no catalog lists it.
type BarcodeCheck struct {
	ProductTitle string
	CheckedAt    time.Time
}

// BarcodeChecks holds every barcode looked up so far, including by scanning.
func (s *Store) BarcodeChecks(ctx context.Context) (map[string]BarcodeCheck, error) {
	// Scans store a miss even when a catalog was down, so only their titles count.
	rows, err := s.DB.QueryContext(ctx, `
		SELECT barcode, product_title, updated_at FROM barcode_cache WHERE COALESCE(product_title, '') <> ''
		UNION ALL
		SELECT barcode, product_title, checked_at FROM barcode_checks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]BarcodeCheck{}
	for rows.Next() {
		var code, at string
		var c BarcodeCheck
		if err := rows.Scan(&code, &c.ProductTitle, &at); err != nil {
			return nil, err
		}
		if c.ProductTitle == "" && out[code].ProductTitle != "" {
			continue
		}
		c.CheckedAt, _ = model.ParseTime(at)
		out[code] = c
	}
	return out, rows.Err()
}

func (s *Store) SaveBarcodeCheck(ctx context.Context, code, productTitle string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO barcode_checks (barcode, product_title, checked_at) VALUES (?, ?, ?)
		ON CONFLICT(barcode) DO UPDATE SET product_title=excluded.product_title, checked_at=excluded.checked_at`,
		code, productTitle, model.FormatTime(time.Now()))
	return err
}

// BarcodeChecksSince counts the lookups made after t and gives the oldest one's time.
func (s *Store) BarcodeChecksSince(ctx context.Context, t time.Time) (int, time.Time, error) {
	var n int
	var oldest sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), MIN(checked_at) FROM barcode_checks WHERE checked_at > ?`, model.FormatTime(t)).
		Scan(&n, &oldest)
	if err != nil || !oldest.Valid {
		return n, time.Time{}, err
	}
	at, err := model.ParseTime(oldest.String)
	return n, at, err
}

// BarcodeDismissal is a suggestion that was turned down.
type BarcodeDismissal struct{ ItemID, Kind, Value string }

func (s *Store) BarcodeDismissals(ctx context.Context) (map[BarcodeDismissal]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item_id, kind, value FROM barcode_dismissals`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[BarcodeDismissal]bool{}
	for rows.Next() {
		var d BarcodeDismissal
		if err := rows.Scan(&d.ItemID, &d.Kind, &d.Value); err != nil {
			return nil, err
		}
		out[d] = true
	}
	return out, rows.Err()
}

func (s *Store) DismissBarcode(ctx context.Context, d BarcodeDismissal) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO barcode_dismissals (item_id, kind, value) VALUES (?, ?, ?)`,
		d.ItemID, d.Kind, d.Value)
	return err
}

// Setting is "" when it was never set.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
