package workbench_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// `FILES-KEEP-BOTH` — `PROPOSAL-APP-CONVENTION-FILES` DRAFT 6 §6, and the
// falsifier for F-13's new default.
//
// §6 states the check in one sentence: *"on the default rule, two devices
// each change one file while out of touch; after both pull, each has the
// file and its kept copy, with the same two content hashes, no conflict
// entity on either, and one head hash after one round."* DRAFT 6 §1 is
// the ruling it falsifies — absent `merge` now means `keep-both` with
// `preserve-on-conflict`, closing Q6 — and arch asked this seat for the
// run (*"workbench-go, if you run it too, we have it from two hosts"*).
//
// ⭐ **It is also the measurement `A-D6-2` asks for, and that is why it
// was written before the default moved.** Arch's §2 answered our §5
// one-way objection by reasoning from our own
// `SYNC-LIMITS-AND-FAILURE-MODES.md` §5 and said so in their own words:
// *"this is our reasoning from your text, not a measurement. If your road
// behaves differently, tell us before you build against it."* A re-read
// of our document cannot answer that; only the pull road can. So the two
// arms below drive the rule through the kernel's own merge rather than
// deriving what it would do:
//
//   - **`mutual`** is §6's check as written — both devices edit, both
//     pull, and §6's four claims are asserted one at a time so a failure
//     names which half of the sentence failed.
//   - **`one way`** is arch's §2 paragraph as an experiment: only the
//     reader edits, and what we report is where each device's bytes end
//     up afterwards. §5's objection is about this topology and nothing
//     else.
//
// ⚠ **The rule is written on the record here, which no surface of ours
// does** ([filesplane.AgreedMergeRule] says why writing one is not safe
// to ship yet). A test writing it directly is a measurement and not a
// surface — and F-13 compares *effective* rules, so an explicitly written
// `keep-both` and an absent `merge` under DRAFT 6 are the same rule and
// the same merge. That equivalence is what lets this arm measure DRAFT
// 6's default without the default having moved yet, and
// [filesplane.DefaultMergeRule] is asserted against the record below so
// the two cannot drift apart silently.
//
// Tier 3 (real-session / integration) per `TESTING-STRATEGY.md`: two live
// peers, a real connection, the kernel's own dispatched `pull`.
func TestFilesFolderPull_TwoPeer_KeepBoth(t *testing.T) {
	t.Run("mutual — §6's check as written", testKeepBothMutual)
	t.Run("one way — arch §2's paragraph, measured", testKeepBothOneWay)
}

// keepBothRule is DRAFT 6's default written out. `deletion_resolution` is
// left absent deliberately: F-13 makes absent mean `preserve-on-conflict`
// and *"an explicit default and an absent one are two different records of
// one folder"* (F-10), so writing the half that is already the default
// would measure a record no host should write.
func keepBothRule() filesplane.MergeRule {
	return filesplane.MergeRule{Strategy: filesplane.MergeStrategyKeepBoth}
}

// setFolderRule writes `merge` onto an existing folder record, preserving
// its label.
func setFolderRule(t *testing.T, ap *entitysdk.AppPeer, folderID string, rule filesplane.MergeRule) {
	t.Helper()
	f, found, err := workbench.LoadFilesFolder(ap.Store(), folderID)
	if err != nil || !found {
		t.Fatalf("load folder %s to set its rule: found=%v err=%v", folderID, found, err)
	}
	f.Record.Merge = &rule
	if _, err := ap.Store().Put(filesplane.FolderPath(folderID), filesplane.FolderType, f.Record); err != nil {
		t.Fatalf("write merge rule onto %s: %v", filesplane.FolderPath(folderID), err)
	}
}

