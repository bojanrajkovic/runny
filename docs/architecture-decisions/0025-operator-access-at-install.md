# ADR-0025: Set operator access at install

**Status:** Accepted (2026-12-30)

## Context

An operator is an account that can send commands to the system daemon, and it [has full control of runny](../security.md#who-can-control-the-daemon). The daemon runs as its own service account, so it needs to know which other accounts to accept.

`runnyctl` connects to the daemon through a Unix socket on macOS and a named pipe on Windows. File permissions on the socket can block everyone except the operators, but any logged-in user can connect to the pipe.

## Decision

**`install-daemon` sets the operators.** It adds an entry for each one to the access list on the daemon's folder. To change the operators, an administrator runs `install-daemon` again or edits the list.

**On macOS, the socket's permissions control access.** Each time the daemon starts, it creates a socket that only its own account can open. It then copies the operators' entries from the folder to the socket. macOS stops everyone else from connecting, so the daemon doesn't check its callers.

**On Windows, the daemon checks the caller on every call.** It reads the caller's identity from the operating system, then looks for it in the folder's access list. One interceptor runs on every call to the API, so the daemon checks new methods too. If the daemon can't identify the caller, it rejects the call.

**Administrators always have access.** On macOS, that means root. On Windows, it means SYSTEM and elevated administrators.

**A user's own daemon accepts only its owner.**

## Rejected alternatives

- **Granting and revoking access while the daemon runs.** The daemon would have to check every call on both platforms, keep a list of open streams to close, and record each change in a file. Operators already have full control of runny, so the extra code wouldn't make it safer.
- **Checking only the methods that change something, on Windows.** Someone would have to add each new method to a list, and the daemon wouldn't check a method that they forgot.
- **Checking every message in a stream, on Windows.** A stream is a call that stays open, such as one that follows the logs. The daemon would read the access list for every log line that it sends.

## Consequences

- On macOS, the daemon copies the entries to the socket only when it starts. If you edit the folder's access list yourself, restart the daemon to apply the change. `install-daemon` restarts it for you.
- On macOS, `_runny` owns the socket, so a program that runs as `_runny` can control the daemon.
- On Windows, an edit to the access list applies to the next call. Open streams continue until the daemon restarts.
