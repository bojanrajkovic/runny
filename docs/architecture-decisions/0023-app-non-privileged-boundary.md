# ADR-0023: The app never asks for administrator rights

**Status:** Accepted (2026-06-26)

## Context

The app could once install and update the system daemon, and link `runnyctl` into `/usr/local/bin`. Each of these asked for an administrator password. They needed a lot of careful code to run commands as root and to recover from a canceled prompt.

Few people needed them. A server has no desktop session to show the prompt, and a desktop user needs only their own daemon.

## Decision

The app manages only the current user's daemon and never asks for a password. `runnyctl` does everything that needs root. [What the app may manage](../architecture/runny-app.md#what-the-app-may-manage) lists the tasks.

The app can still connect to a system daemon if the user is one of its operators. That doesn't need administrator rights.

## Rejected alternatives

- **Keeping only the `runnyctl` link.** The app would still need all of the code that runs commands as root.
- **Hiding these features behind a setting.** The app would still contain the code that runs commands as root, and that code is the risk.

## Consequences

- The app doesn't put `runnyctl` on the `PATH`. The Homebrew cask links the copy inside the app. People who install from the disk image can run `/Applications/Runny.app/Contents/MacOS/runnyctl`.
