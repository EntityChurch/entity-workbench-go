package workbench_test

import (
	"strings"
	"testing"
	"time"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// folder_follow_twopeer_test.go — the standing pull, measured.
//
// Tier: two-peer integration, and there is no narrower configuration. What is
// under test is *a commit on one peer reaching the other with nobody asking*,
// which needs two peers, a real subscription and a real grant set.

// waitForRun blocks until the follower has recorded at least n runs, or fails.
//
// ⚠ **It waits on the follower's own accounting and not on a sleep**, because
// the thing most likely to break here is that the head subscription never
// fires — and a sleep turns that into a flake that passes under load and fails
// on a quiet machine, or the reverse.
func waitForRun(t *testing.T, f *workbench.FolderFollow, n int, why string) workbench.FolderFollowRun {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if runs := f.Runs(); len(runs) >= n {
			return runs[n-1]
		}
		time.Sleep(25 * time.Millisecond)
	}
	runs := f.Runs()
	t.Fatalf("waited 20s for run %d (%s) and the follower has made %d: %+v", n, why, len(runs), runs)
	return workbench.FolderFollowRun{}
}

// TestFolderFollow_ACommitOnOneSideReachesTheOtherWithNobodyAsking is the
// falsifier for the claim this repo shipped for ten sessions: *nothing keeps a
// folder in step.*
//
// Alice writes and commits. Bob is following. Nobody runs a verb. Bob ends up
// holding the file's record AND its bytes.
func TestFolderFollow_ACommitOnOneSideReachesTheOtherWithNobodyAsking(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "Followed", "notes/a.md", []byte("first\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}),
		"test: bob follows this folder"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("StartFolderFollow: %v\n"+
			"  granted: %s", err, workbench.SummarizeGrants(
			workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID})))
	}
	t.Cleanup(func() { _ = follow.Stop() })

	// The catch-up run, which is the one a subscription cannot give you: the
	// commit above already happened, so a follower that only waited for a
	// change would hold nothing.
	first, ok := follow.Last()
	if !ok {
		t.Fatal("StartFolderFollow returned before its catch-up run — Last() is empty")
	}
	if first.Trigger != workbench.FolderFollowTriggerStart {
		t.Errorf("first run's trigger is %q, want %q", first.Trigger, workbench.FolderFollowTriggerStart)
	}
	if first.Err != "" {
		t.Fatalf("the catch-up run failed: %s", first.Err)
	}
	if !first.Converged() {
		t.Fatalf("the catch-up run did not converge: %+v", first)
	}

	// Now the part nobody asks for. Alice writes a SECOND file and commits;
	// her head moves; bob's subscription fires.
	if _, err := workbench.WriteFilesFile(alice, folderID, "notes/b.md",
		[]byte("second, and nobody asked for it\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice's second write: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folderID), "second"); err != nil {
		t.Fatalf("alice's second commit: %v", err)
	}

	run := waitForRun(t, follow, 2, "alice's second commit moving her head")
	if run.Trigger != workbench.FolderFollowTriggerHead {
		t.Errorf("run 2's trigger is %q, want %q — if this says %q the follower is "+
			"re-running its catch-up rather than reacting to the head",
			run.Trigger, workbench.FolderFollowTriggerHead, workbench.FolderFollowTriggerStart)
	}
	if run.Err != "" {
		t.Fatalf("run 2 failed: %s", run.Err)
	}
	if !run.Converged() {
		t.Fatalf("run 2 did not converge: %+v", run)
	}

	// The record AND the bytes, because either alone is a half-arrival that
	// reads as success somewhere.
	secondPath, err := filesplane.FilePath(folderID, "notes/b.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	ent, found := bob.Store().Get(secondPath)
	if !found {
		t.Fatalf("bob has no record at %s after the head-triggered run", secondPath)
	}
	fd, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("bob's record at %s did not decode: %v", secondPath, err)
	}
	if !bob.Store().ContentStore().Has(fd.Content) {
		t.Fatalf("bob holds the RECORD of notes/b.md and not its bytes (%s) — the standing "+
			"pull converged and the second leg did not run", fd.Content)
	}
}

