//go:build !windows

package socket

import (
	"fmt"
	"net"
	"os"
)

// listen creates the daemon's unix socket at path, on every platform except
// Windows. It sets the socket's mode to 0600, so only the socket's owner can
// connect. A system daemon later adds an access list entry that lets the
// operator connect too (see ADR-0020).
//
// Before it binds, listen removes any socket that an earlier run left behind.
// It ignores its second parameter, systemDaemon, because both kinds of daemon
// use mode 0600. On Windows, the pipe's security descriptor depends on it.
func listen(path string, _ bool) (net.Listener, error) {
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("restricting socket perms: %w", err)
	}
	return ln, nil
}
