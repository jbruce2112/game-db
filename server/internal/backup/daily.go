package backup

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	checkEvery = time.Hour
	// A little under a day, so that hourly checks don't drift.
	maxAge = 23*time.Hour + 30*time.Minute

	keepDays   = 7
	keepWeeks  = 4
	keepBefore = 3 // backups made by restores
)

// Status is what the web app shows.
type Status struct {
	LastAt *time.Time `json:"last_at"`
	Error  string     `json:"error"`
}

// Daily makes a backup every day while the server runs.
type Daily struct {
	dataDir string
	log     *slog.Logger

	mu     sync.Mutex
	failed string
}

func NewDaily(dataDir string, log *slog.Logger) *Daily {
	return &Daily{dataDir: dataDir, log: log}
}

func (d *Daily) Status() Status {
	d.mu.Lock()
	st := Status{Error: d.failed}
	d.mu.Unlock()
	list, err := List(d.dataDir)
	if err != nil {
		st.Error = err.Error()
	}
	for _, b := range list {
		if !b.saved() {
			st.LastAt = &b.At
			break
		}
	}
	return st
}

func (d *Daily) Run(ctx context.Context) {
	t := time.NewTicker(checkEvery)
	defer t.Stop()
	for {
		d.check(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Daily) check(ctx context.Context, now time.Time) {
	made, err := d.backupIfDue(ctx, now)
	d.mu.Lock()
	d.failed = ""
	if err != nil {
		d.failed = err.Error()
	}
	d.mu.Unlock()
	if err != nil {
		d.log.Error("backup", "err", err)
		return
	}
	if made == nil {
		return
	}
	d.log.Info("backup", "name", made.Name)
	if err := prune(d.dataDir); err != nil {
		d.log.Warn("backup cleanup", "err", err)
	}
}

func (d *Daily) backupIfDue(ctx context.Context, now time.Time) (*Backup, error) {
	list, err := List(d.dataDir)
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		// A date in the future comes from a clock that was wrong.
		if !b.saved() && !b.At.After(now) && now.Sub(b.At) < maxAge {
			return nil, nil
		}
	}
	b, err := create(ctx, d.dataDir, "", now)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// prune deletes old backups and the pictures that only they used.
func prune(dataDir string) error {
	list, err := List(dataDir)
	if err != nil {
		return err
	}
	keep := toKeep(list)
	for _, b := range list {
		if !keep[b.Name] {
			if err := os.Remove(b.path); err != nil {
				return err
			}
		}
	}
	used := map[string]bool{}
	for _, b := range list {
		if !keep[b.Name] {
			continue
		}
		covers, err := b.covers()
		if err != nil {
			// Its pictures are unknown, so none can be deleted safely.
			return fmt.Errorf("read %s: %w", b.Name, err)
		}
		for _, stored := range covers {
			used[stored] = true
		}
	}
	dir := filepath.Join(dataDir, dirName)
	if err := removeFiles(dir, func(name string) bool { return strings.HasPrefix(name, tmpPrefix) }); err != nil {
		return err
	}
	return removeFiles(filepath.Join(dir, coversDir), func(name string) bool { return !used[name] })
}

// toKeep picks the newest backup of each of the last keepDays days and
// keepWeeks weeks that have one. It counts backups rather than age, so a server
// that was off for months keeps what it had. list is newest first.
func toKeep(list []Backup) map[string]bool {
	keep, days, weeks := map[string]bool{}, map[string]bool{}, map[string]bool{}
	before := 0
	for _, b := range list {
		if b.saved() {
			if before < keepBefore {
				keep[b.Name] = true
			}
			before++
			continue
		}
		if day := b.At.Format(time.DateOnly); !days[day] && len(days) < keepDays {
			days[day] = true
			keep[b.Name] = true
		}
		y, w := b.At.ISOWeek()
		if week := fmt.Sprint(y, "-", w); !weeks[week] && len(weeks) < keepWeeks {
			weeks[week] = true
			keep[b.Name] = true
		}
	}
	return keep
}

func removeFiles(dir string, match func(name string) bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !match(e.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
