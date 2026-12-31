package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/export"
	"game-db/internal/igdb"
	"game-db/internal/model"
	"game-db/internal/store"
)

type writeBody struct {
	ID *string `json:"id"`
	// Kind is the library to add to, a game when missing. It can't be changed later.
	Kind           *string `json:"kind"`
	Title          *string `json:"title"`
	Platform       *string `json:"platform"`
	IGDBPlatformID *int64  `json:"igdb_platform_id"`
	Region         *string `json:"region"`
	Edition        *string `json:"edition"`
	Completeness   *string `json:"completeness"`
	Notes          *string `json:"notes"`
	IGDBGameID     *int64  `json:"igdb_game_id"`
	Barcode        *string `json:"barcode"`
	// Catalog and CatalogID link a new item to where it was looked up.
	Catalog   *string `json:"catalog"`
	CatalogID *string `json:"catalog_id"`
	// Details is added to what an item has; an empty value removes its key.
	Details json.RawMessage `json:"details"`
	// CheckOwned refuses to add a copy like one already in the library.
	CheckOwned bool `json:"check_owned"`
	// Absent leaves the price alone; null clears it.
	ManualPriceCents json.RawMessage `json:"manual_price_cents"`
	CreatedAt        *string         `json:"created_at"`
	UpdatedAt        *string         `json:"updated_at"`
}

// kindParam reads which library a request is for. Without one it is the games,
// as for clients from before there were others.
func kindParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		return model.KindGame, true
	}
	if !model.ValidKind(kind) {
		writeErr(w, http.StatusBadRequest, "unknown kind")
		return "", false
	}
	return kind, true
}

