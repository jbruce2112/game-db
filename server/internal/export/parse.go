package export

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"game-db/internal/model"
)

func ParseLibraryCSV(data []byte) ([]model.Item, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("csv: %w", err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("csv is empty")
	}
	idx := map[string]int{}
	for i, h := range records[0] {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	getNamed := func(rec []string, keys ...string) string {
		for _, key := range keys {
			i, ok := idx[key]
			if !ok || i >= len(rec) {
				continue
			}
			if v := strings.TrimSpace(rec[i]); v != "" {
				return v
			}
		}
		return ""
	}
	if _, ok := idx["title"]; !ok {
		if _, ok := idx["name"]; !ok {
			return nil, fmt.Errorf("missing title column")
		}
	}
	// Albums and movies have a format, which is stored as the platform.
	if _, ok := idx["platform"]; !ok {
		if i, ok := idx["format"]; ok {
			idx["platform"] = i
		}
	}
	if _, ok := idx["platform"]; !ok {
		return nil, fmt.Errorf("missing platform column")
	}

	now := model.TimeUTC(time.Now())
	seen := map[string]struct{}{}
	items := make([]model.Item, 0, len(records)-1)
	for n, rec := range records[1:] {
		row := n + 2
		title := getNamed(rec, "title", "name")
		platform := getNamed(rec, "platform")
		if title == "" && platform == "" && getNamed(rec, "id") == "" {
			continue
		}
		if title == "" || platform == "" {
			return nil, fmt.Errorf("row %d: title and platform are required", row)
		}
		id := strings.ToLower(getNamed(rec, "id"))
		if !validUUID(id) {
			id = newUUID()
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("row %d: duplicate id %s", row, id)
		}
		seen[id] = struct{}{}

		created := now
		if t, ok := parseFlexibleTime(getNamed(rec, "created_at", "added date", "date added")); ok {
			created = t
		}
		updated := created
		if t, ok := parseFlexibleTime(getNamed(rec, "updated_at")); ok {
			updated = t
		}
		item := model.Item{
			ID:               id,
			Title:            title,
			Platform:         platform,
			Region:           model.NormalizeRegion(getNamed(rec, "region")),
			Edition:          model.NormalizeEdition(getNamed(rec, "edition")),
			Completeness:     model.NormalizeCompleteness(getNamed(rec, "completeness", "complete")),
			Notes:            getNamed(rec, "notes"),
			IGDBGameID:       parseInt64(getNamed(rec, "igdb_game_id")),
			IGDBPlatformID:   parseInt64(getNamed(rec, "igdb_platform_id")),
			Barcode:          parseBarcode(getNamed(rec, "barcode", "upc", "ean")),
			ManualPriceCents: parseDollars(getNamed(rec, "manual_price")),
			CreatedAt:        created,
			UpdatedAt:        updated,
		}
		found := map[string]string{}
		for _, key := range []string{"artist", "label", "catalog_number", "released", "director", "disc_region"} {
			if v := getNamed(rec, key); v != "" {
				found[key] = v
			}
		}
		if len(found) > 0 {
			item.Details, _ = json.Marshal(found)
		}
		if catalog, id := getNamed(rec, "catalog"), getNamed(rec, "catalog_id"); catalog != "" && id != "" {
			item.Catalog, item.CatalogID = &catalog, &id
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("csv has no rows")
	}
	return items, nil
}

func parseFlexibleTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := model.ParseTime(s); err == nil && !t.IsZero() {
		return t, true
	}
	for _, layout := range []string{
		"Jan 02, 2006",
		"Jan 2, 2006",
		"January 2, 2006",
		"2006-01-02",
		"01/02/2006",
		"1/2/2006",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return model.TimeUTC(t), true
		}
	}
	return time.Time{}, false
}

func parseBarcode(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return nil
	}
	return &out
}

func parseDollars(s string) *int {
	s = strings.NewReplacer("$", "", ",", "").Replace(s)
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || !(f >= 0 && f <= 1_000_000) {
		return nil
	}
	cents := int(f*100 + 0.5)
	return &cents
}

func parseInt64(s string) *int64 {
	if s == "" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false
			}
		}
	}
	return true
}

func newUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	hx := fmt.Sprintf("%x", b)
	return hx[0:8] + "-" + hx[8:12] + "-" + hx[12:16] + "-" + hx[16:20] + "-" + hx[20:32]
}
