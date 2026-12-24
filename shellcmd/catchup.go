package shellcmd

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
)

// catchup.go — the half of the sync loop that makes a dropped delivery a
// delay instead of a loss.
//
// # The failure
//
// Measured 2026-09-07 (`shellboot/bigcopy_load_test.go`): 2000 files
// dropped into a shared folder at once. The sender ingested and bound all
// 2000; **676 reached the receiver**; the copy then stopped for good, with
// no error on either side and `syncs` listing healthy throughout. The
// sender's subscription engine had discarded **2327** notifications
// because its delivery shards were full — a deliberate, counted,
// deadlock-avoiding drop in `ext/subscription/engine.go`.
//
// # Why the receiver has to be the one to fix it, and why on a timer
//
// The drop happens on the SENDER, before anything goes on the wire. The
// receiver is not behind — it was never told. There is no failed delivery
// to retry, no chain error to collect, and no counter on this side that
// moves. So a receiver cannot *detect* this at all; it can only re-derive
// the truth by asking the sender what it actually has, which is exactly
// what a backfill pass does.
//
// That is the whole justification for a periodic pass rather than an
// event-driven one. It is not polling for lack of a better idea; it is
// that the only local signal available is the absence of something we
// were never promised.
//
// # And the specification says so, which we found out afterwards
//
// EXTENSION-SUBSCRIPTION §5.5 (Gap Detection) ends: *"For guaranteed
// consistency, subscribers SHOULD periodically reconcile via GET on
// subscribed paths."* §6.3 property (ii) MUSTs the same outcome where a
// peer offers the mirror recipe — *"Convergence MUST hold under delivery
// loss."* **Delivery is best-effort by design; this loop is the SHOULD.**
// It was designed here from first principles over three days before
// anyone read that subsection, which is D20 Amendment 1's source.
//
// Reading it also produced the one finding worth routing, because §5.5's
// *primary* mechanism does not work for this workload. The
// `previous_hash` chain check detects a gap when a LATER notification on
// the same URI arrives with a mismatched predecessor — and a folder sync
// writes most paths exactly once, so a dropped notification is the only
// one that chain will ever carry and no successor arrives to mismatch.
// Of the 2327 drops above, the number `previous_hash` could have caught
// is zero. Routed as
// docs/outbox/SUBSCRIPTION-SATURATION-AND-THE-LAYER-BOUNDARY-2026-09-07.md.
//
// # Why this is affordable
//
// Because the backfill already short-circuits. `blob_resolve`'s F9 check
// compares the local file entity's blob hash against the incoming one and
// skips when they match, so a pass over an up-to-date folder transfers
// nothing. Measured over 2000 files: a recovering pass took ~700 ms and
// moved 1324 files; a pass with **nothing to do took 472 ms** — 0.24 ms
// per file, no writes, no disk churn.
//
// # Why the interval is measured from the END of a pass
//
// A ticker would stack passes on a folder big enough to take longer than
// the interval, and the failure mode of that is a peer that spends all its
// time catching up and reports itself busy forever. Sleeping *after* a
// pass makes a large folder self-space: the loop degrades to back-to-back
// passes rather than to unbounded concurrency.
//
// # What it deliberately does NOT do
//
// It does not dial. `Resync` uses the sync binding and the pooled
// connection, so this is safe to leave running in a GUI — unlike
// `Reconcile`, which dials every declared device and must never be wired
// to a timer or a panel refresh (see status.go). It also does not create,
// delete, or unmount anything: a catch-up is a read of the sender's folder
// plus writes into a mount the operator already agreed to.

// DefaultCatchUpInterval is the pause between the end of one catch-up
// pass and the start of the next.
//
// A minute is a compromise with its terms stated: long enough that a pass
// over a large folder is a rounding error on this peer's load, short
// enough that "it stopped part way" is a delay an operator does not
// notice rather than a support request. Nothing depends on the exact
// value — the loop is idempotent at any interval.
const DefaultCatchUpInterval = 60 * time.Second

