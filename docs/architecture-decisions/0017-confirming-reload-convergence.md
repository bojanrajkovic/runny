# ADR-0017: Confirm a reload with a process ID and a config hash

**Status:** Accepted (2026-06-15)

## Context

A reload ends with a restart ([ADR-0014](0014-config-reload-drain-and-respawn.md)). launchd also restarts the daemon after a crash. So when the socket works again, a client can't tell which config the daemon loaded. It could be the new one, the old one, or a file that someone edited during the drain, while slots were finishing their jobs.

## Decision

**Each daemon process creates a random `boot_id` at startup.** The reload response includes the ID of the process that accepted the reload. A status with a different ID comes from a new process.

**The daemon also reports the hash of the config that it loaded.** The client compares it with the hash in the reload response. A new ID and the same hash mean that the reload worked.

[Confirming a reload](../architecture/runnyd.md#confirming-a-reload) describes how clients use these values.

## Rejected alternatives

- **The daemon's start time.** The client would have to read it before it sent the reload. If the daemon restarted after that read and before the reload, the comparison would be wrong.
- **A file that records a clean exit.** The next process would depend on a file from the last one. A crash that still loaded the right config would also look like a failure.
- **Waiting as long as the new daemon's startup could take.** Before the daemon opens its socket, it deletes old runner registrations from GitHub. That can take up to a minute for each organization or repository, so the client could wait for minutes before it reported a failed restart.

## Consequences

- If a drain gets stuck but the daemon still answers, a client can't detect the problem. The client waits until someone stops it or it reaches its own time limit.
