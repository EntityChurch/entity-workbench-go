package workbench

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// folder_follow.go — **the standing pull.** A folder that keeps itself the
// same on two devices, with nobody typing anything.
//
// # What was missing, and it was the whole product
//
// `folder pull` converges a folder once, when a person runs it. Everything
// else in this repo's folder story is *one act by one person*: share, accept,
// pull, fetch. **Nothing kept a folder in step.** core-go's 2026-11-24 review
// of both application seats found the same gap on each — neither this repo nor
// `entity-browser-rust` had a standing continuation that keeps a folder
// current — and named it as the spec's intended design: *each peer subscribes
// to the other side's revision head, and a pull runs when it changes.*
//
// That is what this file is. The three properties it buys, none of which the
// one-shot road has:
//
//	headless    nobody asks; a commit on the far side is the trigger.
//	deletes     a pull carries the deletion marker (F-11), so a delete
//	            travels — the live mirror road's permanent hole.
//	catch-up    a follower that was off, or disconnected, converges on its
//	            first run rather than waiting for the next change.
//
// # ⛔ Why this is a WATCHER and not a pure continuation chain
//
// The spec's shape is *a continuation installed on the peer runs a revision
// pull when the head changes*, and `shellcmd/cmd_revision_follow.go` proves
// this tree can build exactly that declaratively. **It is not sufficient for a
// folder, and the reason is F-14's second leg.**
//
// A pull converges the folder's *records*. The bytes are a separate,
// **per-file, iterative** leg ([FetchFolderBytes]) — and a continuation cannot
// iterate on the caller side. That is not our opinion: it is why `pull` exists
// as one dispatched operation at all, stated in the kernel's own handler
// (*"folding the trie walk into one op is what makes the operation
// chain-expressible; continuation transforms cannot iterate on the caller
// side"*). ⇒ **a pure-continuation standing pull converges records and never
// brings a byte**, which is precisely the hole that made `folder pull` useless
// to a person until the byte leg landed. Rebuilding it headless would be
// rebuilding it.
//
// There is a second reason, smaller and also real: F-13 requires the **agreed**
// merge rule on every pull, which means reading the counterpart's folder record
// and comparing *at pull time*. A continuation's params are fixed when it is
// installed, so a chain would pin the rule as it was that day and silently
// apply it after either side changed theirs.
//
// ⚠ **What we give up by this choice, said plainly:** the follower runs in our
// process. A peer with no workbench loaded follows nothing. The declaration
// below is durable so a restart restores it, but between the crash and the
// restart nothing converges. **A records-only continuation chain would survive
// that and is a legitimate thing to add beside this** — as a second road for
// the records, not as a replacement — and it is not built.
//
// # The three records, and only the middle one is ours
//
//	system/subscription/{id}         KERNEL, on the REMOTE peer: the
//	                                 subscription on their revision head.
//	app/workbench/folder-follows/…   OURS. The declaration below.
//	files/{id}/…                     the folder itself, converged by the pull.
//
// `sync_binding.go` earned the durable half the hard way: a mapping held only
// in a handler's memory survives a restart on the kernel's side and nowhere on
// ours, and every delivery then answers 404. This record is that lesson applied
// before the bug rather than after it.

// FolderFollowPrefix is where the declaration of each followed folder lives.
//
// Under `app/workbench/`, which is ours to extend — and **outside `files/`,
// which is the part that matters**: anything under the folder's own prefix
// travels to every device by construction (F-7), and *which peer this device
// follows* is a per-device fact. F-14 states the general rule for the same
// reason about which bytes a device keeps.
const FolderFollowPrefix = "app/workbench/folder-follows/"

// FolderFollowType is the entity type at FolderFollowPrefix.
const FolderFollowType = "workbench/folder-follow"

