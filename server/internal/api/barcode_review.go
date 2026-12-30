package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/model"
	"game-db/internal/store"
)

const (
	// UPCitemdb allows 6 lookups a minute and 100 a day without a key, which
	// scanning shares. The pass leaves some of both for scans.
	barcodeCheckPace   = 15 * time.Second
	barcodeChecksDaily = 80
	barcodeScanReserve = 15
	// barcodeRecheck is when to ask again about a code no catalog listed.
	barcodeRecheck = 90 * 24 * time.Hour

	barcodeChecksSetting = "barcode_checks"
)

// barcodeChecker is the state of the background pass over the library's barcodes.
type barcodeChecker struct {
	busy atomic.Bool
	pace time.Duration // barcodeCheckPace when zero
	look func(ctx context.Context, code string) (barcode.CheckResult, error)

	mu        sync.Mutex
	waitUntil time.Time
	lastErr   string
}

func (c *barcodeChecker) note(until time.Time, lastErr string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waitUntil, c.lastErr = until, lastErr
}

// KickBarcodeChecks continues looking up barcodes, if that isn't running already:
// those of copies that still need box art, and the whole library's if that was
// turned on.
func (h *Handler) KickBarcodeChecks() {
	if !h.barcodeChecks.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer h.barcodeChecks.busy.Store(false)
		h.runBarcodeChecks(context.Background())
	}()
}

func (h *Handler) runBarcodeChecks(ctx context.Context) {
	c := &h.barcodeChecks
	look, pace := c.look, c.pace
	if look == nil {
		client := barcode.HTTPClient()
		look = func(ctx context.Context, code string) (barcode.CheckResult, error) {
			return barcode.Check(ctx, client, code)
		}
	}
	if pace == 0 {
		pace = barcodeCheckPace
	}
	failed := 0
	for {
		code, err := h.nextBarcode(ctx)
		if err != nil {
			h.log.Error("barcode checks", "err", err)
			return
		}
		if code == "" {
			c.note(time.Time{}, "")
			return
		}
		n, oldest, err := h.store.BarcodeChecksSince(ctx, time.Now().Add(-24*time.Hour))
		if err != nil {
			h.log.Error("barcode checks", "err", err)
			return
		}
		if n >= barcodeChecksDaily {
			// Lookups are counted over a rolling day, so one frees up at a time.
			c.pauseUntil(oldest.Add(24*time.Hour+time.Minute), "")
			continue
		}

		res, err := look(ctx, code)
		var limited *barcode.RateLimitError
		switch {
		case errors.As(err, &limited):
			h.log.Info("barcode checks rate-limited", "until", limited.Until)
			until := limited.Until
			if until.IsZero() {
				until = time.Now().Add(time.Hour)
			}
			c.pauseUntil(until, "")
			continue
		case err != nil:
			h.log.Warn("barcode check", "barcode", code, "err", err)
			wait := 6 * time.Hour
			if failed < 6 {
				wait = 5 * time.Minute << failed
			}
			failed++
			c.pauseUntil(time.Now().Add(wait), "The barcode catalog could not be reached.")
			continue
		}
		failed = 0
		if err := h.store.SaveBarcodeCheck(ctx, code, res.Product.Title, res.Product.Images); err != nil {
			h.log.Error("barcode check save", "err", err)
			return
		}
		if len(res.Product.Images) > 0 {
			h.KickBoxCoverBackfill()
		}
		c.note(time.Time{}, "")
		if res.Remaining >= 0 && res.Remaining <= barcodeScanReserve && time.Until(res.Reset) > pace {
			c.pauseUntil(res.Reset, "")
			continue
		}
		time.Sleep(pace)
	}
}

// pauseUntil sleeps until t, but at least a minute and at most a day.
func (c *barcodeChecker) pauseUntil(t time.Time, lastErr string) {
	d := min(max(time.Until(t), time.Minute), 25*time.Hour)
	c.note(time.Now().Add(d), lastErr)
	time.Sleep(d)
}

// nextBarcode is a code from the library to look up, or "" when there is none.
func (h *Handler) nextBarcode(ctx context.Context) (string, error) {
	on, err := h.store.Setting(ctx, barcodeChecksSetting)
	if err != nil {
		return "", err
	}
	items, err := h.store.List(ctx, store.ListFilter{})
	if err != nil {
		return "", err
	}
	checks, err := h.store.BarcodeChecks(ctx)
	if err != nil {
		return "", err
	}
	matches, err := h.store.BoxMatches(ctx)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if code := itemBarcode(it); code != "" && !checks[code].ImagesKnown && awaitsBarcode(matches[it.ID]) {
			return code, nil
		}
	}
	if on != "on" {
		return "", nil
	}
	for _, it := range items {
		if code := itemBarcode(it); code != "" && !barcodeChecked(checks, code) {
			return code, nil
		}
	}
	return "", nil
}

func barcodeChecked(checks map[string]store.BarcodeCheck, code string) bool {
	c, ok := checks[code]
	return ok && (c.ProductTitle != "" || time.Since(c.CheckedAt) < barcodeRecheck)
}

