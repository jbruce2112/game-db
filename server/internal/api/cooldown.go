package api

import (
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
