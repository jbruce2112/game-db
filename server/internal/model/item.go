package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

const CompletenessUnknown = "unknown"
const CompletenessLoose = "loose"
const CompletenessCIB = "cib"
const CompletenessNew = "new"

// Kinds are the libraries an item can belong to.
const (
	KindGame  = "game"
	KindMusic = "music"
	KindMovie = "movie"
)

// Kinds lists every library.
var Kinds = []string{KindGame, KindMusic, KindMovie}

func ValidKind(s string) bool { return slices.Contains(Kinds, s) }

type Item struct {
	ID string `json:"id"`
	// Kind is fixed when the item is added. Empty means a game, as in JSON from a
	// client too old to know the field.
	Kind           string  `json:"kind"`
	Title          string  `json:"title"`
	Platform       string  `json:"platform"`
	IGDBPlatformID *int64  `json:"igdb_platform_id"`
	Region         *string `json:"region"`
	// Edition names the release when it isn't the standard one, such as
	// "Collector's Edition".
	Edition *string `json:"edition"`
	// EditionOmitted is ManualPriceOmitted for Edition.
	EditionOmitted bool    `json:"-"`
	Completeness   string  `json:"completeness"`
	Notes          string  `json:"notes"`
	IGDBGameID     *int64  `json:"igdb_game_id"`
	CoverID        *string `json:"cover_id"`
	CoverURL       *string `json:"cover_url,omitempty"`
	BoxCoverID     *string `json:"box_cover_id"`
	BoxCoverURL    *string `json:"box_cover_url,omitempty"`
	// BoxArtWaiting is true while a search for box art still has places to look.
	BoxArtWaiting bool    `json:"box_art_waiting,omitempty"`
	Barcode       *string `json:"barcode"`
	// ManualPriceCents is entered by hand and replaces the market price.
	ManualPriceCents *int `json:"manual_price_cents"`
	// ManualPriceOmitted marks JSON from a client too old to know the field, so
	// its edits don't erase the price.
	ManualPriceOmitted bool `json:"-"`
	// Catalog and CatalogID say where an item other than a game was looked up.
	Catalog   *string `json:"catalog"`
	CatalogID *string `json:"catalog_id"`
	// CatalogOmitted is ManualPriceOmitted for Catalog and CatalogID.
	CatalogOmitted bool `json:"-"`
	// Details is a JSON object of what only this kind has, such as tracks.
	Details json.RawMessage `json:"details"`
	// DetailsOmitted is ManualPriceOmitted for Details.
	DetailsOmitted bool       `json:"-"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	DeletedAt      *time.Time `json:"deleted_at"`
	SyncSeq        int64      `json:"sync_seq"`
	Value          *Value     `json:"value,omitempty"`
}

func (it *Item) UnmarshalJSON(data []byte) error {
	type plain Item
	aux := struct {
		*plain
		ManualPriceCents json.RawMessage `json:"manual_price_cents"`
		Edition          json.RawMessage `json:"edition"`
		Catalog          json.RawMessage `json:"catalog"`
		Details          json.RawMessage `json:"details"`
	}{plain: (*plain)(it)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if it.Kind != "" && !ValidKind(it.Kind) {
		return fmt.Errorf("unknown kind %q", it.Kind)
	}
	it.CatalogOmitted = aux.Catalog == nil
	it.Catalog = nil
	if !it.CatalogOmitted {
		if err := json.Unmarshal(aux.Catalog, &it.Catalog); err != nil {
			return fmt.Errorf("catalog must be text")
		}
	}
	it.DetailsOmitted = aux.Details == nil
	it.Details = nil
	if !it.DetailsOmitted && string(aux.Details) != "null" {
		if aux.Details[0] != '{' {
			return fmt.Errorf("details must be an object")
		}
		it.Details = aux.Details
	}
	it.EditionOmitted = aux.Edition == nil
	it.Edition = nil
	if !it.EditionOmitted {
		var edition *string
		if err := json.Unmarshal(aux.Edition, &edition); err != nil {
			return fmt.Errorf("edition must be text")
		}
		if edition != nil {
			it.Edition = NormalizeEdition(*edition)
		}
	}
	it.ManualPriceOmitted = aux.ManualPriceCents == nil
	it.ManualPriceCents = nil
	if it.ManualPriceOmitted {
		return nil
	}
	var err error
	it.ManualPriceCents, err = ParseManualPrice(aux.ManualPriceCents)
	return err
}

func (it Item) IsGame() bool { return it.Kind == "" || it.Kind == KindGame }

const maxManualPriceCents = 100_000_000

// ParseManualPrice reads a price in cents; null clears it.
func ParseManualPrice(raw json.RawMessage) (*int, error) {
	var cents *int
	if err := json.Unmarshal(raw, &cents); err != nil {
		return nil, fmt.Errorf("manual_price_cents must be a whole number of cents")
	}
	if cents != nil && (*cents < 0 || *cents > maxManualPriceCents) {
		return nil, fmt.Errorf("manual_price_cents is out of range")
	}
	return cents, nil
}

// Value is a market snapshot (eBay asking prices, or PriceCharting if configured).
// Server-derived; not stored on the item row.
type Value struct {
	PCID        string `json:"pc_id"`
	ProductName string `json:"product_name"`
	ConsoleName string `json:"console_name"`
	URL         string `json:"url"`
	Source      string `json:"source,omitempty"`
	Listings    int    `json:"listings,omitempty"`
	LooseCents  *int   `json:"loose_cents,omitempty"`
	CIBCents    *int   `json:"cib_cents,omitempty"`
	NewCents    *int   `json:"new_cents,omitempty"`
}

func NormalizeCompleteness(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case CompletenessLoose, CompletenessCIB, CompletenessNew:
		return strings.ToLower(s)
	default:
		return CompletenessUnknown
	}
}

func NormalizeRegion(s string) *string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "us", "usa", "united states", "ntsc", "ntsc-u", "ntscu":
		v := "us"
		return &v
	case "eu", "europe", "pal", "uk", "united kingdom":
		v := "eu"
		return &v
	case "jp", "japan", "ntsc-j", "ntscj":
		v := "jp"
		return &v
	case "au", "australia":
		v := "au"
		return &v
	case "other", "all", "world", "worldwide":
		v := "other"
		return &v
	default:
		return nil
	}
}

const maxEditionLength = 100

// NormalizeEdition tidies an edition name. The standard release is nil.
func NormalizeEdition(s string) *string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxEditionLength {
		s = strings.TrimSpace(string(r[:maxEditionLength]))
	}
	switch strings.ToLower(s) {
	case "", "standard", "standard edition", "standard release", "regular edition":
		return nil
	}
	return &s
}

func CoverURL(coverID *string) *string {
	if coverID == nil || *coverID == "" {
		return nil
	}
	u := "/v1/covers/" + *coverID
	return &u
}

func TimeUTC(t time.Time) time.Time {
	return t.UTC().Truncate(time.Second)
}

func ParseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return TimeUTC(t), nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

func FormatTime(t time.Time) string {
	return TimeUTC(t).Format(time.RFC3339)
}
