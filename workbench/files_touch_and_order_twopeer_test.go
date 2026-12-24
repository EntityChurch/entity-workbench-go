package workbench_test

import (
	"bytes"
	"fmt"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// pathOutcome is one run of the one-way topology: which head sorted
// first, and whose bytes kept the path afterwards.
type pathOutcome struct {
	fixture        string
	ownerHeadFirst bool
	// shown is the side whose bytes the merge bound at the path (§2.2's
	// display). It is NOT a winner: the other side stays in the frontier.
	shown string
	// smallestContent is the side whose RECORD ENTITY hash is the smaller
	// of the frontier's — the side §2.2 requires the display to show.
	smallestContent string
	// smallestEntityIsShown is §2.2's display rule as the record itself
	// reports it: `shown` names the smallest frontier entity.
	smallestEntityIsShown bool
	// shownMatchesPath cross-checks the record against the tree: the
	// entity `shown` names is the one actually bound at the path.
	shownMatchesPath  bool
	status            string
	conflictOpen      bool
	frontierNamesBoth bool
	keptCopies        int
}

// sideOfEntity names which side's bytes a frontier entity carries, for a
// readable report. "neither" where the entity is absent or holds other bytes.
func sideOfEntity(t *testing.T, ap *entitysdk.AppPeer, ent hash.Hash, ownerHash, readerHash string) string {
	t.Helper()
	if ent.IsZero() {
		return "neither"
	}
	e, ok := ap.Store().GetByHash(ent)
	if !ok {
		return "neither"
	}
	fd, err := filesplane.FileDataFromEntity(e)
	if err != nil {
		return "neither"
	}
	switch fd.Content.String() {
	case ownerHash:
		return "owner"
	case readerHash:
		return "reader"
	}
	return "neither"
}

// Three measurements about a content-addressed file sync, none of which
// existed in this tree, and all three of which decide a convention
// question that was about to be settled by reasoning.
//
// The operator's question, in the operator's words: *"I change the
// modified_at date even though nothing was modified, or I touch the
// file — does that trigger a whole sync of the file? Are we
// content-addressing the part that needs to be content-addressed?"* And
// the standing instruction under it: **run the scenario, do not reason
// about it.**
//
// They are one subject, because `modified_at` is about to become
// load-bearing twice over. `APP-CONVENTION-FILES` DRAFT 6 Amendment 1
// (`A-D6-5`) rules that a `keep-both` collision gives the path to the
// record declaring the later `modified_at`, with `EXTENSION-REVISION`
// 3.17 `H-8` as the mechanism (`keep_both_order`). So the field stops
// being metadata a surface displays and becomes **the field that decides
// which of two files keeps its name.** Before building that, two things
// have to be true of it and neither had been measured here:
//
//   - A change to `modified_at` alone must not look like a change to the
//     file. (`touch at the write surface`, and `a stamped mtime`.)
//   - The order the kernel actually applies today has to be known, not
//     assumed, because the amendment says our favourable measurement was
//     luck. (`which side keeps the path`.)
//
// Tier 3 (real-session / integration) per `TESTING-STRATEGY.md` for the
// two-peer arms: live peers, a real connection, the kernel's dispatched
// `pull`. The first arm is Tier 2 — one peer, our own write surface.
func TestFilesModifiedAt_IsNotContent(t *testing.T) {
	t.Run("touch at the write surface is not a write", testTouchIsNotAWrite)
	t.Run("a stamped mtime makes identical bytes look like a change", testStampedMtimeTwoPeer)
	t.Run("a touch against an edit resurrects the old bytes", testTouchAgainstEdit)
	t.Run("which side keeps the path is head-hash order", testWhichSideKeepsThePath)
	t.Run("the losing order churns, round by round", testLosingOrderChurns)
}

// testTouchIsNotAWrite is the operator's question at the surface a person
// actually reaches: same bytes, new `modified_at` declaration.
//
// F-3 as landed says a party that re-saves a file whose bytes hash to the
// bound record's `content` MUST NOT rebind the path. The narrowed F-3
// (Amendment 1, `A-D6-7`) adds one exception for a *declared field* and
// explicitly keeps `modified_at` out of it: *"the new record carries the
// bound record's content, size and modified_at unchanged: modified_at
// declares when the content changed, and it did not."*
//
// ⭐ What is asserted is the whole chain, not just the return value: no
// rebind, the same entity hash at the path, and — the half that is the
// operator's actual worry — **no new version**, because a version is what
// a counterpart's pull would come and fetch.
func testTouchIsNotAWrite(t *testing.T) {
	alice, _, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Touch")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)
	const rel = "notes.txt"
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("enable versions: %v", err)
	}

	body := []byte("bytes that never change\n")
	t1 := uint64(1_700_000_000_000)
	if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, body,
		workbench.FilesFileWriteOptions{ModifiedAtMillis: &t1}); err != nil {
		t.Fatalf("first write: %v", err)
	}
	path, err := filesplane.NormalizedFilePath(folder.ID, rel)
	if err != nil {
		t.Fatalf("NormalizedFilePath: %v", err)
	}
	before, ok := alice.Store().Get(path)
	if !ok {
		t.Fatalf("nothing bound at %s after the first write", path)
	}
	versionsBefore := versionCount(t, ctx, alice, prefix)

	// The touch: the same bytes, a later declared time. This is what a
	// `touch(1)` plus a re-index produces, and what any host that reads
	// the disk's mtime back into the record would hand us.
	t2 := t1 + 86_400_000
	w, err := workbench.WriteFilesFile(alice, folder.ID, rel, body,
		workbench.FilesFileWriteOptions{ModifiedAtMillis: &t2})
	if err != nil {
		t.Fatalf("touch write: %v", err)
	}

	if w.Status != workbench.FilesFileUnchanged {
		t.Errorf("⛔ a re-save of identical bytes with a later `modified_at` reported %q, want "+
			"%q. F-3: unchanged bytes are not a write, and Amendment 1 keeps `modified_at` out "+
			"of the one exception it adds", w.Status, workbench.FilesFileUnchanged)
	}
	after, ok := alice.Store().Get(path)
	if !ok {
		t.Fatalf("nothing bound at %s after the touch", path)
	}
	if before.ContentHash != after.ContentHash {
		t.Errorf("⛔ the touch REBOUND %s: entity %s → %s. Two devices holding the same bytes "+
			"would then hold different entities, every pull would see a change, and the file "+
			"would sync for a reason that is not a change to it",
			path, before.ContentHash, after.ContentHash)
	}
	if got := versionCount(t, ctx, alice, prefix); got != versionsBefore {
		t.Errorf("⛔ the touch created a version: %d → %d. A version is what a counterpart's "+
			"pull comes and fetches, so this is the operator's question answered the wrong way",
			versionsBefore, got)
	}
	t.Logf("⭐ touch at the write surface: status=%q, entity unchanged at %s, versions %d → %d",
		w.Status, before.ContentHash, versionsBefore, versionCount(t, ctx, alice, prefix))

	// ⚠ The same short-circuit is what drops a `media_type` correction
	// (`A-D6-7`, which arch ruled for and we have not built). Measured
	// here so the two halves of F-3 are visible in one place: this is the
	// behaviour the narrowed F-3 changes, and the arm above is the
	// behaviour it keeps.
	mt := "text/markdown"
	mw, err := workbench.WriteFilesFile(alice, folder.ID, rel, body,
		workbench.FilesFileWriteOptions{MediaType: &mt})
	if err != nil {
		t.Fatalf("media-type correction: %v", err)
	}
	corrected, _ := alice.Store().Get(path)
	fd, err := filesplane.FileDataFromEntity(corrected)
	if err != nil {
		t.Fatalf("decode after the correction: %v", err)
	}
	declared := "<absent>"
	if fd.MediaType != nil {
		declared = *fd.MediaType
	}
	t.Logf("⚠ `media_type` correction on unchanged bytes: status=%q, the record now declares "+
		"%s — the narrowed F-3 (A-D6-7) makes this a write, and this seat still drops it",
		mw.Status, declared)
}

