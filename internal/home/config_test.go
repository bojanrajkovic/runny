package home

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// userHomeEnvVar is the env var os.UserHomeDir reads to resolve the home
// dir — HOME everywhere but Windows, which reads USERPROFILE and ignores
// HOME entirely.
var userHomeEnvVar = func() string {
	if runtime.GOOS == "windows" {
		return "USERPROFILE"
	}
	return "HOME"
}()

const minimalConfig = `
pools:
  - name: mac
    os: darwin
    image: ghcr.io/cirruslabs/macos-tahoe-xcode:26.3
    count: 2
    target:
      owner: bojanrajkovic
      repo: mcp-paprika
    github:
      app_id: 123456
      private_key_path: /tmp/key.pem
`

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadConfigDefaults(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	p := c.Pools[0]
	if p.RunnerGroupID != 1 || p.SSHUser != "admin" || p.SSHPassword != "admin" {
		t.Errorf("pool defaults: %+v", p)
	}
	if len(p.Labels) != 3 || p.Labels[1] != "macOS" {
		t.Errorf("darwin label default: %v", p.Labels)
	}
	if got := c.Deadlines.AwaitSSH.D(); got != 90*time.Second {
		t.Errorf("AwaitSSH = %v, want 90s", got)
	}
	if got := c.Deadlines.Resolve.D(); got != 60*time.Second {
		t.Errorf("Resolve = %v, want 60s", got)
	}
	if got := p.SSHTimeout.D(); got != 3*time.Second {
		t.Errorf("SSHTimeout = %v, want 3s", got)
	}
	// Hardening defaults ON: the password is a bootstrap credential, not the
	// cycle's. Opting out is explicit.
	if p.SSHHardening != SSHHardeningRotate {
		t.Errorf("SSHHardening = %q, want %q", p.SSHHardening, SSHHardeningRotate)
	}
	if got := c.Deadlines.SecureSSH.D(); got != 15*time.Second {
		t.Errorf("SecureSSH = %v, want 15s", got)
	}
	if got := c.Limits.MaxDebugHold.D(); got != 2*time.Hour {
		t.Errorf("MaxDebugHold = %v, want 2h", got)
	}
	if got := c.Retention.MaxAge.D(); got != 30*24*time.Hour {
		t.Errorf("Retention.MaxAge = %v, want 30d", got)
	}
	if p.Target.IsOrg() {
		t.Error("owner/repo target misread as org")
	}
}

func TestLoadConfigMixedPools(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig+`  - name: lin
    os: linux
    image: ghcr.io/cirruslabs/ubuntu:latest
    count: 3
    cpu_cores: 6
    ram_gb: 12
    ssh_hardening: off
    target:
      org: example-org
    github:
      app_id: 654321
      private_key_path: /tmp/lin-key.pem
`))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(c.Pools) != 2 {
		t.Fatalf("pools = %d", len(c.Pools))
	}
	lin := c.Pools[1]
	if !lin.Target.IsOrg() || lin.Target.String() != "org:example-org" {
		t.Errorf("org target: %+v", lin.Target)
	}
	if lin.Labels[1] != "Linux" {
		t.Errorf("linux label default: %v", lin.Labels)
	}
	// Each pool carries its own App; the two must not be conflated.
	if c.Pools[0].GitHub.AppID != 123456 || lin.GitHub.AppID != 654321 {
		t.Errorf("per-pool app ids: mac=%d lin=%d", c.Pools[0].GitHub.AppID, lin.GitHub.AppID)
	}
	if lin.GitHub.APIBase != "https://api.github.com" {
		t.Errorf("api_base default not applied per pool: %q", lin.GitHub.APIBase)
	}
	// The opt-out must survive YAML 1.1's `off`→boolean trap unquoted — that
	// is the form operators will write.
	if lin.SSHHardening != SSHHardeningOff {
		t.Errorf("SSHHardening = %q, want %q", lin.SSHHardening, SSHHardeningOff)
	}
	if c.Pools[0].SSHHardening != SSHHardeningRotate {
		t.Errorf("default pool hardening = %q, want rotate", c.Pools[0].SSHHardening)
	}
	// Hardware sizing overrides parse; the mac pool left them unset (zero =
	// use the image's baked value).
	if lin.CPUCores != 6 || lin.RAMGB != 12 {
		t.Errorf("sizing override: cpu=%d ram=%d", lin.CPUCores, lin.RAMGB)
	}
	if c.Pools[0].CPUCores != 0 || c.Pools[0].RAMGB != 0 {
		t.Errorf("unset sizing should stay zero: cpu=%d ram=%d", c.Pools[0].CPUCores, c.Pools[0].RAMGB)
	}
}

