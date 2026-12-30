# ADR-0016: A menu bar app with a full window

**Status:** Accepted (2026-06-12)

## Context

The app is a client of the daemon's API, like `runnyctl` ([ADR-0006](0006-monorepo-layout-protobuf-contract.md)). We had to decide what it shows, how it connects, and how people install it.

## Decision

**It has a menu bar popover and a main window.** The popover shows the daemon's connection and each slot's state. The window adds the details: why a slot is failing, since when, and what its last cycles did. The app appears in the Dock only while the window is open.

**It uses version 1 of `grpc-swift`, the gRPC library for Swift.** `rules_swift` includes that version and generates code for it. Version 2 has no Bazel support, so using it would mean building that support ourselves. We'll move when `rules_swift` does.

**It keeps a status stream open instead of polling.** The daemon sends each change as it happens. If the stream stops, the app can show that the daemon isn't answering. [How the Runny app works](../architecture/runny-app.md#connection-states) covers the states.

**The app confirms each command.** The daemon replies as soon as it accepts a command, before the slot acts on it. The app reports success only when a later status shows the result.

**It requires macOS 15,** because we don't test older versions.

**It doesn't use the App Sandbox.** The app has to open the daemon's socket, which is outside any sandbox. The exceptions that would allow that would remove most of the sandbox's protection.

**It ships as a disk image.** People drag the app to `/Applications`, which gives it a fixed path. Apple notarizes the app and the image, and the release attaches ("staples") Apple's approval to each. macOS can then check them offline at first launch.

## Rejected alternatives

- **A menu bar popover only.** It has no room to explain a problem.
- **Polling for status.** It's simpler, but shows changes late. Between polls, the app would show old data as if it were current.
- **A zip file.** People would run the app from `~/Downloads`, where macOS may run it from a temporary path.
