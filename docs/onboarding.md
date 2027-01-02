# Getting started on macOS

This guide explains how to install runny on a Mac and run your first job. For Windows, follow [the Windows guide](onboarding-windows.md).

You need an Apple Silicon Mac with macOS Sequoia (15.0) or later.

First, choose how to run runny. You can use only one of these on each Mac:

| | Desktop | Headless |
| --- | --- | --- |
| Best for | A Mac that you log in to | A server that nobody logs in to |
| When runny runs | While you're logged in | Always |
| Config folder | `~/.runny/` | `/Library/Application Support/runny/` |
| Name in the other pages | Per-user agent | System daemon |

## 1. Create the GitHub App

runny uses a GitHub App to register its runners.

1. In GitHub, open **Settings → Developer settings → GitHub Apps → New GitHub App**. For an organization's runners, start from the organization's settings.
2. Enter a name and any homepage URL. Under **Webhook**, clear **Active**, because runny doesn't receive webhooks.
3. Under **Permissions**, grant one permission:
   - **For an organization's runners:** under **Organization permissions**, set **Self-hosted runners** to **Read and write**.
   - **For one repository's runners:** under **Repository permissions**, set **Administration** to **Read and write**. This permission also lets the App change the repository's settings, so keep the App's private key secret.
4. Create the App and note its **App ID**. Then generate a private key. Your browser downloads it as a `.pem` file.
5. Select **Install App**, and install it on your organization or repository.

If you add a permission after you install the App, the organization or repository owner has to approve the new permission.

## 2. Install runny

```sh
brew install bojanrajkovic/tap/runny
```

This installs two programs, `runnyd` and `runnyctl`. Step 4 sets up `runnyd` to run as a daemon.

## 3. Write the config

Create a file named `config.yaml`. For a desktop installation, put it in `~/.runny/`. For a headless installation, put the file anywhere, because step 4 copies it to the right place.

This config keeps two macOS runners ready for an organization:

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

A pool is a group of identical runners. The pool's `name` and the digits of its `count` must fit in 20 characters combined, because GitHub limits the length of runner names. Set `private_key_path` to the full path of the `.pem` file. For a desktop installation, move the file to its permanent place first, because the daemon reads it from there.

These are the other settings that you're most likely to change:

| Setting | Default | What it does |
| --- | --- | --- |
| `target` | none | Where runners register. Use `org`, or both `owner` and `repo`. |
| `count` | `1` | How many runners the pool runs at a time. macOS runs at most two macOS guests at a time, across all pools. |
| `labels` | `[self-hosted, macOS, ARM64]` for macOS guests | The labels that a workflow uses in `runs-on`. |
| `cpu_cores`, `ram_gb` | from the image | The number of CPU cores and the memory of each guest. Many images default to 2 cores and 4 GB. |
| `ssh_user`, `ssh_password` | `admin`, `admin` | The username and password of the account in the image. |
| `guest_env` | none | Environment variables for the runner and its jobs, such as `HTTPS_PROXY`. |
| `guest_setup` | none | Shell commands to run in each guest before the runner starts. If a command fails, runny destroys the guest and tries again. |

Don't put secrets in `guest_env` or `guest_setup`, because a job can read them.

By default, runny ends a job after two hours. [Time limits and retention](deploy.md#time-limits-and-retention) lists this limit and the others.

## 4. Start the daemon

**Desktop:** log in at the Mac's desktop, and install the daemon without `sudo`:

```sh
runnyctl install-daemon --user
```

When the first guest starts, macOS asks whether `runnyd` can find devices on your local network. Allow it, because runnyd connects to its guests over that network. [Per-user agent](deploy.md#per-user-agent) has more details.

**Headless:** install the daemon with your config:

```sh
sudo runnyctl install-daemon --config ./config.yaml
```

This copies the config and the private key into `/Library/Application Support/runny`, checks them, and starts the daemon. If the config has a mistake, the command reports it and doesn't start the daemon.

Then check that it works:

```sh
runnyctl doctor    # every check should pass
runnyctl status    # shows what each runner is doing
```

The first start can take a while, because runny downloads the image. When a runner's state is `LISTENING`, GitHub lists the runner as online, and the runner takes the next job that matches its labels. To find out why a runner failed, run `runnyctl why <slot>`. `runnyctl status` lists the slot names.

## 5. Turn on telemetry (optional)

runny can send traces and metrics to an OpenTelemetry collector. [Enabling OTLP telemetry](deploy.md#enabling-otlp-telemetry) shows the settings.

## Next steps

- To change the config, run `runnyctl edit-config`. Running jobs finish before the change takes effect.
- [Running runny](deploy.md) covers upgrades, troubleshooting, and how to stop the daemon without ending running jobs.
- [Security](security.md) explains what runny protects and what it doesn't.
- [How runnyd works](architecture/runnyd.md) explains each state that `runnyctl status` shows.
