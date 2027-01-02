# Running runny

This page covers installation details, configuration, upgrades, and troubleshooting. To set up your first host, follow the guide for [macOS](onboarding.md) or [Windows](onboarding-windows.md).

runny stores its config, images, logs, and a record of each job cycle in one folder, which this page calls the runny folder.

| Installation | Runny folder | Runs as |
| --- | --- | --- |
| macOS system daemon (headless) | `/Library/Application Support/runny` | `_runny` |
| macOS per-user agent (desktop), installed by `runnyctl install-daemon --user` | `~/.runny` | you |
| Windows service | `C:\ProgramData\runny` | `NT SERVICE\runnyd` |

You can't move the runny folder. If `/Library/Application Support/runny` or `C:\ProgramData\runny` exists, `runnyctl` always uses it, even when the system daemon is stopped. On macOS, keep the whole folder on one APFS volume. runny clones disk images, and macOS can't clone a file to another volume.

The daemon writes its log to `logs/runnyd.log` in the runny folder. If the daemon doesn't start, read `logs/launchd.err.log` for a macOS daemon that `runnyctl` installed, or `logs\service.err.log` on Windows.

## Configuration

The daemon reads `config.yaml` when it starts. [Changing the config](#changing-the-config) explains how to edit it safely, and the [macOS guide](onboarding.md#3-write-the-config) has a minimal example.

Put this line at the top of the file, so that editors with YAML Language Server support can complete settings and mark mistakes:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/bojanrajkovic/runny/main/tools/configschema/config.schema.json
```

The schema doesn't cover every rule, such as the macOS limit of two macOS guests at a time. The daemon checks the rest when it loads the file.

Use an absolute path for `private_key_path`, because the daemon doesn't expand `~` or `$HOME`. Only `runnyctl install-daemon --config` accepts a `~/` or relative path, because it copies the key into the runny folder and updates the path. The install fails if two pools use different key files with the same file name. Names that differ only in case count as the same.

### Time limits and retention

Every setting below is optional. Put the `limits`, `deadlines`, and `retention` sections at the top level of `config.yaml`, beside `pools`. Durations are strings such as `90s` or `2h`. For example, if your jobs run longer than two hours, raise the job limit:

```yaml
limits:
  max_job_duration: 4h
```

The daemon runs guests in slots, and each slot runs one guest at a time. In one cycle, a slot starts a guest, runs one job, and destroys the guest. Each `deadlines` setting limits one step of the cycle. If a step reaches its limit, the cycle fails, and the daemon destroys the guest and tries again.

| Setting | Default | What it controls |
| --- | --- | --- |
| `limits.max_job_duration` | `2h` | How long a job can run before runnyd ends it and destroys the guest |
| `limits.max_idle` | `24h` | How long a runner waits for a job before runnyd replaces the runner. The replacement uses the latest version of the pool's image. |
| `limits.max_debug_hold` | `2h` | The longest time that `runnyctl debug` can keep a guest running. This is also the default for `--hold`. |
| `limits.backoff_base` | `5s` | The first wait after a failed cycle. The wait doubles after each consecutive failure. |
| `limits.backoff_cap` | `5m` | The longest wait after a failed cycle |
| `limits.reconcile_interval` | `60s` | How often an idle slot checks that its runner is still registered with GitHub |
| `deadlines.resolve` | `60s` | Looking up the current image and runner versions |
| `deadlines.pull_stall` | `3m` | How long a download can go without receiving data. The total download time is unlimited. |
| `deadlines.clone` | `10s` | Cloning the image's disk |
| `deadlines.boot` | `30s` | Starting the guest |
| `deadlines.await_ip` | `60s` | Waiting for the guest's IP address |
| `deadlines.await_ssh` | `90s` | Waiting for the guest to accept SSH connections |
| `deadlines.secure_ssh` | `15s` | Switching the guest from password login to an SSH key that runnyd generates for it |
| `deadlines.mint_jit` | `30s` | Getting a runner config from GitHub |
| `deadlines.provision` | `180s` | Installing and starting the runner in the guest |
| `deadlines.teardown` | `60s` | Destroying the guest. If the guest won't stop, runnyd waits for the other slots to finish their jobs, then restarts. |
| `retention.cycles_per_slot` | `50` | How many cycle records to keep for each slot |
| `retention.max_age` | `720h` | How long to keep a cycle record |

### Pulling from a private registry

runny reads registry credentials from a Docker config file:

| Installation | File |
| --- | --- |
| System daemon or Windows service | `docker/config.json` in the runny folder |
| Per-user agent | `~/.docker/config.json` |

To use another folder, set `DOCKER_CONFIG` in the daemon's environment.

Write the username and password into the file yourself. Docker can store passwords through a separate program, called a credential helper, but runny doesn't support those. On a Mac, `docker login` uses one to put the password in your keychain, so its file doesn't work for runny. This example is for a macOS system daemon:

```sh
D="/Library/Application Support/runny/docker"
mkdir -p "$D"
printf '{"auths":{"registry.example.com":{"auth":"%s"}}}\n' \
    "$(printf 'USERNAME:TOKEN' | base64)" > "$D/config.json"
chmod 600 "$D/config.json"
```

The registry name must match the one in `image:` exactly, including any port. Leave out `https://` and any trailing slash.

For the daemon, create a registry account that can only pull images. To change the account's token, edit the file. The next pull uses the new token, so you don't need to restart or reload the daemon.

If runny can't read the file, or if the registry's entry uses a credential helper, runny logs a warning and pulls without credentials. If a private pull fails with `401`, look for that warning in the daemon's log. If there's no warning, check that the file exists and that its registry name matches the one in `image:`.

### Copying images from tart or another computer

An image can be larger than 80 GB. If the registry is slow, or if tart already downloaded the image, you can copy the image into the runny folder instead of downloading it.

runny stores each image in `<runny folder>/images/<image>/<digest>/`. `<image>` is the image name without its tag, with every `/` changed to `_`. `<digest>` looks like `sha256-4f5a…`. For example, `ghcr.io/cirruslabs/macos-sequoia-xcode:latest` is in `ghcr.io_cirruslabs_macos-sequoia-xcode`.

- **From tart on the same Mac:** find the image in tart's cache, under `~/.tart/cache/OCIs/`. Use `cp -c` to clone its `config.json`, `disk.img`, and `nvram.bin` into the `<digest>` folder. The clone shares disk space with the original.
- **From another computer:** run `go run ./tools/seedpull <image> <folder>` in a checkout of this repository on a computer with a fast connection. Linux works too. Then use `rsync` to copy the contents of `<folder>/images/` into `<runny folder>/images/`.

Before you copy the files, run `runnyctl pause <slot>` for each slot that uses the image, so that the daemon doesn't download it at the same time. If a slot is already downloading the image, also run `runnyctl recycle <slot>`, because a pause doesn't stop a download. Resume the slots with `runnyctl resume <slot>` when you finish.

For a system daemon, copy the files with `sudo`, then change their owner:

```sh
sudo chown -R _runny "/Library/Application Support/runny/images"
```

### Enabling OTLP telemetry

runnyd can send traces and metrics to an OpenTelemetry collector over OTLP, the OpenTelemetry protocol. To turn this on, set an endpoint:

```yaml
observability:
  otlp:
    endpoint: https://collector.example:4317   # http:// turns off TLS
    metrics_interval: 60s                      # optional, default 60s
    headers:                                   # optional
      x-honeycomb-team: ${env:HONEYCOMB_API_KEY}
```

A header can use an environment variable, written as `${env:NAME}`. If the variable isn't set, the daemon rejects the config. launchd and the Windows Service Control Manager don't pass your shell's variables to the daemon, so for an installed daemon it's easier to write the key into `config.yaml`. Only the daemon's account, the operators, and administrators can open the runny folder, so other users can't read the key.

[How runnyd works](architecture/runnyd.md#telemetry) explains how to read the traces. Comments in `internal/telemetry/metrics.go` describe each metric.

Two things can go wrong when the metrics reach Prometheus:

- **Series from different hosts can merge.** The metric labels include the pool and slot, but the host appears only in the resource attributes `service.instance.id` and `host.name`. If several hosts report to one backend, configure the collector to copy `service.instance.id` to a label.
- **Histograms can go missing.** runnyd sends exponential histograms, which Prometheus stores as native histograms. Turn on native histograms in Prometheus, and query each histogram by its plain name, such as `runny_job_duration_seconds`, without `_bucket`.

#### Querying the metrics

```promql
# Number of slots in each state.
sum by (pool, state) (runny_slot_state)

# Fraction of a pool's slots that are running a job.
sum by (pool) (runny_slot_state{state="JOB"})
  / count by (pool) (count by (pool, slot) (runny_slot_state))

# Jobs per second, and the 95th percentile of job duration.
sum by (pool) (rate(runny_job_count_total[15m]))
histogram_quantile(0.95, sum by (pool) (rate(runny_job_duration_seconds[1h])))

# Fraction of cycles that failed. A debug hold that runs out also counts as a failure.
sum by (pool) (rate(runny_cycle_count_total{ending=~"failure|wedge"}[1h]))
  / sum by (pool) (rate(runny_cycle_count_total[1h]))

# Duration of failed cycles, except those that a recycle, the idle limit, or a daemon shutdown ended.
histogram_quantile(0.95, sum by (pool) (
  rate(runny_cycle_duration_seconds{result="failure",ending!~"shutdown|recycle|max_idle"}[6h])))

# How long each slot has been in its current state. Alert on this to find stuck slots.
time() - runny_slot_state_entered_time_seconds

# Slots whose guest won't stop, and slots that someone paused.
runny_slot_wedged == 1
runny_slot_paused == 1

# Free disk space. The series disappears if runnyd can't read the disk, so alert on absent() too.
runny_home_disk_free_bytes

# Failed image pulls, and the 95th percentile of pull time. A pull that several slots share counts once.
histogram_count(sum(increase(runny_image_pull_duration_seconds{outcome="error"}[6h])))
histogram_quantile(0.95, sum(rate(runny_image_pull_duration_seconds[6h])))

# Pull speed in bytes per second.
histogram_sum(sum(rate(runny_image_pull_bytes[6h])))
  / histogram_sum(sum(rate(runny_image_pull_duration_seconds[6h])))

# Runner downloads. Cached runners don't count, so a steady rate means that the cache isn't working.
histogram_count(sum(rate(runny_runner_tarball_download_duration_seconds[6h])))
```

To see how long cycles waited for pulls, use `runny_action_duration_seconds{action="wait-for-pull"}`. Several cycles can wait for the same pull, and this metric records each wait. Don't add it to the pull metrics.

## Installing the service

The Homebrew packages `runny` and `runny-beta` conflict with each other. To switch, uninstall one before you install the other. `runny-beta` contains pre-release builds.

### Headless system daemon

`install-daemon` sets up the daemon on a Mac where nobody logs in:

```sh
brew install bojanrajkovic/tap/runny
sudo runnyctl install-daemon --config ./config.yaml
runnyctl doctor
```

It creates the `_runny` account and the runny folder, and gives your account access to the folder. It then copies in your config and the GitHub App private keys that the config refers to, checks the result, and starts the daemon. If the check fails, fix your copy of the config and run the command again.

By default, only your account can control the daemon without `sudo`. An account that can control the daemon is called an [operator](security.md#who-can-control-the-daemon). To choose the operators yourself, pass `--operator` once for each account:

```sh
sudo runnyctl install-daemon --config ./config.yaml --operator alice --operator bob
```

- **The first operator owns the installed config and private keys.** In the config, `~` means that account's home folder.
- **Installing again replaces the list of operators,** so name every operator each time. It also restarts the daemon, and the restart ends any running job.
- **Anyone who can use `sudo` can control the daemon** with `sudo runnyctl`, even if they aren't an operator.

If you leave out `--config` on a Mac that doesn't have a runny config yet, the daemon exits, and launchd keeps restarting it. To add a config, run the command again with `--config`.

To install a `runnyd` and `runnyctl` that you built from a checkout, use the script:

```sh
sudo RUNNYD=$(pwd)/bazel-bin/cmd/runnyd/runnyd_/runnyd \
     RUNNYCTL=$(pwd)/bazel-bin/cmd/runnyctl/runnyctl_/runnyctl \
     ./tools/deploy/install-system.sh
```

The script passes its arguments to `install-daemon`, so you can add `--config ./config.yaml` and `--operator` after the script's name. With no `--operator`, your account is the only operator. With no `--config`, run `sudo /usr/local/libexec/runny/runnyctl install-daemon --config ./config.yaml` next on a new Mac.

**`sudo runnyctl uninstall-daemon` deletes the whole runny folder,** including the config and the GitHub App private key. Back up `config.yaml` first if you want to keep it. The command keeps the `_runny` account for a later install. [ADR-0020](architecture-decisions/0020-headless-system-daemon.md) explains why it deletes the folder.

### Per-user agent

`install-daemon --user` installs a daemon that runs as you while you're logged in to the Mac. Log in at the Mac's desktop, and run these commands without `sudo`:

```sh
brew install bojanrajkovic/tap/runny
runnyctl install-daemon --user
```

Then add your config:

1. Copy the GitHub App private key into `~/.runny`.
2. Write `~/.runny/config.yaml`. You can't combine `--user` with `--config`, so create this file yourself.
3. Run `runnyctl doctor` to check the result.

Until the config is valid, the daemon exits, and launchd keeps restarting it. When the first guest starts, macOS asks whether `runnyd` can find devices on your local network. Allow it, because runnyd connects to its guests over that network.

`install-daemon --user` stops with an error in two cases:

- **`/Library/Application Support/runny` exists.** While that folder exists, `runnyctl` connects only to the system daemon.
- **Another program already installed an agent for `runnyd`.** The error message explains how to remove that agent.

To remove the agent, run `runnyctl uninstall-daemon --user`. The command ends any running job, but it keeps `~/.runny`. It removes only an agent that `runnyctl` installed, so an agent that another program installed keeps running.

### Windows

Run `runnyctl install-daemon` from an elevated prompt. Windows differs from macOS in these ways:

- **`--operator` accepts only the account that runs the command,** so you can leave it out. Any other account fails with an access error. To add another operator, have that person run `install-daemon` from their own elevated prompt. Installing again restarts the daemon and ends any running job.
- **Installing again keeps the earlier operators.** To remove one, run `icacls C:\ProgramData\runny /remove:g <account>` from an elevated prompt. For details, see [Who can control the daemon](security.md#who-can-control-the-daemon).
- **`uninstall-daemon` removes the account too.** `NT SERVICE\runnyd` exists only as part of the service.
- **Guests don't appear in `Get-VM` or Hyper-V Manager,** because runny doesn't use the Windows service behind those tools. To see what each guest is doing, run `runnyctl status`. To list the guests' processes, run `Get-Process vmwp`.

## Changing the config

```sh
runnyctl edit-config
```

This opens the config in `$VISUAL` or `$EDITOR`. If neither is set, it uses `vi` on macOS and Notepad on Windows. When you save the file and close the editor, `runnyctl` checks your changes. If there's an error, it opens the editor again. If there's a warning, it asks for confirmation. It then updates `config.yaml` and reloads the daemon.

The daemon reads and writes the file for you, so you usually don't need `sudo`. On macOS, use `sudo` if another operator owns the GitHub App private key, because the check has to read the key too.

If the system daemon is stopped, `edit-config` may not have permission to read the file. In that case, run `install-daemon --config` again with a complete config. On macOS, this also [replaces the list of operators](security.md#who-can-control-the-daemon).

For a per-user agent, you can also edit `~/.runny/config.yaml` yourself and then apply it:

```sh
runnyctl reload --reason "raise the job limit"
```

A reload checks the new config first. If any check fails, the daemon keeps running with the old config. If they all pass, running jobs finish, and then the daemon restarts. `runnyctl status` shows `DRAINING` and the slots that are still busy.

- **A reload can take as long as your longest job.** To end a job sooner, run `runnyctl recycle <slot> --force`.
- **Paused slots start again after the restart.** Pause them again if you still need to.
- **Don't edit the file again during a reload.** If your edit has an error, the daemon stays up with every slot paused until you fix the file.
- **`runnyctl doctor` shows unapplied changes.** Its `config-drift` check fails when the file differs from the config that the daemon is using.

If you run `runnyd` in a terminal, nothing restarts it after a reload. If you close the terminal, `runnyd` waits for running jobs and then exits. If you press Ctrl-C, running jobs end immediately.

## Stopping or restarting the daemon

Stopping the daemon ends any running job. Each of these stops the daemon:

- `launchctl bootout`
- `Stop-Service`
- `choco upgrade`
- `runnyctl uninstall-daemon`, with or without `--user`

`runnyctl reload` and `runnyctl upgrade-daemon` wait for running jobs to finish, so use them when you can. If you have to stop the daemon, let its slots finish first. To list the slots, run `runnyctl status`.

1. Run `runnyctl pause <slot>` for every slot. A paused slot finishes its current job, destroys the guest, and then waits.
2. Run `runnyctl recycle <slot>` for each slot that isn't running a job. Otherwise, a slot that already started a guest can still accept one job. If `recycle` returns an error because a job has started, let that job finish.
3. Wait until `runnyctl status` shows `BACKOFF*` for every slot. The `*` means that the slot is paused.
4. Run the command for your installation.

For a macOS system daemon:

```sh
# Restart
sudo launchctl kickstart -k system/com.coderinserepeat.runnyd

# Stop, then start again later
sudo launchctl bootout system/com.coderinserepeat.runnyd
sudo launchctl bootstrap system /Library/LaunchDaemons/com.coderinserepeat.runnyd.plist
```

For a macOS per-user agent:

```sh
# Restart
launchctl kickstart -k gui/$(id -u)/com.coderinserepeat.runnyd

# Stop, then start again later
launchctl bootout gui/$(id -u)/com.coderinserepeat.runnyd
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.coderinserepeat.runnyd.plist
```

For a Windows service, from an elevated prompt:

```powershell
# Restart
Restart-Service runnyd

# Stop, then start again later
Stop-Service runnyd
Start-Service runnyd
```

A restart clears every pause, so the slots start accepting jobs again.

## Upgrading the daemon

### macOS system daemon

`brew upgrade` replaces `runnyd` on disk, but the old daemon keeps running. Restart it with `upgrade-daemon`, which waits for running jobs:

```sh
brew upgrade runny
sudo runnyctl upgrade-daemon
```

The command works without `sudo` if your account can read the GitHub App private key. By default, only the first operator can.

`upgrade-daemon` first asks the new `runnyd` to check your config. A warning stops the upgrade unless you add `--force`. An error always stops it. Without this check, a new version that rejects the config would exit and restart in a loop.

The old daemon then checks the config too, so both versions have to accept it. If a release changes which settings runny accepts, the order of the steps depends on the change:

- **To use a setting that only the new version accepts,** run `brew upgrade` and `upgrade-daemon` first. Then add the setting with `runnyctl edit-config`.
- **To drop a setting that the new version rejects,** remove it with `runnyctl edit-config` first. Then run `brew upgrade` and `upgrade-daemon`.

If you add a new setting after `brew upgrade` but before `upgrade-daemon`, the old daemon can't read it. `edit-config` saves the file, then reports that the daemon rejected the reload with a `config-parse` error. `upgrade-daemon` fails with the same error. To fix this, remove the setting with `edit-config`. The daemon accepts that change and restarts as the new version. Then add the setting again.

Until you upgrade the daemon, `runnyctl` prints a reminder whenever it connects to an older release.

### macOS per-user agent

Run the same commands as for a system daemon, but without `sudo`:

```sh
brew upgrade runny
runnyctl upgrade-daemon
```

`upgrade-daemon` checks the config and waits for running jobs, as [macOS system daemon](#macos-system-daemon) describes.

### Windows service

**`choco upgrade` ends any running job.** First, let the slots finish, as [Stopping or restarting the daemon](#stopping-or-restarting-the-daemon) describes. Then upgrade from an elevated prompt:

```powershell
choco upgrade runny
```

The package stops the service and replaces the programs. If the service was running before, the package then asks the new `runnyd` to check your config, prints any problem, and starts the service. It starts the service even if the check fails.

If you installed runny from a `.zip` file, run `Stop-Service runnyd` before you replace the files and `Start-Service runnyd` afterward.

`runnyctl upgrade-daemon` doesn't work on Windows, because Windows can't replace a program while it's running. [ADR-0010](architecture-decisions/0010-release-engineering.md#upgrades-on-windows) has the details.

## Troubleshooting: Local Network permission

macOS controls which programs can reach the local network, and runnyd reaches its guests over that network. If runnyd doesn't have permission, every cycle fails in `AWAIT_SSH` with `connect: no route to host`.

Whether macOS asks for permission depends on how runnyd started:

| How runnyd started | Permission |
| --- | --- |
| By launchd, as a system daemon | macOS grants it automatically. |
| By launchd, as a per-user agent | macOS asks once, on the Mac's desktop. |
| In an SSH session | macOS grants it automatically. |
| In the background, without launchd | macOS denies it and shows no message. |

To check the permission, run `runnyctl doctor` while a guest is starting, and look at `local-network`. Don't use `runnyd -doctor` for this. It tests your shell's access, which can work when the daemon's doesn't.

If the check passes with `unconfirmed`, runnyd couldn't tell whether it has permission. Either no guest has started yet, or the test connection timed out. Run `runnyctl doctor` again while a guest is running.

If the check fails:

- **For a per-user agent,** open **System Settings → Privacy & Security → Local Network** and turn on `runnyd`. Then [restart the agent](#stopping-or-restarting-the-daemon).
- **If `runnyd` isn't in that list,** log in at the Mac's desktop. Run `runnyctl install-daemon --user` there, and accept the prompt when the first guest starts.
- **For a system daemon,** run `sudo launchctl print system/com.coderinserepeat.runnyd` to check that launchd started it.

If it still fails, stop the daemon and run `runnyd -config <path to config.yaml>` in an SSH session, with a copy of the config that your account can read. If guests work there, the permission is the problem. If they don't, look for another network problem.

## Troubleshooting: SSH into a guest

Use `runnyctl debug`, which installs your public key in the guest and opens an SSH session:

```sh
runnyctl debug <slot>
```

By default, the command installs `~/.ssh/id_ed25519.pub`. To use another key, pass its path with `--pubkey`. What happens next depends on the slot's state in `runnyctl status`:

- **`LISTENING`** (waiting for a job): the slot stops accepting jobs, and runnyd keeps the guest running so you can use it.
- **`JOB`** (running a job): your session opens while the job is still running. When the job ends, runnyd keeps the guest running. The cycle record lists your key's fingerprint in the job's details, because the key was in the guest during the job.
- **`DEBUG`** (kept running by an earlier `runnyctl debug`): running the command again extends the time that the guest stays up.

The command fails in any other state.

The hold is the time that runnyd keeps the guest running for you. Set it with `--hold`, such as `--hold 30m`. The default is `limits.max_debug_hold`. When the hold ends, runnyd destroys the guest. To end it sooner, run `runnyctl recycle <slot> --force`.

macOS runs at most two macOS guests at a time, including any that you're debugging. The slot can't take jobs until the hold ends.

Logging in with the image's password fails with `Permission denied` by default, because runnyd turns off password login in each guest. [SSH access to guests](security.md#ssh-access-to-guests) explains the setting that controls this.

## Migrating from another runner manager

1. Install runny and write a config with the same pools as the old manager. Don't start the daemon yet.
2. Run `runnyd -doctor -config <path to config.yaml>`, and fix anything that fails.
3. Stop the old manager, because both would compete for the two macOS guests that a Mac can run. Keep its launchd plist so that you can go back.
4. Start the daemon, and check that its runners are online in GitHub.
5. Watch a few jobs finish. If one fails, run `runnyctl why <slot>`.
6. Remove the old manager.

To go back, stop runny as [Stopping or restarting the daemon](#stopping-or-restarting-the-daemon) describes, then load the old manager's plist again. Stopping runny also stops its guests, so the old manager can run two macOS guests again.
