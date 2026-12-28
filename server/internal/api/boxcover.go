package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"game-db/internal/artwork"
	"game-db/internal/launchbox"
	"game-db/internal/model"
	"game-db/internal/store"
	"game-db/internal/tgdb"
)

type boxArtSource interface {
	Platforms(ctx context.Context) ([]tgdb.Platform, error)
	SearchFront(ctx context.Context, title string, platformID int64) (tgdb.Game, error)
	Download(ctx context.Context, imageURL string) (string, []byte, error)
}

// regionalArtSource knows which region each box front is from.
type regionalArtSource interface {
	Refresh(ctx context.Context) error
	Ready() bool
	Building() bool
	Find(ctx context.Context, title, platform, region string) (launchbox.Front, bool, error)
	Search(ctx context.Context, title, platform, region string, limit int) ([]launchbox.Front, error)
	Has(ctx context.Context, file string) (bool, error)
	ImageURL(file string) string
	Download(ctx context.Context, file string) ([]byte, error)
}

func (h *Handler) boxArtConfigured() bool {
	return h.launchbox != nil || h.tgdb != nil
}

// boxArtReady reports whether a search can give a final answer now.
func (h *Handler) boxArtReady() bool {
	if h.launchbox != nil && (h.launchbox.Ready() || h.launchbox.Building()) {
		return h.launchbox.Ready()
	}
	return h.tgdb != nil
}

// boxQueryKey identifies a search for box art. A result found under another key
// is out of date.
func (h *Handler) boxQueryKey(item model.Item) string {
	sources := "tgdb"
	if h.launchbox != nil && h.launchbox.Ready() {
		sources = "regional"
	}
	return strings.Join([]string{
		sources,
		strings.ToLower(boxTitle(item)),
		strings.ToLower(strings.TrimSpace(item.Platform)),
		copyRegion(item),
	}, "|")
}

// boxTitle is the name a copy's box would be listed under. An edition is part of
// it, so an edition no source knows gets no front rather than the standard one.
func boxTitle(item model.Item) string {
	title := strings.TrimSpace(item.Title)
	if item.Edition != nil && strings.TrimSpace(*item.Edition) != "" {
		title += ": " + strings.TrimSpace(*item.Edition)
	}
	return title
}

// needsBoxCover reports whether to search for item's box art.
func (h *Handler) needsBoxCover(ctx context.Context, item model.Item, match store.BoxMatch) bool {
	if !h.boxArtReady() {
		return false
	}
	have := h.store.CoverExists(ctx, item.BoxCoverID)
	if have && h.launchbox == nil && match.Status == "" {
		return false // from before matches were recorded, and nothing better to ask
	}
	if have && h.launchbox != nil && !h.launchbox.Ready() {
		return false // keep what's there until the better source is back
	}
	if match.Current(h.boxQueryKey(item)) {
		return match.Status == store.BoxFound && !have
	}
	return true
}

// copyRegion is the region a copy was sold in: the one entered by hand, or else
// the one its barcode suggests. Empty when neither says.
func copyRegion(item model.Item) string {
	if item.Region != nil && *item.Region != "" {
		return *item.Region
	}
	if item.Barcode == nil {
		return ""
	}
	code := *item.Barcode
	if len(code) == 13 && code[0] == '0' {
		code = code[1:]
	}
	switch {
	case len(code) == 12:
		return "us"
	case len(code) != 13:
		return ""
	}
	switch prefix := code[:2]; {
	case prefix == "45" || prefix == "49":
		return "jp"
	case prefix == "93":
		return "au"
	case prefix >= "30" && prefix <= "44", prefix == "50", prefix == "54", prefix == "57",
		prefix == "64", prefix == "73", prefix >= "80" && prefix <= "84", prefix == "87":
		return "eu"
	}
	return ""
}

func (h *Handler) libraryBoxCover(w http.ResponseWriter, r *http.Request) {
	item, ok := h.liveItem(w, r)
	if !ok {
		return
	}
	if !h.store.CoverExists(r.Context(), item.BoxCoverID) && !h.boxCooldown.active() {
		if err := h.ensureBoxCover(r.Context(), &item); err != nil && r.Context().Err() == nil {
			h.boxCooldown.start(errorCooldown)
		}
	}
	if !h.store.CoverExists(r.Context(), item.BoxCoverID) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	h.serveCoverFile(w, r, *item.BoxCoverID)
}