// The adaptive band. The supervisor does not run at a fixed rate — it
// runs FAST while it is finding lost files and BACKS OFF once it stops.
//
// # Why adaptive rather than a fixed minute
//
// The two regimes are three orders of magnitude apart in urgency and
// identical in cost. A folder that has just taken a 2000-file burst is
// missing two thirds of itself and every second of delay is an operator
// staring at an incomplete directory; a folder that has been idle since
// yesterday needs a pass only to notice a change that delivery dropped,
// which is rare. A single interval has to be wrong for one of them.
//
// # The signal, and why the receiver has one at all
//
// The receiving peer cannot see the sender's drop counter, so it cannot
// detect "I am behind" directly. But it can read its own PASSES: a pass
// that recovered files means delivery is losing things right now, and a
// pass that recovered nothing means it is not. That is a purely local
// signal, needs no protocol change, and is exactly as accurate as the
// thing it is used for.
//
// # Why backing off is not just a cost saving
//
// Converging fast after a burst matters more than the average rate, and
// hammering during one is counterproductive: a pass taken in the middle
// of a burst reads a moving target and re-does most of its work on the
// next pass. Settling first and then reading the FINAL state is both
// cheaper and more correct — one pass over a settled folder gets
// everything, because a catch-up reads current state rather than
// replaying a change stream.
const (
	// MinCatchUpInterval is the floor while actively recovering.
	MinCatchUpInterval = 5 * time.Second
	// MaxCatchUpInterval is the HARD ceiling — the longest this loop will
	// ever wait, whatever a pass costs. It is not the resting rate; see
	// settledCeiling, which is usually much lower.
	MaxCatchUpInterval = 10 * time.Minute
	// catchUpBackoffFactor is how fast a settled loop backs off.
	catchUpBackoffFactor = 2
	// catchUpIdleDutyDivisor bounds what an IDLE folder is allowed to
	// cost: the resting interval is at least this many times the duration
	// of a pass, i.e. a settled folder occupies at most 1/N of the wall
	// clock. 100 → 1%.
	catchUpIdleDutyDivisor = 100
)

// catchUpBand is this loop's band. ⭐ **The RULE moved to
// `workbench.AdaptiveIntervalBand` and this is now the band it is applied
// with**, because `workbench.FolderFollow` needs the same rule for FILES
// A10-1's timer and a second implementation of it would rot. The numbers,
// their justification and the measurement behind them are unchanged and stay
// documented here, where they were earned; what left is the arithmetic.
var catchUpBand = workbench.AdaptiveIntervalBand{
	Base:            DefaultCatchUpInterval,
	Min:             MinCatchUpInterval,
	Max:             MaxCatchUpInterval,
	BackoffFactor:   catchUpBackoffFactor,
	IdleDutyDivisor: catchUpIdleDutyDivisor,
}

// settledCeiling is how far this loop is allowed to back off for a folder
// whose passes cost `passDuration` — DERIVED, where it used to be the flat
// MaxCatchUpInterval constant.
//
// # Why a constant ceiling was wrong, and it is the operator who said so
//
// The intervals double, so the PASSES land at t=0, 2 min, 6 min, 14 min,
// 24 min, and every 10 minutes after that. Four empty passes — about
// fourteen minutes of quiet — and the worst-case time to notice a change
// that missed live delivery is TEN MINUTES. On a folder where a pass costs
// a quarter of a second. The operator's words were *"doubling exponentially
// is not the right frequency, it grows too quickly"*, and the numbers agree:
// the back-off was buying a saving that was not needed and paying for it in
// the one currency this product is judged in.
//
// `SYNC-LIMITS` already named the underlying flaw as a known limitation —
// *"the catch-up rate adapts to whether it is finding anything, NOT to
// folder SIZE; a 100k-file folder uses the same ladder as a 10-file one"*.
// This is that limitation closed from the other end: the ladder is
// unchanged, and what it may climb TO is now a function of measured cost.
//
// An idle pass costs ~0.24 ms/file (SYNC-LIMITS §1), so:
//
//	   files   pass    ceiling  steady-state duty
//	     10    ~0 s      60 s   negligible
//	  1,000   0.24 s     60 s   0.4 %
//	 10,000   2.4 s       4 min 1 %
//	100,000    24 s      10 min 4 %   (hard cap)
//
// So an ordinary folder now rests at the base rate — which is also
// Syncthing's default rescan interval, and that is not a coincidence: it is
// the rate this class of tool has already converged on — while a folder big
// enough for a pass to actually cost something still backs away from it.
//
// The floor is DefaultCatchUpInterval and not something smaller because
// below that the loop stops being a safety net and starts being a poller.
func settledCeiling(passDuration time.Duration) time.Duration {
	return catchUpBand.SettledCeiling(passDuration)
}

