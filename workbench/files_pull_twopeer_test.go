package workbench_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/peer"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// The measurement `docs/STATUS.md` §68 left owed, and it is owed to a
// claim we published rather than to a feature: **a labelled folder
// through a real two-peer pull, at F-1's address.**
//
// §68 argued from the rules that moving the folder record from
// `files/{id}` to `files/{id}/.folder` fixed a latent data loss — F-7
// binds attachments to the folder's prefix, F-11 keeps a folder current
// by `pull` *on that prefix*, so a record one level ABOVE the prefix is
// outside everything a pull carries, and a folder shared to a person's
// second device would have arrived with every file and no label. The
// reasoning was written down and the containment was gated
// (`FolderPath` is under `ContentPrefix`), but **nothing in this tree
// had watched a labelled folder arrive on a second peer.** That is the
// arm that turns the argument into a result, and it is the arm the
// packet to architecture (§2) said we had not made.
//
// Tier 3 (real-session / integration) per `TESTING-STRATEGY.md`: two
// live peers, a real connection, the kernel's own dispatched `pull`.
//
// ⚠ **The mutation check for this test is to move the record back.**
// Point `filesplane.FolderPath` at `Prefix + id` and the label assertion
// below fails while every single-peer surface stays green — which is
// precisely the shape of the bug, and why no local test could see it.
func TestFilesFolderPull_TwoPeer_RecordAndFileArriveAtTheNewAddress(t *testing.T) {
	alice, bob, ctx := twoConnectedPeers(t)

	// --- Alice makes a folder, places a file, and commits ----------
	folder, err := workbench.CreateFilesFolder(alice.Store(), "Field notes")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	body := []byte("# Field notes\n\nwhat the instrument actually said.\n")
	write, err := workbench.WriteFilesFile(alice, folder.ID, "notes/a.md", body,
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("alice WriteFilesFile: %v", err)
	}
	if write.Status != workbench.FilesFileWritten {
		t.Fatalf("alice's first write reported %q, want %q", write.Status, workbench.FilesFileWritten)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "first"); err != nil {
		t.Fatalf("alice commit %s: %v", filesplane.ContentPrefix(folder.ID), err)
	}

	// --- Bob pulls it, holding no folder record of his own ---------
	//
	// Bob deliberately does NOT create the folder first. F-1 permits a
	// folder with no record and F-11 makes that state reachable, because
	// a pull can deliver a file before the record — so the record
	// arriving *through* the pull is the case under test, not a setup
	// shortcut.
	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob PullFilesFolder: %v", err)
	}
	if res.Merge.Status != "fast_forward" {
		t.Fatalf("bob's first pull reported status %q (conflicts=%v); bob had no prior versions, "+
			"so the only correct answer is fast_forward", res.Merge.Status, res.Merge.Conflicts)
	}

	// Both sides carry no `merge` field, so both rules are the
	// convention default and F-13's comparison must find them equal.
	// Agreement here is not decoration: it is the difference between
	// merging under the folder's rule and merging under the fallback.
	if !res.Agreed {
		t.Errorf("two folders with no merge rule should agree on the convention default; "+
			"got ours=%+v theirs=%+v applied=%+v notes=%v",
			res.OurRule, res.TheirRule, res.Applied, res.Notes)
	}
	if !res.TheirRuleRead {
		t.Errorf("bob could not read alice's folder record; notes=%v", res.Notes)
	}

	// --- ⭐ The label arrived, which is the whole point -------------
	arrived, found, err := workbench.LoadFilesFolder(bob.Store(), folder.ID)
	if err != nil {
		t.Fatalf("bob's copy of the folder record did not decode: %v", err)
	}
	if !found {
		t.Fatalf("bob has no folder record at %s after a fast_forward pull — the record is "+
			"outside what the pull carries, which is exactly the F-1 address bug",
			filesplane.FolderPath(folder.ID))
	}
	if arrived.Record.Label != "Field notes" {
		t.Errorf("bob's label is %q, want %q", arrived.Record.Label, "Field notes")
	}
	if arrived.Display() != "Field notes" {
		t.Errorf("bob would display the folder as %q — a folder that arrived with its files and "+
			"no label renders as its id, which is what this address change exists to prevent",
			arrived.Display())
	}

	// --- And so did the file record, at the same path --------------
	fileEnt, ok := bob.Store().Get(write.Path)
	if !ok {
		t.Fatalf("bob has nothing at %s after the pull", write.Path)
	}
	arrivedFile, err := filesplane.FileDataFromEntity(fileEnt)
	if err != nil {
		t.Fatalf("bob's file record at %s is not an %s: %v", write.Path, filesplane.FileType, err)
	}
	if arrivedFile.Content != write.Content {
		t.Errorf("bob's record names content %s, alice's names %s — the same file must be the "+
			"same entity on both devices (F-2)", arrivedFile.Content, write.Content)
	}
	if arrivedFile.Size != uint64(len(body)) {
		t.Errorf("bob's record carries size %d, want %d", arrivedFile.Size, len(body))
	}
	if arrivedFile.MediaType != nil || arrivedFile.ModifiedAt != nil {
		t.Errorf("bob's record carries media_type=%v modified_at=%v; alice declared neither, and "+
			"an absent field and a written one are two different records (F-10)",
			arrivedFile.MediaType, arrivedFile.ModifiedAt)
	}

	// The folder lists on bob as one folder, through the ordinary
	// listing a surface uses.
	folders := workbench.ListFilesFolders(bob.Store())
	if len(folders) != 1 || folders[0].ID != folder.ID {
		t.Fatalf("bob lists %d folder(s) %v, want exactly %s", len(folders), folders, folder.ID)
	}

	// --- ⚠ F-14: the records converged; the BYTES are a second leg --
	//
	// This is measured rather than asserted either way, because F-14's
	// point is that the answer is the device's and not the protocol's:
	// *"a pull that reports fast_forward has made the folder's shape the
	// same on both sides. It has not put any file's bytes on this
	// device."* What is asserted is the part that is a MUST: the record
	// is here and is NOT a delete, and nothing in the result claims the
	// bytes are here.
	bytesHereAfterPull := bob.Store().ContentStore().Has(arrivedFile.Content)
	t.Logf("F-14: after a fast_forward pull, bob holds the file's blob = %v", bytesHereAfterPull)

	// Now run the second leg explicitly, which is the road F-14 names:
	// reach the bytes by hash from a peer that holds them.
	if err := bob.ContentAt(alice.PeerID()).FetchBlobClosure(ctx, filesplane.ContentNamespace(folder.ID), arrivedFile.Content); err != nil {
		t.Fatalf("bob's second leg for blob %s: %v", arrivedFile.Content, err)
	}
	if !bob.Store().ContentStore().Has(arrivedFile.Content) {
		t.Fatalf("after the second leg bob still does not hold blob %s", arrivedFile.Content)
	}
}

