# apps/Runny/Sources/Lifecycle

Installs, starts, and removes the user's own `runnyd`, using Apple's `SMAppService`. [ADR-0018](../../../../docs/architecture-decisions/0018-bundled-app-distribution.md) and [ADR-0019](../../../../docs/architecture-decisions/0019-daemon-ownership-detection.md) explain the design. The pure functions that make decisions are in `LaunchAgentStatus.swift` and `DaemonOwnership.swift`. `AgentController` starts the `SMAppService` and `launchctl` calls.

- **A successful `SMAppService` call means that macOS accepted the request.** Read `service.status` to learn whether the daemon is installed. Only a later connection proves that it's running.
- **Start the daemon only through `AgentController.attemptSpawn`.** It checks who owns the daemon first. A view that calls `SMAppService` or `launchctl` directly can install a second daemon beside the system one.
- **The app's daemon and the system daemon have the same launchd label.** Matching the label doesn't tell you which one you found. To identify the app's daemon, read its `SMAppService` status. To identify the system daemon, use `LaunchdProbe`.
- **Compare the installed daemon's path with `/Applications/Runny.app`, not with `Bundle.main.bundlePath`.** When someone opens the app from Downloads, `bundlePath` can be a temporary path that macOS created.
- **Test `launchctl` parsing with output from a real installed app.** `launchctl` prints `program identifier = …` for the app's own daemon, and `program = /path` for one installed by hand. A made-up test file hides the difference.
- **Run every `launchctl` command through `BoundedProcess`.** `launchctl` can hang. If a command times out, show the daemon's state as unknown.