// A windows pool with no declared labels defaults to the same
// self-hosted/os/arch shape darwin and linux get.
func TestLoadConfigWindowsPoolDefaultLabels(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig+
		"  - name: win\n    os: windows\n    image: ghcr.io/example/win:1\n    target: {org: example-org}\n    github:\n      app_id: 999\n      private_key_path: /tmp/win-key.pem\n"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	win := c.Pools[1]
	arch := "ARM64"
	if runtime.GOARCH == "amd64" {
		arch = "X64"
	}
	want := []string{"self-hosted", "Windows", arch}
	if len(win.Labels) != len(want) {
		t.Fatalf("windows label default: %v, want %v", win.Labels, want)
	}
	for i := range want {
		if win.Labels[i] != want[i] {
			t.Errorf("windows label default: %v, want %v", win.Labels, want)
		}
	}
}

func TestSSHHardeningModePredicates(t *testing.T) {
	cases := []struct {
		mode      SSHHardeningMode
		scrambles bool
	}{
		{SSHHardeningOff, false},
		{SSHHardeningRotate, false},
		{SSHHardeningScramble, true},
	}
	for _, tc := range cases {
		if got := tc.mode.Scrambles(); got != tc.scrambles {
			t.Errorf("%s.Scrambles() = %v, want %v", tc.mode, got, tc.scrambles)
		}
	}
}

func TestLoadConfigScrambleHardening(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, strings.Replace(minimalConfig, "count: 2", "count: 2\n    ssh_hardening: scramble", 1)))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got := c.Pools[0].SSHHardening; got != SSHHardeningScramble {
		t.Errorf("SSHHardening = %q, want %q", got, SSHHardeningScramble)
	}
}

func TestLoadConfigGuestEnv(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig+
		"    guest_env:\n      HTTPS_PROXY: socks5h://192.168.64.1:1080\n      NO_PROXY: localhost,127.0.0.1\n"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	env := c.Pools[0].GuestEnv
	if env["HTTPS_PROXY"] != "socks5h://192.168.64.1:1080" {
		t.Errorf(`GuestEnv["HTTPS_PROXY"] = %q`, env["HTTPS_PROXY"])
	}
	if env["NO_PROXY"] != "localhost,127.0.0.1" {
		t.Errorf(`GuestEnv["NO_PROXY"] = %q`, env["NO_PROXY"])
	}
	// A pool without the key leaves it nil — the no-op default.
	c2, err := LoadConfig(writeConfig(t, minimalConfig))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c2.Pools[0].GuestEnv != nil {
		t.Errorf("absent guest_env should be nil, got %v", c2.Pools[0].GuestEnv)
	}
}

func TestLoadConfigGuestSetup(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig+
		"    guest_setup:\n      - defaults write com.apple.dt.Xcode IDEPackageSupportUseBuiltinSCM -bool YES\n      - echo hi\n"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	setup := c.Pools[0].GuestSetup
	want := []string{"defaults write com.apple.dt.Xcode IDEPackageSupportUseBuiltinSCM -bool YES", "echo hi"}
	if len(setup) != len(want) || setup[0] != want[0] || setup[1] != want[1] {
		t.Errorf("GuestSetup = %v, want %v", setup, want)
	}
	// A pool without the key leaves it nil — the no-op default.
	c2, err := LoadConfig(writeConfig(t, minimalConfig))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c2.Pools[0].GuestSetup != nil {
		t.Errorf("absent guest_setup should be nil, got %v", c2.Pools[0].GuestSetup)
	}
}

