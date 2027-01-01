package images

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bojanrajkovic/runny/internal/oci"
	"github.com/bojanrajkovic/runny/internal/versioncore"
)

// PlanItem is one artifact that the prune planner has identified for reclaim.
type PlanItem struct {
	Path   string
	Bytes  int64
	Kind   string // "runner-tarball" | "image-bundle"
	Reason string // "superseded" | "removed pool"
	Label  string // human-readable: "<ref> @ sha256:<short-hex>" or filename
}

// tarball is the parsed name + version for the runner-tarball planner.
type tarball struct{ name, version string }

// PlanRunnerCachePrune returns the set of tarball files to delete from
// cacheDir: the same flavour-grouped sort as PruneRunnerCache, minus any
// filename in protect (the live slot's RunnerVersion, which must be kept
// regardless of rank). A nil protect set behaves like an empty one.
// PlanRunnerCachePrune skips partial downloads because they may still be in
// progress. DeletePartialDownloads deletes them at the next startup.
func PlanRunnerCachePrune(cacheDir string, keep int, protect map[string]bool) ([]PlanItem, error) {
	if keep < 1 {
		return nil, nil
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	groups := map[string][]tarball{}
	var items []PlanItem

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || isPartialTarball(e) {
			continue
		}
		parts := strings.Split(name, "-")
		if len(parts) < 4 {
			continue
		}
		prefix := strings.Join(parts[:4], "-") // actions-runner-<os>-arm64
		v := versioncore.Core(strings.TrimPrefix(name, prefix+"-"))
		if v == "" {
			continue // unparseable: leave alone
		}
		groups[prefix] = append(groups[prefix], tarball{name, v})
	}

	for _, vs := range groups {
		if len(vs) <= keep {
			continue
		}
		slices.SortFunc(vs, func(a, b tarball) int { return versioncore.Compare(b.version, a.version) }) // newest first
		kept := 0
		for _, t := range vs {
			if protect[t.name] {
				continue // live slot's version: never plan for deletion
			}
			if kept < keep {
				kept++
				continue
			}
			items = append(items, PlanItem{
				Path:   filepath.Join(cacheDir, t.name),
				Bytes:  diskBytes(filepath.Join(cacheDir, t.name)),
				Kind:   "runner-tarball",
				Reason: "superseded",
				Label:  t.name,
			})
		}
	}
	return items, nil
}