// FolderFollowBindingData is the durable declaration of one followed folder.
type FolderFollowBindingData struct {
	// RemotePeerID is the peer whose head we subscribed to.
	RemotePeerID string `cbor:"remote_peer_id"`
	// FolderID is the folder on THIS peer.
	FolderID string `cbor:"folder_id"`
	// RemoteFolderID is the folder's id on the counterpart when it differs.
	// Empty means the same id — see [FolderBytesOptions.RemoteFolderID] for
	// why the two-people case makes them differ by construction.
	RemoteFolderID string `cbor:"remote_folder_id,omitempty"`
	// HeadPath is the counterpart's revision-head path this follow watches.
	// **Stored rather than derived**, for [SyncBindingData.SourcePrefix]'s
	// reason: it is the key the subscription was made on, and a record that
	// held only the folder id would force every reader to re-derive it —
	// including after the derivation changed.
	HeadPath string `cbor:"head_path"`
	// SubscriptionID is the kernel subscription this follow established, so a
	// teardown cancels exactly the one it created rather than pattern-matching
	// for something that looks like it.
	SubscriptionID string `cbor:"subscription_id"`
}

// FolderFollowKey is the single path segment one follow is stored under.
//
// Composite for [SyncBindingData]'s reason: one peer may hold several of our
// folders and one folder may be followed from several peers, so neither half is
// unique alone. A folder id is lowercase hex (F-1) and a Base58 peer-id
// contains no `.`, so splitting on the last `.` always recovers both.
func FolderFollowKey(remotePeerID, folderID string) string {
	return remotePeerID + "." + folderID
}

// FolderFollowPath is where one follow's declaration is bound.
func FolderFollowPath(remotePeerID, folderID string) string {
	return FolderFollowPrefix + FolderFollowKey(remotePeerID, folderID)
}

// SaveFolderFollow binds the declaration.
func SaveFolderFollow(st *Store, d FolderFollowBindingData) error {
	if st == nil {
		return fmt.Errorf("SaveFolderFollow: nil store")
	}
	if d.RemotePeerID == "" || d.FolderID == "" {
		return fmt.Errorf("SaveFolderFollow: peer and folder are both required")
	}
	_, err := st.Put(FolderFollowPath(d.RemotePeerID, d.FolderID), FolderFollowType, d)
	return err
}

// LoadFolderFollows reads every follow declared on this peer.
//
// ⚠ A record that does not decode is **skipped and counted**, never read as a
// zero value: a zero `FolderFollowBindingData` names the empty peer and the
// empty folder, and a restore that acted on one would subscribe to nothing and
// report success. F-8's rule, one plane over.
func LoadFolderFollows(st *Store) (out []FolderFollowBindingData, undecodable []string) {
	if st == nil {
		return nil, nil
	}
	for _, e := range st.List(FolderFollowPrefix) {
		rel, under := RelativeUnder(e.Path, FolderFollowPrefix)
		if !under || rel == "" || strings.Contains(rel, "/") {
			continue
		}
		ent, ok := st.Get(e.Path)
		if !ok {
			continue
		}
		if ent.Type != FolderFollowType {
			undecodable = append(undecodable, e.Path+" (type "+ent.Type+")")
			continue
		}
		var d FolderFollowBindingData
		if err := ecf.Decode(ent.Data, &d); err != nil {
			undecodable = append(undecodable, e.Path+" ("+err.Error()+")")
			continue
		}
		out = append(out, d)
	}
	return out, undecodable
}

// RemoveFolderFollow drops one declaration. Reports whether something was
// there, which is what lets `folder unfollow` distinguish *stopped* from
// *there was nothing to stop*.
func RemoveFolderFollow(st *Store, remotePeerID, folderID string) (bool, error) {
	if st == nil || remotePeerID == "" || folderID == "" {
		return false, nil
	}
	return st.Remove(FolderFollowPath(remotePeerID, folderID))
}

