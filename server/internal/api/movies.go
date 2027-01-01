package api

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"game-db/internal/artwork"
	"game-db/internal/barcode"
	"game-db/internal/model"
	"game-db/internal/store"
	"game-db/internal/tmdb"
)

// movieSource is the catalog that films and shows are looked up in.
type movieSource interface {
	Films(ctx context.Context, title string, year int) ([]tmdb.Match, error)
	Sets(ctx context.Context, title string) ([]tmdb.Match, error)
	Shows(ctx context.Context, title string) ([]tmdb.Match, error)
	Parts(ctx context.Context, id string) (tmdb.Parts, error)
	Contents(ctx context.Context, ref tmdb.Ref) ([]model.Film, error)
	PosterURL(path string) string
	Poster(ctx context.Context, path string) ([]byte, error)
}

const (
	// movieSearchTime comes after the barcode lookup, and the phone waits 20
	// seconds for both.
	movieSearchTime = 7 * time.Second
	movieFillTime   = 3 * time.Minute
	maxMatches      = 12

	// TMDB's data is fetched again after five months. Until that works, the old
	// data stays.
	filmsRefreshAge = 150 * 24 * time.Hour

	posterSource = tmdb.Catalog + ":"
)

type movieSearchResponse struct {
	// Barcode is what was searched for, when it was one. The next five are what
	// the shop listing for it says.
	Barcode      string `json:"barcode"`
	ProductTitle string `json:"product_title"`
	Title        string `json:"title"`
	Format       string `json:"format"`
	Edition      string `json:"edition"`
	Region       string `json:"region"`
	// Seasons and AllSeasons are what the listing or the text asks for.
	Seasons     []int             `json:"seasons"`
	AllSeasons  bool              `json:"all_seasons"`
	LookupError string            `json:"lookup_error,omitempty"`
	Matches     []tmdb.Match      `json:"matches"`
	Owned       []store.OwnedCopy `json:"owned"`
}

// searchMovies finds films, sets and shows by the barcode of a disc or by title.
// year puts those from about then first.
func (h *Handler) searchMovies(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if text == "" {
		writeErr(w, http.StatusBadRequest, "nothing to search for")
		return
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if year < 1870 || year > 2100 {
		year = 0 // unfinished, or not a year
	}
	out := movieSearchResponse{Barcode: scannedCode(text), Seasons: []int{}, Matches: []tmdb.Match{}}
	if h.movies == nil && out.Barcode == "" {
		writeErr(w, http.StatusServiceUnavailable, "TMDB_API_KEY isn't set on the server")
		return
	}
	disc := barcode.Disc{}
	if out.Barcode != "" {
		found, err := h.listedProduct(r.Context(), out.Barcode)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		disc = barcode.ParseDisc(found.title)
		out.ProductTitle, out.LookupError = found.title, lookupMessage(found.lookupErr)
		out.Title, out.Format, out.Edition = disc.Title, disc.Format, disc.Edition
		if out.Region = barcode.RegionNamed(found.title); out.Region == "" {
			out.Region = barcode.Region(out.Barcode)
		}
	} else if disc = barcode.ParseDisc(text); !disc.Show {
		disc = barcode.Disc{Title: text}
	}
	if disc.Seasons != nil {
		out.Seasons = disc.Seasons
	}
	out.AllSeasons = disc.Complete

	if h.movies != nil && disc.Title != "" {
		ctx, cancel := context.WithTimeout(r.Context(), movieSearchTime)
		defer cancel()
		var err error
		if out.Barcode != "" {
			out.Matches, err = h.matchDisc(ctx, disc)
		} else {
			out.Matches, err = h.matchText(ctx, disc, year)
		}
		if err != nil {
			if r.Context().Err() != nil {
				return // nobody is waiting: the text changed while this was looked up
			}
			h.log.Warn("movie search", "err", err)
			if out.Barcode == "" {
				writeErr(w, http.StatusBadGateway, movieError(err))
				return
			}
			out.LookupError = movieError(err)
		}
	}
	var err error
	if out.Owned, err = h.ownedMovies(r.Context(), out.Barcode, out.Matches); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func lookupMessage(err error) string {
	var limit *barcode.RateLimitError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &limit):
		return "The barcode lookups for now are used up"
	}
	return "The barcode couldn't be looked up"
}

func movieError(err error) string {
	if errors.Is(err, tmdb.ErrBusy) || errors.Is(err, tmdb.ErrBadKey) {
		return err.Error()
	}
	return "Could not reach TMDB"
}

