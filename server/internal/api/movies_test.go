package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/model"
	"game-db/internal/store"
	"game-db/internal/tmdb"
)

type fakeMovies struct {
	err     error
	films   map[string][]tmdb.Match // by title searched for
	sets    map[string][]tmdb.Match
	shows   map[string][]tmdb.Match
	gets    int
	posters map[string][]byte
}

func (f *fakeMovies) found(in map[string][]tmdb.Match, title string) ([]tmdb.Match, error) {
	if f.err != nil {
		return nil, f.err
	}
	return in[strings.ToLower(title)], nil
}
func (f *fakeMovies) Films(_ context.Context, title string, year int) ([]tmdb.Match, error) {
	return f.found(f.films, title)
}
func (f *fakeMovies) Sets(_ context.Context, title string) ([]tmdb.Match, error) {
	return f.found(f.sets, title)
}
func (f *fakeMovies) Shows(_ context.Context, title string) ([]tmdb.Match, error) {
	return f.found(f.shows, title)
}
func (f *fakeMovies) Parts(_ context.Context, id string) (tmdb.Parts, error) {
	if id != "collection/2344" {
		return tmdb.Parts{}, tmdb.ErrNotFound
	}
	return tmdb.Parts{Prefix: "movie/", Title: "The Matrix Collection", Parts: []tmdb.Part{{Number: 603, Title: "The Matrix"}}}, f.err
}
func (f *fakeMovies) Contents(_ context.Context, ref tmdb.Ref) ([]model.Film, error) {
	f.gets++
	var out []model.Film
	for _, id := range ref.Films {
		out = append(out, model.Film{ID: id, Title: "The Matrix", Released: "1999-03-30", Director: "Lana Wachowski", Poster: "/p.jpg"})
	}
	for _, n := range ref.Seasons {
		out = append(out, model.Film{ID: n, Title: "Season", Season: &n, Poster: "/p.jpg"})
	}
	return out, f.err
}
func (f *fakeMovies) PosterURL(path string) string { return "https://image.tmdb.org/t/p/w342" + path }
func (f *fakeMovies) Poster(_ context.Context, path string) ([]byte, error) {
	if p, ok := f.posters[path]; ok {
		return p, f.err
	}
	return nil, tmdb.ErrNotFound
}

type movieFixture struct {
	artworkFixture
	src *fakeMovies
}

func newMovieFixture(t *testing.T) movieFixture {
	f := newArtworkFixture(t)
	src := &fakeMovies{posters: map[string][]byte{"/p.jpg": testPicture(t, 200, 300)}}
	f.h.movies = src
	f.h.movieFill.start(time.Hour) // the tests fill movies themselves
	return movieFixture{f, src}
}

