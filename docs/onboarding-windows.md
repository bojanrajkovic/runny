# Getting started on Windows

This guide explains how to install runny on Windows and run your first job. For a Mac, follow [the macOS guide](onboarding.md).

You need:

- Windows Pro or Enterprise, build 17763 or later. Windows Home doesn't include Hyper-V.
- An x64 processor. We also publish an ARM64 `.zip` file, but we haven't tested it.
- An elevated (administrator) PowerShell prompt for steps 1, 3, and 5.

On Windows, runny runs Linux and Windows guests. There's no desktop app, so you manage runny with the `runnyctl` command.

| | Linux guests | Windows guests |
| --- | --- | --- |
| Image | You can use a published image, such as `ghcr.io/cirruslabs/ubuntu-runner-amd64` | You build one, as described in [Windows guest images](#windows-guest-images) |
| Default labels | `[self-hosted, Linux, X64]` | `[self-hosted, Windows, X64]` |
| `guest_env` and `guest_setup` | Supported | Not supported. Put the changes in the image instead. |

Start with Linux guests if you can, because you don't have to build an image for them.

## 1. Turn on Hyper-V

```powershell
Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V -All
```

Restart the computer. Then check that Hyper-V's Default Switch exists, because runny connects every guest to it:

```powershell
Get-VMSwitch -Name 'Default Switch'
```

## 2. Create the GitHub App

Follow [step 1 of the macOS guide](onboarding.md#1-create-the-github-app), which is the same for Windows. You need the App ID and the `.pem` file.

## 3. Install runny

You need Chocolatey 2.4.1 or later:

```powershell
choco source add -n=runny -s=https://bojanrajkovic.github.io/choco-feed/index.json
choco install runny
```

For a pre-release build, add `--pre`. If you don't use Chocolatey, download the Windows `.zip` file from the [Releases](https://github.com/bojanrajkovic/runny/releases) page and extract it to a folder on your `PATH`.

## 4. Write the config

Create a file named `config.yaml` anywhere. The next step copies it to the right place. This config keeps two Linux runners ready for an organization:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/bojanrajkovic/runny/main/tools/configschema/config.schema.json
pools:
  - name: linux
    os: linux
    image: ghcr.io/cirruslabs/ubuntu-runner-amd64:latest
    count: 2
    cpu_cores: 4
    ram_gb: 8
    target:
      org: my-org
    github:
      app_id: 123456
      private_key_path: C:\Users\you\Downloads\runner-app.pem
```

For Windows guests, set `os: windows` and use your own image. [Step 3 of the macOS guide](onboarding.md#3-write-the-config) describes the other settings. The limit of two guests in that section applies only to Mac hosts.

## 5. Start the daemon

From an elevated prompt:

```powershell
runnyctl install-daemon --config .\config.yaml
```

This copies the config and the private key into `C:\ProgramData\runny`, checks them, and starts a Windows service named `runnyd`. If the config has a mistake, the command reports it and doesn't start the service.

Then check that it works:

```powershell
runnyctl doctor    # every check should pass
runnyctl status    # shows what each runner is doing
```

The first start can take a while, because runny downloads the image. When a runner's state is `LISTENING`, GitHub lists the runner as online, and the runner takes the next job that matches its labels. To find out why a runner failed, run `runnyctl why <slot>`. `runnyctl status` lists the slot names.

Guests don't appear in Hyper-V Manager or `Get-VM`. Use `runnyctl status` instead.

## Windows guest images

Use [runny-images](https://github.com/bojanrajkovic/runny-images) to build a Windows Server 2025 image that works with runny. Push the image to a registry, and set `image` to the image's name.

If you build an image another way, it must:

- run an OpenSSH server that runnyd can log in to
- log in to a desktop session automatically, and run a launcher (the program that starts the runner) in that session as a scheduled task

In a Windows guest, runnyd copies in the runner config, and the launcher starts the runner with it. The launcher must:

1. Wait for `C:\actions-runner\.jitconfig`, read the runner config from it, and delete the file.
2. Start the runner with that config, using the `--jitconfig` option.
3. Write the runner's output to `C:\runny\runner.log`.
4. Write the runner's exit code to `C:\runny\runner-exit.txt`.

## Next steps

- [Running runny](deploy.md) covers config changes, telemetry, and troubleshooting. To change the config, use `runnyctl edit-config`.
- [Upgrading on Windows](deploy.md#windows-service) ends running jobs unless you let them finish first.
- Read [Security](security.md) before you run several guests, because guests on a Windows host can reach each other over the network.
- [How runnyd works](architecture/runnyd.md) explains each state that `runnyctl status` shows.