// itemBarcode is the copy's barcode in lookup form, or "" if it has no usable one.
func itemBarcode(it model.Item) string {
	if it.Barcode == nil {
		return ""
	}
	code, err := barcode.Normalize(*it.Barcode)
	if err != nil {
		return ""
	}
	return code
}

const (
	reviewEdition  = "edition"
	reviewRegion   = "region"
	reviewMismatch = "mismatch"
	reviewTitle    = "title"
	reviewPlatform = "platform"
)

type barcodeSuggestion struct {
	Kind string `json:"kind"`
	// Value is the edition or region to fill in, or the title or platform name to
	// use instead. For a mismatch it is the
	// product the barcode belongs to.
	Value string `json:"value"`
	// Reason is "listing" or "barcode" for a region, and "title" or "platform"
	// for a mismatch.
	Reason string `json:"reason,omitempty"`
}

// reviewer holds what suggestions are based on.
type reviewer struct {
	checks    map[string]store.BarcodeCheck
	dismissed map[store.BarcodeDismissal]bool
	names     map[int64]string // of IGDB games
	platforms platformNamer
}

func (h *Handler) reviewer(ctx context.Context) (rv reviewer, err error) {
	if rv.checks, err = h.store.BarcodeChecks(ctx); err != nil {
		return rv, err
	}
	if rv.dismissed, err = h.store.BarcodeDismissals(ctx); err != nil {
		return rv, err
	}
	if rv.names, err = h.store.IGDBNames(ctx); err != nil {
		return rv, err
	}
	rv.platforms, err = h.platformNamer(ctx)
	return rv, err
}

// suggest compares a copy with its barcode and with the rest of the library. It
// fills in a blank edition or region, and corrects a title that came from a shop's
// listing or a platform that is spelled another way than on other copies.
func (rv reviewer) suggest(it model.Item) []barcodeSuggestion {
	var out []barcodeSuggestion
	add := func(s barcodeSuggestion) bool {
		if s.Value == "" || rv.dismissed[store.BarcodeDismissal{ItemID: it.ID, Kind: s.Kind, Value: s.Value}] {
			return false
		}
		out = append(out, s)
		return true
	}
	code := itemBarcode(it)
	product := rv.checks[code].ProductTitle
	title := it.Title
	if code != "" {
		if why := barcode.Mismatch(it.Title, it.Platform, product); why != "" {
			if add(barcodeSuggestion{Kind: reviewMismatch, Value: product, Reason: why}) {
				return out // the rest would describe the wrong game
			}
		}
		if product != "" {
			matched := ""
			if it.IGDBGameID != nil {
				matched = rv.names[*it.IGDBGameID]
			}
			better := barcode.BetterTitle(it.Title, product, matched)
			if add(barcodeSuggestion{Kind: reviewTitle, Value: better}) {
				title = better
			}
		}
	}
	add(barcodeSuggestion{Kind: reviewPlatform, Value: rv.platforms.respelling(it.Platform)})
	if code == "" {
		return out
	}
	// An edition in the title already says which release this is.
	if it.Edition == nil && barcode.EditionName(title) == "" {
		add(barcodeSuggestion{Kind: reviewEdition, Value: barcode.EditionName(product)})
	}
	if it.Region == nil {
		add(regionSuggestion(it, product))
	}
	return out
}

// regionSuggestion is the region a listing of the copy's barcode names, or else the
// one the number itself points to. Its value is empty when neither says.
func regionSuggestion(it model.Item, product string) barcodeSuggestion {
	if named := barcode.RegionNamed(product); named != "" {
		return barcodeSuggestion{Kind: reviewRegion, Value: named, Reason: "listing"}
	}
	return barcodeSuggestion{Kind: reviewRegion, Value: copyRegion(it), Reason: "barcode"}
}

type reviewGame struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Platform string  `json:"platform"`
	Region   *string `json:"region"`
	Edition  *string `json:"edition"`
	Barcode  *string `json:"barcode"`
	CoverURL *string `json:"cover_url"`
}

func toReviewGame(it model.Item) reviewGame {
	return reviewGame{it.ID, it.Title, it.Platform, it.Region, it.Edition, it.Barcode, it.CoverURL}
}

type reviewEntry struct {
	Game         reviewGame          `json:"game"`
	ProductTitle string              `json:"product_title"`
	Suggestions  []barcodeSuggestion `json:"suggestions"`
}

type barcodeProgress struct {
	Enabled bool `json:"enabled"`
	// Total and Checked count different barcodes, not copies.
	Total     int        `json:"total"`
	Checked   int        `json:"checked"`
	WaitUntil *time.Time `json:"wait_until"`
	Error     string     `json:"error,omitempty"`
}

