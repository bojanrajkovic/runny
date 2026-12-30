# ADR-0013: Replace the guest's SSH password with a new key in every cycle

**Status:** Accepted (2026-06-11)

## Context

Guest images come with a known password, usually `admin`. On a macOS host, guests can't reach each other, but an attacker on the network between the host and a guest could log in with the known password. The attacker could also pretend to be the guest and collect what runnyd sends, which includes a GitHub credential. On a Windows host, guests can reach each other, so a job could log in to another guest.

A new login key stops only the logins. To detect a fake guest, runnyd must also know the real guest's host keys, which identify an SSH server.

## Decision

After the first password login, the `SECURE_SSH` state does this:

1. Creates a key pair in memory. The private key never reaches a disk.
2. Reads all of the guest's host keys, because the server can present any of them later.
3. Installs the public key and turns off password login.
4. Reconnects with the new key, and accepts only the host keys from step 2.
5. Tries the password again, and fails the cycle if it still works.

On a Windows guest, runnyd does step 5 before step 4, because the new settings apply only after `sshd` restarts.

**This happens before runnyd requests a runner config,** so the GitHub credential never crosses a connection that uses the password.

**On macOS and Linux guests, runnyd turns password login off in `/etc/ssh/sshd_config.d/00-runny.conf`.** `sshd` reads that folder in name order and uses the first value that it finds for a setting. The `00` puts runny's file before any file in the image that turns passwords on.

**runnyd never falls back to the password.** A fallback would hide a failure and leave the guest exposed.

`ssh_hardening` chooses the behavior for each pool. `rotate` is the default. `scramble` also replaces the account's password with a random one. `off` skips this state.

## Rejected alternatives

- **Delivering the key before boot with cloud-init.** cloud-init configures a Linux machine when it boots. The Linux images that we use turn off its data sources, and macOS doesn't have it. This would work for Linux images that you build yourself.
- **An agent in the guest that uses a virtual socket.** It would remove the network login. But the license of tart's agent may not allow this use, and we'd have to replace all the code that controls guests over SSH.
- **A key built into the image.** It never changes, and every host would share it.

## Consequences

- runnyd trusts the host keys that it sees on the first connection. An attacker who is already between the host and the guest at that moment can still succeed. `docs/security.md` explains why we accept this.
- A macOS or Linux image needs `sudo` without a password, an `sshd` that reads `sshd_config.d`, and OpenSSH 8.7 or later. If one is missing, the cycle fails and its record names the step. Set `ssh_hardening: off` for that image.
