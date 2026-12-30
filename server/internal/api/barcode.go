package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/igdb"
	"game-db/internal/model"
	"game-db/internal/store"
)

type barcodeSearchResponse struct {
	Barcode      string            `json:"barcode"`
	ProductTitle string            `json:"product_title"`
	Query        string            `json:"query"`
	Source       string            `json:"source"`
	Platform     string            `json:"platform,omitempty"`
	PlatformHint string            `json:"platform_hint,omitempty"`
	Edition      string            `json:"edition,omitempty"`
	Region       string            `json:"region,omitempty"`
	LookupError  string            `json:"lookup_error,omitempty"`
	Games        []igdb.Game       `json:"games"`
	Owned        []store.OwnedCopy `json:"owned"`
}

func (h *Handler) searchBarcode(w http.ResponseWriter, r *http.Request) {
	code, err := barcode.Normalize(r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	variants := barcode.Variants(code)
	owned, err := h.store.ListByBarcodes(r.Context(), variants)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	out := barcodeSearchResponse{
		Barcode: code,
		Games:   []igdb.Game{},
		Owned:   owned,
	}

	cached, ok, err := h.store.GetBarcodeCache(r.Context(), variants)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	useCache := ok && cached.Found
	if useCache {
		out.ProductTitle = cached.ProductTitle
		out.Source = cached.Source
		if out.Source == "" && cached.Found {
			out.Source = "cache"
		}
	} else {
		p, lerr := h.lookupProduct(r.Context(), variants)
		if lerr != nil {
			out.LookupError = lerr.Error()
		} else if p.Title != "" {
			out.ProductTitle = p.Title
			out.Source = p.Source
			if p.Source == "upcitemdb" {
				_ = h.store.SaveBarcodeCheck(r.Context(), code, p.Title, p.Images)
			}
		}
		_ = h.store.PutBarcodeCache(r.Context(), store.BarcodeCache{
			Barcode:      code,
			ProductTitle: out.ProductTitle,
			Query:        barcode.SearchQuery(out.ProductTitle),
			Source:       out.Source,
			Found:        out.ProductTitle != "",
		})
	}
	if out.ProductTitle != "" {
		out.Query = barcode.SearchQuery(out.ProductTitle)
	}
	out.PlatformHint = barcode.PlatformHint(out.ProductTitle)
	out.Platform = barcode.PlatformDisplay(out.ProductTitle)
	out.Edition = barcode.EditionName(out.ProductTitle)
	out.Region = barcode.RegionNamed(out.ProductTitle)
	if out.Region == "" {
		out.Region = copyRegion(model.Item{Barcode: &code})
	}
	if len(owned) > 0 && owned[0].Region != "" {
		out.Region = owned[0].Region
	}
	if len(owned) > 0 && owned[0].Edition != "" {
		out.Edition = owned[0].Edition
	}

	if out.ProductTitle != "" && h.igdb != nil && h.cfg.IGDBConfigured() {
		games, err := h.searchIGDBFallbacks(r, out.ProductTitle)
		if err != nil {
			if out.LookupError == "" {
				out.LookupError = err.Error()
			}
		} else {
			out.Games = rankGames(games, out.Query, out.PlatformHint)
		}
		if cached.IGDBGameID != nil {
			out.Games = prependGame(out.Games, r, h, *cached.IGDBGameID)
		}
	}

	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) lookupProduct(ctx context.Context, codes []string) (barcode.Product, error) {
	if h.productLookup != nil {
		return h.productLookup(ctx, codes)
	}
	return barcode.Lookup(ctx, barcode.HTTPClient(), codes)
}

func prependGame(games []igdb.Game, r *http.Request, h *Handler, id int64) []igdb.Game {
	g, err := h.igdb.Game(r.Context(), id)
	if err != nil {
		return games
	}
	out := []igdb.Game{g}
	for _, existing := range games {
		if existing.ID == g.ID {
			continue
		}
		out = append(out, existing)
	}
	return out
}

// barcodeSearchTime bounds the IGDB searches for one scan, since the phone waits
// 20 seconds in all and the barcode lookup comes first.
const barcodeSearchTime = 6 * time.Second

// searchIGDBFallbacks searches for a shop's title, then for shorter forms of it,
// until a game fits the title and its console. Any other game it finds on the way
// is kept as a suggestion, but doesn't end the search.
func (h *Handler) searchIGDBFallbacks(r *http.Request, productTitle string) ([]igdb.Game, error) {
	query, hint := barcode.SearchQuery(productTitle), barcode.PlatformHint(productTitle)
	pid := h.hintedPlatform(r.Context(), hint)
	deadline := time.Now().Add(barcodeSearchTime)
	var last error
	seen := map[int64]struct{}{}
	var out []igdb.Game
	// search reports whether a game that fits has been found.
	search := func(q string, platform int64) bool {
		games, err := h.igdb.SearchGames(r.Context(), q, platform)
		if err != nil {
			last = err
			return false
		}
		found := false
		for _, g := range games {
			if _, ok := seen[g.ID]; !ok {
				seen[g.ID] = struct{}{}
				out = append(out, g)
			}
			found = found || barcode.Fits(g.Name, query) && (pid == 0 || onPlatform(g, pid))
		}
		return found
	}
	for _, q := range barcode.SearchQueries(productTitle) {
		// IGDB returns 25 games at most, so a long series can crowd out the one
		// on this console.
		if pid > 0 && search(q, pid) {
			break
		}
		if search(q, 0) {
			break
		}
		if len(out) > 0 && (anyFits(out, query) || time.Now().After(deadline)) {
			break
		}
	}
	if len(out) == 0 && last != nil {
		return nil, last
	}
	return out, nil
}

// hintedPlatform is the IGDB id of the console a shop's title names, or 0.
func (h *Handler) hintedPlatform(ctx context.Context, hint string) int64 {
	if hint == "" {
		return 0
	}
	plats, err := h.store.ListPlatforms(ctx)
	if err != nil {
		h.log.Warn("barcode platforms", "err", err)
	}
	if id := igdb.MatchPlatformID(hint, toIGDBPlatforms(plats)); id != nil {
		return *id
	}
	return 0
}

func onPlatform(g igdb.Game, id int64) bool {
	for _, p := range g.Platforms {
		if p.ID == id {
			return true
		}
	}
	return false
}

func anyFits(games []igdb.Game, query string) bool {
	for _, g := range games {
		if barcode.Fits(g.Name, query) {
			return true
		}
	}
	return false
}

// rankGames puts the best match first. Games that fit the title and are on the
// console it names come before the rest, even one with exactly that name: a vague
// "The Legend of Zelda" for Switch 2 isn't the NES game.
func rankGames(games []igdb.Game, query, hint string) []igdb.Game {
	console := barcode.ConsoleKey(hint)
	fits := func(g igdb.Game) bool {
		if hint == "" || !barcode.Fits(g.Name, query) {
			return false
		}
		for _, p := range g.Platforms {
			if barcode.ConsoleKey(p.Name) == console {
				return true
			}
		}
		return false
	}
	sort.SliceStable(games, func(i, j int) bool {
		if a, b := fits(games[i]), fits(games[j]); a != b {
			return a
		}
		return barcode.NameScore(games[i].Name, query, platformNames(games[i]), hint) >
			barcode.NameScore(games[j].Name, query, platformNames(games[j]), hint)
	})
	return games
}

func platformNames(g igdb.Game) []string {
	out := make([]string, 0, len(g.Platforms))
	for _, p := range g.Platforms {
		out = append(out, p.Name)
	}
	return out
}

func parseBarcodePtr(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil, nil
	}
	code, err := barcode.Normalize(s)
	if err != nil {
		return nil, err
	}
	return &code, nil
}
