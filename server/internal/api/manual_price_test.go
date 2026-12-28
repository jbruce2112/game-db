package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"game-db/internal/export"
	"game-db/internal/model"
)

func TestManualPriceSurvivesEditsSyncAndCacheClear(t *testing.T) {
	srv := httptest.NewServer(testServer(t))
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
		return raw
	}
	const id = "aaaaaaaa-1111-1111-1111-aaaaaaaaaaaa"
	check := func(step string, want int) {
		t.Helper()
		var it model.Item
		if err := json.Unmarshal(call("GET", "/v1/library/"+id, "", 200), &it); err != nil {
			t.Fatal(err)
		}
		if got := it.ManualPriceCents; (got == nil) != (want < 0) || (got != nil && *got != want) {
			t.Fatalf("%s: got %v want %d", step, got, want)
		}
	}
	sync := func(at, extra string) {
		t.Helper()
		call("POST", "/v1/sync", `{"cursor":0,"changes":[{"id":"`+id+`","title":"Ico","platform":"PlayStation 2","completeness":"cib",
			"created_at":"2026-01-01T00:00:00Z","updated_at":"`+at+`"`+extra+`}]}`, 200)
	}

	sync("2026-01-01T00:00:00Z", `,"manual_price_cents":4250`)
	check("sync set", 4250)
	sync("2026-01-02T00:00:00Z", "")
	check("sync from an older app", 4250)
	call("POST", "/v1/cache/clear", "", 200)
	check("cache clear", 4250)
	call("PATCH", "/v1/library/"+id, `{"notes":"hi"}`, 200)
	check("unrelated edit", 4250)

	csv := call("GET", "/v1/library.csv", "", 200)
	items, err := export.ParseLibraryCSV(csv)
	if err != nil || len(items) != 1 || items[0].ManualPriceCents == nil || *items[0].ManualPriceCents != 4250 {
		t.Fatalf("csv %v %s", err, csv)
	}
	call("PATCH", "/v1/library/"+id, `{"manual_price_cents":-1}`, 400)
	call("PATCH", "/v1/library/"+id, `{"manual_price_cents":null}`, 200)
	check("cleared", -1)
	call("PATCH", "/v1/library/"+id, `{"manual_price_cents":0}`, 200)
	check("zero", 0)
	sync("2099-01-01T00:00:00Z", `,"manual_price_cents":null`)
	call("GET", "/v1/library/"+id, "", 200)
}
