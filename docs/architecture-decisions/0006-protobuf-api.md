# ADR-0006: A protobuf API between the daemon and its clients

**Status:** Accepted (2026-06-09)

## Context

The daemon and `runnyctl` are separate programs. They communicate through an API on the daemon's local socket.

## Decision

`proto/runny/v1` defines the API. Bazel generates the Go code from it during the build, and we don't commit the generated code.

`runnyctl` reaches the daemon only through this API, so any other client can do everything that `runnyctl` does.

## Rejected alternatives

- **Committed generated code.** It works without Bazel, but needs a check that it matches the `.proto` files.

## Consequences

- `runnyctl` and the daemon can be different versions, so changes to the API must work with older clients and daemons.
- Tools that only understand `go build` can't build packages that import the generated code.
