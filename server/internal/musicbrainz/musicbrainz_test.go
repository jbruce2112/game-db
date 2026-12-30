package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"game-db/internal/model"
)

// The files in testdata are real answers for Fleetwood Mac's Rumours.
func testClient(t *testing.T, serve http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(serve)
	t.Cleanup(srv.Close)
	c := New("")
	c.URL, c.CoverURL, c.Pace = srv.URL, srv.URL, time.Millisecond
	return c
}

func answer(t *testing.T, w http.ResponseWriter, file string) {
	raw, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Error(err)
	}
	_, _ = w.Write(raw)
}

func TestByBarcode(t *testing.T) {
	busy := 2
	var query, agent string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if busy--; busy >= 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		query, agent = r.URL.Query().Get("query"), r.UserAgent()
		answer(t, w, "barcode.json")
	})
	got, err := c.ByBarcode(context.Background(), []string{"075992731324", "0075992731324"}, "075992731324")
	if err != nil || len(got) != 9 {
		t.Fatalf("%d %v", len(got), err)
	}
	if query != `barcode:(075992731324 OR 0075992731324) OR catno:"075992731324"` || !strings.HasPrefix(agent, "MediaLibrary/") {
		t.Errorf("%q %q", query, agent)
	}
	first := got[0]
	if first.Country != "US" || first.Region != "us" || first.Artist != "Fleetwood Mac" || first.Label != "Warner Bros. Records" ||
		first.CatalogNumber != "3010-2" || first.Format != "CD" || first.Media != "CD" || first.Tracks != 11 {
		t.Errorf("%+v", first)
	}
	for _, r := range got {
		if r.Edition != "" {
			t.Errorf("%q isn't an edition", r.Edition)
		}
	}
}

func TestSearchQuery(t *testing.T) {
	var query string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("query")
		_, _ = w.Write([]byte(`{"releases":[
			{"id":"1","title":"A","media":[{"format":"Digital Media"}]},
			{"id":"2","title":"B","status":"Pseudo-Release","media":[{"format":"CD"}]},
			{"id":"3","title":"C","media":[{"format":"CD"},{"format":"CD"},{"format":"DVD"}],"disambiguation":"deluxe edition"}]}`))
	})
	got, err := c.Search(context.Background(), `mac "rumours`, "Vinyl")
	if err != nil || len(got) != 1 || got[0].Media != "2 × CD + DVD" || got[0].Edition != "Deluxe edition" {
		t.Fatalf("%+v %v", got, err)
	}
	want := `(catno:"mac rumours" OR ((release:"mac" OR artist:"mac") AND (release:"rumours" OR artist:"rumours"))) AND format:*vinyl*`
	if query != want {
		t.Errorf("%s", query)
	}
	if got, err := c.Search(context.Background(), ` " `, ""); err != nil || len(got) != 0 {
		t.Errorf("%v %v", got, err)
	}
}

func TestReleaseDetails(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if inc := r.URL.Query().Get("inc"); inc != "recordings artist-credits labels release-groups" {
			t.Errorf("%q", inc)
		}
		answer(t, w, "release.json")
	})
	r, err := c.Release(context.Background(), "081ea37e-db59-4332-8cd2-ad020cb93af6")
	if err != nil {
		t.Fatal(err)
	}
	d := r.Details()
	if r.Format != "Vinyl" || d.Media != `12" Vinyl` || d.Released != "1977-02-04" || d.FirstReleased != "1977-02-04" || len(d.Discs) != 1 {
		t.Fatalf("%+v", d)
	}
	if got, want := d.Discs[0].Tracks[1], (model.AlbumTrack{Number: "ONE 2", Title: "Dreams", Seconds: 254}); got != want {
		t.Errorf("%+v", got)
	}
	if _, err := c.Release(context.Background(), "../artist"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestBusyStopsInTime(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	c.Pace = 40 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Search(ctx, "rumours", ""); !errors.Is(err, ErrBusy) || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestCoverFallsBackToTheAlbum(t *testing.T) {
	var paths []string
	found := true
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if found && strings.HasPrefix(r.URL.Path, "/release-group/") {
			_, _ = w.Write([]byte("picture"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	r := Release{ID: "p", GroupID: "g"}
	if raw, err := c.Cover(context.Background(), r); err != nil || string(raw) != "picture" || len(paths) != 2 {
		t.Errorf("%q %v %v", raw, err, paths)
	}
	found = false
	if _, err := c.Cover(context.Background(), r); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestFormats(t *testing.T) {
	for in, want := range map[string]string{
		`7" Vinyl`: "Vinyl", "Enhanced CD": "CD", "SHM-CD": "CD", "Hybrid SACD": "SACD", "Cassette": "Cassette", "VCD": "VCD", "DVD-Video": "DVD-Video", "": "",
	} {
		if got := format(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
