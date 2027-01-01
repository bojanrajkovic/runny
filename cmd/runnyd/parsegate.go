package main

import (
	"fmt"

	"github.com/bojanrajkovic/runny/internal/home"
)

// exitConfigVerdict checks the config file before the drained daemon exits,
// because the next daemon process loads whatever is on disk. If the file doesn't
// parse or fails localConfigChecks, which startup also runs, exitConfigVerdict
// returns false and the reason. The daemon then stays up instead of restarting in a
// loop with no socket. Startup and exitConfigVerdict both skip the GitHub and
// registry checks, so an outage can't stop the drained daemon from restarting.
func exitConfigVerdict(configPath, prefix string) (bool, string) {
	cfg, err := home.LoadConfig(configPath)
	if err != nil {
		return false, fmt.Sprintf("config.yaml no longer parses; the respawn would refuse it: %v", err)
	}
	if failed := localConfigChecks(cfg, prefix); len(failed) > 0 {
		return false, fmt.Sprintf("the respawn would refuse %s: %s", failed[0].Name, failed[0].Detail)
	}
	return true, ""
}
