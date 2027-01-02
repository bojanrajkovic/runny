# How runnyd works

`runnyd` is the runny daemon. It runs GitHub Actions jobs in virtual machines, called guests. The config sets the number of slots, and each slot runs one guest at a time. A slot starts a guest, starts GitHub's Actions runner in it, waits for the runner to finish one job, destroys the guest, and starts again.

The daemon talks to `runnyctl` through a local socket: a Unix socket on macOS, and a named pipe on Windows.

```mermaid
flowchart LR
    ctl["runnyctl"] --> sock["local socket<br/>(runny.v1)"]
    sock --> d["runnyd"]
    d --> g1["guest in slot 1"]
    d --> g2["guest in slot 2"]
    d --> gh["GitHub API"]
    d --> reg["image registry"]
```

The [decision records](../architecture-decisions/) explain the choices behind this design.

## The cycle

A cycle is one pass through these states. `runnyctl status` shows the current state of each slot. Three terms in the diagram need explaining:

- **JIT** means just-in-time. GitHub issues a runner config that works for one job.
- **Recycle** means to destroy the guest and start a new cycle on request. The request comes from `runnyctl recycle` or a drain.
- **Hold** is the time that `runnyctl debug` keeps a guest running for you.

```mermaid
stateDiagram-v2
    [*] --> BACKOFF
    BACKOFF --> ENSURE_IMAGE: wait is over and slot isn't paused
    ENSURE_IMAGE --> CLONE: image is in the cache
    CLONE --> BOOT
    BOOT --> AWAIT_IP
    AWAIT_IP --> AWAIT_SSH
    AWAIT_SSH --> SECURE_SSH: connected
    AWAIT_SSH --> MINT_JIT: ssh_hardening is off
    SECURE_SSH --> MINT_JIT: password login is off
    MINT_JIT --> PROVISION: GitHub returned a runner config
    PROVISION --> LISTENING: runner is online
    LISTENING --> JOB: job started
    LISTENING --> DEBUG: runnyctl debug
    JOB --> DEBUG: job ended, debug was requested
    LISTENING --> TEARDOWN: idle limit or recycle
    JOB --> TEARDOWN: job ended
    DEBUG --> TEARDOWN: hold ended or recycle
    TEARDOWN --> BACKOFF: guest is gone
    TEARDOWN --> WEDGED: guest won't stop
    WEDGED --> [*]: daemon restarts
```

A failure in any state between `BACKOFF` and `TEARDOWN` also leads to `TEARDOWN`. `WEDGED` means that the guest won't stop. The API reports it as a flag on the slot instead of a state.

Three choices aren't obvious from the code:

- **Slots that need the same image share one download.** If the download fails, every slot receives the same error, waits in `BACKOFF`, and tries again. When the disk is too full, `runnyctl status` shows that the slot is failing, and `runnyctl why` shows the full error with the needed and free sizes. [ADR-0021](../architecture-decisions/0021-shared-image-pull.md) explains why.
- **Each cycle copies the downloaded runner into the slot's folder.** If slots installed it straight from the download cache, cleaning the cache could delete a file that a slot is about to install.
- **runny ignores the runner that comes with an image.** GitHub rejects old runners, and a runner that serves a single job can't update itself.

## What happens on failure

runny is built so that a slot never fails silently and never gets stuck. When a guest breaks, runny records the cause, destroys the guest, and starts another. It never repairs a guest, because a repaired guest can look healthy and still be broken.

- **Every failure ends in teardown.** If the cycle failed after runnyd connected over SSH, teardown first copies the runner's logs out of the guest. It then asks the guest to stop, forces it if that doesn't work, and deletes the guest's disk.
- **If a guest won't stop, the daemon restarts.** The slot shows `WEDGED!` and starts no more guests. The other slots finish their jobs, then the daemon exits, and launchd or the Windows Service Control Manager starts it again. [ADR-0012](../architecture-decisions/0012-wedged-guest-escalation.md) explains why.
- **A restart starts over.** The new daemon deletes leftover guests, disks, partial downloads, and GitHub registrations, then starts new cycles. Slots that you paused start running again.
- **The daemon starts even if GitHub or the registry is down.** The slots fail and retry, and `runnyctl why` shows the cause. Startup fails only on problems that a retry can't fix, such as a config that doesn't parse. [ADR-0014](../architecture-decisions/0014-config-reload-drain-and-respawn.md) lists them.
- **Losing contact with GitHub isn't a guest failure.** An idle runner stays up while the GitHub API is unreachable. If GitHub responds that the runner's registration is gone, runny replaces the guest.
- **Every cycle leaves a record.** runnyd writes the cycle's states and errors to `cycle.json`, and `runnyctl why` displays them. A slot that keeps failing shows its failure count, and waits longer after each failure.

