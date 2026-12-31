package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"game-db/internal/artwork"
	"game-db/internal/igdb"
	"game-db/internal/model"
	"game-db/internal/tmdb"
)

const (
	maxArtworkOptions = 60
	maxArtworkUpload  = 20 << 20
)

// artworkOption is one picture a person can pick for a copy.
type artworkOption struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	Title      string `json:"title"`
	Region     string `json:"region"`
	PreviewURL string `json:"preview_url"`
}

var igdbImageID = regexp.MustCompile(`^[a-z0-9]+$`)

// listArtwork offers box fronts from every region plus the IGDB poster. q
// searches under another title.
func (h *Handler) listArtwork(w http.ResponseWriter, r *http.Request) {
	item, ok := h.liveItem(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	title := strings.TrimSpace(r.URL.Query().Get("q"))
	if title == "" {
		title = item.Title
	}
	options := []artworkOption{}
	links, err := h.barcodePictures(ctx, item)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, link := range links {
		options = append(options, artworkOption{
			ID: barcodeSource + link, Source: "barcode", Title: item.Title, Region: "Shop picture for your barcode",
			PreviewURL: link,
		})
	}
	options = append(options, h.filmPosters(item)...)
	if h.launchbox != nil && item.IsGame() {
		fronts, err := h.launchbox.Search(ctx, title, item.Platform, copyRegion(item), maxArtworkOptions)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, f := range fronts {
			options = append(options, artworkOption{
				ID: "launchbox:" + f.File, Source: "launchbox", Title: f.Game, Region: f.Region,
				PreviewURL: h.launchbox.ImageURL(f.File),
			})
		}
	}
	if h.igdb != nil && item.IsGame() && h.cfg.IGDBConfigured() && item.IGDBGameID != nil {
		game, err := h.igdb.Game(ctx, *item.IGDBGameID)
		if err != nil {
			h.log.Warn("artwork igdb game", "id", item.ID, "err", err)
		} else if game.CoverImageID != "" {
			options = append(options, artworkOption{
				ID: "igdb:" + game.CoverImageID, Source: "igdb", Title: game.Name,
				PreviewURL: igdb.CoverURL(game.CoverImageID),
			})
		}
	}
	match, err := h.store.BoxMatch(ctx, item.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"options":  options,
		"chosen":   match.Chosen(),
		"building": item.IsGame() && h.launchbox != nil && h.launchbox.Building(),
	})
}

// barcodePictures are the product pictures a catalog lists for the copy's barcode.
func (h *Handler) barcodePictures(ctx context.Context, item model.Item) ([]string, error) {
	checks, err := h.store.BarcodeChecks(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, link := range checks[itemBarcode(item)].Images {
		if strings.HasPrefix(link, "https://") && len(out) < maxPicturesTried {
			out = append(out, link)
		}
	}
	return out, nil
}

// putArtwork sets a copy's art to one of the options (JSON) or to an uploaded
// picture (any image content type).
func (h *Handler) putArtwork(w http.ResponseWriter, r *http.Request) {
	item, ok := h.liveItem(w, r)
	if !ok {
		return
	}
	var source string
	var raw []byte
	var err error
	if strings.HasPrefix(r.Header.Get("Content-Type"), "image/") {
		source = "upload"
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxArtworkUpload))
		if err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "picture is larger than 20 MB")
			return
		}
	} else {
		var body struct {
			Option string `json:"option"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		source = body.Option
		kind, name, _ := strings.Cut(source, ":")
		switch {
		case kind == "launchbox" && h.launchbox != nil:
			known, err := h.launchbox.Has(r.Context(), name)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !known {
				writeErr(w, http.StatusBadRequest, "unknown artwork")
				return
			}
			raw, err = h.launchbox.Download(r.Context(), name)
			if err != nil {
				writeErr(w, http.StatusBadGateway, "could not download that picture")
				return
			}
		case kind == "barcode":
			links, err := h.barcodePictures(r.Context(), item)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !slices.Contains(links, name) {
				writeErr(w, http.StatusBadRequest, "unknown artwork")
				return
			}
			if raw, err = h.downloadPicture(r.Context(), name); err != nil {
				writeErr(w, http.StatusBadGateway, "could not download that picture")
				return
			}
		case kind == "tmdb" && h.movies != nil && tmdb.ValidPoster(name):
			if raw, err = h.movies.Poster(r.Context(), name); err != nil {
				writeErr(w, http.StatusBadGateway, "could not download that picture")
				return
			}
		case kind == "igdb" && h.igdb != nil && igdbImageID.MatchString(name):
			if _, raw, err = h.igdb.DownloadCover(r.Context(), name); err != nil {
				writeErr(w, http.StatusBadGateway, "could not download that picture")
				return
			}
		default:
			writeErr(w, http.StatusBadRequest, "unknown artwork")
			return
		}
	}
	data, err := artwork.Normalize(raw)
	if err != nil {
		writeErr(w, http.StatusUnsupportedMediaType, err.Error())
		return
	}
	coverID, err := h.saveArtwork(r.Context(), source, data)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.store.ChooseCover(r.Context(), item.ID, source, coverID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeItem(w, r, item)
}

// deleteArtwork goes back to automatic art.
func (h *Handler) deleteArtwork(w http.ResponseWriter, r *http.Request) {
	item, ok := h.liveItem(w, r)
	if !ok {
		return
	}
	match, err := h.store.BoxMatch(r.Context(), item.ID)
	if err == nil && match.Chosen() {
		err = h.store.UnchooseCover(r.Context(), item.ID)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.KickCoverBackfill()
	h.KickBoxCoverBackfill()
	// The catalog's cover was dropped for the one picked by hand.
	if err := h.store.ForgetCatalogLookup(r.Context(), item.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.KickAlbumFill()
	h.KickMovieFill()
	h.writeItem(w, r, item)
}

func (h *Handler) writeItem(w http.ResponseWriter, r *http.Request, item model.Item) {
	fresh, err := h.store.Get(r.Context(), item.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	one := []model.Item{fresh}
	h.attachValues(r.Context(), one)
	h.decorateBoxCover(r.Context(), &one[0])
	writeJSON(w, http.StatusOK, one[0])
}
