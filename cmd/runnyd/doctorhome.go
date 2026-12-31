package main

import (
	"path/filepath"

	"github.com/bojanrajkovic/runny/internal/home"
)

// doctorHome returns the home that `runnyd -doctor` checks. If the operator passes
// -config, doctorHome returns the directory that contains the config file, because
// the config is always at <home>/config.yaml. An operator can then check the system
// daemon's home, which they don't own. Without -config, doctorHome returns resolved,
// which is the home that the daemon would use.
//
// Only -doctor calls doctorHome. If the daemon starts with -config, it loads that
// file but still uses the home that ResolveServer returned.
func doctorHome(configFlag string, resolved home.Dir) home.Dir {
	if configFlag != "" {
		return home.Dir(filepath.Dir(configFlag))
	}
	return resolved
}
