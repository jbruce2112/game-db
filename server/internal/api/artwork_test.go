package api

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"encoding/json"

	"game-db/internal/launchbox"
	"game-db/internal/model"
	"game-db/internal/store"
	"game-db/internal/tgdb"
)

func testPicture(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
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
func (f *fakeRegional) Find(_ context.Context, title, _, region string) (launchbox.Front, bool, error) {
	if title != "Bloodborne" {
		region = title
	}
	file, ok := f.fronts[region]
	return launchbox.Front{File: file, Region: region}, ok, nil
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
		pictures: map[string][]byte{"us.png": testPicture(t, 10, 20), "eu.png": testPicture(t, 11, 20)},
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
	if w := f.width(t); w != 10 {
		t.Fatalf("us art: width %d", w)
	}
	before, _ := f.h.store.Get(ctx, f.item.ID)

	// The phone changes the region and still sends the old box art id.
	edited, eu := before, "eu"
	edited.Region = &eu
	edited.UpdatedAt = time.Now().UTC()
	if _, err := f.h.store.Sync(ctx, before.SyncSeq, []model.Item{edited}, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if w := f.width(t); w != 11 {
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
	f.src.pictures["goty.png"] = testPicture(t, 12, 20)
	f.h.tgdb = fakeBoxArt{ // only knows the standard game
		plats:   []tgdb.Platform{{ID: 4919, Name: "Sony Playstation 4"}},
		game:    tgdb.Game{ID: 1, Title: "Bloodborne", FrontURL: "x", SourceID: "tgdb:x"},
		payload: testPicture(t, 33, 40),
	}
	for _, step := range []struct {
		edition string
		width   int
	}{{"Game of the Year Edition", 12}, {"Gold foil case", 0}, {"", 10}} {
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
	id, err := f.h.saveArtwork(ctx, "tgdb:old.jpg", testPicture(t, 99, 20))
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
	if w := f.width(t); w != 10 {
		t.Fatalf("width %d", w)
	}
}

func TestTGDBOnlyFillsInForAmericanCopies(t *testing.T) {
	f := newArtworkFixture(t)
	f.src.fronts = nil
	f.h.tgdb = fakeBoxArt{
		plats:   []tgdb.Platform{{ID: 4919, Name: "Sony Playstation 4"}},
		game:    tgdb.Game{ID: 1, Title: "Bloodborne", FrontURL: "x", SourceID: "tgdb:x"},
		payload: testPicture(t, 33, 40),
	}
	f.h.backfillMissingBoxCovers(context.Background())
	if w := f.width(t); w != 33 {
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
	if w := f.width(t); w != 11 {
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
	if err := f.h.store.ReplaceAll(ctx, []model.Item{bare}); err != nil {
		t.Fatal(err)
	}
	check("CSV import")

	if code, b := f.call("DELETE", path, "", nil); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	f.h.backfillMissingBoxCovers(ctx)
	if m, _ := f.h.store.BoxMatch(ctx, f.item.ID); m.Status != store.BoxFound || f.width(t) != 11 {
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
