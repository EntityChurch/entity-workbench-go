package workbench_test

import (
	"strings"
	"testing"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_merge_identical_twopeer_test.go — **the two measurements
// `entity-browser-rust` asked for in `ROUTING-2026-11-28-a-…`, and one they
// did not**, all on FILES A6-1's model: one folder, `files/{id}/`, the same
// id at every member, no origin.
//
// Both are about the kernel under us rather than anything we wrote, which is
// why they are worth sending: a mixed ring's convergence is decided by the
// two kernels' merge behavior, not by the two applications' loops.
//
// Tier 3 (real-session / integration) per `TESTING-STRATEGY.md`: two live
// peers, a real connection, scoped grants with no wildcard anywhere, and the
// kernel's own dispatched `pull` and merge.

// ⭐ **`K-70` at this kernel: does a head move on content that converged?**
//
// Their finding: core-rust's merge answers `converged_identical` when the
// merged state equals the local state, and does so **without**
// `EXTENSION-REVISION` §4.4.4's `max(local, remote)` head move — so members
// holding identical folders keep separate stable heads, and their §2 says to
// record the heads in a joint run and not gate on them. They named the
// converse as worth knowing: *"If your kernel moves the head on identical
// content, a mixed ring may converge where ours does not. That would be a
// useful number."*
//
// **The question splits in two, and only the second arm is what they meant.**
//
//   - **(a) the same change, made apart.** Core-go's version identity is its
//     root *and* its parents, both equal here, so two members that write the
//     same bytes at the same path from the same point mint **one and the same
//     version**. The pull answers `already_in_sync`. There is no divergence,
//     and so nothing at this kernel for a `converged_identical` answer to be
//     about.
//   - **(b) different changes, made apart, each pulled by the other.** The
//     shape a ring actually produces. The first pull is a genuine `diverged`
//     merge and must move the head; the second finds its own head an ancestor
//     of the merge and fast-forwards onto it. One head, no conflict entity.
//
// # Why the reading was not enough
//
// `ext/revision/merge.go` says (b) should hold: `checkRelationship` answers
// `diverged`, `performMerge` builds `V_merge` from the merged bindings, and
// there is **no identical-content short circuit on that path** — the only
// early answer is `oscillation_detected`. Parents go in through
// `tree.SortedParents`, so two peers merging the same pair build the same
// root over the same parents. That is an argument, and an argument about a
// kernel we do not own is what D12 sends you to read and AP145 forbids
// standing in for a measurement. **Arm (a) is here because the argument did
// not predict it:** the first draft of this test asserted divergence as a
// premise, and the premise failed.
func TestFilesFolderPull_TwoPeer_IdenticalContentMovesTheHeadAndBothLandOnOne(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	// --- One folder, one id, at both members (A6-1) ----------------
	folder, err := workbench.CreateFilesFolder(alice.Store(), "Trip")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	if _, err := workbench.BindFilesFolder(bob.Store(), folder.ID, "Trip"); err != nil {
		t.Fatalf("bob BindFilesFolder %s: %v", folder.ID, err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	// ⭐ **A policy row at BOTH members, which the follower model never
	// needed.** See [TestFilesFolderPull_MemberModel_TheReversePullIsRefused]
	// — this is the symmetric half of A7-3, and writing only one of these
	// two lines is what produced the `403` that test now pins.
	grants := workbench.FolderPullSenderGrants([]string{folder.ID})
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(), grants,
		"the member model: alice is a holder to bob"); err != nil {
		t.Fatalf("alice's policy for bob: %v", err)
	}
	if err := workbench.SaveAccessPolicy(bob.Store(), alice.PeerID(), grants,
		"the member model: bob is a holder to alice"); err != nil {
		t.Fatalf("bob's policy for alice: %v", err)
	}
	connect()

	members := map[string]*entitysdk.AppPeer{"alice": alice, "bob": bob}
	write := func(who, rel, text string) {
		t.Helper()
		res, err := workbench.WriteFilesFile(members[who], folder.ID, rel, []byte(text),
			workbench.FilesFileWriteOptions{})
		if err != nil {
			t.Fatalf("%s WriteFilesFile %s: %v", who, rel, err)
		}
		if res.Status != workbench.FilesFileWritten {
			t.Fatalf("%s's write of %s reported %q, want %q", who, rel, res.Status,
				workbench.FilesFileWritten)
		}
	}

	// ===============================================================
	// (a) The same change, made apart
	// ===============================================================
	same := "the same five words at both ends\n"
	write("alice", "start.md", same)
	write("bob", "start.md", same)

	aliceFirst, err := alice.Revision().Commit(ctx, prefix, "alice's own")
	if err != nil {
		t.Fatalf("alice commit %s: %v", prefix, err)
	}
	bobFirst, err := bob.Revision().Commit(ctx, prefix, "bob's own")
	if err != nil {
		t.Fatalf("bob commit %s: %v", prefix, err)
	}

	// ⭐ (a)'s result. If this ever stops holding, core-go has acquired a
	// per-peer or per-clock ingredient in a version's identity, and (b)'s
	// convergence argument has to be re-derived from scratch.
	t.Logf("(a) the same change made apart: alice=%s bob=%s", aliceFirst.Version, bobFirst.Version)
	if aliceFirst.Version.String() != bobFirst.Version.String() {
		t.Errorf("(a) the same bytes at the same path from the same point minted two versions "+
			"(alice=%s bob=%s) — core-go's version identity is not content-addressed the way "+
			"(b) depends on", aliceFirst.Version, bobFirst.Version)
	}

	syncPull, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("(a) bob PullFilesFolder: %v", err)
	}
	t.Logf("(a) bob's pull of alice: status=%q", syncPull.Merge.Status)
	if syncPull.Merge.Status != "already_in_sync" {
		t.Errorf("(a) bob's pull reported %q; the two members hold one version, so there is "+
			"nothing to merge and `already_in_sync` is the only correct answer",
			syncPull.Merge.Status)
	}

	// ===============================================================
	// (b) Different changes, made apart, each pulled by the other
	// ===============================================================
	write("alice", "from-alice.md", "written at alice\n")
	write("bob", "from-bob.md", "written at bob\n")

	aliceSecond, err := alice.Revision().Commit(ctx, prefix, "alice's edit")
	if err != nil {
		t.Fatalf("alice second commit: %v", err)
	}
	bobSecond, err := bob.Revision().Commit(ctx, prefix, "bob's edit")
	if err != nil {
		t.Fatalf("bob second commit: %v", err)
	}
	// (b)'s premise. One version here would mean the two edits were not
	// different, and the merge below is a fast-forward wearing a merge's
	// name.
	if aliceSecond.Version.String() == bobSecond.Version.String() {
		t.Fatalf("(b) two different edits minted one version %s, so there is no divergence "+
			"and (b) measures nothing", aliceSecond.Version)
	}

	bobPull, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("(b) bob PullFilesFolder: %v", err)
	}
	t.Logf("(b) bob's pull of alice: status=%q conflicts=%v", bobPull.Merge.Status,
		bobPull.Merge.Conflicts)

	// ⭐ (b)'s first claim: the head MOVES. `already_in_sync` or
	// `already_ahead` here would be `converged_identical` in go's
	// vocabulary — a merged state taken as nothing to do.
	if bobPull.Merge.Status != "merged" {
		t.Errorf("(b) bob's pull of a divergent folder reported %q; §4.4.4 makes this a merge "+
			"that moves the head, and a status declining to move it is K-70's shape at this "+
			"kernel too", bobPull.Merge.Status)
	}
	if len(bobPull.Merge.Conflicts) != 0 {
		t.Errorf("(b) two different paths produced %d conflict(s): %v — edits at distinct paths "+
			"do not conflict", len(bobPull.Merge.Conflicts), bobPull.Merge.Conflicts)
	}

	bobStatus, err := bob.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("bob revision status: %v", err)
	}
	if bobStatus.Head.String() == bobSecond.Version.String() {
		t.Errorf("(b) bob's head is still his own commit %s after merging alice's %s — the head "+
			"did not move, which is K-70 here", bobStatus.Head, aliceSecond.Version)
	}

	alicePull, err := workbench.PullFilesFolder(ctx, alice, folder.ID, bob.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("(b) alice PullFilesFolder: %v", err)
	}
	t.Logf("(b) alice's pull of bob: status=%q conflicts=%v", alicePull.Merge.Status,
		alicePull.Merge.Conflicts)
	if alicePull.Merge.Status != "fast_forward" {
		t.Errorf("(b) alice's pull of bob's merge version reported %q; her own head is an "+
			"ancestor of it, so the only correct answer is fast_forward", alicePull.Merge.Status)
	}

	aliceStatus, err := alice.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("alice revision status: %v", err)
	}

	// --- ⭐ The number: one head, or two -----------------------------
	t.Logf("(b) heads after one round each way: alice=%s bob=%s", aliceStatus.Head, bobStatus.Head)
	if aliceStatus.Head.String() != bobStatus.Head.String() {
		t.Fatalf("(b) two members of one folder hold two heads after a full round (alice=%s "+
			"bob=%s) — report this to entity-browser-rust as K-70 reproducing against core-go "+
			"as well, not only core-rust", aliceStatus.Head, bobStatus.Head)
	}
	if aliceStatus.Conflicts != 0 || bobStatus.Conflicts != 0 {
		t.Errorf("(b) one head and %d/%d conflicts recorded (alice/bob): edits at distinct "+
			"paths should leave no conflict entity", aliceStatus.Conflicts, bobStatus.Conflicts)
	}

	// ⭐ **And the assertion AP145 exists for: ask each member what it
	// HOLDS, not what its last run said.** A head and a status line are
	// both produced by the code under test. A bound path at an address the
	// other member authored is not.
	for _, rel := range []string{"start.md", "from-alice.md", "from-bob.md"} {
		path, err := filesplane.FilePath(folder.ID, rel)
		if err != nil {
			t.Fatalf("FilePath(%s, %s): %v", folder.ID, rel, err)
		}
		for who, ap := range members {
			if _, ok := ap.Store().Get(path); !ok {
				t.Errorf("(b) %s binds nothing at %s, yet the two members report one head — "+
					"the folders are not equal, whatever the DAG says", who, path)
			}
		}
	}
}

