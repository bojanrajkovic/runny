# ADR-0011: A context type that always has a limit

**Status:** Accepted (2026-06-10)

## Context

Every call to a guest or the network must have a time limit. A plain `context.Context` doesn't show whether it has one. A review found four places that passed along a context with no deadline, including an image lookup that could hang every slot. Another caller of that image lookup did set a limit, so relying on people to remember wasn't working.

## Decision

Functions that call a guest or the network take a `bounded.Context`. Only `internal/bounded` can create one, and every constructor requires a limit. Forgetting the limit is a compile error.

There are two kinds of limit:

- **A deadline,** for work that normally takes a known time.
- **A progress check,** for downloads. `bounded.Stall` cancels the work when no data arrives within a set time.

[Time limits](../architecture/runnyd.md#time-limits) explains how to choose the value.

**Some functions take a plain context on purpose.** The runner's process, for example, runs until its context is canceled, so a limit on that context would stop a healthy job. Those functions limit their own setup steps.

**A slot can wait for another slot's download.** When two slots need the same file, the second waits for the first. The first download has its own limit, so the wait always ends. The waiting code must also do three things:

- Stop when its context is canceled.
- Show the wait in the slot's status.
- Report progress while it waits. Otherwise, the waiting slot's own progress check cancels it.

## Rejected alternatives

- **A linter.** It can't tell whether a context has a deadline once the context passes through an interface or a struct.
- **A check when the function runs.** It finds the mistake only in production. It would also reject a context that has a progress check, because that context has no deadline.
- **A code review checklist.** That's how the four mistakes got in.
