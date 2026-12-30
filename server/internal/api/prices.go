package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/ebay"
	"game-db/internal/model"
	"game-db/internal/pricecharting"
	"game-db/internal/store"
)

type priceSource interface {
	ProductByUPC(ctx context.Context, upc string) (pricecharting.Product, error)
	Search(ctx context.Context, q string) ([]pricecharting.Product, error)
}

// priceBackfillTimeout covers a full pass: several throttled eBay calls for each
// of many hundreds of games.
const priceBackfillTimeout = 3 * time.Hour

func (h *Handler) KickPriceBackfill() {
	if !h.cfg.PricesConfigured() || h.priceCooldown.active() {
		return
	}
	if !h.priceBackfillBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer h.priceBackfillBusy.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), priceBackfillTimeout)
		defer cancel()
		h.backfillPrices(ctx)
	}()
}

func (h *Handler) backfillPrices(ctx context.Context) {
	items, err := h.store.List(ctx, store.ListFilter{})
	if err != nil {
		h.log.Error("price backfill list", "err", err)
		return
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	quotes, err := h.store.PriceQuotes(ctx, ids)
	if err != nil {
		h.log.Error("price backfill quotes", "err", err)
		return
	}
	now := time.Now()
	// Games without a usable price go first, then the oldest prices, so a pass
	// that is cut short doesn't leave out the same games every time.
	lastPriced := func(it model.Item) time.Time {
		if q, ok := quotes[it.ID]; ok && q.QueryKey == store.QuoteKey(it) {
			return q.FetchedAt
		}
		return time.Time{}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return lastPriced(items[i]).Before(lastPriced(items[j]))
	})
	missing, fetched, notFound, failed, inARow := 0, 0, 0, 0, 0
	defer func() {
		if failed > 0 && !h.priceCooldown.active() {
			h.priceCooldown.start(errorCooldown)
		}
	}()
	for i := range items {
		if ctx.Err() != nil {
			h.log.Warn("price backfill cancelled", "fetched", fetched)
			return
		}
		key := store.QuoteKey(items[i])
		q, ok := quotes[items[i].ID]
		if ok && !store.QuoteStale(q, key, now) {
			continue
		}
		// A pass can take hours, so the copy may have changed since.
		fresh, err := h.store.Get(ctx, items[i].ID)
		if err != nil || fresh.DeletedAt != nil {
			continue
		}
		if freshKey := store.QuoteKey(fresh); freshKey != key {
			if q, ok, err := h.store.PriceQuote(ctx, fresh.ID); err == nil && ok && !store.QuoteStale(q, freshKey, now) {
				continue
			}
		}
		missing++
		got, err := h.refreshPrice(ctx, fresh)
		if err != nil {
			h.log.Warn("price fetch", "id", items[i].ID, "err", err)
			failed++
			inARow++
			if errors.Is(err, ebay.ErrRateLimited) {
				h.priceCooldown.start(quotaCooldown)
				return
			}
			if inARow >= maxBackfillErrors {
				return
			}
			continue
		}
		inARow = 0
		if got.Status == store.QuoteOK {
			fetched++
		} else {
			notFound++
		}
	}
	h.log.Info("price backfill", "items", len(items), "missing", missing, "fetched", fetched, "not_found", notFound)
}

// attachValues adds cached prices and returns how many items are still waiting
// for a lookup. A price found under other pricing rules, or for the game's
// previous title, is left out: it can be wildly wrong.
func (h *Handler) attachValues(ctx context.Context, items []model.Item) int {
	if len(items) == 0 {
		return 0
	}
	ids := make([]string, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	quotes, err := h.store.PriceQuotes(ctx, ids)
	if err != nil {
		h.log.Warn("price attach", "err", err)
		return 0
	}
	pending := 0
	for i := range items {
		if q, ok := quotes[items[i].ID]; ok && q.QueryKey == store.QuoteKey(items[i]) {
			items[i].Value = q.ToValue()
		} else if items[i].IsGame() {
			pending++
		}
	}
	if !h.cfg.PricesConfigured() || h.priceCooldown.active() {
		return 0
	}
	return pending
}

// fetchPriceSoon looks up a new game's price without holding up the reply.
func (h *Handler) fetchPriceSoon(item model.Item) {
	if !h.cfg.PricesConfigured() || h.priceCooldown.active() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		h.ensurePrice(ctx, &item)
	}()
}

func (h *Handler) ensurePrice(ctx context.Context, item *model.Item) {
	if item == nil || !item.IsGame() || !h.cfg.PricesConfigured() {
		return
	}
	key := store.QuoteKey(*item)
	q, ok, err := h.store.PriceQuote(ctx, item.ID)
	if err != nil {
		h.log.Warn("price get", "id", item.ID, "err", err)
		return
	}
	if ok && !store.QuoteStale(q, key, time.Now()) {
		item.Value = q.ToValue()
		return
	}
	got, err := h.refreshPrice(ctx, *item)
	if err != nil {
		h.log.Warn("price fetch", "id", item.ID, "err", err)
		if ok && q.QueryKey == key {
			item.Value = q.ToValue()
		}
		return
	}
	item.Value = got.ToValue()
}

