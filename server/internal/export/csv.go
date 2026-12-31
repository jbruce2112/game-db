package export

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"slices"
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

// musicColumns follow the others in an export of albums. The rest of what a
// catalog knows comes back from its id.
var musicColumns = []string{"artist", "label", "catalog_number", "released", "catalog", "catalog_id"}

// movieColumns are the same for movies. What a catalog says about the films isn't
// exported, because it may only be kept for a limited time.
var movieColumns = []string{"released", "director", "disc_region", "catalog", "catalog_id"}

func LibraryCSV(kind string, items []model.Item) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	w := csv.NewWriter(&buf)
	header := csvHeader
	if kind == model.KindMusic {
		header = append(slices.Clone(header), musicColumns...)
	}
	if kind == model.KindMovie {
		header = append(slices.Clone(header), movieColumns...)
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, it := range items {
		row := []string{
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
		}
		if kind == model.KindMusic {
			d := it.Album()
			row = append(row, d.Artist, d.Label, d.CatalogNumber, d.Released, deref(it.Catalog), deref(it.CatalogID))
		}
		if kind == model.KindMovie {
			d := it.Movie()
			row = append(row, d.Released, d.Director, d.DiscRegion, deref(it.Catalog), deref(it.CatalogID))
		}
		if err := w.Write(row); err != nil {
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
		name = "games"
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
