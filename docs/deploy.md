# Deploying runnyd

How runnyd is installed on a macOS host and how to migrate a host from
another runner manager.

## Why this is not just `launchctl load`

runnyd boots guests on Apple's NAT/vmnet network and reaches them over SSH on
the `192.168.64.0/24` subnet. macOS gates that behind the **Local Network**
privacy permission, and how a process is launched decides how that gate
behaves:

- macOS keeps **separate** local-network privacy state per user account. A
  per-user **LaunchAgent** is therefore subject to a one-time prompt — shown
  only in a GUI login session — after which the grant sticks (it survives
  binary upgrades). The Runny app installs runnyd this way.
- A **foreground child of `sshd`** inherits sshd's exemption and reaches guests
  with no prompt — handy for interactive debugging.
- A runnyd that **self-daemonizes or reparents** away from launchd is neither a
  launchd job nor an sshd child, and is *silently denied* — every guest dial
  fails `connect: no route to host` while the host shell reaches the same
  address. runnyd never backgrounds itself (KeepAlive restarts keep it a
  launchd child); don't wrap it in something that does.

So runnyd installs **started by launchd**, in one of two shapes: a **non-root
system LaunchDaemon** for headless fleets (no GUI session and no prompt — a
launchd-started daemon of any uid is auto-allowed; see "Headless system daemon")
or a **per-user LaunchAgent** for a desktop, started in your GUI session so the
one-time per-account Local Network prompt can appear. The one shape that does
not work is a runnyd that backgrounds itself off launchd. If guests are
unreachable, see "Troubleshooting: Local Network permission".

## Prerequisites

- macOS on Apple Silicon. For a per-user agent, log in at the Mac's desktop before
  the first guest boots, because macOS shows the Local Network prompt only in a
  **GUI login session**. A system daemon runs without a
  GUI login session.
- `runnyd` codesigned with the `com.apple.security.virtualization` entitlement.
  Ad-hoc signing boots VMs fine (`tools/sign/runnyd.entitlements`, ADR-0008);
  Developer ID is only needed for distribution.
- `~/.runny/config.yaml` with at least one pool, valid GitHub App credentials,
  and the runner-administration permission (`runnyd -doctor` asserts it).

On macOS, keep the whole runny home on one APFS volume. runnyd clones disks
between its folders, and macOS can't clone across volumes.

The runny home is **deployment-resolved, not configurable**: a non-root system
daemon uses `/Library/Application Support/runny` (see "Headless system daemon"),
and a per-user agent uses `~/.runny` derived from the run-user's `$HOME`. There
is no `RUNNY_HOME` environment variable and no override — the daemon and its
clients (`runnyctl`, the app) resolve the same home, so they can never disagree
about where the socket and credentials live. A daemon that finds no
`config.yaml` in its home fails loudly at startup. (This guide's per-user
sections write `~/.runny`; for a system daemon read that as
`/Library/Application Support/runny`.)

## Authoring `config.yaml`

A JSON Schema for the config file ships at
[`tools/configschema/config.schema.json`](../tools/configschema/config.schema.json),
generated from the `home.Config` struct (a golden test keeps the two from
drifting). Point your editor at it for autocomplete, key-typo detection, and
inline validation of the enums and required keys.

