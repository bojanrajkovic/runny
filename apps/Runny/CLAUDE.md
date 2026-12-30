# apps/Runny

The SwiftUI menu bar app and main window. It talks to `runnyd` over the `runny.v1` socket. [`runny-app.md`](../../docs/architecture/runny-app.md) describes how it works. Read [`Sources/Lifecycle/CLAUDE.md`](Sources/Lifecycle/CLAUDE.md) before you change how the app installs or starts the daemon.

- **Use grpc-swift version 1.** The generated clients come from the `GRPC` module. Most current examples use version 2 (`GRPCCore`), which this build doesn't include.
- **Change these values in Swift and Go together.** Swift can't import the Go constants, so each value is defined twice:
  - `RunnyHome.systemHomeDir` and `home.SystemHomeDir`. If they differ, the app looks for the daemon in the wrong folder and reports that it's unreachable.
  - `DaemonStore.expectedProtocolVersion` and `versioncore.WireProtocolVersion`. If they differ, the app doesn't warn about an outdated daemon, or it warns about a current one.
- **Sort slot states by `cycleOrder` in `SlotStateDisplay.swift`.** The protobuf numbers are in a different order, because new states are added at the end.
- **When the app and daemon versions differ, show a warning and leave every control enabled.** Views read `visibleSkew` or `shownSkew`, which are empty while the app is disconnected. A view that reads `skew` directly can show a warning about a daemon that has since restarted.
- **Sign the bundled `runnyd` and `runnyctl` before the app.** `codesign_app` does this. Signing only the app leaves both programs unsigned, and macOS then blocks the app on other Macs.
- **Follow [these SwiftUI rules](https://gist.github.com/tqbf/0d228f1e79e00a39a6973066be3f62c3).** The ones that matter most here:
  - Put `TimelineView` only around the text that changes.
  - Don't add insert or remove transitions to views that AppKit hosts.
  - Make each `DateFormatter` static.