func (f movieFixture) json(t *testing.T, method, path, body string, want int) map[string]any {
	t.Helper()
	code, b := f.call(method, path, "application/json", []byte(body))
	if code != want {
		t.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f movieFixture) add(t *testing.T, catalogID, extra string) string {
	t.Helper()
	return f.json(t, "POST", "/v1/library", `{"kind":"movie","title":"The Matrix","platform":"DVD","catalog":"tmdb","catalog_id":"`+catalogID+`"`+extra+`}`, 201)["id"].(string)
}

func (f movieFixture) get(t *testing.T, id string) model.Item {
	t.Helper()
	it, err := f.h.store.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func matchIDs(res map[string]any) string {
	var ids []string
	for _, m := range res["matches"].([]any) {
		ids = append(ids, m.(map[string]any)["id"].(string))
	}
	return strings.Join(ids, " ")
}

func film(id, title, year string, votes int) tmdb.Match {
	return tmdb.Match{ID: id, Kind: tmdb.KindFilm, Title: title, Released: year + "-01-01", Votes: votes}
}

func TestMovieSearchByBarcode(t *testing.T) {
	f := newMovieFixture(t)
	names := map[string]string{
		"883929301379": "Paramount - Gladiator [DIGITAL VIDEO DISC]",
		"794043140617": "Lord of the Rings: Trillogy - Ext Cut (Bluray)",
		"043396403437": "Breaking Bad: The Complete First Season (DVD)",
		"025192354625": "Heat Al Pacino Robert De Niro (DVD)",
	}
	f.h.productLookup = func(_ context.Context, codes []string) (barcode.Product, error) {
		return barcode.Product{Title: names[codes[0]], Source: "upcitemdb", Images: []string{"https://shop.example/a.jpg"}}, nil
	}
	rings := tmdb.Match{ID: "collection/119", Kind: tmdb.KindSet, Title: "The Lord of the Rings Collection"}
	f.src.films = map[string][]tmdb.Match{
		"gladiator": {film("movie/1", "Gladiator", "1992", 100), film("movie/98", "Gladiator", "2000", 18000)},
		"heat al":   {film("movie/5", "Heat Al Dente", "1970", 1)},
	}
	f.src.sets = map[string][]tmdb.Match{"lord of the rings": {rings}}
	f.src.shows = map[string][]tmdb.Match{"breaking bad": {{ID: "tv/1396", Kind: tmdb.KindShow, Title: "Breaking Bad", Votes: 9000}}}

	got := f.json(t, "GET", "/v1/search/movies?q=0+88392+93013+79", "", 200)
	if matchIDs(got) != "movie/98 movie/1" || got["format"] != "DVD" || got["title"] != "Gladiator" || got["region"] != "us" {
		t.Errorf("%v", got)
	}
	if got := f.json(t, "GET", "/v1/search/movies?q=794043140617", "", 200); matchIDs(got) != "collection/119" || got["edition"] != "Extended Edition" {
		t.Errorf("%v", got)
	}
	if got := f.json(t, "GET", "/v1/search/movies?q=043396403437", "", 200); matchIDs(got) != "tv/1396" || got["seasons"].([]any)[0] != 1.0 {
		t.Errorf("%v", got)
	}
	// Nothing is lost when TMDB is down or not set up: the name can be typed over.
	f.src.err = tmdb.ErrBusy
	if got := f.json(t, "GET", "/v1/search/movies?q=883929301379", "", 200); got["title"] != "Gladiator" || got["lookup_error"] == nil {
		t.Errorf("%v", got)
	}
	f.json(t, "GET", "/v1/search/movies?q=gladiator", "", 502)
	f.h.movies = nil
	if got := f.json(t, "GET", "/v1/search/movies?q=883929301379", "", 200); got["title"] != "Gladiator" || matchIDs(got) != "" {
		t.Errorf("%v", got)
	}
	f.json(t, "GET", "/v1/search/movies?q=gladiator", "", 503)
	f.h.productLookup = func(context.Context, []string) (barcode.Product, error) {
		return barcode.Product{}, &barcode.RateLimitError{}
	}
	if got := f.json(t, "GET", "/v1/search/movies?q=012569593251", "", 200); got["lookup_error"] != "The barcode lookups for now are used up" {
		t.Errorf("%v", got)
	}
}

func TestMovieSearchByTitle(t *testing.T) {
	f := newMovieFixture(t)
	dunes := []tmdb.Match{film("movie/841", "Dune", "1984", 3000), film("movie/438631", "Dune", "2021", 13000)}
	f.src.films = map[string][]tmdb.Match{
		"dune": dunes, "wonder woman 1984": {film("movie/464052", "Wonder Woman 1984", "2020", 7000)},
		"wonder woman": {film("movie/297762", "Wonder Woman", "2017", 19000)},
	}
	f.src.sets = map[string][]tmdb.Match{"dune": {{ID: "collection/726871", Kind: tmdb.KindSet, Title: "Dune Collection"}}}
	f.src.shows = map[string][]tmdb.Match{"friends": {{ID: "tv/1668", Kind: tmdb.KindShow, Title: "Friends"}}}
	for q, want := range map[string]string{
		"dune":              "movie/438631 movie/841 collection/726871",
		"dune 1984":         "movie/841 movie/438631",
		"wonder woman 1984": "movie/464052 movie/297762",
	} {
		if got := matchIDs(f.json(t, "GET", "/v1/search/movies?q="+strings.ReplaceAll(q, " ", "+"), "", 200)); got != want {
			t.Errorf("%s: %s", q, got)
		}
	}
	for year, want := range map[string]string{
		"1984": "movie/841 movie/438631 collection/726871",
		"1985": "movie/841 movie/438631 collection/726871", // a disc often has the year next to it
		"19":   "movie/438631 movie/841 collection/726871",
	} {
		if got := matchIDs(f.json(t, "GET", "/v1/search/movies?q=dune&year="+year, "", 200)); got != want {
			t.Errorf("year %s: %s", year, got)
		}
	}
	if got := f.json(t, "GET", "/v1/search/movies?q=friends+season+3", "", 200); matchIDs(got) != "tv/1668" || got["seasons"].([]any)[0] != 3.0 {
		t.Errorf("%v", got)
	}
	f.json(t, "GET", "/v1/search/movies?q=+", "", 400)
	f.json(t, "GET", "/v1/movies/parts?id=collection/2344", "", 200)
	f.json(t, "GET", "/v1/movies/parts?id=collection/1", "", 404)
}

func TestMovieFill(t *testing.T) {
	f := newMovieFixture(t)
	ctx := context.Background()
	f.json(t, "POST", "/v1/library", `{"kind":"movie","title":"x","platform":"DVD","catalog":"tmdb","catalog_id":"collection/1"}`, 400)
	f.json(t, "POST", "/v1/library", `{"kind":"music","title":"x","platform":"CD","catalog":"tmdb","catalog_id":"movie/603"}`, 400)
	id := f.add(t, "movie/603", `,"details":{"disc_region":"1"},"check_owned":true`)

	f.src.err = errors.New("offline")
	if f.h.fillMovies(ctx) {
		t.Fatal("a failed lookup counted as done")
	}
	f.src.err = nil
	if !f.h.fillMovies(ctx) {
		t.Fatal("not filled")
	}
	got := f.get(t, id)
	d := got.Movie()
	if len(d.Films) != 1 || d.Films[0].Director != "Lana Wachowski" || d.DiscRegion != "1" || got.CoverURL == nil {
		t.Fatalf("%+v", got)
	}
	gets := f.src.gets
	if f.h.fillMovies(ctx); f.src.gets != gets {
		t.Error("looked up again")
	}

	// The same film again is a copy, another film of that name isn't.
	again := `{"kind":"movie","title":"The Matrix","platform":"DVD","catalog":"tmdb","catalog_id":"movie/603","check_owned":true}`
	f.json(t, "POST", "/v1/library", again, 409)
	f.json(t, "POST", "/v1/library", strings.Replace(again, "603", "9", 1), 201)

	f.src.films = map[string][]tmdb.Match{"matrix": {film("movie/603", "The Matrix", "1999", 1)}}
	if owned := f.json(t, "GET", "/v1/search/movies?q=matrix", "", 200)["owned"].([]any); len(owned) != 1 {
		t.Errorf("%v", owned)
	}
	// A director finds the film.
	if code, csv := f.call("GET", "/v1/library.csv?kind=movie&q=wachowski", "", nil); code != 200 || !strings.Contains(string(csv), "movie/603") {
		t.Errorf("%d %s", code, csv)
	}
	// A phone that edited it before it had the films doesn't remove them.
	stale := got
	stale.Details, stale.UpdatedAt = json.RawMessage(`{"disc_region":"2"}`), time.Now().UTC().Add(time.Second)
	if _, err := f.h.store.Sync(ctx, 0, []model.Item{stale}, time.Now().Add(time.Minute), "movie"); err != nil {
		t.Fatal(err)
	}
	if d := f.get(t, id).Movie(); d.DiscRegion != "2" || len(d.Films) != 1 {
		t.Errorf("%+v", d)
	}
}

func TestMovieImport(t *testing.T) {
	f := newMovieFixture(t)
	ctx := context.Background()
	id := f.add(t, "tv/1396/1,2", `,"details":{"disc_region":"B"}`)
	f.h.fillMovies(ctx)
	_, csv := f.call("GET", "/v1/library.csv?kind=movie", "", nil)
	if _, err := f.h.store.DB.Exec(`DELETE FROM library_items; DELETE FROM catalog_lookups`); err != nil {
		t.Fatal(err)
	}
	if code, b := f.call("POST", "/v1/library/import?kind=movie", "text/csv", csv); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.fillMovies(ctx)
	if got := f.get(t, id); len(got.Movie().Films) != 2 || got.Movie().DiscRegion != "B" || got.CoverURL == nil {
		t.Fatalf("%+v", got)
	}
}

// age makes a movie's films look as if they were fetched long ago.
func (f movieFixture) age(t *testing.T, id string, days int) {
	t.Helper()
	at := model.FormatTime(time.Now().AddDate(0, 0, -days))
	for _, q := range []string{
		`UPDATE library_items SET details = json_set(details, '$.films_at', ?) WHERE id = ?`,
		`UPDATE catalog_lookups SET fetched_at = ? WHERE item_id = ?`,
	} {
		if _, err := f.h.store.DB.Exec(q, at, id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMovieRefreshKeepsOldData(t *testing.T) {
	f := newMovieFixture(t)
	ctx := context.Background()
	id := f.add(t, "movie/603", `,"notes":"Mine"`)
	f.h.fillMovies(ctx)
	first := f.get(t, id)

	// Old data is fetched again, and the same poster doesn't get a new id.
	f.age(t, id, 151)
	f.h.fillMovies(ctx)
	got := f.get(t, id)
	if f.src.gets != 2 || got.Movie().FilmsAge(time.Now()) > time.Hour || *got.CoverID != *first.CoverID {
		t.Fatalf("%d %+v", f.src.gets, got)
	}
	f.src.posters["/p.jpg"] = testPicture(t, 220, 330)
	f.age(t, id, 151)
	f.h.fillMovies(ctx)
	if got = f.get(t, id); *got.CoverID == *first.CoverID {
		t.Error("kept the old poster")
	}

	// Without an answer, or without a key, it stays however old it is.
	kept := func(why string) {
		t.Helper()
		f.age(t, id, 400)
		f.h.fillMovies(ctx)
		if got := f.get(t, id); len(got.Movie().Films) != 1 || got.CoverURL == nil || got.Notes != "Mine" {
			t.Fatalf("%s: %+v", why, got)
		}
	}
	f.src.err = errors.New("offline")
	kept("offline")
	f.src.err = tmdb.ErrNotFound
	kept("gone from TMDB")
	f.src.err = nil
	movies := f.h.movies
	f.h.movies = nil
	kept("no key")

	// It is still refreshed once that works.
	f.h.movies = movies
	f.h.fillMovies(ctx)
	if age := f.get(t, id).Movie().FilmsAge(time.Now()); age > time.Hour {
		t.Errorf("not refreshed: %s", age)
	}
}

func TestKeepMissingFilms(t *testing.T) {
	item := model.Item{Kind: model.KindMovie, Details: json.RawMessage(`{"films":[{"id":1,"title":"A"},{"id":2,"title":"B"}]}`)}
	got := keepMissing([]model.Film{{ID: 2, Title: "New B"}}, item, tmdb.Ref{Films: []int{1, 2}})
	if len(got) != 2 || got[0].Title != "A" || got[1].Title != "New B" {
		t.Errorf("%+v", got)
	}
	// Films of something else aren't carried over.
	got = keepMissing([]model.Film{{ID: 3}}, item, tmdb.Ref{Films: []int{3, 4}})
	if len(got) != 1 || got[0].ID != 3 {
		t.Errorf("%+v", got)
	}
}

// solid is a picture without white edges.
func solid(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		c := color.RGBA{40, 60, 120, 255}
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMovieCasePicture(t *testing.T) {
	f := newMovieFixture(t)
	ctx := context.Background()
	shop := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size := map[string][2]int{"/case.png": {355, 500}, "/square.png": {500, 500}, "/small.png": {71, 100}}[r.URL.Path]
		_, _ = w.Write(solid(t, size[0], size[1]))
	}))
	defer shop.Close()
	f.h.pictures = shop.Client()
	source := func(id string) string {
		s, err := f.h.store.CoverSource(ctx, f.get(t, id).CoverID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for code, tc := range map[string]struct {
		pictures []string
		want     string
	}{
		"883929301379": {[]string{"/square.png", "/case.png"}, "barcode:" + shop.URL + "/case.png"},
		"794043140617": {[]string{"/square.png", "/small.png"}, "tmdb:/p.jpg"},
	} {
		var links []string
		for _, p := range tc.pictures {
			links = append(links, shop.URL+p)
		}
		if err := f.h.store.SaveBarcodeCheck(ctx, code, "The Matrix (DVD)", links); err != nil {
			t.Fatal(err)
		}
		id := f.add(t, "movie/603", `,"barcode":"`+code+`"`)
		f.h.fillMovies(ctx)
		if got := source(id); got != tc.want {
			t.Errorf("%s: %s", code, got)
		}
		// Both kinds can be picked by hand, and a picked poster is refreshed.
		if opts := f.json(t, "GET", "/v1/library/"+id+"/artwork", "", 200)["options"].([]any); len(opts) != 3 {
			t.Errorf("%v", opts)
		}
		f.json(t, "PUT", "/v1/library/"+id+"/artwork", `{"option":"tmdb:/p.jpg"}`, 200)
		f.age(t, id, 151)
		f.src.posters["/p.jpg"] = testPicture(t, 240, 360)
		f.h.fillMovies(ctx)
		if match, _ := f.h.store.BoxMatch(ctx, id); !match.Chosen() || source(id) != "tmdb:/p.jpg" {
			t.Errorf("%+v %s", match, source(id))
		}
	}
	if items, _ := f.h.store.List(ctx, store.ListFilter{Kind: model.KindMovie}); len(items) != 2 {
		t.Errorf("%d", len(items))
	}
}