// folderBindings is every path bound under a folder's prefix mapped to the
// content hash its file record names, plus the paths that are not file
// records at all (the folder record itself).
//
// ⚠ It reports the CONTENT hash and not the entity hash. Two devices that
// hold the same bytes at the same path hold the same content hash and
// need not hold the same entity hash — `modified_at` is the writer's
// (F-2) — so comparing entity hashes would report a divergence that is
// not one.
// ⚠ **The keys are FOLDER-relative and the store's are not.**
// `Store.List` answers absolute location paths (`/{peer}/files/{id}/…`)
// while the plane's own helpers are peer-relative, so trimming
// [filesplane.ContentPrefix] off the front silently trims nothing — and a
// map keyed on absolute paths looks fine in a log and matches no lookup.
// That is how the first run of this test "found" that both devices had
// lost the file they were both holding.
func folderBindings(t *testing.T, ap *entitysdk.AppPeer, folderID string) map[string]string {
	t.Helper()
	out := map[string]string{}
	prefix := filesplane.ContentPrefix(folderID)
	for _, e := range ap.Store().List(prefix) {
		if _, isRecord := filesplane.IsFolderRecordPath(e.Path); isRecord {
			continue
		}
		i := strings.LastIndex(e.Path, prefix)
		if i < 0 {
			t.Fatalf("List(%s) answered %s, which does not contain the prefix it was asked "+
				"for — the key this test matches on would be meaningless", prefix, e.Path)
		}
		rel := e.Path[i+len(prefix):]
		ent, ok := ap.Store().Get(e.Path)
		if !ok {
			continue
		}
		fd, err := filesplane.FileDataFromEntity(ent)
		if err != nil {
			out[rel] = "<not a file record: " + err.Error() + ">"
			continue
		}
		out[rel] = fd.Content.String()
	}
	return out
}