## Time limits

Every wait on a guest or the network has a limit. [ADR-0011](../architecture-decisions/0011-bounded-contexts.md) explains how the code enforces this. When you add a wait to the code, choose its limit by the kind of work:

- **For short operations, limit the total time.** Examples are an API call, an SSH connection, and a guest's boot. Choose a limit well above the normal time, so that reaching it means something is wrong.
- **For downloads, limit the time without progress.** An image can take minutes or hours, so a limit on the total time would stop healthy downloads.
- **For jobs, use the operator's `max_job_duration`.** Draining waits for the job, however long that limit is.

Don't add up the limits of several steps to choose a limit for the whole. The sum lets every step run to its own limit, so a failure can go unreported for minutes. Use the normal time for the whole operation, plus a margin.

## Draining and reload

Guests don't survive a daemon restart, so the daemon drains before it restarts. During a drain, a slot that's running a job finishes it, and an idle slot destroys its guest. Each slot then pauses. When every slot has paused, the daemon exits, and launchd or the Service Control Manager starts it again.

The daemon drains for a config reload, for an upgrade on macOS, and when a guest won't stop. If you stop the service instead, [running jobs end immediately](../deploy.md#stopping-or-restarting-the-daemon).

Before it exits, the daemon checks the config file again. If the new process would reject the file, the daemon stays up with its slots paused, and `runnyctl status` says why.

Throughout the drain, the daemon checks the slots every 30 seconds and whenever a slot's status changes. At each check, the daemon sends a recycle to every slot that hasn't paused. It repeats the recycle because a slot drops one when its command queue is full. Once every slot has paused, the daemon also checks the config file each time. If you fix the file, the daemon exits at the next check.

### Confirming a reload

Reconnecting to the socket doesn't prove that a reload worked, because launchd also restarts the daemon after a crash. `runnyctl reload --wait` compares two values from the reload's response with the new daemon's status:

| Value | What it proves |
| --- | --- |
| `boot_id` is different | This is a new process. |
| `config_sha256` is the same | The new process loaded the file that the reload checked. |

If the hash is different, someone edited the file during the drain, and `runnyctl` reports a failure.

After the daemon accepts the reload, `runnyctl` polls the daemon's status once a second. By default, `runnyctl` waits as long as the drain takes, because a job can run for hours. To set a limit, add `--timeout`. If you press Ctrl-C or the wait reaches the `--timeout` limit, `runnyctl` stops waiting, but the daemon still finishes the reload.

`runnyctl` also stops waiting if no daemon answers for 90 seconds. If the old daemon answers again, the 90 seconds start over.

[ADR-0017](../architecture-decisions/0017-confirming-reload-convergence.md) lists the alternatives.

### Checking a config before an upgrade

A running daemon can't tell whether a newer version will accept its config. `runnyd -test-config <path>` asks the new binary instead. It checks the file, the GitHub App's private key, the image names, the macOS guest limit, and the runner name length. All of these checks are local, so `-test-config` works during a GitHub outage. On macOS, the reload that follows also contacts GitHub and the image registry, and the daemon rejects it if either check fails.

`-test-config` prints JSON that `runnyctl` reads. Keep the format stable, because `runnyctl` and `runnyd` can be different versions. Each must work with the previous release of the other. The output looks like this:

```json
{ "status": "warn", "errors": [], "warnings": [{ "kind": "…", "message": "…" }] }
```

`status` is `ok`, `warn`, or `error`. A warning needs the operator's confirmation, and an error blocks the upgrade.

To test GitHub and the network as well, run `runnyd -doctor`. It's read-only.

## Telemetry

runnyd can send traces and metrics to an OpenTelemetry collector. This is off by default. The code that writes `cycle.json` also creates the trace, so the two always agree. [ADR-0024](../architecture-decisions/0024-observability-event-seam.md) explains the design, and [deploy.md](../deploy.md#enabling-otlp-telemetry) covers setup and queries.

| Trace | Contents |
| --- | --- |
| `runny.cycle` | One cycle. It contains a `cycle.step` span for each state, and spans for the actions and HTTP requests inside it. |
| `runny.pull` | One image download. It has its own trace because several cycles can wait for it. Find those cycles by `runny.pull.id`. |

When you read the traces and metrics:

- A recycle, an idle limit, or a daemon shutdown isn't an error. The `runny.ending` attribute on the cycle's span says which one happened.
- The first request to a registry often fails with `401`, which is how the registry asks for a login. The `resolve` span covers looking up the image's digest. If that span succeeded, ignore a `401` inside it.
- Metric labels hold only values from a fixed list or from the config. Job names come from guests, so they appear only in traces.
- If the collector is down, runny logs the error and drops the data. Telemetry never delays a job.
