package main

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bojanrajkovic/runny/internal/statemachine"
)

// stubSlot is a drainSlot whose status the test controls. drop makes the
// first N Command calls return false (a full command buffer).
type stubSlot struct {
	mu   sync.Mutex
	st   statemachine.Status
	drop int
	cmds []statemachine.Command
}

func (s *stubSlot) Command(c statemachine.Command) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drop > 0 {
		s.drop--
		return false
	}
	s.cmds = append(s.cmds, c)
	return true
}

func (s *stubSlot) SetPaused(p bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Paused = p
}

func (s *stubSlot) Status() statemachine.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *stubSlot) setStatus(st statemachine.Status) {
	s.mu.Lock()
	s.st = st
	s.mu.Unlock()
}

func (s *stubSlot) commands() []statemachine.Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]statemachine.Command{}, s.cmds...)
}

var (
	stableSt    = statemachine.Status{Paused: true, State: statemachine.StateBackoff}
	listeningSt = statemachine.Status{State: statemachine.StateListening}
	jobSt       = statemachine.Status{State: statemachine.StateJob}
	wedgedSt    = statemachine.Status{Wedged: true, State: statemachine.StateTeardown}
)

const (
	reloadReason = "config reload (rpc): test"
	wedgeReason  = "wedged guest: a VM survived force-stop (see the slot's cycle record)"
)

// newTestDrainer returns a drainer over stubs, a counter of calls to stop, and a
// channel that closes on the first call.
//
// A test that starts a drain must run in a synctest bubble. There, synctest.Wait
// returns once the drain goroutine is waiting, and the fake clock moves only when
// the test itself waits. If a drain is still running when the test ends, canceling
// the test's context stops it.
func newTestDrainer(t *testing.T, slots ...*stubSlot) (*drainer, *atomic.Int32, chan struct{}) {
	t.Helper()
	ds := make([]drainSlot, len(slots))
	for i, s := range slots {
		ds[i] = s
	}
	var stops atomic.Int32
	stopped := make(chan struct{})
	d := &drainer{
		slots: ds,
		log:   slog.New(slog.DiscardHandler),
		ctx:   t.Context(),
		stop: func() {
			if stops.Add(1) == 1 {
				close(stopped)
			}
		},
		wake: make(chan struct{}, 1),
	}
	return d, &stops, stopped
}

// assertStops lets the drain goroutine finish its current pass, then checks how
// many times the drainer has called stop.
func assertStops(t *testing.T, stops *atomic.Int32, want int32) {
	t.Helper()
	synctest.Wait()
	if n := stops.Load(); n != want {
		t.Fatalf("the drainer called stop %d time(s), want %d", n, want)
	}
}

func assertOneRecycle(t *testing.T, s *stubSlot) {
	t.Helper()
	cmds := s.commands()
	if len(cmds) != 1 || cmds[0].Kind != statemachine.CmdRecycle {
		t.Fatalf("the slot received %v, want one recycle", cmds)
	}
	if want := "draining for " + reloadReason; cmds[0].Reason != want {
		t.Errorf("recycle reason = %q, want %q", cmds[0].Reason, want)
	}
}

func TestDrainerSettlesEverySlotAndStopsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := &stubSlot{st: listeningSt}, &stubSlot{st: listeningSt}
		d, stops, _ := newTestDrainer(t, a, b)
		if !d.Start(reloadReason) {
			t.Fatal("Start returned false with no drain active")
		}
		assertStops(t, stops, 0)
		for _, s := range []*stubSlot{a, b} {
			if !s.Status().Paused {
				t.Error("the drain didn't pause a slot")
			}
			assertOneRecycle(t, s)
		}

		a.setStatus(stableSt)
		d.observe(stableSt)
		assertStops(t, stops, 0)
		b.setStatus(stableSt)
		d.observe(stableSt)
		assertStops(t, stops, 1)
		if !d.Exited() {
			t.Error("Exited() = false after the drainer called stop")
		}

		// Status changes still arrive while the daemon shuts down.
		d.observe(stableSt)
		assertStops(t, stops, 1)
	})
}

func TestDrainerWaitsForJobSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		busy, idle := &stubSlot{st: jobSt}, &stubSlot{st: stableSt}
		d, stops, _ := newTestDrainer(t, busy, idle)
		d.Start(reloadReason)
		assertStops(t, stops, 0)
		if !busy.Status().Paused {
			t.Error("the drain didn't pause the busy slot")
		}
		assertOneRecycle(t, busy)

		busy.setStatus(stableSt)
		d.observe(stableSt)
		assertStops(t, stops, 1)
	})
}

// The drainer listens to the slots that it pauses, so pausing one calls observe
// on the drain's own goroutine. The drain must still pause every slot.
func TestDrainerPausesSlotsItListensTo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, stops, _ := newTestDrainer(t)
		for _, st := range []statemachine.State{statemachine.StateBackoff, statemachine.StateListening, statemachine.StateJob} {
			s := statemachine.NewSlotForTest(string(st), statemachine.Status{State: st})
			s.OnChange(d.observe)
			d.slots = append(d.slots, s)
		}
		d.Start(reloadReason)
		assertStops(t, stops, 0)
		for _, s := range d.slots {
			if st := s.Status(); !st.Paused {
				t.Errorf("the slot in %s isn't paused", st.State)
			}
		}
	})
}

