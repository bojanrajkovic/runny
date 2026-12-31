package socket

import (
	"context"
	"os/exec"
	"os/user"
	"runtime"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/bojanrajkovic/runny/internal/opacl"
)

// testGrantee is a system account that exists on every Mac. It isn't the user who
// runs the tests.
const testGrantee = "daemon"

// granteeID returns testGrantee's uid as a string, the form that peerID and
// opacl use.
func granteeID(t *testing.T) string {
	t.Helper()
	u, err := user.Lookup(testGrantee)
	if err != nil {
		t.Skipf("test principal %q not present on this host: %v", testGrantee, err)
	}
	return u.Uid
}

// editACL runs chmod on dir with an access list flag, such as +a or -N.
func editACL(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "/bin/chmod", append(args, dir)...).CombinedOutput(); err != nil {
		t.Fatalf("chmod %v %s: %v: %s", args, dir, err, out)
	}
}

func TestOperatorGateUnarmedWhenNotSystemDaemon(t *testing.T) {
	if g := newOperatorGate(false, "/irrelevant"); g != nil {
		t.Fatalf("newOperatorGate(false, ...) = %v, want nil", g)
	}
}

// The gate must accept root without reading the access list, because root isn't on
// it.
func TestOperatorGateRootAlwaysPasses(t *testing.T) {
	g := &operatorGate{homeDir: t.TempDir()}
	if err := g.check(asOperator(t.Context(), 0)); err != nil {
		t.Fatalf("check(uid 0) = %v, want nil", err)
	}
}

func TestOperatorGateRejectsUnidentifiedCaller(t *testing.T) {
	g := &operatorGate{homeDir: t.TempDir()}
	err := g.check(t.Context()) // no peer in the context
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("code = %v, want PermissionDenied", status.Code(err))
	}
}

func TestOperatorGateRejectsAccountNotOnTheList(t *testing.T) {
	g := &operatorGate{homeDir: t.TempDir()}
	err := g.check(asOperatorID(t.Context(), "S-1-5-21-1111111111-2222222222-3333333333-1001"))
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("code = %v, want PermissionDenied", status.Code(err))
	}
}

// The gate reads the access list on every call, so a change to the list applies
// to the caller's next call without a new connection.
func TestOperatorGateFollowsTheAccessList(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("this test edits a macOS access list")
	}
	homeDir := t.TempDir()
	g := &operatorGate{homeDir: homeDir}
	ctx := asOperatorID(t.Context(), granteeID(t))

	expect := func(when string, want codes.Code) {
		t.Helper()
		called := false
		_, err := g.unary(ctx, nil, nil, func(context.Context, any) (any, error) { called = true; return nil, nil })
		if status.Code(err) != want || called != (want == codes.OK) {
			t.Errorf("unary %s: code = %v, handler called = %v; want code %v", when, status.Code(err), called, want)
		}
		called = false
		err = g.stream(nil, &fakeServerStream{ctx: ctx}, nil, func(any, grpc.ServerStream) error { called = true; return nil })
		if status.Code(err) != want || called != (want == codes.OK) {
			t.Errorf("stream %s: code = %v, handler called = %v; want code %v", when, status.Code(err), called, want)
		}
	}

	expect("before the entry is added", codes.PermissionDenied)
	editACL(t, homeDir, "+a", opacl.OperatorACE(testGrantee))
	expect("with the entry", codes.OK)
	editACL(t, homeDir, "-N")
	expect("after the entry is removed", codes.PermissionDenied)
}

// fakeServerStream implements only Context, the one method that
// operatorGate.stream calls.
type fakeServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (f *fakeServerStream) Context() context.Context { return f.ctx }
