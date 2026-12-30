# ADR-0026: Run Windows-hosted guests directly on the Host Compute Service

**Status:** Accepted (2026-07-22)

## Context

Windows hosts need what [ADR-0008](0008-native-virtualization-framework.md) does for macOS: start and stop guests from tart-format images inside the daemon, without another program to supervise.

## Decision

**runnyd creates guests through the Host Compute Service (HCS),** the layer below Hyper-V's management tools. `internal/winhcs` contains the parts of Microsoft's `hcsshim` that it needs.

**Each guest gets a differencing disk.** Windows can't clone files the way that APFS does. Hyper-V needs disks in its own format, VHDX. Images for Windows guests already use it. runnyd converts a Linux image once, after the download, and deletes the raw copy. Each cycle then creates a small disk that stores only its changes.

**runnyd finds a guest's address in different ways for Linux and Windows.** Before a guest boots, the Windows host picks an address for the guest. It records that address in its neighbor table, which maps IP addresses to network cards.

- A Windows guest uses that address, so runnyd trusts it.
- A Linux guest often gets a different address. The table can then list both addresses with the same status, so runnyd can't tell which one is right.

**runnyd fixes a Linux guest's network through its serial console.** On Hyper-V, Linux names the network card `eth0`. The images that we use configure only cards whose names start with `en`, so the card never gets an address. runnyd waits a few seconds in case the image works by itself. Then it logs in on the console, adds a network configuration for the card, and reads the guest's address from the console.

**The console has two protections, because runnyd types a password into it.** The console is a named pipe on the host. Any user could create a pipe with the same name first and collect the password. So runnyd picks a random name for each boot, and logs in only if SYSTEM owns the pipe. Windows guests have no console.

**A guest's processor type must match the host's.** Neither Hyper-V nor Virtualization.framework can run a guest for another processor.

## Rejected alternatives

- **Ordinary Hyper-V virtual machines.** They add a management service between runnyd and its guests.
- **Asking Hyper-V for the address.** The guest integration service doesn't work for these guests, and the network API reports the address late or not at all.
- **Expecting images to configure the network correctly.** The Linux images that we use don't.

## Consequences

- Guests don't appear in `Get-VM` or Hyper-V Manager. Look for `vmwp.exe` processes instead.
- Windows keeps a guest's row in the neighbor table after the guest is gone, so runnyd deletes it.
- Guests can outlive the daemon, so startup stops leftover ones.
- Nobody has tested ARM hosts.
