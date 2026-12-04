package workbench_test

import (
	"strings"
	"testing"
	"time"

	corefollow "go.entitychurch.org/entity-core-go/ext/revision/follow"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// folder_follow_corego_spike_test.go — **does core-go's standing follow work
// on our peers, and what does it leave behind?**
//
// Tier: two-peer integration spike. It measures a SIBLING's package against
// our wiring, so it is written to be read as evidence rather than as a gate.
//
// # Why this exists
//
// On 2026-11-25 both seats built a standing follow on the same day, from the
// same review, and neither knew the other had. Ours
// (`workbench/folder_follow.go`) is a watcher in our process: subscribe to the
// counterpart's head, and on every change run `pull` **and then the byte
// leg**. Theirs (`ext/revision/follow`, `fd45c386`) is a standing continuation
// installed in the peer: head advance → `pull`, **records only**, no process
// of anybody's required.
//
// Their packet `-25-b` asks us to build on theirs and says a missing piece is
// their defect to fix. ⭐ **This spike is how that question gets an answer
// made of measurements instead of a reading of two source files**, and it asks
// exactly three things:
//
//	1. does `follow.Start` succeed against OUR peer stack and OUR grant set?
//	2. with nothing of ours running, does a commit on Alice converge Bob's
//	   RECORDS?
//	3. and does Bob then hold the BYTES — i.e. is the folder usable?
//
// The expected answer to (3) is **no**, and that is not a criticism of their
// package: their own documentation says bytes are the host's (F-14). What the
// spike pins is that *records-only convergence is not a folder*, measured on
// their implementation rather than argued from ours — and that our byte leg
// is the piece that completes it.
//
// ⚠ **If (1) or (2) fails, that is the finding**, and the failure message is
// written to be quotable straight into a packet.

// TestCoreGoFollow_ConvergesRecordsOnOurStackAndLeavesTheBytes is the
// unification measurement: their records leg plus our byte leg.
func TestCoreGoFollow_ConvergesRecordsOnOurStackAndLeavesTheBytes(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "CoreGoFollowed", "notes/a.md", []byte("first\n"))

	// The SAME grant set our own follower uses. If their package needs more,
	// that is the answer to their G-25b-1 and it belongs in a packet, so the
	// grant set is deliberately not widened to make the spike pass.
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}),
		"spike: bob follows alice's folder with core-go's follow"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	prefix := filesplane.ContentPrefix(folderID)

	// (1) Their package, on our peer, through RawPeer.
	f, err := corefollow.Start(ctx, bob.RawPeer(), corefollow.Spec{
		Name:   "files-" + folderID + "-spike",
		Prefix: prefix,
		Remote: bob.RawPeer().PeerID(), // replaced below; see the comment
	})
	_ = f
	if err == nil {
		t.Fatal("follow.Start accepted this peer as its own remote — it must not")
	}

	// Remote is Alice. (The refusal above is a cheap check that their
	// validation holds, and it costs one call.)
	f, err = corefollow.Start(ctx, bob.RawPeer(), corefollow.Spec{
		Name:   "files-" + folderID + "-spike",
		Prefix: prefix,
		Remote: alice.RawPeer().PeerID(),
	})
	if err != nil {
		t.Fatalf("⛔ core-go's follow.Start FAILED on our peer stack: %v\n"+
			"  this is the answer to their G-25b-1 — quote it to them.\n"+
			"  bob granted by alice: %s", err,
			workbench.SummarizeGrants(workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID})))
	}
	t.Cleanup(func() { _ = f.Stop(ctx) })
	t.Logf("follow installed: inbox %s, subscription %s, head %s",
		f.InboxPath, f.SubscriptionID, f.HeadPattern)

	// The catch-up pull Start makes before returning should already have
	// brought the seeded file's RECORD across.
	seededPath, err := filesplane.NormalizedFilePath(folderID, "notes/a.md")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if _, ok := bob.Store().Get(seededPath); !ok {
		t.Fatalf("after follow.Start's catch-up pull, bob does not hold %s", seededPath)
	}

	// (2) Alice writes and commits. NOTHING of ours is watching: no
	// FolderFollow, no timer, no verb. The convergence must come from the
	// continuation their Start installed in bob's own peer.
	if _, err := workbench.WriteFilesFile(alice, folderID, "notes/b.md",
		[]byte("second, and no process of ours asked for it\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice's second write: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "second"); err != nil {
		t.Fatalf("alice's second commit: %v", err)
	}

	secondPath, err := filesplane.NormalizedFilePath(folderID, "notes/b.md")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if !waitForBinding(t, bob, secondPath, 20*time.Second) {
		t.Fatalf("⛔ 20s after alice's commit, bob does not hold %s.\n"+
			"  core-go's standing follow did not converge the records on our stack.\n"+
			"  inbox %s · subscription %s · head %s", secondPath,
			f.InboxPath, f.SubscriptionID, f.HeadPattern)
	}
	t.Logf("✅ records converged headlessly — bob holds %s with nothing of ours running", secondPath)

	// (3) And now the part their package says is ours. The folder's records
	// are here; are its BYTES?
	//
	// The byte leg reports, per file, whether it was already **Held** here or
	// had to be **Fetched**. ⭐ `Fetched > 0` IS the finding: every byte it
	// had to go and get is a byte the records-only follow did not bring, and
	// a host that stopped at the follow would be showing a person those files
	// as empty.
	run, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("byte leg after a records-only follow: %v", err)
	}
	t.Logf("byte leg over %d real file(s): %d were already here, %d had to be fetched, %d pending — %s",
		run.RealFiles(), run.Held, run.Fetched, run.Pending(), run.Summary())

	switch {
	case run.Fetched > 0:
		t.Logf("✅ measured: core-go's standing follow converged %d record(s) and "+
			"brought %d of their byte(s) — our byte leg fetched them. "+
			"The three-element shape we routed to browser-rust is confirmed on "+
			"THEIR implementation, not just ours.", run.RealFiles(), run.Held)
	case run.RealFiles() > 0:
		t.Logf("⚠ every file's bytes were ALREADY here after a records-only " +
			"follow, so this configuration does not exhibit the gap. Something " +
			"other than the follow moved them — in-process peers share no store, " +
			"so check the fixture before quoting this either way.")
	}

	if run.Pending() != 0 {
		t.Fatalf("after our byte leg, %d file(s) are still not here: %s",
			run.Pending(), run.Summary())
	}
	t.Logf("✅ their records leg + our byte leg = a folder a person can open")
}