// A slot drops a recycle when its command queue is full.
func TestDrainerResendsDroppedRecycle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		resend func(*drainer)
	}{
		{"on the next status change", func(d *drainer) { d.observe(jobSt) }},
		{"on the retry interval", func(d *drainer) { <-time.After(d.retryEvery) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				full := &stubSlot{st: jobSt, drop: 1}
				d, stops, _ := newTestDrainer(t, full)
				d.retryEvery = time.Second
				d.Start(reloadReason)
				assertStops(t, stops, 0)
				if got := full.commands(); len(got) != 0 {
					t.Fatalf("the slot received %v, want no commands because it drops the first recycle", got)
				}

				tc.resend(d)
				assertStops(t, stops, 0)
				assertOneRecycle(t, full)
			})
		})
	}
}

func TestDrainerStartFirstReasonWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _, _ := newTestDrainer(t, &stubSlot{st: jobSt})
		if !d.Start(wedgeReason) {
			t.Fatal("Start returned false with no drain active")
		}
		if d.Start(reloadReason) {
			t.Error("a second Start returned true during a drain")
		}
		if got := d.Reason(); got != wedgeReason {
			t.Errorf("Reason() = %q, want the first reason", got)
		}
	})
}

func TestDrainerWedgedStatusStartsDrainAndCountsAsSettled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wedged, idle := &stubSlot{st: wedgedSt}, &stubSlot{st: stableSt}
		d, stops, _ := newTestDrainer(t, wedged, idle)
		d.observe(wedgedSt)
		if got := d.Reason(); got != wedgeReason {
			t.Errorf("Reason() = %q, want %q", got, wedgeReason)
		}
		assertStops(t, stops, 1)
		if cmds := wedged.commands(); len(cmds) != 0 {
			t.Errorf("the wedged slot received %v, want no commands", cmds)
		}
	})
}

func TestDrainerObserveDoesNothingWithoutDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &stubSlot{st: listeningSt}
		d, stops, _ := newTestDrainer(t, s)
		d.observe(listeningSt)
		assertStops(t, stops, 0)
		if cmds := s.commands(); len(cmds) != 0 || s.Status().Paused {
			t.Errorf("the slot received %v, paused = %v, want no change", cmds, s.Status().Paused)
		}
		if got := d.Reason(); got != "" {
			t.Errorf("Reason() = %q, want empty", got)
		}
	})
}

// While the exit check rejects the config, the daemon stays up and the status
// says why. Once the file is fixed, the daemon exits.
func TestDrainerFailedExitCheckHoldsExit(t *testing.T) {
	for _, tc := range []struct {
		name string
		// release makes the drainer run the check again.
		release func(d *drainer, stopped chan struct{})
	}{
		{"until the retry interval", func(_ *drainer, stopped chan struct{}) { <-stopped }},
		{"until a reload calls recheck", func(d *drainer, _ chan struct{}) { d.recheck() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var fixed atomic.Bool
				d, stops, stopped := newTestDrainer(t, &stubSlot{st: stableSt})
				d.retryEvery = time.Second
				d.exitCheck = func() (bool, string) {
					if fixed.Load() {
						return true, ""
					}
					return false, "config.yaml no longer parses"
				}
				d.Start(reloadReason)
				assertStops(t, stops, 0)
				st := d.State()
				if want := reloadReason + " — exit held: config.yaml no longer parses"; !st.ExitHeld || st.Reason != want {
					t.Errorf("State() = %+v, want ExitHeld and reason %q", st, want)
				}

				fixed.Store(true)
				tc.release(d, stopped)
				assertStops(t, stops, 1)
				if st := d.State(); st.ExitHeld || st.Reason != reloadReason {
					t.Errorf("State() = %+v after the exit, want ExitHeld = false and reason %q", st, reloadReason)
				}
			})
		})
	}
}

// Someone can resume a slot while the exit check reads the config file. The
// slot then starts a new cycle, and the daemon must wait for that cycle to end.
func TestDrainerResumeDuringExitCheckDelaysExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slot := &stubSlot{st: stableSt}
		d, stops, _ := newTestDrainer(t, slot)
		var resumed atomic.Bool
		d.exitCheck = func() (bool, string) {
			if resumed.CompareAndSwap(false, true) {
				slot.setStatus(listeningSt)
				d.observe(listeningSt)
			}
			return true, ""
		}
		d.Start(reloadReason)
		assertStops(t, stops, 0)
		if !slot.Status().Paused {
			t.Error("the drain didn't pause the resumed slot")
		}
		assertOneRecycle(t, slot)

		slot.setStatus(stableSt)
		d.observe(stableSt)
		assertStops(t, stops, 1)
	})
}