// nextCatchUpInterval is the adaptive rule, as a pure function so it can
// be tested without a clock.
//
// A pass that RECOVERED something drops straight to the floor: we are
// behind and more is coming.
//
// A pass that left a folder INCOMPLETE drops to the floor too, and that
// arm is not a refinement of the first. A folder over `backfillWalkLimit`
// is covered one segment per pass, and a segment whose files were all
// already current recovers nothing while the folder is still thousands of
// files short. Reading that as "settled" is how this loop would take the
// C15 cursor fix and rebuild the defect on top of it — progress on every
// pass, and an hour between passes.
//
// Anything else backs off geometrically toward the ceiling, where the
// ceiling is DERIVED from what a pass costs (settledCeiling) rather than
// being a flat constant.
//
// The ramp is a GRADIENT and the configured rate is only where it starts,
// not a floor it snaps back to. An earlier version clamped the way up at
// `base`, which made the loop jump 5 s → 60 s in one step the moment a
// burst ended — losing every rate in between, which are exactly the ones
// worth having while a copy is still trickling in. Recovery is
// deliberately asymmetric: back off gently, return to the floor in ONE
// step (see the convergence test), because being slow to notice a burst
// is the failure an operator feels and being slow to relax is not.
//
// The anti-churn floor is the part that matters on a big folder: the
// next wait is never shorter than the pass that just ran, so the
// supervisor can never occupy more than half the wall clock however far
// behind it is. Without it, a folder whose pass takes 20 s would be
// passing back-to-back forever, which is the "don't churn on it"
// failure — it burns the peer, and it re-reads a moving target instead
// of letting the burst settle.
func nextCatchUpInterval(current, passDuration time.Duration, recovered, incomplete int) time.Duration {
	// The `busy` signal for THIS loop is `recovered > 0 || incomplete > 0`,
	// and the two arms are not a refinement of each other — see Incomplete's
	// own comment on CatchUpResult. The arithmetic is
	// workbench.AdaptiveIntervalBand.Next.
	return catchUpBand.Next(current, passDuration, recovered > 0 || incomplete > 0)
}

// CatchUpTrigger names WHAT STARTED a pass, because the answer decides
// whether the pass may establish a connection.
//
// # Where this rule comes from, which is no longer a MUST
//
// ⚠ It was one: `DOMAIN-LOCAL-FILES` A13-1, which this tree asked for and
// built. **It is withdrawn** — the rule left the app tier, `NETWORK` and
// the core at 0.8.4.15, on the ruling that when a host dials is the
// host's own business (architecture, 2026-12-09). `DOMAIN-LOCAL-FILES`
// 1.6 carries no such requirement, checked in the folded text.
//
// **The behaviour stays, as this product's own promise:** a folder whose
// other machine is switched off is not dialled on a clock, which is what
// `docs/STATUS.md` tells a user under its known limitations. Nothing
// upstream obliges it and nothing upstream forbids it. ⛔ Do not re-cite
// A13-1 as the authority for any of this — it is ours now, and a
// withdrawn MUST quoted as a live one is how this file would drift.
//
// # Why a pass has to carry this at all
//
// The posture composes two halves: a timer-started run reads **only over
// a connection already open**, and a run started by a real event
// (start-up, a change to what this peer keeps or whom with, a connection
// event) may dial — and must not be refused, which is the half that is
// easy to over-restrict.
//
// One pass body served both here, so nothing could tell them apart, and
// the half that was documented (`CatchUp` "does not dial") was never
// enforced: every remote read in a pass goes through the kernel's
// dispatch, which dials on a pool miss. The trigger is the distinction,
// carried into the pass rather than inferred from it.
//
// # Why the zero value dials
//
// The unset trigger behaves as `CatchUpPerson` — it dials. Of the two
// possible defaults that is the one whose failure mode is the quieter:
// a pass wrongly treated as a timer would silently stop catching a
// folder up after a restart, which reads as "sync is broken" with
// nothing in any log. A pass wrongly allowed to dial is caught by the
// gate (`FILES-NO-TIMER-DIAL`, files_a13_no_timer_dial_e2e_test.go),
// which is the enforcement point this split is worth nothing without.
type CatchUpTrigger int