// testStampedMtimeTwoPeer is the operator's question on the road that
// matters: two devices, identical bytes, and one of them declaring a
// `modified_at` the other does not.
//
// ⭐ **Why this is reachable and not a straw man.** Our own write surface
// cannot produce it — the arm above shows F-3 short-circuits first — but
// the kernel's local-files road does it on every write:
// `ext/localfiles/operations.go` and `watcher.go` both build the record
// with `ModifiedAt: &modTime` out of `info.ModTime()`, the **receiving
// disk's** observation, and `MediaType: guessMediaType(path)`, an
// inferred value. F-2 forbids exactly that (*"Carried unchanged by every
// replica and every mount. Never a replica's own observation"*), and the
// fix is `DOMAIN-LOCAL-FILES` v1.6 `L-1` — which is filed on the T10
// track and is not built at any kernel. So this arm stands in for *any*
// host or bridge that stamps a local time, which today includes the only
// mount road there is.
//
// The record is rebound directly here, because that is precisely what
// such a host does and what no surface of ours will do for us.
//
// Nothing is asserted about which outcome is correct — what is asserted
// is that the two devices do not silently end up holding **two files
// with one content hash**, and the rest is reported, because the
// convention question (does `keep-both` fire on a metadata-only
// collision) is arch's to rule and is `A-D6-6`.
func testStampedMtimeTwoPeer(t *testing.T) {
	alice, bob, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Stamped")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)
	const rel = "notes.txt"
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}
	setFolderRule(t, alice, folder.ID, keepBothRule())

	body := []byte("one file, written once, never edited again\n")
	t1 := uint64(1_700_000_000_000)
	if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, body,
		workbench.FilesFileWriteOptions{ModifiedAtMillis: &t1}); err != nil {
		t.Fatalf("alice write: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "v1"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob base pull: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
		t.Fatalf("bob enable versions: %v", err)
	}

	path, err := filesplane.NormalizedFilePath(folder.ID, rel)
	if err != nil {
		t.Fatalf("NormalizedFilePath: %v", err)
	}
	arrived, ok := bob.Store().Get(path)
	if !ok {
		t.Fatalf("bob holds nothing at %s after the base pull", path)
	}
	rec, err := filesplane.FileDataFromEntity(arrived)
	if err != nil {
		t.Fatalf("bob's arrived record does not decode: %v", err)
	}
	contentBefore := rec.Content

	// ⭐ The stamp. Bob's disk hands back a different mtime — a copy, a
	// restore, a `touch`, a filesystem with coarser granularity, a clock
	// that disagrees — and bob's host writes it into the record. The
	// BYTES ARE IDENTICAL: `content` is carried over untouched.
	t2 := t1 + 3_600_000
	stamped := rec
	stamped.ModifiedAt = &t2
	if _, err := bob.Store().Put(path, filesplane.FileType, stamped); err != nil {
		t.Fatalf("bob rebind with a stamped mtime: %v", err)
	}
	// Alice, meanwhile, does nothing at all to the file.

	bobRes, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob pull after the stamp: %v", err)
	}
	aliceRes, err := workbench.PullFilesFolder(ctx, alice, folder.ID, bob.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("alice pull after the stamp: %v", err)
	}

	names := map[string]string{contentBefore.String(): "THE-ONE-AND-ONLY-BLOB"}
	aliceB := folderBindings(t, alice, folder.ID)
	bobB := folderBindings(t, bob, folder.ID)
	aliceSt := revisionStatus(t, ctx, alice, prefix)
	bobSt := revisionStatus(t, ctx, bob, prefix)

	t.Logf("⭐ nobody changed a byte. bob's merge=%q conflicts=%v · alice's merge=%q conflicts=%v",
		bobRes.Merge.Status, bobRes.Merge.Conflicts, aliceRes.Merge.Status, aliceRes.Merge.Conflicts)
	t.Logf("⭐ alice holds %s", renderBindings(aliceB, names))
	t.Logf("⭐ bob   holds %s", renderBindings(bobB, names))
	t.Logf("kernel — alice: head=%s conflicts=%d keep_both=%v versions=%d · "+
		"bob: head=%s conflicts=%d keep_both=%v versions=%d",
		aliceSt.Head, aliceSt.Conflicts, aliceSt.KeepBothPaths, versionCount(t, ctx, alice, prefix),
		bobSt.Head, bobSt.Conflicts, bobSt.KeepBothPaths, versionCount(t, ctx, bob, prefix))

	// The one thing that is a defect under any convention reading: a
	// second file, holding bytes that never diverged.
	for _, side := range []struct {
		who string
		b   map[string]string
	}{{"alice", aliceB}, {"bob", bobB}} {
		kept := keptCopies(side.b, rel)
		for p, h := range kept {
			if h == contentBefore.String() {
				t.Errorf("⛔ %s now holds TWO files naming ONE content hash: %s and %s both → %s. "+
					"Nobody edited this file; one device declared a different `modified_at`. "+
					"A content-addressed sync that duplicates a file whose content never "+
					"changed is addressing the wrong thing (A-D6-6)", side.who, rel, p, h)
			}
		}
		if len(kept) > 0 {
			t.Logf("⚠ %s holds %d kept cop(ies) of %s: %s",
				side.who, len(kept), rel, renderBindings(kept, names))
		}
	}
	if aliceSt.Head != bobSt.Head {
		t.Errorf("⛔ two heads after one round and NO content change: alice %s, bob %s. "+
			"⭐ This is the measurement `A-D6-5` needs: the order field it rules on "+
			"(`modified_at`) is the very field the two devices disagree about, so ordering by "+
			"it cannot converge while any host stamps it locally. Today's hash order converges "+
			"here because it reads the heads, not the record",
			aliceSt.Head, bobSt.Head)
	}
}

