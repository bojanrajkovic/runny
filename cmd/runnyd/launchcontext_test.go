package main

import (
	"bytes"
	"testing"

	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

// classifyLaunchContext is the load-bearing discrimination behind the
// never-self-daemonize invariant. A spike confirmed launchd sets
// XPC_SERVICE_NAME to the job label for anything it starts, while every other
// process sees the sentinel "0" — so the label, not ppid==1, separates a
// launchd job from a self-daemonized orphan (both have ppid 1).
func TestClassifyLaunchContext(t *testing.T) {
	cases := []struct {
		name string
		ppid int
		xpc  string
		want launchContext
	}{
		{"launchd job: label, ppid 1", 1, "com.coderinserepeat.runnyd", launchLaunchd},
		{"launchd job: label even if parent isn't pid 1", 4321, "com.coderinserepeat.runnyd", launchLaunchd},
		{"orphaned: sentinel 0, ppid 1", 1, "0", launchOrphaned},
		{"orphaned: env unset, ppid 1", 1, "", launchOrphaned},
		{"foreground: sentinel 0, real parent", 40200, "0", launchForeground},
		{"foreground: env unset, real parent", 40200, "", launchForeground},
	}
	for _, tc := range cases {
		if got := classifyLaunchContext(tc.ppid, tc.xpc); got != tc.want {
			t.Errorf("%s: classifyLaunchContext(%d, %q) = %v, want %v",
				tc.name, tc.ppid, tc.xpc, got, tc.want)
		}
	}
}

// The probe reports SELF_DAEMONIZED before any guest boots, and the detail names
// the cause. If it reported DENIED, runnyctl would tell the operator to grant Local
// Network access, which doesn't help a self-daemonized runnyd.
func TestProbeLocalNetworkSelfDaemonizedWhenOrphaned(t *testing.T) {
	defer func(orig func() launchContext) { launchContextNow = orig }(launchContextNow)
	launchContextNow = func() launchContext { return launchOrphaned }
	got, detail := probeLocalNetwork()
	if got != runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_SELF_DAEMONIZED {
		t.Errorf("grant = %v, want SELF_DAEMONIZED", got)
	}
	if detail != orphanedDenyDetail {
		t.Errorf("detail = %q, want %q", detail, orphanedDenyDetail)
	}
}

// A foreground runnyd tees its structured log to the console so a dev running it
// over SSH sees output live; a launchd-started or orphaned runnyd writes to the
// file only (launchd captures its own stdout/stderr; an orphan has no terminal).
func TestLogSinkForTeesOnlyForeground(t *testing.T) {
	write := func(lc launchContext) (file, console *bytes.Buffer) {
		file, console = &bytes.Buffer{}, &bytes.Buffer{}
		if _, err := logSinkFor(lc, file, console).Write([]byte("line\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
		return file, console
	}
	if file, console := write(launchForeground); file.Len() == 0 || console.Len() == 0 {
		t.Errorf("foreground must tee to both: file=%d console=%d", file.Len(), console.Len())
	}
	if file, console := write(launchLaunchd); file.Len() == 0 || console.Len() != 0 {
		t.Errorf("launchd must write file only: file=%d console=%d", file.Len(), console.Len())
	}
	if _, console := write(launchOrphaned); console.Len() != 0 {
		t.Errorf("orphaned must not tee to console: console=%d", console.Len())
	}
}