// TestFilesFolderPull_TwoPeer_DeleteTravels is F-11's `FILES-DELETE-TRAVELS`
// in this tree, and it exists because of a sentence we got wrong in
// public.
//
// Another seat's planning document told two teams that deletes do not
// propagate on our folder-sharing road, sourced to one of **our own code
// comments** — a fixed defect's narrative whose repair was three lines
// below it. Deletes do propagate. ⛔ **A correction nobody can re-derive
// is an opinion**, so this is the arm that makes the claim measurable
// rather than asserted: one side unbinds a path, versions it, the other
// pulls, and the file is gone there too.
//
// F-11's mechanism, stated so a reader knows what is being exercised: a
// delete is a **version** — the deleting side binds the path to the
// canonical deletion marker, and *mere absence is not deletion*. The
// receiving merge applies the marker as an unbind. That is also why the
// forbidden content-mirror road (`fetch-diff` + `tree:merge`) cannot
// keep a folder current: EXTENSION-TREE §5.4 makes that merge additive,
// so a deleted file would stay.
//
// ⭐ **This arm is the reason `EnableFilesFolderVersions` exists, and it
// found the gap rather than confirming a plan.** The first version of
// this test unbound the path and committed by hand, which is what the
// rest of this tree does, and bob kept the file — correctly at the time,
// because the go kernel's commit path emitted a version whose trie
// merely LACKED the path, and absence is not deletion.
//
// ⚠ **Do not read that history as *only the auto-versioner emits the
// marker*.** We did, and it was wrong: REVISION §6.1 Amendment 2
// requires the marker from an explicit `commit` too, go's commit path
// was simply skipping it, and that has since been fixed. This arm is now
// one of **two** roads to the same marker — it covers the versions
// attachment, and `…_DeleteTravelsOnTheCommitRoad` covers the commit.
// F-11's `FILES-DELETE-TRAVELS` asks for both by name.
func TestFilesFolderPull_TwoPeer_DeleteTravels(t *testing.T) {
	alice, bob, ctx := twoConnectedPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Two files")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	// F-7's versions attachment, on BOTH sides. F-12 is explicit that
	// between two of one person's devices the versions grant is part of
	// the share, because keeping a folder the same IS following its
	// versions — so each side versions its own copy.
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
		t.Fatalf("bob enable versions: %v", err)
	}

	keep, err := workbench.WriteFilesFile(alice, folder.ID, "keep.txt", []byte("kept\n"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("alice write keep.txt: %v", err)
	}
	doomed, err := workbench.WriteFilesFile(alice, folder.ID, "doomed.txt", []byte("not for long\n"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("alice write doomed.txt: %v", err)
	}
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob first pull: %v", err)
	}
	if _, ok := bob.Store().Get(doomed.Path); !ok {
		t.Fatalf("bob did not receive %s on the first pull, so the delete arm would prove nothing "+
			"(alice's writes are auto-versioned, so no manual commit should be needed)", doomed.Path)
	}

	// Alice deletes one file. No commit: the attachment is what makes
	// this a version, and a version of a delete is a marker.
	del, err := workbench.DeleteFilesFile(alice.Store(), folder.ID, "doomed.txt")
	if err != nil {
		t.Fatalf("alice DeleteFilesFile: %v", err)
	}
	if !del.Removed {
		t.Fatalf("alice's delete removed nothing at %s", del.Path)
	}
	if !del.Travelled() {
		t.Fatalf("alice's delete reports road %q with versions enabled, so it does not consider "+
			"itself a version: %s", del.Road, del.Note)
	}

	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob second pull: %v", err)
	}
	t.Logf("second pull: status=%q conflicts=%v deleted=%v", res.Merge.Status, res.Merge.Conflicts, res.Merge.DeletedCount)

	if _, stillThere := bob.Store().Get(doomed.Path); stillThere {
		t.Errorf("⛔ %s is still bound on bob after alice deleted it and bob pulled — a delete "+
			"is the one change a person most needs to travel", doomed.Path)
	}
	if _, ok := bob.Store().Get(keep.Path); !ok {
		t.Errorf("%s disappeared from bob, and nobody deleted it", keep.Path)
	}
	// The folder's own record must survive a delete inside the folder.
	// It is bound in the same prefix, so it is in everything the pull
	// carries and everything a merge rewrites — which is the reason the
	// address was chosen and also the reason it can be collateral.
	if arrived, found, err := workbench.LoadFilesFolder(bob.Store(), folder.ID); err != nil || !found {
		t.Errorf("bob's folder record is gone after a delete merge (found=%v err=%v)", found, err)
	} else if arrived.Record.Label != "Two files" {
		t.Errorf("bob's label became %q after a delete merge", arrived.Record.Label)
	}
}

