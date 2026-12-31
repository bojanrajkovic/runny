package main

import (
	"strings"
	"syscall"
	"testing"

	"github.com/bojanrajkovic/runny/internal/socket"
	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

func TestClassifyGatewayDial(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want runnyv1.LocalNetworkGrant
	}{
		{"connected", nil, runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE},
		{"connection refused", syscall.ECONNREFUSED, runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE},
		{"no route to host", syscall.EHOSTUNREACH, runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_DENIED},
		{"network unreachable", syscall.ENETUNREACH, runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_DENIED},
		{"timed out", syscall.ETIMEDOUT, runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, detail := classifyGatewayDial(tc.err)
			if got != tc.want {
				t.Errorf("grant = %v, want %v", got, tc.want)
			}
			if tc.want != runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE && !strings.Contains(detail, tc.err.Error()) {
				t.Errorf("detail = %q, want it to include the dial error %q", detail, tc.err)
			}
		})
	}
}

func TestLocalNetworkCheck(t *testing.T) {
	cases := []struct {
		name   string
		grant  runnyv1.LocalNetworkGrant
		wantOK bool
	}{
		{"reachable passes", runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE, true},
		{"unconfirmed after a timeout passes", runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN, true},
		{"denied fails", runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_DENIED, false},
		{"self-daemonized fails", runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_SELF_DAEMONIZED, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := socket.DoctorCheck{Name: "local-network", OK: tc.wantOK, Detail: "the probe's detail"}
			if got := localNetworkCheck(tc.grant, "the probe's detail"); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// Before the first guest boots, the guest network doesn't exist, so the probe
// can't tell whether macOS allows access.
func TestProbeLocalNetworkUnknownWithoutVmnet(t *testing.T) {
	if vmnetInterfaceUp() {
		t.Skip("this host has a 192.168.64.0/24 interface, so the probe would dial it")
	}
	// The probe looks for the interface only if the process isn't self-daemonized.
	defer func(orig func() launchContext) { launchContextNow = orig }(launchContextNow)
	launchContextNow = func() launchContext { return launchForeground }
	if got, _ := probeLocalNetwork(); got != runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN {
		t.Errorf("grant without vmnet = %v, want UNKNOWN", got)
	}
}

// The sampler must push a fresh snapshot to watchers whenever the grant CHANGES
// (including the first sample), not wait out the 30s heartbeat — else the
// warning could arrive up to ~45s late, after the first guest dial has already
// failed.
func TestLocalNetworkSamplerNotifiesOnlyOnChange(t *testing.T) {
	var count int
	s := &localNetworkSampler{onChange: func() { count++ }}
	unknown := int32(runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN)
	denied := int32(runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_DENIED)
	s.set(unknown) // UNSPECIFIED(0) -> UNKNOWN: change -> notify
	s.set(unknown) // UNKNOWN -> UNKNOWN: no change -> no notify
	s.set(denied)  // UNKNOWN -> DENIED: change -> notify
	if count != 2 {
		t.Errorf("onChange fired %d times, want 2 (only on change)", count)
	}
	if got := s.read(); got != runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_DENIED {
		t.Errorf("read = %v after sets, want DENIED", got)
	}
}

// A fresh sampler reads UNSPECIFIED (the int32 zero) until its first sample
// lands, and read() round-trips whatever the sampler stored — so the status hot
// path never blocks on the probe.
func TestLocalNetworkSamplerReadRoundTrips(t *testing.T) {
	s := &localNetworkSampler{}
	if got := s.read(); got != runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNSPECIFIED {
		t.Errorf("fresh sampler read = %v, want UNSPECIFIED", got)
	}
	s.grant.Store(int32(runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE))
	if got := s.read(); got != runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE {
		t.Errorf("sampler read after store = %v, want REACHABLE", got)
	}
}
