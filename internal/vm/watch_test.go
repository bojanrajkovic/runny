package vm

import (
	"sync/atomic"
	"testing"
	"time"
)

// fakeVMState fakes a hypervisor's machine state. notify is the fake
// subscription channel, and current returns the stored state.
type fakeVMState struct {
	state  atomic.Value // string
	notify chan string
}

func newFakeVMState(initial string) *fakeVMState {
	f := &fakeVMState{notify: make(chan string, 1)}
	f.state.Store(initial)
	return f
}

func (f *fakeVMState) current() string { return f.state.Load().(string) }

// send never blocks. Like vz v4, it drops s when the channel is full.
func (f *fakeVMState) send(s string) {
	select {
	case f.notify <- s:
	default:
	}
}

func isStopped(s string) bool { return s == "stopped" }

func startAwait(notify <-chan string, current func() string) <-chan struct{} {
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		awaitTerminal(notify, current, isStopped)
	}()
	return returned
}

func requireReturns(t *testing.T, returned <-chan struct{}) {
	t.Helper()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("awaitTerminal did not return after the state became terminal")
	}
}

func TestAwaitTerminalReturnsWhenAlreadyTerminal(t *testing.T) {
	// The guest stopped before the subscription existed, so notify stays
	// empty. Only the first call to current can see the stop.
	f := newFakeVMState("stopped")

	requireReturns(t, startAwait(f.notify, f.current))
}

func TestAwaitTerminalRereadsStateAfterAStaleNotification(t *testing.T) {
	// When the guest stops, a stale "running" notification already fills the
	// channel, so send drops "stopped". awaitTerminal finds the stop only
	// because it calls current again after the stale wake-up.
	f := newFakeVMState("running")
	f.send("running")
	reads := 0
	current := func() string {
		reads++
		if reads == 1 {
			f.state.Store("stopped")
			f.send("stopped")
			return "running"
		}
		return f.current()
	}

	requireReturns(t, startAwait(f.notify, current))
}

func TestAwaitTerminalKeepsWaitingWhileNotTerminal(t *testing.T) {
	f := newFakeVMState("starting")
	returned := startAwait(f.notify, f.current)

	f.state.Store("running")
	f.send("running")
	select {
	case <-returned:
		t.Fatal("awaitTerminal returned while the state was not terminal")
	case <-time.After(50 * time.Millisecond):
	}

	f.state.Store("stopped")
	f.send("stopped")
	requireReturns(t, returned)
}
