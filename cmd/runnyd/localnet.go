package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bojanrajkovic/runny/internal/socket"
	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

// vmnetGateway is the default gateway of Apple's NAT/vmnet guest subnet.
const vmnetGateway = "192.168.64.1"

var vmnetSubnet = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("192.168.64.0/24")
	return n
}()

func vmnetInterfaceUp() bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && vmnetSubnet.Contains(ipn.IP) {
			return true
		}
	}
	return false
}

// probeLocalNetwork finds out whether this process has the macOS Local Network
// permission, which it needs to reach the guest network. The local-network doctor
// check shows the detail, and the published status includes only the grant. Only
// macOS has this permission, so callers check runtime.GOOS first.
//
// macOS has no API that reports a process's own permission, so the probe dials the
// gateway of the guest network. That network's interface exists only after a guest
// boots. Until then, the grant is UNKNOWN.
//
// macOS always denies access to a self-daemonized process, so the probe reports
// SELF_DAEMONIZED without dialing. A dial would report DENIED, and runnyctl would
// then tell the operator to grant the permission, which doesn't help. The operator
// has to start runnyd through launchd or in the foreground.
func probeLocalNetwork() (grant runnyv1.LocalNetworkGrant, detail string) {
	if launchContextNow() == launchOrphaned {
		return runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_SELF_DAEMONIZED, orphanedDenyDetail
	}
	if !vmnetInterfaceUp() {
		return runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN,
			"unconfirmed: the guest network doesn't exist until a guest boots. Run this check again while a guest is running"
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(vmnetGateway, "1"), 2*time.Second)
	if conn != nil {
		_ = conn.Close()
	}
	return classifyGatewayDial(err)
}

// classifyGatewayDial turns the result of dialing the guest network's gateway into
// a grant and a detail. A refused connection means that the gateway answered, so
// the network is reachable. When macOS denies access, the dial fails with a routing
// error. After a timeout, the grant is UNKNOWN, because the gateway can be slow to
// answer while a guest boots.
func classifyGatewayDial(err error) (grant runnyv1.LocalNetworkGrant, detail string) {
	switch {
	case err == nil, errors.Is(err, syscall.ECONNREFUSED):
		return runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE, "guest network reachable"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_DENIED, fmt.Sprintf(
			"runnyd can't reach the guest network (%v). If your shell can reach %s, runnyd doesn't have the Local Network permission. See docs/deploy.md",
			err, vmnetGateway)
	default:
		return runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN, fmt.Sprintf(
			"unconfirmed: the guest network's gateway didn't answer (%v). Run this check again", err)
	}
}

// localNetworkCheck builds the local-network doctor check from the result of
// probeLocalNetwork. UNKNOWN passes, because otherwise the check would fail on every
// daemon that hasn't booted a guest yet.
func localNetworkCheck(grant runnyv1.LocalNetworkGrant, detail string) socket.DoctorCheck {
	ok := grant == runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_REACHABLE ||
		grant == runnyv1.LocalNetworkGrant_LOCAL_NETWORK_GRANT_UNKNOWN
	return socket.DoctorCheck{Name: "local-network", OK: ok, Detail: detail}
}

// localNetworkSampleInterval bounds how stale the published grant can be. Coarse
// on purpose: a TCC grant is a slow-changing fact, and the sampler's probe dial
// (up to 2s when a vmnet interface is up) must stay well off the status hot path.
const localNetworkSampleInterval = 15 * time.Second

// localNetworkSampler classifies the Local Network grant on a timer and caches
// the verdict, so the status snapshot reads a cached value rather than blocking
// every WatchStatus tick on a probe dial. The grant changes only when the user
// grants/revokes the TCC permission or a vmnet interface appears (first guest
// boot), so sampling every localNetworkSampleInterval is often enough.
type localNetworkSampler struct {
	grant atomic.Int32 // a runnyv1.LocalNetworkGrant, int32 for atomic access
	// onChange, if set, fires whenever a sample CHANGES the cached value (including
	// the first sample off the zero value). Wired to the server's watch fan-out so
	// a grant change reaches status watchers at once instead of waiting out the 30s
	// heartbeat — the warning must land before the first guest dial fails.
	onChange func()
}

// read returns the most recently sampled grant. UNSPECIFIED until the first
// sample lands (the int32 zero value), and runnyctl then omits the local network
// line.
func (s *localNetworkSampler) read() runnyv1.LocalNetworkGrant {
	return runnyv1.LocalNetworkGrant(s.grant.Load())
}

// set stores a sampled value and notifies watchers only when it actually changed,
// so a steady grant doesn't send repeated updates.
func (s *localNetworkSampler) set(v int32) {
	if s.grant.Swap(v) != v && s.onChange != nil {
		s.onChange()
	}
}

// run takes one sample immediately, then one on every tick until ctx ends. A
// sample takes at most 2 seconds, because probeLocalNetwork limits its dial.
func (s *localNetworkSampler) run(ctx context.Context) {
	sample := func() {
		grant, _ := probeLocalNetwork()
		s.set(int32(grant))
	}
	sample()
	t := time.NewTicker(localNetworkSampleInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sample()
		}
	}
}
