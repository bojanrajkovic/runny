# ADR-0022: The new runnyd checks the config before an upgrade

**Status:** Accepted (2026-06-24)

## Context

After an upgrade puts a new `runnyd` on disk, the old one keeps running until it restarts. A reload has the old daemon check the config ([ADR-0014](0014-config-reload-drain-and-respawn.md)), but only the new one knows which config it accepts. If the new version rejects a setting, every slot finishes its job and pauses, and then the new daemon fails every time that launchd restarts it.

## Decision

**`runnyctl upgrade-daemon` runs the new `runnyd` with `-test-config` before it sends the reload.** The check returns `ok`, `warn`, or `error`. An error always stops the upgrade. A warning stops it unless the operator adds `--force`. The output is JSON, and its format has to stay stable because `runnyctl` and `runnyd` can be different versions.

**The check uses only local information.** That includes the App's private key, because the daemon can't start without the key. The check works while GitHub or the registry is down.

**A warning means that the config loads but looks wrong.** The check warns when the slots together ask for more CPU or memory than the host has, or when a time limit is very short.

**After the check, `upgrade-daemon` sends the same reload as `runnyctl reload`.** The old daemon also checks the config, contacts GitHub and the registry, and rejects the reload if any check fails. So an upgrade needs a config that both versions accept.

**The daemon never replaces itself or looks for a new version.** On macOS, an operator upgrades it with `runnyctl upgrade-daemon`. `runnyctl` prints a warning when it connects to an older daemon.

## Rejected alternatives

- **The old daemon's check alone.** It can't know what the new version accepts.
- **A fallback to the new `runnyd`.** If the old daemon couldn't read the config, it would run the new `runnyd` to check the config. The fallback would help only with a release that requires a setting that the previous release rejects. The old daemon would also have to find and run the new `runnyd` at the reload and again every time it tried to exit.
- **`runnyd -doctor`.** It also tests GitHub and the network.
- **Copying a new binary over the running one.** The copy overwrites the file that the running process is using, which can crash it.
- **A daemon that updates itself.** It could end up restarting in a loop.

## Consequences

- `-test-config` and the daemon's own check before it exits must share their code. Otherwise, one could accept a config that the other rejects.
- To use a setting that only the new version accepts, upgrade first, then edit the config.
- To drop a setting that the new version rejects, remove it first, then upgrade.
- On Windows, the package manager upgrades the service, and `upgrade-daemon` returns an error ([ADR-0010](0010-release-engineering.md#upgrades-on-windows)).
