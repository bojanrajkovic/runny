# ADR-0004: Destroy a broken guest and start another

**Status:** Accepted (2026-06-07)

## Context

In the daemon that runny replaced, one stuck operation could freeze everything. Its health check looked for a running process, so it stayed green while GitHub had no runner.

## Decision

**Each slot runs its own state machine in one goroutine.** A slot runs one guest at a time, and the config sets the number of slots. [How runnyd works](../architecture/runnyd.md#the-cycle) shows the states. A state that waits on a guest or the network has a time limit, and reaching the limit is a failure like any other. The idle limit is different: it replaces a guest that has waited too long for a job, and it doesn't count as a failure.

**Every failure has the same response.** The slot destroys the guest, waits, and starts another. The wait doubles after each failure, up to a cap. It returns to its shortest value once a runner connects to GitHub. After a runner finishes a job, the slot starts the next guest immediately, even if the job failed. If a runner fails while it waits for a job, the slot counts one failure, no matter how long the runner waited.

**A successful job ends in the same way.** A runner exits after one job, so the slot destroys the guest and starts another. One pass through the states is a cycle, and the state that destroys the guest is teardown.

**A runner is healthy only if it's registered with GitHub.** While a runner waits for a job, runnyd checks its registration. If the registration is gone, runnyd replaces the guest. If GitHub is unreachable, runnyd logs it and keeps the guest.

**After a restart, every slot starts with a new guest.** The files on disk are only cached downloads and records of past cycles. At startup, runnyd deletes leftover guests and registrations instead of trying to resume them.

## Rejected alternatives

- **Retries around each operation.** Every caller would have to remember its time limit, and one mistake would hang the daemon.
- **Saving the state and resuming after a restart.** On macOS, guests stop when the daemon exits, so there's nothing to resume. Resuming would also add states that need testing.

## Consequences

- Downloading an image has no limit on its total time, because nobody can predict how long it takes. runnyd limits the time without progress instead ([ADR-0011](0011-bounded-contexts.md)).
- Destroying a guest also destroys the evidence, so after a failure, teardown copies the runner's logs out first.