const (
	// CatchUpPerson is the operator asking: the `catchup` verb, the GUI's
	// status refresh button. May dial.
	CatchUpPerson CatchUpTrigger = iota
	// CatchUpTimer is the supervisor's cadence. Does not dial — the one
	// restricted trigger, and the whole reason this type exists.
	CatchUpTimer
	// CatchUpStartup is the supervisor's opening pass. May dial — it is
	// a real event, and A10-1's restart rule.
	CatchUpStartup
	// CatchUpConnectionEvent is a peer becoming reachable. May dial, and
	// must: it is what completes a run for a holder that dialled in, the
	// last clause of `FILES-NO-TIMER-DIAL`.
	CatchUpConnectionEvent
)

// MayDial reports whether a pass started by this trigger is allowed to
// establish a connection to a holder it has none to.
//
// Only the timer is refused, and only the timer. Over-restricting is its
// own defect: a folder that never catches up after a restart is the
// failure a user actually reports, and it is silent.
func (t CatchUpTrigger) MayDial() bool { return t != CatchUpTimer }

func (t CatchUpTrigger) String() string {
	switch t {
	case CatchUpTimer:
		return "timer"
	case CatchUpStartup:
		return "start-up"
	case CatchUpConnectionEvent:
		return "connection event"
	default:
		return "person"
	}
}

// CatchUpResult is what one pass over every sync binding did.
type CatchUpResult struct {
	// Trigger is what started the pass. Reported because "nothing was
	// recovered" means different things for a pass that looked and one
	// that was not allowed to — see NotAttempted.
	Trigger CatchUpTrigger
	// Folders is the number of sync bindings the pass covered.
	Folders int
	// Recovered is the number of files this pass actually transferred —
	// i.e. how much had been silently lost. Zero is the healthy steady
	// state and is the number worth watching.
	Recovered int
	// AlreadyCurrent is what the F9 check skipped. It is the bulk of any
	// healthy pass and is reported so a reader can tell "nothing to do"
	// from "nothing happened".
	AlreadyCurrent int
	// Failed is per-file failures across all folders.
	Failed int
	// Incomplete is the number of folders whose walk hit
	// `backfillWalkLimit`, i.e. folders this pass knowingly did not
	// finish and will resume into on the next one.
	//
	// It exists because "recovered nothing" and "did not look at all of
	// it" are different facts and the back-off must not confuse them —
	// see nextCatchUpInterval. A pass over the first segment of a huge
	// folder can legitimately recover zero (everything in that segment
	// was already current) while the folder is still thousands of files
	// short, and backing off to the ceiling there is the old defect
	// wearing the loop's clothes.
	Incomplete int
	// NotAttempted is the number of folders this pass deliberately did
	// not look at because it was timer-started and holds no connection to
	// the holder (A13-1).
	//
	// ⛔ It is NOT a Problem and MUST NOT be rendered as one. "We did not
	// look" is the honest reading, and an operator who sees a problem row
	// for a laptop that is simply shut will either act on nothing or stop
	// reading the problems at all. It is also not a `Failed`: nothing was
	// attempted, so nothing failed.
	//
	// It is the local half of what the cross-implementation design calls
	// `not_attempted` with `looked: false` — the distinction between
	// "did nothing, all current" and "did nothing, could not look".
	NotAttempted int
	// NotAttemptedPeers are the holders behind NotAttempted, shortened,
	// so a surface can say WHICH folder is waiting on a connection
	// rather than only how many.
	NotAttemptedPeers []string
	// Problems name folders the pass could not cover, and why.
	Problems []string
	// Duration is how long the pass took.
	Duration time.Duration
	// At is when the pass finished, Unix milliseconds.
	AtMillis uint64
}