// movieParts lists the films of a set or the seasons of a show, to pick the ones
// in the box from.
func (h *Handler) movieParts(w http.ResponseWriter, r *http.Request) {
	if h.movies == nil {
		writeErr(w, http.StatusServiceUnavailable, "TMDB_API_KEY isn't set on the server")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*movieSearchTime)
	defer cancel()
	parts, err := h.movies.Parts(ctx, r.URL.Query().Get("id"))
	if errors.Is(err, tmdb.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not in TMDB")
		return
	}
	if err != nil {
		h.log.Warn("movie parts", "err", err)
		writeErr(w, http.StatusBadGateway, movieError(err))
		return
	}
	writeJSON(w, http.StatusOK, parts)
}

// matchDisc searches for a shop's title, then for shorter forms of it, until
// something fits.
func (h *Handler) matchDisc(ctx context.Context, disc barcode.Disc) ([]tmdb.Match, error) {
	films := func(q string) ([]tmdb.Match, error) { return h.movies.Films(ctx, q, 0) }
	sets := func(q string) ([]tmdb.Match, error) { return h.movies.Sets(ctx, q) }
	shows := func(q string) ([]tmdb.Match, error) { return h.movies.Shows(ctx, q) }
	// A listing doesn't always say that it is a set or a show, so the other kinds
	// are tried when the likely one has nothing.
	order := []func(string) ([]tmdb.Match, error){films, shows, sets}
	if disc.Show {
		order = []func(string) ([]tmdb.Match, error){shows, films}
	} else if disc.Set {
		order = []func(string) ([]tmdb.Match, error){sets, films, shows}
	}
	var spare []tmdb.Match
	for _, search := range order {
		for _, q := range disc.Queries() {
			found, err := search(q)
			if err != nil {
				return rankMatches(spare, disc.Title, disc.Year), err
			}
			if slices.ContainsFunc(found, func(m tmdb.Match) bool { return fitsMatch(m, q) }) {
				return rankMatches(found, q, disc.Year), nil
			}
			spare = append(spare, found...)
		}
	}
	return rankMatches(spare, disc.Title, disc.Year), nil
}

var lastYear = regexp.MustCompile(`^(.+?)[\s(]+((?:19|20)\d\d)\)?$`)

// matchText searches for what somebody typed, among films, sets and shows. year
// is 0 when it wasn't given apart from the title.
func (h *Handler) matchText(ctx context.Context, disc barcode.Disc, year int) ([]tmdb.Match, error) {
	title, given := disc.Title, year > 0
	type search func() ([]tmdb.Match, error)
	searches := []search{
		func() ([]tmdb.Match, error) { return h.movies.Films(ctx, disc.Title, 0) },
		func() ([]tmdb.Match, error) { return h.movies.Sets(ctx, disc.Title) },
		func() ([]tmdb.Match, error) { return h.movies.Shows(ctx, disc.Title) },
	}
	if disc.Show {
		searches = searches[2:]
	} else if given {
		// A well-known name can have more films than one page of results.
		searches = append(searches, func() ([]tmdb.Match, error) { return h.movies.Films(ctx, title, year) })
	} else if m := lastYear.FindStringSubmatch(disc.Title); m != nil {
		// "Dune 1984" is a year, "Wonder Woman 1984" isn't, so both are tried.
		title = m[1]
		year, _ = strconv.Atoi(m[2])
		searches = append(searches, func() ([]tmdb.Match, error) { return h.movies.Films(ctx, title, year) })
	}
	type answer struct {
		found []tmdb.Match
		err   error
	}
	answers := make(chan answer, len(searches))
	for _, s := range searches {
		go func() {
			found, err := s()
			answers <- answer{found, err}
		}()
	}
	var all []tmdb.Match
	var failed error
	for range searches {
		a := <-answers
		all = append(all, a.found...)
		if a.err != nil {
			failed = a.err
		}
	}
	if len(all) == 0 && failed != nil {
		return nil, failed
	}
	slices.SortStableFunc(all, func(a, b tmdb.Match) int { return cmp.Compare(a.ID, b.ID) }) // answers come in any order
	if given {
		return rankMatches(all, title, year), nil
	}
	full := rankMatches(slices.Clone(all), disc.Title, 0)
	if year == 0 || len(full) > 0 && barcode.SameSpelling(full[0].Title, disc.Title) {
		return full, nil
	}
	return rankMatches(all, title, year), nil
}

func fitsMatch(m tmdb.Match, query string) bool {
	return barcode.Fits(setName(m), query) || m.OtherTitle != "" && barcode.Fits(m.OtherTitle, query)
}

// setName leaves out the word that TMDB ends the name of every set with.
func setName(m tmdb.Match) string {
	if m.Kind == tmdb.KindSet {
		return strings.TrimSuffix(m.Title, " Collection")
	}
	return m.Title
}

