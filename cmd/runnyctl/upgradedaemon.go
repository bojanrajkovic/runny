package main

import (
	"fmt"

	"github.com/bojanrajkovic/runny/internal/home"
)

// decideUpgrade maps a gate verdict status to whether to proceed with the
// drain-gated reload. Pure: the status + the --force flag fully determine it. OK
// proceeds; Warn proceeds only with --force; Error — and any unexpected status —
// refuses. --force overrides only the soft Warn tier, never a hard Error or an
// unrecognized verdict: the gate must never reload onto a config the new binary
// rejects.
func decideUpgrade(status string, force bool) (proceed bool, refusal string) {
	switch status {
	case home.VerdictOK:
		return true, ""
	case home.VerdictWarn:
		if force {
			return true, ""
		}
		return false, "config has warnings; re-run with --force to upgrade anyway"
	case home.VerdictError:
		return false, "the new runnyd rejects the in-place config — upgrade refused (fix the config first)"
	default:
		return false, fmt.Sprintf("runnyd -test-config returned an unexpected status %q", status)
	}
}
