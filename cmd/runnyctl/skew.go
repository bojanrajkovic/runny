package main

import (
	"context"
	"fmt"

	"github.com/bojanrajkovic/runny/internal/versioncore"
	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

// versionSkew classifies the skew between this runnyctl and the runnyd it dials,
// returning a one-line warning and whether to print it. A skew is only a
// warning, because the versions differ after every upgrade until the daemon
// restarts. versionSkew returns a warning if the x.y.z cores of the two versions
// differ.
//
// Quiet when the daemon's version is not known yet (a daemon predating the
// field), or when this is an unstamped dev build (version "dev" has no core), so
// a dev build never wears a false warning.
func versionSkew(cliVersion, daemonVersion string) (string, bool) {
	daemonCore := versioncore.Core(daemonVersion)
	if daemonCore == "" {
		return "", false
	}
	cliCore := versioncore.Core(cliVersion)
	if cliCore == "" {
		return "", false
	}
	if cliCore != daemonCore {
		// Name the direction. A daemon BEHIND this (newer) runnyctl is the
		// actionable headless case — a brew upgrade landed a newer runnyctl and the
		// running daemon lags, so name the verb. A daemon AHEAD means runnyctl is the
		// lagging install (never suggest upgrading the daemon down).
		if versioncore.Compare(daemonCore, cliCore) < 0 {
			return fmt.Sprintf(
				"warning: a newer runnyd is available (runnyctl %s, runnyd %s) — run `runnyctl upgrade-daemon`",
				cliCore, daemonCore,
			), true
		}
		return fmt.Sprintf(
			"warning: runnyctl is %s but runnyd is %s — different releases; upgrade the lagging install",
			cliCore, daemonCore,
		), true
	}
	return "", false
}

// warnSkew prints a one-line version-skew warning to stderr before a command's
// own output, on every daemon-dialing path. It is best-effort: one bounded
// GetStatus that a down or wedged daemon fails fast (the command itself then
// surfaces the real error), so a skew check never blocks or hangs a command. The
// deliberate extra status read (status/watch fetch their own afterward) buys a
// uniform warning no command path can silently omit.
func (c *ctl) warnSkew(ctx context.Context) {
	pctx, cancel := context.WithTimeout(ctx, probeCallTimeout)
	defer cancel()
	resp, err := c.client.GetStatus(pctx, &runnyv1.GetStatusRequest{})
	if err != nil {
		return
	}
	if w, skewed := versionSkew(version, resp.GetVersion()); skewed {
		fmt.Fprintln(c.err, w)
	}
}
