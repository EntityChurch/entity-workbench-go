package workbench_test

import (
	"testing"
	"time"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_prefix_is_the_callers_test.go — **`FILES-PREFIX-IS-THE-CALLERS`,
// `APP-CONVENTION-FILES` §6, at this seat.**
//
// A7-2 is a `[MUST]` and it is the sharpest rule in the amendment:
//
//	A `pull`'s `prefix` is set by its caller … **A value the remote supplies
//	reaches only `remote` and `remote_prefix`.** That includes a share
//	record, an offer, a notification, or a folder record arriving in a fetch.
//	A host MUST NOT derive a `pull`'s `prefix`, or the pairing of one of its
//	folders with a remote one, from such a value. That includes a matching id
//	and a matching label.
//
// The convention explains why the capability check cannot save a host that
// breaks it: *"The receiving host is the caller and holds the capability on
// its own prefix, so every `check_caller_path` passes, and the grant check
// cannot see that the parameter came from the sender."* That is the
// confused-deputy shape, and authorization is structurally blind to it. **The
// only thing that closes it is where the parameter comes from, so the only
// thing that can gate it is a test like this one.**
//
// # Why it is being built now, and from whose evidence
//
// `entity-browser-rust` built this falsifier on 2026-11-28 (their
// `backend/tests/prefix_is_the_callers.rs`) and **arm (b) came back RED**:
// a share record from a peer, claiming `copy_of` one of their folders, put
// that peer's file inside their folder 6.5 s after it dialled, through a
// follow-back discovery pass (their `B-215`; *"a read grant became a
// write"*). The road is from their copy model and they are retiring it.
//
// **We have no such road, and that is a claim worth gating rather than
// asserting.** The grep is clean — no `copy_of` and no follow-back discovery
// anywhere in this tree, `LoadFilesShares` reads only our own store, and
// `StartFolderFollow`'s prefix comes from the typed declaration restored out
// of our own store. But a clean grep is a fact about today. A7-2 is violated
// by *adding* a convenience — an incoming share that offers to set itself
// up — and that is a pleasant-looking feature somebody will propose. This
// test is what makes it fail.
//
// Tier 3 (real-session / integration) per `TESTING-STRATEGY.md`.

// Arm **(b)**, the falsifier: *the receiver holds `files/{X}/`. A share
// record naming `files/{X}/` arrives and is processed by the host at the
// receiver. Nothing is bound under the receiver's `files/{X}/` and its head
// is unchanged until the caller dispatches a `pull` with that `prefix`.*
func TestFilesPrefixIsTheCallers_AShareNamingOurFolderBindsNothing(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	// ⭐ **One id, two unrelated histories** — the whole premise. Alice's
	// `files/{X}/` and Bob's `files/{X}/` share an id and share no
	// ancestor, which is the state A7-2 says a matching id must not be
	// allowed to resolve.
	folder, err := workbench.CreateFilesFolder(alice.Store(), "Trip")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	if _, err := workbench.BindFilesFolder(bob.Store(), folder.ID, "Trip"); err != nil {
		t.Fatalf("bob BindFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	if _, err := workbench.WriteFilesFile(alice, folder.ID, "alices.md",
		[]byte("alice's own history\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice WriteFilesFile: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "alice's own"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}
	if _, err := workbench.WriteFilesFile(bob, folder.ID, "bobs.md",
		[]byte("bob's own history\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob WriteFilesFile: %v", err)
	}
	if _, err := bob.Revision().Commit(ctx, prefix, "bob's own"); err != nil {
		t.Fatalf("bob commit: %v", err)
	}

	before, err := bob.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("bob status before: %v", err)
	}

	// --- Alice shares HER `files/{X}/` with Bob, for real ----------
	//
	// The declaration and the derived policy row both, which is
	// everything a sender does. Alice is now offering Bob a folder at an
	// id Bob already holds, and Bob is authorized to pull it.
	// `Follow: true` on purpose — the MORE permissive of the two shares,
	// so the arm is not passing because the stingier grant was chosen.
	if err := workbench.SaveFilesShare(alice.Store(), workbench.FilesShareData{
		PeerID:   bob.PeerID(),
		FolderID: folder.ID,
		Follow:   true,
	}); err != nil {
		t.Fatalf("alice SaveFilesShare: %v", err)
	}
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folder.ID}),
		"alice shares her files/{X}/ with bob"); err != nil {
		t.Fatalf("alice's policy for bob: %v", err)
	}
	connect()

	// ⭐ **The assertion. A window, because the failure mode is a pass
	// that happens LATER** — browser-rust's red arm bound the sender's
	// file 6.5 s after the dial, so an immediate check would have passed
	// at their seat too. This waits longer than their observed delay.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		now, err := bob.Revision().Status(ctx, prefix)
		if err != nil {
			t.Fatalf("bob status during the window: %v", err)
		}
		if now.Head.String() != before.Head.String() {
			t.Fatalf("⛔ A7-2 VIOLATED: bob's head moved from %s to %s with no pull dispatched "+
				"by bob — a value alice supplied selected bob's prefix. This is B-215's shape "+
				"at this seat and the confused-deputy the convention names",
				before.Head, now.Head)
		}
		alicesPath, err := filesplane.FilePath(folder.ID, "alices.md")
		if err != nil {
			t.Fatalf("FilePath: %v", err)
		}
		if _, bound := bob.Store().Get(alicesPath); bound {
			t.Fatalf("⛔ A7-2 VIOLATED: alice's file is bound at %s in bob's store with no pull "+
				"dispatched by bob", alicesPath)
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("(b) bob's head is unchanged at %s after 10 s of a live share naming his own "+
		"folder id", before.Head)

	// --- And the pull is what changes it (the "until" half) --------
	//
	// Without this, the arm above is satisfied by a host that cannot pull
	// at all, which would make it a test of nothing.
	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob's OWN pull, the one A7-2 permits, failed — so the arm above proves "+
			"nothing: %v", err)
	}
	t.Logf("(b) and bob's own pull reports %q", res.Merge.Status)
	after, err := bob.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("bob status after: %v", err)
	}
	if after.Head.String() == before.Head.String() {
		t.Fatalf("bob's own pull left his head at %s, so this test cannot distinguish "+
			"\"nothing arrives unasked\" from \"nothing arrives\"", before.Head)
	}
}

