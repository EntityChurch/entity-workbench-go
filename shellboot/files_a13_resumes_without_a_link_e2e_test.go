package shellboot_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/shellboot"
	"entity-workbench-go/shellcmd"
	"entity-workbench-go/workbench"
)

// files_a13_resumes_without_a_link_e2e_test.go — `FILES-RESUMES-WITHOUT-A-LINK`.
//
// Tier: real-session (TESTING-STRATEGY §4). Two peers, a real restart
// over a persistent store, the shipped bootstrap.
//
// # The requirement
//
// FILES Amendment 13, A13-2: *the follower restarts while it holds no
// connection to the holder and nobody acts; the run started by start-up
// establishes the connection and the folder arrives, records and bytes.*
// It is the falsifier for A13-1's last sentence — **a host's own limit on
// dialing MUST NOT refuse a run started by start-up** — and A13-1 states
// that sentence at the place another host broke it: a dial gate armed
// against the timer also refused the pass after a reload, and a kept
// folder stopped catching up.
//
// # Why it is the other half of the no-timer-dial gate, not a variation
//
// The two pull in opposite directions and a host can satisfy either one
// alone by doing nothing. Refuse every dial and `FILES-NO-TIMER-DIAL` is
// green while a restarted follower never catches up again. Dial freely
// and this one is green while the timer hammers every shut laptop. Only
// the pair pins the composition, which is why this file and
// files_a13_no_timer_dial_e2e_test.go are each other's control arm.
//
// # What nobody does here
//
// No verb, no `Reconcile`, no address typed, no connect. After the
// restart the only thing that happens is the supervisor starting — which
// is what a shipped launch does (`shellboot.Bootstrap` → `EnableCatchUp`)
// — and the folder has to arrive from that alone.
func TestFilesA13_ResumesWithoutALink(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	home := t.TempDir()
	t.Setenv("HOME", home)

	holderDir := t.TempDir()
	followerDir := t.TempDir()
	const folder = "a13-restart"
	holderMount := filepath.Join(holderDir, folder)
	followerMount := filepath.Join(followerDir, folder)
	mkdirOrFail(t, holderMount)
	mkdirOrFail(t, followerMount)

	// The holder stays up across the follower's restart. Ephemeral store
	// is fine — it is the follower's restart under measurement — but it
	// must listen, because the whole point is that the follower finds its
	// way back unaided.
	holderCfg := shellboot.Config{LocalAlias: "holder", ListenAddr: "127.0.0.1:0"}
	holderAP, holderWS, err := shellboot.Bootstrap(ctx, holderCfg)
	if err != nil {
		t.Fatalf("bootstrap holder: %v", err)
	}
	defer func() { _ = holderAP.Close() }()
	holderLi, err := shellboot.BringUpListener(ctx, holderAP, holderCfg)
	if err != nil {
		t.Fatalf("holder listener: %v", err)
	}
	defer holderLi.Cancel()
	if _, err := holderWS.Mount(shellcmd.MountRequest{
		FilesystemDir: holderMount, TargetPrefix: "archives/" + folder + "/",
	}); err != nil {
		t.Fatalf("holder mount: %v", err)
	}

	// The follower persists: sqlite + the default identity, which is what
	// the shipped app does. A per-run keypair namespaces the tree
	// differently every run, and the restart would measure nothing.
	followerCfg := shellboot.Config{
		LocalAlias:  "follower",
		StorageKind: "sqlite",
		StoragePath: filepath.Join(home, "follower.db"),
	}

	// --- first run: establish the folder while connected ---------------
	ap1, ws1, err := shellboot.Bootstrap(ctx, followerCfg)
	if err != nil {
		t.Fatalf("bootstrap follower 1: %v", err)
	}
	followerID := ap1.PeerID()

	if err := os.WriteFile(filepath.Join(holderMount, "before.txt"), []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := holderWS.Share(shellcmd.ShareRequest{Root: folder, Peer: followerID}); err != nil {
		t.Fatalf("share: %v", err)
	}
	if _, err := ap1.Connect(ctx, holderLi.BoundAddr); err != nil {
		t.Fatalf("follower dials holder: %v", err)
	}
	if _, err := ws1.Mount(shellcmd.MountRequest{
		FilesystemDir: followerMount, TargetPrefix: "archives/" + folder + "/",
	}); err != nil {
		t.Fatalf("follower mount: %v", err)
	}
	if _, err := ws1.Accept(shellcmd.AcceptRequest{
		Peer: holderAP.PeerID(), Root: folder, Directory: followerMount, AllowNonEmpty: true,
	}); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := ws1.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	if _, err := ws1.CatchUp(ctx); err != nil {
		t.Fatalf("catch-up 1: %v", err)
	}
	if !awaitFile(filepath.Join(followerMount, "before.txt"), "before\n", 60*time.Second) {
		t.Fatal("premise gone: the folder never arrived on the first run, so this run " +
			"cannot say what a restart does")
	}
	if err := ap1.Close(); err != nil {
		t.Fatalf("close follower 1: %v", err)
	}

	// --- while the follower is DOWN: the holder writes ------------------
	//
	// Nothing can carry this but a pass after the restart: there is no
	// connection to deliver over and no notification will be retried.
	const after = "written-while-down.txt"
	if err := os.WriteFile(filepath.Join(holderMount, after), []byte("while-down\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// --- second run: same store, fresh process image -------------------
	ap2, ws2, err := shellboot.Bootstrap(ctx, followerCfg)
	if err != nil {
		t.Fatalf("bootstrap follower 2: %v", err)
	}
	defer func() { _ = ap2.Close() }()

	if connectedTo(ap2, holderAP.PeerID()) {
		t.Fatal("the restarted follower was already connected before the supervisor ran — " +
			"this test can no longer tell a start-up pass from a link that never dropped")
	}
	if _, ok := loadBindingFor(ap2, holderAP.PeerID(), folder); !ok {
		t.Fatal("premise gone: the sync binding did not survive the restart, so there is " +
			"nothing for a start-up pass to resume into")
	}

	// The only thing that happens after the restart. A short interval so
	// the test is not slow; the trigger sequence, not the rate, is what
	// is under test.
	ws2.EnableCatchUp(500 * time.Millisecond)
	defer ws2.StopCatchUp()

	if !awaitFile(filepath.Join(followerMount, after), "while-down\n", 90*time.Second) {
		last, ok := ws2.LastCatchUp()
		t.Fatalf("FILES-RESUMES-WITHOUT-A-LINK FAILS: after a restart with no connection "+
			"and nobody acting, the folder did not catch up. last pass recorded=%v "+
			"trigger=%v not-attempted=%d: %s",
			ok, last.Trigger, last.NotAttempted, last.Summary())
	}

	// Bytes arrived; A13-2 says records AND bytes, so the record is
	// checked separately rather than inferred from the file.
	if _, ok := loadBindingFor(ap2, holderAP.PeerID(), folder); !ok {
		t.Error("the bytes arrived but the sync binding is gone")
	}
}

// loadBindingFor reports whether this peer holds a sync binding for a
// holder's root — the "records" half of A13-2's second row, and the
// premise the start-up pass resumes into.
func loadBindingFor(ap *entitysdk.AppPeer, holderID, root string) (workbench.SyncBindingData, bool) {
	return workbench.LoadSyncBinding(ap.Store(), holderID, root)
}
