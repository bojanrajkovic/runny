# ADR-0025: Check an operator's access on every call

**Status:** Accepted (2026-07-03)

## Context

Access to the daemon's socket was checked only when a client connected. Someone whose access was revoked could keep sending commands over a connection that was already open.

## Decision

**The daemon checks the caller on every call.** It reads the caller's identity from the operating system, then looks for it in the access list on the daemon's folder. One interceptor covers the whole API, so a new method can't miss the check. If the daemon can't identify the caller, it rejects the call.

**The check applies only to a system daemon.** A user's own daemon has one owner and no access list. On a system daemon, administrators always pass: root on macOS, and SYSTEM or an elevated administrator on Windows.

## Rejected alternatives

- **Checking only the methods that change something.** Someone would have to add each new method to a list, and a missed one would have no check.
- **Checking every message in a stream.** A stream is a call that stays open, such as one that follows the logs. The daemon would read the access list for every log line that it sends.
- **Checking open streams on a timer.** Access would end late, and each stream would need its own timer.

## Consequences

- If you remove an account from the access list, the daemon rejects that account's next call. The account's open streams continue until the daemon restarts.
