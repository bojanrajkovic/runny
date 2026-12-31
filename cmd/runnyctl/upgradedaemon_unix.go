//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bojanrajkovic/runny/internal/home"
	"github.com/bojanrajkovic/runny/internal/testconfig"
)

// upgradeDaemon restarts the daemon so that it runs the runnyd installed on disk.
// First, it runs that runnyd with -test-config to check the config. An error stops
// the upgrade, and a warning stops it unless force is set. Homebrew installs the
// new binary, and the operator runs this command to start using it.
func (c *ctl) upgradeDaemon(ctx context.Context, force bool, opts waitOpts) error {
	runnyd, err := resolveRunnyd()
	if err != nil {
		return err
	}
	dir, err := home.ResolveClient()
	if err != nil {
		return err
	}
	// Validate a COPY, not the live file. `runnyd -test-config` runs as the
	// operator, and on a system home the operator cannot open config.yaml (0600
	// and daemon-owned) — so the bytes come over the
	// control channel and land somewhere this process can read. The gate must
	// run the NEW binary, so it cannot be delegated to the running daemon.
	content, err := c.configBytes(ctx, dir.ConfigPath())
	if err != nil {
		return err
	}
	configCopy, err := stageConfigCopy(content)
	if err != nil {
		return err
	}
	defer os.Remove(configCopy)
	v, err := testconfig.RunTestConfig(ctx, runnyd, configCopy)
	if err != nil {
		return err
	}
	// Surface what the gate found regardless of the decision, so the operator sees
	// the warnings even when --force lets the upgrade proceed.
	for _, w := range v.Warnings {
		fmt.Fprintf(c.err, "warning: %s\n", w.Message)
	}
	for _, e := range v.Errors {
		fmt.Fprintf(c.err, "error: %s\n", e)
	}
	if proceed, refusal := decideUpgrade(v.Status, force); !proceed {
		return fmt.Errorf("%s", refusal)
	}
	// Narration goes to stderr — stdout is reloadWait's contract (the --json reload
	// document must not be preceded by prose).
	fmt.Fprintln(c.err, "config accepted by the new runnyd — draining and respawning onto it…")
	return c.reloadWait(ctx, "runnyctl upgrade-daemon", opts)
}
