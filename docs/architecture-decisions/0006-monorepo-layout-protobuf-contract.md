# ADR-0006: One protobuf API for the CLI and the app

**Status:** Accepted (2026-06-09)

## Context

The daemon, the CLI, and the app share one thing: the API on the daemon's local socket.

## Decision

`proto/runny/v1` defines the API. Bazel generates the Go and Swift code from it during the build, and we don't commit the generated code.

`runnyctl` and the app reach the daemon only through this API, so a feature added for one is available to the other.

## Rejected alternatives

- **A shared Go package for the CLI, and a separate JSON format for the app.** New features would reach the CLI first, and we'd have to update the JSON format by hand to match.
- **Committed generated code.** It works without Bazel, but needs a check that it matches the `.proto` files.

## Consequences

- The app and daemon can be different versions, so changes to the API must work with older clients and daemons.
- Tools that only understand `go build` can't build packages that import the generated code.
