package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"game-db/internal/ebay"
	"game-db/internal/igdb"
	"game-db/internal/model"
	"game-db/internal/store"
)

type roundTrip func(*http.Request) (int, string)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	if strings.Contains(r.URL.Path, "token") {
		code, body = 200, `{"access_token":"x","expires_in":7200}`
	}
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func request(t *testing.T, srv *httptest.Server, token, method, path, body string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

func addGames(t *testing.T, h *Handler, titles ...string) {
	t.Helper()
	now := model.TimeUTC(time.Now())
	for _, title := range titles {
		it := model.Item{ID: newID(), Title: title, Platform: "PlayStation 2", Completeness: "cib", CreatedAt: now, UpdatedAt: now}
		if _, err := h.store.Insert(context.Background(), it); err != nil {
			t.Fatal(err)
		}
	}
}

func useEbay(h *Handler, f roundTrip) {
	h.cfg.EbayClientID, h.cfg.EbayClientSecret = "id", "secret"
	h.ebay = ebay.New("id", "secret", "")
	h.ebay.HTTP = &http.Client{Transport: f}
}

func useIGDB(h *Handler, f roundTrip) {
	h.cfg.IGDBClientID, h.cfg.IGDBClientSecret = "id", "secret"
	h.igdb = igdb.New("id", "secret")
	h.igdb.HTTP = &http.Client{Transport: f}
}

func TestCreateDoesNotWaitForPricesAndCanBeRepeated(t *testing.T) {
	h := testHandler(t)
	release, called := make(chan struct{}), make(chan struct{}, 10)
	useEbay(h, func(r *http.Request) (int, string) {
		if !strings.Contains(r.URL.Path, "token") {
			called <- struct{}{}
			<-release
		}
		return 200, `{}`
	})
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	body := `{"id":"aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa","title":"Ico","platform":"PlayStation 2","completeness":"cib"}`

	// eBay hasn't answered, so these only return if the reply doesn't wait.
	if code, raw := request(t, srv, token, "POST", "/v1/library", body); code != 201 {
		t.Fatalf("create %d %s", code, raw)
	}
	<-called
	if code, raw := request(t, srv, token, "POST", "/v1/library", body); code != 200 {
		t.Fatalf("repeat %d %s", code, raw)
	}
	_, raw := request(t, srv, token, "GET", "/v1/library", "")
	var list struct{ Items []model.Item }
	if err := json.Unmarshal(raw, &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("%v %s", err, raw)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok, _ := h.store.PriceQuote(context.Background(), list.Items[0].ID); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("price was never looked up")
		}
		time.Sleep(10 * time.Millisecond)
	}
	request(t, srv, token, "DELETE", "/v1/library/"+list.Items[0].ID, "")
	if code, _ := request(t, srv, token, "POST", "/v1/library", body); code != 409 {
		t.Fatalf("repeat after delete %d", code)
	}
}

func TestPriceBackfillStopsAtRateLimit(t *testing.T) {
	h := testHandler(t)
	addGames(t, h, "A", "B", "C", "D", "E")
	var calls atomic.Int64
	useEbay(h, func(r *http.Request) (int, string) {
		if !strings.Contains(r.URL.Path, "token") {
			calls.Add(1)
		}
		return 429, `{}`
	})
	h.backfillPrices(context.Background())
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d calls after a rate limit", n)
	}
	h.KickPriceBackfill()
	if h.priceBackfillBusy.Load() {
		t.Fatal("started again during the cooldown")
	}
}

func TestPriceFromOldRulesIsHiddenAndReplacedFirst(t *testing.T) {
	h := testHandler(t)
	addGames(t, h, "Ape Escape", "Yoshi")
	ctx := context.Background()
	list := func() []model.Item {
		t.Helper()
		items, err := h.store.List(ctx, store.ListFilter{})
		if err != nil || len(items) != 2 {
			t.Fatalf("%v %v", items, err)
		}
		return items
	}
	items := list()
	save := func(it model.Item, key string, cents int, at time.Time) {
		t.Helper()
		if err := h.store.UpsertPriceQuote(ctx, store.PriceQuote{
			ItemID: it.ID, QueryKey: key, PCID: "ebay", Status: store.QuoteOK, CIBCents: &cents, FetchedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// One is only a day old; the other was priced before the rules changed.
	save(items[0], store.QuoteKey(items[0]), 2000, time.Now().Add(-25*time.Hour))
	save(items[1], "\x1fYoshi\x1fPlayStation 2\x1f", 100000, time.Now())

	var searched []string
	useEbay(h, func(r *http.Request) (int, string) {
		if !strings.Contains(r.URL.Path, "token") {
			searched = append(searched, r.URL.Query().Get("q"))
		}
		return 429, `{}`
	})
	if pending := h.attachValues(ctx, items); pending != 1 || items[0].Value == nil || items[1].Value != nil {
		t.Fatalf("pending %d values %+v %+v", pending, items[0].Value, items[1].Value)
	}
	one := list()[1]
	h.ensurePrice(ctx, &one)
	if one.Value != nil {
		t.Fatalf("old price came back after a failed lookup: %+v", one.Value)
	}
	searched = nil
	h.backfillPrices(ctx)
	if len(searched) != 1 || !strings.HasPrefix(searched[0], "Yoshi") {
		t.Fatalf("searched %q", searched)
	}
}

func TestIGDBMissesAreRemembered(t *testing.T) {
	h := testHandler(t)
	addGames(t, h, "Unknown Homebrew")
	var calls atomic.Int64
	useIGDB(h, func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/games") {
			calls.Add(1)
		}
		return 200, `[]`
	})
	ctx := context.Background()
	pending := func() int {
		items, err := h.store.List(ctx, struct{ Platform, Query, Sort string }{})
		if err != nil {
			t.Fatal(err)
		}
		return h.pendingCovers(ctx, items)
	}
	if pending() != 1 {
		t.Fatal("a new game should be pending")
	}
	h.backfillMissingCovers(ctx)
	first := calls.Load()
	h.backfillMissingCovers(ctx)
	if first == 0 || calls.Load() != first || pending() != 0 {
		t.Fatalf("first %d total %d pending %d", first, calls.Load(), pending())
	}
	if _, err := h.store.DB.Exec(`UPDATE library_items SET title = 'Corrected'`); err != nil {
		t.Fatal(err)
	}
	if pending() != 1 {
		t.Fatal("a new title should be searched again")
	}
}

func TestIGDBErrorsAreNotMisses(t *testing.T) {
	h := testHandler(t)
	addGames(t, h, "Ico")
	useIGDB(h, func(*http.Request) (int, string) { return 500, `` })
	h.backfillMissingCovers(context.Background())
	misses, err := h.store.IGDBMisses(context.Background())
	if err != nil || len(misses) != 0 {
		t.Fatalf("%v %v", misses, err)
	}
	if !h.coverCooldown.active() {
		t.Fatal("no cooldown after errors")
	}
}

func TestPatchClearsRegionAndBarcode(t *testing.T) {
	srv := httptest.NewServer(testServer(t))
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	const id = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa"
	request(t, srv, token, "POST", "/v1/library", `{"id":"`+id+`","title":"Ico","platform":"PlayStation 2","completeness":"cib","region":"us","barcode":"045496590420"}`)
	code, raw := request(t, srv, token, "PATCH", "/v1/library/"+id, `{"region":"","barcode":""}`)
	var it model.Item
	if err := json.Unmarshal(raw, &it); err != nil || code != 200 || it.Region != nil || it.Barcode != nil {
		t.Fatalf("%d %s", code, raw)
	}
}
