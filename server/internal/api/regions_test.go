package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"game-db/internal/model"
	"game-db/internal/store"
)

func TestMissingRegions(t *testing.T) {
	h := testHandler(t)
	ctx := context.Background()
	now := model.TimeUTC(time.Now().Add(-time.Hour))
	str := func(s string) *string { return &s }
	add := func(title, kind string, region, code *string) string {
		t.Helper()
		it := model.Item{ID: newID(), Kind: kind, Title: title, Platform: "PlayStation 4", Completeness: "cib", Region: region,
			Barcode: code, Notes: "keep", CreatedAt: now, UpdatedAt: now}
		if _, err := h.store.Insert(ctx, it); err != nil {
			t.Fatal(err)
		}
		if err := h.store.UpsertPriceQuote(ctx, store.PriceQuote{ItemID: it.ID, QueryKey: store.QuoteKey(it), PCID: "ebay", Status: store.QuoteOK}); err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	us := add("Bloodborne", "game", nil, str("711719501251"))
	jp := add("Persona 5", "game", nil, str("4948872414999"))
	listed := add("Haze", "game", nil, str("710425570643"))
	plain := add("Ico", "game", nil, nil)
	set := add("Okami", "game", str("other"), str("711719501252"))
	add("Rumours", "music", nil, nil)
	if err := h.store.SaveBarcodeCheck(ctx, "710425570643", "Haze PS4 (PAL)", nil); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	missing := func() map[string]string {
		t.Helper()
		var out struct{ Games []missingRegion }
		code, raw := request(t, srv, token, "GET", "/v1/library/missing-regions", "")
		if code != 200 || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("%d %s", code, raw)
		}
		got := map[string]string{}
		for _, g := range out.Games {
			got[g.Game.ID] = g.Suggestion + "/" + g.Reason
		}
		return got
	}
	got := missing()
	want := map[string]string{us: "us/barcode", jp: "jp/barcode", listed: "eu/listing", plain: "/"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for id, s := range want {
		if got[id] != s {
			t.Errorf("%s: %q, want %q", id, got[id], s)
		}
	}

	fill := func(regions map[string]string, want int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"regions": regions})
		code, raw := request(t, srv, token, "POST", "/v1/library/missing-regions", string(body))
		if code != want {
			t.Fatalf("%d %s", code, raw)
		}
		return string(raw)
	}
	fill(map[string]string{us: "us", jp: "mars"}, 400)
	if len(missing()) != 4 {
		t.Fatal("a bad region must change nothing")
	}
	raw := fill(map[string]string{us: "us", jp: "jp", plain: "eu", set: "us", newID(): "us"}, 200)
	var counts struct{ Updated, Skipped int }
	if err := json.Unmarshal([]byte(raw), &counts); err != nil || counts.Updated != 3 || counts.Skipped != 2 {
		t.Fatalf("got %s", raw)
	}
	if got := missing(); len(got) != 1 || got[listed] == "" {
		t.Fatalf("left %v", got)
	}

	// Only a region that says something new makes the price out of date.
	for id, current := range map[string]bool{us: true, jp: true, plain: false} {
		it, err := h.store.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if it.Notes != "keep" || !it.UpdatedAt.After(now) {
			t.Errorf("%s: %+v", it.Title, it)
		}
		q, _, err := h.store.PriceQuote(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if (q.QueryKey == store.QuoteKey(it)) != current {
			t.Errorf("%s: price current should be %v", it.Title, current)
		}
	}

	for region, want := range map[string]string{"other": set, "unset": listed} {
		items, err := h.store.List(ctx, store.ListFilter{Region: region})
		if err != nil || len(items) != 1 || items[0].ID != want {
			t.Errorf("%s: %v %v", region, items, err)
		}
	}
}