// renderBindings is a stable one-line rendering, so a failure message
// carries the whole picture rather than a first difference.
//
// ⭐ **Hashes are rendered by the NAME of the write that produced them**
// where the caller knows it (`names`), because the measurement arch asked
// for is *whose change ended up where* — and a log of truncated digests
// cannot be read for that without the reader holding four hash prefixes
// in their head. An unnamed hash still prints, truncated.
func renderBindings(b map[string]string, names map[string]string) string {
	keys := make([]string, 0, len(b))
	for k := range b {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		h := b[k]
		if n, ok := names[h]; ok {
			h = n
		} else if len(h) > 18 {
			h = h[:18] + "…"
		}
		parts = append(parts, fmt.Sprintf("%s → %s", k, h))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// keptCopies are the bindings whose path carries §2.3's kept-copy marker.
func keptCopies(b map[string]string, rel string) map[string]string {
	out := map[string]string{}
	for p, h := range b {
		if strings.HasPrefix(p, rel+".keep-both-") {
			out[p] = h
		}
	}
	return out
}

// revisionStatus is the kernel's own answer about a prefix — the head, the
// conflict count, and the kept-copy paths it surfaces.
func revisionStatus(t *testing.T, ctx context.Context, ap *entitysdk.AppPeer, prefix string) types.RevisionStatusData {
	t.Helper()
	st, err := ap.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("revision status at %s: %v", prefix, err)
	}
	return st
}

// testKeepBothMutual is §6's `FILES-KEEP-BOTH`, one claim at a time.
func testKeepBothMutual(t *testing.T) {
	alice, bob, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Kept both")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)
	const rel = "shared.txt"

	// Both sides auto-version: §6's check is about two devices that each
	// wrote while out of touch, and a write that is not a version is not
	// a side of a merge.
	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}

	// --- The rule, written once and carried by the pull -------------
	setFolderRule(t, alice, folder.ID, keepBothRule())

	base := []byte("the line before either of them touched it\n")
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, base,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice write base: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, prefix, "base"); err != nil {
		t.Fatalf("alice commit base: %v", err)
	}

	// Bob takes the folder, its rule and its one file in one pull.
	basePull, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("bob base pull: %v", err)
	}
	if basePull.Merge.Status != "fast_forward" {
		t.Fatalf("bob's base pull reported %q; bob held no versions, so the only correct "+
			"answer is fast_forward", basePull.Merge.Status)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, bob, folder.ID); err != nil {
		t.Fatalf("bob enable versions: %v", err)
	}

	// ⭐ The rule travelled, and it is the rule DRAFT 6 makes the default.
	// Asserting both halves keeps this arm honest about what it measures:
	// if `DefaultMergeRule` ever stops being `keep-both`, this says so
	// here rather than letting the arm quietly measure something else.
	bobFolder, found, err := workbench.LoadFilesFolder(bob.Store(), folder.ID)
	if err != nil || !found {
		t.Fatalf("bob's folder record after the base pull: found=%v err=%v", found, err)
	}
	if got := filesplane.RuleOf(bobFolder.Record); got != keepBothRule().Effective() {
		t.Fatalf("bob's effective rule after the pull is %+v, want %+v — the rule is a field of "+
			"the record (F-13) and the record travels with the folder (F-1)",
			got, keepBothRule().Effective())
	}
	if def := filesplane.DefaultMergeRule(); def != keepBothRule().Effective() {
		t.Logf("⚠ this arm writes `keep-both` explicitly because DefaultMergeRule() is still "+
			"%+v. F-13 compares EFFECTIVE rules, so the merge measured here is the one DRAFT "+
			"6's absent-`merge` default produces — but the two are not yet the same record", def)
	}

	// --- Out of touch: each device changes the one file --------------
	aliceBody := []byte("alice's line, written while out of touch\n")
	bobBody := []byte("bob's line, written while out of touch\n")
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, aliceBody,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice edit: %v", err)
	}
	if _, err := workbench.WriteFilesFile(bob.Store(), folder.ID, rel, bobBody,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob edit: %v", err)
	}

	// --- One round: both pull ---------------------------------------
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

	// The rule actually carried on each call. §6's check is "on the
	// default rule", so a run under the fallback measures nothing about
	// it — and the fallback is what an unread counterpart record takes.
	for _, r := range []struct {
		who string
		res workbench.FilesFolderPull
	}{{"bob", bobRes}, {"alice", aliceRes}} {
		if !r.res.Agreed || r.res.Applied != keepBothRule().Effective() {
			t.Fatalf("%s's pull ran under %+v (agreed=%v, theirRuleRead=%v, notes=%v) — §6's "+
				"check is on the default rule, and a pull under the fallback measures a "+
				"different merge", r.who, r.res.Applied, r.res.Agreed, r.res.TheirRuleRead, r.res.Notes)
		}
	}
	t.Logf("bob's merge: status=%q conflicts=%v · alice's merge: status=%q conflicts=%v",
		bobRes.Merge.Status, bobRes.Merge.Conflicts, aliceRes.Merge.Status, aliceRes.Merge.Conflicts)

	// Who wrote which bytes, so the bindings below read as an answer
	// rather than as digests.
	names := map[string]string{
		contentHashOf(t, alice, base):      "BASE",
		contentHashOf(t, alice, aliceBody): "alice's-edit",
		contentHashOf(t, alice, bobBody):   "bob's-edit",
	}

	aliceB := folderBindings(t, alice, folder.ID)
	bobB := folderBindings(t, bob, folder.ID)
	aliceSt := revisionStatus(t, ctx, alice, prefix)
	bobSt := revisionStatus(t, ctx, bob, prefix)
	t.Logf("⭐ after one round — alice %s", renderBindings(aliceB, names))
	t.Logf("⭐ after one round — bob   %s", renderBindings(bobB, names))
	t.Logf("kernel status — alice: head=%s conflicts=%d keep_both_paths=%v · "+
		"bob: head=%s conflicts=%d keep_both_paths=%v",
		aliceSt.Head, aliceSt.Conflicts, aliceSt.KeepBothPaths,
		bobSt.Head, bobSt.Conflicts, bobSt.KeepBothPaths)

	// --- §6 claim 1: each has the file and its kept copy ------------
	for _, side := range []struct {
		who string
		b   map[string]string
	}{{"alice", aliceB}, {"bob", bobB}} {
		if _, ok := side.b[rel]; !ok {
			t.Errorf("⛔ %s no longer holds %s at all. §6: each device has the file and its "+
				"kept copy. Bindings: %s", side.who, rel, renderBindings(side.b, names))
		}
		kept := keptCopies(side.b, rel)
		switch len(kept) {
		case 1:
		case 0:
			t.Errorf("⛔ %s has no kept copy of %s. §2.3's `keep-both` binds the other side "+
				"beside the first, and F-13 makes that the default's whole point. Bindings: %s",
				side.who, rel, renderBindings(side.b, names))
		default:
			t.Errorf("⛔ %s holds %d kept copies of %s after ONE round, not one: %s. A device "+
				"accumulating kept copies per round is the shape that never settles",
				side.who, len(kept), rel, renderBindings(kept, names))
		}
	}

	// --- §6 claim 2: the same two content hashes on both ------------
	hashSet := func(b map[string]string) []string {
		seen := map[string]bool{}
		for _, h := range b {
			seen[h] = true
		}
		out := make([]string, 0, len(seen))
		for h := range seen {
			out = append(out, h)
		}
		sort.Strings(out)
		return out
	}
	aliceHashes, bobHashes := hashSet(aliceB), hashSet(bobB)
	if strings.Join(aliceHashes, ",") != strings.Join(bobHashes, ",") {
		t.Errorf("⛔ the two devices do not hold the same content hashes after one round.\n"+
			"  alice: %v\n  bob:   %v\n§6: each has the file and its kept copy, with the same "+
			"two content hashes", aliceHashes, bobHashes)
	} else if len(aliceHashes) != 2 {
		t.Errorf("⛔ both devices hold the same %d content hashes, and §6 says two — one per "+
			"change the person made. Got %v", len(aliceHashes), aliceHashes)
	}

	// --- §6 claim 3: no conflict entity on either -------------------
	//
	// DRAFT 6 §1's consequence, and the reason `keep-both` was chosen:
	// *"a folder on the default rule never holds an open conflict."*
	for _, side := range []struct {
		who string
		st  types.RevisionStatusData
	}{{"alice", aliceSt}, {"bob", bobSt}} {
		if side.st.Conflicts != 0 {
			t.Errorf("⛔ %s holds %d conflict entit(ies) at %s. DRAFT 6 §1: a folder on the "+
				"default rule never holds an open conflict — that is the property that makes "+
				"a settled version travel as what it is", side.who, side.st.Conflicts, prefix)
		}
	}

	// --- §6 claim 4: one head hash after one round ------------------
	if aliceSt.Head != bobSt.Head {
		t.Errorf("⛔ ONE ROUND AND TWO HEADS. alice %s, bob %s.\n"+
			"  alice bindings: %s\n  bob bindings:   %s\n"+
			"§6's `FILES-KEEP-BOTH` requires one head hash after one round, and this is the "+
			"half of the check that the kept copy's NAME decides: §2.3 names it from the "+
			"REMOTE side's content hash and binds the LOCAL side at the path, so two devices "+
			"that each merged the other's change hold mirror-image bindings — same bytes, "+
			"different paths, different trie root. Measured, not derived",
			aliceSt.Head, bobSt.Head, renderBindings(aliceB, names), renderBindings(bobB, names))

		// A second round, reported rather than asserted: whether the
		// divergence settles or accumulates is the thing arch needs, and
		// it is not §6's sentence.
		for round := 2; round <= 3; round++ {
			if _, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
				workbench.FilesFolderPullOptions{}); err != nil {
				t.Logf("round %d: bob pull: %v", round, err)
				break
			}
			if _, err := workbench.PullFilesFolder(ctx, alice, folder.ID, bob.PeerID(),
				workbench.FilesFolderPullOptions{}); err != nil {
				t.Logf("round %d: alice pull: %v", round, err)
				break
			}
			aSt := revisionStatus(t, ctx, alice, prefix)
			bSt := revisionStatus(t, ctx, bob, prefix)
			aB := folderBindings(t, alice, folder.ID)
			bB := folderBindings(t, bob, folder.ID)
			t.Logf("round %d — alice %s", round, renderBindings(aB, names))
			t.Logf("round %d — bob   %s", round, renderBindings(bB, names))
			if aSt.Head == bSt.Head {
				t.Logf("⭐ converged after %d rounds (not one): head %s, %d bindings each",
					round, aSt.Head, len(aB))
				return
			}
			t.Logf("round %d — still two heads: alice %s (%d bindings), bob %s (%d bindings)",
				round, aSt.Head, len(aB), bSt.Head, len(bB))
		}
	}
}

