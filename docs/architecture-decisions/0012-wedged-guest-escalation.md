# ADR-0012: Restart the daemon when a guest won't stop

**Status:** Accepted (2026-06-10)

## Context

Virtualization.framework sometimes fails to stop a guest, even by force. The guest runs inside the daemon's process, so it stops only when that process ends. Until then, a stuck macOS guest counts toward the limit of two macOS guests on a host, so its replacement can fail to start.

## Decision

1. **Record the failure.** runnyd marks the cycle's teardown as failed. It keeps the guest's files, because the guest is still using them.
2. **Stop using the slot.** The slot stops starting guests, and `runnyctl status` shows it as `WEDGED!`.
3. **Restart when no job is running.** The other slots finish their jobs and pause, then the daemon exits with an error. The system's service manager (launchd on macOS, the Service Control Manager on Windows) starts it again, and runnyd deletes the leftover guest's files.

The daemon exits only after every other slot has paused. A paused slot can't start a job, so the exit can't interrupt one.

Waiting for the slots to finish and pause is called draining. A config reload drains the slots in the same way ([ADR-0014](0014-config-reload-drain-and-respawn.md)).

## Rejected alternatives

- **Exit at once.** It ends the jobs in the healthy slots, and the problem can wait until they finish.
- **Keep the slot stopped and don't restart.** The host would run with less capacity until someone noticed, even though a restart fixes the problem.
- **Keep starting guests in the slot.** New guests can fail to start while the old one is still running.

## Consequences

- The restart can take as long as the longest job, up to `max_job_duration`.
- A Hyper-V guest runs outside the daemon's process and can outlive it, so on Windows, startup also stops leftover guests.
