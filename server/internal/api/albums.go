package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"game-db/internal/artwork"
	"game-db/internal/barcode"
	"game-db/internal/model"
	"game-db/internal/musicbrainz"
	"game-db/internal/store"
)

// albumSource is the catalog that albums are looked up in.
type albumSource interface {
	ByBarcode(ctx context.Context, codes []string, raw string) ([]musicbrainz.Release, error)
	Search(ctx context.Context, text, format string) ([]musicbrainz.Release, error)
	Pressings(ctx context.Context, albumID, format string) ([]musicbrainz.Release, error)
	Suggest(ctx context.Context, text string) ([]musicbrainz.Album, error)
	Release(ctx context.Context, id string) (musicbrainz.Release, error)
	Cover(ctx context.Context, r musicbrainz.Release) ([]byte, error)
}

const (
	// albumSearchTime leaves the phone, which waits 20 seconds, time for the answer.
	albumSearchTime  = 16 * time.Second
	albumSuggestTime = 9 * time.Second
	albumFillTime    = time.Minute
	albumCoverTime   = 100 * time.Second
	albumCooldown    = time.Minute
)

type albumSearchResponse struct {
	// Barcode is what was searched for, when it was one.
	Barcode  string                `json:"barcode"`
	Releases []musicbrainz.Release `json:"releases"`
	Owned    []store.OwnedCopy     `json:"owned"`
}

// searchAlbums finds the pressings of an album by barcode, catalog number, or
// words from its artist and title, or those of one suggested album.
func (h *Handler) searchAlbums(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	album, format := r.URL.Query().Get("album"), r.URL.Query().Get("format")
	if album != "" && !musicbrainz.ValidID(album) {
		writeErr(w, http.StatusBadRequest, "unknown album")
		return
	}
	if text == "" && album == "" {
		writeErr(w, http.StatusBadRequest, "nothing to search for")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), albumSearchTime)
	defer cancel()
	var out albumSearchResponse
	var err error
	if album != "" {
		out.Releases, err = h.albums.Pressings(ctx, album, format)
	} else if out.Barcode = scannedCode(text); out.Barcode != "" {
		out.Releases, err = h.albums.ByBarcode(ctx, barcode.Variants(out.Barcode), text)
	} else {
		out.Releases, err = h.albums.Search(ctx, text, format)
	}
	if err != nil {
		h.albumSearchFailed(w, r, err)
		return
	}
	if out.Owned, err = h.ownedAlbums(r.Context(), out.Barcode, out.Releases); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// suggestAlbums completes the name of an album while it is typed.
func (h *Handler) suggestAlbums(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), albumSuggestTime)
	defer cancel()
	albums, err := h.albums.Suggest(ctx, r.URL.Query().Get("q"))
	if err != nil {
		h.albumSearchFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"albums": albums})
}

func (h *Handler) albumSearchFailed(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // nobody is waiting: the text changed while this was looked up
	}
	h.log.Warn("album search", "err", err)
	msg := "Could not reach MusicBrainz"
	if errors.Is(err, musicbrainz.ErrBusy) {
		msg = err.Error()
	}
	writeErr(w, http.StatusBadGateway, msg)
}

// scannedCode is the barcode in text, or empty when it is something else, such as
// "Rumours" or the catalog number "BSK 3010".
func scannedCode(text string) string {
	if strings.Trim(text, "0123456789 -") != "" {
		return ""
	}
	code, err := barcode.Normalize(text)
	if err != nil || len(code) < 12 {
		return ""
	}
	return code
}

// ownedAlbums are the albums in the library with that barcode or among releases.
func (h *Handler) ownedAlbums(ctx context.Context, code string, releases []musicbrainz.Release) ([]store.OwnedCopy, error) {
	items, err := h.store.List(ctx, store.ListFilter{Kind: model.KindMusic})
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, r := range releases {
		found[r.ID] = true
	}
	out := []store.OwnedCopy{}
	for _, it := range items {
		if code != "" && itemBarcode(it) == code || it.CatalogID != nil && found[*it.CatalogID] {
			out = append(out, ownedCopy(it))
		}
	}
	return out, nil
}

// checkCatalog reads which catalog entry a new item says it is.
func checkCatalog(item *model.Item, catalog, id *string) error {
	if catalog == nil || id == nil || *catalog == "" || item.IsGame() {
		return nil
	}
	if item.Kind != model.KindMusic || *catalog != musicbrainz.Catalog || !musicbrainz.ValidID(*id) {
		return errors.New("unknown catalog entry")
	}
	item.Catalog, item.CatalogID = catalog, id
	return nil
}

func isObject(raw json.RawMessage) bool {
	var o map[string]json.RawMessage
	return json.Unmarshal(raw, &o) == nil && o != nil
}