func (h *Handler) refreshPrice(ctx context.Context, item model.Item) (store.PriceQuote, error) {
	key := store.QuoteKey(item)
	q := store.PriceQuote{
		ItemID:   item.ID,
		QueryKey: key,
		Status:   store.QuoteNotFound,
	}
	prod, err := h.lookupPriceProduct(ctx, item)
	if err != nil {
		return q, err
	}
	if prod.ID != "" {
		q.Status = prod.status()
		q.PCID = prod.ID
		q.ProductName = prod.Name
		q.ConsoleName = prod.Console
		q.URL = prod.URL
		q.Source = prod.Source
		q.Listings = prod.Listings
		q.LooseCents = prod.Loose
		q.CIBCents = prod.CIB
		q.NewCents = prod.New
	}
	if err := h.store.UpsertPriceQuote(ctx, q); err != nil {
		return q, err
	}
	return q, nil
}

type pricedHit struct {
	ID, Name, Console, URL, Source string
	Listings                       int
	Loose, CIB, New                *int
}

func (p pricedHit) status() string {
	switch {
	case p.ID == "":
		return store.QuoteNotFound
	case p.Loose == nil && p.CIB == nil && p.New == nil:
		return store.QuoteInsufficient
	default:
		return store.QuoteOK
	}
}

// lookupPriceProduct prefers eBay, then PriceCharting when eBay has no price.
func (h *Handler) lookupPriceProduct(ctx context.Context, item model.Item) (pricedHit, error) {
	region := copyRegion(item) // the same release that the box art shows
	edition := ""
	if item.Edition != nil {
		edition = *item.Edition
	}
	var none pricedHit
	if h.ebay != nil {
		code := ""
		if item.Barcode != nil {
			code = *item.Barcode
		}
		got, err := h.ebay.Quote(ctx, item.Title, item.Platform, region, edition, code)
		if err != nil {
			return pricedHit{}, err
		}
		hit := pricedHit{
			ID: "ebay", Name: got.Name, Console: got.Console, URL: got.URL,
			Source: "ebay", Listings: got.Listings,
			Loose: got.Loose, CIB: got.CIB, New: got.New,
		}
		if hit.status() == store.QuoteOK {
			return hit, nil
		}
		none = hit
	}
	if h.pc == nil {
		return none, nil
	}
	if item.Barcode != nil && *item.Barcode != "" {
		for _, code := range barcode.Variants(*item.Barcode) {
			p, err := h.pc.ProductByUPC(ctx, code)
			if err != nil {
				return pricedHit{}, err
			}
			if p.ID != "" {
				return pcHit(p), nil
			}
		}
	}
	title := strings.TrimSpace(item.Title + " " + edition)
	hits, err := h.pc.Search(ctx, title)
	if err != nil {
		return pricedHit{}, err
	}
	best, _ := pricecharting.PickBest(hits, title, item.Platform, region)
	if best.ID == "" {
		return none, nil
	}
	return pcHit(best), nil
}

func pcHit(p pricecharting.Product) pricedHit {
	return pricedHit{
		ID: p.ID, Name: p.Name, Console: p.Console, URL: p.URL(),
		Source: "pricecharting", Loose: p.Loose, CIB: p.CIB, New: p.New,
	}
}

type priceCheckResponse struct {
	Title    string       `json:"title"`
	Platform string       `json:"platform"`
	Barcode  string       `json:"barcode,omitempty"`
	Status   string       `json:"status"`
	Value    *model.Value `json:"value"`
}

func (h *Handler) checkPrice(w http.ResponseWriter, r *http.Request) {
	if !h.cfg.PricesConfigured() {
		writeErr(w, http.StatusServiceUnavailable, "pricing is not configured")
		return
	}
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	region := strings.TrimSpace(r.URL.Query().Get("region"))
	edition := r.URL.Query().Get("edition")
	rawCode := strings.TrimSpace(r.URL.Query().Get("barcode"))

	var code *string
	if rawCode != "" {
		normalized, err := barcode.Normalize(rawCode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		code = &normalized
	}
	if title == "" && code == nil {
		writeErr(w, http.StatusBadRequest, "title or barcode is required")
		return
	}

	item := model.Item{Title: title, Platform: platform, Barcode: code, Edition: model.NormalizeEdition(edition)}
	if region != "" {
		if n := model.NormalizeRegion(region); n != nil {
			item.Region = n
		}
	}

	prod, err := h.lookupPriceProduct(r.Context(), item)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	out := priceCheckResponse{
		Title:    title,
		Platform: platform,
		Status:   prod.status(),
	}
	if code != nil {
		out.Barcode = *code
	}
	if prod.ID != "" {
		out.Value = &model.Value{
			PCID:        prod.ID,
			ProductName: prod.Name,
			ConsoleName: prod.Console,
			URL:         prod.URL,
			Source:      prod.Source,
			Listings:    prod.Listings,
			LooseCents:  prod.Loose,
			CIBCents:    prod.CIB,
			NewCents:    prod.New,
		}
	}
	writeJSON(w, http.StatusOK, out)
}
