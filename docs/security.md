# Security

runny runs code from GitHub Actions jobs in virtual machines on your own computers. This page explains what runny protects, what it doesn't, and whom it trusts.

**runny assumes that you trust the people who can run jobs.** It gives each job a new virtual machine, so a job can't affect the ones that run after it. Don't use runny to run jobs for people you don't trust.

## Isolation between jobs

runny starts a new virtual machine, called a guest, for each job, with a new copy of the image's disk. When the job ends, runny destroys the guest and its disk, so a job can't leave files or credentials for the next one.

Whether jobs that run at the same time can reach each other depends on the host:

| Host | Can one guest reach another over the network? |
| --- | --- |
| macOS | No. Apple's network device blocks it, and you can't change that. |
| Windows | **Yes.** Guests share Hyper-V's Default Switch, which doesn't separate them. |

On a Windows host, only the SSH login keeps one job out of another job's guest. Three gaps remain:

- **`ssh_hardening: off` lets any guest log in to another one** with the image's well-known password. Use `rotate` or `scramble` on Windows hosts.
- **Other guests can reach any port that a job opens,** such as the port of a test server or a debugger.
- **A new guest accepts the image's password for a few seconds,** until runny turns off password login.

On a macOS host, a guest can still send forged network messages to intercept traffic between the host and another guest, or use up the available IP addresses. [softnet](https://github.com/cirruslabs/softnet) prevents these attacks, but it needs a helper that runs as root. runny doesn't use softnet, because it assumes that you trust the people who run jobs.

## SSH access to guests

runnyd controls each guest over SSH. Each pool, which is a group of identical runners, has an `ssh_hardening` setting that controls what happens to the image's password:

| Value | What runny does |
| --- | --- |
| `rotate` (default) | Logs in with the password once, installs a new SSH key for this guest, and turns off password login. |
| `scramble` | Does everything that `rotate` does, and changes the account's password to a random one, which runnyd discards. The image's password stops working everywhere, including the console. |
| `off` | Uses the image's password until the guest is destroyed. |

With `rotate` and `scramble`, runnyd keeps the private key only in memory. On the first connection, runnyd also records the guest's host keys, which identify an SSH server. It accepts only those host keys afterward, so another machine can't pretend to be the guest.

An attacker who can already intercept traffic during the first connection can still do so afterward. We accept that risk for the same reason that we don't use softnet. [ADR-0013](architecture-decisions/0013-ephemeral-ssh-keys-in-band-rotation.md) covers the design.

## Credentials

- **GitHub App private key:** runnyd uses it to create short-lived tokens, and never sends it to a guest. Each guest gets a runner config that works for one job. With `rotate` or `scramble`, runnyd turns off password login before it sends the config.
- **Registry credentials:** runnyd reads them from a file that you write, and sends them only over HTTPS, except to a registry on the same host. It never runs a credential helper, which is a separate program that Docker can use to look up passwords. [Pulling from a private registry](deploy.md#pulling-from-a-private-registry) explains the setup.

## Who can control the daemon

An operator is an account that can send commands to the daemon. **An operator has full control of runny.** They can change the config, turn off SSH hardening, and open a shell in any guest.

- **For a per-user agent,** the only operator is the person who runs it.
- **For a system daemon or Windows service,** `install-daemon` makes the person who runs it an operator. On macOS, you can use `--operator` to [choose one or more accounts](deploy.md#headless-system-daemon) instead.

To remove an operator:

- **On macOS,** run `sudo runnyctl install-daemon` again, with `--operator` for each account that you want to keep. The command replaces the list of operators and restarts the daemon. If you edit the folder's access list yourself, the change takes effect the next time the daemon starts.
- **On Windows,** installing again keeps the earlier operators. Instead, run `icacls C:\ProgramData\runny /remove:g <account>` from an elevated prompt. The daemon rejects that account's next command. If the account is already following logs or status, that stream stays open until the daemon restarts.

On macOS, root and the daemon's own account, `_runny`, always have access. On Windows, elevated administrators always have access.

On macOS, the permissions on the daemon's socket stop everyone else from connecting. On Windows, any logged-in user can connect, so the daemon checks the caller's identity on every call. The identity comes from the operating system, so a client can't fake it. [ADR-0025](architecture-decisions/0025-operator-access-at-install.md) and [ADR-0027](architecture-decisions/0027-windows-operator-identity.md) explain why the platforms differ.

When a system daemon starts, it logs the accounts on its list of operators.

On Windows, clients connect to the daemon through a named pipe. While the daemon is stopped, another program can create a pipe with the same name. The daemon then fails to start and logs an error. `runnyctl` checks the pipe's owner before it sends anything, and disconnects if the owner is wrong.

### The config file

Anyone who can change `config.yaml` has full control of the daemon. They can set `private_key_path` to any file that the daemon can read, even outside the [runny folder](deploy.md). They can also add `guest_setup` commands, which run in every guest in the pool.

### Records of what operators do

- **Commands:** the daemon's log records who ran `pause`, `resume`, `recycle`, or `reload`.
- **Debug sessions:** before runnyd adds a key to a guest, it logs the key's fingerprint, the operator, and what the slot is doing. When the cycle ends, runnyd saves the same details in the cycle's record, and `runnyctl why` shows them. runnyd also saves a log of the SSH session.

**These records don't protect against a dishonest operator,** who can change the files or turn off the session log from inside the guest. To enforce recording, build an image where `sshd` starts the recorder and operators log in to an account without `sudo`.

### Debug keys

`runnyctl debug` adds an operator's SSH key to one guest. runny deletes the key when it destroys the guest. If the guest is waiting for a job, runny stops the runner first, so a job can't start while the operator is connected.

An operator can also add a key while a job is running. The cycle record then lists the key's fingerprint in the job's details too. [ADR-0028](architecture-decisions/0028-debug-key-injection.md) covers the design.

## What runs with extra privileges

Two `runnyctl` commands need root or an elevated prompt: `install-daemon` and `uninstall-daemon`. On macOS, `upgrade-daemon` and `edit-config` also need `sudo` if your account can't read the GitHub App private key. If you pass `--user` to `install-daemon` or `uninstall-daemon` on macOS, the command manages a daemon for your own account, and you run it without `sudo`. After the installation, the system daemon runs as an account that can't log in: `_runny` on macOS, or `NT SERVICE\runnyd` on Windows. Only that account, the operators, and administrators can open the runny folder.

On macOS, this protection works only while root owns `/Library/Application Support`, which is the default. If another account could write there, it could replace the runny folder.

## Network connections

The daemon doesn't listen on a network port. It connects to:

- GitHub, to register runners and download the runner program
- your image registry
- its guests, over SSH
- your OpenTelemetry collector, if you configure one. The data includes job names, and excludes tokens and keys. With an `http://` endpoint, the daemon sends the data unencrypted.

## Supply chain

- **Actions are pinned to a commit.** [zizmor](https://github.com/zizmorcore/zizmor) checks the workflows for unpinned actions and other mistakes, and any finding fails CI.
- **Release builds don't use a cache,** so a poisoned cache can't change a release.
- **Each release has a provenance attestation,** a signed statement of which workflow and commit built it. Builds of `main` have one too.
- **Release secrets are split between two GitHub environments,** and each job uses at most one. `release` contains the signing keys, and only version tags can use it. `releaser-app` contains the private key of the GitHub App that our release workflows use, and only `main` and version tags can use it.
- **Changes to `main` need a pull request that passes the required checks.** GitHub blocks force-pushes. Repository admins can bypass these rules.
- **GitHub scans for secrets** and blocks a push that contains one.

[CONTRIBUTING.md](../CONTRIBUTING.md#ci-security) lists the rules for changing a workflow.
