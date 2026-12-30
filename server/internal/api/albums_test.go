package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"game-db/internal/model"
	"game-db/internal/musicbrainz"
	"game-db/internal/store"
)

const (
	pressingUS = "081ea37e-db59-4332-8cd2-ad020cb93af6"
	pressingEU = "a4a1bf75-b90a-4c79-b0eb-c191688cf53d"
)

type fakeAlbums struct {
	codes    []string
	text     string
	err      error
	noCovers bool
	badCover string
	covers   int
	picture  []byte
	gets     int
}

func (f *fakeAlbums) release(id string) musicbrainz.Release {
	return musicbrainz.Release{ID: id, Title: "Rumours", Artist: "Fleetwood Mac", ArtistSort: "Fleetwood Mac", Label: "Warner Bros.",
		CatalogNumber: "BSK 3010", Date: "1977-02-04", FirstReleased: "1977-02-04", Format: "Vinyl", Media: `12" Vinyl`,
		Discs: []model.AlbumDisc{{Format: `12" Vinyl`, Tracks: []model.AlbumTrack{{Number: "A2", Title: "Dreams", Seconds: 254}}}}}
}
func (f *fakeAlbums) ByBarcode(_ context.Context, codes []string, _ string) ([]musicbrainz.Release, error) {
	f.codes = codes
	return []musicbrainz.Release{f.release(pressingUS), f.release(pressingEU)}, f.err
}
func (f *fakeAlbums) Search(_ context.Context, text, format string) ([]musicbrainz.Release, error) {
	f.text = text + "/" + format
	return []musicbrainz.Release{f.release(pressingUS)}, f.err
}
func (f *fakeAlbums) Pressings(_ context.Context, albumID, format string) ([]musicbrainz.Release, error) {
	f.text = albumID + "/" + format
	return []musicbrainz.Release{f.release(pressingUS)}, f.err
}
func (f *fakeAlbums) Suggest(_ context.Context, text string) ([]musicbrainz.Album, error) {
	return []musicbrainz.Album{{ID: pressingEU, Title: "Rumours", Artist: text}}, f.err
}
func (f *fakeAlbums) Release(_ context.Context, id string) (musicbrainz.Release, error) {
	f.gets++
	return f.release(id), f.err
}
func (f *fakeAlbums) Cover(_ context.Context, r musicbrainz.Release) ([]byte, error) {
	f.covers++
	if f.noCovers || r.ID == f.badCover {
		return nil, errors.New("offline")
	}
	if f.picture == nil {
		return nil, musicbrainz.ErrNotFound
	}
	return f.picture, nil
}