// TestFilesFolderPull_TwoPeer_DeleteTravelsOnTheCommitRoad is
// `FILES-DELETE-TRAVELS` **run the second time F-11 now asks for** — the
// deleting side versioned by an explicit `commit` rather than by the
// versions attachment.
//
// ⭐ **This arm used to assert the opposite, and the history is the
// finding.** It shipped as `…_DeleteWithoutVersionsDoesNotTravel`,
// measuring that a delete committed by hand did NOT reach the other
// device and that nothing anywhere failed: the deleting side showed the
// file gone, the receiving side showed it present, the pull reported
// `fast_forward`, and both states were locally consistent. We read that
// as substrate behaviour — *mere absence is not deletion* — and routed
// the conclusion that F-11's delete depends on F-7's versions
// attachment (A-68).
//
// **Architecture declined that framing and it was right to.** REVISION
// §6.1 Amendment 2 requires the marker whenever *auto-version **or an
// explicit `commit`*** emits a version; the go kernel's `handleCommit`
// skipped it, as did rust's auto-version and py's. Our sentence would
// have written one kernel's defect into the convention as its rule. The
// fix landed at go (`commit` binds the marker), and this arm is now the
// positive it was always the falsifier for.
//
// ⛔ **Keep both arms and keep them apart.** The sibling above versions
// by the attachment; this one versions by hand. They are two roads to
// one marker, F-11 §6 names both, and a kernel can lose one while
// keeping the other — which is exactly what had happened. ⚠ The arm
// that catches a regression here is this one going red with the sibling
// green: that is *the commit road stopped binding the marker*, not a
// files-plane bug.
func TestFilesFolderPull_TwoPeer_DeleteTravelsOnTheCommitRoad(t *testing.T) {
	alice, bob, ctx := twoConnectedPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Committed by hand")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	keep, err := workbench.WriteFilesFile(alice, folder.ID, "keep.txt", []byte("kept\n"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("alice write keep.txt: %v", err)
	}
	doomed, err := workbench.WriteFilesFile(alice, folder.ID, "doomed.txt", []byte("not for long\n"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("alice write doomed.txt: %v", err)
	}
	// No versions attachment on either side: an explicit commit is what
	// produces a version at all, which is the road under test.
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "two files"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob first pull: %v", err)
	}
	if _, ok := bob.Store().Get(doomed.Path); !ok {
		t.Fatalf("bob did not receive %s on the first pull, so the delete arm would prove nothing",
			doomed.Path)
	}

	del, err := workbench.DeleteFilesFile(alice.Store(), folder.ID, "doomed.txt")
	if err != nil {
		t.Fatalf("alice DeleteFilesFile: %v", err)
	}
	if !del.Removed {
		t.Fatalf("alice's delete removed nothing at %s", del.Path)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "deleted"); err != nil {
		t.Fatalf("alice commit the delete: %v", err)
	}

	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob second pull: %v", err)
	}
	t.Logf("second pull (commit road): status=%q conflicts=%v deleted=%v",
		res.Merge.Status, res.Merge.Conflicts, res.Merge.DeletedCount)

	if _, stillThere := bob.Store().Get(doomed.Path); stillThere {
		t.Errorf("⛔ %s is still bound on bob after alice deleted it, committed, and bob pulled. "+
			"The commit road is no longer binding the deletion marker — a version whose trie "+
			"merely LACKS the path is absence, and absence is not deletion, so the receiving "+
			"merge keeps its copy and reports success. Check REVISION §6.1 Amendment 2 against "+
			"the kernel's commit path before looking anywhere in this plane", doomed.Path)
	}
	if _, ok := bob.Store().Get(keep.Path); !ok {
		t.Errorf("%s disappeared from bob, and nobody deleted it", keep.Path)
	}

	// ⚠ What `DeleteFilesFile` TOLD the caller, checked against what
	// actually happened. The note and the WillTravel flag are a claim
	// about propagation made at delete time, from the folder's
	// attachments — and this is the one road where that claim used to be
	// right for the wrong reason. A flag that says *no* while the delete
	// travels is worse than no flag: a surface built on it would offer
	// the person a reassurance that is false.
	t.Logf("DeleteFilesFile reported road=%q note=%q", del.Road, del.Note)
	if del.Road != workbench.FilesDeleteOnCommit {
		t.Errorf("road is %q, want %q on an unversioned folder", del.Road, workbench.FilesDeleteOnCommit)
	}
	if del.Travelled() {
		t.Error("the delete claimed it was already a version before anything committed")
	}
	// ⛔ And the note must not tell the person the delete stays here.
	// That was the sentence this surface shipped, and the commit above
	// is the counter-example: it travelled.
	if strings.Contains(del.Note, "stays on this device") {
		t.Errorf("the note still says the delete stays on this device, and this test just "+
			"watched it reach bob: %q", del.Note)
	}
}

