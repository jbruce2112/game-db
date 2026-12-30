package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/store"
)

// An album must never reach a game catalog, a game price search, or the list
// that older apps show, even when it is opened, edited, or synced.
func TestAlbumsStayOutOfGameFeatures(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	var outside atomic.Int64
	count := func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "token") {
			return 200, `{"access_token":"t","expires_in":3600}`
		}
		if !strings.Contains(r.URL.Path, "/platform") { // the list of consoles
			outside.Add(1)
		}
		return 200, `[]`
	}
	useIGDB(f.h, count)
	useEbay(f.h, count)
	f.h.barcodeChecks.pace = time.Millisecond
	f.h.barcodeChecks.look = func(context.Context, string) (barcode.CheckResult, error) {
		outside.Add(1)
		return barcode.CheckResult{Remaining: -1}, nil
	}
	if err := f.h.store.SetSetting(ctx, barcodeChecksSetting, "on"); err != nil {
		t.Fatal(err)
	}
	// Leave only the album, so that every lookup is one too many.
	if _, err := f.h.store.DB.Exec(`DELETE FROM library_items`); err != nil {
		t.Fatal(err)
	}

	const id = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	// "Genesis" is spelled the library's way for games, but is left as typed here.
	album := `{"id":"` + id + `","kind":"music","title":"Discovery","platform":"genesis","completeness":"unknown","notes":"",
		"barcode":"724384960650","igdb_game_id":7,"catalog":"musicbrainz","catalog_id":"b1","details":{"artist":"Daft Punk"},
		"created_at":"2026-12-29T12:00:00Z","updated_at":"2026-12-29T12:00:00Z"}`
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		code, b := f.call(method, path, "application/json", []byte(body))
		if code != want {
			t.Fatalf("%s %s: %d %s", method, path, code, b)
		}
		return b
	}
	changes := func(b []byte) []map[string]any {
		t.Helper()
		var out struct{ Changes []map[string]any }
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out.Changes
	}
	got := changes(call("POST", "/v1/sync", `{"cursor":0,"changes":[`+album+`],"kinds":["game","music"]}`, 200))
	if len(got) != 1 || got[0]["kind"] != "music" || got[0]["platform"] != "genesis" || got[0]["box_art_waiting"] != nil || got[0]["box_cover_url"] != nil {
		t.Fatalf("%v", got)
	}
	if got := changes(call("POST", "/v1/sync", `{"cursor":0,"changes":[]}`, 200)); len(got) != 0 {
		t.Fatalf("an older app got %v", got)
	}
	call("POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","kind":"book"}]}`, 400)

	var list struct {
		Items         []any
		CoversPending int `json:"covers_pending"`
		BoxesPending  int `json:"boxes_pending"`
		PricesPending int `json:"prices_pending"`
	}
	if err := json.Unmarshal(call("GET", "/v1/library", "", 200), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items)+list.CoversPending+list.BoxesPending+list.PricesPending != 0 {
		t.Fatalf("%+v", list)
	}
	if csv := string(call("GET", "/v1/library.csv", "", 200)); strings.Contains(csv, "Discovery") {
		t.Fatalf("%s", csv)
	}
	review := string(call("GET", "/v1/barcode-review", "", 200))
	if strings.Contains(review, "Discovery") || strings.Contains(review, "724384960650") {
		t.Fatalf("%s", review)
	}

	path := "/v1/library/" + id
	call("GET", path, "", 200)
	call("GET", path+"/cover", "", 404)
	call("GET", path+"/box-cover", "", 404)
	if b := string(call("GET", path+"/artwork", "", 200)); strings.Contains(b, "launchbox") {
		t.Fatalf("%s", b)
	}
	var edited map[string]any
	if err := json.Unmarshal(call("PATCH", path, `{"platform":"mega drive","title":"Homework"}`, 200), &edited); err != nil {
		t.Fatal(err)
	}
	if edited["platform"] != "mega drive" || edited["kind"] != "music" || edited["catalog_id"] != "b1" {
		t.Fatalf("%v", edited)
	}

	f.h.backfillMissingCovers(ctx)
	f.h.backfillMissingBoxCovers(ctx)
	f.h.backfillPrices(ctx)
	f.h.runBarcodeChecks(ctx)
	if n := outside.Load(); n != 0 || f.src.downloads != 0 {
		t.Errorf("%d lookups and %d downloads for an album", n, f.src.downloads)
	}

	// A CSV of games leaves the album, and can't take over its id.
	if code, b := f.call("POST", "/v1/library/import", "text/csv", []byte("id,title,platform\n"+id+",Okami,PlayStation 2\n")); code != 400 || !strings.Contains(string(b), "another library") {
		t.Fatalf("%d %s", code, b)
	}
	if code, b := f.call("POST", "/v1/library/import", "text/csv", []byte("title,platform\nOkami,PlayStation 2\n")); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	if it, err := f.h.store.Get(ctx, id); err != nil || it.DeletedAt != nil || it.Kind != "music" {
		t.Fatalf("%+v %v", it, err)
	}
	if games, _ := f.h.store.List(ctx, store.ListFilter{}); len(games) != 1 || games[0].Title != "Okami" {
		t.Fatalf("%+v", games)
	}
}

// Albums can be added, listed, exported and imported by hand, and only among albums.
func TestAddingToOtherLibraries(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	if _, err := f.h.store.DB.Exec(`DELETE FROM library_items`); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int) string {
		t.Helper()
		code, b := f.call(method, path, "application/json", []byte(body))
		if code != want {
			t.Fatalf("%s %s %s: %d %s", method, path, body, code, b)
		}
		return string(b)
	}
	if me := call("GET", "/v1/auth/me", "", 200); !strings.Contains(me, `"kinds":["game","music","movie"]`) {
		t.Fatal(me)
	}

	const code = "724384960650"
	call("POST", "/v1/library", `{"title":"Discovery","platform":"CD","completeness":"cib","barcode":"`+code+`"}`, 201)
	var added map[string]any
	album := `{"kind":"music","title":"Discovery","platform":"cd","barcode":"` + code + `","igdb_game_id":7,"igdb_platform_id":8,"check_owned":true}`
	// The game with the same barcode and title doesn't count as owning the album.
	if err := json.Unmarshal([]byte(call("POST", "/v1/library", album, 201)), &added); err != nil {
		t.Fatal(err)
	}
	if added["kind"] != "music" || added["platform"] != "cd" || added["completeness"] != "unknown" || added["igdb_game_id"] != nil || added["igdb_platform_id"] != nil {
		t.Fatalf("%v", added)
	}
	if b := call("POST", "/v1/library", album, 409); strings.Count(b, `"id"`) != 1 || !strings.Contains(b, added["id"].(string)) {
		t.Fatal(b)
	}
	call("POST", "/v1/library", `{"kind":"book","title":"Dune","platform":"Paper"}`, 400)
	call("POST", "/v1/library", `{"title":"No completeness","platform":"PC"}`, 400)

	for path, want := range map[string]int{"/v1/library": 1, "/v1/library?kind=game": 1, "/v1/library?kind=music": 1, "/v1/library?kind=movie": 0} {
		if b := call("GET", path, "", 200); strings.Count(b, `"title"`) != want {
			t.Errorf("%s: %s", path, b)
		}
	}
	for _, path := range []string{"/v1/library?kind=book", "/v1/library.csv?kind=book"} {
		call("GET", path, "", 400)
	}
	call("POST", "/v1/library/import?kind=book", "title,platform\nDune,Paper\n", 400)

	csv := call("GET", "/v1/library.csv?kind=music", "", 200)
	if !strings.Contains(csv, added["id"].(string)) || strings.Count(csv, "Discovery") != 1 {
		t.Fatal(csv)
	}
	call("POST", "/v1/library/import?kind=music", "title,format\nHomework,Vinyl\n", 200)
	games, _ := f.h.store.List(ctx, store.ListFilter{})
	music, _ := f.h.store.List(ctx, store.ListFilter{Kind: "music"})
	if len(games) != 1 || games[0].Title != "Discovery" || len(music) != 1 || music[0].Title != "Homework" || music[0].Platform != "Vinyl" {
		t.Fatalf("%+v %+v", games, music)
	}
	// The album's export must not turn into games.
	if code, b := f.call("POST", "/v1/library/import", "text/csv", []byte(csv)); code != 400 {
		t.Fatalf("%d %s", code, b)
	}
}