// PlanImageBundlePrune returns the set of bundle directories to delete from
// imagesDir. keepPaths is the set of absolute bundle dir paths to preserve
// (live slot digests + configured-ref resolved digests). protectRefDirNames is
// the set of ref dir basenames to leave entirely intact (resolve failed for
// that ref — fail safe). configuredRefs maps sanitized-ref-dir-basename to the
// original image ref string (for label and reason classification); a ref dir
// not in configuredRefs gets reason "removed pool". referenced is the set of
// bundle dir paths a live guest disk still depends on as a differencing
// parent (see ReferencedBundleDirs) — nil on platforms with no such
// dependency (darwin's clonefile copies are independent). The second return
// value is one human-readable line per bundle excluded for that reason —
// "no silent skips": a referenced bundle never enters items (ApplyPrune
// would delete anything there), but its exclusion is still visible.
// PlanImageBundlePrune skips partial pulls because they may still be in progress.
func PlanImageBundlePrune(imagesDir string, keepPaths, protectRefDirNames map[string]bool, configuredRefs map[string]string, referenced map[string]bool) ([]PlanItem, []string, error) {
	refEntries, err := os.ReadDir(imagesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	var items []PlanItem
	var excluded []string
	var scanErrs []error
	for _, refEntry := range refEntries {
		if !refEntry.IsDir() {
			continue
		}
		refDirName := refEntry.Name()
		if protectRefDirNames[refDirName] {
			continue // resolve failed; leave entire ref dir intact
		}
		originalRef, isConfigured := configuredRefs[refDirName]
		reason := "superseded"
		displayRef := originalRef
		if !isConfigured {
			reason = "removed pool"
			displayRef = refDirName // sanitized form; can't de-sanitize without original
		}

		refDirPath := filepath.Join(imagesDir, refDirName)
		bundleEntries, err := os.ReadDir(refDirPath)
		if err != nil {
			scanErrs = append(scanErrs, err)
			continue
		}
		for _, bundleEntry := range bundleEntries {
			if !bundleEntry.IsDir() || isPartialPull(bundleEntry) {
				continue
			}
			name := bundleEntry.Name()
			bundlePath := filepath.Join(refDirPath, name)

			if keepPaths[bundlePath] {
				continue
			}
			label := displayRef + " @ " + digestLabel(name)
			if referenced[bundlePath] {
				excluded = append(excluded, label+": still referenced by a live guest disk's differencing parent")
				continue
			}
			items = append(items, PlanItem{
				Path:   bundlePath,
				Bytes:  dirSize(bundlePath),
				Kind:   "image-bundle",
				Reason: reason,
				Label:  label,
			})
		}
	}
	return items, excluded, errors.Join(scanErrs...)
}

// ReferencedBundleDirs walks vmsDir's immediate slot directories (one level
// deep — it does not recurse into a slot's runner/ mount) and calls parentOf
// on every regular file directly inside each. parentOf returns ok=false for
// a file that isn't a differencing disk (or isn't a VHDX at all — e.g.
// darwin's clonefile-cloned disk.img/config.json/nvram.bin, which parentOf's
// production wiring correctly reports as not-applicable rather than
// erroring), and an error only when a file that IS expected to resolve
// can't be — which ReferencedBundleDirs treats as fatal to the whole scan
// rather than silently treating an unreadable dependency record as safe to
// ignore. A slot directory disappearing between the top-level listing and
// its own scan (ordinary destroy-and-recycle teardown racing this call) is
// NOT treated as unreadable — a torn-down slot has nothing left to
// reference, so that slot is skipped rather than aborting the whole scan.
// The returned set is keyed by the parent's containing bundle directory
// (filepath.Dir of parentOf's resolved path), matching keepPaths' and
// PlanImageBundlePrune's own bundle-dir-path convention.
func ReferencedBundleDirs(vmsDir string, parentOf func(childPath string) (parentPath string, ok bool, err error)) (map[string]bool, error) {
	slotDirs, err := os.ReadDir(vmsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	referenced := map[string]bool{}
	for _, slotDir := range slotDirs {
		if !slotDir.IsDir() {
			continue
		}
		slotPath := filepath.Join(vmsDir, slotDir.Name())
		files, err := os.ReadDir(slotPath)
		if err != nil {
			// A slot torn down (destroy-and-recycle) between the vmsDir
			// listing above and this call is an expected race, not an
			// unreadable dependency record -- same treatment as vmsDir
			// itself not existing, just one level down. A slot that's gone
			// has nothing left to reference.
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			childPath := filepath.Join(slotPath, f.Name())
			parentPath, ok, err := parentOf(childPath)
			if err != nil {
				return nil, fmt.Errorf("resolving parent for %s: %w", childPath, err)
			}
			if !ok {
				continue
			}
			referenced[filepath.Dir(parentPath)] = true
		}
	}
	return referenced, nil
}

// ApplyPrune deletes every path in the plan. Best-effort: one failure does not
// stop the rest. Returns the bytes actually freed (only items that succeeded)
// and a joined error for any failures. For image-bundle items it also attempts
// to remove the parent ref dir once all its bundles are gone.
//
// guard, if non-nil, is called for each item; items for which it returns
// false are skipped. The caller uses this to re-check live slot state
// immediately before each deletion, collapsing the re-snapshot and apply
// into a single call.
func ApplyPrune(items []PlanItem, guard func(PlanItem) bool) (int64, error) {
	var freed int64
	var errs []error
	refDirs := map[string]bool{}
	for _, item := range items {
		if guard != nil && !guard(item) {
			continue
		}
		if err := os.RemoveAll(item.Path); err != nil {
			errs = append(errs, err)
		} else {
			freed += item.Bytes
		}
		if item.Kind == "image-bundle" {
			refDirs[filepath.Dir(item.Path)] = true
		}
	}
	for dir := range refDirs {
		_ = os.Remove(dir) // noop if non-empty or already gone
	}
	return freed, errors.Join(errs...)
}

// PruneRunnerCache keeps the `keep` newest tarball versions per OS/arch
// flavor in cacheDir and deletes the rest: a thin wrapper over
// PlanRunnerCachePrune + ApplyPrune, unguarded (no live slot state to
// re-check — this only runs at cold start).
func PruneRunnerCache(cacheDir string, keep int) error {
	items, err := PlanRunnerCachePrune(cacheDir, keep, nil)
	if err != nil {
		return err
	}
	_, err = ApplyPrune(items, nil)
	return err
}

// DeletePartialDownloads deletes every partial runner tarball in cacheDir and
// every partial image pull in imagesDir. Call it only at startup, before any
// slot starts, because it also deletes downloads that are in progress. If one
// deletion fails, it still attempts the rest and returns the joined errors.
func DeletePartialDownloads(cacheDir, imagesDir string) error {
	errs := []error{deleteMatching(cacheDir, isPartialTarball)}
	refEntries, err := os.ReadDir(imagesDir)
	if err != nil && !os.IsNotExist(err) {
		errs = append(errs, err)
	}
	for _, refEntry := range refEntries {
		if refEntry.IsDir() {
			errs = append(errs, deleteMatching(filepath.Join(imagesDir, refEntry.Name()), isPartialPull))
		}
	}
	return errors.Join(errs...)
}

// ---- helpers -----------------------------------------------------------------

// isPartialTarball matches the "<asset>.partial" file that downloadTarball
// writes before it renames the finished tarball into place.
func isPartialTarball(e fs.DirEntry) bool {
	return !e.IsDir() && strings.HasSuffix(e.Name(), ".partial")
}

// isPartialPull matches the "<digest>.partial-<random>" folder that oci.PullTo
// downloads into before it renames the finished bundle into place.
func isPartialPull(e fs.DirEntry) bool {
	return e.IsDir() && strings.Contains(e.Name(), ".partial-")
}

// deleteMatching deletes each top-level entry in dir for which match returns
// true. If dir doesn't exist, it returns nil.
func deleteMatching(dir string, match func(fs.DirEntry) bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var errs []error
	for _, e := range entries {
		if match(e) {
			errs = append(errs, os.RemoveAll(filepath.Join(dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

func dirSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		total += diskBytes(p)
		return nil
	})
	return total
}

// digestLabel converts a bundle dir name (sha256-<hex>) to the short display
// form "sha256:<first12hex>".
func digestLabel(dirName string) string {
	digest := strings.Replace(dirName, "-", ":", 1)
	if !strings.HasPrefix(digest, "sha256:") {
		return digest
	}
	return "sha256:" + oci.ShortDigest(digest)
}