// TestFilesFolderPull_TwoPeer_RulesThatDisagreeTakeTheFallback is F-13's
// compare-before-merge, in the case the comparison exists for.
//
// Alice's folder carries a rule; bob's does not, so bob's is the
// convention default. The two are not equal, so **neither** is applied:
// both sides compute `three-way` + `three-way-fallthrough` from the same
// two records, so a collision in that merge becomes a conflict entity —
// reported and recoverable — instead of alice deleting a file that bob
// keeps.
//
// ⚠ **The test writes a `merge` rule, which no non-test file in this
// tree may do** (`TestNothingHereWritesAMergeRule` is the guard, and it
// skips `_test.go` by design). The constraint is about shipping a
// surface that writes one before a second host compares; a fixture
// standing in for that second host is the only way to exercise the arm
// at all.
func TestFilesFolderPull_TwoPeer_RulesThatDisagreeTakeTheFallback(t *testing.T) {
	alice, bob, ctx := twoConnectedPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Disagreeing")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	// Alice's record, as another conformant host would write it.
	if _, err := alice.Store().Put(filesplane.FolderPath(folder.ID), filesplane.FolderType,
		filesplane.FolderData{
			Label: "Disagreeing",
			Merge: &filesplane.MergeRule{
				Strategy:           filesplane.MergeStrategyKeepBoth,
				DeletionResolution: filesplane.DeletionWins,
			},
		}); err != nil {
		t.Fatalf("alice write a rule: %v", err)
	}
	if _, err := workbench.WriteFilesFile(alice, folder.ID, "a.txt", []byte("x\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice write: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "one"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}
	// Bob holds a folder of his own at the same id with no rule, so the
	// comparison has two readable rules that differ.
	if _, err := workbench.BindFilesFolder(bob.Store(), folder.ID, "Disagreeing"); err != nil {
		t.Fatalf("bob bind folder: %v", err)
	}

	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob pull: %v", err)
	}
	if res.Agreed {
		t.Fatalf("two different rules were reported as agreed: ours=%+v theirs=%+v", res.OurRule, res.TheirRule)
	}
	if !res.TheirRuleRead {
		t.Fatalf("bob did not read alice's rule at all; notes=%v", res.Notes)
	}
	if res.TheirRule.Strategy != filesplane.MergeStrategyKeepBoth ||
		res.TheirRule.DeletionResolution != filesplane.DeletionWins {
		t.Errorf("bob read alice's rule as %+v, want keep-both/deletion-wins", res.TheirRule)
	}
	if res.Applied != (filesplane.MergeRule{
		Strategy:           filesplane.MergeStrategyThreeWay,
		DeletionResolution: filesplane.DeletionThreeWayFallthrough,
	}) {
		t.Errorf("applied %+v, want the three-way/three-way-fallthrough fallback", res.Applied)
	}

	// ⛔ And the config did not outlive the pull. A merge config is
	// peer-wide at this substrate — its `pattern` cannot name a folder —
	// so one left behind would govern every other merge on this peer
	// under a rule that belongs to one folder.
	for _, e := range bob.Store().List("system/revision/config/merge/path/") {
		t.Errorf("a merge config survived the pull at %s; it is peer-wide while it is there", e.Path)
	}
}

// TestFilesFolderPull_TwoPeer_RuleOutranksConfig is F-13's
// `FILES-RULE-OUTRANKS-CONFIG`, the §6 check named *"the falsifier for
// F-13's per-call road"*, plus the arm that actually makes it one.
//
// # What the rule claims
//
// A value passed on the `pull` *"outranks every `merge-config` on the
// peer for that merge alone and is never stored, so a config written for
// a file type cannot decide a folder's collision"* (REVISION 3.17 H-7).
// Bob holds a peer-wide `*.md` → `manual` config, which under the §5.1
// cascade would send any `.md` collision to the person instead of
// merging it. The folder's rule is the convention default, `three-way`.
// The rule must win.
//
// # ⚠ The §6 wording is not discriminating, and this test says so in code
//
// §6 asks for *"a non-conflicting `.md` edit"*, and a non-conflicting
// edit never consults a strategy at all: the kernel reaches
// `applyMergeStrategy` only in its `// Both changed.` arm
// (`ext/revision/trie_merge.go`), so one side editing alone is merged by
// the trie walk and `manual` is never asked. **That check passes against
// a host with no per-call rule whatsoever**, which is the one thing a
// falsifier must not do. Reported to architecture rather than quietly
// strengthened — the check is run below as worded, and then again in the
// shape that can fail.
//
// # The collision this uses, and why it is two fields
//
// The three-way merge is **field-wise over the record's CBOR map**: it
// resolves when the two sides changed *different* keys and gives up when
// they changed the same one. So the two sides declare different things
// about the same file — alice a `media_type`, bob a `modified_at`, over
// identical bytes. That is a real collision (both sides changed the
// path, to different hashes), and it is one `three-way` can resolve and
// `manual` cannot. Two sides editing the *bytes* would collide on
// `content` and `size` and be unresolvable under either rule, which
// would again measure nothing.
//
// ⚠ The records are written with `Put` rather than through
// `WriteFilesFile`, because F-3 correctly refuses to rebind a path whose
// bytes are unchanged — so declaring a field over identical bytes is not
// reachable through the write surface. A fixture standing in for a host
// is the only way to build the collision, as in
// `…_RulesThatDisagreeTakeTheFallback`.
func TestFilesFolderPull_TwoPeer_RuleOutranksConfig(t *testing.T) {
	const mdName = "a.md"

	// setUp returns the two peers with a folder whose `a.md` has
	// diverged on alice and bob in different fields, and with bob
	// holding the `*.md` → manual config.
	setUp := func(t *testing.T) (alice, bob *entitysdk.AppPeer, ctx context.Context, folderID, filePath string) {
		t.Helper()
		alice, bob, ctx = twoConnectedPeers(t)

		folder, err := workbench.CreateFilesFolder(alice.Store(), "Markdown")
		if err != nil {
			t.Fatalf("alice CreateFilesFolder: %v", err)
		}
		w, err := workbench.WriteFilesFile(alice, folder.ID, mdName,
			[]byte("# heading\n\nbody\n"), workbench.FilesFileWriteOptions{})
		if err != nil {
			t.Fatalf("alice write %s: %v", mdName, err)
		}
		if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "base"); err != nil {
			t.Fatalf("alice commit base: %v", err)
		}
		// Bob takes the base, so the two sides share an ancestor — which
		// a three-way merge requires and without which it gives up
		// regardless of the rule.
		if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
			workbench.FilesFolderPullOptions{}); err != nil {
			t.Fatalf("bob base pull: %v", err)
		}
		if _, ok := bob.Store().Get(w.Path); !ok {
			t.Fatalf("bob has no base record at %s", w.Path)
		}

		mediaType := "text/markdown"
		var modifiedAt uint64 = 1_762_000_000_000
		if _, err := alice.Store().Put(w.Path, filesplane.FileType, filesplane.FileData{
			Content: w.Content, Size: w.Size, MediaType: &mediaType,
		}); err != nil {
			t.Fatalf("alice declare media_type: %v", err)
		}
		if _, err := bob.Store().Put(w.Path, filesplane.FileType, filesplane.FileData{
			Content: w.Content, Size: w.Size, ModifiedAt: &modifiedAt,
		}); err != nil {
			t.Fatalf("bob declare modified_at: %v", err)
		}
		if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "alice declares"); err != nil {
			t.Fatalf("alice commit: %v", err)
		}
		if _, err := bob.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "bob declares"); err != nil {
			t.Fatalf("bob commit: %v", err)
		}

		// ⛔ The config under test: peer-wide on bob, `manual` for every
		// `.md`. Written through the op, because §2.3 declares the
		// namespace handler-owned and a raw put would bypass the
		// write-time strategy validation.
		if _, err := bob.Revision().MergeConfigSetPath(ctx, "operators-markdown-rule",
			types.RevisionMergeConfigData{Pattern: "*.md", Strategy: "manual"}, nil); err != nil {
			t.Fatalf("bob set the *.md manual config: %v", err)
		}
		return alice, bob, ctx, folder.ID, w.Path
	}

	// --- ⭐ The rule wins ------------------------------------------
	t.Run("the folders rule decides, not the peers config", func(t *testing.T) {
		alice, bob, ctx, folderID, filePath := setUp(t)

		res, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
			workbench.FilesFolderPullOptions{})
		if err != nil {
			t.Fatalf("bob pull: %v", err)
		}
		t.Logf("pull under %s/%s: status=%q conflicts=%v",
			res.Applied.Strategy, res.Applied.DeletionResolution, res.Merge.Status, res.Merge.Conflicts)

		if !res.Agreed || res.Applied != filesplane.DefaultMergeRule() {
			t.Fatalf("the two sides should agree on the convention default; applied=%+v agreed=%v",
				res.Applied, res.Agreed)
		}
		if len(res.Merge.Conflicts) > 0 {
			t.Errorf("⛔ the pull reported %d conflict(s) %v. Bob's peer-wide `*.md` → manual "+
				"config decided a collision that F-13 says the FOLDER decides, which means the "+
				"per-call rule did not outrank the §5.1 cascade",
				len(res.Merge.Conflicts), res.Merge.Conflicts)
		}

		// ⭐ **Both declarations survive — and DRAFT 6 moved WHERE.** §6
		// now words this arm for both resolving rules: *"under
		// `three-way` the merged record carries both changes; under the
		// default `keep-both`, both records are bound."* So the positive
		// evidence that a rule ran — rather than nothing having been
		// reported — is one of those two shapes, chosen by the rule the
		// pull actually carried, and a missing declaration is a failure
		// under either.
		//
		// ⚠ The three-way arm is kept reachable rather than deleted: a
		// person who sets `three-way` gets exactly that road, and when
		// the default moved this assertion was the only thing in the tree
		// that noticed the merge had stopped being field-wise.
		declarations := func(path string) (hasMedia, hasModified bool, content string) {
			ent, ok := bob.Store().Get(path)
			if !ok {
				return false, false, ""
			}
			fd, decErr := filesplane.FileDataFromEntity(ent)
			if decErr != nil {
				t.Fatalf("bob's record at %s did not decode: %v", path, decErr)
			}
			return fd.MediaType != nil, fd.ModifiedAt != nil, fd.Content.String()
		}

		atPath, modifiedAtPath, contentAtPath := declarations(filePath)
		if contentAtPath == "" {
			t.Fatalf("bob has nothing at %s after the merge", filePath)
		}

		switch res.Applied.Strategy {
		case filesplane.MergeStrategyThreeWay:
			if !atPath || !modifiedAtPath {
				t.Errorf("bob's merged record carries media_type=%v modified_at=%v; a three-way "+
					"merge of two records that changed different fields keeps both, so a "+
					"missing one means the merge did not run field-wise", atPath, modifiedAtPath)
			}
		case filesplane.MergeStrategyKeepBoth:
			// ⭐ **Under 4.2 this is the SAME shape as three-way, and that
			// is the point.** §5.1's `keep-both` row runs *"the field
			// merge first"*; these two records changed different fields,
			// so the field merge resolves the path and the row's first
			// clause applies — *"one entity"*, nothing beside. The copies
			// clause (*"otherwise the display, with the copies beside"*)
			// is reached only where the field merge leaves a conflict on a
			// field `keep_both_fields` names, which a metadata-only
			// divergence does not.
			//
			// ⛔ **This branch used to require a kept copy here and fail
			// without one, citing DRAFT 6 §6's *"under the default, BOTH
			// records are bound"*.** That sentence is about a collision the
			// field merge cannot resolve. Requiring it of one the field
			// merge CAN resolve asked the kernel to discard a clean merge
			// in favour of two files — the opposite of what keep-both is
			// for. The kept copies assertion is now the negative, and the
			// positive evidence is the merged record carrying both sides'
			// declarations, exactly as the three-way arm requires.
			if !atPath || !modifiedAtPath {
				t.Errorf("⛔ bob's merged record carries media_type=%v modified_at=%v. Under "+
					"keep-both the field merge still runs FIRST (§5.1), and two records that "+
					"changed different fields merge into one entity carrying both — a missing "+
					"declaration means a side's change was discarded, which is the one thing "+
					"every strategy in §5.1 forbids", atPath, modifiedAtPath)
			}
			if kept := keptCopies(folderBindings(t, bob, folderID), mdName); len(kept) != 0 {
				t.Errorf("⛔ %d kept cop(ies) bound beside %s for a collision the FIELD MERGE "+
					"RESOLVED. §5.1's keep-both row binds copies only where the field merge "+
					"leaves a conflict on a named field; a copy of a file whose bytes never "+
					"diverged is a second file a person did not make. Kept: %v",
					len(kept), filePath, kept)
			}
			_ = contentAtPath
		default:
			t.Fatalf("this arm does not know what positive evidence looks like under %q",
				res.Applied.Strategy)
		}

		// ⛔ And nothing was written to the config namespace by the pull.
		// The operator's config is still there, untouched, and ours is
		// not — because there is no "ours" any more.
		configs := workbench.MergeConfigsOnThisPeer(bob.Store())
		if len(configs) != 1 || configs[0] != "operators-markdown-rule" {
			t.Errorf("merge configs on bob after the pull: %v — want exactly the operator's own. "+
				"F-13 makes writing one to carry a folder's rule a MUST NOT", configs)
		}
	})

	// --- §6 as worded, which passes for the wrong reason -----------
	t.Run("the section 6 wording passes without exercising the rule", func(t *testing.T) {
		alice, bob, ctx := twoConnectedPeers(t)

		folder, err := workbench.CreateFilesFolder(alice.Store(), "Markdown")
		if err != nil {
			t.Fatalf("alice CreateFilesFolder: %v", err)
		}
		if _, err := bob.Revision().MergeConfigSetPath(ctx, "operators-markdown-rule",
			types.RevisionMergeConfigData{Pattern: "*.md", Strategy: "manual"}, nil); err != nil {
			t.Fatalf("bob set the *.md manual config: %v", err)
		}
		w, err := workbench.WriteFilesFile(alice, folder.ID, mdName,
			[]byte("# heading\n\nonly alice edits this\n"), workbench.FilesFileWriteOptions{})
		if err != nil {
			t.Fatalf("alice write: %v", err)
		}
		if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "one side"); err != nil {
			t.Fatalf("alice commit: %v", err)
		}

		res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
			workbench.FilesFolderPullOptions{})
		if err != nil {
			t.Fatalf("bob pull: %v", err)
		}
		if len(res.Merge.Conflicts) > 0 {
			t.Errorf("a one-sided .md edit conflicted: %v", res.Merge.Conflicts)
		}
		if _, ok := bob.Store().Get(w.Path); !ok {
			t.Errorf("the one-sided .md edit did not arrive at %s", w.Path)
		}
		if configs := workbench.MergeConfigsOnThisPeer(bob.Store()); len(configs) != 1 {
			t.Errorf("merge configs on bob after the pull: %v", configs)
		}
		// ⚠ Green, and it would be green with no per-call rule at all.
		// Kept because §6 names it; it is not the falsifier.
		t.Log("§6's wording is satisfied — and a strategy was never consulted, because the " +
			"kernel reaches applyMergeStrategy only when BOTH sides changed the path")
	})

	// --- ⛔ The falsifier THAT DOES NOT FALSIFY, and why -------------
	//
	// **This arm was built to be the control and it cannot be one.** The
	// intent: pull the same collision through the raw op with no per-call
	// rule, let the §5.1 cascade decide, and watch bob's `manual` config
	// refuse the merge — proving that what suppressed it in the arm above
	// was the per-call rule. It reported *"the config did NOT decide this
	// merge even with no per-call rule"* and asked, in its own failure
	// text, for the collision to be rebuilt so the config could reach it.
	//
	// ⭐ **Re-read against the folded text, that is `EXTENSION-REVISION`
	// 4.2 behaving correctly, and the collision cannot be rebuilt to fix
	// it from here.** §5.1's cascade hands a path to *"a peer's own
	// resolution"* only where **the sync merge left it open**, and this
	// fixture's collision is two records that changed DIFFERENT fields:
	// the field merge resolves it (§5.2), the sync merge decides the path,
	// and *"a per-call value never reaches a path the sync merge
	// decided"* — nor does a config. Nothing is open, so nothing cascades.
	//
	// Rebuilding it as a `content` collision does not help either: a
	// conflict the field merge leaves open is left open by every built-in
	// a config can name (`three-way` and `manual` by definition,
	// `source-wins`/`target-wins` because *"a going-in has no
	// caller-chosen side"*, `lww` for want of a basis, `keep-both` as *"the
	// display, with the copies beside"* — still an open conflict). **The
	// only config that visibly closes a content collision is `handler`**,
	// and dispatching one is new fixture work, not a rebuild.
	//
	// ⇒ So this arm asserts what is true and **names what it does not
	// prove**, rather than staying red against a premise 4.2 removed. The
	// owed falsifier — a `handler` merge config, or a bound `.merge-rule`
	// leaving a path open for the config to close — is routed and is the
	// only thing that would make the sibling arm's claim load-bearing.
	t.Run("the peer config cannot reach a path the sync merge decided", func(t *testing.T) {
		alice, bob, ctx, folderID, _ := setUp(t)

		res, err := bob.Revision().PullOp(ctx, types.RevisionPullParamsData{
			Prefix:       filesplane.ContentPrefix(folderID),
			Remote:       alice.PeerID(),
			RemotePrefix: filesplane.ContentPrefix(folderID),
			// Strategy and DeletionResolution deliberately absent.
		})
		if err != nil {
			t.Fatalf("bob raw pull: %v", err)
		}
		t.Logf("pull with NO per-call rule, bob holding a `*.md` → manual config: "+
			"status=%q conflicts=%v", res.Status, res.Conflicts)

		if len(res.Conflicts) != 0 {
			t.Errorf("⛔ bob's `*.md` → manual config DID reach this merge with no per-call "+
				"rule (status=%q conflicts=%v). That contradicts §5.1: the two records changed "+
				"different fields, so the field merge resolves the path in the SYNC MERGE, and "+
				"neither a per-call value nor a configuration reaches a path the sync merge "+
				"decided. If this is real, the cascade is consulting peer-local configuration "+
				"before the field merge — route it to core-go with both records.",
				res.Status, res.Conflicts)
		}
		// The config is still installed: this arm measures the cascade, not
		// a config that quietly went missing and would make the result
		// vacuous either way.
		if configs := workbench.MergeConfigsOnThisPeer(bob.Store()); len(configs) != 1 {
			t.Fatalf("bob holds %d merge config(s), want the 1 this fixture installed — with "+
				"none installed this arm passes by measuring nothing: %v",
				len(configs), configs)
		}
		t.Log("⚠ THIS ARM IS NOT A FALSIFIER FOR THE ONE ABOVE. It shows the config did not " +
			"decide; it cannot show that the per-call rule is what stopped it, because the " +
			"sync merge decided this path before either could be consulted. The sibling arm's " +
			"claim that the folder's rule OUTRANKS the peer's config is, on this fixture, " +
			"unfalsified rather than confirmed.")
	})
}

