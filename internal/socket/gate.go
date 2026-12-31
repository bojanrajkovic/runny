package socket

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/bojanrajkovic/runny/internal/opacl"
)

// operatorGate checks the caller's operator access at the start of every call.
// It reads the access list on homeDir each time, so after an account is removed
// from the list, the gate rejects its next call, even over an open connection.
// Streams that are already open continue.
type operatorGate struct {
	homeDir string
}

// newOperatorGate returns a gate for homeDir's access list, or nil if the daemon
// shouldn't check callers. Set armed to true only for a system daemon on a
// platform where checkCallers is true. newOperatorGate also returns nil when
// peerCredSupported is false, because the gate would then reject every caller.
func newOperatorGate(armed bool, homeDir string) *operatorGate {
	if !armed || !peerCredSupported {
		return nil
	}
	slog.Info("checking operator access on every call", "home_dir", homeDir)
	return &operatorGate{homeDir: homeDir}
}

// check returns nil if the caller may use the daemon, and PermissionDenied
// otherwise, including when it can't identify the caller or read the access
// list. A privileged caller (see peerAuth.Privileged) always passes, because it
// has no entry on the list.
func (g *operatorGate) check(ctx context.Context) error {
	id, privileged, ok := peerID(ctx)
	if !ok {
		return status.Error(codes.PermissionDenied, "operator check: could not identify the calling account")
	}
	if privileged {
		return nil
	}
	// Call HasID instead of ListIDs. On Windows, ListIDs looks up each account's
	// name, and an unreachable domain controller would lock out every operator.
	ok, err := opacl.HasID(g.homeDir, id)
	if err != nil {
		return status.Errorf(codes.PermissionDenied, "operator check: reading the operators' access list: %v", err)
	}
	if !ok {
		return status.Error(codes.PermissionDenied, "your account isn't an operator of this daemon. "+
			"To become an operator, run `runnyctl install-daemon --operator <your account>` from an elevated prompt")
	}
	return nil
}

// unary checks the caller of a unary call. It runs inside recoveryUnary, which
// must stay outermost to catch panics.
func (g *operatorGate) unary(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if err := g.check(ctx); err != nil {
		return nil, err
	}
	return handler(ctx, req)
}

// stream checks the caller once, when the stream opens.
func (g *operatorGate) stream(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	if err := g.check(ss.Context()); err != nil {
		return err
	}
	return handler(srv, ss)
}
