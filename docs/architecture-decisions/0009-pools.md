# ADR-0009: Pools of guests, each with its own OS and GitHub target

**Status:** Accepted (2026-06-09)

## Context

One host should be able to run guests with different operating systems, and serve both an organization and individual repositories. macOS allows at most two macOS guests at a time on a host, however many organizations or repositories they serve.

## Decision

The config is a list of pools. Each pool sets its guest `os`, image, number of slots, target (an organization or a repository), and labels.

**Each pool has its own GitHub App credentials.** An organization and a personal repository have separate App installations, and often separate Apps. Their Apps also need different permissions: "Self-hosted runners" for an organization, and "Administration" for a repository.

**runnyd creates a prefix for its runners' names and saves it in a file named `instance-id`.** The prefix is the host's name plus a random part. At startup, runnyd deletes offline runners that have its prefix. If people could configure the prefix, a typing mistake could leave old runners behind or delete another host's runners.

**A pool can override the image's CPU and memory settings.** runny rejects a value below the image's minimum instead of adjusting it.

## Rejected alternatives

- **One daemon per target or OS.** No daemon could enforce the limit on macOS guests, because each would see only its own.
- **Organizations only.** A single repository's runners would need permission for the whole organization.
- **Reading the OS from the image.** runnyd needs the OS before it downloads the image, to check the macOS limit and choose a runner package.