// testTouchAgainstEdit is the stamped-mtime hazard in its strongest
// reachable form, and the one the first stamped arm did not produce.
//
// That arm had only one side change anything, so the other side
// fast-forwarded and nothing collided. The case that bites is the
// ordinary one: **one device edits the file, the other device merely
// touches it.** Both sides have then "changed the record at that path",
// which is the only question `keep-both` asks — so the touch is promoted
// to a side of a conflict, and the bytes it carries are the bytes from
// before the edit.
//
// Nothing here asserts a convention outcome. What it reports is whether
// a metadata-only act on one device can leave a **second file holding
// superseded content** on both, which is the operator's question with
// real consequences attached: the person did not make two files, and the
// one they did not make holds the version they already replaced.
func testTouchAgainstEdit(t *testing.T) {
	alice, bob, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Touch vs edit")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)
	const rel = "notes.txt"
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}
	setFolderRule(t, alice, folder.ID, keepBothRule())

	base := []byte("the version both devices started from\n")
	t1 := uint64(1_700_000_000_000)
	if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, base,
		workbench.FilesFileWriteOptions{ModifiedAtMillis: &t1}); err != nil {
		t.Fatalf("alice write base: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "base"); err != nil {
		t.Fatalf("alice commit base: %v", err)
	}
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob base pull: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
		t.Fatalf("bob enable versions: %v", err)
	}

	path, err := filesplane.NormalizedFilePath(folder.ID, rel)
	if err != nil {
		t.Fatalf("NormalizedFilePath: %v", err)
	}

	// Alice does the real work: she edits the file.
	edited := []byte("alice's edit — the version the person wants to keep\n")
	t2 := t1 + 60_000
	if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, edited,
		workbench.FilesFileWriteOptions{ModifiedAtMillis: &t2}); err != nil {
		t.Fatalf("alice edit: %v", err)
	}

	// Bob touches it. No edit, no new bytes — a restore, a copy, a sync
	// client re-stamping, `touch(1)`.
	arrived, ok := bob.Store().Get(path)
	if !ok {
		t.Fatalf("bob holds nothing at %s", path)
	}
	rec, err := filesplane.FileDataFromEntity(arrived)
	if err != nil {
		t.Fatalf("bob's record does not decode: %v", err)
	}
	t3 := t1 + 30_000
	touched := rec
	touched.ModifiedAt = &t3
	if _, err := bob.Store().Put(path, filesplane.FileType, touched); err != nil {
		t.Fatalf("bob touch: %v", err)
	}

	bobRes, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob pull: %v", err)
	}
	aliceRes, err := workbench.PullFilesFolder(ctx, alice, folder.ID, bob.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("alice pull: %v", err)
	}

	names := map[string]string{
		contentHashOf(t, alice, base):   "SUPERSEDED-BASE",
		contentHashOf(t, alice, edited): "alice's-edit",
	}
	aliceB := folderBindings(t, alice, folder.ID)
	bobB := folderBindings(t, bob, folder.ID)
	aliceSt := revisionStatus(t, ctx, alice, prefix)
	bobSt := revisionStatus(t, ctx, bob, prefix)

	t.Logf("⭐ one edit, one touch. bob's merge=%q conflicts=%v · alice's merge=%q conflicts=%v",
		bobRes.Merge.Status, bobRes.Merge.Conflicts, aliceRes.Merge.Status, aliceRes.Merge.Conflicts)
	t.Logf("⭐ alice holds %s", renderBindings(aliceB, names))
	t.Logf("⭐ bob   holds %s", renderBindings(bobB, names))
	t.Logf("kernel — alice: head=%s conflicts=%d keep_both=%v · bob: head=%s conflicts=%d keep_both=%v",
		aliceSt.Head, aliceSt.Conflicts, aliceSt.KeepBothPaths,
		bobSt.Head, bobSt.Conflicts, bobSt.KeepBothPaths)

	baseHash := contentHashOf(t, alice, base)
	for _, side := range []struct {
		who string
		b   map[string]string
	}{{"alice", aliceB}, {"bob", bobB}} {
		kept := keptCopies(side.b, rel)
		for p, h := range kept {
			if h == baseHash {
				t.Logf("⛔ %s: a file the person never created, holding content they already "+
					"replaced — %s → SUPERSEDED-BASE, beside %s. One device TOUCHED the file; "+
					"the other edited it. A metadata-only act was promoted to a side of a "+
					"content conflict", side.who, p, rel)
			}
		}
		if side.b[rel] == baseHash {
			t.Logf("⛔ %s: the SUPERSEDED bytes hold the file's own name, and alice's edit is "+
				"beside it — the touch won the path", side.who)
		}
	}
	if aliceSt.Head != bobSt.Head {
		t.Errorf("⛔ two heads after one round: alice %s, bob %s", aliceSt.Head, bobSt.Head)
	}
}