func TestLoadConfigValidation(t *testing.T) {
	cases := []struct {
		name, yaml, wantErr string
	}{
		{"no pools", "retention:\n  cycles_per_slot: 5\n", "at least one pool"},
		{"pool missing github", "pools:\n  - name: x\n    os: linux\n    image: i\n    target: {org: a}\n", "github.app_id is required"},
		{"bad os", minimalConfig + "  - name: w\n    os: plan9\n    image: x\n    target: {org: a}\n", "os must be darwin, linux, or windows"},
		{"windows guest_env rejected", minimalConfig + "  - name: w\n    os: windows\n    image: x\n    target: {org: a}\n    github:\n      app_id: 1\n      private_key_path: /tmp/k.pem\n    guest_env:\n      FOO: bar\n", "guest_env and guest_setup are not supported for windows pools"},
		{"windows guest_setup rejected", minimalConfig + "  - name: w\n    os: windows\n    image: x\n    target: {org: a}\n    github:\n      app_id: 1\n      private_key_path: /tmp/k.pem\n    guest_setup:\n      - echo hi\n", "guest_env and guest_setup are not supported for windows pools"},
		{"both targets", minimalConfig + "  - name: b\n    os: linux\n    image: x\n    target: {org: a, owner: b, repo: c}\n", "not both"},
		{"half repo target", minimalConfig + "  - name: h\n    os: linux\n    image: x\n    target: {owner: b}\n", "org, or both owner and repo"},
		{"dup names", minimalConfig + "  - name: mac\n    os: linux\n    image: x\n    target: {org: a}\n", "duplicate pool name"},
		{"bad name", minimalConfig + "  - name: Mac_1\n    os: linux\n    image: x\n    target: {org: a}\n", "lowercase"},
		{"negative deadline", minimalConfig + "deadlines:\n  pull_stall: -30s\n", "must be positive"},
		{"negative limit", minimalConfig + "limits:\n  max_idle: -1h\n", "must be positive"},
		{"negative ssh timeout", strings.Replace(minimalConfig, "count: 2", "count: 2\n    ssh_timeout: -3s", 1), "ssh_timeout must be positive"},
		{"bad ssh hardening", strings.Replace(minimalConfig, "count: 2", "count: 2\n    ssh_hardening: maybe", 1), `ssh_hardening must be "off", "rotate", or "scramble"`},
		{"negative secure_ssh", minimalConfig + "deadlines:\n  secure_ssh: -15s\n", "secure_ssh must be positive"},
		{"negative max_debug_hold", minimalConfig + "limits:\n  max_debug_hold: -1h\n", "max_debug_hold must be positive"},
		{"negative retention max_age", minimalConfig + "retention:\n  max_age: -24h\n", "retention.max_age must be positive"},
		{"negative cycles_per_slot", minimalConfig + "retention:\n  cycles_per_slot: -5\n", "cycles_per_slot must be positive"},
		{"malformed otlp endpoint", minimalConfig + "observability:\n  otlp:\n    endpoint: \"://bad\"\n", "observability.otlp.endpoint"},
		{"bad otlp scheme", minimalConfig + "observability:\n  otlp:\n    endpoint: ftp://collector.example:4317\n", "observability.otlp.endpoint"},
		{"otlp endpoint missing host", minimalConfig + "observability:\n  otlp:\n    endpoint: https://\n", "observability.otlp.endpoint"},
		{"otlp endpoint port only", minimalConfig + "observability:\n  otlp:\n    endpoint: \"https://:4317\"\n", "observability.otlp.endpoint"},
		{"otlp endpoint missing scheme", minimalConfig + "observability:\n  otlp:\n    endpoint: collector.example:4317\n", "observability.otlp.endpoint"},
		{"otlp metrics interval below floor", minimalConfig + "observability:\n  otlp:\n    endpoint: https://collector.example:4317\n    metrics_interval: 500ms\n", "observability.otlp.metrics_interval"},
		{"otlp header unset env var", minimalConfig + "observability:\n  otlp:\n    endpoint: https://collector.example:4317\n    headers:\n      authorization: ${env:RUNNY_TEST_UNSET_VAR}\n", `observability.otlp.headers["authorization"]: environment variable RUNNY_TEST_UNSET_VAR is not set`},
		{"otlp empty header name", minimalConfig + "observability:\n  otlp:\n    endpoint: https://collector.example:4317\n    headers:\n      \"\": v\n", "header name must not be empty"},
		{"guest_env bad key leading digit", minimalConfig + "    guest_env:\n      \"1BAD\": x\n", `guest_env key "1BAD"`},
		{"guest_env bad key hyphen", minimalConfig + "    guest_env:\n      NO-PROXY: x\n", `guest_env key "NO-PROXY"`},
		{"guest_setup empty entry", minimalConfig + "    guest_setup:\n      - \"\"\n", "guest_setup[0] must not be empty"},
		{"guest_setup whitespace entry", minimalConfig + "    guest_setup:\n      - \"   \"\n", "guest_setup[0] must not be empty"},
	}
	for _, tc := range cases {
		_, err := LoadConfig(writeConfig(t, tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: err = %v, want containing %q", tc.name, err, tc.wantErr)
		}
	}
}

func TestLoadConfigPoolNameLength(t *testing.T) {
	cases := []struct {
		name    string
		nameLen int
		count   int
		wantErr string // empty when the config is valid
	}{
		{"a 19-character name with count 9 is at the limit", 19, 9, ""},
		{"a 19-character name with count 10 is one character over the limit", 19, 10, "too long by 1"},
		{"a 20-character name with count 1 is one character over the limit", 20, 1, "too long by 1"},
		{"an 18-character name with count 10 is at the limit", 18, 10, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.NewReplacer(
				"name: mac", "name: "+strings.Repeat("p", tc.nameLen),
				"count: 2", "count: "+strconv.Itoa(tc.count),
			).Replace(minimalConfig)
			_, err := LoadConfig(writeConfig(t, body))
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("err = %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestLoadConfigObservabilityAbsentIsOff(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.Observability.OTLP.Endpoint != "" {
		t.Errorf("Observability.OTLP.Endpoint = %q, want empty (off)", c.Observability.OTLP.Endpoint)
	}
}

func TestLoadConfigObservabilityValid(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig+
		"observability:\n  otlp:\n    endpoint: https://collector.example:4317\n    metrics_interval: 30s\n"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.Observability.OTLP.Endpoint != "https://collector.example:4317" {
		t.Errorf("Observability.OTLP.Endpoint = %q", c.Observability.OTLP.Endpoint)
	}
	if got := c.Observability.OTLP.MetricsInterval.D(); got != 30*time.Second {
		t.Errorf("Observability.OTLP.MetricsInterval = %v, want 30s", got)
	}
}

func TestLoadConfigOTLPHeaders(t *testing.T) {
	t.Setenv("RUNNY_TEST_OTLP_TOKEN", "s3cret")
	c, err := LoadConfig(writeConfig(t, minimalConfig+
		"observability:\n  otlp:\n    endpoint: https://collector.example:4317\n    headers:\n"+
		"      x-honeycomb-team: ${env:RUNNY_TEST_OTLP_TOKEN}\n"+
		"      x-plain: literal-$value\n"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	h := c.Observability.OTLP.Headers
	if got := h["x-honeycomb-team"]; got != "s3cret" {
		t.Errorf(`Headers["x-honeycomb-team"] = %q, want expanded "s3cret"`, got)
	}
	// A bare $ that isn't the ${env:...} placeholder passes through
	// untouched — secret values legitimately contain dollar signs.
	if got := h["x-plain"]; got != "literal-$value" {
		t.Errorf(`Headers["x-plain"] = %q, want "literal-$value" untouched`, got)
	}
}

// Headers on a disabled block (no endpoint) are dead config: they must not
// be expanded — the daemon boots with telemetry off even if the referenced
// variable is unset, matching how metrics_interval is only validated when
// telemetry is on.
func TestLoadConfigOTLPHeadersIgnoredWhenDisabled(t *testing.T) {
	if _, err := LoadConfig(writeConfig(t, minimalConfig+
		"observability:\n  otlp:\n    headers:\n      authorization: ${env:RUNNY_TEST_UNSET_VAR}\n")); err != nil {
		t.Fatalf("LoadConfig: %v, want headers ignored when telemetry is off", err)
	}
}

func TestLoadConfigObservabilityDefaultMetricsInterval(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, minimalConfig+
		"observability:\n  otlp:\n    endpoint: http://localhost:4317\n"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got := c.Observability.OTLP.MetricsInterval.D(); got != 60*time.Second {
		t.Errorf("Observability.OTLP.MetricsInterval = %v, want 60s default", got)
	}
}

func TestLoadConfigRejectsUnknownKeys(t *testing.T) {
	if _, err := LoadConfig(writeConfig(t, minimalConfig+"runers:\n  count: 3\n")); err == nil {
		t.Fatal("want error for misspelled key (strict mode)")
	}
}

func TestLoadConfigBadDuration(t *testing.T) {
	_, err := LoadConfig(writeConfig(t, minimalConfig+"deadlines:\n  boot: fast\n"))
	if err == nil || !strings.Contains(err.Error(), "duration") {
		t.Fatalf("want duration parse error, got %v", err)
	}
}

func TestPaths(t *testing.T) {
	d := Dir(filepath.Join("h", ".runny"))
	if got, want := d.VMDir("mac-1"), filepath.Join(string(d), "vms", "mac-1"); got != want {
		t.Errorf("VMDir = %q, want %q", got, want)
	}
	if got, want := d.ImageBundleDir("ghcr.io/cirruslabs/macos-tahoe-xcode:26.3", "sha256:abc"),
		filepath.Join(string(d), "images", "ghcr.io_cirruslabs_macos-tahoe-xcode", "sha256-abc"); got != want {
		t.Errorf("ImageBundleDir = %q, want %q", got, want)
	}
}

// ImageRefDir must return the same folder for every form of one reference,
// because the pull and prune build the folder name from different forms.
func TestImageRefDirIgnoresTagAndDigest(t *testing.T) {
	d := Dir(filepath.Join("h", ".runny"))
	want := filepath.Join(string(d), "images", "reg.example.com:5000_team_image")
	for _, ref := range []string{
		"reg.example.com:5000/team/image",
		"reg.example.com:5000/team/image:1.2",
		"reg.example.com:5000/team/image@sha256:abc",
		"reg.example.com:5000/team/image:1.2@sha256:abc",
	} {
		if got := d.ImageRefDir(ref); got != want {
			t.Errorf("ImageRefDir(%q) = %q, want %q", ref, got, want)
		}
	}
}

// The home is fixed at ~/.runny derived from $HOME: a set RUNNY_HOME must be
// ignored (the inverse of the removed override), not honored.
func TestResolveIgnoresEnvAndIsHomeRooted(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "fakehome")
	t.Setenv(userHomeEnvVar, fakeHome)
	t.Setenv("RUNNY_HOME", "/custom")
	d, err := resolvePerUser()
	if err != nil {
		t.Fatalf("resolvePerUser() error = %v", err)
	}
	if got, want := d.String(), filepath.Join(fakeHome, ".runny"); got != want {
		t.Errorf("resolvePerUser() = %q, want %q — RUNNY_HOME must be ignored, the home derived from $HOME", got, want)
	}
}

// launchd can hand an agent a degenerate $HOME; with no override left to correct
// it, Resolve must fail loudly rather than derive a wrong home. The guard is
// structural (IsAbs + non-root Clean), so every spelling of root and any
// relative home is rejected — not just the literal "/".
func TestResolveRejectsDegenerateHome(t *testing.T) {
	for _, h := range []string{"/", "//", "///", "relative/home", "."} {
		t.Run(h, func(t *testing.T) {
			t.Setenv(userHomeEnvVar, h)
			if _, err := resolvePerUser(); err == nil {
				t.Fatalf("resolvePerUser() with $HOME=%q must error, not derive a wrong home", h)
			}
		})
	}
}
