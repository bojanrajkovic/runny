package main

import (
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bojanrajkovic/runny/internal/launchd"
)

func TestResolveOperators(t *testing.T) {
	cases := []struct {
		name       string
		flags      []string
		sudoUser   string
		want       []string
		wantErrSub string // non-empty => expect an error containing this substring
	}{
		{name: "flag without SUDO_USER (root without sudo)", flags: []string{"alice"}, want: []string{"alice"}},
		{name: "flags override SUDO_USER", flags: []string{"carol", "alice"}, sudoUser: "bob", want: []string{"carol", "alice"}},
		{name: "SUDO_USER without flags", sudoUser: "bob", want: []string{"bob"}},
		{name: "drops duplicates and keeps the order", flags: []string{"bob", "alice", "bob"}, want: []string{"bob", "alice"}},
		{name: "neither set", wantErrSub: "cannot determine the operator account"},
		{name: "SUDO_USER is root", sudoUser: "root", wantErrSub: "cannot determine the operator account"},
		{name: "root is the first flag", flags: []string{"root", "alice"}, wantErrSub: "root can't be an operator"},
		{name: "root is the last flag", flags: []string{"alice", "root"}, wantErrSub: "root can't be an operator"},
		{name: "empty flag", flags: []string{""}, sudoUser: "bob", wantErrSub: "needs an account name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveOperators(tc.flags, tc.sudoUser)
			if tc.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrSub) {
					t.Fatalf("got (%q, %v), want an error containing %q", got, err, tc.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// parseInstallDaemon parses an install-daemon command line without running it.
func parseInstallDaemon(t *testing.T, args ...string) (InstallDaemonCmd, error) {
	t.Helper()
	cli := &CLI{}
	parser, err := newKong(cli, io.Discard, io.Discard, func(int) {})
	if err != nil {
		t.Fatalf("newKong: %v", err)
	}
	_, err = parser.Parse(append([]string{"install-daemon"}, args...))
	return cli.InstallDaemon, err
}

func TestInstallDaemonOperatorFlagRepeats(t *testing.T) {
	got, err := parseInstallDaemon(t, "--operator", "alice", "--operator", `CORP\bob`, "--config", "c.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if want := []string{"alice", `CORP\bob`}; !slices.Equal(got.Operator, want) {
		t.Errorf("Operator = %q, want %q", got.Operator, want)
	}
}

func TestInstallDaemonRejectsOperatorWithUser(t *testing.T) {
	for _, args := range [][]string{
		{"--user", "--operator", "alice"},
		{"--operator", "alice", "--operator", "bob", "--user"},
	} {
		if _, err := parseInstallDaemon(t, args...); err == nil || !strings.Contains(err.Error(), "can't be used together") {
			t.Errorf("%q: got %v, want an error that says the flags can't be used together", args, err)
		}
	}
}

// install-daemon takes --operator now; an unknown flag must still be named (not
// swallowed) and a stray positional refused. kong rejects both at parse time,
// before Run — so the assertions are host-independent (they never reach the
// darwin/root gate inside installDaemon).
func TestInstallDaemonRejectsBadArgs(t *testing.T) {
	if err := runArgs(t, &ctl{}, "install-daemon", "--bogus"); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("an unknown flag should be surfaced by name; got %v", err)
	}
	if err := runArgs(t, &ctl{}, "install-daemon", "extra"); err == nil || !strings.Contains(err.Error(), "unexpected") {
		t.Errorf("a stray positional should be refused; got %v", err)
	}
}

// install-daemon refuses to install a system daemon over a registered per-user
// agent: it would strand the per-user daemon orphaned behind the system one. The
// pure guard decides from the operator + the probe result, so it is host- and
// launchd-independent.
func TestPerUserAgentGuard(t *testing.T) {
	const op = "alice"
	const target = "gui/501/com.coderinserepeat.runnyd"

	// A registered per-user agent: refuse, naming the operator, the target, and the
	// ways to remove the agent. No warning (a refusal is not a proceed).
	refuse, warning := perUserAgentGuard(op, target, launchd.Registered)
	if refuse == nil {
		t.Fatal("a registered per-user agent must refuse the install")
	}
	for _, want := range []string{op, target, "bootout", "brew uninstall --cask runny-app"} {
		if !strings.Contains(refuse.Error(), want) {
			t.Errorf("refusal %q must name %q", refuse.Error(), want)
		}
	}
	if warning != "" {
		t.Errorf("a refusal carries no warning, got %q", warning)
	}

	// No per-user agent: proceed cleanly.
	if refuse, warning := perUserAgentGuard(op, target, launchd.NotRegistered); refuse != nil || warning != "" {
		t.Errorf("an absent agent must proceed cleanly, got refuse=%v warning=%q", refuse, warning)
	}

	// Inconclusive probe: proceed, but warn — don't block a privileged install on a
	// transient launchctl failure; the doctor check and the flock are the safety nets.
	refuse, warning = perUserAgentGuard(op, target, launchd.Indeterminate)
	if refuse != nil {
		t.Errorf("an inconclusive probe must NOT block install, got %v", refuse)
	}
	if !strings.Contains(warning, op) {
		t.Errorf("an inconclusive probe must warn (naming the operator), got %q", warning)
	}
}

// currentUsername resolves the running test user — the one account
// planStageFromFile can always look up via user.Lookup on any host, CI included.
func currentUsername(t *testing.T) string {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Skipf("user.Current: %v", err)
	}
	return u.Username
}

func TestPlanStageFromFileResolvesAndPreflights(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "runner-app.pem")
	if err := os.WriteFile(keyPath, []byte("fake key"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.yaml")
	config := "pools:\n" +
		"  - name: mac\n" +
		"    os: darwin\n" +
		"    image: ghcr.io/example/image:latest\n" +
		"    target:\n" +
		"      org: my-org\n" +
		"    github:\n" +
		"      app_id: 1\n" +
		"      private_key_path: " + keyPath + "\n"
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	systemHomeDir := "/Library/Application Support/runny"
	plan, err := planStageFromFile(configPath, systemHomeDir, currentUsername(t))
	if err != nil {
		t.Fatalf("planStageFromFile: %v", err)
	}
	if len(plan.Keys) != 1 || plan.Keys[0].Src != keyPath {
		t.Fatalf("plan.Keys = %+v", plan.Keys)
	}
	if want := filepath.Join(systemHomeDir, "runner-app.pem"); !strings.Contains(string(plan.Config), want) {
		t.Errorf("config not rewritten to the in-home dest: %s", plan.Config)
	}
}

// A pool naming a key file that doesn't exist must abort before anything is
// staged — never a partial copy the operator has to notice and clean up.
func TestPlanStageFromFileMissingKeyAborts(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	config := "pools:\n" +
		"  - name: mac\n" +
		"    os: darwin\n" +
		"    image: ghcr.io/example/image:latest\n" +
		"    target:\n" +
		"      org: my-org\n" +
		"    github:\n" +
		"      app_id: 1\n" +
		"      private_key_path: " + filepath.Join(dir, "missing.pem") + "\n"
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := planStageFromFile(configPath, "/Library/Application Support/runny", currentUsername(t)); err == nil {
		t.Fatal("planStageFromFile must refuse when a pool's private key is missing")
	}
}

func TestPlanStageFromFileRejectsUnparseableConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configPath, []byte("not: valid: yaml: at: all:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := planStageFromFile(configPath, "/Library/Application Support/runny", currentUsername(t)); err == nil {
		t.Fatal("planStageFromFile must refuse an unparseable config")
	}
}