// testWhichSideKeepsThePath settles, by measurement, the claim that our
// favourable `FILES-KEEP-BOTH` result was luck.
//
// ⛔ **The premise this was built on is GONE, and the fixture now pins what
// replaced it.** Amendment 1 `A-D6-5` said: *"which change keeps the path is
// decided by hash order, once per collision… Both are one coin flip on the
// same inputs. The measured run is the favourable side of it."* The mechanism
// it named is `normalizeMergeSides` in `ext/revision/merge.go`, ordering the
// two heads lower-hash-first before `applyMergeStrategy` put *local* at the
// path. **`normalizeMergeSides` no longer exists in the kernel**: core-go
// `bbb34b6d` deleted the 3.21 merge path whole when `EXTENSION-REVISION` 4.0
// landed (arch `-19-h` A-19h-1 step 2), and 4.x is go's only build.
//
// Under the per-file merge there is no winner to flip. A `content` collision
// is an **open conflict**: one side is *shown* at the path, the other stays in
// the record's frontier, and §2.2 decides the display from **the smallest
// content hash in the floor format, compared as unsigned bytes** — *"It reads
// entities, never a version hash, so every peer shows one entity."* That is
// what is asserted below, per fixture, and head order is reported beside it
// precisely so a coincidental agreement cannot be read as the old rule.
//
// Arch's own new arm asks for *"the one-way road run twice, with the
// owner's head ordered first and then second… plant a reversed order in
// a test build."* **That is not needed, and planting one would measure
// the test build.** The order is a property of the bytes a person wrote,
// so varying the fixture varies the order: this runs the same one-way
// topology over several edit bodies, records which head sorted first and
// whose bytes kept the path, and asserts the correlation.
//
// ⭐ What makes it a falsifier rather than a demonstration: if the winner
// ever fails to be the lower-hash head's side, the kernel is not doing
// what Amendment 1 says it does, and `A-D6-5`'s premise is wrong. If both
// orders appear across the fixtures, then one fixture's convergence is
// evidence about that fixture and nothing else — which is arch's point,
// made against our own earlier claim.
func testWhichSideKeepsThePath(t *testing.T) {
	var seen []pathOutcome

	// Eight fixtures, differing only in the bytes each side wrote. Any
	// honest set works; what matters is that nothing here touches the
	// merge, the strategy or the order.
	for i := 1; i <= 8; i++ {
		fixture := fmt.Sprintf("fixture-%d", i)
		t.Run(fixture, func(t *testing.T) {
			o := oneWayRound(t, i)
			o.fixture = fixture
			seen = append(seen, o)

			// The falsifier, 4.2 §2.2: the entity the record names as
			// `shown` is the SMALLEST frontier entity by raw bytes, and
			// it is the one actually bound at the path. Not the head
			// order — *"It reads entities, never a version hash."*
			if !o.smallestEntityIsShown {
				t.Errorf("⛔ %s: the record's `shown` is not the smallest entity in its own "+
					"frontier (shown side = %s, smallest = %s). §2.2 binds *\"the smallest "+
					"content hash, in the floor format, compared as unsigned bytes\"*, which "+
					"is what makes every peer show the same side; a display that picks another "+
					"member is peer-dependent and is a kernel finding — route it with the "+
					"frontier", fixture, o.shown, o.smallestContent)
			}
			if !o.shownMatchesPath {
				t.Errorf("⛔ %s: the record says `shown` is the %s's and the path holds the "+
					"%s's. §2.2 keeps the shown entity bound at `p`, so the record and the "+
					"tree disagreeing means one of them is stale — which a reader of either "+
					"alone cannot detect", fixture, o.smallestContent, o.shown)
			}
			// No side is discarded, and nothing is bound beside.
			if !o.conflictOpen {
				t.Errorf("⛔ %s: no conflict record at .conflicts/%s, so the side the path does "+
					"not show is reachable from nothing", fixture, "notes.txt")
			}
			if !o.frontierNamesBoth {
				t.Errorf("⛔ %s: the conflict record does not name both edits in its frontier — "+
					"that is a person's change actually lost, not merely not shown", fixture)
			}
			if o.keptCopies != 0 {
				t.Errorf("⛔ %s: %d kept cop(ies) bound. The rule rides the CALL here and 4.2 "+
					"§5.1 binds copies only from a `.merge-rule` record in the state, so a copy "+
					"means W-21c-2 is reopened", fixture, o.keptCopies)
			}
		})
	}

	owner, reader := 0, 0
	for _, o := range seen {
		if o.shown == "owner" {
			owner++
		} else {
			reader++
		}
	}
	t.Logf("⭐ across %d fixtures: the OWNER's change was shown %d time(s), the READER's stale "+
		"edit %d time(s) — and nothing varied but the bytes a person typed",
		len(seen), owner, reader)
	headAgreed := 0
	for _, o := range seen {
		agreed := (o.ownerHeadFirst && o.shown == "owner") || (!o.ownerHeadFirst && o.shown == "reader")
		if agreed {
			headAgreed++
		}
		t.Logf("   %s: first-ordered head = %s, shown = %s, smallest content = %s, "+
			"kept copies = %d, record names both = %v",
			o.fixture, ownerOrReader(o.ownerHeadFirst), o.shown, o.smallestContent,
			o.keptCopies, o.frontierNamesBoth)
	}

	// ⭐ **`A-D6-5`'s question, answered — and the answer is that it no
	// longer has a subject.** Amendment 1 said which change keeps the path
	// is *"one coin flip"* on two version heads, naming
	// `normalizeMergeSides` in `ext/revision/merge.go`. **That function and
	// the whole 3.21 merge path it lived in were deleted when 4.0 landed**
	// (core-go `bbb34b6d`, *"the 3.21 merge path is gone"*; go's only build
	// is 4.x). Under the per-file merge no side wins at all: the display is
	// a function of CONTENT, so every peer shows the same side, and the
	// side not shown stays in the frontier rather than being discarded. So
	// there is nothing to be lucky about — which is a stronger answer to
	// arch's correction than conceding it, and it is measured here rather
	// than read.
	t.Logf("⭐ head order agreed with the shown side in %d of %d fixtures. It is reported and "+
		"NOT asserted: §2.2 decides the display from content, so any agreement here is "+
		"coincidence. A run where it agrees 8/8 is not evidence that head order decides.",
		headAgreed, len(seen))
	if owner == 0 || reader == 0 {
		t.Logf("⚠ only one side was ever shown in this set. The per-fixture assertion is the " +
			"finding; a set showing both sides is stronger evidence and is fixture-dependent, " +
			"not behaviour-dependent")
	}
}

