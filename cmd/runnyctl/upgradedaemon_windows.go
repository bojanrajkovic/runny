//go:build windows

package main

import (
	"context"
	"errors"
)

// upgradeDaemon always returns an error. A reload on Windows would restart the
// same binary and look like a successful upgrade.
func (c *ctl) upgradeDaemon(context.Context, bool, waitOpts) error {
	return errors.New("upgrade-daemon doesn't work on Windows, because Windows can't replace a program while it's " +
		"running. Let the slots finish their jobs, then run `choco upgrade runny` from an elevated prompt. The " +
		"Chocolatey upgrade restarts the service, which ends any running job. See docs/deploy.md")
}
