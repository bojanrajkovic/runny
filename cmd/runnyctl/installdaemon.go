package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/bojanrajkovic/runny/internal/home"
	"github.com/bojanrajkovic/runny/internal/launchd"
	"github.com/bojanrajkovic/runny/internal/sysdaemon"
)

// installDaemon installs runnyd as a non-root system LaunchDaemon. It is a
// privileged local command (run via `sudo runnyctl install-daemon`), never a
// daemon RPC — the daemon does not exist yet. The plist points at the runnyd
// sibling of this runnyctl. The home directory's ACL grants access to each
// operator. The operators come from the --operator flags, or from SUDO_USER if
// there are no flags. Both arguments arrive already parsed by kong (see
// InstallDaemonCmd).
func installDaemon(operatorFlags []string, configFlag string) error {
	if err := requireInstallPrivilege("install-daemon"); err != nil {
		return err
	}
	operators, err := resolveOperators(operatorFlags, operatorFallback())
	if err != nil {
		return err
	}
	if err := refuseMultipleOperators(operators); err != nil {
		return err
	}
	for _, op := range operators {
		if err := refuseSystemOperator(op); err != nil {
			return err
		}
		if err := preflightPerUserAgent(op); err != nil {
			return err
		}
	}
	runnyd, err := resolveRunnyd()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w\n  for a from-checkout build, use tools/deploy/install-system.sh with RUNNYD=/path/to/runnyd", err)
		}
		return err
	}
	cfg := sysdaemon.Config{Operators: operators, RunnydPath: runnyd}
	installer := sysdaemon.New(cfg)
	if configFlag != "" {
		// The first operator owns the staged files, so ~ in the config means their
		// home folder.
		plan, err := planStageFromFile(configFlag, home.SystemHomeDir, operators[0])
		if err != nil {
			return err
		}
		installer = installer.WithStage(plan)
	}
	if err := installer.Install(context.Background()); err != nil {
		return err
	}
	dir := home.Dir(home.SystemHomeDir)
	if configFlag != "" {
		fmt.Printf("\nrunnyd is installed, started, and running on the staged config (validated by\n"+
			"runnyd -test-config before start). Change it later with `runnyctl edit-config`\n"+
			"— never hand-edit %s and restart.\n", dir.ConfigPath())
		return nil
	}
	// install-system.sh runs runnyctl from a folder that isn't on PATH, so print
	// os.Args[0] to give the user a command that works.
	installCmd := "sudo " + os.Args[0] + " install-daemon"
	// Repeat the --operator flags, because installing again replaces the operators.
	for _, op := range operatorFlags {
		installCmd += " --operator " + op
	}
	runningAs, watchHint := sysdaemon.ServiceUser, fmt.Sprintf("watch %s/launchd.err.log", dir.LogsDir())
	if runtime.GOOS == "windows" {
		installCmd = os.Args[0] + " install-daemon"
		runningAs = "the " + sysdaemon.WindowsServiceName + " service"
		watchHint = fmt.Sprintf("check `sc.exe query %s` and watch %s\\service.err.log", sysdaemon.WindowsServiceName, dir.LogsDir())
	}
	fmt.Printf("\nrunnyd is installed and started as %s. Until a valid config is in place it\n"+
		"crash-loops (expected — not a hang; %s). Next:\n"+
		"  1. write a config.yaml in any folder, and set private_key_path to the path of your GitHub App key\n"+
		"  2. from that folder, run: %s --config ./config.yaml\n"+
		"     (this copies the config and the key into place, checks them, and restarts the daemon)\n"+
		"  3. run: runnyctl doctor\n",
		runningAs, watchHint, installCmd)
	return nil
}

// planStageFromFile reads and parses configPath, resolves operator's home for
// ~ expansion, computes the StagePlan, and pre-flights every planned key's
// source file (stat only — nothing is copied yet) so a missing key aborts
// before install touches the filesystem, rather than mid-stage.
func planStageFromFile(configPath, homeDir, operator string) (sysdaemon.StagePlan, error) {
	// Read once and parse those exact bytes — a separate re-read for the parse
	// could see a different version of the file (a concurrent edit, or a slow
	// mount) than the one PlanStage rewrites, the same hazard LoadConfigSHA
	// reads once to avoid.
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return sysdaemon.StagePlan{}, fmt.Errorf("reading %s: %w", configPath, err)
	}
	cfg, err := home.ParseConfig(raw, configPath)
	if err != nil {
		return sysdaemon.StagePlan{}, err
	}
	u, err := user.Lookup(operator)
	if err != nil {
		return sysdaemon.StagePlan{}, fmt.Errorf("resolving %s's home for ~ expansion: %w", operator, err)
	}
	plan, err := sysdaemon.PlanStage(raw, cfg, homeDir, u.HomeDir)
	if err != nil {
		return sysdaemon.StagePlan{}, err
	}
	for _, k := range plan.Keys {
		if _, err := os.Stat(k.Src); err != nil {
			return sysdaemon.StagePlan{}, fmt.Errorf("private key %s (from %s): %w", k.Src, configPath, err)
		}
	}
	return plan, nil
}

// uninstallDaemon removes the system service and deletes its home (config, key,
// artifacts). On macOS it keeps the service account; see
// sysdaemon.Installer.Uninstall.
func uninstallDaemon() error {
	if err := requireInstallPrivilege("uninstall-daemon"); err != nil {
		return err
	}
	return sysdaemon.New(sysdaemon.Config{}).Uninstall(context.Background())
}

