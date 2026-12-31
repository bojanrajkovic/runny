//go:build !darwin && !windows

package socket

import "net"

// peerCredSupported is false here: no platform in this build tag (linux and the
// other unixes runny does not ship a control-plane peer read for) has a
// kernel-authenticated peer-identity read wired up. darwin reads SO_PEERCRED
// and windows impersonates the named-pipe client; everything else records the
// operator identity as unknown.
//
// newOperatorGate returns nil when this is false. A gate here would reject
// every RPC to a system daemon, because readPeer can't identify the caller and
// the gate rejects callers it can't identify (see ADR-0025). Without the gate,
// the socket's mode still limits who can connect.
const peerCredSupported = false

// readPeer has no portable peer read here; the peer identity is always
// unknown, and the conn passes through unchanged. The audit path records
// "unknown" (the same fail-open the darwin cred-read miss takes).
// newOperatorGate returns nil on this platform (see peerCredSupported).
func readPeer(conn net.Conn) (net.Conn, string, bool, bool) {
	return conn, "", false, false
}
