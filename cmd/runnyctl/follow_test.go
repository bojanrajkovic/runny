package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"

	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

const (
	wantSHA  = "4a5b6c7d8e9f00112233445566778899aabbccddeeff00112233445566778899"
	otherSHA = "ffffffffffff00112233445566778899aabbccddeeff00112233445566778899"
)

var (
	accepted = &runnyv1.ReloadResponse{Accepted: true, StartedDrain: true, ConfigSha256: wantSHA, AcceptingBootId: "A"}

	oldDaemon     = pollResult{st: &runnyv1.GetStatusResponse{BootId: "A"}}
	heldDaemon    = pollResult{st: &runnyv1.GetStatusResponse{BootId: "A", ExitHeld: true}}
	newDaemon     = pollResult{st: &runnyv1.GetStatusResponse{BootId: "B", ConfigSha256: wantSHA}}
	changedConfig = pollResult{st: &runnyv1.GetStatusResponse{BootId: "B", ConfigSha256: otherSHA}}
	noAnswer      = pollResult{err: errors.New("connection refused")}
)

type pollResult struct {
	st  *runnyv1.GetStatusResponse
	err error
}

// fakeReloadClient is a client whose Reload method returns the reload field. Its
// GetStatus method returns the entries of polls in order, and then repeats the
// last one.
type fakeReloadClient struct {
	runnyv1.RunnyServiceClient
	reload *runnyv1.ReloadResponse
	polls  []pollResult
	calls  int
}

func (f *fakeReloadClient) Reload(context.Context, *runnyv1.ReloadRequest, ...grpc.CallOption) (*runnyv1.ReloadResponse, error) {
	return f.reload, nil
}

func (f *fakeReloadClient) GetStatus(context.Context, *runnyv1.GetStatusRequest, ...grpc.CallOption) (*runnyv1.GetStatusResponse, error) {
	r := f.polls[min(f.calls, len(f.polls)-1)]
	f.calls++
	return r.st, r.err
}

func TestRespawnVerdict(t *testing.T) {
	for _, tc := range []struct {
		name             string
		st               *runnyv1.GetStatusResponse
		wantMsg, wantErr string
	}{
		{"same config", newDaemon.st, "reloaded: respawned on config 4a5b6c7d8e9f", ""},
		{"different config", changedConfig.st, "", "NOT the config you reloaded"},
		{
			"same config, draining again",
			&runnyv1.GetStatusResponse{ConfigSha256: wantSHA, Draining: "wedged guest"},
			"already draining again: wedged guest", "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := respawnVerdict(tc.st, wantSHA)
			checkResult(t, msg, err, tc.wantMsg, tc.wantErr)
		})
	}
}

// checkResult fails unless msg contains wantMsg and err contains wantErr. If
// wantMsg is empty, msg must be empty. If wantErr is empty, err must be nil.
func checkResult(t *testing.T, msg string, err error, wantMsg, wantErr string) {
	t.Helper()
	if (msg == "") != (wantMsg == "") || !strings.Contains(msg, wantMsg) {
		t.Errorf("message = %q, want it to contain %q", msg, wantMsg)
	}
	if (err == nil) != (wantErr == "") || (err != nil && !strings.Contains(err.Error(), wantErr)) {
		t.Errorf("error = %v, want it to contain %q", err, wantErr)
	}
}