Add a modeline to the top of `~/.runny/config.yaml` — the
[YAML Language Server](https://github.com/redhat-developer/yaml-language-server)
(bundled with the VS Code *YAML* extension and most LSP setups) reads it:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/bojanrajkovic/runny/main/tools/configschema/config.schema.json
```

Or, without touching the file, map it in VS Code `settings.json`:

```json
"yaml.schemas": {
  "https://raw.githubusercontent.com/bojanrajkovic/runny/main/tools/configschema/config.schema.json": "**/.runny/config.yaml"
}
```

A minimal config (one org-scoped macOS pool), modeline included:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/bojanrajkovic/runny/main/tools/configschema/config.schema.json
pools:
  - name: mac
    os: darwin
    image: ghcr.io/cirruslabs/macos-sequoia-xcode:latest
    count: 2
    target:
      org: my-org
    github:
      app_id: 123456
      private_key_path: /Users/you/.runny/runner-app.pem
```

The daemon reads `private_key_path` exactly as written and doesn't expand `~` or
`$HOME`, so use an absolute path. `runnyctl install-daemon --config` (below) also
accepts a `~/` or relative path: it copies the key into the runny home and
changes the path to point to the copy. `runnyctl edit-config` leaves the path as
you wrote it.

The schema describes the file's **shape** — keys, types, enums, the
org-or-owner/repo target. The **semantic** rules it can't cleanly express
(duration positivity, runner-name length, the macOS guest cap) stay with the
daemon: `runnyd -doctor` and the load-time validation remain authoritative, and
a config that passes the schema can still be refused there with a precise error.

### Time limits and retention

Every setting below is optional. Put the `limits`, `deadlines`, and `retention`
sections at the top level of `config.yaml`, beside `pools`. Durations are strings
such as `90s` or `2h`. For example, if your jobs run longer than two hours, raise
the job limit:

```yaml
limits:
  max_job_duration: 4h
```

A cycle is one pass through a slot's work: start a guest, run one job, and
destroy the guest. Each `deadlines` setting limits how long one step of the cycle
can take. If a step runs over its limit, the cycle fails, and runnyd destroys the
guest and tries again.

| Setting | Default | What it controls |
| --- | --- | --- |
| `limits.max_job_duration` | `2h` | How long a job can run before runnyd ends it and destroys the guest |
| `limits.max_idle` | `24h` | How long a runner waits for a job before runnyd replaces the runner. The replacement uses the latest version of the pool's image. |
| `limits.max_debug_hold` | `2h` | The longest time that `runnyctl debug` can keep a guest running, and the time it uses when you don't pass `--hold` |
| `limits.backoff_base` | `5s` | The first wait after a failed cycle. The wait doubles after each consecutive failure. |
| `limits.backoff_cap` | `5m` | The longest wait after a failed cycle |
| `limits.reconcile_interval` | `60s` | How often an idle slot checks that its runner is still registered with GitHub |
| `deadlines.resolve` | `60s` | Looking up the current image and runner versions |
| `deadlines.pull_stall` | `3m` | How long a download can go without receiving data. The total download time is unlimited. |
| `deadlines.clone` | `10s` | Cloning the image's disk |
| `deadlines.boot` | `30s` | Starting the guest |
| `deadlines.await_ip` | `60s` | Waiting for the guest's IP address |
| `deadlines.await_ssh` | `90s` | Waiting for the guest to accept SSH |
| `deadlines.secure_ssh` | `15s` | Switching the guest from password login to an SSH key that runnyd generates for it |
| `deadlines.mint_jit` | `30s` | Getting a runner registration from GitHub |
| `deadlines.provision` | `180s` | Installing and starting the runner in the guest |
| `deadlines.teardown` | `60s` | Destroying the guest. If the guest won't stop, runnyd waits for the other slots to finish their jobs, then restarts. |
| `retention.cycles_per_slot` | `50` | How many cycle records to keep for each slot |
| `retention.max_age` | `720h` | How long to keep a cycle record |

### Pulling from a private registry

Pulls authenticate from the standard docker/oras/skopeo config file
(`$DOCKER_CONFIG/config.json`), so a public image needs nothing here. runny
only ever **reads**, and only reads a **static `auths` entry**: there is no
`runnyctl login`, and runny never writes or copies a credential.

**Credential helpers are not supported** — no `credsStore`, no `credHelpers`.
On macOS `docker login` defaults to `credsStore: "osxkeychain"`, which puts
the secret in your *login keychain* and leaves the `auths` entry an empty
stub. The system daemon runs as a service account that cannot open your
keychain at all, so a helper could never produce a credential for it no matter
where the config file lives. Rather than half-support a path that cannot work
in the deployment that needs it, runny reads the static entry only — and says
so in the log when it finds a config that delegates to a helper, instead of
pulling anonymously in silence.

Both registry challenge forms are handled: the Bearer token exchange most
hosted registries use, and plain `Basic` (a bare Distribution behind htpasswd),
where the credentials go straight back to the registry with no token endpoint
involved. Credentials only ever travel over HTTPS — the sole exception is a
loopback registry, matching the convention container tooling already uses.

**Where to put it.** A per-user agent uses the standard
`~/.docker/config.json`. The system daemon's own home is `/var/empty`, so it
defaults `DOCKER_CONFIG` to `<home>/docker`, which you can write without
`sudo`: your ACL entry on the home directory lets you create that directory,
and you own what you create, so you can write inside it. The daemon reads it
through its own inherited entry.

`auth` is base64 of `username:password`:

```json
{
  "auths": {
    "registry.example.com": {
      "auth": "cm9ib3QkcnVubnk6VE9LRU4="
    }
  }
}
```

The host key must match the image ref's registry host exactly — the
`registry.example.com` in `image: registry.example.com/org/image:tag`. Port
included if the ref has one; no scheme, no trailing slash.

```console
$ D="/Library/Application Support/runny/docker"
$ mkdir -p "$D"
$ printf '{"auths":{"registry.example.com":{"auth":"%s"}}}\n' \
    "$(printf 'runny-puller:TOKEN' | base64)" > "$D/config.json"
$ chmod 600 "$D/config.json"
```

**Rotating it is editing that file** — the credential is read fresh on every
pull attempt, so a new token takes effect on the next pull with no restart and
no `runnyctl reload` (a pull already in flight finishes on the credential it
started with). Keep it a credential issued *to the daemon* (a pull-scoped
robot account), not a copy of your own: a copy is a second place to go stale,
and it grants the daemon everything your account can do.

Failures that are *misconfigurations* are logged rather than swallowed — a
`config.json` that is unreadable (a wrong ACL on the file is the usual cause)
or unparseable, and a config that holds this host's credential in a helper
rather than a static entry. Each falls back to an anonymous pull, so check the
daemon log when a private pull 401s unexpectedly. A genuinely absent config or
an unmatched host stays quiet — those are the normal public-image cases.

### Copying images from another Mac or from tart

An image can be larger than 80 GB. If the registry is slow, or if tart already
downloaded the image, you can copy it into runny's cache instead.

runny stores each image in `<home>/images/<image>/<digest>/`. `<image>` is the
image name without its tag, with every `/` changed to `_`. `<digest>` looks like
`sha256-4f5a…`. For example, `ghcr.io/cirruslabs/macos-sequoia-xcode:latest` is in
`ghcr.io_cirruslabs_macos-sequoia-xcode`.

- **From tart on the same Mac:** find the image in tart's cache, under
  `~/.tart/cache/OCIs/`. Use `cp -c` to clone its `config.json`, `disk.img`, and
  `nvram.bin` into the `<digest>` folder. The clone shares disk space with the
  original.
- **From another computer:** run `go run ./tools/seedpull <image> <folder>` in a
  checkout of this repository on a computer with a fast connection. Linux works
  too. Then use `rsync` to copy the contents of `<folder>/images/` into
  `<home>/images/`.

Pause the slots that use the image while you copy, so that runnyd doesn't
download it at the same time. For a system daemon, copy the files with `sudo`,
then change their owner:

```sh
sudo chown -R _runny "/Library/Application Support/runny/images"
```

### Enabling OTLP telemetry

`observability` is opt-in and absent by default: with no block, runnyd emits
no telemetry and opens no OTEL SDK at all. Adding it turns on both traces and
metrics export to one collector endpoint:

```yaml
observability:
  otlp:
    endpoint: https://collector.example:4317   # https = TLS, http = insecure
    metrics_interval: 60s                        # optional; default 60s
    headers:                                     # optional; sent on every export
      x-honeycomb-team: ${env:HONEYCOMB_API_KEY}
```

Enabling it adds **outbound OTLP egress only** — the daemon still opens no
listening TCP socket; it dials out to `endpoint` the same way it dials GitHub.
`https` selects TLS, `http` is for a local/insecure collector. `endpoint` is
the single switch: a non-empty value turns on export for both signals, there
are no per-signal endpoints.

`headers` carries backend auth — every OTLP backend authenticates via a
request header (`x-honeycomb-team`, `api-key`, `authorization: Bearer …`), so
a plain map covers them all. Values may reference environment variables with
the Collector's `${env:VAR}` syntax, resolved once at config load; an unset
variable refuses the config with a precise error rather than exporting with a
silently empty credential. (Under launchd the daemon's environment is
whatever the plist's `EnvironmentVariables` provides — the expansion is most
useful for foreground `runnyd` runs and dev shells.) Only that exact placeholder shape expands — every
other byte, including bare `$`, passes through untouched. A literal key in
the file works too: the config is already a `0600` file inside the daemon's
home, the same posture that protects the `github.private_key_path` target. See
[ADR-0024](architecture-decisions/0024-observability-event-seam.md) for the
design this enables.

Traces arrive as one span tree per runner cycle (root `runny.cycle`, a child
per FSM step, a grandchild per sub-step action); metrics as `runny.*`
instruments — cycle/job counters, duration histograms, and per-slot state
gauges. [How runnyd works](architecture/runnyd.md#telemetry) explains how to read
the traces, and comments in `internal/telemetry/metrics.go` describe each metric.

**Series identity is resource + labels.** Metric labels carry only the pool,
the slot, and closed vocabularies; *which daemon* emitted a series rides the
OTLP resource attributes (`service.instance.id`, `host.name`). A collector
pipeline that drops resource attributes on the way to a Prometheus-family
backend will silently merge series from different hosts — preserve
`service.instance.id` (resource-to-label promotion, or a `target_info`
join) when more than one runnyd reports to the same backend.

**Histograms are exponential (native), not fixed-bucket.** Every `runny.*`
histogram (the durations and the pull-bytes one) exports as an OTLP
exponential histogram, so
a Prometheus-family backend ingests them as native histograms — there are
no `_bucket`/`le` series. The backend must have native-histogram ingestion
enabled (e.g. Prometheus `--enable-feature=native-histograms`), and
`histogram_quantile` takes the bare series, as below.

#### Querying the metrics

Recipes for the questions the instruments were designed to answer, in
PromQL (after the usual OTLP→Prometheus name mapping, `runny.cycle.count` →
`runny_cycle_count_total` and so on):

```promql
# Fleet by state — "5 in JOB": the state gauge is a 0/1 matrix per
# (pool, slot, state), so counting is a sum, not a separate metric.
sum by (pool, state) (runny_slot_state)

# Utilization: fraction of a pool's slots running a job.
sum by (pool) (runny_slot_state{state="JOB"})
  / count by (pool) (count by (pool, slot) (runny_slot_state))

# Job throughput and p95 duration (native-histogram form: no le/_bucket).
sum by (pool) (rate(runny_job_count_total[15m]))
histogram_quantile(0.95, sum by (pool) (rate(runny_job_duration_seconds[1h])))

# Cycle failure ratio. `shutdown`, `recycle`, and `max_idle` are benign truncations;
# `failure` and `wedge` read as health signals — with one caveat: a debug
# hold that expires also ends its cycle as `failure` by design, so heavy
# runnyctl debug use shows up here even though backoff treats it as benign.
sum by (pool) (rate(runny_cycle_count_total{ending=~"failure|wedge"}[1h]))
  / sum by (pool) (rate(runny_cycle_count_total[1h]))

# Real failure durations, excluding benign truncations — the duration
# histogram carries `ending` for exactly this filter.
histogram_quantile(0.95, sum by (pool) (
  rate(runny_cycle_duration_seconds{result="failure",ending!~"shutdown|recycle|max_idle"}[6h])))

# Time in current state — alert when a slot sits anywhere too long
# (a stuck slot is exactly the silent failure runny exists to kill).
time() - runny_slot_state_entered_time_seconds

# Wedged slots (parked until daemon restart) and operator pauses.
runny_slot_wedged == 1
runny_slot_paused == 1

# Disk headroom on the runny home filesystem, as ENSURE_IMAGE sees it.
# If the home filesystem becomes unreadable this series goes absent (the
# daemon logs the statfs failure); alert on absent() as well as low values.
runny_home_disk_free_bytes

# Image pull health: failed pulls over the window, and p95 pull time.
# These record once per underlying pull (concurrent slots share one), so
# they count pulls, not waiting slots; duration is the pull's whole
# lifetime, including disk holds and re-attempts. A cycle's own time at
# the mercy of a pull is its wait-for-pull action — on its trace, and in
# runny_action_duration_seconds{action="wait-for-pull"}, which counts
# per waiting cycle and so double-counts against these per-pull series.
histogram_count(sum(increase(runny_image_pull_duration_seconds{outcome="error"}[6h])))
histogram_quantile(0.95, sum(rate(runny_image_pull_duration_seconds[6h])))

# Effective pull bandwidth: bytes moved over time spent, across pulls.
histogram_sum(sum(rate(runny_image_pull_bytes[6h])))
  / histogram_sum(sum(rate(runny_image_pull_duration_seconds[6h])))

# Runner-tarball downloads — cache hits record nothing, so a sustained
# rate here means runner versions are churning or the cache keeps
# getting lost.
histogram_count(sum(rate(runny_runner_tarball_download_duration_seconds[6h])))
```

Where a step or action is slow, switch to traces: the cycle's span tree
carries per-step and per-action timing with the exact error text.

## Production install (via the tap)

Install through the Homebrew tap. The formula is **delivery-only** — it installs
the `runnyd` and `runnyctl` binaries but registers no service (Homebrew's
`service` DSL can only make a per-user LaunchAgent, while the headless install is
a non-root system LaunchDaemon — see "Headless system daemon"):

```sh
brew install bojanrajkovic/tap/runny
sudo runnyctl install-daemon   # register the non-root system LaunchDaemon
```

For a **desktop, per-user** install instead, use the Homebrew cask or drag
`Runny.app` from the `.dmg` on the [Releases](https://github.com/bojanrajkovic/runny/releases) page:

```sh
brew install --cask bojanrajkovic/tap/runny-app
```

Then use **Settings → Daemon → "Start runnyd at login"** — see "The Runny app and
the command-line tool" below. The cask and formula are mutually exclusive; if
`brew install --cask runny-app` fails with a `runnyctl` symlink collision (the
formula is present), run `brew uninstall bojanrajkovic/tap/runny` first. These are
the two supported shapes, split by audience: the system LaunchDaemon
(`sudo runnyctl install-daemon`) is the headless-fleet path; the app is the
desktop path.

**Update channels:** the Homebrew cask auto-updates with `brew upgrade --cask
runny-app`. The direct-`.dmg` install has no self-updater; instead, the app
surfaces a dismissible **"Runny vX.Y.Z available"** banner in the popover when a
newer release is detected — linking to the GitHub releases page. The banner
checks on launch and every 24 hours (toggleable in **Settings → Updates**) and
can be triggered manually via **Runny menu → Check for Updates…**.

The release workflow regenerates the formula from `tools/deploy/runny.rb.tmpl`
on every release and pushes it to the tap, authenticating as the **release
bot App** (the `RELEASER_APP_ID` variable + `RELEASER_APP_PRIVATE_KEY` secret) with a
short-lived installation token scoped to `homebrew-tap`; it no-ops until those
secrets exist. That App is deliberately *not* the runtime runner-registration
App — release/CI and prod-host/runner-admin are separate blast radii.

**Beta channel:** a manually-tagged pre-release (ADR-0010) publishes a
separate `runny-beta` formula and `runny-app-beta` cask instead of
overwriting the stable pair:

```sh
brew install bojanrajkovic/tap/runny-beta                # CLI, beta channel
brew install --cask bojanrajkovic/tap/runny-app-beta      # app, beta channel
```

All four packages (`runny`, `runny-beta`, `runny-app`, `runny-app-beta`) are
mutually exclusive with each other — same binaries, and for the casks the
same `Runny.app` bundle identity — so switching channels means
uninstalling the old one first (e.g. `brew uninstall runny-beta && brew
install runny`).

## Headless system daemon

For a headless fleet host — no desktop login — runnyd runs as a **non-root
system LaunchDaemon** under a dedicated service account. One privileged step
installs it; the daemon then runs unprivileged.

Write a config first (anywhere — it's a one-shot seed, not where it ends up),
naming your App key's path as it sits on disk right now, then stage it with
`--config`:

```sh
brew install bojanrajkovic/tap/runny
sudo runnyctl install-daemon --config ./config.yaml
runnyctl doctor
```

`--config PATH` reads each pool's `github.private_key_path` as a **source** —
copies the key(s) it names into the system home, rewrites the config's copy of
each path to point at the in-home copy (a literal byte substitution, so your
schema modeline and comments survive), then runs `runnyd -test-config` against
the staged result. The daemon is bootstrapped **only on a green verdict** — a
bad config fails synchronously, at the prompt, instead of crash-looping. A
failed `-test-config` leaves the home scaffolded but not started; fix the
authored file and rerun the same command (idempotent — re-staging overwrites).
Pools sharing one App key stage it once; distinct keys that happen to share a
filename get a disambiguating suffix.

`runnyctl install-daemon` (one `sudo`, with or without `--config`):

- Creates a hidden, home-less service account (`_runny`): no login, no shell, no
  home directory — its entire state lives in the system home.
- Creates `/Library/Application Support/runny` owned by `_runny`, mode `0700`,
  with a **dual ACL**: your operator account gets write on the home
  **directory** — enough to land the App key and reach the control socket — and
  deliberately nothing beneath it, so revoking an operator actually revokes
  them; `_runny` gets read, inherited, so the daemon can read a `0600` App key
  you land there yourself. What you need to *read* below the home comes from
  the mode instead: `logs/` and `cycles/` are `0755` with `0644` files, inside
  the `0700` home. Config edits go through `runnyctl edit-config`, which reads and writes
  the file through the daemon rather than touching it directly. The home holds
  everything — config, the App key, logs, images, VM clones, cycle artifacts,
  and the control socket.
- Writes `/Library/LaunchDaemons/com.coderinserepeat.runnyd.plist`
  (`UserName=_runny`, `KeepAlive`) and, once validated, `launchctl bootstrap system`.

**Without `--config`**, it registers the daemon before any config exists, and
the daemon **crash-loops loudly** until you land one. Re-running with
`--config` is the way to do that — staging is idempotent, and it copies the key
and rewrites its path for you:

```sh
sudo runnyctl install-daemon
# author config.yaml anywhere, naming your key where it sits now, then:
sudo runnyctl install-daemon --config ./config.yaml
```

(visible in `logs/launchd.err.log` under the home, or via `runnyctl doctor`);
it comes up on the next restart once the config lands. Either way, there is no
GUI prompt — a launchd-started daemon of any uid is auto-allowed Local Network
access. Once installed, apply any further config change with `runnyctl
edit-config` (below) — never by hand-editing `config.yaml` and restarting.

The plist points at the `runnyd` beside `runnyctl` (the brew opt symlink, kept
current by `brew upgrade`). From a checkout, where the built binaries are not
co-located, use the script — it stages them and delegates to `install-daemon`:

```sh
sudo RUNNYD=$(pwd)/bazel-bin/cmd/runnyd/runnyd_/runnyd \
     RUNNYCTL=$(pwd)/bazel-bin/cmd/runnyctl/runnyctl_/runnyctl \
     ./tools/deploy/install-system.sh
```

Remove it with `sudo runnyctl uninstall-daemon` (or
`sudo ./tools/deploy/uninstall-system.sh`): it verifies the job is actually
unloaded (refusing to proceed over a still-running daemon), then removes the
plist **and the home**. The home is purged on purpose — a left-behind home would
keep winning client resolution (so a later per-user agent would be unreachable)
and would leave the App key at rest after you believe runny is gone. The `_runny`
account is kept, so a reinstall reuses its uid and the recreated home's ownership
stays valid. **Back up `config.yaml` first if you want to keep it.**

Stop the daemon with `sudo launchctl bootout system/com.coderinserepeat.runnyd`.
Don't kill the process, because launchd starts it again. `bootout` ends any
running job, so read [Stopping or restarting the
daemon](#stopping-or-restarting-the-daemon) first.

### Windows

Get `runnyd`/`runnyctl` onto the host first (ADR-0010), any one of:

```powershell
# The supported path: runny's own Chocolatey feed (needs Chocolatey 2.4.1+)
choco source add -n=runny -s=https://bojanrajkovic.github.io/choco-feed/index.json
choco install runny
choco install runny --pre               # pre-release builds

choco install .\runny.<version>.nupkg   # or a release asset, downloaded
# or extract runny_<version>_windows_{amd64,arm64}.zip anywhere on PATH
```

The feed is a static NuGet v3 feed served from GitHub Pages — the Chocolatey
counterpart to the Homebrew tap, with no server to run (ADR-0010). Chocolatey
2.4.1 is the floor: earlier versions cannot resolve an explicit `--version`
against a v3-only feed ([choco#3396](https://github.com/chocolatey/choco/issues/3396)).

**Upgrading ends any running job.** Let the slots finish first, as described in
[Stopping or restarting the daemon](#stopping-or-restarting-the-daemon). Then
upgrade:

```powershell
choco upgrade runny
```

Windows locks the image file of a running process, and `install-daemon`
registers the service against `lib\runny\tools\runnyd.exe` — inside the very
directory Chocolatey replaces. So the package's `chocolateyBeforeModify.ps1`
stops `runnyd` before the swap, and kills the process if it's still running after
ten minutes. After the swap, `chocolateyInstall.ps1` starts the service again if
it was running before.

Before restarting, the upgrade asks the **new** binary whether it accepts the
config already in place (`runnyd -test-config`, local checks only — no network,
so it cannot fail on a GitHub or registry blip). A rejection is printed while
you are still watching the upgrade, instead of surfacing later as a service that
will not stay up. It is advisory: the service starts either way, so a valid
config recovers on its own without a second manual step. This is the same
question darwin asks before an `upgrade-daemon` handover — Windows can only ask
it after the swap, because the new binary does not exist until then.

That hook ships **inside the package**, and Chocolatey runs the copy belonging
to the version you are upgrading *from*. Upgrading from a release older than the
one that introduced it, stop the service yourself first:

```powershell
Stop-Service runnyd     # ends any running job
choco upgrade runny
Start-Service runnyd
```

**`runnyctl upgrade-daemon` is darwin-only and refuses here**, before draining
anything. It exists for Homebrew's shape, where a newer binary sits at a stable
opt symlink while the old process still runs, so the daemon can drain and
respawn onto it. No Windows package manager produces that state — a running
executable cannot be replaced in place — so there is nothing to respawn onto,
and the honest answer is a refusal pointing here rather than a config reload
dressed up as a binary upgrade.

There is no winget package. It was tried and dropped (ADR-0010): winget
installs portable packages under `%LOCALAPPDATA%` — the wrong home for a
machine service — refuses to replace a running executable, offers no hook to
stop a service before swapping its binary, and will not let an administrator
uninstall a user-scope package at all.

`runnyctl install-daemon`/`uninstall-daemon` are the same commands on Windows,
run from an **elevated** prompt instead of via `sudo`. `--config` behaves the
same; `--operator` does not — it must name the account running the elevated
command (or be omitted), since staging writes the config/key using that
process's own access, and the home's ACL grants only the service account and
the named operator. A different `--operator` fails immediately with
`AccessDenied` rather than being silently accepted. The daemon runs under the
Windows Service Control Manager as a service named `runnyd` (`sc.exe query
runnyd`), using a virtual service account (`NT SERVICE\runnyd`) in place of
darwin's dedicated `_runny` account — nothing to create or reuse, its SID
derives deterministically from the service name. The home is
`C:\ProgramData\runny`, with an ACL granting the service account and your
operator account Modify (Windows ownership confers no implicit access, unlike
POSIX owner bits). Both entries inherit here, and nothing below the home is
protected — Windows keeps a non-protected child in sync with the home in both
directions, so a revoke against the home reaches every artifact, and artifacts
stay readable without the mode-based arrangement darwin needs. The daemon log is
`C:\ProgramData\runny\logs\runnyd.log`; startup errors and crash output go to
`service.err.log` in the same folder. A failed service is restarted by
the SCM's recovery policy, the same role KeepAlive plays on darwin.
`uninstall-daemon` stops the service, deletes it, and removes the home — unlike
darwin, nothing is kept for reinstall, since the service account has no uid to
keep stable.

A configured pool provisions Linux **or Windows** guests (arch matching the
host's own — `amd64` on the amd64 Windows hosts both have been validated on)
via bare Hyper-V compute systems (ADR-0026) — no `tart` binary, no classic Hyper-V VM. **A running guest
does not show up in `Get-VM` or Hyper-V Manager**: bare compute systems bypass
`vmms` entirely, so the operator-visible artifact is a `vmwp.exe` worker
process per guest (`Get-Process vmwp`), not a `VM` object. The Default Switch
must exist (Hyper-V's default install creates it) and have headroom in its
endpoint pool for concurrent slots.

## The Runny app and the command-line tool

The `Runny.app` bundle carries signed copies of `runnyd` and `runnyctl`. The app
is non-privileged (ADR-0023): it does **not** install `runnyctl` to a system path.
Get `runnyctl` on your PATH via the Homebrew tap formula, the Homebrew cask
(`brew install --cask bojanrajkovic/tap/runny-app`), or run it from inside the bundle
(`/Applications/Runny.app/Contents/MacOS/runnyctl`) — it is the same build as the
bundled daemon.

The app **installs and manages the daemon** as a per-user LaunchAgent —
the desktop-GUI install channel. From a copy of Runny in `/Applications`:

- **Settings → Daemon → "Start runnyd at login"** registers the bundled `runnyd`
  via `SMAppService` (one confirmation names the launchd label). The first guest
  boot raises the **Local Network** prompt; the app surfaces a grant card
  proactively if the grant is missing or pending, *before* a guest dial fails (the
  per-user agent is subject to that one-time prompt — see "Why this is not just
  `launchctl load`" above).
- A **Start** affordance appears in the menu bar and main window when the agent is
  installed but the daemon isn't running.
- After upgrading the app to a newer build, **"Update Daemon"** drains running
  jobs, then restarts onto the freshly-bundled binary (a `runnyctl reload --wait`
  by another name).
- Toggling it off uninstalls the agent; mid-job it warns that the running job is
  abandoned.

Install requires Runny in `/Applications` (a translocated or `~/Downloads` launch
is refused, recoverably). **The two channels split by audience:** the app is the
**desktop-GUI** install path (a per-user agent in your login session); `sudo
runnyctl install-daemon` is the **headless-fleet** path (a non-root system
LaunchDaemon). The app installs its per-user agent only when no system daemon is
present. If a system LaunchDaemon is already installed, the app observes it (status
streams normally as a sibling client over the same socket) and shows an observer
banner pointing at `runnyctl uninstall-daemon` instead of offering the install
toggle. The app is non-privileged — it never installs, updates, or removes the
system daemon (that is `runnyctl`'s job, raising no admin prompt; see ADR-0023).
A hand-run or leftover runnyd converges via the single-instance flock and does not
require manual cleanup. A bundled `runnyctl` on PATH can lag a `brew`-upgraded
`runnyd`; when it does, `runnyctl` prints a one-line version-skew warning to stderr
before its output (warn, never refuse).

## Applying config changes

runnyd reads its `config.yaml` once, at startup. The canonical way to change it
— desktop or headless — is `runnyctl edit-config`: `visudo` semantics for the
resolved home's config.

```sh
runnyctl edit-config
```

It opens the resolved home's `config.yaml` (system home if one exists, else
`~/.runny`) in `$VISUAL`/`$EDITOR` (falling back to `vi` on macOS/Linux,
`notepad.exe` on Windows), seeding a fresh
skeleton if none exists yet. On save it runs `runnyd -test-config` against your
edit: an **error** reopens the editor with your changes intact (nothing is ever
discarded over a typo); a **warning** asks to confirm before applying; **ok**
proceeds straight through. Once validated it atomically replaces the on-disk
file and, if the daemon is running, drives the same validated reload as
`runnyctl reload` below (if it isn't running yet — e.g. a headless home just
staged by `install-daemon --config`'s next config edit — it reports "applies on
next start"). No `sudo` is needed for a system daemon's home either: the file is
read and written **by the daemon**, on your behalf, so you need no access to it
at all — and it stays daemon-owned no matter which operator edited it. With the
daemon stopped, `edit-config` falls back to reading the file directly, which
succeeds only if you own it; otherwise re-stage with `sudo runnyctl
install-daemon --config`.

Editing the file directly (any editor, not through `edit-config`) works on a
per-user home, followed by an explicit apply:

```sh
# edit config.yaml, then:
runnyctl reload --reason "why"
# or, unix muscle memory (same validated path, verdict in the daemon log):
launchctl kill SIGHUP gui/$(id -u)/com.coderinserepeat.runnyd
```

What happens (ADR-0014, config reload):

- **Validation first.** The reload re-runs every startup check against the
  new file (parse, GitHub client construction per pool, the full doctor
  suite). If the respawned daemon would refuse to start, the reload is
  refused with the failing checks and the running daemon is untouched.
- **Drain, then respawn.** On acceptance every slot drains to a stable
  idle — **running jobs finish first** — then runnyd exits and launchd
  (KeepAlive, which is load-bearing here as for the wedge restart)
  cold-starts it on the new config. `runnyctl status`/`watch` show a
  `DRAINING` banner with the reason for the drain and the slots that haven't
  finished. The reload waits until every running job finishes or reaches
  `limits.max_job_duration`. To end a job sooner, run `runnyctl recycle <slot>
  --force`.
- **Operator pauses do not survive the respawn.** Pause is in-memory; the
  acceptance output lists any paused slots, and a `runnyctl pause` issued
  mid-drain warns about it.
- **Don't re-edit the file mid-drain.** If the edited file still parses,
  the respawn validates and loads it (a hash-change WARN lands in the
  daemon log); if it no longer parses, the drained daemon **holds** — it
  refuses to exit onto a file the respawn would refuse, keeps serving
  status with the hold annotation, and periodically revalidates, so fixing
  the file is sufficient.
- `runnyctl doctor` includes a `config-drift` check, so "the file differs
  from the running config" is visible before anyone wonders why behavior
  doesn't match it.

A foreground `runnyd` (no launchd) exits after the drain with
`restarting after drain: …` and stays down — the respawn is launchd's job.
If you close the terminal, a foreground runnyd receives SIGHUP and lets running
jobs finish before it exits. Ctrl-C (SIGINT) and SIGTERM end any running job.

## Stopping or restarting the daemon

Stopping the daemon ends any running job. Each of these stops it:

- `launchctl bootout`
- `Stop-Service`
- `choco upgrade`
- `runnyctl uninstall-daemon`
- turning the daemon off in the Runny app

`runnyctl reload` and `runnyctl upgrade-daemon` wait for running jobs to finish,
so use them when you can. If you have to stop the daemon, let its slots finish
first. Each slot runs one guest at a time. To list the slots, run `runnyctl
status`.

1. Run `runnyctl pause <slot>` for every slot. A paused slot finishes its current
   job, destroys the guest, and doesn't start another guest.
2. A paused slot that has already started a guest can still accept one job. To
   prevent that, run `runnyctl recycle <slot>` for each slot that isn't running a
   job. If `recycle` returns an error because a job has started, let that job
   finish.
3. Wait until `runnyctl status` shows `BACKOFF*` for every slot. The `*` means
   that the slot is paused.
4. Run the command for your installation.

For a macOS system daemon:

```sh
# Restart
sudo launchctl kickstart -k system/com.coderinserepeat.runnyd

# Stop, then start again later
sudo launchctl bootout system/com.coderinserepeat.runnyd
sudo launchctl bootstrap system /Library/LaunchDaemons/com.coderinserepeat.runnyd.plist
```

For a macOS per-user agent, turn the daemon off and on in the Runny app's
Settings pane.

For a Windows service, from an elevated prompt:

```powershell
# Restart
Restart-Service runnyd

# Stop, then start again later
Stop-Service runnyd
Start-Service runnyd
```

A restart clears every pause, so the slots start accepting jobs again.

## Upgrading the daemon binary (headless)

A `brew upgrade` (or any re-install) updates the on-disk `runnyd`, but the
**running** daemon is still the old binary until something drains and respawns
it. On a headless host there's no GUI "Update Daemon" button, so the CLI does it:

```sh
brew upgrade runny        # delivers the new binary
sudo runnyctl upgrade-daemon
```

`upgrade-daemon` gates the update on the **new** binary validating the in-place
config — it execs the on-disk `runnyd -test-config ~/.runny/config.yaml` (local
checks only, no network) and reads the JSON verdict:

- **OK** → it issues the drain-gated reload (running jobs finish first, then
  launchd cold-starts the new binary), the same path as `runnyctl reload --wait`.
- **Warn** → it prints the warnings and refuses unless you pass `--force`; the
  upgrade still works, the config just has a soft footgun (e.g. an aggregate
  resource overcommit or a too-short deadline).
- **Error** → it prints the incompatibility and refuses; `--force` does **not**
  override a hard error. This is the case the gate exists for: a schema change
  the new binary rejects is blocked here instead of crash-looping the respawn
  under launchd KeepAlive.

`upgrade-daemon` uses a dedicated `UpgradeReload` RPC rather than the plain
`Reload`. This lets the running daemon accept a **forward-only config edit** — a
new or renamed key the new `runnyd` accepts but the old strict parser rejects.
When the running binary's own parser refuses the file, `upgrade-daemon` asks the
respawn target (the binary launchd would actually exec, re-resolved from the
plist symlink now) whether it accepts the config; if the target accepts, the
drain proceeds. If the symlink still points at the old binary (i.e. `brew
upgrade` ran but the symlink wasn't updated), the target also refuses and the
upgrade is blocked — no crash-loop is possible. A pre-feature running daemon
returns `Unimplemented`, which `upgrade-daemon` surfaces as a clear message to
run `runnyctl reload --wait` instead.

The daemon never self-upgrades — the restart is launchd's, triggered by the
operator. brew owns the binary delivery, so `upgrade-daemon` only validates and
reloads — there is no binary re-stage step.

You don't have to remember to check: when the running daemon's version lags the
installed `runnyctl` (the state a `brew upgrade` leaves until you reload), every
`runnyctl` command — including `runnyctl doctor` — prints a one-line hint first:
`a newer runnyd is available … — run runnyctl upgrade-daemon`. It's the existing
version-skew warning, pointed at the actionable verb in the daemon-behind
direction (a daemon *ahead* of the CLI still reads as "upgrade the lagging
install" instead).

## Troubleshooting: Local Network permission

Symptom: every cycle dies at `AWAIT_SSH` with `connect: no route to host`,
and the daemon never provisions a VM. Confirm with `runnyctl doctor` while a
guest is booting — it must show `local-network ok`. (Use `runnyctl doctor`,
which asks the *running daemon*; `runnyd -doctor` probes from your shell,
which over SSH inherits sshd's exemption and will say `ok` even when the
daemon is denied.)

If `local-network` is not ok:

1. Open **System Settings → Privacy & Security → Local Network**. If `runnyd`
   is listed, enable it, then restart the daemon. For a system daemon, run `sudo
   launchctl kickstart -k system/com.coderinserepeat.runnyd`. For a per-user
   agent, turn the daemon off and on again in the Runny app's Settings pane.
2. If it is not listed, the daemon has never run where macOS could ask. For a
   per-user agent, the Runny app surfaces a grant card proactively when the
   grant is missing — open the app from a terminal **in the GUI session** (not
   over SSH, not inside tmux/screen) so the prompt can render, and accept the
   **"runnyd would like to find and connect to devices on your local network"**
   dialog. For a system daemon the grant is automatic (a launchd-started daemon
   of any uid is auto-allowed); if `local-network` is failing under a system
   daemon, revisit whether the daemon is actually running as `_runny` under
   launchd (`runnyctl doctor` and `sudo launchctl list com.coderinserepeat.runnyd`).
3. To isolate the permission from other network problems: run `runnyd` in the
   foreground of an interactive SSH session (it prints its log to the terminal
   there, in addition to the log file). That context is exempt — if guests
   provision there but not under the LaunchAgent, the permission is the problem.

## Troubleshooting: SSH into a guest

Use `runnyctl debug`, which installs your public key in the guest and opens an
SSH session:

```sh
runnyctl debug <slot>
```

By default, the command installs `~/.ssh/id_ed25519.pub`. To use another key, pass
its path with `--pubkey`. What happens next depends on the slot's state in
`runnyctl status`:

- **`LISTENING`** (waiting for a job): the slot stops accepting jobs, and runnyd
  keeps the guest running so you can use it.
- **`JOB`** (running a job): the job finishes first, and then runnyd keeps the
  guest running. The cycle record includes your key's fingerprint, because the
  key was in the guest during the job.
- **`DEBUG`** (kept running by an earlier `runnyctl debug`): running the command
  again extends the time that the guest stays up.

The command fails in any other state.

The hold is the time that runnyd keeps the guest running for you. Set it with
`--hold`, such as `--hold 30m`. The default is `limits.max_debug_hold`. When the
hold ends, runnyd destroys the guest. To end it sooner, run `runnyctl recycle
<slot> --force`.

macOS runs at most two macOS guests at a time, and a held guest counts as one.
Its slot can't take jobs until the hold ends.

Password SSH fails with `Permission denied` by default, because runnyd turns off
password login in each guest. See [security.md](security.md) "Guest access".

## Migrating from another runner manager

On a host already serving runners through something else:

1. Install runnyd and write `config.yaml` with the equivalent pool(s). Keep
   the old manager's launchd plist on disk for rollback.
2. `runnyd -doctor` — every check green, including `runner-perm:` and (with a
   guest up) `local-network`.
3. Stop the old manager (`launchctl bootout` its job; do not delete its plist
   yet) so the two don't contend for the macOS guest cap.
4. Start runnyd, confirm its runners show **online** in the GitHub runner list.
5. **Soak:** watch a few real jobs run end to end (pull → boot → provision →
   JIT-register → run → teardown), and `runnyctl why` any failures, with the
   old manager's plist staged for rollback.
6. Once satisfied, permanently disable the old manager's launchd job and
   archive its plist.

### Rollback

Stop runnyd (toggle the daemon off in the Runny app, or `sudo runnyctl
uninstall-daemon` for a system install), then re-bootstrap the old manager's
plist. runnyd leaves no durable state that interferes — `~/.runny/vms` is swept
on every start, and JIT runner registrations self-remove or are swept on the
next cold start.
