# ADR-0002: SSH through `x/crypto/ssh`, with a deadline on the socket

**Status:** Accepted (2026-06-07)

## Context

A guest that's still booting can accept a TCP connection and never send its SSH banner, the first line that a server sends. The daemon that runny replaced ran `ssh` through `sshpass` without a timeout, so one stuck connection froze the whole daemon.

## Decision

runnyd connects with `golang.org/x/crypto/ssh` in its own process. It sets a deadline on the socket before the SSH handshake:

```go
conn, err := net.DialTimeout("tcp", addr, timeout) // limits the TCP connection
if err != nil {
	return nil, err
}
// Limits the banner, handshake, and authentication.
if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
	conn.Close()
	return nil, err
}
```

runnyd clears the deadline after the handshake.

`ssh.ClientConfig.Timeout` covers only the TCP connection, so plain `ssh.Dial` can still hang forever. Create SSH clients only through `internal/sshx`, which sets the deadline.

## Rejected alternatives

- **Running `ssh` or `sshpass`.** `ConnectTimeout` covers the TCP connection, the banner, and the key exchange, but not authentication. Child processes can also leak, and runnyd would have to parse their output.
- **`swift-nio-ssh`.** See [ADR-0001](0001-go-daemon-swift-app-only.md).