// testLosingOrderChurns measured the cost side of the coin flip, and **the
// churn it was built to catch cannot happen on this road.**
//
// Amendment 1 predicted it: *"If the order is the other way, the reader's
// stale edit holds the path, the next owner version collides with it again,
// and each owner version arrives as a new kept copy. That is the churn the
// host's objection predicted."* Our own `one way` arm never saw it, and the
// claim it reported (*"ONE stable kept-copy name, no accumulation"*) was true
// of that fixture and was offered as a property of the road — which was the
// error, and arch was right to call it.
//
// ⭐ **Under 4.2 the answer is better than either side argued, and it is
// structural.** The kept-copy name the prediction turns on
// (`{path}.keep-both-{hex8}`, from the losing side's content hash) is bound
// only by a sync merge reading a `keep-both` **`.merge-rule` record**; this
// folder's rule rides the CALL, where §5.1 says a `keep-both` decides nothing
// at a full-field collision. **So no copies are bound, and nothing can
// accumulate.** Each round leaves one open conflict whose frontier names both
// sides — the reader's edit is reachable on every round, at no path.
//
// What is asserted: the reader's change is reachable every round, and the
// kept-copy count is **zero** every round. The second is asserted rather than
// reported because a copy appearing here would mean the kernel binds one from
// a per-call value, which is `W-21c-2` reopened and routed before this test
// changes again.
func testLosingOrderChurns(t *testing.T) {
	for seed := 1; seed <= 4; seed++ {
		t.Run(fmt.Sprintf("fixture-%d", seed), func(t *testing.T) {
			alice, bob, ctx := twoWritingPeers(t)

			folder, err := workbench.CreateFilesFolder(alice.Store(),
				fmt.Sprintf("Churn %d", seed))
			if err != nil {
				t.Fatalf("CreateFilesFolder: %v", err)
			}
			prefix := filesplane.ContentPrefix(folder.ID)
			const rel = "notes.txt"
			if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
				t.Fatalf("alice enable versions: %v", err)
			}
			setFolderRule(t, alice, folder.ID, keepBothRule())

			ownerV1 := []byte(fmt.Sprintf("owner v1, churn fixture %d\n", seed))
			if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, ownerV1,
				workbench.FilesFileWriteOptions{}); err != nil {
				t.Fatalf("alice v1: %v", err)
			}
			if _, err := alice.Revision().Commit(ctx, prefix, "v1"); err != nil {
				t.Fatalf("alice commit v1: %v", err)
			}
			if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
				workbench.FilesFolderPullOptions{}); err != nil {
				t.Fatalf("bob base pull: %v", err)
			}
			if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
				t.Fatalf("bob enable versions: %v", err)
			}

			readerEdit := []byte(fmt.Sprintf("the reader's own edit, churn fixture %d\n", seed))
			if _, err := workbench.WriteFilesFile(bob, folder.ID, rel, readerEdit,
				workbench.FilesFileWriteOptions{}); err != nil {
				t.Fatalf("bob edit: %v", err)
			}
			names := map[string]string{
				contentHashOf(t, bob, ownerV1):    "owner-v1",
				contentHashOf(t, bob, readerEdit): "READER'S-EDIT",
			}
			readerEditHash := contentHashOf(t, bob, readerEdit)

			for round := 1; round <= 3; round++ {
				body := []byte(fmt.Sprintf("owner v%d, churn fixture %d\n", round+1, seed))
				if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, body,
					workbench.FilesFileWriteOptions{}); err != nil {
					t.Fatalf("alice round %d: %v", round, err)
				}
				latest := contentHashOf(t, bob, body)
				names[latest] = fmt.Sprintf("owner-v%d", round+1)

				ownerHead := headHash(t, ctx, alice, prefix)
				readerHead := headHash(t, ctx, bob, prefix)
				ownerFirst := bytes.Compare(ownerHead.Bytes(), readerHead.Bytes()) < 0

				res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
					workbench.FilesFolderPullOptions{})
				if err != nil {
					t.Fatalf("round %d: bob pull: %v", round, err)
				}
				b := folderBindings(t, bob, folder.ID)
				kept := keptCopies(b, rel)

				holder := "neither"
				switch b[rel] {
				case latest:
					holder = "owner's latest"
				case readerEditHash:
					holder = "READER'S STALE EDIT"
				}
				t.Logf("round %d: merge=%q, first-ordered head = %s, path holds %s, "+
					"kept copies = %d · %s", round, res.Merge.Status,
					ownerOrReader(ownerFirst), holder, len(kept), renderBindings(b, names))

				// The invariant that must hold under every ordering: the
				// reader's own edit is still REACHABLE.
				//
				// ⚠ Reachable, not bound. Under the per-file merge the
				// unshown side lives in the record's frontier (§2.2) and
				// is bound at no path, so a bindings-only search reports
				// it lost on every round while nothing is lost at all.
				// Both places are checked and which one holds it is
				// reported.
				bound := false
				for _, h := range b {
					if h == readerEditHash {
						bound = true
					}
				}
				inRecord := false
				if fc, ok := openConflictAt(t, bob, folder.ID, rel); ok {
					for _, h := range frontierContentHashes(t, bob, fc) {
						if h == readerEditHash {
							inRecord = true
						}
					}
				}
				if !bound && !inRecord {
					t.Errorf("⛔ round %d: the reader's own edit is in NEITHER the bindings "+
						"under %s NOR the frontier of the record at .conflicts/%s. Those are "+
						"the only two places 4.2 puts it, so this is the reader's change "+
						"actually lost. Bindings: %s",
						round, prefix, rel, renderBindings(b, names))
				} else {
					t.Logf("round %d: the reader's edit is reachable (bound=%v in-record=%v)",
						round, bound, inRecord)
				}
				// ⭐ The churn Amendment 1 predicted does not happen on
				// this road, and the reason is structural rather than
				// lucky: no copies are bound at all, so there is nothing
				// to accumulate. Asserted, because a copy appearing here
				// would mean a per-call value bound one (W-21c-2).
				if len(kept) != 0 {
					t.Errorf("⛔ round %d: %d kept cop(ies) of one file, and this road binds "+
						"none — 4.2 §5.1 binds copies only from a `.merge-rule` record in the "+
						"state, and this folder's rule rides the call", round, len(kept))
				}
			}
		})
	}
}

