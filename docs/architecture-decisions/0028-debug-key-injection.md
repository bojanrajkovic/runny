# ADR-0028: Debug a guest by adding your SSH key to it

**Status:** Accepted (2026-06-12)

## Context

runny destroys a guest as soon as something goes wrong, so the evidence is usually gone before anyone looks. Two situations need a shell in a live guest: an idle guest that looks wrong, and a job that's stuck.

## Decision

`runnyctl debug <slot>` adds your public key to the guest and holds the guest. Holding a guest keeps it running for you until a timer runs out. The guest's state decides what happens:

| State | What `debug` does |
| --- | --- |
| Waiting for a job | Stops the runner, adds the key, and holds the guest. |
| Running a job | Adds the key without touching the job, and holds the guest when the job ends. |
| Already held | Restarts the timer. If the key is new, also adds the key. |

**A held guest can't take a job.** Closing the SSH session doesn't stop the runner, so runnyd kills it and checks that it's gone before the hold starts.

**The hold's timer starts when the hold does.** If it started with the command, a long job could use it all up.

**Every hold ends by destroying the guest.** It ends when the timer runs out, or when someone recycles the slot. The key is deleted with the guest.

**runnyd checks that the slot hasn't changed since your command arrived.** If a job starts before runnyd adds the key, runnyd rejects the command and asks you to run it again. Otherwise, you could add a key to a running job without knowing.

**runnyd logs the operator's account and the key's fingerprint before it touches the guest.** When the cycle ends, runnyd writes the cycle's record, which lists each key. If a key was added while a job was running, the job's details in that record include the key's fingerprint. `runnyctl why` shows the record. runnyd also records the session.

**Anyone who can use the daemon's socket can use `debug`.** They already control the daemon, so another check wouldn't protect anything.

## Rejected alternatives

- **Adding a key to an idle guest without stopping its runner.** A job could start, or the idle limit could destroy the guest.
- **Stopping the runner before adding a key during a job.** That ends the job.
- **Destroying the guest if the key can't be added during a job.** That also ends the job. The guest is destroyed when the job finishes anyway.
- **Removing the runner from GitHub when the hold starts.** Debugging would then depend on GitHub. Teardown does it later.
- **Waiting for the runner's output to close after a job.** A process left over from the job can keep it open. runnyd closes the connection instead, so the exit code can be unknown.

## Consequences

- A slot can be busy for `max_job_duration` plus `max_debug_hold`, and longer if someone restarts the timer.
- Processes that the job started can keep running during the hold. They're often what you want to look at.
- `runnyctl` asks for `--force` before it recycles a held guest. A program that calls the API directly gets no such warning.
- On Windows guests, the recording of an interactive session can miss the output of external programs. A single command, as in `ssh <guest> <command>`, is recorded in full.