func TestAwaitRestart(t *testing.T) {
	const silentLine, heldLine = "stopped answering", "config file is no longer valid"
	for _, tc := range []struct {
		name             string
		polls            []pollResult
		wantMsg, wantErr string
		wantElapsed      time.Duration
		wantLines        []string // each printed once
		absentLines      []string
	}{
		{
			name:        "the new daemon loaded the accepted config",
			polls:       []pollResult{oldDaemon, noAnswer, noAnswer, newDaemon},
			wantMsg:     "reloaded: respawned on config",
			wantElapsed: 3 * time.Second,
			wantLines:   []string{"accepted the reload", silentLine},
			absentLines: []string{heldLine},
		},
		{
			name:        "the new daemon loaded a different config",
			polls:       []pollResult{oldDaemon, changedConfig},
			wantErr:     "NOT the config you reloaded",
			wantElapsed: time.Second,
			absentLines: []string{silentLine},
		},
		{
			name:        "no daemon answers before the respawn timeout",
			polls:       []pollResult{oldDaemon, noAnswer},
			wantErr:     "no daemon answered for 3s",
			wantElapsed: 4 * time.Second,
			wantLines:   []string{silentLine},
		},
		{
			name:        "an answer from the old daemon restarts the respawn timeout",
			polls:       []pollResult{noAnswer, noAnswer, noAnswer, oldDaemon, noAnswer, noAnswer, noAnswer, newDaemon},
			wantMsg:     "reloaded: respawned on config",
			wantElapsed: 7 * time.Second,
			wantLines:   []string{silentLine},
		},
		{
			name:        "the old daemon waits for a config fix",
			polls:       []pollResult{heldDaemon, heldDaemon, heldDaemon, newDaemon},
			wantMsg:     "reloaded: respawned on config",
			wantElapsed: 3 * time.Second,
			wantLines:   []string{heldLine},
			absentLines: []string{silentLine},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var stderr bytes.Buffer
				c := &ctl{client: &fakeReloadClient{polls: tc.polls}, out: io.Discard, err: &stderr}
				start := time.Now()
				_, msg, err := c.awaitRestart(t.Context(), accepted, 3*time.Second)
				checkResult(t, msg, err, tc.wantMsg, tc.wantErr)
				if got := time.Since(start); got != tc.wantElapsed {
					t.Errorf("waited %s, want %s", got, tc.wantElapsed)
				}
				for _, line := range tc.wantLines {
					if n := strings.Count(stderr.String(), line); n != 1 {
						t.Errorf("printed %q %d times, want once:\n%s", line, n, stderr.String())
					}
				}
				for _, line := range tc.absentLines {
					if strings.Contains(stderr.String(), line) {
						t.Errorf("printed %q, want it absent:\n%s", line, stderr.String())
					}
				}
			})
		})
	}
}

func TestReloadWaitStopsEarly(t *testing.T) {
	const note = "the reload continues on the daemon"
	t.Run("Ctrl-C returns no error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var stderr bytes.Buffer
		c := &ctl{client: &fakeReloadClient{reload: accepted, polls: []pollResult{oldDaemon}}, out: io.Discard, err: &stderr}
		time.AfterFunc(20*time.Millisecond, cancel)
		if err := c.reloadWait(ctx, "test", c.plainReload, waitOpts{respawnTimeout: time.Minute}); err != nil {
			t.Errorf("error = %v, want nil", err)
		}
		if !strings.Contains(stderr.String(), note) {
			t.Errorf("stderr doesn't say that the reload continues:\n%s", stderr.String())
		}
	})
	t.Run("the overall timeout returns an error", func(t *testing.T) {
		c := &ctl{client: &fakeReloadClient{reload: accepted, polls: []pollResult{oldDaemon}}, out: io.Discard, err: io.Discard}
		err := c.reloadWait(t.Context(), "test", c.plainReload, waitOpts{respawnTimeout: time.Minute, overallTimeout: 20 * time.Millisecond})
		if err == nil || !strings.Contains(err.Error(), note) {
			t.Errorf("error = %v, want it to say that the reload continues", err)
		}
	})
}

func TestReloadWaitRefusedNeverPolls(t *testing.T) {
	fc := &fakeReloadClient{reload: &runnyv1.ReloadResponse{}, polls: []pollResult{newDaemon}}
	c := &ctl{client: fc, out: io.Discard, err: io.Discard}
	err := c.reloadWait(t.Context(), "test", c.plainReload, waitOpts{respawnTimeout: time.Minute})
	if err == nil || !strings.Contains(err.Error(), "reload refused") {
		t.Errorf("error = %v, want a refusal", err)
	}
	if fc.calls != 0 {
		t.Errorf("polled %d times after a refused reload, want 0", fc.calls)
	}
}

func TestReloadWaitJSONPrintsOneDocument(t *testing.T) {
	for _, tc := range []struct {
		name        string
		poll        pollResult
		wantErr     bool
		wantRespawn bool
	}{
		{"new daemon", newDaemon, false, true},
		{"new daemon with a different config", changedConfig, true, true},
		{"no answer", noAnswer, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			c := &ctl{client: &fakeReloadClient{reload: accepted, polls: []pollResult{tc.poll}}, json: true, out: &stdout, err: io.Discard}
			err := c.reloadWait(t.Context(), "test", c.plainReload, waitOpts{})
			if (err != nil) != tc.wantErr {
				t.Errorf("error = %v, want an error: %v", err, tc.wantErr)
			}
			// Unmarshal rejects a second document.
			var doc struct{ Accepted, Respawn json.RawMessage }
			if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
				t.Fatalf("stdout isn't one JSON document: %v\n%s", err, stdout.String())
			}
			if doc.Accepted == nil || (doc.Respawn != nil) != tc.wantRespawn {
				t.Errorf("accepted = %s, respawn = %s, want a respawn: %v", doc.Accepted, doc.Respawn, tc.wantRespawn)
			}
		})
	}
}