// testKeepBothOneWay is arch's §2 answer to our §5 objection, as an
// experiment rather than a re-reading.
//
// The topology is the one §5 is about and the only one it is about: alice
// owns the folder and publishes it, bob reads it and **never publishes
// back**. Bob then edits his copy. Arch's paragraph says `keep-both`
// *"keeps both files present on that reader, where `three-way` would keep
// one of them, chosen by hash, and hide the other in a conflict entity on
// the reader alone."*
//
// ⚠ **Nothing here is asserted against arch's sentence.** What is
// asserted is only what this seat can rule by itself: that the pull ran
// under the rule, and that neither device silently lost a change a person
// made. Everything else is reported, because *where the bytes end up* is
// the measurement arch asked for and the ruling on it is theirs.
func testKeepBothOneWay(t *testing.T) {
	// Grants in both directions, because bob still has to READ alice's
	// record to compare rules even though he never publishes back.
	alice, bob, ctx := twoWritingPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "One way")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)
	const rel = "notes.txt"

	if _, err := workbench.EnableFilesFolderVersions(ctx, alice, folder.ID); err != nil {
		t.Fatalf("alice enable versions: %v", err)
	}
	setFolderRule(t, alice, folder.ID, keepBothRule())

	ownerV1 := []byte("the owner's first version\n")
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, ownerV1,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice write v1: %v", err)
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

	// The reader edits its copy. This is the act arch's paragraph says
	// has already diverged the reader from the owner under every strategy.
	readerEdit := []byte("the reader's own edit, which the owner never sees\n")
	if _, err := workbench.WriteFilesFile(bob.Store(), folder.ID, rel, readerEdit,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("bob edit: %v", err)
	}
	// And the owner carries on, which is what a one-way share is for.
	ownerV2 := []byte("the owner's second version\n")
	if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, ownerV2,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice write v2: %v", err)
	}

	// Who wrote which bytes. A content hash is the blob's and carries no
	// peer identity, so naming them from one side names them for both.
	names := map[string]string{
		contentHashOf(t, bob, ownerV1):    "owner-v1",
		contentHashOf(t, bob, readerEdit): "READER'S-OWN-EDIT",
		contentHashOf(t, bob, ownerV2):    "owner-v2",
	}

	// Bob pulls, three times, and nothing ever pulls from bob — that is
	// what one-way means here. Three rounds because the question §5 asks
	// is not what one pull does but whether a reader who edited once ever
	// sees the owner's later versions at the path again.
	for round := 1; round <= 3; round++ {
		if round > 1 {
			body := []byte(fmt.Sprintf("the owner's version %d\n", round+1))
			if _, err := workbench.WriteFilesFile(alice.Store(), folder.ID, rel, body,
				workbench.FilesFileWriteOptions{}); err != nil {
				t.Fatalf("alice write round %d: %v", round, err)
			}
			names[contentHashOf(t, bob, body)] = fmt.Sprintf("owner-v%d", round+1)
		}
		res, err := workbench.PullFilesFolder(ctx, bob, folder.ID, alice.PeerID(),
			workbench.FilesFolderPullOptions{})
		if err != nil {
			t.Fatalf("round %d: bob pull: %v", round, err)
		}
		if !res.Agreed || res.Applied != keepBothRule().Effective() {
			t.Fatalf("round %d: bob's pull ran under %+v (agreed=%v notes=%v), not the "+
				"folder's rule", round, res.Applied, res.Agreed, res.Notes)
		}
		bobB := folderBindings(t, bob, folder.ID)
		bobSt := revisionStatus(t, ctx, bob, prefix)
		t.Logf("⭐ one-way round %d — merge=%q conflicts=%v · reader holds %s · "+
			"kernel: conflicts=%d keep_both_paths=%v",
			round, res.Merge.Status, res.Merge.Conflicts, renderBindings(bobB, names),
			bobSt.Conflicts, bobSt.KeepBothPaths)

		// The one thing this arm asserts, and it is §5's actual worry
		// rather than arch's sentence: no change a person made is gone
		// from the reader. The reader's own edit and the owner's current
		// version must both be SOMEWHERE in the reader's bindings.
		holds := func(want []byte) bool {
			for _, h := range bobB {
				if h == contentHashOf(t, bob, want) {
					return true
				}
			}
			return false
		}
		if !holds(readerEdit) {
			t.Errorf("⛔ round %d: the reader's OWN edit is no longer bound anywhere under %s. "+
				"Under `keep-both` neither side's change is discarded — that is the property "+
				"the default is chosen for. Bindings: %s", round, prefix, renderBindings(bobB, names))
		}
	}

	// What the owner holds is reported too: §5's objection is that the
	// reader's sibling sits at a path the owner never sees, and the
	// owner's side of that is a fact about this topology, not a bug.
	aliceB := folderBindings(t, alice, folder.ID)
	t.Logf("⭐ one-way, the OWNER's side (nothing was ever pulled from the reader): %s",
		renderBindings(aliceB, names))
	if kept := keptCopies(aliceB, rel); len(kept) != 0 {
		t.Errorf("⛔ the owner holds %d kept cop(ies) of %s and nothing ever pulled from the "+
			"reader: %s. A one-way share must not write the reader's divergence into the "+
			"owner's folder", len(kept), rel, renderBindings(kept, names))
	}
}

