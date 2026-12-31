package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/bojanrajkovic/runny/internal/home"
	"github.com/bojanrajkovic/runny/internal/oci"
	"github.com/bojanrajkovic/runny/internal/socket"
)

// testRSAKeyPath returns the path to a valid PEM-encoded RSA private key. The
// -test-config gate and startup both read + parse the pool's private key (a
// local, startup-blocking check), so a config is only "valid" with a parseable
// key. The key is generated and written ONCE per process to a stable path — a
// stable path matters because configs that differ only in a comment must stay
// struct-equal (the config-drift check), which a per-call temp path would break.
var (
	testKeyOnce sync.Once
	testKeyFile string
)

func testRSAKeyPath(t *testing.T) string {
	t.Helper()
	testKeyOnce.Do(func() {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
		f, err := os.CreateTemp("", "runnyd-test-key-*.pem")
		if err != nil {
			panic(err)
		}
		if _, err := f.Write(pemBytes); err != nil {
			panic(err)
		}
		f.Close()
		testKeyFile = f.Name()
	})
	return testKeyFile
}

var hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// LoadConfigSHA hashes the exact bytes it parsed in one read, so the audit
// hash provably describes the validated config. The hash is stable for
// identical bytes, changes when the file changes, and a missing/invalid file
// yields an error and an empty hash (no hash for bytes that never validated).
func TestLoadConfigSHAStableAndHex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, validConfigYAML(t, 1, "original"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, a, err := home.LoadConfigSHA(path)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := home.LoadConfigSHA(path)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Errorf("LoadConfigSHA not stable: %q vs %q", a, b)
	}
	if !hexSHA256.MatchString(a) {
		t.Errorf("LoadConfigSHA not 64 lowercase hex chars: %q", a)
	}
	if err := os.WriteFile(path, validConfigYAML(t, 1, "edited comment"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, c, _ := home.LoadConfigSHA(path); c == a {
		t.Error("LoadConfigSHA unchanged after the file changed")
	}
	if _, got, err := home.LoadConfigSHA(filepath.Join(t.TempDir(), "missing.yaml")); err == nil || got != "" {
		t.Errorf("LoadConfigSHA of a missing file = (%q, %v), want empty hash and an error", got, err)
	}
}

// config-drift is informational and must never block daemon startup: the
// respawn re-reads the file after the vms-sweep window, so a concurrent
// re-template would otherwise crash-loop on a check that does not affect
// whether THIS config runs.
func TestFailedChecksExcludesConfigDrift(t *testing.T) {
	got := failedChecks([]socket.DoctorCheck{
		{Name: "config-drift", OK: false, Detail: "differs from the running config"},
		{Name: "macos-guest-cap", OK: false, Detail: "over cap"},
		{Name: "platform", OK: true},
	})
	if len(got) != 1 || got[0].Name != "macos-guest-cap" {
		t.Errorf("failedChecks = %+v, want only macos-guest-cap (config-drift excluded)", got)
	}
}

// local-network is excluded from the startup gate too: a self-daemonized runnyd
// fails it, but must keep running and surface the cause (loud log + red
// doctor/status) rather than refuse to boot — foreground and launchd starts are
// fine, and a denied daemon should report the cause, not crash-loop.
func TestFailedChecksExcludesLocalNetwork(t *testing.T) {
	got := failedChecks([]socket.DoctorCheck{
		{Name: "local-network", OK: false, Detail: orphanedDenyDetail},
		{Name: "macos-guest-cap", OK: false, Detail: "over cap"},
	})
	if len(got) != 1 || got[0].Name != "macos-guest-cap" {
		t.Errorf("failedChecks = %+v, want only macos-guest-cap (local-network excluded)", got)
	}
}

// competing-registration is excluded from the startup gate: a leftover per-user
// agent (or an inconclusive launchctl probe) must not refuse boot — the daemon
// surfaces it loudly via doctor and the single-instance flock handles the actual
// runtime conflict. Refusing to start would be strictly worse: no daemon at all,
// over a latent condition that only matters once the operator logs into a GUI.
func TestFailedChecksExcludesCompetingRegistration(t *testing.T) {
	got := failedChecks([]socket.DoctorCheck{
		{Name: "competing-registration", OK: false, Detail: "a per-user runnyd agent is registered"},
		{Name: "macos-guest-cap", OK: false, Detail: "over cap"},
	})
	if len(got) != 1 || got[0].Name != "macos-guest-cap" {
		t.Errorf("failedChecks = %+v, want only macos-guest-cap (competing-registration excluded)", got)
	}
}

// The exit gate re-runs this local check, so a mid-drain edit that overflows
// the darwin guest cap holds the drain instead of crash-looping the respawn.
func TestCheckMacOSGuestCap(t *testing.T) {
	over := checkMacOSGuestCap(&home.Config{Pools: []home.PoolConfig{{Name: "mac", OS: "darwin", Count: macOSGuestCap + 1}}})
	if over.OK {
		t.Errorf("guest cap over by one reported OK: %+v", over)
	}
	ok := checkMacOSGuestCap(&home.Config{Pools: []home.PoolConfig{
		{Name: "mac", OS: "darwin", Count: 1},
		{Name: "lin", OS: "linux", Count: 99}, // linux doesn't count toward the cap
	}})
	if !ok.OK {
		t.Errorf("within-cap darwin + linux reported failure: %+v", ok)
	}
}

// The preflight post-filter: a failing local-network
// becomes a warning (the respawn's cold start cannot fail it and no config
// edit affects it); a failing disk-headroom keeps its refusal slot with the
// measured-with-guests-running annotation; everything else refuses as-is;
// passing checks vanish.
func TestSplitPreflightChecks(t *testing.T) {
	failed, warnings := splitPreflightChecks([]socket.DoctorCheck{
		{Name: "platform", OK: true, Detail: "darwin/arm64"},
		{Name: "local-network", OK: false, Detail: "cannot reach the guest subnet"},
		{Name: "competing-registration", OK: false, Detail: "a per-user runnyd agent is registered"},
		{Name: "disk-headroom", OK: false, Detail: "12GB free; <30GB risks mid-job disk exhaustion"},
		{Name: "runner-perm:org:example", OK: false, Detail: "401"},
	})
	// local-network AND competing-registration both become warnings — neither
	// affects whether the new config is valid, so neither must refuse a reload.
	warnNames := map[string]bool{}
	for _, c := range warnings {
		warnNames[c.Name] = true
	}
	if len(warnings) != 2 || !warnNames["local-network"] || !warnNames["competing-registration"] {
		t.Errorf("warnings = %+v, want local-network + competing-registration", warnings)
	}
	if len(failed) != 2 {
		t.Fatalf("failed = %+v, want disk-headroom + runner-perm", failed)
	}
	byName := map[string]socket.DoctorCheck{}
	for _, c := range failed {
		byName[c.Name] = c
	}
	dh, ok := byName["disk-headroom"]
	if !ok || !strings.Contains(dh.Detail, "the respawn sweeps clones before re-checking") {
		t.Errorf("disk-headroom refusal lost its environment annotation: %+v", dh)
	}
	if !strings.HasPrefix(dh.Detail, "12GB free") {
		t.Errorf("disk-headroom annotation replaced the original detail: %q", dh.Detail)
	}
	if _, ok := byName["runner-perm:org:example"]; !ok {
		t.Errorf("an ordinary failing check was dropped: %+v", failed)
	}

	gotF, gotW := splitPreflightChecks([]socket.DoctorCheck{{Name: "platform", OK: true}})
	if len(gotF) != 0 || len(gotW) != 0 {
		t.Errorf("all-green checks produced refusals/warnings: %v / %v", gotF, gotW)
	}
}

// checkDiskHeadroom must match the pull guard: a host with enough for the
// fixed 30 GiB floor but not for the configured image's uncompressed size
// must FAIL, not pass — the class of silent-failure greenlight the project
// exists to prevent. A host with enough for the image must pass.
func TestCheckDiskHeadroomImageAware(t *testing.T) {
	const GiB = uint64(1 << 30)
	const imageSize = int64(100 << 30) // 100 GiB image, compressed to something smaller on-disk

	// floor is checkDiskHeadroom's own formula, computed here rather than
	// hardcoded — oci.RequiredHeadroom's margin is platform-specific
	// (windows needs roughly a second full-size copy during VHDX
	// conversion; elsewhere just a flat safety margin), so a literal
	// expected value would only be correct on one platform.
	floor := uint64(imageSize) + oci.RequiredHeadroom(imageSize)

	// Host has 48 GiB free — passes the old 30 GiB floor, fails for a 100 GiB
	// image on every platform (48 GiB is below the floor regardless of margin shape).
	ok, detail := checkDiskHeadroom(48*GiB, imageSize)
	if ok {
		t.Errorf("checkDiskHeadroom(48GiB, 100GiB image) = ok, want fail: host can't pull the image")
	}
	if !strings.Contains(detail, "100") {
		t.Errorf("detail %q should reference image size", detail)
	}

	// Exactly at the floor: must pass. One GiB short: must fail.
	ok, detail = checkDiskHeadroom(floor, imageSize)
	if !ok {
		t.Errorf("checkDiskHeadroom(floor, 100GiB image) = fail %q, want ok", detail)
	}
	ok, _ = checkDiskHeadroom(floor-GiB, imageSize)
	if ok {
		t.Error("checkDiskHeadroom(floor-1GiB, 100GiB image) = ok, want fail")
	}

	// No image size (maxImageBytes = 0): falls back to 30 GiB floor —
	// RequiredHeadroom(0) never exceeds it on any platform (windows' margin
	// is total-relative, and total is 0 here).
	ok, _ = checkDiskHeadroom(29*GiB, 0)
	if ok {
		t.Error("checkDiskHeadroom(29GiB, no image) = ok, want fail: below 30 GiB fallback floor")
	}
	ok, _ = checkDiskHeadroom(31*GiB, 0)
	if !ok {
		t.Error("checkDiskHeadroom(31GiB, no image) = fail, want ok: above 30 GiB fallback floor")
	}

	// Non-GiB-aligned image size: exact byte comparison catches this without
	// ceiling division.
	nonAligned := int64(100<<30) + int64(512<<20) // 100.5 GiB
	nonAlignedFloor := uint64(nonAligned) + oci.RequiredHeadroom(nonAligned)
	ok, _ = checkDiskHeadroom(nonAlignedFloor-GiB, nonAligned)
	if ok {
		t.Error("checkDiskHeadroom(floor-1GiB, 100.5GiB image) = ok, want fail")
	}
	ok, _ = checkDiskHeadroom(nonAlignedFloor+GiB, nonAligned)
	if !ok {
		t.Error("checkDiskHeadroom(floor+1GiB, 100.5GiB image) = fail, want ok")
	}
}

// If the running daemon can't parse the config, a reload fails and doesn't start
// a drain.
func TestReloadRefusesUnparseableConfig(t *testing.T) {
	configPath := writeTestConfigFile(t, []byte("pools: [\n"))
	d, _, _ := newTestDrainer(&stubSlot{st: jobSt})
	var mu sync.Mutex
	res := runReload(t.Context(), &mu, slog.New(slog.DiscardHandler), home.Dir(t.TempDir()), configPath, d, nil, "test", "")
	if res.Accepted || len(res.FailedChecks) != 1 || res.FailedChecks[0].Name != "config-parse" {
		t.Errorf("got accepted=%v checks=%+v, want a config-parse failure", res.Accepted, res.FailedChecks)
	}
	if reason := d.Reason(); reason != "" {
		t.Errorf("drain reason = %q, want no drain", reason)
	}
}

func TestExitConfigVerdict(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	prefix := home.WorstCasePrefix()

	validPath := writeTestConfigFile(t, validConfigYAML(t, 1, "exit"))
	_, validSHA, err := home.LoadConfigSHA(validPath)
	if err != nil {
		t.Fatalf("valid config did not load: %v", err)
	}
	badKeyPath := writeTestConfigFile(t, []byte(`pools:
  - name: mac
    os: linux
    image: ghcr.io/example/img:latest
    count: 1
    target:
      org: example
    github:
      app_id: 1
      private_key_path: /nonexistent/key.pem
`))
	unparseablePath := writeTestConfigFile(t, []byte("pools: [\n"))

	const changed = "config changed during the drain"
	t.Run("an unchanged config lets the daemon exit", func(t *testing.T) {
		logs.Reset()
		if ok, d := exitConfigVerdict(log, validPath, prefix, validSHA); !ok {
			t.Errorf("got ok=false detail=%q, want ok", d)
		}
		if strings.Contains(logs.String(), changed) {
			t.Errorf("logged a change for an unchanged file:\n%s", logs.String())
		}
	})
	t.Run("a changed but valid config lets the daemon exit, and the check logs a warning", func(t *testing.T) {
		logs.Reset()
		if ok, d := exitConfigVerdict(log, validPath, prefix, "stalesha"); !ok {
			t.Errorf("got ok=false detail=%q, want ok", d)
		}
		if !strings.Contains(logs.String(), changed) {
			t.Errorf("want a warning about the change, got logs:\n%s", logs.String())
		}
	})
	t.Run("a missing GitHub App key keeps the daemon up", func(t *testing.T) {
		ok, d := exitConfigVerdict(log, badKeyPath, prefix, "")
		if ok || !strings.Contains(d, "github-client") {
			t.Errorf("got ok=%v detail=%q, want a github-client failure", ok, d)
		}
	})
	t.Run("a config that doesn't parse keeps the daemon up", func(t *testing.T) {
		ok, d := exitConfigVerdict(log, unparseablePath, prefix, "")
		if ok || !strings.Contains(d, "no longer parses") {
			t.Errorf("got ok=%v detail=%q, want a parse failure", ok, d)
		}
	})
}

// A config that does not parse refuses at config-parse, before any client
// construction or network check.
func TestPreflightReloadRefusesUnparseableConfig(t *testing.T) {
	dir := home.Dir(t.TempDir())
	path := dir.ConfigPath()
	if err := os.WriteFile(path, []byte("pools: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sha, failed, warnings := preflightReload(context.Background(), dir, path)
	if sha == "" {
		t.Error("sha empty for a readable (if unparseable) file")
	}
	if len(failed) != 1 || failed[0].Name != "config-parse" || failed[0].OK {
		t.Fatalf("failed = %+v, want one config-parse failure", failed)
	}
	if failed[0].Detail == "" {
		t.Error("config-parse failure has no detail for the operator")
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %+v, want none", warnings)
	}
}

// validConfigYAML is a minimal config that passes LoadConfig (these tests
// never construct GitHub clients, so the key path needn't exist).
func validConfigYAML(t *testing.T, count int, comment string) []byte {
	t.Helper()
	return []byte(`# ` + comment + `
pools:
  - name: mac
    os: darwin
    image: ghcr.io/example/img:latest
    count: ` + strconv.Itoa(count) + `
    target:
      org: example
    github:
      app_id: 1
      private_key_path: ` + testRSAKeyPath(t) + `
`)
}

// makeDoctor's config-drift check: green on an identical file (even after
// comment-only edits — comparison is post-defaulting struct equality, not
// a byte hash), FAIL with the reload hint on a semantic change, FAIL with
// the parse error on a broken file. Run with no clients and a cancelled
// context so the network checks fail instantly and only the local checks
// are interrogated.
func TestMakeDoctorConfigDrift(t *testing.T) {
	dir := home.Dir(t.TempDir())
	path := dir.ConfigPath()
	write := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(validConfigYAML(t, 1, "original"))
	cfg, err := home.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	drift := func() socket.DoctorCheck {
		t.Helper()
		for _, c := range makeDoctor(dir, path, cfg, nil, false)(ctx) {
			if c.Name == "config-drift" {
				return c
			}
		}
		t.Fatal("doctor suite has no config-drift check")
		return socket.DoctorCheck{}
	}

	if c := drift(); !c.OK {
		t.Errorf("identical file reported drift: %+v", c)
	}

	// Comment-only edit: same semantics, different bytes — must stay green.
	write(validConfigYAML(t, 1, "reworded comment"))
	if c := drift(); !c.OK {
		t.Errorf("comment-only edit reported drift: %+v", c)
	}

	// Semantic change: FAIL with the reload hint.
	write(validConfigYAML(t, 2, "original"))
	if c := drift(); c.OK || !strings.Contains(c.Detail, "runnyctl reload") {
		t.Errorf("semantic change not flagged with the reload hint: %+v", c)
	}

	// Broken file: FAIL with the parse error.
	write([]byte("pools: [\n"))
	if c := drift(); c.OK || c.Detail == "" {
		t.Errorf("broken file not flagged with the parse error: %+v", c)
	}
}
