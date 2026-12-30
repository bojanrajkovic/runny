# internal/winhcs

Hyper-V code copied from hcsshim. [`README.md`](README.md) lists the upstream version, every local change, and the steps for updating the copy.

- **Fix upstream bugs by updating the copy.** If you have to change a file here, add the change to `README.md` in the same commit, because someone has to repeat it at the next update.
- **Mark a file that you change as `linguist-generated=false` in `.gitattributes`.** The formatter skips files marked `linguist-generated`, which is the default in this directory. Unchanged files then keep upstream's formatting.
- **Build it for Windows.** On other platforms, Bazel skips the files that call Hyper-V, so the build passes even if those files have errors. `CONTRIBUTING.md` § "Working on another platform" has the command.
- **Set a package's Bazel visibility yourself when code outside this directory starts to import it.** Add `visibility = ["//:__subpackages__"]` to the imported package. Gazelle keeps that setting, but doesn't add it. `go build` ignores visibility, so only Bazel reports the error.
