package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"game-db/internal/model"
	"game-db/internal/store"
)

type missingRegion struct {
	Game reviewGame `json:"game"`
	// Suggestion is empty when the barcode doesn't tell, or its suggestion was
	// turned down before.
	Suggestion string `json:"suggestion"`
	// Reason is "listing" or "barcode", as for barcodeSuggestion.
	Reason string `json:"reason,omitempty"`
}

// missingRegions lists the games without a region, with the one each probably has.
// It uses only what is already known, so it asks no catalog.
func (h *Handler) missingRegions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	fail := func(err error) { writeErr(w, http.StatusInternalServerError, err.Error()) }
	items, err := h.store.List(ctx, store.ListFilter{Region: store.RegionUnset})
	if err != nil {
		fail(err)
		return
	}
	checks, err := h.store.BarcodeChecks(ctx)
	if err != nil {
		fail(err)
		return
	}
	dismissed, err := h.store.BarcodeDismissals(ctx)
	if err != nil {
		fail(err)
		return
	}
	out := make([]missingRegion, 0, len(items))
	for _, it := range items {
		row := missingRegion{Game: toReviewGame(it)}
		s := regionSuggestion(it, checks[itemBarcode(it)].ProductTitle)
		if s.Value != "" && !dismissed[store.BarcodeDismissal{ItemID: it.ID, Kind: s.Kind, Value: s.Value}] {
			row.Suggestion, row.Reason = s.Value, s.Reason
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": out})
}

// fillRegions sets the region of many games at once. One that has a region by now,
// or was deleted, is skipped.
func (h *Handler) fillRegions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Regions map[string]string `json:"regions"` // by item id
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	regions := make(map[string]*string, len(body.Regions))
	for raw, name := range body.Regions {
		id, err := parseID(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if regions[id] = model.NormalizeRegion(name); regions[id] == nil {
			writeErr(w, http.StatusBadRequest, "unknown region")
			return
		}
	}
	updated, skipped := 0, 0
	for id, region := range regions {
		item, err := h.store.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (item.DeletedAt != nil || text(item.Region) != "")) {
			skipped++
			continue
		}
		if err == nil {
			before := item
			item.Region = region
			err = h.dropStaleArt(ctx, before, &item)
		}
		if err == nil {
			item.UpdatedAt = model.TimeUTC(time.Now())
			_, err = h.store.Replace(ctx, item)
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		updated++
	}
	if updated > 0 {
		h.KickPriceBackfill()
		h.KickBoxCoverBackfill()
	}
	writeJSON(w, http.StatusOK, map[string]int{"updated": updated, "skipped": skipped})
}
