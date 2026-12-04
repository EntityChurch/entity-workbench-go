package shellcmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// cmd_folder_follow_test.go — the standing pull **through the verbs a person
// types**, which is the only configuration that proves it is reachable.
//
// Tier: integration over two real peers, two shells and a real connection
// (TESTING-STRATEGY §3). The workbench-level arms in
// `workbench/folder_follow_twopeer_test.go` measure the follower; these
// measure that a person can start it, see it, and stop it — D23's question,
// which this repo has now answered wrong three times by building a model with
// no surface.

// followPair brings up two shells whose peers can talk, with alice listening.
func followPair(t *testing.T) (aliceSh, bobSh *Shell, ctx context.Context, addr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	handlers := func() []entitysdk.HandlerRegistration {
		return []entitysdk.HandlerRegistration{{
			Pattern: workbench.FilesHandlerPattern,
			Handler: workbench.NewFilesHandler(),
		}}
	}

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		ListenAddr: "127.0.0.1:0",
		Handlers:   handlers(),
	})
	if err != nil {
		t.Fatalf("CreatePeer alice: %v", err)
	}
	t.Cleanup(func() { _ = alice.Close() })

	bob, err := entitysdk.CreatePeer(entitysdk.PeerConfig{Handlers: handlers()})
	if err != nil {
		t.Fatalf("CreatePeer bob: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })

	ready := make(chan struct{})
	errCh := make(chan error, 1)
	go func() { errCh <- alice.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-errCh:
		t.Fatalf("alice listen: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("alice listen timeout")
	}

	aliceSh = &Shell{ShellWorkspace: NewShellWorkspace(alice, "self", "")}
	bobSh = &Shell{ShellWorkspace: NewShellWorkspace(bob, "self", "")}
	return aliceSh, bobSh, ctx, alice.Addr().String()
}

// seedFollowedFolder creates a folder on alice with one committed file, and
// grants bob the follower set.
func seedFollowedFolder(t *testing.T, ctx context.Context, aliceSh, bobSh *Shell, label, rel, body string) string {
	t.Helper()
	folder, err := workbench.CreateFilesFolder(aliceSh.Local.Peer.Store(), label)
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	if _, err := workbench.WriteFilesFile(aliceSh.Local.Peer, folder.ID, rel, []byte(body),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}
	if _, err := aliceSh.Local.Peer.Revision().Commit(ctx,
		filesplane.ContentPrefix(folder.ID), "seed"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := workbench.SaveAccessPolicy(aliceSh.Local.Peer.Store(), bobSh.Local.Peer.PeerID(),
		workbench.FolderFollowerGrants(aliceSh.Local.Peer.PeerID(), []string{folder.ID}),
		"test: bob follows this folder"); err != nil {
		t.Fatalf("SaveAccessPolicy: %v", err)
	}
	return folder.ID
}

// TestCmdFolderFollow_APersonCanStartSeeAndStopIt is D23 for the one verb this
// product exists for.
func TestCmdFolderFollow_APersonCanStartSeeAndStopIt(t *testing.T) {
	aliceSh, bobSh, ctx, addr := followPair(t)
	folderID := seedFollowedFolder(t, ctx, aliceSh, bobSh, "Shared notes", "a.md", "first\n")

	// Before anything: the empty listing has to teach, because a person who
	// runs this first is a person who does not know the verb exists.
	empty := run(t, bobSh, cmdFolder, "follows")
	if !strings.Contains(empty, "follows no folders") {
		t.Errorf("`folder follows` on a peer that follows nothing said: %q", empty)
	}
	if !strings.Contains(empty, "folder follow") {
		t.Errorf("the empty listing does not name the verb that would fix it: %q", empty)
	}

	run(t, bobSh, cmdConnect, "alice", addr)

	out := run(t, bobSh, cmdFolder, "follow", folderID, "alice")
	if !strings.Contains(out, "following "+folderID) {
		t.Fatalf("`folder follow` said: %q", out)
	}
	if !strings.Contains(out, "system/revision/") {
		t.Errorf("the output does not name the path being watched, so a person who wants to "+
			"know whether it is working has nothing to look at: %q", out)
	}
	// The catch-up run is reported, and it is reported as having fetched the
	// bytes — not merely as a merge.
	if !strings.Contains(out, "every file is on this device") {
		t.Errorf("the catch-up run did not report the folder as fully here: %q", out)
	}

	// It is declared AND running, and the listing distinguishes them.
	listed := run(t, bobSh, cmdFolder, "follows")
	if !strings.Contains(listed, folderID) || !strings.Contains(listed, "running") {
		t.Errorf("`folder follows` does not show it running: %q", listed)
	}

	follow, running := bobSh.RunningFolderFollow(aliceSh.Local.Peer.PeerID(), folderID)
	if !running {
		t.Fatal("the verb did not register the running follow in the workspace")
	}

	// Alice writes. Nobody on bob's side types anything.
	if _, err := workbench.WriteFilesFile(aliceSh.Local.Peer, folderID, "b.md",
		[]byte("second\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice's write: %v", err)
	}
	if _, err := aliceSh.Local.Peer.Revision().Commit(ctx,
		filesplane.ContentPrefix(folderID), "second"); err != nil {
		t.Fatalf("alice's commit: %v", err)
	}

	deadline := time.Now().Add(20 * time.Second)
	for len(follow.Runs()) < 2 && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	runs := follow.Runs()
	if len(runs) < 2 {
		t.Fatalf("alice committed and bob's follower has run %d time(s): %+v", len(runs), runs)
	}
	last := runs[len(runs)-1]
	if !last.Converged() {
		t.Fatalf("the head-triggered run did not converge: %+v", last)
	}

	bPath, err := filesplane.FilePath(folderID, "b.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	ent, found := bobSh.Local.Peer.Store().Get(bPath)
	if !found {
		t.Fatalf("bob has nothing at %s — the file alice wrote did not arrive", bPath)
	}
	fd, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("decode bob's record: %v", err)
	}
	if !bobSh.Local.Peer.Store().ContentStore().Has(fd.Content) {
		t.Fatal("bob holds b.md's record and not its bytes")
	}

	// And a person can stop it, which removes both halves.
	stopped := run(t, bobSh, cmdFolder, "unfollow", folderID, "alice")
	if !strings.Contains(stopped, "no longer following") {
		t.Errorf("`folder unfollow` said: %q", stopped)
	}
	if _, still := bobSh.RunningFolderFollow(aliceSh.Local.Peer.PeerID(), folderID); still {
		t.Error("the follow is still registered after unfollow")
	}
	declared, _ := workbench.LoadFolderFollows(bobSh.Local.Peer.Store())
	if len(declared) != 0 {
		t.Errorf("the declaration survived unfollow: %+v", declared)
	}
}

// TestCmdFolderFollow_ADeclaredFollowIsNotRunningUntilRestored is the
// distinction the listing exists to make, and the silent failure it prevents.
//
// ⛔ **A follow's declaration is durable and its loop is a goroutine.** After a
// restart the folder is listed as followed and has not converged since the
// process started — and nothing anywhere says so unless the listing reports
// *declared* and *running* as two different things. This arm stops the loop
// while leaving the declaration, which is exactly the post-restart state, and
// measures both the honest listing and the restore.
func TestCmdFolderFollow_ADeclaredFollowIsNotRunningUntilRestored(t *testing.T) {
	aliceSh, bobSh, ctx, addr := followPair(t)
	folderID := seedFollowedFolder(t, ctx, aliceSh, bobSh, "Restored", "a.md", "a\n")
	alicePeerID := aliceSh.Local.Peer.PeerID()

	run(t, bobSh, cmdConnect, "alice", addr)
	run(t, bobSh, cmdFolder, "follow", folderID, "alice")

	// Simulate the restart: the loop is gone, the declaration is not.
	follow := bobSh.takeFolderFollow(alicePeerID, folderID)
	if follow == nil {
		t.Fatal("no running follow to stop")
	}
	if err := follow.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	listed := run(t, bobSh, cmdFolder, "follows")
	if !strings.Contains(listed, "not running in this process") {
		t.Fatalf("a declared-but-not-running follow is not reported as such: %q\n"+
			"  => this is the sentence that stops a person believing a folder is syncing "+
			"when nothing has converged since the last restart", listed)
	}

	restored, problems := RestoreFolderFollows(bobSh, alicePeerID)
	if len(problems) != 0 {
		t.Errorf("restore problems: %v", problems)
	}
	if restored != 1 {
		t.Fatalf("restored %d follow(s), want 1", restored)
	}
	if _, running := bobSh.RunningFolderFollow(alicePeerID, folderID); !running {
		t.Fatal("the restore reported 1 and registered nothing")
	}
	listed = run(t, bobSh, cmdFolder, "follows")
	if !strings.Contains(listed, "running") || strings.Contains(listed, "not running") {
		t.Errorf("after the restore the listing still says it is not running: %q", listed)
	}

	// Restoring twice must not start a second loop converging the same folder.
	again, _ := RestoreFolderFollows(bobSh, alicePeerID)
	if again != 0 {
		t.Errorf("a second restore started %d more follow(s) for a folder already running", again)
	}
	bobSh.StopAllFolderFollows()
}

// TestCmdFolderFollow_ConnectResumesWhatIsDeclared is the wiring that makes
// the restore automatic rather than a verb nobody runs.
func TestCmdFolderFollow_ConnectResumesWhatIsDeclared(t *testing.T) {
	aliceSh, bobSh, ctx, addr := followPair(t)
	folderID := seedFollowedFolder(t, ctx, aliceSh, bobSh, "On connect", "a.md", "a\n")
	alicePeerID := aliceSh.Local.Peer.PeerID()

	// Declared, never started — the state a fresh process is in.
	if err := workbench.SaveFolderFollow(bobSh.Local.Peer.Store(), workbench.FolderFollowBindingData{
		RemotePeerID: alicePeerID,
		FolderID:     folderID,
		HeadPath: entitysdk.RevisionHeadPath(alicePeerID,
			filesplane.ContentPrefix(folderID)),
	}); err != nil {
		t.Fatalf("SaveFolderFollow: %v", err)
	}

	out := run(t, bobSh, cmdConnect, "alice", addr)
	if !strings.Contains(out, "resumed 1 followed folder") {
		t.Fatalf("connect did not resume the declared follow: %q", out)
	}
	if _, running := bobSh.RunningFolderFollow(alicePeerID, folderID); !running {
		t.Fatal("connect reported a resume and registered nothing")
	}
	bobSh.StopAllFolderFollows()
}

// TestResumeDeclaredFolderFollowsWithNothingConnected — `A-26f-1`'s second
// half, and A10-1's `[MUST]` that *what a device keeps, and which peers it
// keeps the folder in step with, survive a restart.*
//
// ⛔ **THE GAP THIS CLOSES WAS INVISIBLE FROM EVERY SURFACE.**
// `RestoreFolderFollows` runs on the `connect` VERB, and no frontend types it
// — the REPL, the console and the GUI all reconnect through the reconciler. So
// a person who restarted entity-shell had their peers back, saw their folders
// in `folder follows`, and nothing had converged since the process started.
// `folder follows` reported the declaration, which was intact; the goroutine
// was what was missing, and no gate could see that.
//
// Tier: integration, ONE peer and deliberately nothing connected — the
// condition at a cold boot, which is the condition the old code could not
// handle. A declared follow must come back as *running on its timer*, not as
// an error and not as *declared, not running*.
func TestResumeDeclaredFolderFollowsWithNothingConnected(t *testing.T) {
	bob, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		Handlers: []entitysdk.HandlerRegistration{{
			Pattern: workbench.FilesHandlerPattern,
			Handler: workbench.NewFilesHandler(),
		}},
	})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })
	sh := NewShell(bob, "bob", "bob")

	// A folder of ours, and a declaration that we follow it from a peer that
	// is not here. A plausible peer-id rather than a placeholder: the head
	// path is a hash of the qualified prefix, so a malformed id would fail
	// for the wrong reason.
	const absentPeer = "AbsentPeer34567890abcdefghijklmnopqrstuvwxy9"
	folder, err := workbench.CreateFilesFolder(bob.Store(), "resumed")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	if err := workbench.SaveFolderFollow(bob.Store(), workbench.FolderFollowBindingData{
		RemotePeerID: absentPeer,
		FolderID:     folder.ID,
		HeadPath:     "irrelevant-for-this-arm",
	}); err != nil {
		t.Fatalf("SaveFolderFollow: %v", err)
	}

	resumed, problems := sh.ResumeDeclaredFolderFollows()
	if len(problems) != 0 {
		t.Errorf("resuming a follow whose counterpart is absent reported problems %v — "+
			"at a cold boot NOTHING is connected, so treating that as a problem reports "+
			"every declared follow as broken on every start", problems)
	}
	if resumed != 1 {
		t.Fatalf("resumed %d follow(s), want 1 — a durable declaration that no process "+
			"acts on does not survive anything", resumed)
	}

	follow, running := sh.RunningFolderFollow(absentPeer, folder.ID)
	if !running {
		t.Fatal("the declaration was counted as resumed and no follower is registered")
	}
	t.Cleanup(func() { _ = follow.Stop() })

	// It is running WITHOUT a head subscription, which is the state A10-1
	// requires to be survivable: the timer is the trigger that does not
	// depend on the far side's head moving.
	if follow.Subscribed() {
		t.Error("a follower resumed with no connection cannot hold a head subscription; " +
			"if it does, this test is not measuring the cold-boot path")
	}
	// And it SAYS why, rather than looking healthy.
	run, ok := follow.Last()
	if !ok {
		t.Fatal("a resumed follower with an unreachable counterpart must record a run " +
			"saying so — a follower that has never run is indistinguishable from one " +
			"that is working")
	}
	if run.Err == "" {
		t.Error("the recorded run claims success against a peer that is not there")
	}

	// Idempotent: a second resume, and then `connect`'s restore, must not
	// stack a second follower on the same pair.
	again, _ := sh.ResumeDeclaredFolderFollows()
	if again != 0 {
		t.Errorf("a second resume started %d more follower(s) for the same pair", again)
	}
	restored, _ := RestoreFolderFollows(sh, absentPeer)
	if restored != 0 {
		t.Errorf("connect's restore started %d more follower(s) for an already-running pair",
			restored)
	}
}
