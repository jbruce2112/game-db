package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/model"
	"game-db/internal/store"
)

func only(t *testing.T, h *Handler) model.Item {
	t.Helper()
	items, err := h.store.List(context.Background(), store.ListFilter{})
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %v", items, err)
	}
	return items[0]
}

// Edits made while the IGDB pass is busy with a game must win over its result.
func TestCoverBackfillKeepsEditsMadeMeanwhile(t *testing.T) {
	ctx := context.Background()
	search := `[{"id":7334,"name":"Bloodborne","cover":{"image_id":"base"},"platforms":[{"id":8,"name":"PlayStation 2"}]}]`

	t.Run("edition picked during the search", func(t *testing.T) {
		h := testHandler(t)
		addGames(t, h, "Bloodborne")
		useIGDB(h, func(r *http.Request) (int, string) {
			if strings.HasSuffix(r.URL.Path, "/games") {
				if _, err := h.store.DB.Exec(`UPDATE library_items SET igdb_game_id = 2`); err != nil {
					t.Error(err)
				}
				if raw, _ := io.ReadAll(r.Body); strings.Contains(string(raw), "id = 2;") {
					return 200, `[{"id":2,"name":"Bloodborne: Game of the Year Edition","cover":{"image_id":"goty"}}]`
				}
			}
			return 200, search
		})
		h.backfillMissingCovers(ctx)
		var image string
		if err := h.store.DB.QueryRow(`SELECT c.igdb_image_id FROM library_items i JOIN covers c ON c.id = i.cover_id`).Scan(&image); err != nil {
			t.Fatal(err)
		}
		if got := only(t, h); *got.IGDBGameID != 2 || image != "goty" {
			t.Fatalf("edition replaced: game %d, cover %s", *got.IGDBGameID, image)
		}
	})

	t.Run("artwork picked during the download", func(t *testing.T) {
		h := testHandler(t)
		addGames(t, h, "Bloodborne")
		it := only(t, h)
		if _, err := h.store.DB.Exec(`UPDATE library_items SET igdb_game_id = 7334`); err != nil {
			t.Fatal(err)
		}
		useIGDB(h, func(r *http.Request) (int, string) {
			if strings.HasSuffix(r.URL.Path, "/games") {
				if err := h.store.ChooseCover(ctx, it.ID, "upload", "mine"); err != nil {
					t.Error(err)
				}
			}
			return 200, search
		})
		h.backfillMissingCovers(ctx)
		if got := only(t, h); got.CoverID == nil || *got.CoverID != "mine" {
			t.Fatalf("chosen art replaced by %v", got.CoverID)
		}
	})

	t.Run("deleted before its turn", func(t *testing.T) {
		h := testHandler(t)
		addGames(t, h, "Alpha Game", "Beta Game")
		calls := ""
		useIGDB(h, func(r *http.Request) (int, string) {
			if r.Body != nil {
				raw, _ := io.ReadAll(r.Body)
				calls += string(raw)
			}
			if strings.HasSuffix(r.URL.Path, "/games") {
				_, _ = h.store.DB.Exec(`UPDATE library_items SET deleted_at = '2026-01-01T00:00:00Z' WHERE title = 'Beta Game'`)
			}
			return 200, `[]`
		})
		h.backfillMissingCovers(ctx)
		if strings.Contains(calls, "Beta") {
			t.Fatal("searched for a deleted game")
		}
	})
}

