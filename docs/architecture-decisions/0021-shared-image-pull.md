# ADR-0021: Slots share one image download and its result

**Status:** Accepted (2026-06-21)

## Context

When the daemon starts, all slots in a pool need the same image at once. A lock already let only one slot download it, but the others didn't learn how it ended. If the disk was too full, each slot tried the same download in turn, and each one failed.

## Decision

**One download serves every slot that needs the image.** Each slot looks up the image's digest, a hash that identifies its exact contents, then joins the download for that digest or starts it. All of them get the same result.

**An error goes to every slot at once.** Each slot then waits and retries as usual ([ADR-0004](0004-destroy-and-recycle-state-machine.md)). Many errors, such as a network failure, go away by themselves.

**A full disk is an error like any other.** Before it downloads the disk image, runnyd checks that the image will fit. If it won't, the download fails with the needed and free sizes, and `runnyctl status` and `runnyctl why` show the failure. After an operator frees space, each slot continues at its next retry.

**The download stops when no slot is waiting for it.** Recycling one slot doesn't cancel it for the others.

## Rejected alternatives

- **Remembering the last failure.** It avoids repeated downloads, but each slot would still show its own error, and none would continue when space became free.
- **Waiting inside the download for free space.** Each slot already waits between retries, so a second wait would repeat that. The slots would also look busy while nothing happened.

## Consequences

- Each failed attempt on a full disk raises the failure count of every slot that shared it.
- A slot can take as long as `limits.backoff_cap` (5 minutes by default) to notice free space.
- The code has to handle a slot that joins just as the download ends. A late slot either gets the result or starts a new download.
