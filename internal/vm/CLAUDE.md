# internal/vm

Boots and stops guests. The macOS code is in `vz_darwin.go`, and the Windows code is in `hcs_windows.go`. [ADR-0026](../../docs/architecture-decisions/0026-hyperv-hcs-vm-backend.md) explains the Hyper-V design. Comments in the Windows code explain most of the mistakes that are easy to make there. Read them before you change `Boot`, `WaitIP`, or `Stop`.

- **Put logic that doesn't call Hyper-V in a file without a build tag,** such as `netfixup.go`, `neighbortable.go`, or `await.go`. Tests for those files run on every host. Only Windows CI compiles the `_windows.go` files, and it never boots a guest.
- **Wrap every Windows networking (`hcn`) call in `awaitBounded`.** These calls don't take a deadline and can hang, even at daemon startup. When you clean up after a context expires, use a new time limit, as `deleteEndpointDetached` does. With the expired context, `awaitBounded` returns before the cleanup finishes.
- **`WaitIP` finds the address differently for Linux and Windows guests.** Before a guest boots, the Windows host adds a `Permanent` row for it to the host's neighbor table. A Linux guest often gets a different address, so `waitIPLinux` ignores that row. A Windows guest uses the address in the row, so `waitIPWindows` returns it. Before you merge the two functions, compare the addresses over several boots on a real host.
- **A Linux guest on Hyper-V can't mount a folder from the host.** `NeedsRunnerPush` tells the state machine to copy the runner over SSH.
- **Each platform rejects ASIF (Apple Sparse Image Format) disks in a different place.** On macOS, `Boot` rejects them if the host's macOS version is too old to attach them. On Windows, `internal/oci` rejects the image before downloading the disk, and `internal/images` rejects one that's already cached.
- **Keep all three steps that clean up after a Windows daemon that exited without stopping its guests:**
  - At startup, `ReapOrphans` stops the leftover guest in each slot.
  - `sweepVMsDir` then deletes the slot folders one at a time. A guest that won't stop keeps its disk locked, so `sweepVMsDir` logs that folder and continues. Otherwise, one locked disk would stop the daemon from starting.
  - `Boot` checks its own slot again before it creates a guest.