// FolderFollowTrigger says what caused one run, which is the first thing to
// know when a folder is not converging: *has it run at all.*
const (
	// FolderFollowTriggerStart is the catch-up run [StartFolderFollow] makes
	// before it returns. ⭐ **It is not an optimization.** A subscription fires
	// on *change*, so a follower that starts after the counterpart's last
	// commit would sit there, correctly subscribed, holding a stale folder,
	// until the far side happened to write again.
	FolderFollowTriggerStart = "start"
	// FolderFollowTriggerHead is the counterpart's head moving.
	FolderFollowTriggerHead = "head-change"
	// FolderFollowTriggerTimer is the periodic run, and it is the one FILES
	// A10-1 makes a `[MUST]`.
	//
	// ⛔ **Why a head subscription is not enough, which is the whole of
	// A10-1's second bullet.** Every other trigger here depends on the far
	// side *writing*. So a file the holder once failed to serve — refused,
	// dropped, over the frame budget, unreachable for a minute — waits until
	// somebody edits the folder, and *that person is not coming*. The records
	// are converged, the head is equal at both ends, nothing retries, and
	// nothing reports a problem. `FILES-SWEEP-RETRIES` is the falsifier and
	// this constant is the fix.
	//
	// It is also what makes a declared follow resume after a restart with no
	// `connect` typed: a run that cannot reach the counterpart is a cheap
	// failed run, and the next tick tries again. **It does not dial** — see
	// [FolderFollow.ensureSubscribed].
	FolderFollowTriggerTimer = "timer"
)

// DefaultFolderFollowInterval is where a settled follower rests.
//
// A minute, which is `shellcmd`'s catch-up base and Syncthing's default
// rescan interval — not a coincidence, it is the rate this class of tool has
// converged on. A10-1 leaves the interval to the host (*"The interval is the
// host's"*), and `folderFollowBand` makes the resting rate a function of what
// a pass actually costs rather than this constant alone.
const DefaultFolderFollowInterval = 60 * time.Second

// folderFollowBand is this loop's adaptive band — the rule is
// [AdaptiveIntervalBand] and the numbers are `shellcmd/catchup.go`'s, because
// both loops exist for the same reason at the same cost.
//
// ⚠ **`busy` here is *this run left bytes pending or a path conflicted*, and
// deliberately NOT *this run failed*.** An unreachable holder backs off: A10-1's
// SHOULD is that an unreachable holder ends the byte leg toward it for the run,
// and a 5-second retry against a peer that is switched off is the opposite of
// that.
var folderFollowBand = AdaptiveIntervalBand{
	Base:            DefaultFolderFollowInterval,
	Min:             5 * time.Second,
	Max:             10 * time.Minute,
	BackoffFactor:   2,
	IdleDutyDivisor: 100,
}

// FolderFollowRun is what one convergence attempt did. **Every field exists
// because a surface has to be able to say which part worked**: a run that
// merged the records and could not reach the bytes is a different state from a
// run that never reached the counterpart, and both are different from a clean
// one.
type FolderFollowRun struct {
	// Seq counts runs from 1, so *it has never run* is distinguishable from
	// *it ran and did nothing*.
	Seq int
	// Trigger is one of the FolderFollowTrigger constants.
	Trigger string
	// MergeStatus is the pull's status — "fast_forward", "merged",
	// "merged_with_conflicts", "remote_empty".
	MergeStatus string
	// Conflicts is the paths the merge could not decide.
	Conflicts []string
	// RuleAgreed is F-13's comparison: false means the pull ran under the
	// fallback rule because the two sides do not hold the same one.
	RuleAgreed bool
	// Fetched and Pending are the byte leg's accounting.
	Fetched, Pending int
	// Retryable is the subset of Pending another run on this connection could
	// still bring — [FolderBytes.Retryable].
	//
	// ⚠ **It is the loop's `busy` signal and Pending is not.** A folder whose
	// only gap is a file too large for this connection (D-5) is pending
	// forever and is **settled**: keying the cadence on Pending would hold
	// that follower at the 5-second floor permanently, re-asking for a file
	// the connection cannot carry, which is the exact loop D-5 exists to end.
	Retryable int
	// Err is why this run did not complete, and it is a REASON and never a
	// flag. Empty means the run completed; it does not mean every byte
	// arrived — that is Pending.
	Err string
	// Duration is what this run cost. It is the input to the next interval
	// ([AdaptiveIntervalBand.SettledCeiling]), so a big folder backs away
	// from its own cost instead of occupying the peer — which is the reason
	// the field exists rather than being observability.
	Duration time.Duration
}

