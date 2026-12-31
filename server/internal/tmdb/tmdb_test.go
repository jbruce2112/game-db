package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The replies are shortened from the examples in TMDB's documentation.
func testClient(t *testing.T, key string) (*Client, *http.Request) {
	t.Helper()
	last := &http.Request{}
	replies := map[string]string{
		"/search/movie":      `{"results":[{"id":603,"title":"The Matrix","original_title":"The Matrix","release_date":"1999-03-30","poster_path":"/aB1.jpg","vote_count":24000}]}`,
		"/search/collection": `{"results":[{"id":2344,"name":"The Matrix Collection","poster_path":null}]}`,
		"/search/tv":         `{"results":[{"id":1396,"name":"Breaking Bad","first_air_date":"2008-01-20"}]}`,
		"/movie/603":         `{"id":603,"title":"The Matrix","release_date":"1999-03-30","runtime":136,"poster_path":"/aB1.jpg","credits":{"crew":[{"name":"Lana Wachowski","job":"Director"},{"name":"Bill Pope","job":"Director of Photography"},{"name":"Lilly Wachowski","job":"Director"}]}}`,
		"/collection/2344": `{"name":"The Matrix Collection","parts":[{"id":604,"title":"The Matrix Reloaded","release_date":"2003-05-15"},
			{"id":603,"title":"The Matrix","release_date":"1999-03-30"},{"id":9,"title":"Next","release_date":""}]}`,
		"/tv/1396": `{"name":"Breaking Bad","poster_path":"/show.jpg","created_by":[{"name":"Vince Gilligan"}],"seasons":[
			{"season_number":0,"name":"Specials","episode_count":9},{"season_number":1,"name":"Season 1","air_date":"2008-01-20","episode_count":7,"poster_path":"/s1.jpg"},
			{"season_number":2,"name":"Season 2","air_date":"2009-03-08","episode_count":13}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*last = *r
		body, ok := replies[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := New(key)
	c.URL = srv.URL
	return c, last
}

func TestSearch(t *testing.T) {
	ctx := context.Background()
	c, last := testClient(t, "short")
	films, err := c.Films(ctx, "matrix", 1999)
	if err != nil || len(films) != 1 || films[0].ID != "movie/603" || films[0].PosterURL != "https://image.tmdb.org/t/p/w342/aB1.jpg" {
		t.Fatalf("%+v %v", films, err)
	}
	if q := last.URL.Query(); q.Get("api_key") != "short" || q.Get("year") != "1999" || last.Header.Get("Authorization") != "" {
		t.Errorf("%v", last.URL)
	}
	if sets, err := c.Sets(ctx, "matrix"); err != nil || sets[0].ID != "collection/2344" || sets[0].PosterURL != "" {
		t.Fatalf("%+v %v", sets, err)
	}
	c, last = testClient(t, "a.long.token")
	if shows, err := c.Shows(ctx, "breaking"); err != nil || shows[0].ID != "tv/1396" || shows[0].Released != "2008-01-20" {
		t.Fatalf("%+v %v", shows, err)
	}
	if last.Header.Get("Authorization") != "Bearer a.long.token" || last.URL.Query().Has("api_key") {
		t.Errorf("%v", last.URL)
	}
}

func TestPartsAndContents(t *testing.T) {
	ctx := context.Background()
	c, _ := testClient(t, "short")
	set, err := c.Parts(ctx, "collection/2344")
	if err != nil || set.Prefix != "movie/" || len(set.Parts) != 2 || set.Parts[0].Number != 603 {
		t.Fatalf("%+v %v", set, err)
	}
	show, err := c.Parts(ctx, "tv/1396")
	if err != nil || show.Prefix != "tv/1396/" || len(show.Parts) != 3 || show.Parts[1].Episodes != 7 {
		t.Fatalf("%+v %v", show, err)
	}
	if _, err := c.Parts(ctx, "movie/603"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	// 7 was removed from TMDB.
	films, err := c.Contents(ctx, Ref{Films: []int{603, 7}})
	if err != nil || len(films) != 1 || films[0].Director != "Lana Wachowski, Lilly Wachowski" || films[0].Minutes != 136 {
		t.Fatalf("%+v %v", films, err)
	}
	seasons, err := c.Contents(ctx, Ref{Show: 1396, Seasons: []int{1, 2}})
	if err != nil || len(seasons) != 2 || seasons[0].Title != "Breaking Bad: Season 1" || seasons[0].Poster != "/s1.jpg" ||
		seasons[1].Poster != "/show.jpg" || *seasons[1].Season != 2 || seasons[0].Creator != "Vince Gilligan" {
		t.Fatalf("%+v %v", seasons, err)
	}
	if _, err := c.Contents(ctx, Ref{Films: []int{7}}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestErrorsLeaveOutTheKey(t *testing.T) {
	c := New("secretkey")
	c.URL = "http://127.0.0.1:1"
	if _, err := c.Films(context.Background(), "x", 0); err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Error(err)
	}
}

func TestRef(t *testing.T) {
	for s, want := range map[string]bool{
		"movie/603": true, "movie/603,604": true, "tv/1396/0": true, "tv/1396/1,2": true,
		"movie/": false, "movie/0": false, "movie/603,603": false, "movie/6,": false, "tv/1396": false, "tv/0/1": false,
		"collection/2344": false, "movie/603/../x": false, "": false,
	} {
		if ValidRef(s) != want {
			t.Errorf("%s: %v", s, !want)
		}
	}
}
