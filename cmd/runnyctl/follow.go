package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/protobuf/encoding/protojson"

	runnyv1 "github.com/bojanrajkovic/runny/proto/runny/v1"
)

const (
	// reloadTimeout limits the Reload RPC. The daemon checks the new config
	// during the call, and the network checks can take up to a minute.
	reloadTimeout = 90 * time.Second
	// probeCallTimeout limits one short RPC. A running daemon answers in
	// milliseconds.
	probeCallTimeout = 2 * time.Second
	// restartPollInterval is the time between status polls during a reload.
	restartPollInterval = time.Second
)

// waitOpts holds the limits that the operator can set on a reload's wait.
type waitOpts struct {
	respawnTimeout time.Duration // how long to wait while no daemon answers
	overallTimeout time.Duration // limit on the reload and the wait (0 = none)
}

// reconnectEverySecond limits gRPC's delay between connection attempts. The
// default delay grows past 20 seconds during a long restart, and every poll
// during the delay fails even if the new daemon is up.
func reconnectEverySecond() grpc.DialOption {
	b := backoff.DefaultConfig
	b.MaxDelay = restartPollInterval
	return grpc.WithConnectParams(grpc.ConnectParams{Backoff: b, MinConnectTimeout: 20 * time.Second})
}

// reloadMethod is a gRPC client call matching both Reload and UpgradeReload:
// both use ReloadRequest / ReloadResponse, so the method is interchangeable.
type reloadMethod func(context.Context, *runnyv1.ReloadRequest) (*runnyv1.ReloadResponse, error)

// plainReload adapts the daemon's plain Reload RPC to reloadMethod, for the two
// --wait callers (ReloadCmd, edit-config) that don't need UpgradeReload's
// config-parse-deferral semantics.
func (c *ctl) plainReload(ctx context.Context, req *runnyv1.ReloadRequest) (*runnyv1.ReloadResponse, error) {
	return c.client.Reload(ctx, req)
}

// reloadWait runs the reload (via method), then waits for a new daemon process
// to load the config that the reload checked.
func (c *ctl) reloadWait(ctx context.Context, reason string, method reloadMethod, opts waitOpts) error {
	if opts.overallTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.overallTimeout)
		defer cancel()
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	fmt.Fprintln(c.err, "validating config against startup checks (network checks may take up to a minute)…")
	rctx, rcancel := context.WithTimeout(ctx, reloadTimeout)
	resp, err := method(rctx, &runnyv1.ReloadRequest{Reason: reason})
	rcancel()
	if err != nil {
		if errors.Is(context.Cause(rctx), context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("the reload preflight did not finish within %s; the daemon may be wedged — check `runnyctl status`", durString(reloadTimeout))
		}
		return err
	}
	if !resp.GetAccepted() {
		if c.json {
			_ = c.emit(resp)
			return fmt.Errorf("reload refused")
		}
		return c.renderReload(resp) // prints the failed checks, returns the refusal error
	}
	if !c.json {
		_ = c.renderReload(resp)
	}

	st, msg, err := c.awaitRestart(ctx, resp, opts.respawnTimeout)

	if c.json {
		emitErr := c.emitReloadWait(resp, st)
		if err != nil {
			return err
		}
		return emitErr
	}
	if err != nil {
		return err
	}
	if msg != "" {
		fmt.Fprintln(c.out, msg)
	}
	return nil
}

// awaitRestart polls the daemon's status until the boot ID changes, which means
// that a new process answered. It returns the new process's status, and the
// message and error from respawnVerdict. The status is nil if no new process
// answered.
func (c *ctl) awaitRestart(ctx context.Context, accepted *runnyv1.ReloadResponse, respawnTimeout time.Duration) (*runnyv1.GetStatusResponse, string, error) {
	say := func(line string) {
		if !c.json {
			fmt.Fprintln(c.err, line)
		}
	}
	saySilent := sync.OnceFunc(func() { say("the daemon stopped answering; waiting for the new one…") })
	sayHeld := sync.OnceFunc(func() {
		say("the daemon can't restart because the config file is no longer valid. Fix the file with `runnyctl edit-config`, and the daemon will restart.")
	})

	say("the daemon accepted the reload and will restart when running jobs finish. If you press Ctrl-C, the reload still finishes.")
	tick := time.NewTicker(restartPollInterval)
	defer tick.Stop()
	var silentSince time.Time // zero while a daemon answers
	for {
		pctx, cancel := context.WithTimeout(ctx, probeCallTimeout)
		st, err := c.client.GetStatus(pctx, &runnyv1.GetStatusRequest{})
		cancel()
		switch {
		case err == nil && st.GetBootId() != accepted.GetAcceptingBootId():
			msg, verr := respawnVerdict(st, accepted.GetConfigSha256())
			return st, msg, verr
		case err == nil:
			silentSince = time.Time{}
			if st.GetExitHeld() {
				sayHeld()
			}
		case ctx.Err() != nil:
			return nil, "", c.cancelled(ctx)
		default:
			saySilent()
			if silentSince.IsZero() {
				silentSince = time.Now()
			}
			if time.Since(silentSince) >= respawnTimeout {
				return nil, "", fmt.Errorf("no daemon answered for %s, so the restart may have failed. Check `runnyctl status` and the daemon's error log. The last error was: %v",
					durString(respawnTimeout), err)
			}
		}
		select {
		case <-ctx.Done():
			return nil, "", c.cancelled(ctx)
		case <-tick.C:
		}
	}
}

// respawnVerdict compares a new daemon's config with the config that the reload
// checked. It returns an error if they differ.
func respawnVerdict(st *runnyv1.GetStatusResponse, wantSHA string) (string, error) {
	if got := st.GetConfigSha256(); got != wantSHA {
		return "", fmt.Errorf(
			"daemon respawned on config %s, NOT the config you reloaded (%s); the on-disk file changed during the drain",
			shortHex(got), shortHex(wantSHA),
		)
	}
	note := ""
	if d := st.GetDraining(); d != "" {
		note = " (the new daemon is already draining again: " + d + ")"
	}
	return "reloaded: respawned on config " + shortHex(wantSHA) + note, nil
}

// emitReloadWait writes the accepted reload and the new daemon's status as one
// JSON document. It omits respawn if no new daemon answered.
func (c *ctl) emitReloadWait(accepted *runnyv1.ReloadResponse, respawn *runnyv1.GetStatusResponse) error {
	mo := protojson.MarshalOptions{Multiline: true, Indent: "  "}
	acceptedJSON, err := mo.Marshal(accepted)
	if err != nil {
		return err
	}
	wrapper := struct {
		Accepted json.RawMessage `json:"accepted"`
		Respawn  json.RawMessage `json:"respawn,omitempty"`
	}{Accepted: acceptedJSON}
	if respawn != nil {
		respawnJSON, err := mo.Marshal(respawn)
		if err != nil {
			return err
		}
		wrapper.Respawn = respawnJSON
	}
	b, err := json.MarshalIndent(wrapper, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(c.out, string(b))
	return err
}

// cancelled returns an error if the overall timeout ended the wait. After
// Ctrl-C, it prints a note and returns nil, because the operator chose to stop
// waiting.
func (c *ctl) cancelled(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		return errors.New("stopped waiting because the wait reached the --timeout limit; the reload continues on the daemon. Check it with `runnyctl status`")
	}
	fmt.Fprintln(c.err, "\nstopped waiting; the reload continues on the daemon. Check it with `runnyctl status`")
	return nil
}
