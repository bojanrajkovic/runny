package main

import (
	"fmt"
	"log/slog"

	"github.com/bojanrajkovic/runny/internal/home"
)

// exitConfigVerdict checks the config file before the drained daemon exits,
// because the next daemon process loads whatever is on disk. If the file doesn't
// parse or fails a local startup check, exitConfigVerdict returns false and the
// reason. The daemon then stays up instead of restarting in a loop with no
// socket. exitConfigVerdict skips the GitHub and registry checks, because
// otherwise a short outage at either one would stop the drained daemon from
// restarting.
func exitConfigVerdict(log *slog.Logger, configPath, prefix, acceptedSHA string) (bool, string) {
	cfg, sha, err := home.LoadConfigSHA(configPath)
	if err != nil {
		return false, fmt.Sprintf("config.yaml no longer parses; the respawn would refuse it: %v", err)
	}
	if failed := localConfigChecks(cfg, prefix); len(failed) > 0 {
		return false, fmt.Sprintf("the respawn would refuse %s: %s", failed[0].Name, failed[0].Detail)
	}
	if acceptedSHA != "" && sha != acceptedSHA {
		log.Warn("config changed during the drain; the respawn will validate and load the newer file",
			"accepted_sha256", acceptedSHA, "current_sha256", sha)
	}
	return true, ""
}