func TestAlbumLookup(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	src := &fakeAlbums{picture: testPicture(t, 300, 300)}
	f.h.albums = src
	f.h.albumCooldown.start(time.Hour) // the test fills albums itself
	call := func(method, path, body string, want int) map[string]any {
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

	found := call("GET", "/v1/search/albums?q=0+75992+73132+4", "", 200)
	if found["barcode"] != "075992731324" || len(src.codes) != 2 || len(found["releases"].([]any)) != 2 || len(found["owned"].([]any)) != 0 {
		t.Fatalf("%v %v", found, src.codes)
	}
	for text, format := range map[string]string{"BSK 3010": "Vinyl", "1989": ""} {
		if got := call("GET", "/v1/search/albums?q="+strings.ReplaceAll(text, " ", "+")+"&format="+format, "", 200); got["barcode"] != "" || src.text != text+"/"+format {
			t.Errorf("%v %q", got["barcode"], src.text)
		}
	}
	call("GET", "/v1/search/albums?q=+", "", 400)

	if got := call("GET", "/v1/suggest/albums?q=fleet", "", 200)["albums"].([]any); len(got) != 1 || got[0].(map[string]any)["artist"] != "fleet" {
		t.Errorf("%v", got)
	}
	if got := call("GET", "/v1/search/albums?album="+pressingEU+"&format=Vinyl", "", 200); len(got["releases"].([]any)) != 1 || src.text != pressingEU+"/Vinyl" {
		t.Errorf("%v %q", got, src.text)
	}
	call("GET", "/v1/search/albums?album=x+OR+y", "", 400)
	src.err = musicbrainz.ErrBusy
	call("GET", "/v1/suggest/albums?q=fleet", "", 502)
	src.err = nil

	add := func(pressing, title, artist string) string {
		return `{"kind":"music","title":"` + title + `","platform":"Vinyl","barcode":"075992731324","catalog":"musicbrainz","catalog_id":"` + pressing +
			`","details":{"artist":"` + artist + `","label":"My label"},"check_owned":true}`
	}
	call("POST", "/v1/library", strings.Replace(add(pressingUS, "Rumours", "x"), pressingUS, "b1", 1), 400)
	call("POST", "/v1/library", `{"kind":"music","title":"x","platform":"CD","details":[1]}`, 400)
	id := call("POST", "/v1/library", add(pressingUS, "Rumours", "Fleetwood Mac"), 201)["id"].(string)
	call("POST", "/v1/library", add(pressingUS, "Rumours", "Fleetwood Mac"), 409)
	if owned := call("GET", "/v1/search/albums?q=rumours", "", 200)["owned"].([]any); len(owned) != 1 || owned[0].(map[string]any)["artist"] != "Fleetwood Mac" {
		t.Fatalf("%v", owned)
	}

	// Without the catalog, nothing is lost and it is asked again later.
	src.err = errors.New("offline")
	if f.h.fillAlbums(ctx) {
		t.Fatal("a failed lookup counted as done")
	}
	src.err = nil
	if !f.h.fillAlbums(ctx) {
		t.Fatal("not filled")
	}
	got, err := f.h.store.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	d := got.Album()
	if len(d.Discs) != 1 || d.Discs[0].Tracks[0].Title != "Dreams" || d.Label != "My label" || d.CatalogNumber != "BSK 3010" || got.CoverURL == nil {
		t.Fatalf("%+v %v", d, got.CoverURL)
	}
	gets := src.gets
	if f.h.fillAlbums(ctx); src.gets != gets {
		t.Error("looked up again")
	}

	// Editing keeps the tracks, and an empty field is removed.
	edited := call("PATCH", "/v1/library/"+id, `{"details":{"artist":"FM","label":""}}`, 200)["details"].(map[string]any)
	if edited["artist"] != "FM" || edited["label"] != nil || edited["discs"] == nil {
		t.Fatalf("%v", edited)
	}

	// A song finds its album, also in the export, which has the artist.
	code, csv := f.call("GET", "/v1/library.csv?kind=music&q=dreams&sort=artist", "", nil)
	if code != 200 || !strings.Contains(string(csv), pressingUS) || !strings.Contains(string(csv), "FM") {
		t.Fatalf("%d %s", code, csv)
	}
	if _, none := f.call("GET", "/v1/library.csv?kind=music&q=seconds", "", nil); strings.Contains(string(none), pressingUS) {
		t.Error("the search looks at the names of fields")
	}
	// Imported into an empty library, the album comes back with its tracks.
	if _, err := f.h.store.DB.Exec(`DELETE FROM library_items; DELETE FROM catalog_lookups`); err != nil {
		t.Fatal(err)
	}
	if code, b := f.call("POST", "/v1/library/import?kind=music", "text/csv", csv); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.fillAlbums(ctx)
	if got, err := f.h.store.Get(ctx, id); err != nil || got.Album().Artist != "FM" || len(got.Album().Discs) != 1 || got.CoverURL == nil {
		t.Fatalf("%+v %v", got, err)
	}
}

// A picture picked by hand stays, and an album without a cover isn't asked for
// on every visit.
func TestAlbumCovers(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	src := &fakeAlbums{}
	f.h.albums = src
	f.h.albumCooldown.start(time.Hour)
	code, b := f.call("POST", "/v1/library", "application/json", []byte(
		`{"kind":"music","title":"Rumours","platform":"Vinyl","catalog":"musicbrainz","catalog_id":"`+pressingUS+`"}`))
	var added model.Item
	if err := json.Unmarshal(b, &added); err != nil || code != 201 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.fillAlbums(ctx)
	f.h.fillAlbums(ctx)
	if got, _ := f.h.store.Get(ctx, added.ID); src.gets != 1 || got.CoverURL != nil || len(got.Album().Discs) != 1 {
		t.Fatalf("%d %+v", src.gets, got)
	}
	path := "/v1/library/" + added.ID + "/artwork"
	if code, b := f.call("PUT", path, "image/png", testPicture(t, 200, 200)); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	mine, _ := f.h.store.Get(ctx, added.ID)
	src.picture = testPicture(t, 300, 300)
	if err := f.h.fetchAlbumCover(ctx, added.ID, pressingUS, src.release(pressingUS)); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.h.store.Get(ctx, added.ID); *got.CoverID != *mine.CoverID {
		t.Error("replaced a picture picked by hand")
	}
	// Going back to automatic art asks again.
	if code, b := f.call("DELETE", path, "", nil); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.fillAlbums(ctx)
	if got, _ := f.h.store.Get(ctx, added.ID); got.CoverURL == nil || *got.CoverID == *mine.CoverID {
		t.Errorf("%+v", got)
	}
}

// The site with the covers can be down while the one with the tracks is up.
func TestTracksArriveWithoutCovers(t *testing.T) {
	f := newArtworkFixture(t)
	src := &fakeAlbums{noCovers: true, picture: testPicture(t, 300, 300)}
	f.h.albums = src
	f.h.albumCooldown.start(time.Hour)
	for _, id := range []string{pressingUS, pressingEU} {
		if code, b := f.call("POST", "/v1/library", "application/json", []byte(
			`{"kind":"music","title":"Rumours","platform":"Vinyl","catalog":"musicbrainz","catalog_id":"`+id+`"}`)); code != 201 {
			t.Fatalf("%d %s", code, b)
		}
	}
	check := func(done, covers bool) {
		t.Helper()
		if got := f.h.fillAlbums(context.Background()); got != done {
			t.Errorf("done: %v", got)
		}
		items, _ := f.h.store.List(context.Background(), store.ListFilter{Kind: "music"})
		for _, it := range items {
			if len(it.Album().Discs) != 1 || (it.CoverURL != nil) != covers {
				t.Errorf("%+v", it)
			}
		}
	}
	check(false, false)
	src.noCovers = false
	check(true, true)
}

func TestOneFailedCoverDoesNotHoldUpTheRest(t *testing.T) {
	f := newArtworkFixture(t)
	src := &fakeAlbums{picture: testPicture(t, 300, 300)}
	f.h.albums = src
	f.h.albumCooldown.start(time.Hour)
	for _, last := range "012345" {
		id := pressingUS[:35] + string(last)
		if code, b := f.call("POST", "/v1/library", "application/json", []byte(
			`{"kind":"music","title":"Rumours","platform":"Vinyl","catalog":"musicbrainz","catalog_id":"`+id+`"}`)); code != 201 {
			t.Fatalf("%d %s", code, b)
		}
	}
	src.noCovers = true
	if f.h.fillAlbums(context.Background()) || src.covers != maxBackfillErrors {
		t.Errorf("asked for %d covers", src.covers)
	}
	src.noCovers, src.badCover = false, pressingUS[:35]+"2"
	if f.h.fillAlbums(context.Background()) {
		t.Error("the failed cover isn't tried again")
	}
	items, _ := f.h.store.List(context.Background(), store.ListFilter{Kind: "music"})
	got := 0
	for _, it := range items {
		if it.CoverURL != nil {
			got++
		}
	}
	if got != 5 {
		t.Errorf("%d covers", got)
	}
}

func TestSamePressing(t *testing.T) {
	album := func(artist, pressing string) model.Item {
		it := model.Item{Kind: model.KindMusic, Details: json.RawMessage(`{"artist":"` + artist + `"}`)}
		if pressing != "" {
			it.CatalogID = &pressing
		}
		return it
	}
	for name, tc := range map[string]struct {
		a, b model.Item
		want bool
	}{
		"other artist":    {album("Queen", ""), album("ABBA", ""), false},
		"spelling":        {album("AC/DC", ""), album("ACDC", ""), true},
		"unknown artist":  {album("", ""), album("ABBA", ""), true},
		"other pressing":  {album("ABBA", "1"), album("ABBA", "2"), false},
		"pressing or not": {album("ABBA", "1"), album("ABBA", ""), true},
	} {
		if got := sameArtist(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
