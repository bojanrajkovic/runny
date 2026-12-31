# ADR-0014: Reload the config by draining and restarting

**Status:** Accepted (2026-06-11)

## Context

runnyd reads its config once, at startup. Restarting it by hand ends running jobs, and a mistake in the new file makes the daemon fail every time that launchd restarts it.

## Decision

`runnyctl reload` and `SIGHUP` both start the same process:

1. **Check the new config.** runnyd runs every check, including GitHub permissions, image names, and free disk space. If one fails, it rejects the reload and changes nothing.
2. **Drain.** Each slot finishes its job and pauses, as in [ADR-0012](0012-wedged-guest-escalation.md).
3. **Check the file again, then exit.** runnyd runs the same config checks that the new daemon runs at startup. If one fails, the daemon stays up with its slots paused and checks again until someone fixes the file.
4. **Start again.** launchd or the Service Control Manager starts the daemon, which loads the new config.

**Startup fails only on problems that a retry can't fix.** These problems stop the daemon from starting:

- a config that doesn't parse
- a GitHub App private key that runnyd can't read
- a host that can't run guests
- runner names that are too long
- too many macOS guests
- an image name with invalid syntax

The daemon starts even if GitHub or the registry is down, or the disk is too full for an image. The affected slots fail and retry, and `runnyctl status` and `runnyctl why` show the cause. A reload also checks GitHub, the registry, and disk space. An operator is waiting for the answer, and rejecting the reload is safe because the old config still works.

**A failed Local Network check doesn't block a reload.** The check tests whether macOS lets runnyd connect to its guests. A config change can't fix a failure, and startup skips this check.

**runnyd checks the config even if it's already draining.** The restart will load whatever is on disk, so the person needs to know whether the file works.

**A drain has no time limit of its own.** Every step already has one, and the longest is `max_job_duration`. An extra limit could only end a job, which is what a reload should avoid. To cancel a job during a drain, use `runnyctl recycle --force`.

**Slots that you paused start running again after the restart.** A drain also pauses slots, so to save your pauses, runnyd would have to tell the two kinds apart. Instead, the reload's response lists the slots that you had paused.

**Startup deletes old guest files before any slot starts.** Otherwise, files from a stuck guest could fill the disk, and new guests would fail.

## Rejected alternatives

- **Applying the new config without a restart.** A new config can change anything about a pool, so runnyd would need code that changes a slot in the middle of a cycle.
- **`SIGHUP` only.** The person wouldn't see whether the reload was accepted.
- **Checking GitHub and the registry again before exiting.** During a short outage, the host would stay drained and run no jobs.
- **Failing startup on GitHub, registry, and disk checks.** launchd would restart the daemon in a loop. The daemon would exit each time before it opened its socket, so `runnyctl` couldn't report the cause.

## Consequences

- A reload can still fail if something changes during the drain. For example, someone could revoke the GitHub App's key. The new daemon starts, but every slot that uses the key fails in `ENSURE_IMAGE`, where runnyd first asks GitHub for a token. `runnyctl why` shows the error.
- runnyd logs the file's SHA-256 hash when it accepts a reload and when it starts, so you can tell whether it loaded the file that it checked. [ADR-0017](0017-confirming-reload-convergence.md) uses the same hash.
