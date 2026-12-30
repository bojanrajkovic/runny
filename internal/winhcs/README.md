# winhcs

A trimmed copy of [`github.com/Microsoft/hcsshim`](https://github.com/Microsoft/hcsshim) (MIT, see `LICENSE`). `internal/vm` uses it to create, start, and stop Hyper-V guests, and to connect them to a network.

**Upstream version:** tag `v0.14.1`, commit `fb5aa2e9478c8f5dcaba00601cc7c7d10e1320cd`.

We copy the code for two reasons. Most of hcsshim is in upstream's `internal/` directory, and Go doesn't let other modules import that. The full module also depends on logrus, containerd, gRPC, and protobuf, which runny doesn't need for Hyper-V.

## Updating the copy

Apart from the changes listed below, every file must match upstream. That keeps updates simple.

1. Copy the packages that are already here from the new upstream tag. Leave out the files that "Local changes" says we removed.
2. Rewrite the import paths. Upstream's `internal/X` becomes `internal/winhcs/X`. Drop upstream's `internal/`, because Go wouldn't let `internal/vm` import a package under `internal/winhcs/internal/`. `hcn` and `osversion` aren't in upstream's `internal/`, so they become `internal/winhcs/hcn` and `internal/winhcs/osversion`.
3. Make each local change again.
4. Run Gazelle. If code outside this directory imports a new package, set its visibility as [`CLAUDE.md`](CLAUDE.md) describes.
5. Build for Windows with the command in [`CONTRIBUTING.md`](../../CONTRIBUTING.md#working-on-another-platform).
6. Check that the removed dependencies haven't returned. This command must print nothing:

   ```sh
   bazel query 'deps(//internal/winhcs/...)' | grep -E 'logrus|containerd|grpc|protobuf'
   ```

7. Update the version above, and boot a guest on a real Windows host.

## Local changes

### Rewritten

- **`log`** uses `log/slog` instead of logrus. It defines only the names that the rest of the copy calls (`L`, `G`, `Fields`, and the `Entry` methods), so `Infof` and `Warnf` are missing. `Trace` has its own level below `Debug`, so turning on debug logs doesn't turn on trace logs. `L` calls `slog.Default()` for each message, because Go creates `L` before runnyd sets its logger. `scrub.go` calls `encoding/json` directly, because we removed the formatter that it used.
- **`oc/errors.go`** converts Go errors to OpenCensus status codes itself. Upstream uses containerd and gRPC for this.

### Edited

- **logrus imports:** `hcs/system.go`, `hcs/callback.go`, `vmcompute/vmcompute.go`, and the `hcn` files that write logs import our `log` package.
- **`hcs/schema2/properties.go`:** we removed the `Metrics` field. Nothing reads it, and its type needs protobuf.
- **`hcn/hcnendpoint.go`:** we removed `NamespaceAttach` and `NamespaceDetach`. They need `hcnnamespace.go`, which we also removed.
- **`hcs/utils.go`:** we removed `CreateNTFSVHD`. `internal/vhdx` creates our disks.
- **`hcs/system.go`:** we removed `queryInProc`, `statisticsInProc`, and `siloNameFmt`, which upstream uses to read container statistics faster. `PropertiesV2` always queries Hyper-V, as upstream does for virtual machines.

### Removed

- **`log/hook.go`, `log/nopformatter.go`, and `log/format.go`** support logrus.
- **`oc/exporter.go`** writes spans to logrus. `internal/telemetry` receives the spans instead.
- **`hcn/hcnnamespace.go`, `hcn/hcnloadbalancer.go`, and `hcn/hcnroute.go`** manage container networks.
- **`computestorage`, `memory`, `jobobject`, `queue`, and `winapi`** support the container functions that we removed from `hcs`.

Keep `security`, because `internal/vhdx` uses it. Keep the statistics types in `hcs/schema2`, because Hyper-V returns them.

## Linting

`tools/lint/nogo_config.json` turns off the `unsafeptr` check for `security/grantvmgroupaccess.go`, because that file has to match upstream. All the other checks run on every file here.