func (h *Handler) barcodeReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	fail := func(err error) { writeErr(w, http.StatusInternalServerError, err.Error()) }
	items, err := h.store.List(ctx, store.ListFilter{})
	if err != nil {
		fail(err)
		return
	}
	rv, err := h.reviewer(ctx)
	if err != nil {
		fail(err)
		return
	}
	on, err := h.store.Setting(ctx, barcodeChecksSetting)
	if err != nil {
		fail(err)
		return
	}

	entries, noBarcode, notFound := []reviewEntry{}, []reviewGame{}, []reviewGame{}
	progress := barcodeProgress{Enabled: on == "on"}
	seen := map[string]bool{}
	for _, it := range items {
		if s := rv.suggest(it); len(s) > 0 {
			entries = append(entries, reviewEntry{Game: toReviewGame(it), ProductTitle: rv.checks[itemBarcode(it)].ProductTitle, Suggestions: s})
		}
		if it.Barcode == nil || strings.TrimSpace(*it.Barcode) == "" {
			noBarcode = append(noBarcode, toReviewGame(it))
			continue
		}
		code := itemBarcode(it)
		product, done := rv.checks[code].ProductTitle, barcodeChecked(rv.checks, code)
		if code != "" && !seen[code] {
			seen[code] = true
			progress.Total++
			if done {
				progress.Checked++
			}
		}
		if product == "" && (done || code == "") {
			notFound = append(notFound, toReviewGame(it))
		}
	}
	c := &h.barcodeChecks
	c.mu.Lock()
	if progress.Enabled && progress.Checked < progress.Total {
		if c.waitUntil.After(time.Now()) {
			t := c.waitUntil.UTC()
			progress.WaitUntil = &t
		}
		progress.Error = c.lastErr
	}
	c.mu.Unlock()
	h.KickBarcodeChecks()
	writeJSON(w, http.StatusOK, map[string]any{
		"progress":   progress,
		"entries":    entries,
		"no_barcode": noBarcode,
		"not_found":  notFound,
	})
}

// setBarcodeChecks starts or pauses the background pass.
func (h *Handler) setBarcodeChecks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Enabled == nil {
		writeErr(w, http.StatusBadRequest, "enabled is required")
		return
	}
	value := "off"
	if *body.Enabled {
		value = "on"
	}
	if err := h.store.SetSetting(r.Context(), barcodeChecksSetting, value); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.KickBarcodeChecks()
	w.WriteHeader(http.StatusNoContent)
}

// decideBarcodeReview applies or dismisses suggestions for one copy. The client
// sends the values it showed, so nothing else can be applied.
func (h *Handler) decideBarcodeReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Accept  []barcodeSuggestion `json:"accept"`
		Dismiss []barcodeSuggestion `json:"dismiss"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	item, ok := h.liveItem(w, r)
	if !ok {
		return
	}
	edition := ""
	for _, s := range body.Accept {
		switch s.Kind {
		case reviewEdition:
			edition = s.Value
		case reviewRegion, reviewTitle, reviewPlatform:
		default:
			writeErr(w, http.StatusBadRequest, "a wrong match can only be dismissed")
			return
		}
	}
	// IGDB can be slow, so ask before reading the copy that gets saved.
	editionGame := h.editionGame(ctx, item, edition)
	if item, ok = h.liveItem(w, r); !ok {
		return
	}
	rv, err := h.reviewer(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	offered := map[barcodeSuggestion]bool{}
	for _, s := range rv.suggest(item) {
		offered[barcodeSuggestion{Kind: s.Kind, Value: s.Value}] = true
	}
	for _, s := range append(append([]barcodeSuggestion{}, body.Accept...), body.Dismiss...) {
		if !offered[barcodeSuggestion{Kind: s.Kind, Value: s.Value}] {
			writeErr(w, http.StatusConflict, "this game changed since the suggestion was made")
			return
		}
	}

	if len(body.Accept) > 0 {
		before := item
		for _, s := range body.Accept {
			switch s.Kind {
			case reviewEdition:
				item.Edition = model.NormalizeEdition(s.Value)
				if editionGame != nil {
					item.IGDBGameID = editionGame
				}
			case reviewRegion:
				item.Region = model.NormalizeRegion(s.Value)
			case reviewTitle:
				item.Title = s.Value
			case reviewPlatform:
				item.Platform = s.Value
			}
		}
		if err := h.dropStaleArt(ctx, before, &item); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		item.UpdatedAt = model.TimeUTC(time.Now())
		if _, err := h.store.Replace(ctx, item); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.KickPriceBackfill()
		h.KickCoverBackfill()
		h.KickBoxCoverBackfill()
	}
	for _, s := range body.Dismiss {
		if err := h.store.DismissBarcode(ctx, store.BarcodeDismissal{ItemID: item.ID, Kind: s.Kind, Value: s.Value}); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// editionGame is the IGDB entry of an edition of item's game, whose cover shows
// that edition. It is nil when IGDB has none or can't be asked.
func (h *Handler) editionGame(ctx context.Context, item model.Item, edition string) *int64 {
	if edition == "" || item.IGDBGameID == nil || h.igdb == nil || !h.cfg.IGDBConfigured() {
		return nil
	}
	got, err := h.igdb.Versions(ctx, *item.IGDBGameID)
	if err != nil {
		h.log.Warn("barcode review versions", "id", item.ID, "err", err)
		return nil
	}
	for _, v := range got.Versions {
		if strings.EqualFold(v.Edition, edition) {
			id := v.GameID
			return &id
		}
	}
	return nil
}
