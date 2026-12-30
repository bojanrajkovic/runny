# How the Runny app works

Runny is a macOS menu bar app with a main window. It shows what `runnyd` is doing and sends it commands, over the same socket that `runnyctl` uses. It can also install and update the daemon for the person who is logged in. [ADR-0016](../architecture-decisions/0016-runny-app.md) records the main design choices.

## Which daemon it uses

The app looks for `/Library/Application Support/runny`, the system daemon's folder. If that folder doesn't exist, it uses `~/.runny`. You can't change this, because a setting that differed from the daemon's would make a healthy daemon look unreachable.

If the system folder exists, the app uses it even when the system daemon is down. It doesn't fall back to another daemon.

## Connection states

The app keeps one connection open, and the daemon sends status updates over it. If the connection fails, the app opens a new one.

```mermaid
stateDiagram-v2
    [*] --> connecting
    connecting --> connected: first status arrives
    connecting --> unreachable: 3 failed attempts
    connected --> reconnecting: connection closes
    connected --> stale: no status for 90 seconds
    reconnecting --> connected: first status arrives
    stale --> connected: first status arrives
    reconnecting --> unreachable: 3 failed attempts
    stale --> unreachable: 3 failed attempts
    unreachable --> connected: first status arrives
```

- **The app shows `connected` only after the first status arrives,** which must happen within 5 seconds. macOS accepts connections to the socket even when the daemon is stuck.
- **`stale` means that the daemon stopped answering but kept the connection open.** The daemon sends a status at least every 30 seconds, so 90 seconds is three missed updates.
- **`reconnecting` is normal during a restart,** so the app doesn't report the daemon as unreachable until three attempts fail.
- **The app keeps trying.** It waits longer after each failure, up to 30 seconds. It tries at once when the Mac wakes or the socket file appears.

## Commands

The daemon accepts a pause, resume, or recycle command before the slot acts on it. The app shows the command as pending until a later status confirms it:

- **Pause and resume:** the app sends a random ID, and the daemon lists that ID after it runs the command. Checking whether the slot is paused isn't enough, because another client could have paused it. The app waits up to 10 seconds for the ID.
- **Recycle:** the app waits up to 30 seconds for a new cycle to start.

If the connection drops, the daemon may still have run the command, so the app keeps it pending until the time limit.

After a reconnect, log lines can be missing or repeated. The app adds a line to the log to mark the place.

## Version differences

The app and daemon can be different versions, for example after an app update and before the daemon restarts. The app shows a warning and leaves every control enabled. It compares two things:

- **The release version,** such as `1.4.0`. It ignores the build suffix, because a beta daemon reports one and the app doesn't.
- **The protocol version.** The app warns only when the daemon's protocol version is older, because that daemon may lack a feature that the app needs. Two builds of the same release can have different protocol versions.

## What the app may manage

The app never asks for an administrator password, so it manages only the current user's daemon. Use `runnyctl` for anything that needs root. [ADR-0023](../architecture-decisions/0023-app-non-privileged-boundary.md) explains why.

| Task | App | `runnyctl` |
| --- | --- | --- |
| Show status and logs, send commands, reload | Yes | Yes |
| Install, update, or remove the user's daemon | Yes | Yes (install and remove need `--user`) |
| Install, update, or remove the system daemon | No | Yes |
| Put `runnyctl` on the `PATH` | No | No (Homebrew does this) |

Before the app installs or starts the user's daemon, it checks whether this Mac has a system daemon. If it does, or if the check fails, the app stops and explains why. With two daemons on one Mac, the app and `runnyctl` would connect only to the system daemon. [ADR-0019](../architecture-decisions/0019-daemon-ownership-detection.md) covers how the check works.

The app must be in `/Applications` before it can install the daemon. macOS can run a downloaded app from a temporary path. A daemon installed from that path would stop working when macOS removed it.

## Updating the daemon

Updating the app also replaces the `runnyd` inside it, but the old daemon keeps running. The app asks the new `runnyd` to [check the config](runnyd.md#checking-a-config-before-an-upgrade). The result decides whether the app [drains and restarts](runnyd.md#draining-and-reload) the daemon:

| Result | What the app does |
| --- | --- |
| `ok` | Restarts the daemon after running jobs finish. |
| `warn` | Lists the warnings and asks for confirmation. |
| `error`, or no answer | Shows the problem and leaves the old daemon running. |

By default, the app starts this update by itself when someone opens the menu or the window, but only when the result is `ok`. If the update doesn't work, the app doesn't retry it. It shows a button instead.

## Checking for app updates

The app asks GitHub for the latest release when it starts and once a day. It shows a banner if there's a newer one, and never installs it. If the check fails, the app shows no error and checks again the next day. [ADR-0018](../architecture-decisions/0018-bundled-app-distribution.md) explains why the app has no automatic updater.