func (h *Handler) listLibrary(w http.ResponseWriter, r *http.Request) {
	kind, ok := kindParam(w, r)
	if !ok {
		return
	}
	items, err := h.store.List(r.Context(), store.ListFilter{
		Kind:     kind,
		Platform: r.URL.Query().Get("platform"),
		Region:   r.URL.Query().Get("region"),
		Query:    r.URL.Query().Get("q"),
		Sort:     r.URL.Query().Get("sort"),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	pricesPending := h.attachValues(r.Context(), items)
	boxesPending := h.attachBoxCoverOnDemand(r.Context(), items)
	coversPending := h.pendingCovers(r.Context(), items)
	if kind == model.KindMusic && !h.albumFill.active() {
		waiting, err := h.unfilled(r.Context(), items)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		coversPending = len(waiting)
	}
	if kind == model.KindMovie && h.movies != nil && !h.movieFill.active() {
		waiting, err := h.moviesToFill(r.Context(), items)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		coversPending = len(waiting)
	}
	h.KickCoverBackfill()
	h.KickBoxCoverBackfill()
	h.KickPriceBackfill()
	h.KickBarcodeChecks()
	h.KickAlbumFill()
	h.KickMovieFill()
	writeJSON(w, http.StatusOK, map[string]any{
		"items":          items,
		"covers_pending": coversPending,
		"boxes_pending":  boxesPending,
		"prices_pending": pricesPending,
	})
}

func (h *Handler) libraryCover(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	item, err := h.store.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && item.DeletedAt != nil) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.store.CoverExists(r.Context(), item.CoverID) {
		if misses, err := h.store.IGDBMisses(r.Context()); err == nil && !misses.Has(item) {
			_ = h.ensureCoverFromIGDB(r.Context(), &item)
		}
	}
	if !h.store.CoverExists(r.Context(), item.CoverID) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	h.serveCoverFile(w, r, *item.CoverID)
}

func (h *Handler) serveCoverFile(w http.ResponseWriter, r *http.Request, coverID string) {
	ct, path, err := h.store.GetCover(r.Context(), coverID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	// The address belongs to the copy, whose art can change at any time.
	w.Header().Set("Cache-Control", "private, no-cache")
	if st, err := os.Stat(path); err == nil {
		w.Header().Set("ETag", fmt.Sprintf(`"%s-%d"`, coverID, st.ModTime().UnixNano()))
	}
	http.ServeFile(w, r, path)
}

func (h *Handler) ensureCoverFromIGDB(ctx context.Context, item *model.Item) error {
	if item == nil || h.store.CoverExists(ctx, item.CoverID) {
		return nil
	}
	if h.igdb == nil || !h.cfg.IGDBConfigured() || !item.IsGame() || item.IGDBGameID == nil {
		return nil
	}
	chI, loaded := h.coverInflight.LoadOrStore(item.ID, make(chan struct{}))
	ch := chI.(chan struct{})
	if loaded {
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
		if fresh, err := h.store.Get(ctx, item.ID); err == nil {
			*item = fresh
		}
		return nil
	}
	defer func() {
		close(ch)
		h.coverInflight.Delete(item.ID)
	}()
	before := ""
	if item.CoverID != nil {
		before = *item.CoverID
	}
	h.log.Info("cover fetch", "id", item.ID, "igdb", *item.IGDBGameID)
	if err := h.attachCoverFromIGDBCtx(ctx, item); err != nil {
		return err
	}
	if item.CoverID == nil || !h.store.CoverExists(ctx, item.CoverID) {
		return nil
	}
	if *item.CoverID != before {
		if err := h.saveIGDBCover(ctx, item); err != nil {
			h.log.Warn("cover set id", "id", item.ID, "err", err)
		}
	}
	return nil
}

func (h *Handler) clearCache(w http.ResponseWriter, r *http.Request) {
	out, err := h.store.ClearDerivedCache(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.coverCooldown.reset()
	h.boxCooldown.reset()
	h.priceCooldown.reset()
	h.KickCoverBackfill()
	h.KickBoxCoverBackfill()
	h.KickPriceBackfill()
	h.albumFill.reset()
	h.movieFill.reset()
	h.KickAlbumFill()
	h.KickMovieFill()
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) importLibraryCSV(w http.ResponseWriter, r *http.Request) {
	kind, ok := kindParam(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "could not read body")
		return
	}
	items, err := export.ParseLibraryCSV(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if kind == model.KindGame {
		// These columns mean something else in a list of games, if they are there.
		for i := range items {
			items[i].Catalog, items[i].CatalogID, items[i].Details = nil, nil, nil
		}
	}
	if kind == model.KindGame {
		h.assignImportPlatforms(r.Context(), items)
	}
	if err := h.store.ReplaceAll(r.Context(), kind, items); errors.Is(err, store.ErrOtherLibrary) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.KickCoverBackfill()
	h.KickBoxCoverBackfill()
	h.KickAlbumFill()
	h.KickMovieFill()
	writeJSON(w, http.StatusOK, map[string]any{"imported": len(items)})
}

func (h *Handler) assignImportPlatforms(ctx context.Context, items []model.Item) {
	h.refreshPlatformsIfStale(ctx)
	plats, err := h.store.ListPlatforms(ctx)
	if err != nil {
		return
	}
	igdbPlats := toIGDBPlatforms(plats)
	for i := range items {
		if items[i].IGDBPlatformID != nil {
			continue
		}
		items[i].IGDBPlatformID = igdb.MatchPlatformID(items[i].Platform, igdbPlats)
	}
}

func (h *Handler) attachCoverFromIGDBCtx(ctx context.Context, item *model.Item) error {
	if h.igdb == nil || item.IGDBGameID == nil {
		return nil
	}
	game, err := h.igdb.Game(ctx, *item.IGDBGameID)
	if err != nil {
		h.log.Warn("cover igdb game", "id", item.ID, "igdb", *item.IGDBGameID, "err", err)
		return err
	}
	if game.CoverImageID == "" {
		return h.store.RememberIGDBMiss(ctx, *item)
	}
	if err := h.cacheCover(ctx, item, game.CoverImageID); err != nil {
		h.log.Warn("cover cache", "id", item.ID, "err", err)
		return err
	}
	return nil
}

func (h *Handler) exportLibraryCSV(w http.ResponseWriter, r *http.Request) {
	kind, ok := kindParam(w, r)
	if !ok {
		return
	}
	items, err := h.store.List(r.Context(), store.ListFilter{
		Kind:     kind,
		Platform: r.URL.Query().Get("platform"),
		Region:   r.URL.Query().Get("region"),
		Query:    r.URL.Query().Get("q"),
		Sort:     r.URL.Query().Get("sort"),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := export.LibraryCSV(kind, items)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := export.Filename(kind, time.Now())
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (h *Handler) getLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	item, err := h.store.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && item.DeletedAt != nil) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.ensurePrice(r.Context(), &item)
	h.decorateBoxCover(r.Context(), &item)
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) createLibrary(w http.ResponseWriter, r *http.Request) {
	var body writeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	now := model.TimeUTC(time.Now())
	item := model.Item{
		Kind:         model.KindGame,
		Completeness: model.CompletenessUnknown,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if body.Kind != nil && *body.Kind != "" {
		if !model.ValidKind(*body.Kind) {
			writeErr(w, http.StatusBadRequest, "unknown kind")
			return
		}
		item.Kind = *body.Kind
	}
	if body.ID != nil && *body.ID != "" {
		id, err := parseID(*body.ID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid id")
			return
		}
		item.ID = id
		// A client that never saw the reply sends the same id again.
		if h.replyExisting(w, r, id) {
			return
		}
	} else {
		item.ID = newID()
	}
	if body.CreatedAt != nil {
		if t, err := model.ParseTime(*body.CreatedAt); err == nil && !t.IsZero() {
			item.CreatedAt = t
		}
	}
	if body.UpdatedAt != nil {
		if t, err := model.ParseTime(*body.UpdatedAt); err == nil && !t.IsZero() {
			item.UpdatedAt = t
		}
	}
	if body.Notes != nil {
		item.Notes = *body.Notes
	}
	if body.Barcode != nil {
		code, err := parseBarcodePtr(body.Barcode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		item.Barcode = code
	}
	if body.ManualPriceCents != nil {
		cents, err := model.ParseManualPrice(body.ManualPriceCents)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		item.ManualPriceCents = cents
	}
	if body.Completeness != nil {
		item.Completeness = model.NormalizeCompleteness(*body.Completeness)
	}
	if body.Region != nil {
		item.Region = model.NormalizeRegion(*body.Region)
	}
	if body.Edition != nil {
		item.Edition = model.NormalizeEdition(*body.Edition)
	}
	if err := checkCatalog(&item, body.Catalog, body.CatalogID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !mergeDetails(w, &item, body.Details) {
		return
	}
	if item.IsGame() && body.IGDBPlatformID != nil {
		item.IGDBPlatformID = body.IGDBPlatformID
	}

	if item.IsGame() && body.IGDBGameID != nil && h.cfg.IGDBConfigured() {
		if err := h.snapshotFromIGDB(r, &item, *body.IGDBGameID, body); err != nil {
			h.log.Error("igdb snapshot", "err", err)
			writeErr(w, http.StatusBadGateway, "IGDB lookup failed")
			return
		}
	}

	if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
		item.Title = strings.TrimSpace(*body.Title)
	}
	if body.Platform != nil && strings.TrimSpace(*body.Platform) != "" {
		item.Platform = strings.TrimSpace(*body.Platform)
	}
	if item.Title == "" || item.Platform == "" {
		writeErr(w, http.StatusBadRequest, "title and platform are required")
		return
	}
	if item.IsGame() {
		switch item.Completeness {
		case model.CompletenessLoose, model.CompletenessCIB, model.CompletenessNew:
		default:
			writeErr(w, http.StatusBadRequest, "completeness is required")
			return
		}
		namer, err := h.platformNamer(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		item.Platform = namer.name(item.Platform)
	}
	if body.CheckOwned {
		owned, err := h.sameCopies(r.Context(), item)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(owned) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "already in the library", "owned": owned})
			return
		}
	}

	out, err := h.store.Insert(r.Context(), item)
	if err != nil {
		// The first try may have finished while this repeat was running.
		if h.replyExisting(w, r, item.ID) {
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if out.Barcode != nil && out.IGDBGameID != nil {
		_ = h.store.RememberBarcodeGame(r.Context(), *out.Barcode, *out.IGDBGameID)
	}
	if out.IsGame() {
		h.fetchPriceSoon(out)
		h.KickBoxCoverBackfill()
	}
	if out.CatalogID != nil {
		h.KickAlbumFill()
		h.KickMovieFill()
	}
	h.decorateBoxCover(r.Context(), &out)
	writeJSON(w, http.StatusCreated, out)
}

// sameCopies finds copies in the library that item would duplicate: the same
// barcode, or the same game, platform, edition, and region. Only item's own
// library is searched.
func (h *Handler) sameCopies(ctx context.Context, item model.Item) ([]store.OwnedCopy, error) {
	items, err := h.store.List(ctx, store.ListFilter{Kind: item.Kind})
	if err != nil {
		return nil, err
	}
	code, console := itemBarcode(item), barcode.ConsoleKey(item.Platform)
	out := []store.OwnedCopy{}
	for _, it := range items {
		sameGame := barcode.SameSpelling(it.Title, item.Title) ||
			it.IGDBGameID != nil && item.IGDBGameID != nil && *it.IGDBGameID == *item.IGDBGameID
		// A copy without a region may be the same one.
		sameRegion := it.Region == nil || item.Region == nil || *it.Region == *item.Region
		if item.Kind == model.KindMusic {
			sameGame = sameGame && sameArtist(it, item)
		}
		if item.Kind == model.KindMovie && it.CatalogID != nil && item.CatalogID != nil {
			// There are two films called Dune, and a set can be renamed.
			sameGame = *it.CatalogID == *item.CatalogID
		}
		if code != "" && itemBarcode(it) == code ||
			sameGame && sameRegion && barcode.ConsoleKey(it.Platform) == console && barcode.SameSpelling(text(it.Edition), text(item.Edition)) {
			out = append(out, ownedCopy(it))
		}
	}
	return out, nil
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ownedCopy(it model.Item) store.OwnedCopy {
	return store.OwnedCopy{ID: it.ID, Title: it.Title, Platform: it.Platform, Region: text(it.Region), Edition: text(it.Edition),
		Artist: it.Album().Artist, CatalogID: text(it.CatalogID)}
}

// sameArtist tells apart albums of one name. Two pressings of the same album are
// different things to own, unless one of them doesn't say which it is.
func sameArtist(a, b model.Item) bool {
	if a.CatalogID != nil && b.CatalogID != nil {
		return *a.CatalogID == *b.CatalogID
	}
	x, y := a.Album().Artist, b.Album().Artist
	return x == "" || y == "" || barcode.SameSpelling(x, y)
}

// mergeDetails puts a request's details into the item. It reports false, having
// answered, when they are not an object.
func mergeDetails(w http.ResponseWriter, item *model.Item, details json.RawMessage) bool {
	if details == nil || item.IsGame() {
		return true
	}
	if !isObject(details) {
		writeErr(w, http.StatusBadRequest, "details must be an object")
		return false
	}
	item.Details = model.MergeDetails(item.Details, details)
	return true
}

// replyExisting answers a create for an id that is already stored. It reports
// false, writing nothing, when the id is new.
func (h *Handler) replyExisting(w http.ResponseWriter, r *http.Request, id string) bool {
	item, err := h.store.Get(r.Context(), id)
	if err != nil {
		return false
	}
	if item.DeletedAt != nil {
		writeErr(w, http.StatusConflict, "this copy was deleted")
		return true
	}
	one := []model.Item{item}
	h.attachValues(r.Context(), one)
	h.decorateBoxCover(r.Context(), &one[0])
	writeJSON(w, http.StatusOK, one[0])
	return true
}

func (h *Handler) snapshotFromIGDB(r *http.Request, item *model.Item, gameID int64, body writeBody) error {
	game, err := h.igdb.Game(r.Context(), gameID)
	if err != nil {
		return err
	}
	item.IGDBGameID = &gameID
	item.Title = game.Name
	if body.IGDBPlatformID != nil {
		for _, p := range game.Platforms {
			if p.ID == *body.IGDBPlatformID {
				item.Platform = p.Name
				item.IGDBPlatformID = body.IGDBPlatformID
				break
			}
		}
		if item.Platform == "" {
			name, err := h.store.PlatformName(r.Context(), *body.IGDBPlatformID)
			if err == nil {
				item.Platform = name
			}
		}
	}
	if item.Platform == "" && body.Platform == nil && len(game.Platforms) > 0 {
		item.Platform = game.Platforms[0].Name
		id := game.Platforms[0].ID
		item.IGDBPlatformID = &id
	}
	if game.CoverImageID != "" {
		if err := h.cacheCover(r.Context(), item, game.CoverImageID); err != nil {
			h.log.Warn("cover cache", "err", err)
		}
	}
	return nil
}

func (h *Handler) cacheCover(ctx context.Context, item *model.Item, imageID string) error {
	ct, data, err := h.igdb.DownloadCover(ctx, imageID)
	if err != nil {
		return err
	}
	id := newID()
	if item.CoverID != nil && *item.CoverID != "" {
		id = *item.CoverID
	}
	name, err := saveCoverFile(h.store.DataDir, id, data)
	if err != nil {
		return err
	}
	if err := h.store.SaveCover(ctx, id, imageID, ct, name); err != nil {
		_ = os.Remove(filepath.Join(h.store.DataDir, "covers", name))
		return err
	}
	item.CoverID = &id
	return nil
}

func (h *Handler) patchLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	item, err := h.store.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && item.DeletedAt != nil) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body writeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	before := item
	if body.Title != nil {
		item.Title = strings.TrimSpace(*body.Title)
	}
	if body.Platform != nil {
		if p := strings.TrimSpace(*body.Platform); !item.IsGame() {
			item.Platform = p
		} else if p != item.Platform {
			namer, err := h.platformNamer(r.Context())
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			item.Platform = namer.name(p)
			if err := h.movePlatform(r.Context(), before, &item); err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	if !mergeDetails(w, &item, body.Details) {
		return
	}
	if body.IGDBPlatformID != nil {
		item.IGDBPlatformID = body.IGDBPlatformID
	}
	if body.Region != nil {
		if *body.Region == "" {
			item.Region = nil
		} else {
			item.Region = model.NormalizeRegion(*body.Region)
		}
	}
	if body.Edition != nil {
		item.Edition = model.NormalizeEdition(*body.Edition)
	}
	if body.IGDBGameID != nil && *body.IGDBGameID > 0 {
		item.IGDBGameID = body.IGDBGameID
	}
	if body.ManualPriceCents != nil {
		cents, err := model.ParseManualPrice(body.ManualPriceCents)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		item.ManualPriceCents = cents
	}
	if body.Completeness != nil {
		item.Completeness = model.NormalizeCompleteness(*body.Completeness)
	}
	if body.Notes != nil {
		item.Notes = *body.Notes
	}
	if body.Barcode != nil {
		code, err := parseBarcodePtr(body.Barcode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		item.Barcode = code
	}
	if item.Title == "" || item.Platform == "" {
		writeErr(w, http.StatusBadRequest, "title and platform are required")
		return
	}
	if err := h.dropStaleArt(r.Context(), before, &item); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	item.UpdatedAt = model.TimeUTC(time.Now())
	out, err := h.store.Replace(r.Context(), item)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.KickPriceBackfill()
	h.KickCoverBackfill()
	h.KickBoxCoverBackfill()
	h.decorateBoxCover(r.Context(), &out)
	writeJSON(w, http.StatusOK, out)
}

// dropStaleArt clears the automatic art that an edit made out of date, so that
// the backfills fetch it again. Art picked by hand stays.
func (h *Handler) dropStaleArt(ctx context.Context, before model.Item, item *model.Item) error {
	if !item.IsGame() {
		return nil // the automatic art is all from game catalogs
	}
	newGame := item.IGDBGameID != nil && (before.IGDBGameID == nil || *before.IGDBGameID != *item.IGDBGameID)
	newBox := h.boxQueryKey(before) != h.boxQueryKey(*item)
	if !newGame && !newBox {
		return nil
	}
	match, err := h.store.BoxMatch(ctx, item.ID)
	if err != nil || match.Chosen() {
		return err
	}
	if newGame {
		item.CoverID, item.CoverURL = nil, nil
	}
	if newBox {
		item.BoxCoverID, item.BoxCoverURL = nil, nil
	}
	return nil
}

func (h *Handler) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	item, err := h.store.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && item.DeletedAt != nil) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := model.TimeUTC(time.Now())
	item.DeletedAt = &now
	item.UpdatedAt = now
	out, err := h.store.Replace(r.Context(), item)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}