// busy reports whether this run leaves work another run on this connection
// could make progress on — the cadence's only signal (see [folderFollowBand]).
//
// ⛔ **Three things are deliberately NOT busy, and each one was a way to build
// a loop that never rests or never retries:**
//
//   - **`Err != ""`.** An unreachable counterpart backs off; A10-1's SHOULD is
//     that an unreachable holder ends the byte leg toward it for the run, and a
//     five-second retry against a switched-off peer is the opposite.
//   - **`Pending` without `Retryable`.** That is D-5's state: a file too large
//     for this connection is pending forever and asking again cannot change
//     it. Keying on Pending holds the follower at the floor permanently,
//     re-asking for a file the connection cannot carry — the exact loop D-5
//     exists to end.
//   - **A clean run.** Nothing to do is the whole point of backing off.
func (r FolderFollowRun) busy() bool {
	return r.Retryable > 0 || len(r.Conflicts) > 0
}

// Converged reports whether this run left the folder fully here: the records
// merged and every file's bytes are on this device.
//
// ⚠ Deliberately **not** called `OK`. F-14's whole point is that a pull
// succeeding and the folder being here are different claims, and a field named
// `OK` is how the second gets written when only the first is true.
func (r FolderFollowRun) Converged() bool {
	return r.Err == "" && r.Pending == 0 && len(r.Conflicts) == 0
}

// FolderFollowOptions carries what is not derivable.
type FolderFollowOptions struct {
	// RemoteFolderID is the folder's id on the counterpart, when it differs.
	RemoteFolderID string
	// OnRun, if set, is called after every run with that run's result. The
	// channel for a surface to update itself; the follower never blocks on it
	// for long, but a slow callback slows the next run, so a renderer should
	// hand off rather than draw inside it.
	OnRun func(FolderFollowRun)
	// HistoryLimit bounds the retained run history. Zero means
	// [DefaultFolderFollowHistory].
	HistoryLimit int
	// Interval is where this follower's timer rests. Zero means
	// [DefaultFolderFollowInterval]. The loop adapts within the band from
	// here, so this is the starting rate and not a fixed period.
	Interval time.Duration
	// ResumeUnreachable makes a counterpart that cannot be reached a
	// RECORDED RUN rather than a failed start.
	//
	// ⭐ **This is the difference between the two callers, and it is a real
	// distinction rather than a knob.** A person typing `folder follow` is
	// making an assertion about a peer they expect to be there, and a typo
	// should fail in their face. A **restore at boot** is replaying a
	// declaration the person already made, at a moment when nothing has
	// dialled anything yet — and failing there would report every declared
	// follow as broken on every cold start. With this set, the follower is
	// established, says why it has not converged, and converges on the first
	// tick after a route to the counterpart exists.
	ResumeUnreachable bool
}

// DefaultFolderFollowHistory is how many runs a follower remembers.
//
// Bounded because this is a long-running loop whose whole job is to run often,
// and an unbounded slice in one of those is the accounting discipline's own
// example of a leak nobody notices until a week-long session.
const DefaultFolderFollowHistory = 32

// FolderFollow is one running follower. Start it with [StartFolderFollow] and
// stop it with [FolderFollow.Stop].
type FolderFollow struct {
	ap             *entitysdk.AppPeer
	folderID       string
	remotePeer     string
	remoteFolderID string
	headPath       string
	limit          int
	onRun          func(FolderFollowRun)
	events         []string
	base           time.Duration

	stop chan struct{}
	done chan struct{}

	mu   sync.Mutex
	sub  *entitysdk.Subscription
	runs []FolderFollowRun
	seq  int
}

// subscription reads the current subscription under the lock. ⚠ `sub` moved
// under `mu` when the timer gained the ability to RE-subscribe: before that it
// was written once before the loop started, and a plain field was safe.
func (f *FolderFollow) subscription() *entitysdk.Subscription {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sub
}

func (f *FolderFollow) setSubscription(sub *entitysdk.Subscription) {
	f.mu.Lock()
	f.sub = sub
	f.mu.Unlock()
}

