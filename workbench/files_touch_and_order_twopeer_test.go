package workbench_test

import (
	"bytes"
	"fmt"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// pathOutcome is one run of the one-way topology: which head sorted
// first, and whose bytes kept the path afterwards.
type pathOutcome struct {
	fixture        string
	ownerHeadFirst bool
	winner         string
	keptCopies     int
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
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, body,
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
	w, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, body,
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
	mw, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, body,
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
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, body,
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
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, base,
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
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, edited,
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
// Amendment 1 `A-D6-5` says: *"which change keeps the path is decided by
// hash order, once per collision… Both are one coin flip on the same
// inputs. The measured run is the favourable side of it."* The mechanism
// they name is `normalizeMergeSides` in `ext/revision/merge.go`, which
// orders the two heads lower-hash-first before `applyMergeStrategy` puts
// *local* at the path — and it runs whenever the merge order is
// `deterministic`, which is the default with no config.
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

			// The falsifier: the side whose version head sorts first by
			// raw bytes is the side that keeps the path.
			wantWinner := "reader"
			if o.ownerHeadFirst {
				wantWinner = "owner"
			}
			if o.winner != wantWinner {
				t.Errorf("⛔ %s: the head that sorted FIRST was the %s's, and the path went to "+
					"the %s's bytes. `normalizeMergeSides` orders the heads lower-hash-first and "+
					"`keep-both` binds *local* at the path, so either the kernel changed or "+
					"A-D6-5's premise about why our run converged is wrong",
					fixture, ownerOrReader(o.ownerHeadFirst), o.winner)
			}
		})
	}

	owner, reader := 0, 0
	for _, o := range seen {
		if o.winner == "owner" {
			owner++
		} else {
			reader++
		}
	}
	t.Logf("⭐ across %d fixtures: the OWNER's change kept the path %d time(s), the READER's "+
		"stale edit kept it %d time(s) — and nothing varied but the bytes a person typed",
		len(seen), owner, reader)
	for _, o := range seen {
		t.Logf("   %s: first-ordered head = %s, path = %s's bytes, kept copies = %d",
			o.fixture, ownerOrReader(o.ownerHeadFirst), o.winner, o.keptCopies)
	}

	if owner == 0 || reader == 0 {
		t.Logf("⚠ only one outcome appeared in this set, so this run does not exhibit the flip " +
			"itself. The correlation asserted per fixture is the finding; a set that shows both " +
			"sides winning is stronger evidence and is fixture-dependent, not behaviour-dependent")
	} else {
		t.Logf("⛔ BOTH OUTCOMES APPEAR. `keep-both`'s path winner is decided by the hash order " +
			"of two version heads, which no person chose and neither device controls. Our " +
			"`A-D6-3` convergence result holds for the bytes it ran on and generalizes to " +
			"nothing — arch's correction is confirmed at this host, by measurement")
	}
}

// testLosingOrderChurns measures the cost side of the coin flip.
//
// Amendment 1 predicts it: *"If the order is the other way, the reader's
// stale edit holds the path, the next owner version collides with it
// again, and each owner version arrives as a new kept copy. That is the
// churn the host's objection predicted."* Our own `one way` arm never saw
// it, because its fixture landed on the favourable side — so the claim it
// reported (*"ONE stable kept-copy name, no accumulation"*) was true of
// that fixture and was offered as a property of the road.
//
// This runs the same topology over several fixtures for three rounds each
// and reports, per round, who holds the path and how many kept copies
// exist. The kernel's kept-copy name is `{path}.keep-both-{hex8}` taken
// from the **losing side's** content hash (`ext/revision/strategy.go`),
// so a fixture where the owner keeps losing produces a stable name, and
// one where the reader keeps the path produces a new name per owner
// version. Both are reported from the same code path.
//
// ⚠ **Reported, not asserted.** The accumulation is the landed kernel's
// behaviour under a rule arch is already replacing (`H-8`), and a gate
// that goes red for that would be red for someone else's reasons. The one
// thing asserted is the invariant that holds under every ordering: **no
// change a person made is ever gone.**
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
			if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, ownerV1,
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
			if _, err := workbench.WriteFilesFile(bob.Store(), folder.ID, rel, readerEdit,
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
				if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, body,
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
				// reader's own edit is still somewhere.
				found := false
				for _, h := range b {
					if h == readerEditHash {
						found = true
					}
				}
				if !found {
					t.Errorf("⛔ round %d: the reader's own edit is gone from %s entirely. "+
						"Under `keep-both` no side's change is discarded, whichever way the "+
						"order fell. Bindings: %s", round, prefix, renderBindings(b, names))
				}
				if len(kept) > 1 {
					t.Logf("⛔ round %d: %d kept copies of ONE file. The person made two "+
						"changes in total. This is the accumulation Amendment 1 predicts for "+
						"the unfavourable order, measured", round, len(kept))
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
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, ownerV1,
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
	if _, err := workbench.WriteFilesFile(bob.Store(), folder.ID, rel, readerEdit,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob edit: %v", err)
	}
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, ownerV2,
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
	if res.Merge.Status != "merged" {
		t.Fatalf("bob's pull reported %q, so this fixture did not collide and measures nothing "+
			"about the order", res.Merge.Status)
	}

	b := folderBindings(t, bob, folder.ID)
	atPath, ok := b[rel]
	if !ok {
		t.Fatalf("bob holds nothing at %s after the merge: %v", rel, b)
	}
	switch atPath {
	case contentHashOf(t, bob, ownerV2):
		out.winner = "owner"
	case contentHashOf(t, bob, readerEdit):
		out.winner = "reader"
	default:
		t.Fatalf("the path holds %s, which is neither side's change", atPath)
	}
	out.keptCopies = len(keptCopies(b, rel))

	t.Logf("heads: owner=%s reader=%s → first-ordered = %s; path = %s's bytes; kept copies = %d",
		shortHash(ownerHead), shortHash(readerHead), ownerOrReader(out.ownerHeadFirst),
		out.winner, out.keptCopies)
	return out
}

func shortHash(h hash.Hash) string {
	s := h.String()
	if len(s) > 22 {
		return s[:22] + "…"
	}
	return s
}
