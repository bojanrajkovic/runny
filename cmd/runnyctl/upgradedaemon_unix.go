//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bojanrajkovic/runny/internal/home"
	"github.com/bojanrajkovic/runny/internal/testconfig"
)

// upgradeDaemon restarts the daemon as the runnyd on disk, which Homebrew has
// replaced with a newer release. Before the restart, upgradeDaemon runs the new
// runnyd with -test-config to check the config. An error stops the upgrade, and a
// warning stops it unless force is set.
func (c *ctl) upgradeDaemon(ctx context.Context, force bool, opts waitOpts) error {
	runnyd, err := resolveRunnyd()
	if err != nil {
		return err
	}
	dir, err := home.ResolveClient()
	if err != nil {
		return err
	}
	// Check a copy of the config. `runnyd -test-config` runs as the operator, and
	// on a system home the operator can't open config.yaml, which is mode 0600
	// and owned by the daemon. configBytes gets the content from the daemon, and
	// stageConfigCopy writes it to a file that this process can read. The running
	// daemon can't run this check, because the check has to run the new runnyd.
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
	// Print every warning and error before the decision, so the operator sees the
	// warnings even when --force lets the upgrade proceed.
	for _, w := range v.Warnings {
		fmt.Fprintf(c.err, "warning: %s\n", w.Message)
	}
	for _, e := range v.Errors {
		fmt.Fprintf(c.err, "error: %s\n", e)
	}
	if proceed, refusal := decideUpgrade(v.Status, force); !proceed {
		return fmt.Errorf("%s", refusal)
	}
	// Print this message to stderr. With --json, reloadWait prints the reload
	// document to stdout, and that document must be the only output there.
	fmt.Fprintln(c.err, "the new runnyd accepted the config; draining the daemon and restarting it as the new runnyd…")
	return c.reloadWait(ctx, "runnyctl upgrade-daemon", opts)
}
