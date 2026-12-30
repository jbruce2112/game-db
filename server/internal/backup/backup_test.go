package backup

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"game-db/internal/model"
	"game-db/internal/store"
)

var ctx = context.Background()

func openStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func id(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func game(n int, title string, at time.Time) model.Item {
	return model.Item{ID: id(n), Title: title, Platform: "SNES", Completeness: "cib", CreatedAt: at, UpdatedAt: at}
}

// push sends rows the way a phone does.
func push(t *testing.T, st *store.Store, items ...model.Item) {
	t.Helper()
	if _, err := st.Sync(ctx, 0, items, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func setCover(t *testing.T, st *store.Store, n int, cover, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(st.DataDir, "covers", cover+".img"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCover(ctx, cover, "", "image/jpeg", cover+".img"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE library_items SET cover_id = ? WHERE id = ?`, cover, id(n)); err != nil {
		t.Fatal(err)
	}
}

func mustCreate(t *testing.T, dir string, at time.Time) Backup {
	t.Helper()
	b, err := create(ctx, dir, "", at)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func title(t *testing.T, st *store.Store, n int) string {
	t.Helper()
	it, err := st.Get(ctx, id(n))
	if err != nil {
		t.Fatal(err)
	}
	if it.DeletedAt != nil {
		return "deleted"
	}
	return it.Title
}

func TestRestoreWinsOverDevices(t *testing.T) {
	dir := t.TempDir()
	st := openStore(t, dir)
	old := time.Now().Add(-48 * time.Hour)
	push(t, st, game(1, "Edited", old), game(2, "Deleted", old), game(3, "Same", old))
	setCover(t, st, 1, "c1", "old picture")
	if err := st.CreateToken(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	b := mustCreate(t, dir, time.Now().Add(-24*time.Hour))
	if raw, _ := os.ReadFile(b.path); strings.Contains(string(raw), "phone") {
		t.Error("the backup holds a sign-in token")
	}

	late := time.Now().Add(-time.Hour)
	edited, deleted, added := game(1, "Wrong", late), game(2, "Deleted", late), game(4, "Added", late)
	deleted.DeletedAt = &late
	push(t, st, edited, deleted, added)
	setCover(t, st, 1, "c1", "new picture")
	before, err := st.Sync(ctx, 0, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Restore(ctx, dir, b.Name); err == nil || !strings.Contains(err.Error(), "stop it first") {
		t.Fatalf("restore with the server running: %v", err)
	}
	if got := title(t, st, 1); got != "Wrong" {
		t.Fatalf("a refused restore changed the library: %q", got)
	}
	st.Close()

	res, err := Restore(ctx, dir, b.Name)
	if err != nil {
		t.Fatal(err)
	}
	if res.Items != 3 || res.Saved == "" || res.Damaged != "" {
		t.Errorf("result %+v", res)
	}
	st = openStore(t, dir)
	// A phone that saw the later rows sends them again, and pulls what is new.
	push(t, st, edited, deleted, added)
	for n, want := range map[int]string{1: "Edited", 2: "Deleted", 3: "Same", 4: "deleted"} {
		if got := title(t, st, n); got != want {
			t.Errorf("game %d is %q, want %q", n, got, want)
		}
	}
	after, err := st.Sync(ctx, before.Cursor, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if after.Cursor <= before.Cursor || len(after.Changes) != 3 {
		t.Errorf("a phone at %d gets %d changes up to %d", before.Cursor, len(after.Changes), after.Cursor)
	}
	if !st.ValidToken(ctx, "phone") {
		t.Error("the phone was signed out")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "covers", "c1.img")); string(got) != "old picture" {
		t.Errorf("cover is %q", got)
	}
	// An edit the phone hadn't sent before the restore still counts.
	push(t, st, game(3, "Offline edit", time.Now()))
	if got := title(t, st, 3); got != "Offline edit" {
		t.Errorf("offline edit lost: %q", got)
	}
	st.Close()

	// The restore itself can be undone.
	if _, err := Restore(ctx, dir, res.Saved); err != nil {
		t.Fatal(err)
	}
	st = openStore(t, dir)
	for n, want := range map[int]string{1: "Wrong", 2: "deleted", 4: "Added"} {
		if got := title(t, st, n); got != want {
			t.Errorf("after undo, game %d is %q, want %q", n, got, want)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "covers", "c1.img")); string(got) != "new picture" {
		t.Errorf("after undo, cover is %q", got)
	}
}

func TestRestoreLostOrDamagedDatabase(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		dir := t.TempDir()
		st := openStore(t, dir)
		push(t, st, game(1, "Kept", time.Now().Add(-time.Hour)))
		setCover(t, st, 1, "c1", "picture")
		b := mustCreate(t, dir, time.Now())
		st.Close()

		live := filepath.Join(dir, store.DBName)
		os.RemoveAll(filepath.Join(dir, "covers"))
		os.Remove(live)
		if damaged {
			os.WriteFile(live, []byte(strings.Repeat("garbage ", 4096)), 0o644)
			os.WriteFile(live+"-wal", []byte("stale log"), 0o644)
		}
		res, err := Restore(ctx, dir, b.Name)
		if err != nil {
			t.Fatalf("damaged=%v: %v", damaged, err)
		}
		if res.Items != 1 || res.Saved != "" || (res.Damaged != "") != damaged {
			t.Errorf("damaged=%v: %+v", damaged, res)
		}
		st = openStore(t, dir)
		c := "c1"
		if title(t, st, 1) != "Kept" || !st.CoverExists(ctx, &c) {
			t.Errorf("damaged=%v: library or cover not restored", damaged)
		}
	}
}

func TestBackupWhileWriting(t *testing.T) {
	dir := t.TempDir()
	st := openStore(t, dir)
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		// Each sync adds a pair, so a consistent copy never holds half of one.
		for n := 1; ; n += 2 {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			now := time.Now()
			if _, err := st.Sync(ctx, 1<<40, []model.Item{game(n, "a", now), game(n+1, "b", now)}, now); err != nil {
				done <- err
				return
			}
		}
	}()
	start := time.Now()
	for i := 0; i < 8; i++ {
		time.Sleep(20 * time.Millisecond)
		b := mustCreate(t, dir, start.Add(time.Duration(i)*time.Second))
		n, err := b.Items()
		if err != nil || n%2 != 0 {
			t.Errorf("backup %d holds %d games, %v", i, n, err)
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatalf("a backup got in the way of a write: %v", err)
	}
}

func TestDailyScheduleAndPrune(t *testing.T) {
	dir := t.TempDir()
	st := openStore(t, dir)
	push(t, st, game(1, "Game", time.Now()))
	d := NewDaily(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if d.Status().LastAt != nil {
		t.Error("a backup before the first one")
	}
	start := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	hours := 60 * 24
	for h := 0; h < hours; h++ {
		if h%24 == 0 {
			setCover(t, st, 1, "c1", fmt.Sprintf("picture %d", h/24))
		}
		d.check(ctx, start.Add(time.Duration(h)*time.Hour))
		if e := d.Status().Error; e != "" {
			t.Fatal(e)
		}
	}
	list, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 9 || len(list) > keepDays+keepWeeks {
		t.Errorf("%d backups kept", len(list))
	}
	if last := start.Add(59 * 24 * time.Hour); !list[0].At.Equal(last) || !list[6].At.Equal(last.Add(-6*24*time.Hour)) {
		t.Errorf("kept %v", list)
	}
	pool, _ := os.ReadDir(filepath.Join(dir, dirName, coversDir))
	if len(pool) != len(list) {
		t.Errorf("%d pictures stored for %d backups", len(pool), len(list))
	}
	for _, b := range list {
		covers, err := b.covers()
		if err != nil || !isStored(filepath.Join(dir, dirName, coversDir), covers["c1.img"], len("picture 59")) {
			t.Errorf("%s lost its picture: %v", b.Name, err)
		}
	}
}

func TestFullDiskKeepsOldBackups(t *testing.T) {
	dir := t.TempDir()
	st := openStore(t, dir)
	push(t, st, game(1, "Game", time.Now()))
	d := NewDaily(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d.check(ctx, time.Now().Add(-72*time.Hour))

	old := freeBytes
	defer func() { freeBytes = old }()
	freeBytes = func(string) (uint64, error) { return minFree, nil }
	d.check(ctx, time.Now())
	if s := d.Status(); !strings.Contains(s.Error, "not enough disk space") || s.LastAt == nil {
		t.Errorf("status %+v", s)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, dirName))
	if len(entries) != 2 { // the first backup and covers
		t.Errorf("left %v", entries)
	}
	freeBytes = old
	d.check(ctx, time.Now())
	if s := d.Status(); s.Error != "" {
		t.Errorf("still failing: %+v", s)
	}
}
