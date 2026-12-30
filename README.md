<img src="apps/Runny/Resources/AppIcon.xcassets/AppIcon.appiconset/icon_128.png" width="128" align="right" alt="Runny app icon">

# runny

[![codecov](https://codecov.io/gh/bojanrajkovic/runny/branch/main/graph/badge.svg)](https://codecov.io/gh/bojanrajkovic/runny)

runny runs GitHub Actions jobs on your own computers. Each job gets a new virtual machine, and runny destroys the machine when the job ends.

| Host | Guests | Uses |
| --- | --- | --- |
| macOS 15 or later, on Apple Silicon | macOS and Linux | Apple's Virtualization framework |
| Windows Pro or Enterprise | Linux and Windows | Hyper-V |

runny uses the same image format as [tart](https://github.com/cirruslabs/tart), so you can use tart images without installing tart.

**runny limits every wait and records every failure.** We built runny because our last runner manager could stop taking jobs without telling anyone. When a guest breaks, runny records why, destroys it, and starts another.

## Get started

- [Set up a Mac](docs/onboarding.md)
- [Set up a Windows computer](docs/onboarding-windows.md)

## What you get

- **`runnyd`** is the daemon that runs the virtual machines.
- **`runnyctl`** is the command-line tool. It shows status and logs, explains failures, and changes the config.
- **Runny** is a macOS menu bar app. It shows the same status and logs, and can install the daemon and start it when you log in.

## Documentation

| Page | What it covers |
| --- | --- |
| [Running runny](docs/deploy.md) | Configuration, upgrades, telemetry, and troubleshooting |
| [Security](docs/security.md) | What runny protects, and what it doesn't |
| [How runnyd works](docs/architecture/runnyd.md) | The job cycle, failures, and restarts |
| [How the Runny app works](docs/architecture/runny-app.md) | Connection states and updates |
| [Decision records](docs/architecture-decisions/) | Why runny works this way |
| [Contributing](CONTRIBUTING.md) | Building, testing, and releasing |

## License

MIT. See [LICENSE](LICENSE).