// The phone sends the whole copy, including server-made fields it hasn't
// refreshed yet.
func TestSyncKeepsWhatTheServerFound(t *testing.T) {
	h := testHandler(t)
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	addGames(t, h, "Bloodborne")
	id := only(t, h).ID
	push := func(fields, updated string) {
		t.Helper()
		if _, err := h.store.DB.Exec(`UPDATE library_items SET igdb_game_id = 7334, igdb_platform_id = 48, platform = 'PlayStation 4', cover_id = 'new', updated_at = '2026-01-01T00:00:00Z'`); err != nil {
			t.Fatal(err)
		}
		code, raw := request(t, srv, token, "POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","title":"Bloodborne","completeness":"cib","notes":"edited",
			"created_at":"2026-01-01T00:00:00Z","updated_at":"`+updated+`",`+fields+`}]}`)
		if code != 200 {
			t.Fatalf("%d %s", code, raw)
		}
	}
	push(`"platform":"PlayStation 4"`, "2026-01-02T00:00:00Z")
	got := only(t, h)
	if got.Notes != "edited" || got.IGDBGameID == nil || got.IGDBPlatformID == nil {
		t.Fatalf("lost the IGDB match: %+v", got)
	}
	push(`"platform":"PlayStation 4","igdb_game_id":7334,"igdb_platform_id":48,"cover_id":"old"`, "2026-01-03T00:00:00Z")
	if got = only(t, h); got.CoverID == nil || *got.CoverID != "new" {
		t.Fatalf("went back to an old cover: %v", got.CoverID)
	}
}

func TestChangingThePlatformUpdatesItsID(t *testing.T) {
	h := testHandler(t)
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	if err := h.store.UpsertPlatforms(context.Background(), []store.Platform{{ID: 48, Name: "PlayStation 4"}, {ID: 167, Name: "PlayStation 5"}}); err != nil {
		t.Fatal(err)
	}
	addGames(t, h, "Bloodborne")
	reset := func() {
		if _, err := h.store.DB.Exec(`UPDATE library_items SET platform = 'PlayStation 4', igdb_platform_id = 48, updated_at = '2026-01-01T00:00:00Z'`); err != nil {
			t.Fatal(err)
		}
	}
	check := func(how string, want int64) {
		t.Helper()
		if got := only(t, h); got.IGDBPlatformID == nil || *got.IGDBPlatformID != want {
			t.Fatalf("%s: %s has id %v", how, got.Platform, got.IGDBPlatformID)
		}
	}
	id := only(t, h).ID
	reset()
	request(t, srv, token, "PATCH", "/v1/library/"+id, `{"platform":"PS5"}`)
	check("patch", 167)
	request(t, srv, token, "PATCH", "/v1/library/"+id, `{"platform":"PlayStation 4","igdb_platform_id":48}`)
	check("patch with id", 48)
	reset()
	request(t, srv, token, "POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","title":"Bloodborne","platform":"PlayStation 5","igdb_platform_id":48,"completeness":"cib",
		"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}]}`)
	check("sync", 167)
}