// ⛔⭐ **The measurement they did NOT ask for, and the one with a design
// consequence: A6-1's symmetric member model DOUBLES the authorization
// surface of the follower model it replaces.**
//
// `files_pull_grants_twopeer_test.go` records the follower model's advantage
// in its header, and it was a real one: *"One direction, and that is a
// result. … the follower makes every call, so only the LEADER writes a policy
// entry … this is what makes `pull` the cheaper road to authorize as well as
// the one F-11 requires."*
//
// **Under A7-3 that advantage is gone.** Every member pulls from every other,
// so every member is a holder to everyone else and must author a policy row
// for each of them — n(n−1) rows across a ring of n, against n−1 for a star
// of followers. This test pins the first missing row's observable so the cost
// is a measured fact rather than a reading of the convention.
//
// ⚠ **And the observable is good news, which is why it is worth sending.** It
// is a prompt `403 capability_denied` carrying a reason, not the ~9 s
// `Unreachable` establish ladder `entity-browser-rust` hit in front of their
// first sync (their `-27-b` §1). A member that has not been granted says so;
// it does not look like a network.
func TestFilesFolderPull_MemberModel_TheReversePullIsRefused(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Trip")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	if _, err := workbench.BindFilesFolder(bob.Store(), folder.ID, "Trip"); err != nil {
		t.Fatalf("bob BindFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	// Only ONE row: alice grants bob. This is exactly what sharing a
	// folder with a follower writes, and under the member model it is half
	// of what the pair needs.
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folder.ID}),
		"the follower model's one row"); err != nil {
		t.Fatalf("alice's policy for bob: %v", err)
	}
	connect()

	if _, err := workbench.WriteFilesFile(alice, folder.ID, "start.md", []byte("at alice\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice WriteFilesFile: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "alice's own"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}

	// The granted direction works, so the refusal below is about the
	// missing row and not about the setup.
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("the GRANTED direction failed, so this test cannot say anything about the "+
			"ungranted one: %v", err)
	}

	if _, err := workbench.WriteFilesFile(bob, folder.ID, "from-bob.md", []byte("at bob\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob WriteFilesFile: %v", err)
	}
	if _, err := bob.Revision().Commit(ctx, prefix, "bob's edit"); err != nil {
		t.Fatalf("bob commit: %v", err)
	}

	// ⭐ The reverse pull, with no row at bob for alice.
	_, err = workbench.PullFilesFolder(ctx, alice, folder.ID, bob.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err == nil {
		t.Fatalf("alice pulled a folder from a member that authored her no policy row — if " +
			"this is now allowed, the member model's authorization cost is lower than this " +
			"test claims and the packet that cites it is wrong")
	}
	t.Logf("the ungranted reverse pull answered: %v", err)
	if !strings.Contains(err.Error(), "capability_denied") {
		t.Errorf("the ungranted reverse pull failed with %q; a member that has not been "+
			"granted must be told so, and `capability_denied` is how this kernel says it — "+
			"anything resembling a timeout or `Unreachable` is the failure mode "+
			"entity-browser-rust spent a session chasing", err)
	}
	if !strings.Contains(err.Error(), "403") {
		t.Errorf("the refusal carried no 403: %v", err)
	}
}
