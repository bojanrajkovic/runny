//go:build darwin

package opacl

import (
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bojanrajkovic/runny/internal/bounded"
)

// containsUser reports whether ops includes username.
func containsUser(ops []Operator, username string) bool {
	return slices.ContainsFunc(ops, func(o Operator) bool { return o.User == username })
}

// testGrantee and testReadOnlyGrantee are system accounts that exist on every
// Mac. Neither is the user who runs the tests.
const (
	testGrantee         = "daemon"
	testReadOnlyGrantee = "_www"
)

func requireGrantee(t *testing.T) {
	t.Helper()
	if _, err := user.Lookup(testGrantee); err != nil {
		t.Skipf("test principal %q not present on this host: %v", testGrantee, err)
	}
}

// newOperatorHome returns a temp home directory whose access list has an
// operator entry for testGrantee, as install-daemon would write it.
func newOperatorHome(t *testing.T, ctx bounded.Context) string {
	t.Helper()
	homeDir := t.TempDir()
	if err := addACE(ctx, OperatorACE(testGrantee), homeDir); err != nil {
		t.Fatal(err)
	}
	return homeDir
}

// List returns an empty list and a nil error for a directory without an extended
// ACL, where acl_get_file returns NULL.
func TestListUnreadableDirHasNoOperators(t *testing.T) {
	dir := t.TempDir()
	ops, err := List(dir)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(ops) != 0 {
		t.Errorf("expected no operators on a plain dir, got %+v", ops)
	}
}

// On a real install, the home dir has a read-write entry for the operator and a
// read-only entry for the service account. List must return only the operator,
// because an account needs write access to connect to the socket.
func TestListExcludesReadOnlyACE(t *testing.T) {
	requireGrantee(t)
	if _, err := user.Lookup(testReadOnlyGrantee); err != nil {
		t.Skipf("test principal %q not present on this host: %v", testReadOnlyGrantee, err)
	}
	ctx, cancel := bounded.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	homeDir := newOperatorHome(t, ctx)
	// Stamp the exact read-only ACE serviceACE writes (sysdaemon.go), minus
	// write/append/execute/directory-management — no import of sysdaemon to
	// avoid a package cycle; the literal is pinned by
	// TestACEsPinned in internal/sysdaemon.
	readOnlyACE := "user:" + testReadOnlyGrantee + " allow " +
		"list,search,read,readattr,readextattr,readsecurity,file_inherit,directory_inherit"
	if err := addACE(ctx, readOnlyACE, homeDir); err != nil {
		t.Fatal(err)
	}

	ops, err := List(homeDir)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !containsUser(ops, testGrantee) {
		t.Errorf("real operator missing: %+v", ops)
	}
	if containsUser(ops, testReadOnlyGrantee) {
		t.Errorf("read-only (no write) ACE counted as an operator: %+v", ops)
	}
}

// Files that the daemon creates in the home don't inherit the operator entry, so
// removing the entry from the home dir ends all of the operator's access.
func TestNewFilesDoNotInheritOperatorEntry(t *testing.T) {
	requireGrantee(t)
	u, err := user.Lookup(testGrantee)
	if err != nil {
		t.Skipf("test principal %q not present: %v", testGrantee, err)
	}
	ctx, cancel := bounded.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	homeDir := newOperatorHome(t, ctx)

	// Create the files after adding the entry, because macOS copies inheritable
	// entries only when it creates a file.
	sub := filepath.Join(homeDir, "vms")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(sub, "clone.img")
	if err := os.WriteFile(artifact, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{sub, artifact} {
		ids, err := ListIDs(p)
		if err != nil {
			t.Fatalf("ListIDs(%s): %v", p, err)
		}
		if slices.Contains(ids, u.Uid) {
			t.Errorf("%s inherited an operator entry, so removing the home dir's entry wouldn't remove it", p)
		}
	}
}

// The operator entry doesn't inherit, and the daemon re-creates its 0600 socket on
// every start. Without StampSocket, a restart would lock every operator out.
func TestStampSocketReachesEveryOperator(t *testing.T) {
	requireGrantee(t)
	u, err := user.Lookup(testGrantee)
	if err != nil {
		t.Skipf("test principal %q not present: %v", testGrantee, err)
	}
	ctx, cancel := bounded.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	homeDir := newOperatorHome(t, ctx)

	sock := filepath.Join(homeDir, "runnyd.sock")
	if err := os.WriteFile(sock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ids, err := ListIDs(sock); err != nil || slices.Contains(ids, u.Uid) {
		t.Fatalf("precondition: the fresh socket should carry no operator entry, got %v (%v)", ids, err)
	}

	if err := StampSocket(ctx, homeDir, sock); err != nil {
		t.Fatalf("StampSocket: %v", err)
	}
	ids, err := ListIDs(sock)
	if err != nil {
		t.Fatalf("ListIDs(sock): %v", err)
	}
	if !slices.Contains(ids, u.Uid) {
		t.Errorf("operator %s cannot reach the re-created socket: %v", testGrantee, ids)
	}
}
