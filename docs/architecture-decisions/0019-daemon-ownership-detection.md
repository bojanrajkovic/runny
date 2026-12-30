# ADR-0019: How the app finds out who manages the daemon

**Status:** Accepted (2026-06-18)

## Context

The app may install a daemon for the current user only if the Mac has no system daemon ([ADR-0018](0018-bundled-app-distribution.md)). Both use the launchd label `com.coderinserepeat.runnyd`. launchd keeps system daemons and each user's agents in separate groups, called domains.

## Decision

The app uses two sources:

- **`SMAppService`** says whether the app's own agent is installed, or is waiting for approval in System Settings. Loading an agent with `launchctl` doesn't change this answer.
- **`launchctl print system/com.coderinserepeat.runnyd`** says whether a system daemon is installed. This doesn't need administrator rights.

They give one of five results, checked in this order:

| Result | When | What the app does |
| --- | --- | --- |
| `systemManaged` | A system daemon is installed. | Connects to it, and doesn't offer to install another. |
| `indeterminate` | A check failed or gave an unknown answer. | Installs nothing, and explains why. |
| `selfManaged` | The app's agent is installed. | Manages it. |
| `awaitingApproval` | The app's agent needs approval. | Links to System Settings. |
| `unmanaged` | None of these. | Offers to install the agent. |

**A failed check never means "not installed".** Installing a second daemon next to a system daemon is the mistake that this design prevents.

**The app looks for the label in the output of `launchctl`, and ignores its exit code.** The same exit code covers a missing label and several other errors. The app searches only standard output, because the error message for a missing label also contains the label.

## Rejected alternatives

- **`SMAppService` alone.** It can't see a daemon that something else installed.
- **Listing everything in launchd and parsing it.** The format is large and changes between macOS releases.
- **Detecting every other way to run the daemon.** A daemon started by hand holds a lock on its folder, so a second one exits without causing harm.

## Consequences

- If a system daemon and a user's agent are both installed, `runnyctl doctor` reports it as `competing-registration`.