// liveItem loads the item named in the path, or writes the error.
func (h *Handler) liveItem(w http.ResponseWriter, r *http.Request) (model.Item, bool) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return model.Item{}, false
	}
	item, err := h.store.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && item.DeletedAt != nil) {
		writeErr(w, http.StatusNotFound, "not found")
		return model.Item{}, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return model.Item{}, false
	}
	return item, true
}

func (h *Handler) KickBoxCoverBackfill() {
	if !h.boxArtConfigured() || h.boxCooldown.active() {
		return
	}
	if !h.boxBackfillBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer h.boxBackfillBusy.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
		defer cancel()
		if h.launchbox != nil {
			if err := h.launchbox.Refresh(ctx); err != nil {
				h.log.Warn("launchbox index", "err", err)
			}
		}
		h.backfillMissingBoxCovers(ctx)
	}()
}

func (h *Handler) backfillMissingBoxCovers(ctx context.Context) {
	items, err := h.store.List(ctx, store.ListFilter{})
	if err != nil {
		h.log.Error("box cover backfill list", "err", err)
		return
	}
	matches, err := h.store.BoxMatches(ctx)
	if err != nil {
		h.log.Error("box cover backfill matches", "err", err)
		return
	}
	tried, fetched, inARow := 0, 0, 0
	for i := range items {
		if ctx.Err() != nil {
			h.log.Warn("box cover backfill cancelled", "tried", tried, "fetched", fetched)
			return
		}
		if !h.needsBoxCover(ctx, items[i], matches[items[i].ID]) {
			continue
		}
		tried++
		if err := h.ensureBoxCover(ctx, &items[i]); err != nil {
			h.boxCooldown.start(errorCooldown)
			if inARow++; inARow >= maxBackfillErrors {
				return
			}
			continue
		}
		inARow = 0
		if h.store.CoverExists(ctx, items[i].BoxCoverID) {
			fetched++
		}
		if tried%25 == 0 {
			h.log.Info("box cover backfill progress", "tried", tried, "fetched", fetched)
		}
	}
	h.log.Info("box cover backfill", "items", len(items), "tried", tried, "fetched", fetched)
}

// ensureBoxCover searches for item's box art if it has none that is up to date.
// An error means that a source failed and may work later.
func (h *Handler) ensureBoxCover(ctx context.Context, item *model.Item) error {
	chI, loaded := h.boxInflight.LoadOrStore(item.ID, make(chan struct{}))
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
		h.boxInflight.Delete(item.ID)
	}()

	// The item may have changed since a backfill listed it.
	fresh, err := h.store.Get(ctx, item.ID)
	if err != nil {
		return err
	}
	*item = fresh
	match, err := h.store.BoxMatch(ctx, item.ID)
	if err != nil {
		return err
	}
	if item.DeletedAt != nil || !h.needsBoxCover(ctx, *item, match) {
		return nil
	}

	key := h.boxQueryKey(*item)
	source, data, err := h.findBoxArt(ctx, *item)
	if err != nil {
		h.log.Warn("box cover search", "id", item.ID, "title", item.Title, "err", err)
		return err
	}
	coverID := ""
	if source != "" {
		if coverID, err = h.saveArtwork(ctx, source, data); err != nil {
			return err
		}
	}
	if saved, err := h.store.SaveBoxMatch(ctx, item.ID, key, source, coverID); err != nil {
		return err
	} else if !saved && coverID != "" {
		h.dropArtwork(coverID)
	}
	if fresh, err := h.store.Get(ctx, item.ID); err == nil {
		*item = fresh
	}
	return nil
}