// TestFilesFolderPull_TwoPeer_EditApart is F-11/F-13's
// `FILES-EDIT-APART`, and it is the measurement **architecture asked
// this seat for by name** — the one §7 Q7 waits on.
//
// # The case
//
// *"One device edits a file and the other deletes it while apart; after
// both pull, the edit survives under the default `deletion_resolution`,
// and both devices have one head hash."* Both folders carry F-7's
// versions attachment, so **both sides are auto-versioning while both
// sides are writing** — which is Q7's whole subject: a folder
// auto-versioned by its own writes and kept current from another peer at
// the same time.
//
// # ⭐ What Q7 is actually asking, and what this reports
//
// Q7 is open because *"one-sided `FILES-DELETE-TRAVELS` converges on one
// kernel. On another, the follower's apply minted one auto-version per
// bound path on top of the fetched head, so the next pull was a
// three-way merge."* **The count of follower versions per pull is the
// measurement that decides it.** So this test counts versions on each
// side before and after every pull and logs the deltas. A delta of one
// is the merge's own version; a delta that scales with the number of
// bound paths is the pathology browser-rust measured at the Rust kernel,
// and it would mean two auto-versioning devices can never settle.
//
// ⚠ **The counts are LOGGED and the convergence is ASSERTED.** The
// counts are a cross-impl datum for a question that is not ours to
// rule, and pinning a number we have no normative basis for would turn
// an open question into a local gate. What is asserted is what §6 states
// as the check.
//
// # ⛔ What a green run here does NOT claim
//
// §6 says this check runs *"between two independent hosts whose local
// defaults differ."* **Both peers here are the same kernel built from
// the same source**, so this measures the mechanism and the counts, not
// cross-implementation agreement. Differing local defaults cannot even
// be set up at one seat, and under F-13 they no longer decide a folder's
// merge anyway — the rule rides the pull. Said plainly because a count
// from one kernel reported without that sentence reads as a cohort
// result.
// ⭐ **It is run at two folder sizes, and the comparison is the answer.**
// Q7's question is not *what is the delta* but *does the delta scale
// with the number of bound paths* — "one auto-version per bound path" is
// a count that grows, and a merge's own version is a count that does
// not. One size cannot tell those apart: a folder with four files whose
// pull mints two versions is consistent with both until a folder with
// ten files is measured beside it. The sizes are reported together for
// that reason, and `fillers` is deliberately far apart between them.
func TestFilesFolderPull_TwoPeer_EditApart(t *testing.T) {
	deltas := map[int][2]int{}
	for _, fillers := range []int{3, 11} {
		fillers := fillers
		t.Run(fmt.Sprintf("%d filler files", fillers), func(t *testing.T) {
			deltas[fillers] = editApartRound(t, fillers)
		})
	}

	// The comparison Q7 turns on. Both sizes must have produced a
	// reading for it to mean anything.
	small, okSmall := deltas[3]
	large, okLarge := deltas[11]
	if !okSmall || !okLarge {
		t.Fatal("one of the two sizes did not report a delta, so the scaling question is " +
			"unanswered — a single reading cannot distinguish a per-merge version from a " +
			"per-path one")
	}
	t.Logf("⭐ Q7 MEASUREMENT (go kernel, both sides auto-versioning): bound paths 5 → 13; "+
		"follower versions per pull %d → %d; leader versions per pull %d → %d",
		small[0], large[0], small[1], large[1])
	if small == large {
		t.Logf("⭐ the per-pull version count does NOT scale with bound paths (identical at " +
			"both sizes), so this kernel does not mint one auto-version per bound path on top " +
			"of the fetched head — the pathology browser-rust measured at the Rust kernel does " +
			"not reproduce here")
	} else {
		t.Logf("⚠ the per-pull version count MOVED with folder size (%v → %v). If it tracks "+
			"the path count, this is the Q7 pathology at this kernel too, and two "+
			"auto-versioning devices will take more rounds to settle as a folder grows",
			small, large)
	}
}