// Summary is one operator-facing line.
func (r CatchUpResult) Summary() string {
	if r.Folders == 0 {
		return "catch-up: no folders are being received"
	}
	s := fmt.Sprintf("catch-up over %d folder(s) in %s: %d recovered, %d already current",
		r.Folders, r.Duration.Round(time.Millisecond), r.Recovered, r.AlreadyCurrent)
	if r.Failed > 0 {
		s += fmt.Sprintf(", %d failed", r.Failed)
	}
	if r.NotAttempted > 0 {
		// Phrased as what it is — a folder nobody looked at — because the
		// number is only useful if the reader can tell it from a folder
		// that was checked and found current.
		s += fmt.Sprintf(", %d not looked at (no connection to the holder)", r.NotAttempted)
	}
	if len(r.Problems) > 0 {
		s += fmt.Sprintf(", %d problem(s)", len(r.Problems))
	}
	return s
}

// CatchUp runs one backfill pass over every sync binding this peer holds.
//
// Idempotent and safe to call at any time. It is the same operation the
// `resync` verb performs, over every folder instead of one — deliberately
// the SAME call and not a parallel implementation, so a fix to one is a
// fix to both.
func (ws *ShellWorkspace) CatchUp(ctx context.Context) (CatchUpResult, error) {
	return ws.CatchUpTriggered(ctx, CatchUpPerson)
}

