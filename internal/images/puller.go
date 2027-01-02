package images

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bojanrajkovic/runny/internal/bounded"
	"github.com/bojanrajkovic/runny/internal/obs"
	"github.com/bojanrajkovic/runny/internal/oci"
	"github.com/bojanrajkovic/runny/internal/tart"
)

// ensureResult is the terminal outcome of an image pull, delivered to every
// subscriber that shared the puller.
type ensureResult struct {
	digest string
	bundle tart.Bundle
	err    error
}

// imagePuller runs one pull of one image bundle directory and sends the result,
// success or error, to every current subscriber. One per destDir, tracked in
// pullerRegistry. oci.PullTo also lets only one pull write to a directory at a
// time (pullLocks). The puller adds the shared result: when a pull fails, the
// slots waiting on it all receive that error instead of each repeating the pull.
type imagePuller struct {
	destDir string
	ref     oci.Ref // pinned to the resolved digest
	stall   time.Duration
	log     *slog.Logger
	events  obs.Emitter // nil-safe; establishes this puller's pull scope

	// startedAt anchors the pull-duration metric; pullBytes accumulates
	// transferred bytes (fed by realAttempt's progress callback, which runs on
	// this goroutine — atomic because tests and future callers may feed from
	// elsewhere).
	startedAt time.Time
	pullBytes atomic.Int64

	// ctx is the puller's lifetime context, cancelled when the last subscriber
	// leaves (or on terminal). Not a bounded.Context: the actual network ops get
	// their bounds from realAttempt's stall watch; this is a deliberate lifetime
	// context, not a bounded one. It carries this puller's own pull scope
	// (obs.WithPull), so every emit through it — realAttempt's OCI traffic
	// included — attributes to this pull, never to any subscriber's cycle.
	ctx    context.Context
	cancel context.CancelFunc

	// attempt runs the pull. acquireImagePull sets it to realAttempt, and tests
	// replace it.
	attempt func(ctx context.Context) (string, error)

	mu         sync.Mutex
	subs       map[chan ensureResult]func(string) // sub -> its live-status reporter
	terminal   *ensureResult                      // set once; nil while pulling
	stopped    bool                               // terminal reached or last-out; never reused
	lastDetail string                             // replayed to a late joiner
}

var (
	pullerRegistryMu sync.Mutex
	pullerRegistry   = map[string]*imagePuller{}
)

// acquireImagePull subscribes report to the shared pull of dir, starting the
// puller if this is the first subscriber. The returned release MUST be called
// (defer it): it drops the subscription and, when it was the last, stops the
// puller. ref must be digest-pinned; all subscribers of one dir necessarily
// resolved the same digest because dir is content-addressed
// (home.ImageBundleDir embeds the digest).
func (e *Ensurer) acquireImagePull(dir string, ref oci.Ref, report func(string)) (chan ensureResult, func()) {
	proto := &imagePuller{
		destDir: dir, ref: ref, stall: e.StallBudget, log: e.log(), events: e.Events,
	}
	proto.attempt = proto.realAttempt
	return acquirePuller(dir, report, proto)
}

// acquirePuller registers proto and starts it if dir has no live puller, then
// subscribes report. proto is consumed only when this is the first subscriber;
// otherwise the existing puller is reused. Split out so tests can supply a proto
// with stubbed seams. Lock order pullerRegistryMu -> p.mu.
func acquirePuller(dir string, report func(string), proto *imagePuller) (chan ensureResult, func()) {
	pullerRegistryMu.Lock()
	p := pullerRegistry[dir]
	created := p == nil
	if created {
		now := time.Now()
		pctx, cancel := context.WithCancel(context.Background())
		pctx = obs.WithPull(pctx, proto.events, obs.PullRef{
			ID: pullID(dir), Ref: proto.ref.String(), Digest: proto.ref.Digest,
		})
		proto.ctx = pctx
		proto.cancel = cancel
		proto.subs = map[chan ensureResult]func(string){}
		proto.startedAt = now
		p = proto
		pullerRegistry[dir] = p
	}
	sub := make(chan ensureResult, 1)
	p.mu.Lock()
	// Registry invariant: a puller present in the registry is live — finish and
	// unsubscribe both delete it from the registry under pullerRegistryMu in the
	// same critical section that marks it stopped — so here terminal==nil and
	// stopped==false. Adding the subscriber before releasing pullerRegistryMu
	// means a finish that runs the instant we unlock still delivers to it.
	p.subs[sub] = report
	last := p.lastDetail
	p.mu.Unlock()
	pullerRegistryMu.Unlock()
	// KindPullStarted waits until both locks are released (an installed
	// emitter is a caller-supplied callback — obs.Emitter's contract puts the
	// must-not-block burden on whoever installs it, not on us, and calling it
	// while holding the one global pullerRegistryMu would let a slow emitter
	// serialize every pool/slot's pull acquisition daemon-wide) but MUST still
	// happen before go p.run() starts: run() is what can emit KindHTTP,
	// KindDetail, or even KindPullFinished, so starting it first would let
	// this pull scope's first-ever event be something other than
	// KindPullStarted — the bracket a consumer opens something at.
	if created {
		obs.Emit(p.ctx, obs.Event{Kind: obs.KindPullStarted})
		go p.run()
	}
	if last != "" && report != nil {
		report(last) // a late joiner sees the current progress immediately
	}
	return sub, func() { p.unsubscribe(sub) }
}