// editApartRound runs one FILES-EDIT-APART with the given number of
// untouched filler files and returns the per-pull version deltas as
// {follower, leader}.
func editApartRound(t *testing.T, fillers int) [2]int {
	t.Helper()
	alice, bob, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Edited apart")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	// Both sides auto-version, which is the configuration Q7 is about.
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
		t.Fatalf("bob enable versions: %v", err)
	}

	// A base both sides share. Several bound paths on purpose: if a
	// follower mints one version per bound path, the count has to be
	// able to show it.
	shared, err := workbench.WriteFilesFile(alice, folder.ID, "shared.txt",
		[]byte("the line they both care about\n"), workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("alice write shared.txt: %v", err)
	}
	fillerNames := make([]string, 0, fillers)
	for i := 0; i < fillers; i++ {
		name := fmt.Sprintf("filler-%02d.txt", i)
		fillerNames = append(fillerNames, name)
		if _, err := workbench.WriteFilesFile(alice, folder.ID, name,
			[]byte("filler for "+name+"\n"), workbench.FilesFileWriteOptions{}); err != nil {
			t.Fatalf("alice write %s: %v", name, err)
		}
	}
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob base pull: %v", err)
	}
	if _, ok := bob.Store().Get(shared.Path); !ok {
		t.Fatalf("bob has no base record at %s", shared.Path)
	}

	// --- Apart: alice edits, bob deletes ---------------------------
	if _, err := workbench.WriteFilesFile(alice, folder.ID, "shared.txt",
		[]byte("the line they both care about, as alice now has it\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice edit shared.txt: %v", err)
	}
	bobDel, err := workbench.DeleteFilesFile(bob.Store(), folder.ID, "shared.txt")
	if err != nil {
		t.Fatalf("bob delete shared.txt: %v", err)
	}
	if !bobDel.Removed || !bobDel.Travelled() {
		t.Fatalf("bob's delete: removed=%v road=%q — this arm needs a delete that is a version",
			bobDel.Removed, bobDel.Road)
	}

	// --- Both pull, and every pull is counted ----------------------
	const maxRounds = 3
	converged := 0
	var firstRoundDeltas [2]int
	for round := 1; round <= maxRounds; round++ {
		bobBefore := versionCount(t, ctx, bob, prefix)
		bobRes, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
			workbench.FilesFolderPullOptions{})
		if err != nil {
			t.Fatalf("round %d: bob pull: %v", round, err)
		}
		bobAfter := versionCount(t, ctx, bob, prefix)

		aliceBefore := versionCount(t, ctx, alice, prefix)
		aliceRes, err := workbench.PullFilesFolder(ctx, alice, folder.ID, bob.PeerID(),
			workbench.FilesFolderPullOptions{})
		if err != nil {
			t.Fatalf("round %d: alice pull: %v", round, err)
		}
		aliceAfter := versionCount(t, ctx, alice, prefix)

		// ⭐ Q7's measurement, per pull, per side. The FIRST round is the
		// one that is comparable across folder sizes: later rounds (if
		// any) are merging an already-merged head and are a different
		// question.
		if round == 1 {
			firstRoundDeltas = [2]int{bobAfter - bobBefore, aliceAfter - aliceBefore}
		}
		t.Logf("round %d — bob (follower, merging) pull: status=%q conflicts=%v versions %d→%d "+
			"(Δ%+d); alice (leader) pull: status=%q conflicts=%v versions %d→%d (Δ%+d)",
			round, bobRes.Merge.Status, bobRes.Merge.Conflicts, bobBefore, bobAfter, bobAfter-bobBefore,
			aliceRes.Merge.Status, aliceRes.Merge.Conflicts, aliceBefore, aliceAfter, aliceAfter-aliceBefore)

		aliceHead := headHash(t, ctx, alice, prefix)
		bobHead := headHash(t, ctx, bob, prefix)
		if aliceHead == bobHead {
			converged = round
			t.Logf("⭐ converged after %d round(s) of mutual pull; one head hash on both sides: %s",
				round, aliceHead)
			break
		}
		t.Logf("round %d — NOT converged: alice head %s, bob head %s", round, aliceHead, bobHead)
	}

	// §6's second claim.
	if converged == 0 {
		t.Errorf("⛔ %d rounds of mutual pull and the two devices still hold different head "+
			"hashes. §6's FILES-EDIT-APART requires one head hash on both; two auto-versioning "+
			"devices that each mint a version while applying the other's are the shape that "+
			"never settles, and the per-pull version deltas logged above say whether that is "+
			"what happened here", maxRounds)
	}

	// ⭐ §6's first claim: the edit survives, under the default
	// `deletion_resolution` (`preserve-on-conflict`) — which is the
	// rule the pull carried, because both records carry no `merge`.
	for _, side := range []struct {
		who string
		ap  *entitysdk.AppPeer
	}{{"alice", alice}, {"bob", bob}} {
		ent, ok := side.ap.Store().Get(shared.Path)
		if !ok {
			t.Errorf("⛔ %s no longer holds %s. Under the convention default, "+
				"preserve-on-conflict, a delete that collides with an edit must keep the EDIT — "+
				"a person who changed a file and a person who removed it are not resolved in "+
				"favour of the removal", side.who, shared.Path)
			continue
		}
		fd, decErr := filesplane.FileDataFromEntity(ent)
		if decErr != nil {
			t.Errorf("%s's surviving record did not decode: %v", side.who, decErr)
			continue
		}
		t.Logf("%s holds %s naming content %s", side.who, shared.Path, fd.Content)
	}

	// And the filler paths are untouched on both sides — a merge that
	// resolved the collision by taking one side wholesale would also
	// have moved these, and the head-hash check alone would not say so.
	for _, name := range fillerNames {
		p, err := filesplane.NormalizedFilePath(folder.ID, name)
		if err != nil {
			t.Fatalf("path for %s: %v", name, err)
		}
		if _, ok := alice.Store().Get(p); !ok {
			t.Errorf("alice lost %s, which nobody touched", p)
		}
		if _, ok := bob.Store().Get(p); !ok {
			t.Errorf("bob lost %s, which nobody touched", p)
		}
	}
	return firstRoundDeltas
}