// rankMatches puts the likeliest first. Of films with the same name that is the
// one from the year the disc names, else the best known.
func rankMatches(list []tmdb.Match, query string, year int) []tmdb.Match {
	score := func(m tmdb.Match) float64 {
		s := float64(max(barcode.NameScore(setName(m), query, nil, ""), barcode.NameScore(m.OtherTitle, query, nil, "")))
		if m.Kind != tmdb.KindSet {
			s += 12 * math.Log10(float64(m.Votes)+1)
		} else {
			s += 15 // below the well-known film it is named after
		}
		if at, err := strconv.Atoi(m.Released[:min(4, len(m.Released))]); year > 0 && err == nil {
			// Discs often carry the year next to the film's.
			if off := at - year; off == 0 {
				s += 80
			} else if off == 1 || off == -1 {
				s += 40
			}
		}
		return s
	}
	slices.SortStableFunc(list, func(a, b tmdb.Match) int { return cmp.Compare(score(b), score(a)) })
	out, seen := []tmdb.Match{}, map[string]bool{}
	for _, m := range list {
		if !seen[m.ID] && len(out) < maxMatches {
			seen[m.ID] = true
			out = append(out, m)
		}
	}
	return out
}

// ownedMovies are the movies in the library with that barcode, or with one of the
// films or shows found.
func (h *Handler) ownedMovies(ctx context.Context, code string, matches []tmdb.Match) ([]store.OwnedCopy, error) {
	items, err := h.store.List(ctx, store.ListFilter{Kind: model.KindMovie})
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, m := range matches {
		found[m.ID] = true
	}
	out := []store.OwnedCopy{}
	for _, it := range items {
		ref, _ := movieRef(it)
		same := ref.Show != 0 && found["tv/"+strconv.Itoa(ref.Show)] ||
			slices.ContainsFunc(ref.Films, func(id int) bool { return found["movie/"+strconv.Itoa(id)] })
		if same || code != "" && itemBarcode(it) == code {
			out = append(out, ownedCopy(it))
		}
	}
	return out, nil
}

func movieRef(it model.Item) (tmdb.Ref, bool) {
	if it.Kind != model.KindMovie || it.Catalog == nil || *it.Catalog != tmdb.Catalog || it.CatalogID == nil {
		return tmdb.Ref{}, false
	}
	return tmdb.ParseRef(*it.CatalogID)
}

// KickMovieFill gets films and pictures, in the background, for movies that were
// picked from the catalog and don't have them yet, or have old ones.
func (h *Handler) KickMovieFill() { h.movieFill.kick(h.fillMovies) }

// moviesToFill picks the movies that have something to look up.
func (h *Handler) moviesToFill(ctx context.Context, items []model.Item) ([]model.Item, error) {
	lookups, err := h.store.CatalogLookups(ctx)
	if err != nil {
		return nil, err
	}
	var out []model.Item
	for _, it := range items {
		if ref, ok := movieRef(it); ok && !lookups.Done(it) &&
			(it.CoverURL == nil || !hasFilms(it, ref) || it.Movie().FilmsAge(time.Now()) > filmsRefreshAge) {
			out = append(out, it)
		}
	}
	return out, nil
}

// hasFilms reports whether the item has details of what is in the box. After an
// import they can be of something else.
func hasFilms(it model.Item, ref tmdb.Ref) bool {
	films := it.Movie().Films
	want := ref.Films
	if ref.Show != 0 {
		want = ref.Seasons
	}
	return len(films) > 0 && !slices.ContainsFunc(films, func(f model.Film) bool {
		return !slices.Contains(want, f.ID) || (f.Season != nil) != (ref.Show != 0)
	})
}

// fillMovies reports false when the catalog failed, so the rest has to wait.
func (h *Handler) fillMovies(ctx context.Context) bool {
	items, err := h.store.List(ctx, store.ListFilter{Kind: model.KindMovie, Sort: "added"})
	if err != nil {
		h.log.Error("movie fill", "err", err)
		return false
	}
	ok := true
	if h.movies != nil {
		todo, err := h.moviesToFill(ctx, items)
		if err != nil {
			h.log.Error("movie fill", "err", err)
			return false
		}
		inARow := 0
		for _, item := range todo {
			if err := h.fillMovie(ctx, item); err != nil {
				h.log.Warn("movie fill", "id", item.ID, "catalog_id", *item.CatalogID, "err", err)
				ok = false
				if inARow++; inARow >= maxBackfillErrors {
					break
				}
				continue
			}
			inARow = 0
		}
	}
	return ok
}

func (h *Handler) fillMovie(ctx context.Context, item model.Item) error {
	ctx, cancel := context.WithTimeout(ctx, movieFillTime)
	defer cancel()
	id := *item.CatalogID
	ref, _ := movieRef(item)
	films, err := h.movies.Contents(ctx, ref)
	if err != nil && !errors.Is(err, tmdb.ErrNotFound) {
		return err
	}
	if len(films) > 0 {
		films = keepMissing(films, item, ref)
		if saved, err := h.store.SetFilms(ctx, item.ID, id, films, time.Now()); err != nil || !saved {
			return err
		}
	}
	if err := h.movieCover(ctx, item, films); err != nil {
		return err
	}
	return h.store.SaveCatalogLookup(ctx, item.ID, id)
}

