# ADR-0005: Bazel builds everything

**Status:** Accepted (2026-06-09)

## Context

The repository contains Go code and a protobuf API that the daemon and CLI share.

## Decision

Bazel builds and tests all of it, with `bazel build //...` and `bazel test //...`. Bazel generates the protobuf code during the build, so generated code can't get out of date in the repository. It also signs the macOS binaries.

## Rejected alternatives

- **`just` (a command runner) and `buf` (a protobuf tool).** They're easier to set up, but we'd have to commit generated code and check that it's current.

## Consequences

- We have to keep up with new versions of the Go and protobuf build rules.
- If a Go package doesn't need macOS, make sure that it also builds on Linux and Windows, so CI can test it there.
- Changing a dependency takes several steps in a fixed order. `CONTRIBUTING.md` § "Dependency workflow" lists them.
