package statemachine

import (
	"slices"
	"sync"

	"github.com/bojanrajkovic/runny/internal/home"
)

// statusCell is the slot's mutex-guarded live-status core: the Status
// snapshot, the watcher list, the pause flag, and the failure streak. It is
// the one home for everything the slot's status lock guards, for the slot's
// entire lifetime, kept separate so fsm.go stays pure control flow (mirrors
// io.go's split for the same reason). As a rule Slot reaches c.mu only
// through a cell method; finishCycle's joint failures+Status write is the one
// carried-over exception (a raw lock, documented at its call site) — a later
// refactor (the publish seam) is the planned home for it.
type statusCell struct {
	mu       sync.Mutex
	status   Status
	onChange []func(Status)
	failures uint32
	paused   bool
}

// newStatusCell seeds the slot-constant identity fields (Slot, Pool, Image)
// so a slot that hasn't transitioned yet still renders a complete row.
func newStatusCell(name string, pool home.PoolConfig) *statusCell {
	return &statusCell{status: Status{Slot: name, Pool: pool.Name, Image: pool.Image}}
}

// snapshot returns the current status under the lock.
func (c *statusCell) snapshot() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// onChangeAppend registers a status listener.
func (c *statusCell) onChangeAppend(fn func(Status)) {
	c.mu.Lock()
	c.onChange = append(c.onChange, fn)
	c.mu.Unlock()
}

// notify calls every listener with snap (callers must not hold the lock).
func (c *statusCell) notify(fns []func(Status), snap Status) {
	for _, fn := range fns {
		fn(snap)
	}
}

// update runs mut under the lock and returns the resulting snapshot and
// listener list. It does not itself notify: some callers broadcast the
// result immediately, others deliberately don't (a value published moments
// before the next setState's broadcast would otherwise double-fire).
func (c *statusCell) update(mut func(*Status)) (Status, []func(Status)) {
	c.mu.Lock()
	if mut != nil {
		mut(&c.status)
	}
	snap := c.status
	fns := slices.Clone(c.onChange)
	c.mu.Unlock()
	return snap, fns
}

// setDetailIfChanged sets Detail and returns (snapshot, listeners, true) iff
// detail differs from the current value, or (Status{}, nil, false) when it's
// unchanged — a no-op detail update must not fire a spurious watch notify.
func (c *statusCell) setDetailIfChanged(detail string) (Status, []func(Status), bool) {
	c.mu.Lock()
	if c.status.Detail == detail {
		c.mu.Unlock()
		return Status{}, nil, false
	}
	c.status.Detail = detail
	snap := c.status
	fns := slices.Clone(c.onChange)
	c.mu.Unlock()
	return snap, fns, true
}

func (c *statusCell) isPaused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

// setPaused sets the pause flag and publishes the slot status. It publishes
// only when the flag changes, because the drainer calls it from a status
// listener. If setPaused published every time, it and the drainer would call
// each other forever.
func (c *statusCell) setPaused(p bool) {
	c.mu.Lock()
	if c.paused == p {
		c.mu.Unlock()
		return
	}
	c.paused = p
	c.status.Paused = p
	snap := c.status
	fns := slices.Clone(c.onChange)
	c.mu.Unlock()
	c.notify(fns, snap)
}

// failureCount returns the current failure streak.
func (c *statusCell) failureCount() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.failures
}