// installUserDaemon installs runnyd as a LaunchAgent for the current user.
func installUserDaemon() error {
	if err := requireUserInstall("install-daemon"); err != nil {
		return err
	}
	if _, err := os.Stat(home.SystemHomeDir); err == nil {
		return fmt.Errorf("%s exists, so runnyctl would connect to the system daemon instead of "+
			"a per-user daemon. To remove the system daemon and delete that folder, including its config and "+
			"private key, run `sudo runnyctl uninstall-daemon`. Then run this command again", home.SystemHomeDir)
	}
	dir, err := home.ResolveClient()
	if err != nil {
		return err
	}
	runnyd, err := resolveRunnyd()
	if err != nil {
		return err
	}
	agent, err := sysdaemon.NewUserAgent()
	if err != nil {
		return err
	}
	if err := agent.Install(context.Background(), runnyd, dir); err != nil {
		return err
	}
	fmt.Printf("\nrunnyd is installed and runs as you while you're logged in. Until you add a valid\n"+
		"config, runnyd exits and launchd restarts it. To see the reason, read\n%s. Next:\n"+
		"  1. copy your GitHub App private key into %s\n"+
		"  2. write %s, and set private_key_path to the absolute path of the key\n"+
		"  3. run: runnyctl doctor\n"+
		"When the first guest starts, macOS asks once whether runnyd can find devices on your\n"+
		"local network. Allow it, because runnyd connects to its guests over that network.\n",
		filepath.Join(dir.LogsDir(), "launchd.err.log"), dir, dir.ConfigPath())
	return nil
}

// uninstallUserDaemon removes the current user's LaunchAgent and keeps ~/.runny.
func uninstallUserDaemon() error {
	if err := requireUserInstall("uninstall-daemon"); err != nil {
		return err
	}
	agent, err := sysdaemon.NewUserAgent()
	if err != nil {
		return err
	}
	if err := agent.Uninstall(context.Background()); err != nil {
		return err
	}
	fmt.Println("Kept ~/.runny, which contains your config, logs, and images.")
	return nil
}

// resolveRunnyd locates the runnyd sibling of the running runnyctl (via
// sysdaemon.ResolveRunnydPath) and confirms it exists, returning an error
// naming the expected path when it's not there. Shared by every command that
// execs the on-disk runnyd (install-daemon, edit-config, upgrade-daemon).
func resolveRunnyd() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locating runnyctl: %w", err)
	}
	runnyd := sysdaemon.ResolveRunnydPath(exe)
	if _, err := os.Stat(runnyd); err != nil {
		return "", fmt.Errorf("runnyd not found next to runnyctl at %s: %w", runnyd, err)
	}
	return runnyd, nil
}

// resolveOperators returns the accounts in the --operator flags, in order and
// without duplicates. If there are no flags, it returns the account that ran sudo.
// Root always has access, so resolveOperators returns an error if a flag or the
// sudo account is root. Install checks that each account exists.
func resolveOperators(flags []string, sudoUser string) ([]string, error) {
	if len(flags) == 0 {
		if sudoUser == "" || sudoUser == "root" {
			fallback := "run via `sudo runnyctl install-daemon` from your normal login so SUDO_USER is set"
			if runtime.GOOS == "windows" {
				fallback = "run `runnyctl install-daemon` from your normal elevated login"
			}
			return nil, fmt.Errorf("cannot determine the operator account: pass `--operator <user>`, or %s "+
				"(the home's ACL grants that account access)", fallback)
		}
		return []string{sudoUser}, nil
	}
	var operators []string
	for _, op := range flags {
		switch {
		case op == "":
			return nil, errors.New("--operator needs an account name")
		case op == "root":
			return nil, errors.New("root can't be an operator, because it always has access: pass `--operator` with another account")
		case !slices.Contains(operators, op):
			operators = append(operators, op)
		}
	}
	return operators, nil
}

// perUserAgentGuard is the pure guard decision over the operator and the probe
// result. A registered per-user agent is a hard refusal. An inconclusive probe does
// NOT block — a transient launchctl failure must not stop a privileged install, so
// it warns instead, and the competing-registration doctor check plus the
// single-instance flock are the remaining safety nets.
func perUserAgentGuard(operator, guiTarget string, reg launchd.Result) (refuse error, warning string) {
	switch reg {
	case launchd.Registered:
		return fmt.Errorf(
			"a per-user runnyd LaunchAgent is registered for %s (%s). After you install the system daemon, "+
				"runnyctl can't connect to the per-user daemon. Remove the LaunchAgent first. If runnyctl installed it, "+
				"run `runnyctl uninstall-daemon --user` as that user. If the Runny app installed it, run "+
				"`brew uninstall --cask runny-app` (or `runny-app-beta` for the beta) as that user to remove the app and "+
				"unload its agent. If another program installed it, run `launchctl bootout %s`. Then re-run `sudo runnyctl install-daemon`",
			operator, guiTarget, guiTarget,
		), ""
	case launchd.Indeterminate:
		return nil, fmt.Sprintf(
			"couldn't verify whether a per-user runnyd agent is registered for %s (launchctl probe inconclusive); "+
				"if `runnyctl doctor` later flags a competing registration, withdraw the per-user agent", operator,
		)
	}
	return nil, ""
}
