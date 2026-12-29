package launchbox

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const metadata = `<?xml version="1.0" standalone="yes"?>
<LaunchBox>
  <Game><Name>Bloodborne</Name><ReleaseYear>2015</ReleaseYear><DatabaseID>1</DatabaseID><Platform>Sony Playstation 4</Platform></Game>
  <Game><Name>Pokémon Red Version</Name><DatabaseID>2</DatabaseID><Platform>Nintendo Game Boy</Platform></Game>
  <Game><Name>Bloodborne</Name><DatabaseID>3</DatabaseID><Platform>Arcade</Platform></Game>
  <Game><Name>Biohazard</Name><DatabaseID>4</DatabaseID><Platform>Sony Playstation</Platform></Game>
  <Game><Name>Bloodborne: The Old Hunters</Name><DatabaseID>5</DatabaseID><Platform>Sony Playstation 4</Platform></Game>
  <Game><Name>Resident Evil 4 (2023)</Name><DatabaseID>6</DatabaseID><Platform>Sony Playstation 5</Platform></Game>
  <Game><Name>Metroid Prime 4: Beyond: Nintendo Switch 2 Edition</Name><DatabaseID>7</DatabaseID><Platform>Nintendo Switch 2</Platform></Game>
  <GameImage><DatabaseID>6</DatabaseID><FileName>re4.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>7</DatabaseID><FileName>mp4.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameAlternateName><AlternateName>Resident Evil</AlternateName><DatabaseID>4</DatabaseID><Region>North America</Region></GameAlternateName>
  <GameImage><DatabaseID>1</DatabaseID><FileName>back.jpg</FileName><Type>Box - Back</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>1</DatabaseID><FileName>jp.png</FileName><Type>Box - Front</Type><Region>Japan</Region></GameImage>
  <GameImage><DatabaseID>1</DatabaseID><FileName>eu.jpg</FileName><Type>Box - Front</Type><Region>Europe</Region></GameImage>
  <GameImage><DatabaseID>1</DatabaseID><FileName>us.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>2</DatabaseID><FileName>red.jpg</FileName><Type>Box - Front</Type></GameImage>
  <GameImage><DatabaseID>3</DatabaseID><FileName>arcade.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>4</DatabaseID><FileName>re.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>5</DatabaseID><FileName>hunters.jpg</FileName><Type>Box - Front</Type><Region>Japan</Region></GameImage>
  <Game><Name>Tomb Raider IV-V-VI Remastered</Name><DatabaseID>8</DatabaseID><Platform>Sony Playstation 5</Platform></Game>
  <GameImage><DatabaseID>8</DatabaseID><FileName>tr.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <Game><Name>Control: Ultimate Edition</Name><DatabaseID>9</DatabaseID><Platform>Sony Playstation 5</Platform></Game>
  <GameImage><DatabaseID>9</DatabaseID><FileName>control.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <Game><Name>Twisted Metal</Name><DatabaseID>12</DatabaseID><Platform>Sony Playstation</Platform></Game>
  <GameImage><DatabaseID>12</DatabaseID><FileName>r2_a.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>12</DatabaseID><FileName>c.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <GameImage><DatabaseID>12</DatabaseID><FileName>b.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <Game><Name>Control Resonant</Name><DatabaseID>10</DatabaseID><Platform>Sony Playstation 5</Platform></Game>
  <GameImage><DatabaseID>10</DatabaseID><FileName>resonant.jpg</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
  <Game><Name>Silent Hill f</Name><DatabaseID>11</DatabaseID><Platform>Sony Playstation 5</Platform></Game>
  <GameImage><DatabaseID>11</DatabaseID><FileName>shf-it.jpg</FileName><Type>Box - Front</Type><Region>Italy</Region></GameImage>
  <GameImage><DatabaseID>11</DatabaseID><FileName>shf.jpg</FileName><Type>Fanart - Box - Front</Type></GameImage>
</LaunchBox>`

func testClient(t *testing.T) *Client {
	t.Helper()
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	w, _ := zw.Create("Metadata.xml")
	_, _ = w.Write([]byte(metadata))
	_ = zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive.Bytes())
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	c := New(dir)
	c.MetadataURL = srv.URL
	if !c.Building() {
		t.Fatal("expected no index yet")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c = New(dir) // the index is kept across restarts
	t.Cleanup(func() { _ = c.Close() })
	if !c.Ready() {
		t.Fatal("index not reopened")
	}
	return c
}

func TestFindMatchesRegion(t *testing.T) {
	c := testClient(t)
	for _, tc := range []struct{ title, platform, region, want string }{
		{"Bloodborne", "PlayStation 4", "us", "us.jpg"},
		{"Bloodborne", "PlayStation 4", "eu", "eu.jpg"},
		{"Bloodborne", "PlayStation 4", "jp", "jp.png"},
		{"Bloodborne", "PlayStation 4", "", "us.jpg"},
		{"Bloodborne: The Old Hunters", "PlayStation 4", "us", ""}, // only Japanese art
		{"Bloodborne: Game of the Year Edition", "PlayStation 4", "eu", ""},
		{"Pokemon Red", "Game Boy", "us", "red.jpg"},
		{"Resident Evil", "PS1", "us", "re.jpg"},
		{"Resident Evil 4", "PlayStation 5", "us", "re4.jpg"},
		{"Metroid Prime 4: Beyond", "Nintendo Switch 2", "us", "mp4.jpg"},
		{"Tomb Raider IV-VI Remastered", "PlayStation 5", "us", "tr.jpg"},
		{"Control", "PlayStation 5", "us", "control.jpg"}, // the only edition, and not Resonant
		{"Resident Evil 4: 20th Anniversary Edition", "PlayStation 5", "us", "re4.jpg"},
		{"Twisted Metal", "PlayStation", "us", "b.jpg"}, // whatever order the archive has them in
		{"Silent Hill f", "PlayStation 5", "us", "shf.jpg"},
		{"Silent Hill f", "PlayStation 5", "eu", ""},
		{"Bloodborne", "PlayStation 5", "us", ""},
		{"Bloodborne", "Toaster", "us", ""},
	} {
		found, err := c.Find(context.Background(), tc.title, tc.platform, tc.region)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if len(found) > 0 {
			got = found[0].File
		}
		if got != tc.want {
			t.Errorf("%s %s %q: got %q, want %q", tc.title, tc.platform, tc.region, got, tc.want)
		}
	}
}

func TestSearchListsEveryRegion(t *testing.T) {
	c := testClient(t)
	got, err := c.Search(context.Background(), "bloodborne", "PlayStation 4", "eu", 10)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range got {
		files = append(files, f.File)
	}
	if len(files) != 4 || files[0] != "eu.jpg" || files[3] != "hunters.jpg" {
		t.Fatalf("%v", files)
	}
	if ok, _ := c.Has(context.Background(), "eu.jpg"); !ok {
		t.Error("eu.jpg should be known")
	}
	if ok, _ := c.Has(context.Background(), "arcade.jpg"); ok {
		t.Error("other platforms should be left out")
	}
}

func TestFailedDownloadWaits(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	c := New(t.TempDir())
	c.MetadataURL = srv.URL
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
	if err := c.Refresh(context.Background()); err != nil || calls != 1 {
		t.Fatalf("err %v, calls %d", err, calls)
	}
	if c.Ready() || c.Building() {
		t.Fatal("other sources should take over")
	}
}
