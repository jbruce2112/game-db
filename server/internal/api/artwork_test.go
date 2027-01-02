package api

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"encoding/json"

	"game-db/internal/artwork"
	"game-db/internal/barcode"
	"game-db/internal/launchbox"
	"game-db/internal/model"
	"game-db/internal/store"
	"game-db/internal/tgdb"
)

func testPicture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{120, 90, 40, 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// testBox is a picture shaped and marked like the front of a PS4 box.
func testBox(t *testing.T, w int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, w*5/4))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{120, 90, 40, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w, w/8), image.NewUniform(color.RGBA{0, 80, 180, 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fakeRegional has one front per region, told apart by width.
type fakeRegional struct {
	fronts    map[string]string // region → file
	pictures  map[string][]byte
	notReady  bool
	failing   bool
	downloads int
}

func (f *fakeRegional) Refresh(context.Context) error { return nil }
func (f *fakeRegional) Ready() bool                   { return !f.notReady }
func (f *fakeRegional) Building() bool                { return f.notReady }
func (f *fakeRegional) ImageURL(file string) string   { return "https://images.example/" + file }
func (f *fakeRegional) Find(_ context.Context, title, _, region string) ([]launchbox.Front, error) {
	if title != "Bloodborne" {
		region = title
	}
	file, ok := f.fronts[region]
	if !ok {
		return nil, nil
	}
	return []launchbox.Front{{File: file, Region: region}}, nil
}
func (f *fakeRegional) Search(context.Context, string, string, string, int) ([]launchbox.Front, error) {
	var out []launchbox.Front
	for region, file := range f.fronts {
		out = append(out, launchbox.Front{File: file, Region: region})
	}
	return out, nil
}
func (f *fakeRegional) Has(_ context.Context, file string) (bool, error) {
	_, ok := f.pictures[file]
	return ok, nil
}
func (f *fakeRegional) Download(_ context.Context, file string) ([]byte, error) {
	f.downloads++
	if f.failing {
		return nil, errors.New("offline")
	}
	return f.pictures[file], nil
}

type artworkFixture struct {
	h    *Handler
	src  *fakeRegional
	item model.Item
	call func(method, path, contentType string, body []byte) (int, []byte)
}

func newArtworkFixture(t *testing.T) artworkFixture {
	h := testHandler(t)
	src := &fakeRegional{
		fronts:   map[string]string{"us": "us.png", "eu": "eu.png"},
		pictures: map[string][]byte{"us.png": testBox(t, 100), "eu.png": testBox(t, 110)},
	}
	h.launchbox = src
	now := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	us := "us"
	item, err := h.store.Insert(context.Background(), model.Item{
		ID: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Title: "Bloodborne", Platform: "PlayStation 4",
		Region: &us, Completeness: "cib", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.Router())
	t.Cleanup(srv.Close)
	token := loginToken(t, srv.Client(), srv.URL)
	call := func(method, path, contentType string, body []byte) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b
	}
	return artworkFixture{h, src, item, call}
}

// width of the stored box art, 0 when there is none.
func (f artworkFixture) width(t *testing.T) int {
	t.Helper()
	item, err := f.h.store.Get(context.Background(), f.item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !f.h.store.CoverExists(context.Background(), item.BoxCoverID) {
		return 0
	}
	code, b := f.call("GET", "/v1/covers/"+*item.BoxCoverID, "", nil)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if code != 200 || err != nil {
		t.Fatalf("cover %d %v", code, err)
	}
	return cfg.Width
}

func TestBoxArtFollowsRegion(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	f.h.backfillMissingBoxCovers(ctx)
	if w := f.width(t); w != 100 {
		t.Fatalf("us art: width %d", w)
	}
	before, _ := f.h.store.Get(ctx, f.item.ID)

	// Searching again with the same result keeps the picture's id.
	if _, err := f.h.store.DB.Exec(`UPDATE box_cover_matches SET query_key = 'old'`); err != nil {
		t.Fatal(err)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if again, _ := f.h.store.Get(ctx, f.item.ID); *again.BoxCoverID != *before.BoxCoverID || again.SyncSeq != before.SyncSeq {
		t.Fatal("the same art should keep its id")
	}

	// The phone changes the region and still sends the old box art id.
	edited, eu := before, "eu"
	edited.Region = &eu
	edited.UpdatedAt = time.Now().UTC()
	if _, err := f.h.store.Sync(ctx, before.SyncSeq, []model.Item{edited}, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if w := f.width(t); w != 110 {
		t.Fatalf("eu art: width %d", w)
	}
	after, _ := f.h.store.Get(ctx, f.item.ID)
	if *after.BoxCoverID == *before.BoxCoverID || after.SyncSeq <= before.SyncSeq {
		t.Fatal("new art needs a new id and a sync")
	}

	// No Japanese art: show none, rather than another region's.
	if code, b := f.call("PATCH", "/v1/library/"+f.item.ID, "application/json", []byte(`{"region":"jp"}`)); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if w := f.width(t); w != 0 {
		t.Fatalf("jp art: width %d", w)
	}
	n := f.src.downloads
	f.h.backfillMissingBoxCovers(ctx)
	if f.src.downloads != n {
		t.Fatal("a miss should be remembered")
	}
}

func TestBoxArtFollowsEdition(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	f.src.fronts["Bloodborne: Game of the Year Edition"] = "goty.png"
	f.src.pictures["goty.png"] = testBox(t, 120)
	f.h.tgdb = fakeBoxArt{ // only knows the standard game
		plats:   []tgdb.Platform{{ID: 4919, Name: "Sony Playstation 4"}},
		game:    tgdb.Game{ID: 1, Title: "Bloodborne", FrontURL: "x", SourceID: "tgdb:x"},
		payload: testBox(t, 130),
	}
	for _, step := range []struct {
		edition string
		width   int
	}{{"Game of the Year Edition", 120}, {"Gold foil case", 0}, {"", 100}} {
		body, _ := json.Marshal(map[string]string{"edition": step.edition})
		if code, b := f.call("PATCH", "/v1/library/"+f.item.ID, "application/json", body); code != 200 {
			t.Fatalf("%d %s", code, b)
		}
		f.h.backfillMissingBoxCovers(ctx)
		if w := f.width(t); w != step.width {
			t.Fatalf("%q: width %d, want %d", step.edition, w, step.width)
		}
	}
}

func TestOldRegionBlindArtIsReplaced(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	id, err := f.h.saveArtwork(ctx, "tgdb:old.jpg", testBox(t, 90))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.h.store.SetBoxCoverID(ctx, f.item.ID, id); err != nil {
		t.Fatal(err)
	}
	f.src.notReady = true
	f.h.backfillMissingBoxCovers(ctx)
	if got, _ := f.h.store.Get(ctx, f.item.ID); got.BoxCoverID == nil || *got.BoxCoverID != id {
		t.Fatal("old art should stay until the index is ready")
	}
	f.src.notReady = false
	f.src.failing = true
	f.h.backfillMissingBoxCovers(ctx)
	if got, _ := f.h.store.Get(ctx, f.item.ID); got.BoxCoverID == nil || *got.BoxCoverID != id {
		t.Fatal("old art should stay when a download fails")
	}
	f.src.failing = false
	f.h.backfillMissingBoxCovers(ctx)
	if w := f.width(t); w != 100 {
		t.Fatalf("width %d", w)
	}
}

func TestTGDBOnlyFillsInForAmericanCopies(t *testing.T) {
	f := newArtworkFixture(t)
	f.src.fronts = nil
	f.h.tgdb = fakeBoxArt{
		plats:   []tgdb.Platform{{ID: 4919, Name: "Sony Playstation 4"}},
		game:    tgdb.Game{ID: 1, Title: "Bloodborne", FrontURL: "x", SourceID: "tgdb:x"},
		payload: testBox(t, 130),
	}
	f.h.backfillMissingBoxCovers(context.Background())
	if w := f.width(t); w != 130 {
		t.Fatalf("us: width %d", w)
	}
	f.call("PATCH", "/v1/library/"+f.item.ID, "application/json", []byte(`{"region":"eu"}`))
	f.h.backfillMissingBoxCovers(context.Background())
	if w := f.width(t); w != 0 {
		t.Fatalf("eu: width %d", w)
	}
}

func TestChosenArtworkStays(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	path := "/v1/library/" + f.item.ID + "/artwork"

	code, b := f.call("GET", path, "", nil)
	if code != 200 || strings.Count(string(b), `"preview_url"`) != 2 || !strings.Contains(string(b), `"chosen":false`) {
		t.Fatalf("%d %s", code, b)
	}
	if code, _ := f.call("PUT", path, "application/json", []byte(`{"option":"launchbox:../secret"}`)); code != 400 {
		t.Fatalf("unknown option: %d", code)
	}
	if code, b := f.call("PUT", path, "application/json", []byte(`{"option":"launchbox:eu.png"}`)); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	if w := f.width(t); w != 110 {
		t.Fatalf("picked: width %d", w)
	}
	if code, _ := f.call("PUT", path, "image/png", []byte("not a picture")); code != 415 {
		t.Fatalf("bad upload: %d", code)
	}
	code, b = f.call("PUT", path, "image/png", testPicture(t, 1500, 3000))
	var item model.Item
	if err := json.Unmarshal(b, &item); code != 200 || err != nil {
		t.Fatalf("%d %s", code, b)
	}
	if item.CoverID == nil || item.BoxCoverID == nil || *item.CoverID != *item.BoxCoverID {
		t.Fatal("chosen art should show in both views")
	}
	check := func(when string) {
		t.Helper()
		if w := f.width(t); w != 400 {
			t.Fatalf("%s: width %d", when, w)
		}
		if got, _ := f.h.store.Get(ctx, f.item.ID); got.CoverID == nil || *got.CoverID != *item.CoverID {
			t.Fatalf("%s: poster changed", when)
		}
	}
	check("upload")
	f.h.backfillMissingBoxCovers(ctx)
	check("backfill")
	f.call("PATCH", "/v1/library/"+f.item.ID, "application/json", []byte(`{"region":"eu"}`))
	f.h.backfillMissingBoxCovers(ctx)
	check("region edit")

	stale, _ := f.h.store.Get(ctx, f.item.ID)
	old := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	stale.CoverID, stale.BoxCoverID = &old, &old
	stale.UpdatedAt = time.Now().UTC().Add(time.Minute)
	if _, err := f.h.store.Sync(ctx, 0, []model.Item{stale}, time.Now()); err != nil {
		t.Fatal(err)
	}
	check("sync")
	if _, err := f.h.store.ClearDerivedCache(ctx); err != nil {
		t.Fatal(err)
	}
	check("cache clear")
	bare, _ := f.h.store.Get(ctx, f.item.ID)
	bare.CoverID, bare.BoxCoverID = nil, nil
	if err := f.h.store.ReplaceAll(ctx, model.KindGame, []model.Item{bare}); err != nil {
		t.Fatal(err)
	}
	check("CSV import")

	if code, b := f.call("DELETE", path, "", nil); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if m, _ := f.h.store.BoxMatch(ctx, f.item.ID); m.Status != store.BoxFound || f.width(t) != 110 {
		t.Fatalf("automatic again: %+v", m)
	}
}

func TestCopyRegionFromBarcode(t *testing.T) {
	eu := "eu"
	for code, want := range map[string]string{
		"045496596958": "us", "0045496596958": "us", "4902370548495": "jp", "5030917077449": "eu", "8885011017559": "", "": "",
	} {
		c := code
		if got := copyRegion(model.Item{Barcode: &c}); got != want {
			t.Errorf("%s: got %q, want %q", code, got, want)
		}
	}
	us := "045496596958"
	if got := copyRegion(model.Item{Barcode: &us, Region: &eu}); got != "eu" {
		t.Errorf("the entered region wins, got %q", got)
	}
}

func TestBarcodePicturesFillIn(t *testing.T) {
	f := newArtworkFixture(t)
	ctx := context.Background()
	const code = "711719501251"
	pictures := map[string][]byte{
		"/poster.png": testPicture(t, 300, 400),
		"/thumb.png":  testBox(t, 200),
		"/box.png":    testBox(t, 320),
	}
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := pictures[r.URL.Path]; ok {
			_, _ = w.Write(p)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(shop.Close)
	f.h.pictures = shop.Client()
	lookups := 0
	f.h.barcodeChecks.pace = time.Millisecond
	f.h.barcodeChecks.look = func(context.Context, string) (barcode.CheckResult, error) {
		lookups++
		return barcode.CheckResult{Remaining: -1, Product: barcode.Product{
			Title:  "Bloodborne - PlayStation 4",
			Images: []string{shop.URL + "/gone.png", shop.URL + "/poster.png", shop.URL + "/thumb.png", shop.URL + "/box.png"},
		}}, nil
	}
	if _, err := f.h.store.DB.Exec(`UPDATE library_items SET barcode = ?`, code); err != nil {
		t.Fatal(err)
	}

	// A good scan needs no lookup.
	f.h.backfillMissingBoxCovers(ctx)
	f.h.runBarcodeChecks(ctx)
	if w := f.width(t); w != 100 || lookups != 0 {
		t.Fatalf("width %d, lookups %d", w, lookups)
	}

	// Without one, the barcode is looked up and its picture used.
	f.src.fronts = nil
	if _, err := f.h.store.DB.Exec(`DELETE FROM box_cover_matches`); err != nil {
		t.Fatal(err)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if w := f.width(t); w != 0 {
		t.Fatalf("width %d", w)
	}
	waiting := func() bool {
		item, _ := f.h.store.Get(ctx, f.item.ID)
		f.h.decorateBoxCover(ctx, &item)
		return item.BoxArtWaiting
	}
	if !waiting() {
		t.Fatal("the barcode is still to be looked up")
	}
	f.h.runBarcodeChecks(ctx)
	f.h.backfillMissingBoxCovers(ctx)
	for wait := 0; f.width(t) != 320 && wait < 100; wait++ {
		time.Sleep(20 * time.Millisecond) // the lookup starts its own search
	}
	if w := f.width(t); w != 320 || lookups != 1 {
		t.Fatalf("width %d, lookups %d", w, lookups)
	}
	if waiting() {
		t.Fatal("nothing is left to look up")
	}
	if m, _ := f.h.store.BoxMatch(ctx, f.item.ID); awaitsBarcode(m) {
		t.Fatalf("%+v", m)
	}
}

func TestReissueNeedsItsEdition(t *testing.T) {
	hits := "Greatest Hits"
	regular := model.Item{Title: "Bloodborne"}
	budget := model.Item{Title: "Bloodborne", Edition: &hits}
	if wantsReissue(regular) || !wantsReissue(budget) || boxTitle(budget) != "Bloodborne" {
		t.Fatal("a budget line is listed under the game's own name")
	}
	h := testHandler(t)
	if h.boxQueryKey(regular) == h.boxQueryKey(budget) {
		t.Fatal("setting the edition should search again")
	}
	p := boxPick{platform: "sony playstation 4"}
	if p.rightLine(artwork.Front{Reissue: true}) || !p.rightLine(artwork.Front{}) {
		t.Fatal("a regular copy should not get the budget box")
	}
	p.reissue = true
	if !p.rightLine(artwork.Front{Reissue: true}) || p.rightLine(artwork.Front{}) {
		t.Fatal("a budget copy should get the budget box")
	}
}

func TestChangedReissueRulesSearchAgain(t *testing.T) {
	h := testHandler(t)
	key := func(platform string) string {
		return h.boxQueryKey(model.Item{Title: "Halo", Platform: platform})
	}
	if got := key("PlayStation 4"); got != "tgdb-3|halo|playstation 4|||" {
		t.Fatalf("an unchanged rule keeps its key, got %q", got)
	}
	if got := key("Xbox"); got != "tgdb-3|halo|xbox|||+v2" {
		t.Fatalf("got %q", got)
	}
	for _, edition := range []string{"Platinum Family Hits", "Family Hits", "Best of Platinum Hits",
		"Players' Choice Million Seller", "Player's Choice Million Seller", "Favoritos"} {
		if !wantsReissue(model.Item{Title: "Halo", Edition: &edition}) {
			t.Errorf("%q is a budget line", edition)
		}
	}
}

func TestPicturesOnlyFromPublicAddresses(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	if _, err := publicHTTPClient().Get(srv.URL); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("got %v", err)
	}
}
