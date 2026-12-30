# ADR-0022: The new runnyd checks the config before an upgrade

**Status:** Accepted (2026-06-24)

## Context

After an upgrade puts a new `runnyd` on disk, the old one keeps running until it restarts. A reload has the old daemon check the config ([ADR-0014](0014-config-reload-drain-and-respawn.md)), but only the new one knows which config it accepts. If the new version rejects a setting, every slot finishes its job and pauses, and then the new daemon fails every time that launchd restarts it.

## Decision

**The new `runnyd` checks the config with `-test-config`.** The app and `runnyctl upgrade-daemon` run it before they restart the daemon. The result is `ok`, `warn`, or `error`, in a JSON format that has to stay stable because the programs can have different versions.

**The check uses only local information.** It works while GitHub or the registry is down. The reload that follows still contacts both, and the old daemon rejects the reload if either check fails. The check does read the App's private key, because the daemon can't start without it.

**A warning means that the config loads but looks wrong.** The check warns when the slots together ask for more CPU or memory than the host has, or when a time limit is very short.

**The app updates its own daemon when the result is `ok`.** The update waits for running jobs, so it's safe without asking. A setting turns this off. If the result is `warn`, the app asks someone to confirm the update. If it's `error`, the app doesn't update the daemon.

**An operator updates a system daemon with `runnyctl upgrade-daemon`.** The daemon never replaces itself. When a newer version is installed, the daemon logs a message, and `runnyctl` prints a warning.

**The upgrade uses its own API call, `UpgradeReload`.** Suppose that the config uses a setting that only the new version knows. The old daemon can't read that file, so a normal reload would reject it. With `UpgradeReload`, if the old daemon can't read the file, it runs the new `runnyd`'s check instead. It checks again before it exits. Both times it runs the `runnyd` that launchd will start next, so the upgrade fails if the new version isn't installed yet.

## Rejected alternatives

- **The old daemon's check alone.** It can't know what the new version accepts.
- **`runnyd -doctor`.** It also tests GitHub and the network.
- **A flag on the normal reload.** Any caller could set it and skip the old daemon's check by accident.
- **Copying a new binary over the running one.** The copy overwrites the file that the running process is using, which can crash it.
- **A daemon that updates itself.** It could end up restarting in a loop.

## Consequences

- `-test-config` and the daemon's own check before it exits must share their code. Otherwise, one could accept a config that the other rejects.
- If only the new version can read the config, the upgrade skips the GitHub and registry checks. A problem with either then shows up after the restart.
- Only a system daemon on macOS can use the new `runnyd`'s check this way. On a user's own daemon, `UpgradeReload` does the same as a normal reload. On Windows, the daemon rejects it ([ADR-0010](0010-release-engineering.md#upgrades-on-windows)).