// waitForBinding polls bob's own store for a path. It polls because the thing
// under test is a continuation inside bob's peer, which reports to nobody — so
// unlike our own follower there is no run history to wait on, and that
// difference is itself part of the finding: **a headless follow is a follow
// with no accounting a surface can show a person.**
func waitForBinding(t *testing.T, ap interface {
	Store() *workbench.Store
}, path string, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if _, ok := ap.Store().Get(path); ok {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// TestCoreGoFollow_TheInboxAndContinuationAreDurable records what survives a
// restart, because that is the one property our watcher does not have and the
// reason to adopt theirs for the records leg at all.
//
// ⚠ It asserts the BINDINGS, not a post-restart convergence: restarting a peer
// in this fixture would need the identity-bound harness, and the claim worth
// pinning first is the cheaper one — *the follow is a record in the store, not
// state in a process.*
func TestCoreGoFollow_TheInboxAndContinuationAreDurable(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)
	folderID, _ := seedFolder(t, ctx, alice, "Durable", "notes/a.md", []byte("x\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}),
		"spike: durability of core-go's follow"); err != nil {
		t.Fatalf("policy: %v", err)
	}
	connect()

	f, err := corefollow.Start(ctx, bob.RawPeer(), corefollow.Spec{
		Name:   "files-" + folderID + "-durable",
		Prefix: filesplane.ContentPrefix(folderID),
		Remote: alice.RawPeer().PeerID(),
	})
	if err != nil {
		t.Fatalf("follow.Start: %v", err)
	}
	t.Cleanup(func() { _ = f.Stop(ctx) })

	ent, ok := bob.Store().Get(f.InboxPath)
	if !ok {
		t.Fatalf("the continuation is not bound at %s — the follow is process state, not a record", f.InboxPath)
	}
	t.Logf("continuation bound at %s, type %s", f.InboxPath, ent.Type)
	if !strings.HasPrefix(f.InboxPath, corefollow.InboxPrefix) {
		t.Errorf("inbox path %s is outside %s", f.InboxPath, corefollow.InboxPrefix)
	}

	// ⛔ And the gap this leaves for a surface: nothing in bob's own tree says
	// WHICH PEER this follow follows, or which folder — the continuation
	// carries the pull's params, and the name is a convention. Our own
	// `app/workbench/folder-follows/` record exists for exactly this, and the
	// spike records that adopting theirs does not retire ours.
	declared := bob.Store().List(workbench.FolderFollowPrefix)
	t.Logf("our own follow declarations after using THEIR follow: %d "+
		"(⇒ the declaration record is still ours to write)", len(declared))
}
