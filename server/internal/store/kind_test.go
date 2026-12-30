package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"game-db/internal/model"
)

const (
	gameID  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	albumID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func album(now time.Time) model.Item {
	it := item(albumID, "Discovery", now)
	catalog, id := "musicbrainz", "b1"
	it.Kind, it.Platform, it.Completeness = model.KindMusic, "CD", model.CompletenessUnknown
	it.Catalog, it.CatalogID, it.Details = &catalog, &id, json.RawMessage(`{"artist":"Daft Punk"}`)
	return it
}

func TestSyncSendsOnlyKnownKinds(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if _, err := s.Sync(ctx, 0, []model.Item{item(gameID, "Zelda", now), album(now)}, now, model.KindGame, model.KindMusic); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		kinds []string
		want  int
	}{
		"older app": {nil, 1},
		"games":     {[]string{"game"}, 1},
		"both":      {[]string{"game", "music"}, 2},
	} {
		res, err := s.Sync(ctx, 0, nil, now, tc.kinds...)
		if err != nil || len(res.Changes) != tc.want || res.Changes[0].ID != gameID || res.Cursor != 2 {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	// A stale edit is answered with the stored row, but only to an app that knows the kind.
	stale := album(now.Add(-time.Hour))
	if res, err := s.Sync(ctx, 2, []model.Item{stale}, now); err != nil || len(res.Changes) != 0 {
		t.Errorf("%+v %v", res, err)
	}
	if res, err := s.Sync(ctx, 2, []model.Item{stale}, now, model.KindMusic); err != nil || len(res.Changes) != 1 {
		t.Errorf("%+v %v", res, err)
	}
}

func TestSyncKeepsKindAndDetails(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if _, err := s.Sync(ctx, 0, []model.Item{album(now)}, now); err != nil {
		t.Fatal(err)
	}
	send := func(fields string) model.Item {
		t.Helper()
		now = now.Add(time.Minute)
		var it model.Item
		raw := `{"id":"` + albumID + `","title":"Discovery","platform":"CD","completeness":"unknown","notes":"n",
			"created_at":"2026-12-29T12:00:00Z","updated_at":"` + model.FormatTime(now) + `"` + fields + `}`
		if err := json.Unmarshal([]byte(raw), &it); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Sync(ctx, 0, []model.Item{it}, now); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, albumID)
		if err != nil || got.Kind != model.KindMusic || got.Notes != "n" {
			t.Fatalf("%+v %v", got, err)
		}
		return got
	}
	for _, fields := range []string{"", `,"kind":"game"`} {
		if got := send(fields); got.Catalog == nil || *got.CatalogID != "b1" || string(got.Details) != `{"artist":"Daft Punk"}` {
			t.Errorf("%q dropped the catalog fields: %+v", fields, got)
		}
	}
	if got := send(`,"catalog":null,"catalog_id":null,"details":null`); got.Catalog != nil || got.CatalogID != nil || got.Details != nil {
		t.Errorf("not cleared: %+v", got)
	}
	var it model.Item
	for _, bad := range []string{`{"kind":"book"}`, `{"details":[1]}`, `{"catalog":1}`} {
		if json.Unmarshal([]byte(bad), &it) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestImportLeavesOtherLibraries(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	const left = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	for _, it := range []model.Item{item(gameID, "Zelda", now), item(left, "Left out", now), album(now)} {
		if _, err := s.Insert(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := s.Get(ctx, albumID)
	if err := s.ReplaceAll(ctx, model.KindGame, []model.Item{item(gameID, "Zelda", now)}); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(ctx, albumID)
	if after.DeletedAt != nil || after.SyncSeq != before.SyncSeq {
		t.Errorf("album changed: %+v", after)
	}
	if got, _ := s.Get(ctx, left); got.DeletedAt == nil {
		t.Error("the game left out should be deleted")
	}

	// An id that belongs to the album must not turn it into a game.
	err := s.ReplaceAll(ctx, model.KindGame, []model.Item{item(albumID, "Zelda", now)})
	if !errors.Is(err, ErrOtherLibrary) {
		t.Fatalf("%v", err)
	}
	if got, _ := s.Get(ctx, gameID); got.DeletedAt != nil {
		t.Error("a refused import must change nothing")
	}

	// Importing music keeps the fields a CSV can't hold, and the games.
	plain := album(now)
	plain.Catalog, plain.CatalogID, plain.Details = nil, nil, nil
	if err := s.ReplaceAll(ctx, model.KindMusic, []model.Item{plain}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, albumID)
	games, _ := s.List(ctx, ListFilter{})
	if got.Kind != model.KindMusic || got.Catalog == nil || got.Details == nil || len(games) != 1 {
		t.Errorf("%+v, %d games", got, len(games))
	}
}

func TestGameLookupsIgnoreOtherLibraries(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	now := time.Now()
	code, igdb := "724384960650", int64(7)
	a := album(now)
	a.Barcode, a.IGDBGameID = &code, &igdb
	if _, err := s.Insert(ctx, a); err != nil {
		t.Fatal(err)
	}
	byCode, err1 := s.ListByBarcodes(ctx, []string{code})
	byGame, err2 := s.ListByIGDBGames(ctx, []int64{igdb})
	names, err3 := s.PlatformSpellings(ctx)
	games, err4 := s.List(ctx, ListFilter{})
	music, err5 := s.List(ctx, ListFilter{Kind: model.KindMusic})
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		t.Fatal(err)
	}
	if len(byCode)+len(byGame)+len(names)+len(games) != 0 || len(music) != 1 {
		t.Errorf("%v %v %v %v %v", byCode, byGame, names, games, music)
	}
}

// An edit made on a device before the tracks reached it must not remove them.
func TestSyncKeepsTracks(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	a := album(now)
	if _, err := s.Sync(ctx, 0, []model.Item{a}, now); err != nil {
		t.Fatal(err)
	}
	found := model.AlbumDetails{Artist: "Other", Label: "Virgin", Discs: []model.AlbumDisc{{Tracks: []model.AlbumTrack{{Number: "1", Title: "One More Time"}}}}}
	if ok, err := s.FillAlbum(ctx, albumID, "other", found); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if ok, err := s.FillAlbum(ctx, albumID, "b1", found); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	a.UpdatedAt, a.Notes = now.Add(time.Minute), "edited"
	if _, err := s.Sync(ctx, 0, []model.Item{a}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, albumID)
	if d := got.Album(); err != nil || got.Notes != "edited" || d.Artist != "Daft Punk" || len(d.Discs) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAlbumsSortByArtistThenYear(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	now := time.Now()
	for i, d := range []string{
		`{"artist":"Zappa"}`, `{"artist":"David Bowie","artist_sort":"Bowie, David","released":"2015","first_released":"1977"}`,
		`{"artist":"David Bowie","artist_sort":"Bowie, David","released":"1972"}`, ``,
	} {
		it := album(now)
		it.ID, it.Title, it.Details = albumID[:35]+string(rune('0'+i)), string(rune('a'+i)), json.RawMessage(d)
		if _, err := s.Insert(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.List(ctx, ListFilter{Kind: "music", Sort: "artist"})
	if err != nil {
		t.Fatal(err)
	}
	order := ""
	for _, it := range items {
		order += it.Title
	}
	if order != "cbad" {
		t.Error(order)
	}
}
