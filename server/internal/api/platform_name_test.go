package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"game-db/internal/model"
	"game-db/internal/store"
)

func TestPlatformNamer(t *testing.T) {
	n := platformNamer{
		inUse: map[string]int{"PlayStation 5": 3, "Playstation 5": 9, "Genesis / Mega Drive": 20, "Sega Mega Drive/Genesis": 1, "Pippin": 1},
		known: []string{"PlayStation 5", "Sega Mega Drive/Genesis", "Neo Geo CD"},
	}
	for in, want := range map[string]string{
		" PS5 ": "PlayStation 5", "playstation  5": "PlayStation 5", "Genesis": "Genesis / Mega Drive",
		"neo-geo cd": "Neo Geo CD", "pippin": "Pippin", "Homemade Console": "Homemade Console", "ps4": "PlayStation 4",
	} {
		if got := n.name(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"Playstation 5": "PlayStation 5", "PlayStation 5": "", "Pippin": "", "Sega Mega Drive/Genesis": "Genesis / Mega Drive"} {
		if got := n.respelling(in); got != want {
			t.Errorf("respelling %q: got %q want %q", in, got, want)
		}
	}
}

// A copy saved under a shop's title and a typed platform gets repaired, once
// approved, and new copies don't bring the problem back.
func TestStoreTitleAndPlatformRepair(t *testing.T) {
	const listed = "Aspyr Tomb Raider IV-VI Remastered: Starring Lara Croft"
	const real = "Tomb Raider IV\u2022V\u2022VI Remastered"
	h := testHandler(t)
	ctx := context.Background()
	useIGDB(h, func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "games") {
			return 200, `[{"id":77,"name":"` + real + `","platforms":[{"id":167,"name":"PlayStation 5"}]}]`
		}
		return 200, `[]`
	})
	now := model.TimeUTC(time.Now())
	code := "819335022222"
	bad := model.Item{ID: newID(), Title: listed, Platform: "Playstation 5", Completeness: "new", Barcode: &code, CreatedAt: now, UpdatedAt: now}
	region := "us"
	bad.Region = &region
	good := model.Item{ID: newID(), Title: "Astro Bot", Platform: "PlayStation 5", Completeness: "cib", CreatedAt: now, UpdatedAt: now}
	for _, it := range []model.Item{bad, good} {
		if _, err := h.store.Insert(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.store.PutBarcodeCache(ctx, store.BarcodeCache{Barcode: code, ProductTitle: listed}); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.matchLibraryItem(ctx, &bad, nil); !ok || err != nil {
		t.Fatalf("not matched: %v", err)
	}
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)

	if got, _ := h.store.Get(ctx, bad.ID); got.Title != listed || got.Platform != "Playstation 5" {
		t.Fatalf("changed without approval: %+v", got)
	}
	_, raw := request(t, srv, token, "GET", "/v1/barcode-review", "")
	var review reviewReply
	if err := json.Unmarshal(raw, &review); err != nil || len(review.Entries) != 1 || len(review.Entries[0].Suggestions) != 2 {
		t.Fatalf("%v %s", err, raw)
	}
	accept, _ := json.Marshal(map[string]any{"accept": review.Entries[0].Suggestions})
	if status, raw := request(t, srv, token, "POST", "/v1/barcode-review/"+bad.ID, string(accept)); status != 204 {
		t.Fatalf("%d %s", status, raw)
	}
	if got, _ := h.store.Get(ctx, bad.ID); got.Title != real || got.Platform != "PlayStation 5" {
		t.Fatalf("%+v", got)
	}

	// The phone saves manual adds through sync.
	fresh := good
	fresh.ID, fresh.Title, fresh.Platform = newID(), "Returnal", "ps5"
	body, _ := json.Marshal(map[string]any{"cursor": 0, "changes": []model.Item{fresh}})
	if status, raw := request(t, srv, token, "POST", "/v1/sync", string(body)); status != 200 || strings.Contains(string(raw), `"ps5"`) {
		t.Fatalf("%d %s", status, raw)
	}
	// Editing something else on an old spelling leaves the platform alone.
	if _, err := h.store.DB.Exec(`UPDATE library_items SET platform = 'PS5' WHERE id = ?`, fresh.ID); err != nil {
		t.Fatal(err)
	}
	if status, raw := request(t, srv, token, "PATCH", "/v1/library/"+fresh.ID, `{"platform":"PS5","notes":"x"}`); status != 200 || !strings.Contains(string(raw), `"PS5"`) {
		t.Fatalf("%d %s", status, raw)
	}
}

func TestAddingAnOwnedCopyAsksFirst(t *testing.T) {
	h := testHandler(t)
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	add := func(body string, want int) string {
		t.Helper()
		status, raw := request(t, srv, token, "POST", "/v1/library", body)
		if status != want {
			t.Fatalf("%s: %d %s", body, status, raw)
		}
		return string(raw)
	}
	add(`{"title":"Yooka-Replaylee","platform":"PlayStation 5","region":"us","completeness":"cib","barcode":"812303012345","check_owned":true}`, 201)
	got := add(`{"title":"Yooka Replaylee","platform":"PS5","region":"us","completeness":"new","check_owned":true}`, 409)
	if !strings.Contains(got, `"owned":[{`) {
		t.Fatal(got)
	}
	add(`{"title":"Yooka","platform":"PS5","region":"us","completeness":"new","barcode":"0812303012345","check_owned":true}`, 409)
	add(`{"title":"Yooka-Replaylee","platform":"PS5","region":"us","edition":"Steelbook","completeness":"new","check_owned":true}`, 201)
	add(`{"title":"Yooka-Replaylee","platform":"PS5","region":"eu","completeness":"new","check_owned":true}`, 201)
	add(`{"title":"Yooka-Replaylee","platform":"Xbox Series X","region":"us","completeness":"new","check_owned":true}`, 201)
	// Said yes, and an older phone app.
	add(`{"title":"Yooka-Replaylee","platform":"PS5","region":"us","completeness":"new"}`, 201)
}