// findBoxArt returns an empty source when no box front fits the copy.
func (h *Handler) findBoxArt(ctx context.Context, item model.Item) (source string, data []byte, err error) {
	region := copyRegion(item)
	if h.launchbox != nil && h.launchbox.Ready() {
		front, ok, err := h.launchbox.Find(ctx, boxTitle(item), item.Platform, region)
		if err != nil {
			return "", nil, err
		}
		if ok {
			data, err := h.launchbox.Download(ctx, front.File)
			if err == nil {
				if data, err = artwork.Normalize(data); err == nil {
					return "launchbox:" + front.File, data, nil
				}
			} else if !launchbox.Gone(err) {
				return "", nil, err
			}
			h.log.Warn("launchbox image", "file", front.File, "err", err)
		}
	}
	// TheGamesDB doesn't say reliably which region a front is from, and most are
	// American, so it only fills in for copies that aren't known to be imports.
	if h.tgdb == nil || (region != "" && region != "us") {
		return "", nil, nil
	}
	h.refreshTGDBPlatformsIfStale(ctx)
	platID := h.tgdbPlatformID(ctx, item.Platform)
	if platID == nil {
		return "", nil, nil
	}
	game, err := h.tgdb.SearchFront(ctx, boxTitle(item), *platID)
	if errors.Is(err, tgdb.ErrNoFront) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if item.Edition != nil && !tgdb.SameTitle(game.Title, boxTitle(item)) {
		return "", nil, nil // a close title is probably another edition
	}
	_, raw, err := h.tgdb.Download(ctx, game.FrontURL)
	if err != nil {
		return "", nil, err
	}
	if data, err = artwork.Normalize(raw); err != nil {
		h.log.Warn("tgdb image", "url", game.FrontURL, "err", err)
		return "", nil, nil
	}
	return game.SourceID, data, nil
}

// saveArtwork stores a normalized picture under a new id. Devices keep covers by
// id, so new art must never reuse one.
func (h *Handler) saveArtwork(ctx context.Context, source string, data []byte) (string, error) {
	id := newID()
	name, err := saveCoverFile(h.store.DataDir, id, data)
	if err != nil {
		return "", err
	}
	if err := h.store.SaveCover(ctx, id, source, artwork.ContentType, name); err != nil {
		h.dropArtwork(id)
		return "", err
	}
	return id, nil
}

func (h *Handler) dropArtwork(id string) {
	_ = os.Remove(filepath.Join(h.store.DataDir, "covers", id+".img"))
}

func (h *Handler) decorateBoxCover(ctx context.Context, item *model.Item) {
	if item == nil {
		return
	}
	list := []model.Item{*item}
	h.attachBoxCoverOnDemand(ctx, list)
	item.BoxCoverURL = list[0].BoxCoverURL
}

// attachBoxCoverOnDemand gives items whose art isn't here yet a URL that fetches
// it. It returns how many copies still wait for a search.
func (h *Handler) attachBoxCoverOnDemand(ctx context.Context, items []model.Item) int {
	if !h.boxArtConfigured() || h.boxCooldown.active() {
		return 0
	}
	matches, err := h.store.BoxMatches(ctx)
	if err != nil {
		return 0
	}
	if h.launchbox != nil && h.launchbox.Building() {
		return len(items)
	}
	pending := 0
	for i := range items {
		if !h.needsBoxCover(ctx, items[i], matches[items[i].ID]) {
			continue
		}
		pending++
		if items[i].BoxCoverURL == nil {
			u := "/v1/library/" + items[i].ID + "/box-cover"
			items[i].BoxCoverURL = &u
		}
	}
	return pending
}

func (h *Handler) refreshTGDBPlatformsIfStale(ctx context.Context) {
	stale, err := h.store.TGDBPlatformsStale(ctx, 24*time.Hour)
	if err != nil || !stale {
		return
	}
	plats, err := h.tgdb.Platforms(ctx)
	if err != nil {
		h.log.Warn("tgdb platforms", "err", err)
		return
	}
	mapped := make([]store.TGDBPlatform, 0, len(plats))
	for _, p := range plats {
		mapped = append(mapped, store.TGDBPlatform{ID: p.ID, Name: p.Name, Alias: p.Alias})
	}
	if err := h.store.UpsertTGDBPlatforms(ctx, mapped); err != nil {
		h.log.Warn("upsert tgdb platforms", "err", err)
	}
}

func (h *Handler) tgdbPlatformID(ctx context.Context, platform string) *int64 {
	plats, err := h.store.ListTGDBPlatforms(ctx)
	if err != nil {
		plats = nil
	}
	mapped := make([]tgdb.Platform, 0, len(plats))
	for _, p := range plats {
		mapped = append(mapped, tgdb.Platform{ID: p.ID, Name: p.Name, Alias: p.Alias})
	}
	return tgdb.MatchPlatformID(platform, mapped)
}