// FolderID, RemotePeer and HeadPath report what this follower is following.
func (f *FolderFollow) FolderID() string   { return f.folderID }
func (f *FolderFollow) RemotePeer() string { return f.remotePeer }
func (f *FolderFollow) HeadPath() string   { return f.headPath }

// SubscriptionID is the kernel subscription behind this follower, and is
// empty when there is none — which is a real state now that a follower
// outlives its subscription (see [FolderFollowOptions.ResumeUnreachable]).
func (f *FolderFollow) SubscriptionID() string {
	sub := f.subscription()
	if sub == nil {
		return ""
	}
	return sub.ID()
}

// Subscribed reports whether this follower currently holds a head
// subscription. **Distinct from running**: a follower with no subscription is
// still converging on its timer, which is what A10-1 requires of it, and a
// surface that reported it as stopped would send a person to re-issue a follow
// that is working.
func (f *FolderFollow) Subscribed() bool { return f.subscription() != nil }

// Runs is the retained run history, oldest first.
func (f *FolderFollow) Runs() []FolderFollowRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]FolderFollowRun(nil), f.runs...)
}

// Last is the most recent run, and false when it has never run — which is a
// real state and not a zero value.
func (f *FolderFollow) Last() (FolderFollowRun, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.runs) == 0 {
		return FolderFollowRun{}, false
	}
	return f.runs[len(f.runs)-1], true
}

// StartFolderFollow subscribes to the counterpart's revision head for this
// folder and converges the folder on every change, plus once immediately.
//
// It returns after the catch-up run, so the caller's first report is a
// measurement rather than a promise — [FolderFollow.Last] is populated. A
// catch-up run that fails does **not** fail the start: the follow is
// established, the counterpart may simply be unreachable this second, and
// tearing the subscription down for that would make a transient outage look
// like a configuration error.
//
// The caller persists the declaration with [SaveFolderFollow]; this function
// does not, because *following right now* and *declared to follow* are
// different facts and the shell owns the second one.
func StartFolderFollow(
	ctx context.Context,
	ap *entitysdk.AppPeer,
	folderID, remotePeer string,
	opts FolderFollowOptions,
) (*FolderFollow, error) {
	if ap == nil {
		return nil, fmt.Errorf("StartFolderFollow: nil peer")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return nil, err
	}
	remoteID := folderID
	if opts.RemoteFolderID != "" {
		if err := filesplane.ValidateFolderID(opts.RemoteFolderID); err != nil {
			return nil, fmt.Errorf("remote folder id: %w", err)
		}
		remoteID = opts.RemoteFolderID
	}
	if strings.TrimSpace(remotePeer) == "" {
		return nil, fmt.Errorf("StartFolderFollow: no counterpart named")
	}
	limit := opts.HistoryLimit
	if limit <= 0 {
		limit = DefaultFolderFollowHistory
	}
	base := opts.Interval
	if base <= 0 {
		base = DefaultFolderFollowInterval
	}

	// The counterpart's head for THEIR copy of the folder. The derivation is
	// the kernel's (`entitysdk.RevisionHeadPath` → `revision.PrefixHash`) and
	// is never restated here: it is a derive-to-meet value, so two peers that
	// compute it differently construct different keys, find nothing, and
	// nothing fails loudly.
	headPath := entitysdk.RevisionHeadPath(remotePeer, filesplane.ContentPrefix(remoteID))

	f := &FolderFollow{
		ap: ap, folderID: folderID, remotePeer: remotePeer, remoteFolderID: remoteID,
		headPath: headPath, limit: limit, onRun: opts.OnRun, base: base,
		// `created` as well as `updated`: the counterpart may have no history
		// for this folder yet, in which case their head does not exist and the
		// first commit CREATES it. Watching only `updated` follows a folder
		// that is already being written and silently never starts for a folder
		// that is not.
		events: []string{"created", "updated"},
		stop:   make(chan struct{}), done: make(chan struct{}),
	}

	if err := f.ensureSubscribed(); err != nil {
		if !opts.ResumeUnreachable {
			return nil, err
		}
		// Established, not converging, and SAYING SO. The timer retries both
		// the subscription and the run.
		f.record(FolderFollowRun{Trigger: FolderFollowTriggerStart, Err: err.Error()})
		go f.loop(ctx)
		return f, nil
	}

	f.runOnce(ctx, FolderFollowTriggerStart)
	go f.loop(ctx)
	return f, nil
}

