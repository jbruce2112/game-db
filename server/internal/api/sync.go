package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"game-db/internal/model"
	"game-db/internal/store"
)

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cursor  int64        `json:"cursor"`
		Changes []model.Item `json:"changes"`
		// Kinds are the libraries the app knows; absent from older apps.
		Kinds []string `json:"kinds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if body.Changes == nil {
		body.Changes = []model.Item{}
	}
	if err := h.namePlatforms(r.Context(), body.Changes); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := h.store.Sync(r.Context(), body.Cursor, body.Changes, time.Now(), body.Kinds...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.attachValues(r.Context(), res.Changes)
	h.attachBoxCoverOnDemand(r.Context(), res.Changes)
	h.KickCoverBackfill()
	h.KickBoxCoverBackfill()
	h.KickPriceBackfill()
	h.KickAlbumFill()
	h.KickMovieFill()
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) KickCoverBackfill() {
	if h.igdb == nil || !h.cfg.IGDBConfigured() || h.coverCooldown.active() {
		return
	}
	if !h.coverBackfillBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer h.coverBackfillBusy.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
		defer cancel()
		h.backfillMissingCovers(ctx)
	}()
}

func (h *Handler) backfillMissingCovers(ctx context.Context) {
	h.refreshPlatformsIfStale(ctx)
	plats, _ := h.store.ListPlatforms(ctx)
	igdbPlats := toIGDBPlatforms(plats)

	items, err := h.store.List(ctx, store.ListFilter{})
	if err != nil {
		h.log.Error("cover backfill list", "err", err)
		return
	}
	misses, err := h.store.IGDBMisses(ctx)
	if err != nil {
		h.log.Error("cover backfill misses", "err", err)
		return
	}
	missing, noIGDB, matched, fetched, inARow := 0, 0, 0, 0, 0
	// fail reports whether to give up on this pass.
	fail := func() bool {
		inARow++
		h.coverCooldown.start(errorCooldown)
		return inARow >= maxBackfillErrors
	}
	for i := range items {
		if ctx.Err() != nil {
			h.log.Warn("cover backfill cancelled", "fetched", fetched, "matched", matched)
			return
		}
		if h.store.CoverExists(ctx, items[i].CoverID) || misses.Has(items[i]) {
			continue
		}
		// A pass can take many minutes, so the copy may have changed since.
		fresh, err := h.store.Get(ctx, items[i].ID)
		if err != nil || fresh.DeletedAt != nil || h.store.CoverExists(ctx, fresh.CoverID) || misses.Has(fresh) {
			continue
		}
		items[i] = fresh
		missing++
		if items[i].IGDBGameID == nil {
			searched := items[i]
			ok, err := h.matchLibraryItem(ctx, &items[i], igdbPlats)
			if err != nil {
				if fail() {
					return
				}
				continue
			}
			if ok {
				matched++
			} else if items[i].Title != searched.Title || items[i].Platform != searched.Platform || items[i].DeletedAt != nil {
				continue // edited during the search
			}
		}
		if items[i].IGDBGameID == nil {
			noIGDB++
			inARow = 0
			if err := h.store.RememberIGDBMiss(ctx, items[i]); err != nil {
				h.log.Warn("igdb miss save", "id", items[i].ID, "err", err)
			}
			continue
		}
		if err := h.ensureCoverFromIGDB(ctx, &items[i]); err != nil {
			if fail() {
				return
			}
			continue
		}
		inARow = 0
		if h.store.CoverExists(ctx, items[i].CoverID) {
			fetched++
		}
		if (matched+fetched)%25 == 0 && (matched+fetched) > 0 {
			h.log.Info("cover backfill progress", "matched", matched, "fetched", fetched, "left", missing-fetched)
		}
	}
	h.log.Info("cover backfill", "items", len(items), "missing", missing, "matched", matched, "no_igdb_id", noIGDB, "fetched", fetched)
}

// pendingCovers counts items whose IGDB match hasn't been tried yet.
func (h *Handler) pendingCovers(ctx context.Context, items []model.Item) int {
	if h.igdb == nil || !h.cfg.IGDBConfigured() || h.coverCooldown.active() {
		return 0
	}
	misses, err := h.store.IGDBMisses(ctx)
	if err != nil {
		h.log.Warn("igdb misses", "err", err)
		return 0
	}
	n := 0
	for _, it := range items {
		if it.IsGame() && it.CoverURL == nil && it.IGDBGameID == nil && !misses.Has(it) {
			n++
		}
	}
	return n
}