// movieCover gives a movie a picture: one of its case from the shop listing for
// its barcode, else the poster of the first film. A poster that is already there
// is fetched again along with the films.
func (h *Handler) movieCover(ctx context.Context, item model.Item, films []model.Film) error {
	poster := ""
	for _, f := range films {
		if poster == "" && tmdb.ValidPoster(f.Poster) {
			poster = f.Poster
		}
	}
	chosen := false
	var data []byte
	var source string
	if item.CoverURL != nil {
		have, err := h.store.CoverSource(ctx, item.CoverID)
		if err != nil {
			return err
		}
		path, ours := strings.CutPrefix(have, posterSource)
		if !ours {
			return nil // a picture of the case, or picked by hand
		}
		match, err := h.store.BoxMatch(ctx, item.ID)
		if err != nil {
			return err
		}
		if chosen = match.Chosen(); chosen {
			poster = path
		}
	} else {
		var good bool
		if source, data, good = h.casePicture(ctx, item, len(films)); good {
			poster = ""
		}
	}
	if poster != "" {
		raw, err := h.movies.Poster(ctx, poster)
		if err != nil && !errors.Is(err, tmdb.ErrNotFound) {
			return err
		}
		if err == nil {
			// A picture that can't be read won't get better by asking again.
			if jpeg, err := artwork.Normalize(raw); err != nil {
				h.log.Warn("movie poster", "path", poster, "err", err)
			} else {
				source, data = posterSource+poster, jpeg
			}
		}
	}
	if data == nil || h.sameArtwork(item.CoverID, data) {
		return nil
	}
	coverID, err := h.saveArtwork(ctx, source, data)
	if err != nil {
		return err
	}
	if chosen {
		return h.store.ChooseCover(ctx, item.ID, source, coverID)
	}
	used, err := h.store.SetCatalogCover(ctx, item.ID, *item.CatalogID, coverID)
	if err != nil || !used {
		h.dropArtwork(coverID)
	}
	return err
}

// casePicture finds the best shop picture for the item's barcode that has the
// shape of its case. good is false when a poster would be better.
func (h *Handler) casePicture(ctx context.Context, item model.Item, films int) (source string, data []byte, good bool) {
	links, err := h.barcodePictures(ctx, item)
	if err != nil {
		h.log.Warn("movie pictures", "id", item.ID, "err", err)
		return "", nil, false
	}
	best := 0
	for _, link := range links {
		raw, err := h.downloadPicture(ctx, link)
		if err != nil {
			h.log.Info("movie picture", "id", item.ID, "err", err)
			continue
		}
		f, err := artwork.CheckFront(raw, caseShape(item.Platform, films))
		if err != nil || !f.Fits || f.Loose || f.Height <= best {
			continue
		}
		best, source, data = f.Height, barcodeSource+link, f.JPEG
	}
	return source, data, best >= minPictureHeight
}

// caseShape is the name in artwork of the shape of a format's cases.
func caseShape(format string, films int) string {
	f := strings.ToLower(format)
	switch {
	case films > 1:
		return "disc set"
	case strings.Contains(f, "blu"), strings.Contains(f, "4k"), strings.Contains(f, "hd"):
		return "disc blu-ray"
	case strings.Contains(f, "dvd"):
		return "disc dvd"
	case strings.Contains(f, "vhs"):
		return "disc vhs"
	}
	return "disc set"
}

// keepMissing fills in, from what was saved before, the films or seasons of ref
// that TMDB no longer has.
func keepMissing(films []model.Film, item model.Item, ref tmdb.Ref) []model.Film {
	if !hasFilms(item, ref) {
		return films
	}
	want := ref.Films
	if ref.Show != 0 {
		want = ref.Seasons
	}
	var out []model.Film
	for _, id := range want {
		same := func(f model.Film) bool { return f.ID == id }
		if at := slices.IndexFunc(films, same); at >= 0 {
			out = append(out, films[at])
		} else if at := slices.IndexFunc(item.Movie().Films, same); at >= 0 {
			out = append(out, item.Movie().Films[at])
		}
	}
	return out
}

// filmPosters offers the posters of the films in a box.
func (h *Handler) filmPosters(item model.Item) []artworkOption {
	var out []artworkOption
	if h.movies == nil {
		return nil
	}
	for _, f := range item.Movie().Films {
		if link := h.movies.PosterURL(f.Poster); link != "" {
			out = append(out, artworkOption{ID: posterSource + f.Poster, Source: tmdb.Catalog, Title: f.Title, Region: "Poster", PreviewURL: link})
		}
	}
	return out
}