// CatchUpTriggered is CatchUp with A13-1's question answered: what
// started this pass, and may it therefore dial.
//
// Every caller that is not the supervisor's timer wants `CatchUp`.
func (ws *ShellWorkspace) CatchUpTriggered(ctx context.Context, trigger CatchUpTrigger) (CatchUpResult, error) {
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		return CatchUpResult{}, fmt.Errorf("workspace has no local peer")
	}
	start := time.Now()
	res := CatchUpResult{Trigger: trigger}

	// ⭐ The pass's dialing posture, carried on its context into every
	// remote leg it issues: a restricted pass reads over a session
	// already open or refuses that leg with
	// `entitysdk.ErrNoOpenConnection` — without dialing.
	//
	// This is what the check below could not do. A pass is many
	// dispatches, so a host cannot enforce "do not dial" by looking once
	// before it starts: the link can be up at the check and gone at the
	// fourth read.
	//
	// The mark's history is worth knowing because it changes what may be
	// claimed: it was core `-I`'s, removed by 0.8.4.15 on the ruling that
	// when a host dials is the host's business, ours alone for one day,
	// and since 2026-12-10 the kernel's again as go's **SDK-tier**
	// option. ⇒ It reaches a dial made by a sub-dispatch inside an
	// extension — the one this repo missed for months — and there is no
	// check-then-dial race left. `entitysdk/nodial.go` states what is and
	// is not covered; read it before restating this anywhere.
	//
	// ⚠ The mark is NOT on the wire and cannot arrive from one — it is a
	// local context fact. So it restricts what THIS peer does and makes
	// no claim about the holder.
	if !trigger.MayDial() {
		ctx = entitysdk.ContextNoDial(ctx)
	}

	bindings, problems := workbench.LoadSyncBindings(ws.Local.Peer.Store())
	res.Problems = append(res.Problems, problems...)

	// Stable order, so two passes over the same state produce the same
	// report and a reader can diff them.
	sort.Slice(bindings, func(i, j int) bool {
		if bindings[i].RemotePeerID != bindings[j].RemotePeerID {
			return bindings[i].RemotePeerID < bindings[j].RemotePeerID
		}
		return bindings[i].Root < bindings[j].Root
	})

	for _, b := range bindings {
		if err := ctx.Err(); err != nil {
			res.Problems = append(res.Problems, "catch-up cancelled part way")
			break
		}
		res.Folders++

		// A13-1 [MUST]: a timer-started run may read only over a
		// connection already open. `hasOutboundConnection` and not
		// `IsConnected`/`ConnectedPeers` on purpose — a pass makes
		// REQUESTS, a dial-by-address authorizes the dialer only (AP63),
		// so their inbound connection in our pool is not a road we can
		// read over. That distinction is the 2026-09-03 defect; see
		// hasOutboundConnection's own comment.
		//
		// ⚠ This is a check BEFORE the pass, and it is kept even though
		// the mark above now covers the whole pass — for the REPORT, not
		// for the restriction. It names the holder in
		// `NotAttemptedPeers` without spending a dispatch to discover
		// what we already know, so a surface can say which folder is
		// waiting on a connection. The mark is the enforcement; this is
		// the cheap, informative short-circuit in front of it.
		if !trigger.MayDial() && !ws.hasOutboundConnection(b.RemotePeerID) {
			res.NotAttempted++
			res.NotAttemptedPeers = append(res.NotAttemptedPeers, shortPeer(b.RemotePeerID))
			continue
		}

		out, err := ws.ResyncContext(ctx, b.RemotePeerID, b.Root)
		if err != nil {
			// A peer that is offline is the ordinary case, not a fault:
			// the next pass covers it. Recorded, not escalated.
			res.Problems = append(res.Problems,
				fmt.Sprintf("folder %q from %s: %v", b.Root, shortPeer(b.RemotePeerID), err))
			continue
		}
		res.Recovered += out.Materialized
		res.AlreadyCurrent += out.AlreadyCurrent
		res.Failed += out.Failed
		if out.Truncated {
			res.Incomplete++
		}
		if out.NoOpenConnection {
			// The link went away part way through — the case the check
			// above cannot see. Counted as a folder we did not look at,
			// which is what it is: whatever this pass did recover is
			// already in the counts above, and nothing failed.
			//
			// ⛔ Not a Problem and not a Failed. See NotAttempted.
			res.NotAttempted++
			res.NotAttemptedPeers = append(res.NotAttemptedPeers, shortPeer(b.RemotePeerID))
		}
	}

	res.Duration = time.Since(start)
	res.AtMillis = uint64(time.Now().UnixMilli())
	return res, nil
}

// catchUpState is the workspace's memory of the supervisor.
type catchUpState struct {
	mu       sync.Mutex
	last     CatchUpResult
	haveOne  bool
	running  bool
	stop     func()
	interval time.Duration
}

// LastCatchUp returns the most recent pass, and whether one has happened.
//
// A surface needs both: "no drops recovered" and "nothing has run yet"
// are different claims, and rendering the second as the first is how a
// stalled supervisor reads as a healthy one.
func (ws *ShellWorkspace) LastCatchUp() (CatchUpResult, bool) {
	if ws == nil {
		return CatchUpResult{}, false
	}
	ws.catchUp.mu.Lock()
	defer ws.catchUp.mu.Unlock()
	return ws.catchUp.last, ws.catchUp.haveOne
}

// RunCatchUpOnce runs a pass and records it, unless one is already in
// flight — in which case it reports that rather than stacking.
func (ws *ShellWorkspace) RunCatchUpOnce(ctx context.Context) (CatchUpResult, bool) {
	return ws.runCatchUpOnce(ctx, CatchUpPerson)
}

