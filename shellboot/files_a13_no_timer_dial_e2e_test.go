package shellboot_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/handler"

	"entity-workbench-go/shellcmd"
)

// files_a13_no_timer_dial_e2e_test.go — `FILES-NO-TIMER-DIAL`.
//
// Tier: real-session (TESTING-STRATEGY §4). Two peers, real transports,
// the shipped bootstrap.
//
// # The requirement, and where it comes from
//
// FILES Amendment 13 (2026-12-07), A13-1 [MUST]: A10-1's later run MAY be
// started by a timer **only over a connection already open** to the
// holder; a run that must establish one is started by data exchange's
// triggers (start-up, a change to what this peer keeps, a connection
// event), and a host's own limit on dialing MUST NOT refuse one of those.
//
// A13-2 names the falsifier, counted AT THE HOLDER: the follower keeps a
// folder whose holder it holds no connection to; with no trigger and
// nobody acting, over several of the follower's timer periods, the holder
// records no connection from it; on the holder dialing in, the run
// completes.
//
// # Why this is a gate and not a comment
//
// The amendment cites this tree's `shellcmd/catchup.go` as the host that
// built the composition, and `CatchUp`'s own documentation said it "does
// not dial". **Both overstated what was built.** The separation was real
// — `Resync` was the pooled road and `Reconcile` the dialing one — but
// nothing enforced it: every remote read in a pass goes through the
// kernel's dispatch, which dials on a pool miss, so a timer pass over a
// folder whose holder was offline dialled it, every interval, forever.
// The behaviour was documented, believed, cited upstream, and absent.
//
// A13-1 is met BETWEEN passes by a check (`CatchUpTrigger.MayDial` +
// `hasOutboundConnection`), which is what this test drives. The mid-pass
// half — a pass is many remote reads and the kernel re-opened the session
// on a pool miss at any of them — needed a dispatch mode core-go did not
// have; it has it since 2026-12-08 (core `-I`, `open_connection_only`),
// and `TestFilesA13_MidPassIsRefusedByTheMark` below drives it. That case
// was declared red here for one day rather than left to be discovered.
//
// # Which assertion actually carries the weight, measured
//
// Run with the fix disabled (`MayDial` forced true), this test fails on
// `NotAttempted` four times — and **the at-the-holder count stays
// silent**. That is worth knowing rather than assuming: `Disconnect`
// removes the kernel's transport-address entry along with the pooled
// connection, so the dial the pass attempts dies at address resolution
// before any socket is opened, and the holder has nothing to record.
//
// So the falsifier here is *"the pass looked at a folder whose holder it
// holds no connection to"*, which is A13-1's rule in the follower's own
// terms. The at-the-holder count is kept — it is the amendment's own
// phrasing, and it catches the case the first assertion cannot see: a
// pass that believes it is skipping while something underneath it dials
// anyway. A version where the holder's count is the primary instrument
// needs an SDK affordance we do not have: registering a dial address
// WITHOUT opening a connection, or dropping a pooled connection without
// forgetting the address. That is a real gap in `entitysdk` — A13's whole
// model is "know the address, do not dial it" — and it is noted in
// docs/agents/memory/FOLDER-SHARING-AND-SYNC.md.
//
// # Why the control arm is the rest of the test
//
// A gate that watches for a dial it has made impossible certifies
// nothing. The address is kept in the device record, and the final phase
// proves a dialing trigger reaches the holder from exactly the state the
// gate measured.
func TestFilesA13_NoTimerDial(t *testing.T) {
	holderDir := t.TempDir()
	followerDir := t.TempDir()

	holder := newSyncTestPeer(t, "holder")
	follower := newSyncTestPeer(t, "follower")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// ONE direction only, and the follower is the dialer. Two dials would
	// leave the holder holding its own connection to the follower, and
	// then "the holder records no connection from the follower" could
	// never be observed — the count would be answering a different
	// question. A dial-by-address authorizes the dialer (AP63), and the
	// follower is the one that reads.
	bringUpListener(t, ctx, holder.ap, "holder")
	bringUpListener(t, ctx, follower.ap, "follower")
	holderAddr := holder.ap.Addr().String()
	if _, err := follower.ap.Connect(ctx, holderAddr); err != nil {
		t.Fatalf("follower dials holder: %v", err)
	}

	const folder = "a13"
	holderMount := filepath.Join(holderDir, folder)
	followerMount := filepath.Join(followerDir, folder)
	mkdirOrFail(t, holderMount)
	mkdirOrFail(t, followerMount)
	mountOrFail(t, holder, holderMount, "archives/"+folder+"/")
	mountOrFail(t, follower, followerMount, "archives/"+folder+"/")

	if err := os.WriteFile(filepath.Join(holderMount, "before.txt"), []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ws.Share(shellcmd.ShareRequest{Root: folder, Peer: follower.id}); err != nil {
		t.Fatalf("share: %v", err)
	}
	if _, err := follower.ws.Accept(shellcmd.AcceptRequest{
		Peer: holder.id, Root: folder, Directory: followerMount, AllowNonEmpty: true,
	}); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := follower.ws.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, err := follower.ws.CatchUp(ctx); err != nil {
		t.Fatalf("opening catch-up: %v", err)
	}
	if !awaitFile(filepath.Join(followerMount, "before.txt"), "before\n", 60*time.Second) {
		t.Fatal("premise gone: the folder never arrived while connected, so this run " +
			"cannot say anything about what a timer pass does")
	}

	// The address stays, the connection goes. This is a laptop that was
	// shut, not a peer we have forgotten how to reach.
	follower.ws.RememberDeviceAddress(holder.id, holderAddr)
	follower.ap.Disconnect(holder.id)
	if connectedAtHolder(holder, follower.id, 10*time.Second) {
		t.Fatal("premise gone: the holder still records a connection from the follower " +
			"after Disconnect, so a later connection cannot be attributed to a pass")
	}

	// Something only a pass can deliver: written while nobody is
	// connected, so no live delivery can carry it.
	const after = "after-disconnect.txt"
	if err := os.WriteFile(filepath.Join(holderMount, after), []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// --- the gate: several timer periods, nobody acting -----------------
	const periods = 4
	for i := 0; i < periods; i++ {
		res, err := follower.ws.CatchUpTriggered(ctx, shellcmd.CatchUpTimer)
		if err != nil {
			t.Fatalf("timer pass %d: %v", i, err)
		}
		if res.Folders == 0 {
			t.Fatal("premise gone: the follower holds no sync binding, so a pass " +
				"has nothing to dial for and the gate is vacuous")
		}
		if res.NotAttempted != res.Folders {
			t.Errorf("timer pass %d: %d of %d folders reported not-attempted — a pass "+
				"that LOOKED at a folder whose holder it holds no connection to is a "+
				"pass that dialled (A13-1)",
				i, res.NotAttempted, res.Folders)
		}
		if connectedAtHolder(holder, follower.id, 0) {
			t.Fatalf("FILES-NO-TIMER-DIAL FAILS: the holder records a connection from "+
				"the follower after timer pass %d of %d. A13-1: a timer-started run "+
				"may read only over a connection already open", i+1, periods)
		}
	}
	// Counted at the holder once more after a quiet interval, because a
	// dial the kernel started asynchronously would land late and a check
	// taken only inside the loop would miss it.
	if connectedAtHolder(holder, follower.id, 3*time.Second) {
		t.Fatal("FILES-NO-TIMER-DIAL FAILS: a connection from the follower reached the " +
			"holder shortly after the timer passes")
	}
	if _, err := os.Stat(filepath.Join(followerMount, after)); err == nil {
		t.Fatal("FILES-NO-TIMER-DIAL FAILS: the file written while disconnected arrived " +
			"during the timer passes, so something dialled")
	}

	// --- control arm: the same state, a trigger that MAY dial ----------
	//
	// A13-1's last sentence: a run started by one of data exchange's
	// triggers MUST NOT be refused. If this arm fails, the gate above
	// proved nothing except that the follower could not dial at all.
	if _, err := follower.ws.Reconcile(ctx); err != nil {
		t.Fatalf("control arm, reconcile: %v", err)
	}
	if _, err := follower.ws.CatchUpTriggered(ctx, shellcmd.CatchUpStartup); err != nil {
		t.Fatalf("control arm, start-up pass: %v", err)
	}
	if !connectedAtHolder(holder, follower.id, 30*time.Second) {
		t.Fatal("CONTROL ARM FAILED: a dialing trigger did not reach the holder from " +
			"the state the gate measured — so the gate above was vacuous, not green")
	}
	if !awaitFile(filepath.Join(followerMount, after), "after\n", 60*time.Second) {
		t.Error("CONTROL ARM FAILED: a dialing trigger connected but the folder did not " +
			"catch up, so 'the run completes' is unproven")
	}
}

// TestFilesA13_MidPassIsRefusedByTheMark closes the half of A13-1 that
// `TestFilesA13_NoTimerDial` cannot reach.
//
// # What this tests that the gate above does not
//
// That gate's restriction is a check BEFORE the pass
// (`CatchUpTrigger.MayDial` + `hasOutboundConnection`). A pass is many
// remote reads — the walk, then one read per file, then a byte leg
// dispatched at a local handler that reads remotely itself — and the
// kernel's dispatch re-opened the session on a pool miss at any of them
// without being asked. So a link that was up at the check and gone at
// the fourth read left the pass dialing, and **nothing at this layer
// could see it**: the dial happened under the read that reported
// success.
//
// This test therefore drives one folder's pass DIRECTLY, through
// `ResyncContext` with core -I's mark on the context, bypassing the
// pre-pass check entirely. That is exactly the mid-pass shape: a pass
// that is already running when it finds the link absent. Previously
// declared red here (`TestFilesA13_MidPassDialIsNotYetClosed`) because
// the kernel had no such mark; core-go built it on 2026-12-08.
//
// # The three arms, and why each is load-bearing
//
//  1. **Marked, link UP** — the pass must still work. A mark that
//     refused every read would make arm 2 green while meaning nothing,
//     and that failure mode is this file's own history: the behaviour
//     it asserts was documented, believed, cited upstream and absent.
//  2. **Marked, link DOWN** — the gate. No dial, `NoOpenConnection`
//     reported, nothing recovered, and **not counted as a failure**:
//     nothing was attempted, so nothing failed.
//  3. **Unmarked, link DOWN** — the falsifier. The same call from the
//     same state must NOT report `NoOpenConnection`, which is what
//     tells "refused without dialing" apart from "attempted and could
//     not". Without this arm the gate cannot distinguish the mark
//     working from the folder being unreachable for any other reason.
//
// # Measured when this landed, and worth keeping
//
// Run with the mark switched off, arm 2 fails and the result says why:
// the unmarked pass reaches address resolution and dies there —
// `500 dispatch_failed … no transport profile for peer` — classified
// `Unreachable`. So the mark is checked EARLIER than address resolution
// in core -I, which is the behaviour the refusal wants (no queueing, no
// seam, no peer status), and `Unreachable` is what the old code reported
// for this state. The two are now distinguishable, which is the point.
//
// ⚠ **What this test does NOT cover, stated rather than implied.** Arm 2
// loses the link before the pass's WALK, so the walk's refusal is the one
// measured and the per-file loop never runs. Two paths are therefore
// reasoned and not measured: the loop's own break on a refused file read,
// and the cursor correction behind it — a pass that stops part way must
// resume at what it FINISHED, because the walk's last path would skip
// every file in between, silently and permanently. Closing this needs a
// folder past `backfillWalkLimit` with the link dropped between the walk
// and a read, which is a timing fixture this harness cannot express
// today. Named here so the day it is built, this is where someone finds
// out what to drive.
func TestFilesA13_MidPassIsRefusedByTheMark(t *testing.T) {
	holderDir := t.TempDir()
	followerDir := t.TempDir()

	holder := newSyncTestPeer(t, "holder")
	follower := newSyncTestPeer(t, "follower")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// One direction, the follower dialing — same reasoning as the gate
	// above: the holder's record of a connection FROM the follower is the
	// instrument, so the holder must not hold one of its own.
	bringUpListener(t, ctx, holder.ap, "holder")
	bringUpListener(t, ctx, follower.ap, "follower")
	holderAddr := holder.ap.Addr().String()
	if _, err := follower.ap.Connect(ctx, holderAddr); err != nil {
		t.Fatalf("follower dials holder: %v", err)
	}

	const folder = "a13mid"
	holderMount := filepath.Join(holderDir, folder)
	followerMount := filepath.Join(followerDir, folder)
	mkdirOrFail(t, holderMount)
	mkdirOrFail(t, followerMount)
	mountOrFail(t, holder, holderMount, "archives/"+folder+"/")
	mountOrFail(t, follower, followerMount, "archives/"+folder+"/")

	if err := os.WriteFile(filepath.Join(holderMount, "before.txt"), []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ws.Share(shellcmd.ShareRequest{Root: folder, Peer: follower.id}); err != nil {
		t.Fatalf("share: %v", err)
	}
	if _, err := follower.ws.Accept(shellcmd.AcceptRequest{
		Peer: holder.id, Root: folder, Directory: followerMount, AllowNonEmpty: true,
	}); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := follower.ws.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, err := follower.ws.CatchUp(ctx); err != nil {
		t.Fatalf("opening catch-up: %v", err)
	}
	if !awaitFile(filepath.Join(followerMount, "before.txt"), "before\n", 60*time.Second) {
		t.Fatal("premise gone: the folder never arrived while connected, so this run " +
			"cannot say anything about what a marked pass does")
	}

	marked := openConnectionOnly(ctx)

	// --- arm 1: marked, over a link that IS open ------------------------
	up, err := follower.ws.ResyncContext(marked, holder.id, folder)
	if err != nil {
		t.Fatalf("ARM 1 FAILED: a marked pass over an OPEN link errored: %v — the mark "+
			"is supposed to restrict dialing, not reading", err)
	}
	if up.NoOpenConnection {
		t.Fatal("ARM 1 FAILED: a marked pass reported no-open-connection while the " +
			"follower holds one. Arms 2 and 3 cannot mean anything if the mark " +
			"refuses an open link — which is how a gate goes green on nothing")
	}
	if up.Scanned == 0 {
		t.Fatal("premise gone: the marked pass over an open link scanned nothing, so " +
			"it never reached a remote read and arm 2 proves nothing about reads")
	}

	// The address stays, the connection goes: a laptop that was shut.
	follower.ws.RememberDeviceAddress(holder.id, holderAddr)
	follower.ap.Disconnect(holder.id)
	if connectedAtHolder(holder, follower.id, 10*time.Second) {
		t.Fatal("premise gone: the holder still records a connection from the follower " +
			"after Disconnect")
	}

	// Something only a pass can deliver.
	const after = "after-disconnect.txt"
	if err := os.WriteFile(filepath.Join(holderMount, after), []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// --- arm 2: the gate — marked, over a link that is GONE -------------
	down, err := follower.ws.ResyncContext(marked, holder.id, folder)
	if err != nil {
		t.Fatalf("ARM 2: the marked pass returned an error rather than a result: %v — "+
			"the refusal is a per-read outcome the pass classifies, not a "+
			"folder-level failure", err)
	}
	if !down.NoOpenConnection {
		t.Errorf("FILES-NO-MID-PASS-DIAL FAILS: a marked pass over an absent link did "+
			"not report no-open-connection (result: %+v). Either the mark did not "+
			"reach the read, or the kernel refused for a different reason that this "+
			"host is reading as something else", down)
	}
	if down.Failed != 0 {
		t.Errorf("a marked pass counted %d FAILED over an absent link — nothing was "+
			"attempted, so nothing failed. An operator who sees failures for a shut "+
			"laptop stops reading the failures", down.Failed)
	}
	if down.Unreachable {
		t.Error("a marked pass reported Unreachable, which an operator reads as 'their " +
			"grant has not arrived, go and fix it'. There is nothing to fix")
	}
	if connectedAtHolder(holder, follower.id, 3*time.Second) {
		t.Fatal("FILES-NO-MID-PASS-DIAL FAILS: the holder records a connection from the " +
			"follower after a MARKED pass. core -I: a marked dispatch begins no session")
	}
	if _, err := os.Stat(filepath.Join(followerMount, after)); err == nil {
		t.Fatal("FILES-NO-MID-PASS-DIAL FAILS: the file written while disconnected " +
			"arrived during a marked pass, so something dialled")
	}

	// --- arm 3: the falsifier — UNMARKED, same state --------------------
	//
	// Runs last: it is allowed to dial, so it may change the state.
	plain, err := follower.ws.ResyncContext(ctx, holder.id, folder)
	if err == nil && plain.NoOpenConnection {
		t.Error("FALSIFIER FAILED: an UNMARKED pass also reported no-open-connection, " +
			"so arm 2 did not measure the mark — it measured a folder that was " +
			"unreachable either way, and this gate would stay green with the mark " +
			"removed")
	}
}

// openConnectionOnly puts core -I's mark on ctx.
//
// Wrapped in one place, in the test package, so that the gate states the
// mark it is testing rather than every arm repeating a kernel call —
// and so that a rename in the kernel breaks one line here.
func openConnectionOnly(ctx context.Context) context.Context {
	return handler.ContextOpenConnectionOnly(ctx)
}

// connectedAtHolder answers the gate's question in the gate's words: does
// the holder record a connection from this peer?
//
// `within` > 0 polls until it does or the window closes; 0 asks once.
// Read at the HOLDER on purpose — the follower's own view of its pool is
// the thing under test, so it cannot also be the instrument.
func connectedAtHolder(holder *syncTestPeer, peerID string, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for {
		for _, info := range holder.ap.ConnectedPeers() {
			if info.PeerID == peerID {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}
