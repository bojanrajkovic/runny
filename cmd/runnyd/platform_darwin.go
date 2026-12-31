//go:build darwin

package main

import (
	"github.com/bojanrajkovic/runny/internal/home"
	"github.com/bojanrajkovic/runny/internal/statemachine"
	"github.com/bojanrajkovic/runny/internal/sysdaemon"
	"github.com/bojanrajkovic/runny/internal/tart"
	"github.com/bojanrajkovic/runny/internal/vm"
)

func vmManager() vm.Manager { return vm.VZManager{} }

func cloner() statemachine.Cloner {
	return func(src tart.Bundle, dst string) error {
		_, err := tart.Clone(src, tart.Bundle(dst))
		return err
	}
}

// vmPreflight is windows-specific (see platform_windows.go); not applicable
// here, so the doctor's caller never surfaces this check on darwin.
func vmPreflight() (bool, string) { return true, "" }

// vmBackendName identifies the VM backend for the telemetry resource
// attribute (see telemetry.Setup's backend param).
func vmBackendName() string { return "vz" }

// respawnPlistPath returns the path of the launchd plist for the daemon whose
// folder is dir. The system daemon has a LaunchDaemon plist, and any other daemon
// has a LaunchAgent plist in the user's home directory. The plist contains the
// path of the binary that launchd starts next. The file might not exist, for
// example when someone started runnyd by hand.
//
// The path is empty on platforms where a newer binary can't be installed while
// the old process runs. On macOS, Homebrew can install one, because it puts each
// version in its own folder and points a stable symlink at the newest version.
// Windows locks the file of a running program, so an upgrade there has to stop
// the service first.
func respawnPlistPath(dir home.Dir) string {
	if dir.String() == home.SystemHomeDir {
		return sysdaemon.PlistPath()
	}
	path, err := sysdaemon.UserPlistPath()
	if err != nil {
		return "" // unreachable: startup already resolved dir from the same home directory
	}
	return path
}
