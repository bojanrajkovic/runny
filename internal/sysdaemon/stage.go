package sysdaemon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bojanrajkovic/runny/internal/home"
)

// KeyCopy is one distinct source key file → its in-home destination.
type KeyCopy struct {
	Src string // resolved absolute source (expanded from private_key_path)
	Dst string // <homeDir>/<basename>
}

// StagePlan is the fully-resolved staging decision: the config bytes to write
// into the home (source paths rewritten to their in-home destinations) and the
// distinct key files to copy in.
type StagePlan struct {
	Config []byte    // rawConfig with each source path replaced by its Dst
	Keys   []KeyCopy // deduped by resolved source
}

// PlanStage returns the key files to copy and the config bytes to write.
// stager.stage copies the keys and writes the config.
//
// PlanStage expands each pool's github.private_key_path. The path can be
// absolute, relative to the working directory, or relative to operatorHome if it
// starts with ~/. For each distinct key file outside homeDir, PlanStage adds one
// KeyCopy whose Dst is homeDir/<basename>. If two different files have the same
// basename, ignoring case, PlanStage returns an error, because one would
// overwrite the other in homeDir. PlanStage also compares key files that are
// already in homeDir.
//
// PlanStage replaces each authored path in the raw config bytes with the path of
// its copy, because remarshaling the YAML would strip the schema modeline and
// comments.
func PlanStage(rawConfig []byte, cfg *home.Config, homeDir, operatorHome string) (StagePlan, error) {
	type source struct{ pool, path string }
	byBasename := map[string]source{} // the last pool to use each lowercased basename
	dstByRaw := map[string]string{}   // authored path -> path to write in the config
	var keys []KeyCopy
	for _, p := range cfg.Pools {
		raw := p.GitHub.PrivateKeyPath
		src, err := expandKeyPath(raw, operatorHome)
		if err != nil {
			return StagePlan{}, fmt.Errorf("pool %s: private_key_path: %w", p.Name, err)
		}
		base := filepath.Base(src)
		// macOS and Windows file systems ignore case by default, so App.pem would replace app.pem.
		folded := strings.ToLower(base)
		prev, taken := byBasename[folded]
		if taken && filepath.Clean(prev.path) != filepath.Clean(src) {
			return StagePlan{}, fmt.Errorf("pools %s and %s: private_key_path: %s and %s have the same file name, "+
				"ignoring case, but install-daemon copies every key into one folder; rename one file and update that "+
				"pool's private_key_path", prev.pool, p.Name, prev.path, src)
		}
		byBasename[folded] = source{p.Name, src}
		dst := filepath.Join(homeDir, base)
		if filepath.Dir(src) == homeDir {
			dst = src // already in homeDir, so the install doesn't copy it
		} else if !taken {
			keys = append(keys, KeyCopy{Src: src, Dst: dst})
		}
		dstByRaw[raw] = dst
	}

	// One path can contain another: "app.pem" is inside "app.pem.d/key.pem" and
	// "keys/my-app.pem". The Replacer tries the paths in argument order at each
	// position, so the sort puts the longest path first. The Replacer reads the
	// config once and doesn't search the text that it writes. pairs also maps
	// each unchanged path to itself, so that a shorter path can't match inside it.
	raws := make([]string, 0, len(dstByRaw))
	for raw := range dstByRaw {
		raws = append(raws, raw)
	}
	sort.Slice(raws, func(a, b int) bool { return len(raws[a]) > len(raws[b]) })
	pairs := make([]string, 0, 2*len(raws))
	for _, raw := range raws {
		pairs = append(pairs, raw, dstByRaw[raw])
	}
	out := strings.NewReplacer(pairs...).Replace(string(rawConfig))
	return StagePlan{Config: []byte(out), Keys: keys}, nil
}

// expandKeyPath resolves an authored private_key_path to an absolute source:
// "~" / "~/..." against operatorHome, an already-absolute path unchanged, and
// anything else relative to the current working directory.
func expandKeyPath(raw, operatorHome string) (string, error) {
	switch {
	case raw == "":
		return "", fmt.Errorf("empty path")
	case raw == "~" || strings.HasPrefix(raw, "~/"):
		if operatorHome == "" {
			return "", fmt.Errorf("cannot expand %q: no operator home", raw)
		}
		return filepath.Join(operatorHome, strings.TrimPrefix(raw, "~")), nil
	case filepath.IsAbs(raw):
		return raw, nil
	default:
		abs, err := filepath.Abs(raw)
		if err != nil {
			return "", fmt.Errorf("resolving %q: %w", raw, err)
		}
		return abs, nil
	}
}

// stageTestConfigTimeout limits how long an install waits for `-test-config`. The
// check reads only local files, so 10 seconds is far more than it needs.
const stageTestConfigTimeout = 10 * time.Second

// stager runs the stage flow shared by every platform installer: copy each
// planned key into the home, write the resolved config, then validate via
// `runnyd -test-config` before Install bootstraps/starts anything. writeOwned
// is the one platform-specific piece — darwin writes 0600 then chowns (the file
// inherits the home's ACL by creation, exactly as a hand-cp would); Windows
// writes 0600 and does NOT chown, relying instead on the home's own inherited
// grant ACE (see scm_windows.go).
type stager struct {
	runnydPath string
	writeOwned func(ctx context.Context, path string, data []byte) error
	log        func(format string, args ...any)
	testConfig verdictTester
}

// stage writes plan's keys and config.yaml into the home via writeOwned, then
// runs `runnyd -test-config <home>/config.yaml` and parses its JSON verdict —
// the same contract runnyctl's upgrade and edit-config gates use — rather than
// gating on the exit code alone: a warn-tier config exits 0, and a fresh
// operator is never given another chance to see those warnings once install
// has moved on. Warnings are surfaced regardless of status; an error-tier (or
// otherwise unrecognized) verdict fails the stage, leaving the home in place.
func (s *stager) stage(ctx context.Context, plan StagePlan) error {
	for _, k := range plan.Keys {
		data, err := os.ReadFile(k.Src)
		if err != nil {
			return fmt.Errorf("reading %s: %w", k.Src, err)
		}
		if err := s.writeOwned(ctx, k.Dst, data); err != nil {
			return err
		}
	}
	configPath := home.Dir(home.SystemHomeDir).ConfigPath()
	if err := s.writeOwned(ctx, configPath, plan.Config); err != nil {
		return err
	}
	fail := func(err error) error {
		return fmt.Errorf("staged config failed validation (the installed files are still in place; fix the file you passed to --config and rerun install-daemon): %w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, stageTestConfigTimeout)
	defer cancel()
	v, err := s.testConfig(cctx, s.runnydPath, configPath)
	if err != nil {
		return fail(err)
	}
	for _, w := range v.Warnings {
		s.log("warning: %s", w.Message)
	}
	// Fail closed on anything but ok/warn, matching decideUpgrade and edit-config's
	// same-contract gates: an unrecognized status must never be treated as ok.
	if v.Status != home.VerdictOK && v.Status != home.VerdictWarn {
		return fail(fmt.Errorf("status %q: %s", v.Status, strings.Join(v.Errors, "; ")))
	}
	s.log("staged config.yaml and %d key file(s) into %s; validated by %s -test-config",
		len(plan.Keys), home.SystemHomeDir, s.runnydPath)
	return nil
}
