# ADR-0015: Handle commands during a job, and end the job only when asked

**Status:** Accepted (2026-06-12)

## Context

A slot runs one guest at a time. A recycle destroys that guest and starts a new cycle. A debug hold keeps a guest running after its job, so that someone can look inside it.

A slot used to leave commands in a queue until its job ended. By then, a recycle was either dropped or applied to the next cycle, where it destroyed a healthy guest. Adding a debug key to a running job ([ADR-0028](0028-debug-key-injection.md)) also needs commands to work.

## Decision

A slot handles commands during a job:

| Command | What it does during a job |
| --- | --- |
| Recycle | Cancels a debug hold that's waiting for the job to end. The job finishes, and its guest is destroyed as usual. |
| Recycle with `cancel_running_job` | Ends the job and destroys the guest now. |
| Pause | Pauses the slot after this cycle. Cancels a waiting debug hold if the slot is still paused when the job ends. |
| Resume | Cancels the pause, but leaves a waiting debug hold in place. |
| Debug | Adds the key and holds the guest when the job ends. |

`runnyctl` sets `cancel_running_job` only if you pass `--force` and it saw a job running. If a job starts just as someone recycles an idle slot, the flag isn't set, so the job finishes.

If a recycle arrives while the slot is destroying its guest, the slot discards it. Otherwise, it would destroy the next cycle's guest.

## Rejected alternatives

- **Ending the job by default.** Scripts that call the API directly would end jobs by accident.
- **Rejecting commands during a job.** Nobody could stop a job that was stuck.
- **Having a drain skip the slots that are running a job.** A job can start between the check and the recycle, and the recycle would then end it.
