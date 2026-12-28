package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"game-db/internal/export"
	"game-db/internal/model"
	"game-db/internal/store"
)

func TestEditionSurvivesOlderAppsSyncAndCSV(t *testing.T) {
	srv := httptest.NewServer(testServer(t))
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		code, raw := request(t, srv, token, method, path, body)
		if code != want {
			t.Fatalf("%s %s: %d %s", method, path, code, raw)
		}
		return raw
	}
	const id = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa"
	check := func(step, want string) {
		t.Helper()
		var it model.Item
		if err := json.Unmarshal(call("GET", "/v1/library/"+id, "", 200), &it); err != nil {
			t.Fatal(err)
		}
		got := ""
		if it.Edition != nil {
			got = *it.Edition
		}
		if got != want {
			t.Fatalf("%s: got %q want %q", step, got, want)
		}
	}
	sync := func(at, extra string) {
		t.Helper()
		call("POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","title":"Bloodborne","platform":"PlayStation 4","region":"eu","completeness":"cib",
			"created_at":"2026-01-01T00:00:00Z","updated_at":"`+at+`"`+extra+`}]}`, 200)
	}

	call("POST", "/v1/library", `{"id":"`+id+`","title":"Bloodborne","platform":"PlayStation 4","completeness":"cib",
		"edition":"  Game of the  Year Edition ","updated_at":"2026-01-01T00:00:00Z"}`, 201)
	check("create", "Game of the Year Edition")
	sync("2026-01-02T00:00:00Z", "")
	check("sync from an older app", "Game of the Year Edition")
	sync("2026-01-03T00:00:00Z", `,"edition":"Steelbook"`)
	check("sync set", "Steelbook")
	sync("2026-01-04T00:00:00Z", `,"edition":null`)
	check("sync cleared", "")
	sync("2026-01-05T00:00:00Z", `,"edition":"Game of the Year Edition"`)
	call("PATCH", "/v1/library/"+id, `{"notes":"hi"}`, 200)
	check("unrelated edit", "Game of the Year Edition")
	if raw := call("GET", "/v1/library?q=game+of+the+year", "", 200); !strings.Contains(string(raw), id) {
		t.Fatalf("not found by edition: %s", raw)
	}

	csv := call("GET", "/v1/library.csv", "", 200)
	items, err := export.ParseLibraryCSV(csv)
	if err != nil || len(items) != 1 || items[0].Edition == nil || *items[0].Edition != "Game of the Year Edition" {
		t.Fatalf("csv %v %s", err, csv)
	}
	call("PATCH", "/v1/library/"+id, `{"edition":"Standard"}`, 200)
	check("standard", "")
}

func TestUpgradeKeepsExistingGames(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "game-db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	// The table as it was before editions.
	if _, err := db.Exec(`CREATE TABLE library_items (
			id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, platform TEXT NOT NULL, igdb_platform_id INTEGER, region TEXT,
			completeness TEXT NOT NULL DEFAULT 'unknown', notes TEXT NOT NULL DEFAULT '', igdb_game_id INTEGER, cover_id TEXT,
			box_cover_id TEXT, barcode TEXT, manual_price_cents INTEGER, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
			deleted_at TEXT, sync_seq INTEGER NOT NULL DEFAULT 0);
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 600)
		INSERT INTO library_items SELECT printf('aaaaaaaa-1111-4111-8111-%012d', i), 'Game ' || i, 'PlayStation 2', 8, 'us', 'cib',
			'note ' || i, i, NULL, NULL, '0454965', 1999, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', NULL, i FROM n;`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, err := s.List(context.Background(), store.ListFilter{})
	if err != nil || len(items) != 600 {
		t.Fatalf("%d games, %v", len(items), err)
	}
	for _, it := range items {
		if it.Edition != nil || it.Region == nil || *it.Region != "us" || it.Completeness != "cib" ||
			!strings.HasPrefix(it.Notes, "note ") || it.ManualPriceCents == nil || *it.ManualPriceCents != 1999 {
			t.Fatalf("%+v", it)
		}
	}
}

const bloodborne = `{"id":7334,"name":"Bloodborne","cover":{"image_id":"base"},"platforms":[{"id":48,"name":"PlayStation 4"}]}`