// The address of a copy's art stays the same when the art changes.
func TestCopyArtIsRevalidated(t *testing.T) {
	h := testHandler(t)
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	addGames(t, h, "Bloodborne")
	id := only(t, h).ID
	set := func(cover string) {
		if _, err := h.saveArtworkAs(cover); err != nil {
			t.Fatal(err)
		}
		if err := h.store.SetCoverID(context.Background(), id, cover); err != nil {
			t.Fatal(err)
		}
	}
	get := func(tag string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+"/v1/library/"+id+"/cover", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-None-Match", tag)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	set("first")
	res := get("")
	tag := res.Header.Get("ETag")
	if tag == "" || !strings.Contains(res.Header.Get("Cache-Control"), "no-cache") {
		t.Fatalf("%v", res.Header)
	}
	if res = get(tag); res.StatusCode != http.StatusNotModified {
		t.Fatalf("same art: %d", res.StatusCode)
	}
	set("second")
	if res = get(tag); res.StatusCode != 200 {
		t.Fatalf("new art: %d", res.StatusCode)
	}
}

func (h *Handler) saveArtworkAs(id string) (string, error) {
	name, err := saveCoverFile(h.store.DataDir, id, []byte(id))
	if err != nil {
		return "", err
	}
	return name, h.store.SaveCover(context.Background(), id, "test", "image/jpeg", name)
}

// Prices have to be for the same release that the box art shows.
func TestPricesFollowTheBarcodeAndEdition(t *testing.T) {
	h := testHandler(t)
	var searches []string
	useEbay(h, func(r *http.Request) (int, string) {
		if q := r.URL.Query().Get("q"); q != "" {
			searches = append(searches, q)
		}
		return 200, `{}`
	})
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	check := func(params, want string) {
		t.Helper()
		searches = nil
		code, raw := request(t, srv, token, "GET", "/v1/prices/check?title=Bloodborne&platform=PlayStation+4"+params, "")
		if code != 200 || len(searches) == 0 || !strings.Contains(searches[0], want) {
			t.Fatalf("%s: %d %s, searched %q", params, code, raw, searches)
		}
	}
	check("&barcode=5030930112233", "PAL")
	check("&barcode=4948872015004", "Japan")
	check("&edition="+url.QueryEscape("Collector's Edition"), "collectors")

	// A region entered by hand decides, whatever the barcode says.
	code, us, now := "5030930112233", "us", time.Now()
	searches = nil
	if _, err := h.refreshPrice(context.Background(), model.Item{ID: newID(), Title: "Bloodborne", Platform: "PlayStation 4", Region: &us, Barcode: &code, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(searches, " "), "PAL") {
		t.Fatalf("%q", searches)
	}
}

func TestPriceBackfillUsesTheLatestEdit(t *testing.T) {
	h := testHandler(t)
	addGames(t, h, "Alpha Game", "Beta Game")
	var searches string
	useEbay(h, func(r *http.Request) (int, string) {
		searches += r.URL.Query().Get("q") + "\n"
		_, _ = h.store.DB.Exec(`UPDATE library_items SET title = 'Gamma Game' WHERE title = 'Beta Game'`)
		return 200, `{}`
	})
	h.backfillPrices(context.Background())
	if strings.Contains(searches, "Beta") || !strings.Contains(searches, "Gamma") {
		t.Fatalf("searched %q", searches)
	}
}

func TestBarcodeSearchNamesTheRegion(t *testing.T) {
	h := testHandler(t)
	title := "Bloodborne PS4"
	h.productLookup = func(context.Context, []string) (barcode.Product, error) {
		return barcode.Product{Title: title, Source: "test"}, nil
	}
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	region := func(code string) string {
		t.Helper()
		status, raw := request(t, srv, token, "GET", "/v1/search/barcode?q="+code, "")
		var got struct{ Region string }
		if err := json.Unmarshal(raw, &got); status != 200 || err != nil {
			t.Fatalf("%d %s", status, raw)
		}
		return got.Region
	}
	for code, want := range map[string]string{"5030930112233": "eu", "4948872015004": "jp", "711719501091": "us", "1234567890128": ""} {
		if got := region(code); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
	title = "Bloodborne PS4 PAL"
	if got := region("711719501107"); got != "eu" {
		t.Errorf("listing says PAL: %q", got)
	}
}

// Shortening a title must not lose the edition it named.
func TestTitleSuggestionKeepsTheEdition(t *testing.T) {
	code, game := "711719501091", int64(7334)
	rv := reviewer{
		checks:    map[string]store.BarcodeCheck{code: {ProductTitle: "Bloodborne Game of the Year Edition PS4"}},
		dismissed: map[store.BarcodeDismissal]bool{},
		names:     map[int64]string{game: "Bloodborne"},
	}
	us := "us"
	it := model.Item{ID: "x", Title: "Bloodborne Game of the Year Edition", Platform: "PlayStation 4", Region: &us, Barcode: &code, IGDBGameID: &game}
	kinds := func() string {
		out := []string{}
		for _, s := range rv.suggest(it) {
			out = append(out, s.Kind+"="+s.Value)
		}
		return strings.Join(out, ", ")
	}
	if got := kinds(); got != "title=Bloodborne, edition=Game of the Year Edition" {
		t.Fatalf("%q", got)
	}
	rv.dismissed[store.BarcodeDismissal{ItemID: "x", Kind: "title", Value: "Bloodborne"}] = true
	if got := kinds(); got != "" {
		t.Fatalf("title kept: %q", got)
	}
}
