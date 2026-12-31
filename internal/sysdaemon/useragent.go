package sysdaemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bojanrajkovic/runny/internal/home"
)

// UserAgent installs runnyd as a LaunchAgent for the current user. Construct it
// with NewUserAgent.
type UserAgent struct {
	LaunchAgentsDir string // ~/Library/LaunchAgents
	UID             int
	run             Runner
	log             func(format string, args ...any)
}

// UserPlistPath returns the path of the current user's LaunchAgent plist.
func UserPlistPath() (string, error) {
	h, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home dir: %w", err)
	}
	return filepath.Join(h, "Library", "LaunchAgents", Label+".plist"), nil
}

// NewUserAgent returns a UserAgent for the current user. The UserAgent runs the
// real launchctl and logs progress to stdout.
func NewUserAgent() (*UserAgent, error) {
	plistPath, err := UserPlistPath()
	if err != nil {
		return nil, err
	}
	return &UserAgent{
		LaunchAgentsDir: filepath.Dir(plistPath),
		UID:             os.Getuid(),
		run:             execRunner,
		log:             func(f string, a ...any) { fmt.Printf(f+"\n", a...) },
	}, nil
}

// PlistPath returns the path of the user's LaunchAgent plist.
func (a *UserAgent) PlistPath() string {
	return filepath.Join(a.LaunchAgentsDir, Label+".plist")
}

func (a *UserAgent) domain() string { return fmt.Sprintf("gui/%d", a.UID) }
func (a *UserAgent) target() string { return a.domain() + "/" + Label }

// Install writes the agent's plist with runnydPath as its program, creates dir
// (~/.runny) for the daemon's logs, and starts the agent. Calling Install again
// replaces the plist and restarts the agent.
func (a *UserAgent) Install(ctx context.Context, runnydPath string, dir home.Dir) error {
	if _, err := os.Stat(a.PlistPath()); errors.Is(err, fs.ErrNotExist) {
		// If Install continued after an inconclusive check, the bootout below
		// could unload another program's agent, and the bootstrap would then
		// succeed.
		switch loaded, err := jobLoaded(ctx, a.run, a.target()); {
		case err != nil:
			return fmt.Errorf("couldn't check whether %s is already loaded: %w", a.target(), err)
		case loaded:
			return fmt.Errorf("%s is already loaded, but %s doesn't exist, so another program installed it. "+
				"If the Runny app installed it, run `brew uninstall --cask runny-app` (or `runny-app-beta` for "+
				"the beta) to remove the app and unload its agent. Otherwise, run `launchctl bootout %s`. Then run this command again", a.target(), a.PlistPath(), a.target())
		}
	}
	if err := dir.Ensure(); err != nil {
		return err
	}
	if err := a.writePlist(runnydPath, dir); err != nil {
		return err
	}
	return a.bootstrap(ctx)
}

func (a *UserAgent) writePlist(runnydPath string, dir home.Dir) error {
	if err := os.MkdirAll(a.LaunchAgentsDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", a.LaunchAgentsDir, err)
	}
	if err := os.WriteFile(a.PlistPath(), []byte(userAgentPlist(runnydPath, dir)), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", a.PlistPath(), err)
	}
	a.log("wrote %s", a.PlistPath())
	return nil
}

func userAgentPlist(runnydPath string, dir home.Dir) string {
	p := newLaunchdPlist(runnydPath, dir.LogsDir())
	// macOS shows the Local Network prompt only for a job in the user's GUI
	// session.
	p.ProcessType = "Interactive"
	return p.marshal()
}

func (a *UserAgent) bootstrap(ctx context.Context) error {
	// Ignore the bootout error, because bootout fails when the agent isn't loaded.
	_, _ = a.run(ctx, "/bin/launchctl", "bootout", a.target())
	// Enable first, because bootstrap fails for a label that someone disabled.
	if _, err := a.run(ctx, "/bin/launchctl", "enable", a.target()); err != nil {
		return err
	}
	if _, err := a.run(ctx, "/bin/launchctl", "bootstrap", a.domain(), a.PlistPath()); err != nil {
		return err
	}
	a.log("started %s", a.target())
	return nil
}

// Uninstall stops the agent and removes its plist. It keeps ~/.runny.
func (a *UserAgent) Uninstall(ctx context.Context) error {
	// Install always writes the plist. If the plist doesn't exist and an agent
	// is loaded under this label, another program installed that agent, so
	// leave it running.
	if _, err := os.Stat(a.PlistPath()); errors.Is(err, fs.ErrNotExist) {
		a.log("%s doesn't exist, so runnyctl skipped the uninstall", a.PlistPath())
		return nil
	}
	// bootout exits nonzero both when the job isn't loaded and when it can't
	// stop the job, so check the job itself.
	_, _ = a.run(ctx, "/bin/launchctl", "bootout", a.target())
	switch loaded, err := jobLoaded(ctx, a.run, a.target()); {
	case err != nil:
		return fmt.Errorf("couldn't confirm that launchd unloaded %s, so runnyctl didn't remove %s: %w",
			a.target(), a.PlistPath(), err)
	case loaded:
		return fmt.Errorf("%s is still loaded after `launchctl bootout`, so runnyctl didn't remove %s. "+
			"Run this command again", a.target(), a.PlistPath())
	}
	if err := os.Remove(a.PlistPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the plist: %w", err)
	}
	a.log("stopped %s and removed %s", a.target(), a.PlistPath())
	return nil
}