func bloodborneFamily(r *http.Request) (int, string) {
	if r.Body == nil {
		return 200, `{}`
	}
	raw, _ := io.ReadAll(r.Body)
	goty := `{"id":2,"name":"Bloodborne: Game of the Year Edition","version_parent":7334,"cover":{"image_id":"goty"},"platforms":[{"id":48}]}`
	if strings.Contains(string(raw), "id = 2 ") {
		return 200, "[" + goty + "]"
	}
	return 200, `[` + bloodborne + `,` + goty + `,
		{"id":3,"name":"Bloodborne: Nightmare Edition","version_title":"Nightmare Edition","version_parent":7334,"platforms":[{"id":48}]},
		{"id":4,"name":"Bloodborne: Digital Deluxe Edition","version_parent":7334},
		{"id":5,"name":"Bloodborne: PC Edition","version_parent":7334,"platforms":[{"id":6}]}]`
}

func TestGameVersions(t *testing.T) {
	h := testHandler(t)
	useIGDB(h, bloodborneFamily)
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	addGames(t, h, "Bloodborne")
	if _, err := h.store.DB.Exec(`UPDATE library_items SET igdb_game_id = 7334, region = 'us'`); err != nil {
		t.Fatal(err)
	}

	for id, selected := range map[string]string{"7334": "", "2": "Game of the Year Edition"} {
		code, raw := request(t, srv, token, "GET", "/v1/games/"+id+"/versions?platform=48", "")
		var got struct {
			Title, Selected string
			Versions        []struct {
				ID       int64 `json:"igdb_id"`
				Edition  string
				CoverURL string `json:"cover_url"`
			}
			Owned []store.OwnedCopy
		}
		if err := json.Unmarshal(raw, &got); code != 200 || err != nil {
			t.Fatalf("%d %s", code, raw)
		}
		if got.Title != "Bloodborne" || got.Selected != selected || len(got.Owned) != 1 || got.Owned[0].Region != "us" {
			t.Fatalf("%s: %s", id, raw)
		}
		if len(got.Versions) != 3 || got.Versions[0].Edition != "" || got.Versions[1].ID != 2 || !strings.Contains(got.Versions[1].CoverURL, "goty") {
			t.Fatalf("%s: %s", id, raw)
		}
		// No cover of its own, so it stays linked to the game.
		if v := got.Versions[2]; v.Edition != "Nightmare Edition" || v.ID != 7334 || !strings.Contains(v.CoverURL, "base") {
			t.Fatalf("%s: %s", id, raw)
		}
	}
}

func TestSwitchingEditionReplacesTheCover(t *testing.T) {
	h := testHandler(t)
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	addGames(t, h, "Bloodborne")
	cover := func() *string {
		items, err := h.store.List(context.Background(), store.ListFilter{})
		if err != nil || len(items) != 1 {
			t.Fatal(err)
		}
		return items[0].CoverID
	}
	reset := func() string {
		if _, err := h.store.DB.Exec(`UPDATE library_items SET igdb_game_id = 7334, cover_id = 'old', updated_at = '2026-01-01T00:00:00Z'`); err != nil {
			t.Fatal(err)
		}
		items, _ := h.store.List(context.Background(), store.ListFilter{})
		return items[0].ID
	}
	id := reset()
	request(t, srv, token, "PATCH", "/v1/library/"+id, `{"igdb_game_id":7334,"edition":"Steelbook"}`)
	if c := cover(); c == nil || *c != "old" {
		t.Fatal("same entry lost its cover")
	}
	request(t, srv, token, "PATCH", "/v1/library/"+id, `{"igdb_game_id":2}`)
	if cover() != nil {
		t.Fatal("patch kept the old cover")
	}
	reset()
	request(t, srv, token, "POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","title":"Bloodborne","platform":"PlayStation 4","completeness":"cib",
		"igdb_game_id":2,"cover_id":"old","edition":"GOTY","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}]}`)
	if cover() != nil {
		t.Fatal("sync kept the old cover")
	}

	// Art picked by hand stays, whatever the edition.
	reset()
	if err := h.store.ChooseCover(context.Background(), id, "upload", "mine"); err != nil {
		t.Fatal(err)
	}
	request(t, srv, token, "POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","title":"Bloodborne","platform":"PlayStation 4","completeness":"cib",
		"igdb_game_id":7334,"cover_id":"mine","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}]}`)
	if c := cover(); c == nil || *c != "mine" {
		t.Fatal("sync dropped chosen art")
	}
	request(t, srv, token, "PATCH", "/v1/library/"+id, `{"igdb_game_id":2}`)
	if c := cover(); c == nil || *c != "mine" {
		t.Fatal("patch dropped chosen art")
	}
}
