package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/bojanrajkovic/runny/internal/home"
)

// testConfigVerdict validates a config file with the LOCAL startup-blocking
// checks the respawn hard-fails on — strict parse + validate (LoadConfig), then
// the shared localConfigChecks (GitHub private-key parse, the macOS guest cap,
// per-pool image-ref parse) — plus the soft-validation warnings, and returns the
// verdict. Sharing localConfigChecks with the daemon's exit gate is what keeps
// the gate from drifting out of sync with what startup enforces. It runs no
// network checks: upgrade-readiness is a question about config-schema
// compatibility, not live GitHub/registry/disk health, and a transient blip must
// never refuse a valid upgrade — the private-key check is a local file read +
// PEM/RSA parse, no round-trip.
func testConfigVerdict(configPath string, host home.HostResources) home.Verdict {
	cfg, err := home.LoadConfig(configPath)
	if err != nil {
		return home.Verdict{Status: home.VerdictError, Errors: splitLines(err.Error()), Warnings: []home.Warning{}}
	}

	errs := []string{}
	for _, c := range localConfigChecks(cfg) {
		errs = append(errs, c.Name+": "+c.Detail)
	}

	warns := cfg.Warnings(host)
	if warns == nil {
		warns = []home.Warning{}
	}

	status := home.VerdictOK
	switch {
	case len(errs) > 0:
		status = home.VerdictError
	case len(warns) > 0:
		status = home.VerdictWarn
	}
	return home.Verdict{Status: status, Errors: errs, Warnings: warns}
}

// runTestConfig validates the config and prints the verdict JSON to stdout, then
// exits — status drives the exit code (0 for ok/warn, non-zero for error) but
// the JSON is the contract. Side-effect-free (no home, no lock, no network), so
// it works against an uninstalled binary and a misconfigured host. Called before
// any defers in run(), so the os.Exit on error skips none.
func runTestConfig(configPath string) error {
	v := testConfigVerdict(configPath, hostResources())
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshaling verdict: %w", err)
	}
	fmt.Println(string(b))
	if v.Status == home.VerdictError {
		os.Exit(1)
	}
	return nil
}

// hostResources probes the local machine for the resource-overcommit warning:
// logical cores from the runtime, physical RAM from a platform probe (0 =
// unknown, which disables the RAM axis). No network.
func hostResources() home.HostResources {
	return home.HostResources{LogicalCores: runtime.NumCPU(), PhysicalRAMGB: physicalRAMGB()}
}

// splitLines splits a (possibly errors.Join'd, newline-separated) message into
// discrete entries for the JSON array.
func splitLines(s string) []string {
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}
