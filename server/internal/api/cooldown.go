package api

import (
	"context"
	"sync/atomic"
	"time"
)

const (
	// maxBackfillErrors in a row ends a backfill pass.
	maxBackfillErrors = 3
	errorCooldown     = 5 * time.Minute
	quotaCooldown     = time.Hour
)

// cooldown keeps a backfill from starting again right after its source failed.
type cooldown struct{ until atomic.Int64 }

func (c *cooldown) start(d time.Duration) { c.until.Store(time.Now().Add(d).UnixNano()) }
func (c *cooldown) reset()                { c.until.Store(0) }
func (c *cooldown) active() bool          { return time.Now().UnixNano() < c.until.Load() }

// filler runs a background job that looks items up in a catalog. Only one runs at
// a time, and it waits a while after the catalog failed.
type filler struct {
	cooldown
	busy   atomic.Bool
	wanted atomic.Bool
}

const fillCooldown = time.Minute

// kick starts run unless it is running, and then has it run once more. run reports
// false when the catalog failed.
func (f *filler) kick(run func(context.Context) bool) {
	f.wanted.Store(true)
	if f.active() || !f.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		ok := true
		for ok && f.wanted.Swap(false) {
			ok = run(context.Background())
		}
		f.busy.Store(false)
		if !ok {
			f.start(fillCooldown)
			time.AfterFunc(fillCooldown+time.Second, func() { f.kick(run) })
		} else if f.wanted.Load() {
			f.kick(run) // asked for just as this ended
		}
	}()
}
