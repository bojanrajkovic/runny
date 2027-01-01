package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc"

	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

// TestVersionSkew checks each skew case. The daemon publishes a suffixed label
// (0.6.0-beta.<sha>), and a release CLI shares its x.y.z core. versionSkew
// compares only the cores, so a CLI and daemon built from the same commit don't
// trigger a warning.
func TestVersionSkew(t *testing.T) {
	cases := []struct {
		name                       string
		cliVer, daemonVer          string
		wantSkew                   bool
		wantContains, wantExcludes string
	}{
		// The common case: at a beta release the SAME commit ships a CLI stamped
		// 0.6.0 and a daemon reporting 0.6.0-beta.<sha>. Raw-string compare would
		// false-alarm on every CI/dev install; normalized cores match → quiet.
		{"beta pair same commit", "0.6.0", "0.6.0-beta.abc12345", false, "", ""},
		// Fresh connect or a daemon predating the version field: nothing heard yet.
		{"empty daemon version", "0.6.0", "", false, "", ""},
		// An unstamped dev build (version "dev", no core) must not wear a false
		// warning against any real daemon.
		{"unstamped dev CLI", "dev", "0.6.0", false, "", ""},
		// The actionable headless case: the daemon is BEHIND this (newer) runnyctl —
		// name the verb (a brew upgrade landed a newer runnyctl; upgrade the daemon).
		{"daemon behind names upgrade-daemon", "0.6.0", "0.5.0", true, "upgrade-daemon", ""},
		// The other direction: the daemon is AHEAD, so runnyctl is the lagging install
		// — never suggest upgrading the daemon down.
		{"daemon ahead, runnyctl lagging", "0.5.0", "0.6.0", true, "upgrade the lagging install", "upgrade-daemon"},
		// The text names the daemon CORE, not its sha-bearing suffix, so a same-
		// core daemon rebuild yields an identical warning (no churn).
		{"mismatch names core not suffix", "0.6.0", "0.5.0-beta.deadbeef", true, "0.5.0", "deadbeef"},
		{"matched", "0.6.0", "0.6.0", false, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, skewed := versionSkew(tc.cliVer, tc.daemonVer)
			if skewed != tc.wantSkew {
				t.Fatalf("versionSkew(%q,%q) skewed=%v, want %v (warning=%q)",
					tc.cliVer, tc.daemonVer, skewed, tc.wantSkew, w)
			}
			if !skewed && w != "" {
				t.Errorf("no skew must yield an empty warning, got %q", w)
			}
			if tc.wantContains != "" && !strings.Contains(w, tc.wantContains) {
				t.Errorf("warning %q does not contain %q", w, tc.wantContains)
			}
			if tc.wantExcludes != "" && strings.Contains(w, tc.wantExcludes) {
				t.Errorf("warning %q must exclude the volatile suffix %q", w, tc.wantExcludes)
			}
		})
	}
}

// fakeStatusClient stubs GetStatus to drive the warnSkew wiring without a daemon.
type fakeStatusClient struct {
	runnyv1.RunnyServiceClient
	resp *runnyv1.GetStatusResponse
	err  error
}

func (f *fakeStatusClient) GetStatus(_ context.Context, _ *runnyv1.GetStatusRequest, _ ...grpc.CallOption) (*runnyv1.GetStatusResponse, error) {
	return f.resp, f.err
}

func TestWarnSkew(t *testing.T) {
	orig := version
	version = "0.6.0"
	defer func() { version = orig }()

	cases := []struct {
		name         string
		resp         *runnyv1.GetStatusResponse
		err          error
		wantContains string // "" means nothing printed
	}{
		{"version mismatch warns", &runnyv1.GetStatusResponse{Version: "0.5.0"}, nil, "upgrade-daemon"},
		{"matched is silent", &runnyv1.GetStatusResponse{Version: "0.6.0"}, nil, ""},
		// Best-effort: a down/old daemon fails the probe; the command itself
		// surfaces the real error, so the skew check stays silent here.
		{"status error is silent", nil, errors.New("connection refused"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			c := &ctl{client: &fakeStatusClient{resp: tc.resp, err: tc.err}, err: &buf}
			c.warnSkew(context.Background())
			out := buf.String()
			if tc.wantContains == "" {
				if out != "" {
					t.Errorf("expected no warning, got %q", out)
				}
				return
			}
			if !strings.Contains(out, tc.wantContains) {
				t.Errorf("warning %q does not contain %q", out, tc.wantContains)
			}
		})
	}
}
