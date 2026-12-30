# ADR-0005: Bazel builds everything

**Status:** Accepted (2026-06-09)

## Context

The repository contains Go, Swift, and a protobuf API that both languages use.

## Decision

Bazel builds and tests all of it, with `bazel build //...` and `bazel test //...`. Bazel generates the protobuf code during the build, so generated code can't get out of date in the repository. It also signs the macOS binaries and packages the app.

## Rejected alternatives

- **`just` (a command runner), `buf` (a protobuf tool), and Tuist (an Xcode project generator).** They're easier to set up, and editors support Swift better with them. But the Go and Swift builds would be separate, and we'd have to commit generated code and check that it's current. We'd need Tuist only to create an Xcode project that we don't want ([ADR-0007](0007-no-xcodeproj.md)).

## Consequences

- We have to keep up with new versions of the Go, Swift, and Apple build rules.
- Swift targets build only on macOS. If a Go package doesn't need macOS, make sure that it also builds on Linux and Windows, so CI can test it there.
- Changing a dependency takes several steps in a fixed order. `CONTRIBUTING.md` § "Dependency workflow" lists them.
