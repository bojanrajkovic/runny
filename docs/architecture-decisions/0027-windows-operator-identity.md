# ADR-0027: Identify Windows operators by SID, over a named pipe

**Status:** Accepted (2026-07-23)

## Context

The daemon records who is calling. On Windows, it also checks that the caller is an operator ([ADR-0025](0025-operator-access-at-install.md)). The code for both steps used numeric user IDs. Windows identifies accounts with a security identifier (SID), which is text. Windows also has no direct way to ask who is on the other end of a Unix socket.

## Decision

**The code stores an operator's identity as text,** a user ID on macOS or a SID on Windows. The API and the cycle records keep their numeric user ID field and add a `sid` field for Windows. Access lists and cycle records stay on one host, so nothing has to compare the two kinds.

**On Windows, clients connect through a named pipe.** The system daemon's pipe is `\\.\pipe\runnyd`, and each user's own daemon has a pipe with a different name. The daemon briefly impersonates the client to read its SID from the connection. The client allows this only for identification, so the daemon can't act as the client.

**The access list is the one on the daemon's folder.** `install-daemon` adds one entry there for the operator, and Windows updates the files below it. The daemon ignores built-in and service accounts in that list. Windows reports the daemon's own account as a normal user, so without this check the daemon would count itself as an operator.

**Any logged-in user can open the system daemon's pipe, but the daemon checks the caller on every call.** On macOS, the socket's file permissions keep other users out, so the daemon doesn't need this check. A user's own daemon accepts only its owner.

## Rejected alternatives

- **One identity type for both platforms.** It would change the format of every macOS record, and runny never compares the two kinds of ID.
- **Mapping each SID to a number.** The numbers aren't unique across machines, and the mapping would have to be saved.
- **A Unix socket, and the SID of the client's process.** The service account isn't allowed to open some processes, so the check would fail for some callers. The daemon couldn't detect that at startup.
- **Giving the daemon the right to open any process.** That's far more power than reading one identity needs.
- **No check on Windows.** Any logged-in user could then control the daemon, because the pipe lets them all connect.

## Consequences

- Installing the daemon again on Windows keeps the current operators. On macOS, installing again replaces them with the operators that you name. To remove an operator on Windows, run `icacls C:\ProgramData\runny /remove:g <account>`.
