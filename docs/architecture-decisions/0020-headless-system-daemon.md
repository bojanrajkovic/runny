# ADR-0020: A system daemon that doesn't run as root

**Status:** Accepted (2026-06-19)

## Context

The app's LaunchAgent needs someone to log in to the desktop, which doesn't suit a server. The obstacle seemed to be macOS's Local Network permission, which runnyd needs to reach its guests.

macOS gives that permission automatically to any daemon that launchd starts from the system domain, whatever account it uses. A LaunchAgent has to ask the user.

## Decision

**`sudo runnyctl install-daemon` installs a LaunchDaemon, a program that launchd starts at boot, that runs as `_runny`.** This account has no login shell or home folder. Only the installation needs root.

**The daemon keeps everything in `/Library/Application Support/runny`.** The daemon uses this folder if it owns it. `runnyctl` and the app use it if it exists. No setting can make them disagree.

**Access control entries let the operator, the person who manages runny on this host, work without `sudo`.** The folder belongs to `_runny`, and by default only `_runny` can open it. Two entries add the access that's missing:

- `_runny` can read everything in the folder, including files that the operator put there. Without this entry, the daemon couldn't read a GitHub App private key that the operator copied in with mode `0600`.
- The operator can add, replace, and delete files in the folder, such as the GitHub App's private key. To change `config.yaml`, use `runnyctl edit-config`, which has the daemon read and write the file.

**The operator's entry differs by platform,** because revoking it has to remove all of the operator's access. macOS copies an inherited entry onto each new file, and removing the original leaves the copies. So on macOS, runny sets the entry only on the folder and on the daemon's socket. Windows updates inherited entries when the original changes, so there the files inherit it.

**launchd must start the daemon.** The automatic permission doesn't apply to a process that moves itself into the background, so `runnyd` never does that.

## Rejected alternatives

- **`sudo brew services`.** It runs the daemon as root. Homebrew has no way to choose another account.
- **A fixed user ID for `_runny`.** Another account on the host might already have it. The installer picks a free one.
- **A group for operators.** The daemon checks each caller's access, so it would have to ask the directory service every time.
- **A network stack inside the daemon.** It would avoid the permission entirely, but macOS already grants the permission to a system daemon.

## Consequences

- Uninstalling deletes the folder. If it stayed, `runnyctl` and the app would keep using it instead of a user's daemon, and the App key would stay on disk.
- The Homebrew formula only delivers the programs. You install the service with `runnyctl`.
- The service points to Homebrew's stable link, not to a versioned folder, so it still works after `brew upgrade`.
