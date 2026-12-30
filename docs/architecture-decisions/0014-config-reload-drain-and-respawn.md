# ADR-0014: Reload the config by draining and restarting

**Status:** Accepted (2026-06-11)

## Context

runnyd reads its config once, at startup. Restarting it by hand ends running jobs, and a mistake in the new file makes the daemon fail every time that launchd restarts it.

## Decision

`runnyctl reload`, the app, and `SIGHUP` all start the same process:

1. **Check the new config.** runnyd runs the same checks as at startup, including GitHub permissions and image names. If one fails, it rejects the reload and changes nothing.
2. **Drain.** Each slot finishes its job and pauses, as in [ADR-0012](0012-wedged-guest-escalation.md).
3. **Check the file again, then exit.** This check covers only what runnyd can test on the host, such as the file's format and the GitHub App's private key. If the file is broken, the daemon stays up with its slots paused and checks again until someone fixes it.
4. **Start again.** launchd or the Service Control Manager starts the daemon, which loads the new config.

**A failed Local Network check doesn't block a reload.** The check tests whether macOS lets runnyd connect to its guests. It can fail only while guests are running, so it won't stop the new daemon from starting, and no config change can fix it.

**runnyd checks the config even if it's already draining.** The restart will load whatever is on disk, so the person needs to know whether the file works.

**A drain has no time limit of its own.** Every step already has one, and the longest is `max_job_duration`. An extra limit could only end a job, which is what a reload should avoid. To cancel a job during a drain, use `runnyctl recycle --force`.

**Slots that you paused start running again after the restart.** A drain also pauses slots, so to save your pauses, runnyd would have to tell the two kinds apart. Instead, the reload's response lists the slots that you had paused.

**Startup deletes old guest files before it checks disk space.** Otherwise, files from a stuck guest could fill the disk and make the check fail on every restart.

## Rejected alternatives

- **Applying the new config without a restart.** A new config can change anything about a pool, so runnyd would need code that changes a slot in the middle of a cycle.
- **`SIGHUP` only.** The person wouldn't see whether the reload was accepted.
- **Checking GitHub and the registry again before exiting.** During a short outage, the host would stay drained and run no jobs.

## Consequences

- A reload can still fail if something changes during the drain. For example, someone could revoke the GitHub App's key. If the new daemon can't start, launchd keeps restarting it, so a temporary problem clears up by itself. Use `runnyd -doctor` to find a problem that doesn't.
- runnyd logs the file's SHA-256 hash when it accepts a reload and when it starts, so you can tell whether it loaded the file that it checked. [ADR-0017](0017-confirming-reload-convergence.md) uses the same hash.