// unsubscribe drops sub and, when it was the last subscriber, stops the puller:
// cancel the lifetime ctx (interrupting any in-flight pull) and delete the
// registry entry. Lock order is always pullerRegistryMu -> p.mu, matching
// acquireImagePull and finish, so the three never deadlock.
func (p *imagePuller) unsubscribe(sub chan ensureResult) {
	pullerRegistryMu.Lock()
	p.mu.Lock()
	delete(p.subs, sub)
	if len(p.subs) == 0 && !p.stopped {
		p.stopped = true
		p.cancel()
		if pullerRegistry[p.destDir] == p {
			delete(pullerRegistry, p.destDir)
		}
	}
	p.mu.Unlock()
	pullerRegistryMu.Unlock()
}

// finish records the terminal outcome, removes the puller from the registry, and
// delivers the result to every current subscriber exactly once. Idempotent: a
// second call (e.g. the panic recover after a normal finish) is a no-op.
func (p *imagePuller) finish(res ensureResult) {
	pullerRegistryMu.Lock()
	p.mu.Lock()
	if p.terminal != nil {
		p.mu.Unlock()
		pullerRegistryMu.Unlock()
		return
	}
	p.terminal = &res
	p.stopped = true
	subs := p.subs
	p.subs = map[chan ensureResult]func(string){}
	if pullerRegistry[p.destDir] == p {
		delete(pullerRegistry, p.destDir)
	}
	p.mu.Unlock()
	pullerRegistryMu.Unlock()
	p.cancel() // release the lifetime ctx; run() has returned by now
	// Only the winner of the terminal==nil guard reaches here, so
	// KindPullFinished records exactly once per underlying pull —
	// subscriber count and finish/panic double-calls can't inflate it.
	dur, bytes := time.Since(p.startedAt), p.pullBytes.Load()
	obs.Emit(p.ctx, obs.Event{Kind: obs.KindPullFinished, PullInfo: &obs.PullEvent{
		Outcome: obs.OutcomeOf(res.err), Error: obs.ErrText(res.err), Duration: dur, Bytes: bytes,
	}})
	for sub := range subs {
		sub <- res // buffered size 1, never blocks, delivered once
	}
}

