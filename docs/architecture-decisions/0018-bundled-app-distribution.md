# ADR-0018: The app contains the daemon and installs it as a LaunchAgent

**Status:** Accepted (2026-06-16)

## Context

Each release builds the app, `runnyd`, and `runnyctl` at one version, but people install them in two ways: the app from a disk image, and the command-line programs from Homebrew. If someone updates only one, the app and daemon have different versions. An older daemon then lacks features that the app expects.

## Decision

**The app contains `runnyd` and `runnyctl`.** One update replaces all three.

**The app installs the daemon as a LaunchAgent, a program that launchd runs for one logged-in user.** The daemon exits to reload its config or when a guest won't stop, and launchd starts it again. The app registers the agent through Apple's `SMAppService`. The agent points to the `runnyd` inside the app, so an app update also updates the daemon.

**The app shows version differences and keeps working.** Bundling can't prevent every difference: the old daemon runs until it restarts, and a host can have a system daemon that runs Homebrew's copy of `runnyd`.

**The app doesn't install its own daemon next to a system daemon.** On a host with a system daemon ([ADR-0020](0020-headless-system-daemon.md)), the app connects to it, shows its status, and can send it commands. [ADR-0019](0019-daemon-ownership-detection.md) covers how it checks.

**The daemon's folder can't be configured.** A user's daemon uses `~/.runny`, and the system daemon uses `/Library/Application Support/runny`. If people could change the folder, the app and daemon could look in different places.

**The app reports new releases and doesn't install them.** It checks GitHub once a day and shows a banner. To install the update, run `brew upgrade` or download the new disk image.

## Rejected alternatives

- **The app starts `runnyd` itself.** The daemon would stop when the app quits, and nothing would restart it after a failure.
- **A helper that runs as root.** The daemon doesn't need root, so a helper would only add risk and an approval step.
- **Only the app, without Homebrew.** Hosts without a desktop session can't use the app.
- **Leaving the daemon's installation to the user.** The app couldn't fix a daemon that's missing or out of date.
- **Refusing to connect when versions differ.** The versions differ for a short time after every update.
- **A copy of `runnyd` outside the app.** The copy could have a different version from the app, which is the original problem.
- **Automatic updates with Sparkle.** It needs another signing key, a hosted feed, and an extra step in every release. Homebrew already updates the app.

## Consequences

- The app must be in `/Applications`. macOS can run a downloaded app from a temporary path, and an agent that points there stops working.
- macOS asks for Local Network permission the first time that the app's `runnyd` runs, even if you already allowed a copy from Homebrew. Without the permission, connections to guests fail with "no route to host", so the app explains the prompt.
- Remove the daemon in the app before you delete the app. Otherwise, launchd keeps trying to start a program that's gone.