// TestFolderFollow_ADeleteTravelsWithoutAnybodyAsking is the property the live
// mirror road cannot have, on the road that can.
//
// A delete reaches another peer only as a version binding the canonical
// deletion marker; a version whose trie merely LACKS the path is absence, and
// mere absence is not deletion, so the receiving merge preserves its own
// binding forever. That is why the mirror road resurrects files and why this
// one does not — and it is worth a standing arm, because "the file is still
// there" is locally consistent on both sides and nothing errors.
func TestFolderFollow_ADeleteTravelsWithoutAnybodyAsking(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, write := seedFolder(t, ctx, alice, "Deletes", "gone.md", []byte("here for now\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}), "test: follower"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("StartFolderFollow: %v", err)
	}
	t.Cleanup(func() { _ = follow.Stop() })
	if _, found := bob.Store().Get(write.Path); !found {
		t.Fatalf("bob never received %s, so this test cannot measure its deletion", write.Path)
	}

	// Alice deletes it and commits. §6.1 Am. 2 requires the marker from the
	// commit road, so this is the road a person's delete actually takes.
	if _, err := alice.Store().Remove(write.Path); err != nil {
		t.Fatalf("alice's delete: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folderID), "delete gone.md"); err != nil {
		t.Fatalf("alice's delete commit: %v", err)
	}

	run := waitForRun(t, follow, 2, "alice's delete commit")
	if run.Err != "" {
		t.Fatalf("the delete run failed: %s", run.Err)
	}
	if _, found := bob.Store().Get(write.Path); found {
		t.Fatalf("bob still holds %s after alice deleted it and the follower ran "+
			"(status=%q conflicts=%v) — a delete that does not travel is the mirror road's "+
			"hole, and this road is supposed to close it",
			write.Path, run.MergeStatus, run.Conflicts)
	}
}

// TestFolderFollow_TheDeclarationSurvivesAndNamesWhatToRestore is the half
// `sync_binding.go` paid for: the kernel's subscription comes back after a
// restart and our side of the mapping does not, so every delivery answers 404.
//
// A follower is not restored from a pattern match; it is restored from this
// record. The test is that the record names everything a restore needs and
// that a reader who cannot decode one is told rather than handed a zero value.
func TestFolderFollow_TheDeclarationSurvivesAndNamesWhatToRestore(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "Declared", "a.md", []byte("a\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}), "test: follower"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("StartFolderFollow: %v", err)
	}
	t.Cleanup(func() { _ = follow.Stop() })

	if err := workbench.SaveFolderFollow(bob.Store(), workbench.FolderFollowBindingData{
		RemotePeerID:   alice.PeerID(),
		FolderID:       folderID,
		HeadPath:       follow.HeadPath(),
		SubscriptionID: follow.SubscriptionID(),
	}); err != nil {
		t.Fatalf("SaveFolderFollow: %v", err)
	}

	got, undecodable := workbench.LoadFolderFollows(bob.Store())
	if len(undecodable) != 0 {
		t.Errorf("undecodable follows: %v", undecodable)
	}
	if len(got) != 1 {
		t.Fatalf("LoadFolderFollows returned %d, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.RemotePeerID != alice.PeerID() || d.FolderID != folderID {
		t.Errorf("declaration names peer=%s folder=%s, want %s / %s",
			d.RemotePeerID, d.FolderID, alice.PeerID(), folderID)
	}
	if d.HeadPath == "" {
		t.Error("the declaration carries no head path, so a restore has to re-derive it — " +
			"which is the SyncBindingData.SourcePrefix lesson, restated")
	}
	if d.SubscriptionID == "" {
		t.Error("the declaration carries no subscription id, so a teardown has to guess " +
			"which subscription to cancel")
	}

	// A foreign entity at a follow path is reported, never decoded (F-8's rule
	// one plane over): a zero-valued binding names the empty peer and the
	// empty folder, and a restore that acted on one would report success.
	if _, err := bob.Store().Put(workbench.FolderFollowPrefix+"intruder",
		"doc/markdown-file", map[string]any{"path": "x", "size": uint64(1)}); err != nil {
		t.Fatalf("bind a foreign record: %v", err)
	}
	got, undecodable = workbench.LoadFolderFollows(bob.Store())
	if len(got) != 1 {
		t.Errorf("a foreign entity at a follow path changed the follow count to %d", len(got))
	}
	if len(undecodable) != 1 {
		t.Errorf("the foreign entity was not reported: undecodable=%v", undecodable)
	}

	removed, err := workbench.RemoveFolderFollow(bob.Store(), alice.PeerID(), folderID)
	if err != nil || !removed {
		t.Errorf("RemoveFolderFollow: removed=%v err=%v", removed, err)
	}
}

// TestFolderFollow_StopEndsItAndIsIdempotent — a shutdown path and an explicit
// unfollow can both reach Stop, so a second call must not panic on a closed
// channel.
func TestFolderFollow_StopEndsItAndIsIdempotent(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "Stoppable", "a.md", []byte("a\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}), "test: follower"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("StartFolderFollow: %v", err)
	}
	if err := follow.Stop(); err != nil {
		t.Errorf("first Stop: %v", err)
	}
	if err := follow.Stop(); err != nil {
		t.Errorf("second Stop: %v", err)
	}

	// After Stop, alice's commits reach nobody — and the follower's run count
	// is what says so. A Stop that left the loop running would show up here
	// and nowhere else.
	before := len(follow.Runs())
	if _, err := workbench.WriteFilesFile(alice, folderID, "after.md", []byte("after\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folderID), "after"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if after := len(follow.Runs()); after != before {
		t.Errorf("the follower ran %d more time(s) after Stop", after-before)
	}
}

// TestFolderFollow_WithoutTheSubscriptionGrantTheFollowIsRefusedNotSilent is
// the negative arm for the one entry [workbench.FolderFollowerGrants] adds,
// and it is the arm that makes the entry a measurement rather than a spelling.
//
// ⛔ **The failure mode it guards against is a follow that establishes and
// never fires.** A subscription refused at the far side, reported as an error
// nobody surfaced, leaves a folder that looks followed and converges once (the
// catch-up run works — it is an ordinary pull) and then never again. That is
// indistinguishable from *the counterpart has not written anything*, forever.
// So the refusal has to arrive at `StartFolderFollow`, which is why it
// subscribes before it returns.
func TestFolderFollow_WithoutTheSubscriptionGrantTheFollowIsRefusedNotSilent(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "No sub grant", "a.md", []byte("a\n"))

	// The pull road's grants, which are everything EXCEPT the head
	// subscription — so a one-shot `folder pull` works under this set and a
	// standing follow must not.
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}),
		"test: pull but not follow"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	// The control arm: the one-shot road DOES work, so a wholesale failure
	// cannot be mistaken for the subscription entry being load-bearing.
	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("the one-shot pull failed under the pull grants, so this test is "+
			"measuring something else: %v", err)
	}

	follow, err := workbench.StartFolderFollow(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err == nil {
		_ = follow.Stop()
		t.Fatalf("the follow established with no `system/subscription` grant — either the "+
			"entry authorizes nothing, or the subscribe is not being checked. runs: %+v",
			follow.Runs())
	}
	if !strings.Contains(err.Error(), "subscribe") {
		t.Errorf("the error does not say the subscribe was what failed: %v", err)
	}
}
