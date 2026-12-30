# Contributing to runny

## Setup

1. Run `mise install`. It installs every tool at the version in `.mise.toml`.
2. Run `pnpm install` to install the commit message checker.
3. Run `lefthook install` to install the git hooks.

On macOS, the Command Line Tools are enough to build the daemon. Building the app requires the full version of Xcode, but you don't need to open Xcode. Without Xcode, exclude the app:

```sh
bazel build -- //... -//apps/... -//proto/runny/v1:runnyv1_swift_proto
```

On Windows, run `git config --global core.autocrlf false` before you clone. Otherwise Git changes the line endings in test files, and changing the setting later doesn't repair them.

## Commands

| Command | Use |
| --- | --- |
| `bazel build //...` | Build everything this host can build. |
| `bazel test //...` | Run the tests. |
| `bazel run //tools/format` | Format the code. |
| `bazel run //:gazelle` | Update BUILD files after you change imports. |
| `bazel run //tools/configschema -- -write` | Update `config.schema.json` after you change the `home.Config` struct. A test fails while the file is out of date. |

On Linux and Windows, add `-- //... -//apps/Runny/...` to the build and test commands. The app builds only on macOS.

## Dependency workflow

After you add, remove, or update a Go dependency, run these in order:

```sh
go mod tidy -e
bazel mod tidy
bazel run //:gazelle
bazel mod tidy
```

### Why the order matters

Go can't find `proto/runny/v1`, because only Bazel generates it. The `-e` flag and the order of the steps work around the missing package:

- Without `-e`, `go mod tidy` stops at the missing package and marks every dependency as indirect. `bazel mod tidy` then removes them, and the build breaks.
- The first `bazel mod tidy` updates `use_repo` for new major versions. A new major version changes the dependency's Bazel name, and other Bazel commands fail until `use_repo` lists it.
- The last `bazel mod tidy` reads the BUILD files that Gazelle updates, so it runs after Gazelle.

Your editor reports the same missing import. You can ignore it.

### Renovate

Renovate runs these steps on its own branches, using the scripts in `scripts/renovate/`. If one of its branches still fails, check it out and fix it by hand:

- **Go dependency:** run the four commands above.
- **`MODULE.bazel` or Bazel version:** run `bazel mod deps --lockfile_mode=update` and commit `MODULE.bazel.lock`. CI rejects an outdated lockfile.

## Working on another platform

macOS can't test the Windows code, Windows can't test the macOS code, and Linux can't test either. Bazel skips code that the host can't build, so the tests pass without covering it. CI runs the tests on all three platforms.

To check from any host that the Windows code compiles:

```sh
bazel build --platforms=@rules_go//go/toolchain:windows_amd64 -- \
  //cmd/runnyd //cmd/runnyctl //internal/winhcs/... \
  -//internal/winhcs/log:log_test -//internal/winhcs/oc:oc_test
```

Bazel can't cross-compile tests. To check that a package's tests compile, use `go vet`. It works only for packages that don't import the generated protobuf code:

```sh
GOOS=windows go vet ./internal/opacl/
```

To run the tests on a Windows host:

```sh
bazel --output_base=C:/b test --config=ci --test_env=USERPROFILE -- //... -//apps/Runny/...
```

`--output_base` keeps paths under the Windows length limit. Use a forward slash, because Git Bash removes the backslash from `C:\b`. `--test_env=USERPROFILE` passes your home directory to the tests.

**CI never boots a guest.** If you change how guests boot or how runny connects to them, test it on a real host. On macOS, sign the daemon first:

```sh
codesign -s - --entitlements tools/sign/runnyd.entitlements --force bazel-bin/cmd/runnyd/runnyd_/runnyd
```

## Code conventions

- Wrap errors with `%w` and say what failed. Don't panic after startup, because a crash ends every running job.
- Pass a context with a time limit to every function that calls a guest, the network, or another process. Create SSH clients only in `internal/sshx`.
- Put platform code behind an interface, so that the state machine's tests run on every host.
- Log with `log/slog`. Text printed with `fmt.Print` doesn't reach the daemon's log.

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/), with body lines of 100 characters or fewer.
- Put one logical change in each commit and each pull request.
- We squash pull requests. The title becomes the commit subject, and the description becomes the body. Describe what changed and why.
- Don't bypass the git hooks. They format the code, check the commit message, audit workflow files, and run the build and tests before a push.
- GitHub requires only some CI jobs. Check the result of every job before you merge.

## CI

### CI security

[`docs/security.md`](docs/security.md) explains the reasons for these rules. Follow them when you change a workflow:

- Pin each action to a commit SHA, with the version in a comment. Renovate updates both.
- Don't restore a cache in a job that builds a release binary. A poisoned cache could change what we ship.
- Set `persist-credentials: false` on every checkout, and give each job only the permissions it needs.
- List `permission-*` inputs on every `create-github-app-token` step. Without them, the token gets every permission the App has.
- Use the `releaser-app` environment for jobs that create App tokens, and `release` for jobs that sign. No job needs both.
- Fix what zizmor (the workflow auditor) reports. If a finding is wrong, add `# zizmor: ignore[rule]` and a reason. Dismissing it in GitHub's Security tab doesn't make the check pass.

### Codesigning tiers

- **Ad hoc:** used for local builds, pull requests, and `main`. The daemon can boot guests, but macOS blocks the app when someone downloads it.
- **Developer ID:** used for releases. Apple also notarizes the result. The certificate and notary key are secrets in the `release` environment, and `tools/setup-secrets.sh` uploads them. If the certificate is missing, the release gets an ad hoc signature. If the notary key is missing, the release isn't notarized.

### Before a release

CI can't check how macOS treats a downloaded app. Test the notarized `.dmg` on a clean Mac that runs the oldest supported macOS version:

1. Disconnect from the network, then run `spctl -a -vv Runny.app`. It must print `accepted` and `source=Notarized Developer ID`.
2. Open the app. macOS must not block it.
3. Reconnect, install the daemon from the app, and boot a guest. The Local Network prompt must name `runnyd`.
4. Install a newer build over this one. macOS must not ask for Local Network access again.