// ensureSubscribed establishes the head subscription if this follower has
// none. Idempotent, and cheap when already subscribed.
//
// ⚠ **It does not dial, and that is load-bearing.** `SubscribeAt` requires a
// connection to the counterpart to already exist; with none it fails, cheaply,
// and this follower stays on its timer. That is the same rule
// `shellcmd/catchup.go` keeps and for the same reason: a loop that dials is a
// loop that must never be left running in a GUI. ⇒ A declared follow resumes
// on the first tick after *something else* has a route to the counterpart —
// the person connecting, or the reconciler — and never by opening one itself.
func (f *FolderFollow) ensureSubscribed() error {
	if f.subscription() != nil {
		return nil
	}
	sub, err := f.ap.SubscribeAt(f.remotePeer, f.headPath, entitysdk.SubscribeOpts{
		Events: f.events,
	})
	if err != nil {
		return fmt.Errorf("subscribe to %s's head for folder %s at %s: %w",
			f.remotePeer, f.remoteFolderID, f.headPath, err)
	}
	f.setSubscription(sub)
	return nil
}

// loop converges on every head change until Stop, the subscription's delivery
// authorization expiring, or the context ending.
//
// ⛔ **The three ways this ends are kept apart on purpose.** A follower that
// stopped because its delivery token expired looks exactly like one that is
// working, from the outside — no error, no delivery, a folder quietly drifting.
// Each exit records a final run carrying its reason, so the last thing
// [FolderFollow.Last] reports is *why it is no longer following*.
// ⭐ **And the fourth way it does NOT end is the timer**, which is why none of
// the three exits above may be reached by a subscription simply going away.
// A10-1 `[MUST]`s a trigger that does not depend on the counterpart's head
// moving, so a lost subscription demotes this follower to its timer and the
// timer re-establishes it — where the first version of this loop returned, and
// a five-second network blip therefore stopped a folder converging until the
// process restarted.
func (f *FolderFollow) loop(ctx context.Context) {
	defer close(f.done)

	interval := f.base
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		// Re-read each iteration: the timer arm can replace it, and a nil
		// subscription yields nil channels, which block forever — exactly the
		// right behaviour, because then the timer is the only live arm.
		var subDone <-chan struct{}
		var subEvents <-chan entitysdk.ChangeEvent
		if sub := f.subscription(); sub != nil {
			subDone, subEvents = sub.Done(), sub.Events()
		}

		select {
		case <-f.stop:
			return
		case <-ctx.Done():
			f.record(FolderFollowRun{Trigger: FolderFollowTriggerHead,
				Err: "stopped: " + ctx.Err().Error()})
			return
		case <-subDone:
			// Closed or expired, and the two are different: ask rather than
			// reading *closed* as *expired*. Either way this follower keeps
			// going on its timer — it records WHY the head arm is gone, and
			// the next tick tries to re-establish it. A fresh subscription
			// mints a fresh delivery token, so re-subscribing is also the
			// remedy for the expiry.
			sub := f.subscription()
			reason := "the head subscription closed"
			if sub != nil && sub.Expired() {
				reason = fmt.Sprintf("the subscription's delivery authorization expired at %s",
					sub.DeliveryExpiresAt().Format("2006-01-02 15:04:05"))
			}
			f.setSubscription(nil)
			f.record(FolderFollowRun{Trigger: FolderFollowTriggerHead,
				Err: reason + " — this folder now converges on its timer, " +
					"and the next run tries to re-establish the subscription"})
		case _, ok := <-subEvents:
			if !ok {
				// The channel is gone; same demotion as Done, without a
				// second sentence about it.
				f.setSubscription(nil)
				continue
			}
			run := f.runOnce(ctx, FolderFollowTriggerHead)
			interval = f.reschedule(timer, interval, run)
		case <-timer.C:
			// The subscription first: a follower that lost it, or never had
			// one, gets it back here and not from a person re-typing the verb.
			// A failure is recorded by the run below rather than separately —
			// an unreachable counterpart is ONE fact, and reporting it twice
			// per tick is how a run history becomes unreadable.
			subErr := f.ensureSubscribed()
			run := f.runOnce(ctx, FolderFollowTriggerTimer)
			if run.Err == "" && subErr != nil {
				run.Err = subErr.Error()
				f.amendLast(run)
			}
			interval = f.reschedule(timer, interval, run)
		}
	}
}

