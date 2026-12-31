package sysdaemon

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"howett.net/plist"

	"github.com/bojanrajkovic/runny/internal/home"
)

const (
	testAgentTarget = "gui/501/com.coderinserepeat.runnyd"
	testRunnydPath  = "/opt/homebrew/bin/runnyd"
)

// newTestUserAgent returns an agent and a runny home whose paths are both inside one
// temp directory.
func newTestUserAgent(t *testing.T, r *recordedRun) (*UserAgent, home.Dir) {
	t.Helper()
	dir := t.TempDir()
	return &UserAgent{
		LaunchAgentsDir: filepath.Join(dir, "Library", "LaunchAgents"),
		UID:             501,
		run:             r.run,
		log:             func(string, ...any) {},
	}, home.Dir(filepath.Join(dir, ".runny"))
}

func writeTestAgentPlist(t *testing.T, a *UserAgent) {
	t.Helper()
	if err := os.MkdirAll(a.LaunchAgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.PlistPath(), []byte("old plist"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUserAgentInstall(t *testing.T) {
	r := &recordedRun{}
	a, runnyHome := newTestUserAgent(t, r)
	if err := a.Install(context.Background(), testRunnydPath, runnyHome); err != nil {
		t.Fatalf("Install: %v", err)
	}

	raw, err := os.ReadFile(a.PlistPath())
	if err != nil {
		t.Fatalf("Install didn't write the plist: %v", err)
	}
	var got map[string]any
	if _, err := plist.Unmarshal(raw, &got); err != nil {
		t.Fatalf("parsing the plist: %v", err)
	}
	// Comparing the whole map also proves that UserName is absent.
	want := map[string]any{
		"Label":             "com.coderinserepeat.runnyd",
		"ProgramArguments":  []any{testRunnydPath},
		"RunAtLoad":         true,
		"KeepAlive":         true,
		"ThrottleInterval":  uint64(10),
		"StandardOutPath":   filepath.Join(runnyHome.LogsDir(), "launchd.out.log"),
		"StandardErrorPath": filepath.Join(runnyHome.LogsDir(), "launchd.err.log"),
		"ProcessType":       "Interactive",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("plist:\n got %v\nwant %v", got, want)
	}

	if fi, err := os.Stat(runnyHome.LogsDir()); err != nil || !fi.IsDir() {
		t.Errorf("Install didn't create %s: %v", runnyHome.LogsDir(), err)
	}

	wantCalls := [][]string{
		{"/bin/launchctl", "print", testAgentTarget},
		{"/bin/launchctl", "bootout", testAgentTarget},
		{"/bin/launchctl", "enable", testAgentTarget},
		{"/bin/launchctl", "bootstrap", "gui/501", a.PlistPath()},
	}
	if !reflect.DeepEqual(r.calls, wantCalls) {
		t.Errorf("commands:\n got %v\nwant %v", r.calls, wantCalls)
	}
}

func TestUserAgentInstallStopsWhenLaunchctlPrintIsInconclusive(t *testing.T) {
	r := &recordedRun{printFails: true}
	a, runnyHome := newTestUserAgent(t, r)
	if err := a.Install(context.Background(), testRunnydPath, runnyHome); err == nil {
		t.Fatal("Install must stop when launchctl print is inconclusive")
	}
	if len(r.calls) != 1 {
		t.Errorf("Install must run only the launchctl print check when it stops; ran %v", r.calls)
	}
}

func TestUserAgentInstallRefusesAnAgentItDidNotInstall(t *testing.T) {
	r := &recordedRun{printLoaded: true}
	a, runnyHome := newTestUserAgent(t, r)
	err := a.Install(context.Background(), testRunnydPath, runnyHome)
	if err == nil {
		t.Fatal("Install must refuse when the job is loaded and its plist is missing")
	}
	for _, want := range []string{"launchctl bootout " + testAgentTarget, "brew uninstall --cask runny-app"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must include %q", err, want)
		}
	}
	for _, p := range []string{runnyHome.String(), a.LaunchAgentsDir} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("Install must not create %s when it refuses (stat error: %v)", p, err)
		}
	}
	if len(r.calls) != 1 {
		t.Errorf("Install must run only the launchctl print check when it refuses; ran %v", r.calls)
	}
}

func TestUserAgentInstallReplacesItsOwnAgent(t *testing.T) {
	r := &recordedRun{printLoaded: true}
	a, runnyHome := newTestUserAgent(t, r)
	writeTestAgentPlist(t, a)
	if err := a.Install(context.Background(), testRunnydPath, runnyHome); err != nil {
		t.Fatalf("Install: %v", err)
	}
	raw, err := os.ReadFile(a.PlistPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), testRunnydPath) {
		t.Errorf("Install didn't replace the old plist: %s", raw)
	}
	if !exactCall(r.calls, "/bin/launchctl", "bootstrap", "gui/501", a.PlistPath()) {
		t.Error("Install didn't bootstrap the agent")
	}
}

func TestUserAgentUninstallRefusesWhileTheJobIsLoaded(t *testing.T) {
	r := &recordedRun{printLoaded: true}
	a, _ := newTestUserAgent(t, r)
	writeTestAgentPlist(t, a)
	if err := a.Uninstall(context.Background()); err == nil {
		t.Fatal("Uninstall must refuse when the job is still loaded after bootout")
	}
	if _, err := os.Stat(a.PlistPath()); err != nil {
		t.Errorf("Uninstall must leave the plist when it refuses: %v", err)
	}
}

func TestUserAgentUninstallRemovesThePlistAndKeepsTheHome(t *testing.T) {
	r := &recordedRun{}
	a, runnyHome := newTestUserAgent(t, r)
	writeTestAgentPlist(t, a)
	if err := os.MkdirAll(runnyHome.String(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runnyHome.ConfigPath(), []byte("pools: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.Uninstall(context.Background()); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	wantCalls := [][]string{
		{"/bin/launchctl", "bootout", testAgentTarget},
		{"/bin/launchctl", "print", testAgentTarget},
	}
	if !reflect.DeepEqual(r.calls, wantCalls) {
		t.Errorf("commands:\n got %v\nwant %v", r.calls, wantCalls)
	}
	if _, err := os.Stat(a.PlistPath()); !os.IsNotExist(err) {
		t.Errorf("Uninstall must remove the plist (stat error: %v)", err)
	}
	if _, err := os.Stat(runnyHome.ConfigPath()); err != nil {
		t.Errorf("Uninstall must keep the config: %v", err)
	}
}

func TestUserAgentUninstallLeavesAnAgentItDidNotInstallRunning(t *testing.T) {
	r := &recordedRun{printLoaded: true}
	a, _ := newTestUserAgent(t, r)
	if err := a.Uninstall(context.Background()); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(r.calls) != 0 {
		t.Errorf("Uninstall must not run launchctl when its plist is missing; ran %v", r.calls)
	}
}
