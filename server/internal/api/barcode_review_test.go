package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"game-db/internal/barcode"
	"game-db/internal/model"
	"game-db/internal/store"
)

type reviewReply struct {
	Progress barcodeProgress `json:"progress"`
	Entries  []reviewEntry   `json:"entries"`
	Missing  []reviewGame    `json:"no_barcode"`
	NotFound []reviewGame    `json:"not_found"`
}

func TestBarcodeReview(t *testing.T) {
	h := testHandler(t)
	titles := map[string]string{
		"711719501251":  "Bloodborne Game of the Year Edition - PlayStation 4",
		"083717202899":  "Silent Hill 2 Limited Edition PS4",
		"710425570643":  "Haze - Xbox 360",
		"4948872414999": "",
	}
	looked := make(chan string, 20)
	h.barcodeChecks.pace = time.Millisecond
	h.barcodeChecks.look = func(_ context.Context, code string) (barcode.CheckResult, error) {
		looked <- code
		return barcode.CheckResult{Product: barcode.Product{Title: titles[code]}, Remaining: -1}, nil
	}
	useIGDB(h, func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "games") {
			return bloodborneFamily(r)
		}
		return 200, `{}`
	})
	now := model.TimeUTC(time.Now())
	str := func(s string) *string { return &s }
	seven := int64(7334)
	add := func(title string, edition, region, code *string, game *int64) string {
		t.Helper()
		it := model.Item{ID: newID(), Title: title, Platform: "PlayStation 4", Completeness: "cib", Edition: edition, Region: region,
			Barcode: code, IGDBGameID: game, Notes: "keep", CreatedAt: now, UpdatedAt: now}
		if _, err := h.store.Insert(context.Background(), it); err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	blood := add("Bloodborne", nil, nil, str("711719501251"), &seven)
	add("Bloodborne", str("Steelbook"), str("eu"), str("711719501251"), nil) // set by hand
	add("Silent Hill 2 Limited Edition", nil, str("us"), str("083717202899"), nil)
	haze := add("Haze", nil, str("us"), str("710425570643"), nil)
	add("Persona 5", nil, nil, str("4948872414999"), nil)
	add("Ico", nil, nil, nil, nil)

	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	get := func() (out reviewReply) {
		t.Helper()
		code, raw := request(t, srv, token, "GET", "/v1/barcode-review", "")
		if code != 200 || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("%d %s", code, raw)
		}
		return out
	}
	decide := func(id, body string, want int) {
		t.Helper()
		if code, raw := request(t, srv, token, "POST", "/v1/barcode-review/"+id, body); code != want {
			t.Fatalf("%s: %d %s", body, code, raw)
		}
	}

	if got := get(); got.Progress.Enabled || got.Progress.Checked != 0 || got.Progress.Total != 4 {
		t.Fatalf("before starting: %+v", got.Progress)
	}
	time.Sleep(20 * time.Millisecond)
	if len(looked) != 0 {
		t.Fatal("looked up barcodes without being asked to")
	}
	if code, raw := request(t, srv, token, "PUT", "/v1/barcode-review", `{"enabled":true}`); code != 204 {
		t.Fatalf("%d %s", code, raw)
	}
	var got reviewReply
	for i := 0; i < 200; i++ {
		if got = get(); got.Progress.Checked == 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Progress.Checked != 4 || len(looked) != 4 {
		t.Fatalf("%+v, %d lookups", got.Progress, len(looked))
	}
	have := map[string]string{}
	for _, e := range got.Entries {
		for _, s := range e.Suggestions {
			have[e.Game.Title+" "+s.Kind] += s.Value + "/" + s.Reason
		}
	}
	want := map[string]string{
		"Bloodborne edition": "Game of the Year Edition/",
		"Bloodborne region":  "us/barcode",
		"Haze mismatch":      "Haze - Xbox 360/platform",
		"Persona 5 region":   "jp/barcode",
	}
	if len(have) != len(want) {
		t.Fatalf("%v", have)
	}
	for k, v := range want {
		if have[k] != v {
			t.Errorf("%s: got %q want %q", k, have[k], v)
		}
	}
	if len(got.Missing) != 1 || got.Missing[0].Title != "Ico" || len(got.NotFound) != 1 || got.NotFound[0].Title != "Persona 5" {
		t.Fatalf("missing %+v not found %+v", got.Missing, got.NotFound)
	}

	decide(blood, `{"accept":[{"kind":"edition","value":"Steelbook"}]}`, 409)
	decide(haze, `{"accept":[{"kind":"mismatch","value":"Haze - Xbox 360"}]}`, 400)
	decide(blood, `{"accept":[{"kind":"edition","value":"Game of the Year Edition"}],"dismiss":[{"kind":"region","value":"us"}]}`, 204)
	it, err := h.store.Get(context.Background(), blood)
	if err != nil || it.Edition == nil || *it.Edition != "Game of the Year Edition" || it.Region != nil || *it.IGDBGameID != 2 || it.Notes != "keep" {
		t.Fatalf("%+v %v", it, err)
	}
	// Someone filled the edition in meanwhile, so the old suggestion is refused.
	decide(blood, `{"accept":[{"kind":"edition","value":"Game of the Year Edition"}]}`, 409)
	decide(haze, `{"dismiss":[{"kind":"mismatch","value":"Haze - Xbox 360"}]}`, 204)
	if got = get(); len(got.Entries) != 1 || got.Entries[0].Game.Title != "Persona 5" {
		t.Fatalf("%+v", got.Entries)
	}

	// Lookups took days, so clearing the cache keeps them.
	if _, err := h.store.ClearDerivedCache(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got = get(); got.Progress.Checked != 4 {
		t.Fatalf("%+v", got.Progress)
	}
}

func TestBarcodeChecksStopAtTheDailyLimit(t *testing.T) {
	h := testHandler(t)
	ctx := context.Background()
	for i := 0; i < barcodeChecksDaily; i++ {
		if err := h.store.SaveBarcodeCheck(ctx, newID(), "", nil); err != nil {
			t.Fatal(err)
		}
	}
	h.barcodeChecks.look = func(context.Context, string) (barcode.CheckResult, error) {
		t.Error("looked up past the daily limit")
		return barcode.CheckResult{}, nil
	}
	addGames(t, h, "Ico")
	if _, err := h.store.DB.Exec(`UPDATE library_items SET barcode = '711719501251'`); err != nil {
		t.Fatal(err)
	}
	if err := h.store.SetSetting(ctx, barcodeChecksSetting, "on"); err != nil {
		t.Fatal(err)
	}
	h.KickBarcodeChecks()
	var until time.Time
	for i := 0; i < 200 && until.IsZero(); i++ {
		time.Sleep(5 * time.Millisecond)
		h.barcodeChecks.mu.Lock()
		until = h.barcodeChecks.waitUntil
		h.barcodeChecks.mu.Unlock()
	}
	if d := time.Until(until); d < 23*time.Hour || d > 25*time.Hour {
		t.Fatalf("waits %s", d)
	}
}

func TestSuggestionsNeedABarcode(t *testing.T) {
	if s := suggestFixes(model.Item{Title: "Haze"}, "Halo", map[store.BarcodeDismissal]bool{}); s != nil {
		t.Fatalf("%+v", s)
	}
}