// reschedule sets the next tick from what the run just cost and whether there
// is still work to do. See [folderFollowBand] for what `busy` means here.
func (f *FolderFollow) reschedule(timer *time.Timer, current time.Duration, run FolderFollowRun) time.Duration {
	next := folderFollowBand.Next(current, run.Duration, run.busy())
	// Drain-free reset: this timer has already fired on every path that
	// reaches here except the head arm, where a pending tick is simply
	// brought forward — which is harmless, because a run is idempotent.
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(next)
	return next
}

// amendLast replaces the most recent recorded run. Used only to attach a
// subscription failure to the run it accompanied, so the history holds one
// entry per tick.
func (f *FolderFollow) amendLast(run FolderFollowRun) {
	f.mu.Lock()
	if len(f.runs) == 0 {
		f.mu.Unlock()
		return
	}
	run.Seq = f.runs[len(f.runs)-1].Seq
	f.runs[len(f.runs)-1] = run
	f.mu.Unlock()
}

// runOnce is one convergence: the pull, then the bytes.
//
// ⚠ **The byte leg runs even when the pull reports nothing changed.** A pull
// that fast-forwards zero versions still leaves files whose bytes never
// arrived — the counterpart may have been unreachable last time — so skipping
// the leg on a quiet pull is how a folder stays permanently half-here while
// every run reports success.
func (f *FolderFollow) runOnce(ctx context.Context, trigger string) FolderFollowRun {
	run := FolderFollowRun{Trigger: trigger}
	started := time.Now()

	pull, err := PullFilesFolder(ctx, f.ap, f.folderID, f.remotePeer,
		FilesFolderPullOptions{RemoteFolderID: f.remoteFolderID})
	if err != nil {
		run.Err = "pull: " + err.Error()
		run.Duration = time.Since(started)
		f.record(run)
		return run
	}
	run.MergeStatus = pull.Merge.Status
	run.Conflicts = pull.Merge.Conflicts
	run.RuleAgreed = pull.Agreed

	bytes, err := FetchFolderBytes(ctx, f.ap, f.folderID, f.remotePeer,
		FolderBytesOptions{RemoteFolderID: f.remoteFolderID})
	if err != nil {
		// The records converged; say so, and say the bytes did not run.
		run.Err = "bytes: " + err.Error()
		run.Duration = time.Since(started)
		f.record(run)
		return run
	}
	run.Fetched = bytes.Fetched
	run.Pending = bytes.Pending()
	run.Retryable = bytes.Retryable()
	run.Duration = time.Since(started)
	f.record(run)
	return run
}

func (f *FolderFollow) record(run FolderFollowRun) {
	f.mu.Lock()
	f.seq++
	run.Seq = f.seq
	f.runs = append(f.runs, run)
	if len(f.runs) > f.limit {
		f.runs = f.runs[len(f.runs)-f.limit:]
	}
	cb := f.onRun
	f.mu.Unlock()
	if cb != nil {
		cb(run)
	}
}

// Stop ends the follower and cancels the subscription at the counterpart.
//
// It leaves the declaration alone: stopping at shutdown and un-following are
// different acts, and a process exit that deleted the declaration would make
// every restart forget what it was following.
func (f *FolderFollow) Stop() error {
	select {
	case <-f.stop:
		// Already stopped. Idempotent, because a shutdown path and an
		// explicit unfollow can both reach this.
		return nil
	default:
		close(f.stop)
	}
	var err error
	if sub := f.subscription(); sub != nil {
		err = sub.Close()
	}
	<-f.done
	return err
}
