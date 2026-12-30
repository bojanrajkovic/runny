# ADR-0021: Slots share one image download and its result

**Status:** Accepted (2026-06-21)

## Context

When the daemon starts, all slots in a pool need the same image at once. A lock already let only one slot download it, but the others didn't learn how it ended. If the disk was too full, each slot tried the same download in turn, and each one failed.

## Decision

**One download serves every slot that needs the image.** Each slot looks up the image's digest, a hash that identifies its exact contents, then joins the download for that digest or starts it. All of them get the same result.

**A full disk makes the slots wait together.** Before it downloads, runnyd checks that the image will fit. If it won't, runnyd checks the free space every few seconds and starts the download once there's room. After five minutes it gives up, and each slot waits and retries as usual ([ADR-0004](0004-destroy-and-recycle-state-machine.md)). Meanwhile, `runnyctl status` shows how much space the image needs and how much is free.

**Any other error goes to every slot at once,** and each slot waits and retries as usual. Many of these errors, such as a network failure, go away by themselves.

**The download stops when no slot is waiting for it.** Recycling one slot doesn't cancel it for the others.

## Rejected alternatives

- **Remembering the last failure.** It avoids repeated downloads, but each slot would still show its own error, and none would continue when space became free.
- **Waiting for space forever.** The slots would look busy while nothing happened, and the failure count would never rise.
- **Starting the download again to test for space.** Checking free space is much cheaper than asking the registry again.

## Consequences

- A full disk counts as one failure for each five-minute wait.
- The code has to handle a slot that joins just as the download ends. A late slot either gets the result or starts a new download.