// KickAlbumFill gets tracks and covers, in the background, for albums that were
// picked from the catalog and don't have them yet.
func (h *Handler) KickAlbumFill() {
	h.albumFillWanted.Store(true)
	if h.albums == nil || h.albumCooldown.active() || !h.albumFillBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		ok := true
		for ok && h.albumFillWanted.Swap(false) {
			ok = h.fillAlbums(context.Background())
		}
		h.albumFillBusy.Store(false)
		if !ok {
			h.albumCooldown.start(albumCooldown)
			time.AfterFunc(albumCooldown+time.Second, h.KickAlbumFill)
		} else if h.albumFillWanted.Load() {
			h.KickAlbumFill() // asked for just as this ended
		}
	}()
}

// fillAlbums reports false when the catalog failed, so the rest has to wait.
func (h *Handler) fillAlbums(ctx context.Context) bool {
	todo, err := h.albumsToFill(ctx)
	if err != nil {
		h.log.Error("album fill", "err", err)
		return false
	}
	// One cover that can't be had now doesn't hold up the others, but a few in a
	// row mean that the archive is down.
	failed, inARow := false, 0
	for _, item := range todo {
		covers := inARow < maxBackfillErrors
		if !covers && len(item.Album().Discs) > 0 {
			continue
		}
		release, err := h.fillTracks(ctx, item)
		if err != nil {
			h.log.Warn("album tracks", "id", item.ID, "release", *item.CatalogID, "err", err)
			return false
		}
		// Covers come from another site. While it is down, tracks still arrive.
		if !covers {
			continue
		}
		if err := h.fillCover(ctx, item, release); err != nil {
			h.log.Warn("album cover", "id", item.ID, "release", *item.CatalogID, "err", err)
			failed = true
			inARow++
			continue
		}
		inARow = 0
	}
	return !failed
}

func (h *Handler) albumsToFill(ctx context.Context) ([]model.Item, error) {
	items, err := h.store.List(ctx, store.ListFilter{Kind: model.KindMusic, Sort: "added"})
	if err != nil {
		return nil, err
	}
	return h.unfilled(ctx, items)
}

// unfilled picks the albums that still have tracks or a cover to look up.
func (h *Handler) unfilled(ctx context.Context, items []model.Item) ([]model.Item, error) {
	lookups, err := h.store.CatalogLookups(ctx)
	if err != nil {
		return nil, err
	}
	var out []model.Item
	for _, it := range items {
		if it.Kind != model.KindMusic || it.Catalog == nil || *it.Catalog != musicbrainz.Catalog || it.CatalogID == nil || lookups.Done(it) {
			continue
		}
		if len(it.Album().Discs) == 0 || it.CoverURL == nil {
			out = append(out, it)
		}
	}
	return out, nil
}

// fillTracks saves what the catalog has on an album's pressing. The release is
// empty when the catalog no longer has it.
func (h *Handler) fillTracks(ctx context.Context, item model.Item) (musicbrainz.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, albumFillTime)
	defer cancel()
	release, err := h.albums.Release(ctx, *item.CatalogID)
	if errors.Is(err, musicbrainz.ErrNotFound) {
		return musicbrainz.Release{}, nil
	}
	if err != nil {
		return musicbrainz.Release{}, err
	}
	_, err = h.store.FillAlbum(ctx, item.ID, *item.CatalogID, release.Details())
	return release, err
}

// fillCover ends an album's lookup by getting the cover it lacks.
func (h *Handler) fillCover(ctx context.Context, item model.Item, release musicbrainz.Release) error {
	ctx, cancel := context.WithTimeout(ctx, albumCoverTime)
	defer cancel()
	if release.ID != "" && item.CoverURL == nil {
		if err := h.fetchAlbumCover(ctx, item.ID, *item.CatalogID, release); err != nil {
			return err
		}
	}
	return h.store.SaveCatalogLookup(ctx, item.ID, *item.CatalogID)
}

func (h *Handler) fetchAlbumCover(ctx context.Context, itemID, catalogID string, release musicbrainz.Release) error {
	raw, err := h.albums.Cover(ctx, release)
	if errors.Is(err, musicbrainz.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	data, err := artwork.Normalize(raw)
	if err != nil {
		h.log.Warn("album cover", "release", catalogID, "err", err)
		return nil // the same picture won't get better
	}
	coverID, err := h.saveArtwork(ctx, musicbrainz.Catalog, data)
	if err != nil {
		return err
	}
	used, err := h.store.SetAlbumCover(ctx, itemID, catalogID, coverID)
	if err != nil || !used {
		h.dropArtwork(coverID)
	}
	return err
}