// runCatchUpOnce is RunCatchUpOnce carrying A13-1's trigger. Unexported:
// the supervisor is the only caller that needs anything but `person`.
func (ws *ShellWorkspace) runCatchUpOnce(ctx context.Context, trigger CatchUpTrigger) (CatchUpResult, bool) {
	ws.catchUp.mu.Lock()
	if ws.catchUp.running {
		ws.catchUp.mu.Unlock()
		return CatchUpResult{}, false
	}
	ws.catchUp.running = true
	ws.catchUp.mu.Unlock()

	res, err := ws.CatchUpTriggered(ctx, trigger)

	ws.catchUp.mu.Lock()
	ws.catchUp.running = false
	if err == nil {
		ws.catchUp.last = res
		ws.catchUp.haveOne = true
	}
	ws.catchUp.mu.Unlock()
	return res, err == nil
}

// StartCatchUp runs adaptive catch-up passes until ctx is done, and
// returns a stop function.
//
// The FIRST pass runs immediately, which is the restart case: a peer that
// was down while the other side was writing has no notification coming for
// anything it missed, so without an opening pass those changes wait for
// the next unrelated write to that path — which may be never.
//
// # The three triggers this supervisor owns (FILES A13-1)
//
// The opening pass is `CatchUpStartup` and MAY dial; every later pass is
// `CatchUpTimer` and may not. Alone, those two would strand a folder
// whose holder was unreachable at start-up and came back later — the
// timer would skip it forever — so the supervisor also subscribes to
// peer lifecycle transitions and runs a `CatchUpConnectionEvent` pass
// when one becomes reachable. That third trigger is not a refinement:
// it is the last clause of `FILES-NO-TIMER-DIAL` ("on the holder
// dialing in, the run completes"), and without it the split is a
// regression dressed as conformance.
//
// `base` (<= 0 means DefaultCatchUpInterval) is where the adaptive ramp
// STARTS, not a rate it holds: the interval drops to MinCatchUpInterval
// while passes are recovering files and backs off toward
// MaxCatchUpInterval once they stop. See nextCatchUpInterval.
//
// The pause is taken AFTER a pass completes, so a folder large enough to
// take longer than the interval spaces itself instead of stacking.
func (ws *ShellWorkspace) StartCatchUp(ctx context.Context, base time.Duration) (stop func()) {
	if base <= 0 {
		base = DefaultCatchUpInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	ws.catchUp.mu.Lock()
	ws.catchUp.interval = base
	ws.catchUp.mu.Unlock()

	// A13-1's third trigger. Buffered and depth-1-coalescing: a burst of
	// transitions (a laptop waking, a flapping link) must not queue a
	// pass each — one pass covers every binding anyway.
	reachable := make(chan struct{}, 1)
	stopWatch := ws.watchForReachableHolders(reachable)

	go func() {
		defer close(done)
		timer := time.NewTimer(0) // fire immediately
		defer timer.Stop()
		interval := base
		trigger := CatchUpStartup
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			case <-reachable:
				// A connection event. The pass may dial, and the timer's
				// own schedule is left alone: this is an extra pass, not
				// a replacement for the next one.
				if !timer.Stop() {
					// Drain only if it had already fired, so the select
					// above does not see a stale tick.
					select {
					case <-timer.C:
					default:
					}
				}
				trigger = CatchUpConnectionEvent
			}
			res, ran := ws.runCatchUpOnce(ctx, trigger)
			if ran {
				interval = nextCatchUpInterval(interval, res.Duration, res.Recovered, res.Incomplete)
			}
			trigger = CatchUpTimer
			ws.catchUp.mu.Lock()
			ws.catchUp.interval = interval
			ws.catchUp.mu.Unlock()
			timer.Reset(interval)
		}
	}()

	return func() {
		stopWatch()
		cancel()
		<-done
	}
}