func ownerOrReader(ownerFirst bool) string {
	if ownerFirst {
		return "owner"
	}
	return "reader"
}

// oneWayRound drives the one-way topology once: alice owns and publishes,
// bob reads and edits and never publishes back, then bob pulls exactly
// once. It reports which side's head sorted first and whose bytes hold
// the path afterwards.
//
// One round only, deliberately. Round 1 is the only round that collides
// on this road (rounds 2+ change a path the reader left alone, which is
// why the existing `one way` arm converged), so a multi-round run would
// mix the flip with its consequences.
func oneWayRound(t *testing.T, seed int) (out pathOutcome) {
	t.Helper()
	alice, bob, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), fmt.Sprintf("One way %d", seed))
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)
	const rel = "notes.txt"
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}
	setFolderRule(t, alice, folder.ID, keepBothRule())

	ownerV1 := []byte(fmt.Sprintf("the owner's first version, fixture %d\n", seed))
	if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, ownerV1,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice v1: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "v1"); err != nil {
		t.Fatalf("alice commit v1: %v", err)
	}
	if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob base pull: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
		t.Fatalf("bob enable versions: %v", err)
	}

	// Each side writes once while out of touch. The bytes differ per
	// fixture and nothing else does.
	readerEdit := []byte(fmt.Sprintf("the reader's own edit %d, which the owner never sees\n", seed))
	ownerV2 := []byte(fmt.Sprintf("the owner's second version %d\n", seed*7))
	if _, err := workbench.WriteFilesFile(bob, folder.ID, rel, readerEdit,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob edit: %v", err)
	}
	if _, err := workbench.WriteFilesFile(alice, folder.ID, rel, ownerV2,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice v2: %v", err)
	}

	// The two heads about to be merged, read BEFORE the pull — after it,
	// bob's head is the merge and the order is unrecoverable.
	ownerHead := headHash(t, ctx, alice, prefix)
	readerHead := headHash(t, ctx, bob, prefix)
	out.ownerHeadFirst = bytes.Compare(ownerHead.Bytes(), readerHead.Bytes()) < 0

	res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob pull: %v", err)
	}
	if !res.Agreed || res.Applied != keepBothRule().Effective() {
		t.Fatalf("bob's pull ran under %+v (agreed=%v), not the folder's rule",
			res.Applied, res.Agreed)
	}
	// A full-field collision under 4.2 is an OPEN CONFLICT, not a decided
	// merge: §5.1's `three-way` row leaves `content` open, and the per-call
	// `keep-both` this folder's rule puts on the call decides nothing there
	// (arch `-21-g` §1, go `-21-e` §3.2). A `merged` here would mean the
	// collision did not happen and the fixture measures nothing.
	if res.Merge.Status != "merged_with_conflicts" {
		t.Fatalf("bob's pull reported %q, want merged_with_conflicts — two edits of %s from a "+
			"common base collide on `content`, which the field merge cannot resolve, so the "+
			"fixture has not built the collision it measures", res.Merge.Status, rel)
	}
	out.status = res.Merge.Status

	b := folderBindings(t, bob, folder.ID)
	atPath, ok := b[rel]
	if !ok {
		t.Fatalf("bob holds nothing at %s after the merge: %v — §2.2 keeps an entity bound at "+
			"`p` whatever it leaves open", rel, b)
	}
	ownerHash, readerHash := contentHashOf(t, bob, ownerV2), contentHashOf(t, bob, readerEdit)
	switch atPath {
	case ownerHash:
		out.shown = "owner"
	case readerHash:
		out.shown = "reader"
	default:
		t.Fatalf("the path holds %s, which is neither side's change", atPath)
	}
	out.keptCopies = len(keptCopies(b, rel))

	// §2.2's display rule, which is the thing this fixture exists to pin:
	// *"otherwise the smallest content hash, in the floor format, compared
	// as unsigned bytes. It reads entities, never a version hash, so every
	// peer shows one entity."*
	//
	// ⛔ **"Content hash" here is the ENTITY's, not the `content` field's.**
	// A file record's `content` names its blob; the display compares the
	// records themselves. Reading it the other way makes a test that
	// disagrees with the kernel on 6 of 8 fixtures and blames the kernel —
	// which is what the first draft of this assertion did. Both are hashes
	// of a thing called content and only one of them is §2.2's.
	//
	// So the comparison is made over the record's own frontier, where the
	// entity hashes are what the members carry, and `shown` is checked
	// against the smallest of them by raw bytes.
	fc, found := openConflictAt(t, bob, folder.ID, rel)
	if found {
		out.conflictOpen = true
		seen := map[string]bool{}
		for _, h := range frontierContentHashes(t, bob, fc) {
			seen[h] = true
		}
		out.frontierNamesBoth = seen[ownerHash] && seen[readerHash]

		var smallest hash.Hash
		for _, m := range fc.Frontier {
			if m.Entity.IsZero() {
				continue
			}
			if smallest.IsZero() || bytes.Compare(m.Entity.Bytes(), smallest.Bytes()) < 0 {
				smallest = m.Entity
			}
		}
		out.smallestEntityIsShown = !smallest.IsZero() && smallest == fc.Shown
		out.shownMatchesPath = sideOfEntity(t, bob, fc.Shown, ownerHash, readerHash) == out.shown
		out.smallestContent = sideOfEntity(t, bob, smallest, ownerHash, readerHash)
	}

	t.Logf("heads: owner=%s reader=%s → first-ordered = %s · shown at the path = %s · "+
		"smallest content hash = %s · kept copies = %d · record open = %v naming both = %v",
		shortHash(ownerHead), shortHash(readerHead), ownerOrReader(out.ownerHeadFirst),
		out.shown, out.smallestContent, out.keptCopies, out.conflictOpen, out.frontierNamesBoth)
	return out
}

func shortHash(h hash.Hash) string {
	s := h.String()
	if len(s) > 22 {
		return s[:22] + "…"
	}
	return s
}