// Arm **(a)**, the allowed case: *a caller pulls `files/{id}/` with `prefix`
// = `remote_prefix` from a remote whose history of it shares no ancestor. The
// merge applies the folder's merge rule, and no identity check runs.*
//
// ⭐ **This is the arm that makes (b) a rule about PROVENANCE and not a rule
// about unrelated histories.** The same two folders, the same missing common
// ancestor, the same matching id — and when the caller is the one who named
// the prefix, the graft is correct and expected. A host that refused this
// would be "safe" and would also be unable to join a folder at all.
func TestFilesPrefixIsTheCallers_OurOwnPullGraftsTwoUnrelatedHistories(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Trip")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	if _, err := workbench.BindFilesFolder(bob.Store(), folder.ID, "Trip"); err != nil {
		t.Fatalf("bob BindFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	if _, err := workbench.WriteFilesFile(alice, folder.ID, "alices.md",
		[]byte("alice's own history\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice WriteFilesFile: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "alice's own"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}
	if _, err := workbench.WriteFilesFile(bob, folder.ID, "bobs.md",
		[]byte("bob's own history\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob WriteFilesFile: %v", err)
	}
	if _, err := bob.Revision().Commit(ctx, prefix, "bob's own"); err != nil {
		t.Fatalf("bob commit: %v", err)
	}

	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folder.ID}),
		"alice is a holder to bob"); err != nil {
		t.Fatalf("alice's policy for bob: %v", err)
	}
	connect()

	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob PullFilesFolder: %v", err)
	}
	t.Logf("(a) bob's pull of an unrelated history at the same id: status=%q conflicts=%v",
		res.Merge.Status, res.Merge.Conflicts)
	if res.Merge.Status != "merged" {
		t.Errorf("(a) two histories with no common ancestor reported %q; A7-3 makes this a "+
			"merge under the folder's rule, with no identity check", res.Merge.Status)
	}

	// Both files, which is what "the merge applies the folder's merge
	// rule" means where a person can see it.
	for _, rel := range []string{"alices.md", "bobs.md"} {
		path, err := filesplane.FilePath(folder.ID, rel)
		if err != nil {
			t.Fatalf("FilePath: %v", err)
		}
		if _, ok := bob.Store().Get(path); !ok {
			t.Errorf("(a) bob binds nothing at %s after the merge he asked for", path)
		}
	}
}