// run is the puller goroutine. It attempts the pull once and sends the result
// to every subscriber. A panic is converted into a terminal error so subscribers
// can never hang waiting on a dead puller (the silent-failure shape this project
// kills).
//
// Not every return path calls finish() (see the two ctx.Err() checks below):
// the last subscriber leaving before the attempt resolves is a deliberate
// no-fabricated-outcome no-op, not a bug. But something still has to close the
// pull's trace span (KindPullStarted opened one), so this defer checks
// p.terminal — already the one flag finish() sets, from any call site, guarded
// by p.mu — and emits KindPullAbandoned exactly when finish() never ran. No new
// state to track: this reuses the guard finish() already has.
func (p *imagePuller) run() {
	defer func() {
		if r := recover(); r != nil {
			p.finish(ensureResult{err: fmt.Errorf("image puller for %s panicked: %v", p.ref, r)})
			return
		}
		p.mu.Lock()
		abandoned := p.terminal == nil
		p.mu.Unlock()
		if abandoned {
			obs.Emit(p.ctx, obs.Event{Kind: obs.KindPullAbandoned})
		}
	}()
	if p.ctx.Err() != nil {
		return // last subscriber left, or shutting down
	}
	dig, err := p.attempt(p.ctx)
	if err == nil {
		// prepareBundleDisk runs here, inside the single actor every
		// concurrent slot's Ensure subscribes to — never in Ensure's own
		// subscriber-side code, which every subscriber reaches
		// independently and would race the (windows-only) VHDX
		// conversion N times for one pull. A late, non-subscriber Ensure
		// for this same digest can still reach its own cache-hit
		// conversion call concurrently with this one (see images.go);
		// vhdxConvertLocks serializes the two against the same dir.
		bundle := tart.Bundle(p.destDir)
		release, lerr := oci.AcquireSlot(p.ctx, &vhdxConvertLocks, p.destDir, "VHDX conversion of "+p.destDir, nil)
		if lerr != nil {
			p.finish(ensureResult{err: fmt.Errorf("preparing bundle disk: %w", lerr)})
			return
		}
		perr := prepareBundleDiskFn(bundle)
		release()
		if perr != nil {
			// PullTo's own temp-dir+rename already guarantees "complete
			// bundle or nothing landed" for the raw pull; a failure here
			// would otherwise leave that guarantee broken specifically
			// for this (windows-only) step — disk.img present, no
			// disk.vhdx, but still passing Verify (which accepts
			// either), so a later Ensure would treat this half-converted
			// bundle as a permanent cache hit with no self-heal (exactly
			// the class of bug PullTo's own cache-hit check already
			// exists to prevent, for a different cause). Wipe it so the
			// next attempt re-pulls and re-converts from scratch. Safe
			// unconditionally: this actor is the sole owner of destDir
			// until finish() below hands it off.
			_ = os.RemoveAll(p.destDir)
			p.finish(ensureResult{err: fmt.Errorf("preparing bundle disk: %w", perr)})
			return
		}
		// Finish even if the last subscriber left mid-attempt: the bundle
		// really landed (the next cycle cache-hits it), so the terminal
		// outcome — and its pull metric — must exist. Nobody waits on the
		// broadcast (subs is empty), and finish's registry delete is
		// guarded, so a successor puller for the same dir is untouched.
		p.finish(ensureResult{digest: dig, bundle: bundle})
		return
	}
	if p.ctx.Err() != nil {
		return // cancelled during the attempt; nobody is waiting
	}
	// The puller never retries. Each subscriber's state machine waits out its
	// backoff, then starts or joins a new pull.
	p.finish(ensureResult{err: err})
}

// realAttempt runs one pull and cancels it if no bytes arrive for p.stall.
// stallErr reports the stall as the cause when the watch cancels a transfer.
func (p *imagePuller) realAttempt(ctx context.Context) (string, error) {
	stall := bounded.NewStall()
	wctx, cancel := stall.Watch(ctx, p.stall)
	defer cancel()
	prog := newProgress(p.report, p.log, p.stall)
	defer prog.stop()
	client := oci.NewClient()
	client.Progress = func(n int64) {
		stall.Feed(n)
		prog.feed(n)
		p.pullBytes.Add(n)
	}
	dig, err := client.PullTo(wctx, p.ref, p.destDir)
	if err != nil {
		return "", stallErr(wctx, err, fmt.Sprintf("pulling %s", p.ref))
	}
	return dig, nil
}

// report fans a live status line out to every current subscriber and emits
// it as a KindDetail on the puller's own pull scope, so runny.progress.last
// is visible against the pull, not just against each subscribing cycle.
// Subscribers are snapshotted under p.mu and the closures invoked OUTSIDE
// it: each reporter is a slot's setDetail, which takes the slot mutex, so
// calling it under p.mu would invert the lock order into slot.mu -> p.mu.
func (p *imagePuller) report(detail string) {
	// Gate on obs.Live before building the payload: this fires up to once a
	// second for the life of a multi-GiB pull, and with telemetry off (the
	// documented default) there is no emitter to read a DetailEvent anyway.
	if obs.Live(p.ctx) {
		obs.Emit(p.ctx, obs.Event{Kind: obs.KindDetail, Detail: &obs.DetailEvent{Text: detail}})
	}
	p.mu.Lock()
	p.lastDetail = detail
	reporters := make([]func(string), 0, len(p.subs))
	for _, r := range p.subs {
		if r != nil {
			reporters = append(reporters, r)
		}
	}
	p.mu.Unlock()
	for _, r := range reporters {
		r(detail)
	}
}