// watchForReachableHolders pokes `fire` when a peer becomes reachable,
// and returns a cancel.
//
// It reads `system/peer/status` transitions — the lifecycle signal the
// whole cohort shares — and not our own connection pool, for
// PeerLivenessModel's reason: the pool is local plumbing that disagrees
// with the tree whenever a connection is evicted without a demotion.
//
// It deliberately does NOT filter to peers we hold a binding with. A
// pass covers every binding and costs ~0.24 ms per already-current file,
// so the filter would buy nothing and would need the binding set read on
// every transition — a correctness surface for a saving that does not
// exist.
func (ws *ShellWorkspace) watchForReachableHolders(fire chan<- struct{}) (cancel func()) {
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		return func() {}
	}

	// ⭐ A TRANSITION WE DID NOT WITNESS IS NOT AN EVENT, and this line is
	// the whole correctness of the third trigger.
	//
	// `OnPeerLivenessChange` delivers, by documented design, "once per
	// already-recorded peer at subscription time so a consumer starts
	// from a complete picture" — right for the renderer it was built
	// for, wrong for a trigger. The status namespace is durable, so on a
	// peer with a persistent store every launch replays last week's
	// `connected` as though it had just happened.
	//
	// Measured, because the first version of this function did not have
	// this line: after a restart with no connection to the holder, a
	// `connection event` pass fired 250 ms after the supervisor started
	// and dialled — and it did so with the START-UP trigger disabled,
	// which is how the seed was found. Two things were wrong with that.
	// It made `FILES-RESUMES-WITHOUT-A-LINK` pass for the wrong reason,
	// masking the trigger it exists to test. And a dial on every launch
	// for every peer ever recorded is a cadence that dials, which is the
	// setting A13-1 says this convention does not turn on.
	//
	// The predicate is the subscription's own clock: a record stamped
	// before we started watching is history. A stamp of zero is history
	// too — a record with no time is not a witness to anything.
	since := uint64(time.Now().UnixMilli())

	return ws.Local.Peer.OnPeerLivenessChange(func(l entitysdk.PeerLiveness) {
		// `Connected()` is a question about the RECORD, not the network,
		// and that is the right question here: the pass that follows
		// makes its own attempt and reports what it finds. A transition
		// to connected is a reason to LOOK, never a claim about reach.
		if !l.Connected() {
			return
		}
		if l.ConnectedAt < since && l.LastSeen < since {
			return
		}
		select {
		case fire <- struct{}{}:
		default: // a pass is already pending; one covers everything
		}
	})
}

// CatchUpInterval is the supervisor's current wait, and whether one is
// running.
//
// Surfaced because the adaptive rate is the difference between "this
// folder is being watched closely" and "this folder is checked twice an
// hour", and an operator looking at a stale folder needs to know which
// they are in. A rate a surface cannot report is one nobody can trust.
func (ws *ShellWorkspace) CatchUpInterval() (time.Duration, bool) {
	if ws == nil {
		return 0, false
	}
	ws.catchUp.mu.Lock()
	defer ws.catchUp.mu.Unlock()
	return ws.catchUp.interval, ws.catchUp.stop != nil
}

// EnableCatchUp starts the supervisor for the lifetime of the process
// and remembers how to stop it.
//
// context.Background() and not a caller's context on purpose: this is a
// process-lifetime loop owned by the workspace, and binding it to
// whatever context happened to be in scope at bootstrap is how a
// background loop ends up cancelled by a startup timeout and nobody
// notices for a week. Callers that need it stopped call StopCatchUp.
//
// Calling it twice replaces the running supervisor rather than adding a
// second one.
func (ws *ShellWorkspace) EnableCatchUp(interval time.Duration) {
	ws.StopCatchUp()
	stop := ws.StartCatchUp(context.Background(), interval)
	ws.catchUp.mu.Lock()
	ws.catchUp.stop = stop
	ws.catchUp.mu.Unlock()
}

// StopCatchUp stops the supervisor if one is running, and waits for the
// in-flight pass to finish. Safe to call when none is.
func (ws *ShellWorkspace) StopCatchUp() {
	if ws == nil {
		return
	}
	ws.catchUp.mu.Lock()
	stop := ws.catchUp.stop
	ws.catchUp.stop = nil
	ws.catchUp.mu.Unlock()
	if stop != nil {
		stop()
	}
}
