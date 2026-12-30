# runny

runny runs each GitHub Actions job in a new virtual machine, then destroys the machine. `runnyd` is the daemon, `runnyctl` is the CLI, and `Runny` is a macOS app. On macOS hosts, runny uses Virtualization.framework to run macOS and Linux guests. On Windows hosts, it uses Hyper-V to run Linux and Windows guests. It reads tart's image format, but doesn't use the tart binary.

Read the `CLAUDE.md` in the directory you're changing. It lists mistakes that the compiler and tests don't catch.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/runnyd`, `cmd/runnyctl` | The daemon and the CLI. |
| `internal/statemachine` | The job cycle: which state comes next, time limits, and failure handling. |
| `internal/vm`, `internal/guest` | Booting guests, and working inside them over SSH. |
| `internal/winhcs` | Vendored Hyper-V code. Its `README.md` says how to change it. |
| `apps/Runny` | The SwiftUI app. |
| `proto/runny/v1` | The API between the daemon and its clients. |
| `docs/architecture/` | How the daemon and app work, and why. |
| `docs/architecture-decisions/` | Decisions and the options they rejected. Read these before you change guest access, releases, or how the daemon restarts. |
| `docs/deploy.md`, `docs/security.md` | How to run runny, and its security model. |

## Working here

- Use `bazel build //...` and `bazel test //...`. Run `bazel run //:gazelle` after you change Go imports, and `bazel run //tools/format` before you commit.
- Test on both platforms. On macOS, Bazel skips the Windows files even though they're plain Go, so `bazel test //...` can pass while they're broken. `CONTRIBUTING.md` § "Working on another platform" has the cross-build command.
- To change a dependency, follow `CONTRIBUTING.md` § "Dependency workflow". The order of the steps matters.
- Before you write code, share the design for review. Include the types, the interfaces, and what's out of scope.

## Rules the code depends on

- **Every wait has a limit.** Calls to a guest or the network take a `bounded.Context`, which can't be created without a deadline or a progress check. Create SSH clients only through `internal/sshx`, because `ssh.Dial` can hang forever.
- **Failures are visible.** When a guest breaks, record why, destroy it, and start another. Don't repair it in place. See `docs/architecture/runnyd.md` § "What happens on failure".
- **The app never asks for admin rights.** It manages only the user's own daemon. `runnyctl` handles anything that needs root. See `docs/architecture/runny-app.md` § "What the app may manage".
- **Bazel generates the protobuf code, and builds the app without an Xcode project.** Don't commit generated protobuf code or an `.xcodeproj`.

## Commits and pull requests

Use Conventional Commits. The PR title and body become the squash commit on `main`, so follow `CONTRIBUTING.md` § "Commits and pull requests" when you write them.

## Docs

- When a change alters behavior that a doc describes, update the doc in the same PR.
- Document reasons, operator settings, failure behavior, and mistakes that are easy to make. Leave out history and anything a reader can learn from the code.
- When someone makes a mistake that nothing warned them about, explain it in a comment beside the code. If the mistake involves several files, explain it in the `CLAUDE.md` of the directory that contains them. Each `CLAUDE.md` needs an `AGENTS.md` symlink beside it.