// versionCount is the length of the revision chain at prefix — Q7's
// counter.
//
// ⚠ A limit is passed explicitly: the handler's default is around 50,
// and a walk that silently stopped there would report a count that is a
// ceiling rather than a measurement. `HasMore` is checked for the same
// reason.
func versionCount(t *testing.T, ctx context.Context, ap *entitysdk.AppPeer, prefix string) int {
	t.Helper()
	limit := uint64(500)
	res, err := ap.Revision().Log(ctx, types.RevisionLogParamsData{Prefix: prefix, Limit: &limit})
	if err != nil {
		t.Fatalf("revision log at %s: %v", prefix, err)
	}
	if res.HasMore {
		t.Fatalf("the revision chain at %s is longer than %d — the count below would be a "+
			"ceiling, not a measurement", prefix, limit)
	}
	return len(res.Versions)
}

// headHash is the prefix's current head, which is what "one head hash on
// both devices" is measured against.
func headHash(t *testing.T, ctx context.Context, ap *entitysdk.AppPeer, prefix string) hash.Hash {
	t.Helper()
	st, err := ap.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("revision status at %s: %v", prefix, err)
	}
	return st.Head
}

// twoWritingPeers is [twoConnectedPeers] with grants open in BOTH
// directions, because `FILES-EDIT-APART` has each side pull from the
// other.
//
// ⚠ The asymmetric fixture is not enough here and the failure would be
// confusing: bob connects to alice, so alice can reach bob over that
// same channel, but only if bob's connection grants admit it. With the
// default posture alice's pull comes back 403 from bob's side, which
// reads as a pull bug rather than a fixture one.
func twoWritingPeers(t *testing.T) (alice, bob *entitysdk.AppPeer, ctx context.Context) {
	t.Helper()

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		ListenAddr: "127.0.0.1:0",
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("CreatePeer alice: %v", err)
	}
	t.Cleanup(func() { _ = alice.Close() })

	bob, err = entitysdk.CreatePeer(entitysdk.PeerConfig{
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("CreatePeer bob: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	ready := make(chan struct{})
	listenErr := make(chan error, 1)
	go func() { listenErr <- alice.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-listenErr:
		t.Fatalf("alice listen: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("alice listen timeout")
	}
	if _, err := bob.Connect(ctx, alice.Addr().String()); err != nil {
		t.Fatalf("bob connect: %v", err)
	}
	return alice, bob, ctx
}

// twoConnectedPeers builds the harness both arms need: alice listening
// with open connection grants, bob connected to her.
//
// Alice's grants are deliberately open because what is under test is the
// folder road, not the grant posture — F-12 is what decides which grants
// a *share* carries, and a test that also had to mint them would fail
// for two reasons at once.
func twoConnectedPeers(t *testing.T) (alice, bob *entitysdk.AppPeer, ctx context.Context) {
	t.Helper()

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		ListenAddr: "127.0.0.1:0",
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("CreatePeer alice: %v", err)
	}
	t.Cleanup(func() { _ = alice.Close() })

	bob, err = entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer bob: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	ready := make(chan struct{})
	listenErr := make(chan error, 1)
	go func() { listenErr <- alice.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-listenErr:
		t.Fatalf("alice listen: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("alice listen timeout")
	}
	if _, err := bob.Connect(ctx, alice.Addr().String()); err != nil {
		t.Fatalf("bob connect: %v", err)
	}
	return alice, bob, ctx
}
