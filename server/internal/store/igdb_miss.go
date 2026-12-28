package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"game-db/internal/model"
)

// igdbMissTTL is how long to wait before searching IGDB again for a cover it
// didn't have. Editing the title or platform retries at once.
const igdbMissTTL = 7 * 24 * time.Hour

func igdbMissKey(item model.Item) string {
	game := ""
	if item.IGDBGameID != nil {
		game = strconv.FormatInt(*item.IGDBGameID, 10)
	}
	return strings.Join([]string{item.Title, item.Platform, game}, "\x1f")
}

// RememberIGDBMiss records that IGDB has no match, or no cover, for item.
func (s *Store) RememberIGDBMiss(ctx context.Context, item model.Item) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO igdb_misses (item_id, query_key, fetched_at)
		VALUES (?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			query_key=excluded.query_key,
			fetched_at=excluded.fetched_at`,
		item.ID, igdbMissKey(item), model.FormatTime(time.Now()))
	return err
}

// IGDBMisses holds the current misses by item id.
type IGDBMisses map[string]string

func (m IGDBMisses) Has(item model.Item) bool {
	key, ok := m[item.ID]
	return ok && key == igdbMissKey(item)
}

func (s *Store) IGDBMisses(ctx context.Context) (IGDBMisses, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item_id, query_key FROM igdb_misses WHERE fetched_at > ?`,
		model.FormatTime(time.Now().Add(-igdbMissTTL)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := IGDBMisses{}
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		out[id] = key
	}
	return out, rows.Err()
}