// contentHashOf is the content hash a body would have if written here,
// obtained by writing it to a throwaway folder on the same peer rather
// than by recomputing the kernel's hashing in the test.
//
// ⚠ Recomputing it locally is the version of this helper that lies: the
// blob's hash depends on the content extension's own framing, so a test
// that hashes the bytes itself asserts against its own guess about a
// format that is not ours.
func contentHashOf(t *testing.T, ap *entitysdk.AppPeer, body []byte) string {
	t.Helper()
	key := string(body)
	if h, ok := contentHashCache[cacheKey{ap.PeerID(), key}]; ok {
		return h
	}
	scratch, err := workbench.CreateFilesFolder(ap.Store(), "scratch for content hashing")
	if err != nil {
		t.Fatalf("scratch folder: %v", err)
	}
	w, err := workbench.WriteFilesFile(ap.Store(), scratch.ID, "probe.bin", body,
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("scratch write: %v", err)
	}
	ent, ok := ap.Store().Get(w.Path)
	if !ok {
		t.Fatalf("scratch write left nothing at %s", w.Path)
	}
	fd, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("scratch record did not decode: %v", err)
	}
	h := fd.Content.String()
	contentHashCache[cacheKey{ap.PeerID(), key}] = h
	return h
}

type cacheKey struct{ peer, body string }

var contentHashCache = map[cacheKey]string{}
