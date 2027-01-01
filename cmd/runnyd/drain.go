package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/bojanrajkovic/runny/internal/socket"
	"github.com/bojanrajkovic/runny/internal/statemachine"
)

// drainSlot is the slice of *statemachine.Slot the drainer needs, an
// interface so tests drive stubs on any OS.
type drainSlot interface {
	Command(statemachine.Command) bool
	SetPaused(bool)
	Status() statemachine.Status
}

// drainer waits for every slot to stop taking jobs, then ends the daemon so
// that launchd or the Service Control Manager starts it again. A wedged guest
// and a config reload both start a drain.
//
// Start launches one goroutine, run, which does all of the work. Other
// goroutines only read or set the fields that mu protects, or wake run.
type drainer struct {
	slots []drainSlot
	log   *slog.Logger
	ctx   context.Context // the daemon's context; run returns when it's canceled
	stop  func()          // cancels ctx
	// exitCheck reports whether the next daemon process would accept the config
	// on disk, and if not, why. While it returns false, the daemon stays up with
	// its slots paused. Nil means the daemon can always exit.
	exitCheck func() (ok bool, detail string)
	// A send on wake makes run check the slots and the config again. The channel
	// needs a buffer of one. If a send arrives while run is working, the buffer
	// stores it until the next pass. One value is enough, because each pass
	// rereads everything.
	wake chan struct{}

	mu         sync.Mutex
	reason     string // empty = not draining
	holdDetail string // why exitCheck rejected the config; empty = exit not held
	exited     bool
}

func (d *drainer) setHold(detail string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.holdDetail = detail
}

// drainRetryInterval is how often run checks the slots and the config when no
// status change or reload wakes it. The retry handles two events that leave
// every slot's status unchanged: a slot drops a recycle because its command
// queue is full, and an operator fixes a config file that the exit check
// rejected.
const drainRetryInterval = 30 * time.Second

// stableStatus reports whether a slot is in a state that can't start a job.
func stableStatus(st statemachine.Status) bool {
	return st.Wedged || (st.Paused && st.State == statemachine.StateBackoff)
}

// Start begins a drain. If a drain is already active, Start returns false and
// leaves that drain's reason unchanged.
func (d *drainer) Start(reason string) bool {
	d.mu.Lock()
	if d.reason != "" {
		d.mu.Unlock()
		return false
	}
	d.reason = reason
	d.mu.Unlock()
	d.log.Error("draining fleet to idle, then restarting", "reason", reason)
	go d.run(reason)
	return true
}

// reasonLocked does the work of Reason. The caller must hold d.mu.
func (d *drainer) reasonLocked() string {
	if d.reason == "" {
		return ""
	}
	if d.holdDetail != "" {
		return d.reason + " — exit held: " + d.holdDetail
	}
	return d.reason
}

// Reason returns the active drain's reason, or "" if the daemon isn't draining.
// While the exit check rejects the config, the reason includes the check's
// detail.
func (d *drainer) Reason() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reasonLocked()
}

// State returns the drain status that the socket server publishes. It reads the
// reason and the held flag under one lock, so the two always match. The server
// calls it through DrainFn.
func (d *drainer) State() socket.DrainState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return socket.DrainState{Reason: d.reasonLocked(), ExitHeld: d.holdDetail != ""}
}

// Exited reports whether the drain finished and called stop.
func (d *drainer) Exited() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.exited
}

// observe is every slot's OnChange hook. It runs on the goroutine that changed
// the status, so it must not block. When run pauses a slot, SetPaused calls
// observe on run's own goroutine.
func (d *drainer) observe(st statemachine.Status) {
	if st.Wedged {
		d.Start("wedged guest: a VM survived force-stop (see the slot's cycle record)")
	}
	d.mu.Lock()
	draining := d.reason != ""
	d.mu.Unlock()
	if draining {
		d.recheck()
	}
}

// recheck wakes run, so that an active drain checks the slots and the config
// without waiting for the next retry. It doesn't block.
func (d *drainer) recheck() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// run drains the slots and then calls stop. It returns early if the daemon's
// context ends first.
//
// run must not hold d.mu while it calls a slot, because SetPaused calls observe,
// which takes d.mu.
func (d *drainer) run(reason string) {
	retry := time.NewTicker(drainRetryInterval)
	defer retry.Stop()

	for d.ctx.Err() == nil {
		d.settleSlots(reason)

		// Check the slots again after the exit check. Someone can resume a slot
		// while the check reads the file, and exiting would interrupt the slot's
		// new cycle.
		if d.allStable() && d.exitAllowed() && d.allStable() {
			d.mu.Lock()
			d.exited = true
			d.mu.Unlock()
			d.log.Error("fleet idle; exiting for a cold start", "reason", reason)
			d.stop()
			return
		}

		select {
		case <-d.wake:
		case <-retry.C:
		case <-d.ctx.Done():
		}
	}
}

// settleSlots pauses and recycles every slot that could still start a job. The
// pause holds the slot in BACKOFF after its current cycle, so a running job
// finishes first. The recycle ends LISTENING before max-idle.
func (d *drainer) settleSlots(reason string) {
	for _, s := range d.slots {
		if stableStatus(s.Status()) {
			continue
		}
		s.SetPaused(true)
		// Recycle even a slot that's already paused. Command drops a recycle
		// when the slot's queue is full. If it dropped an earlier one, the slot
		// would stay in LISTENING until max-idle.
		s.Command(statemachine.Command{Kind: statemachine.CmdRecycle, Reason: "draining for " + reason})
	}
}

func (d *drainer) allStable() bool {
	for _, s := range d.slots {
		if !stableStatus(s.Status()) {
			return false
		}
	}
	return true
}

// exitAllowed runs the exit check and records its result for State.
func (d *drainer) exitAllowed() bool {
	if d.exitCheck == nil {
		return true
	}
	ok, detail := d.exitCheck()
	if !ok {
		d.setHold(detail)
		d.log.Error("refusing to exit onto a config the respawn would refuse; fix the file (the drain stays converged; revalidates automatically)", "detail", detail)
		return false
	}
	d.setHold("")
	return true
}
