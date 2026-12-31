# ADR-0001: Go for the daemon and CLI

**Status:** Accepted (2026-06-07)

## Context

runny replaced a Swift daemon that hung because its SSH connections had no time limits. The new daemon controls its guests over SSH, and a guest that has just booted can stop responding at any step, so every connection step needs a limit. We considered Go, and a new Swift daemon built on Apple's `swift-nio-ssh` library.

## Decision

`runnyd` and `runnyctl` are Go. `runnyctl` talks to the daemon through a protobuf API ([ADR-0006](0006-protobuf-api.md)).

## Rejected alternatives

- **A Swift daemon on `swift-nio-ssh`.** The library has no time limits for the TCP connection, the SSH banner (the first line that a server sends), or authentication, so we'd have to build each one. A [known bug](https://github.com/apple/swift-nio-ssh/issues/86) can leave a client stuck before the handshake. The old daemon hung in the same way. In Go, two lines set the limits ([ADR-0002](0002-x-crypto-ssh-with-socket-deadlines.md)).

## Consequences

- The macOS daemon calls Virtualization.framework through cgo, Go's bridge to C, so it builds only on a Mac. The Windows daemon also builds on other platforms.
