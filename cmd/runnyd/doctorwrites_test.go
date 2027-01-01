package main

import (
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/bojanrajkovic/runny/internal/home"
)

// seedDiagnosableHome scaffolds a home with a config file in it — the shape a
// doctor pass runs against. Returns the home and its config path.
func seedDiagnosableHome(t *testing.T) (home.Dir, string) {
	t.Helper()
	dir := home.Dir(t.TempDir())
	if err := dir.Ensure(); err != nil {
		t.Fatalf("scaffolding the home: %v", err)
	}
	path := dir.ConfigPath()
	if err := os.WriteFile(path, []byte("pools: []\n"), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return dir, path
}

// snapshotTree records every path under root with its mode and, for regular
// files, a content hash — so a before/after comparison catches a created file,
// a re-moded one, and a SAME-LENGTH rewrite alike. The last of those is not
// hypothetical: instance-id is a fixed width for a given hostname, so a check
// that rewrote rather than created it would slip past a size comparison, and
// it is the single path most likely to regress here.
func snapshotTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		digest := "dir"
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			digest = fmt.Sprintf("%x", sha256.Sum256(b))[:12]
		}
		out = append(out, rel+" "+info.Mode().String()+" "+digest)
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	sort.Strings(out)
	return out
}

func TestCheckRunnerNamespace(t *testing.T) {
	const note = "longest possible"
	short := &home.Config{Pools: []home.PoolConfig{{Name: "mac", Count: 1}}}
	long := &home.Config{Pools: []home.PoolConfig{{Name: strings.Repeat("p", 64), Count: 1}}}
	cases := []struct {
		name     string
		prefix   string
		cfg      *home.Config
		wantOK   bool
		wantNote bool
	}{
		{"saved prefix, short pool name", "host-00112233", short, true, false},
		{"saved prefix, long pool name", "host-00112233", long, false, false},
		{"worst-case prefix, short pool name", home.WorstCasePrefix(), short, true, true},
		{"worst-case prefix, long pool name", home.WorstCasePrefix(), long, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := checkRunnerNamespace(tc.prefix, tc.cfg)
			if c.OK != tc.wantOK {
				t.Errorf("OK = %v, want %v (detail %q)", c.OK, tc.wantOK, c.Detail)
			}
			if !strings.Contains(c.Detail, tc.prefix) {
				t.Errorf("detail = %q, want it to include the prefix %q", c.Detail, tc.prefix)
			}
			if got := strings.Contains(c.Detail, note); got != tc.wantNote {
				t.Errorf("detail = %q, want the worst-case note: %v", c.Detail, tc.wantNote)
			}
		})
	}
}

// instance-id is a hostname slug plus four random bytes — not a secret, and it
// sits inside a 0700 home. 0600 predates the artifact-mode loosening and is
// what turns a stray root-created id into a permanent startup failure for the
// service account.
func TestInstanceIDIsGroupAndWorldReadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows mode bits are inert: Go reports 0666 for every file")
	}
	dir, _ := seedDiagnosableHome(t)
	if _, err := dir.InstancePrefix(); err != nil {
		t.Fatalf("generating the instance id: %v", err)
	}
	st, err := os.Stat(dir.InstanceIDPath())
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if st.Mode().Perm() != 0o644 {
		t.Errorf("instance-id mode = %v, want 0644 (readable inside the 0700 home)", st.Mode().Perm())
	}
}

// -doctor must only read the home. runDoctorMode's comment explains why.
func TestDoctorSuiteWritesNothingToAReadOnlyHome(t *testing.T) {
	dir, configPath := seedDiagnosableHome(t)
	gh := httptest.NewServer(http.NotFoundHandler())
	defer gh.Close()
	// The image name has invalid syntax, so the image check fails before it contacts
	// a registry.
	config := `pools:
  - name: p
    os: linux
    image: "not an image"
    count: 1
    target:
      org: example
    github:
      app_id: 1
      api_base: ` + gh.URL + `
      private_key_path: ` + testRSAKeyPath(t) + `
`
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("writing %s: %v", configPath, err)
	}
	logger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(logger) })

	before := snapshotTree(t, dir.String())
	// runDoctorMode returns this error only after it runs the checks.
	if err := runDoctorMode("", dir); err == nil || !strings.Contains(err.Error(), "check(s) failed") {
		t.Fatalf("runDoctorMode err = %v, want failed checks", err)
	}
	after := snapshotTree(t, dir.String())

	if !slices.Equal(before, after) {
		t.Errorf("-doctor changed the home:\n before: %v\n  after: %v", before, after)
	}
}
