package export

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"time"

	"game-db/internal/model"
)

var csvHeader = []string{
	"id",
	"title",
	"platform",
	"region",
	"completeness",
	"notes",
	"igdb_game_id",
	"igdb_platform_id",
	"barcode",
	"created_at",
	"updated_at",
	"manual_price",
	"edition",
}

func LibraryCSV(items []model.Item) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	w := csv.NewWriter(&buf)
	if err := w.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, it := range items {
		if err := w.Write([]string{
			it.ID,
			it.Title,
			it.Platform,
			deref(it.Region),
			it.Completeness,
			it.Notes,
			fmtInt(it.IGDBGameID),
			fmtInt(it.IGDBPlatformID),
			deref(it.Barcode),
			model.FormatTime(it.CreatedAt),
			model.FormatTime(it.UpdatedAt),
			fmtDollars(it.ManualPriceCents),
			deref(it.Edition),
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func Filename(kind string, now time.Time) string {
	name := map[string]string{model.KindMusic: "music", model.KindMovie: "movies"}[kind]
	if name == "" {
		name = "game-db"
	}
	return fmt.Sprintf("%s-%s.csv", name, now.UTC().Format("2006-01-02"))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func fmtDollars(cents *int) string {
	if cents == nil {
		return ""
	}
	return fmt.Sprintf("%d.%02d", *cents/100, *cents%100)
}

func fmtInt(n *int64) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("%d", *n)
}
