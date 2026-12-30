# ADR-0008: Run macOS-hosted guests with Virtualization.framework, without tart

**Status:** Accepted (2026-06-09)

## Context

Good macOS runner images already exist in the format of [tart](https://github.com/cirruslabs/tart), a command-line tool that runs virtual machines on Macs. They're stored in OCI registries, the same kind that store container images. runny needs to pull those images, and to start and stop guests from them.

`tart run` keeps running for as long as its guest does, so runnyd would have to supervise a child process that can hang and that prints unstructured text.

## Decision

runnyd calls Virtualization.framework in its own process through [Code-Hex/vz](https://github.com/Code-Hex/vz). It has its own client for pulling images. It reads tart's image format, so existing images keep working, but it never runs the tart binary.

Each cycle clones the image's files with APFS, the macOS file system. APFS doesn't copy the data, so cloning a 120 GB disk takes about a millisecond.

runnyd gives each guest a new MAC address, but a macOS guest keeps the machine identifier from its image. With a new identifier, the guest boots with the wrong time, and GitHub rejects its runner config.

**runny accepts ASIF (Apple Sparse Image Format) disks on hosts with macOS 26 or later.** It rejects ASIF disks on older macOS hosts, because we don't know whether an older host would report an error or start a guest that hangs. It also rejects them on Windows hosts, because Hyper-V can't attach them. On every host, it rejects tart images that split an ASIF disk into a base and overlay layers.

## Rejected alternatives

- **The tart binary for everything.** It's the least code, but runnyd would have to supervise a child process for each guest and parse its output. runny would also depend on another company's plans for tart.
- **tart for pulling images only.** The pull client is small, so it isn't worth a dependency on the binary.
- **Converting ASIF disks to raw when pulling.** It rewrites more than 80 GB and gains nothing.

## Consequences

- Guests stop when the daemon exits. That's acceptable because each guest runs only one job, and it's why every slot starts with a new guest after a restart ([ADR-0004](0004-destroy-and-recycle-state-machine.md)).
- `runnyd` must be signed with the `com.apple.security.virtualization` entitlement, a permission stored in its code signature. An ad-hoc signature, which doesn't need an Apple certificate, is enough for local use.
- If tart changes its image format, we have to update the code that reads it.
