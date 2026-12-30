package musicbrainz

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSuggest(t *testing.T) {
	var queries []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query().Get("query"))
		_, _ = w.Write([]byte(`{"release-groups":[
			{"id":"1","title":"Rumours Live","count":3,"primary-type":"Album","secondary-types":["Live"]},
			{"id":"2","title":"Rumours","count":83,"primary-type":"Album","first-release-date":"1977-02-04","artist-credit":[{"name":"Fleetwood Mac"}]}]}`))
	})
	ctx := context.Background()
	got, err := c.Suggest(ctx, "Fleetwood  Rumou")
	if err != nil || len(got) != 2 || got[0].Artist != "Fleetwood Mac" || got[0].Released != "1977-02-04" || got[1].Type != "Live" {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].CoverURL != c.CoverURL+"/release-group/2/front-250" {
		t.Error(got[0].CoverURL)
	}
	// The "+" that makes the words required has to arrive.
	want := `+((releasegroup:("fleetwood") OR artist:("fleetwood")) AND (releasegroup:("rumou" OR rumou*) OR artist:("rumou" OR rumou*))) releases:`
	if !strings.HasPrefix(queries[0], want) {
		t.Errorf("%s", queries[0])
	}
	if _, err := c.Suggest(ctx, "fleetwood rumou "); err != nil || len(queries) != 1 {
		t.Errorf("asked again: %d %v", len(queries), err)
	}
	for _, short := range []string{"", " u2", "& - ?"} {
		if got, err := c.Suggest(ctx, short); err != nil || got == nil || len(got) != 0 || len(queries) != 1 {
			t.Errorf("%q: %v %v", short, got, err)
		}
	}
}

func TestSuggestQuery(t *testing.T) {
	for text, want := range map[string]string{
		"hall & oates":  `"hall"`,
		"whats going":   `("whats" OR "what's")`,
		"motörh":        `("motörh" OR motörh*)`,
		"ac/dc":         `("ac/dc")`,
		`a*:) "or \ xy`: `("a*:)")`,
	} {
		if got := suggestQuery(text); !strings.Contains(got, want) || strings.Contains(got, `"&"`) || strings.Contains(got, `\`) {
			t.Errorf("%q: %s", text, got)
		}
	}
}

func TestPressings(t *testing.T) {
	var query string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("query")
		_, _ = w.Write([]byte(`{"releases":[{"id":"1","country":"DE","media":[{"format":"12\" Vinyl"}]},{"id":"2","country":"US","media":[{"format":"12\" Vinyl"}]}]}`))
	})
	id := "081ea37e-db59-4332-8cd2-ad020cb93af6"
	got, err := c.Pressings(context.Background(), id, "Vinyl")
	if err != nil || len(got) != 2 || got[0].Country != "US" || query != "rgid:"+id+" AND format:*vinyl*" {
		t.Errorf("%+v %v %s", got, err, query)
	}
	query = ""
	if got, err := c.Pressings(context.Background(), "x OR y", ""); err != nil || len(got) != 0 || query != "" {
		t.Errorf("%v %v %q", got, err, query)
	}
}

// Text typed over gives its turn back.
func TestCancelledRequestFreesItsTurn(t *testing.T) {
	c := New("")
	c.Pace = time.Hour
	if err := c.wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := c.next
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(10*time.Millisecond, cancel)
	if c.wait(ctx) == nil || !c.next.Equal(before) {
		t.Errorf("%v, not %v", c.next, before)
	}
}
