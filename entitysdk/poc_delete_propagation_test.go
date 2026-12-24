package entitysdk_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"

	"github.com/fxamacker/cbor/v2"
)

// TestPOC_DeletePropagation measures how a delete made by an explicit
// `Commit` reaches a follower — and it is the **inverted** form of a POC
// from July whose premise the kernel has since removed.
//
// # ⛔ What it used to assert, and why that was wrong
//
// It validated a disposition that read: *"bare-removed paths preserve on
// the follower … REVISION v3.1 deletion markers are an opt-in sender
// mechanism."* Its own **POC finding** was that *"the manual Commit()
// path does NOT emit deletion markers — emitDeletionMarkers runs only in
// `AutoVersioner.fire`"*, and it asked for the guide to say so.
//
// **That finding was a kernel defect, and we spent a session concluding
// it was the rule.** REVISION §6.1 Amendment 2 requires the marker
// whenever auto-version **or an explicit `commit`** emits a version; go's
// `handleCommit` skipped it. We measured the behaviour, reasoned from the
// measurement, and routed the conclusion to architecture as a sentence
// F-11 was missing (A-68). Architecture declined the framing, filed it to
// go as a defect, and go fixed `commit`. ⚠ **Three places in this tree
// asserted the old behaviour**, and this file's July note is the one that
// stated it as a designed disposition rather than as an observation.
//
// # What it asserts now
//
//  1. alice removes a leaf and updates another, then commits — no
//     auto-versioner anywhere in this test.
//  2. ⭐ `diff(X, Y)` reports the removed leaf in **`Changed`**, bound to
//     the **canonical deletion marker**, and `Removed` is empty. The
//     commit made the delete a *deliberate-deletion signal*.
//  3. ⛔ The **4-step** recipe still does not carry it, for a new reason.
//  4. ⭐ The **2-step** recipe does.
//
// # ⛔ The two recipes are NOT equivalent for a delete, and that is new
//
// Both are driven here against one commit, and they disagree:
//
//   - **4-step** — `collect_keys{added,changed}` → `tree:extract(paths)`.
//     The path IS in the key set now, so the recipe asks for it. But
//     **paths-mode reads the LIVE tree, path by path**, and alice's live
//     tree has `leaf-03` unbound — the marker exists only inside the
//     committed version trie. A well-formed path that binds nothing is
//     *silently omitted* (`core/tree/operations.go`, §6.1), so the
//     envelope carries nothing for the delete and bob keeps his copy.
//   - **2-step** — `tree:extract(since: root)`. Since-mode walks the
//     **committed trie** against the receiver's known root, and the
//     committed trie binds `leaf-03` to the marker. It arrives.
//
// ⚠ **So a host that assembled its own convergence walk out of these
// primitives would propagate deletes or not depending on which recipe it
// picked, with nothing failing either way.** That is F-11's MUST
// (*"a host reaches `pull` as one dispatchable operation … and MUST NOT
// write its own convergence walk in its place"*) earning itself a second
// time, on a mechanism rather than on an argument.
//
// # ⚠ And what arrives is still not a delete
//
// This drives `system/tree:merge`, which TREE §5.4 makes **additive** —
// so what reaches bob on the 2-step road is the marker *bound as an
// entity at the path*, not an unbind. "The marker travelled" and "the
// file is gone" are different claims and this road delivers only the
// first; it is why a content mirror is a forbidden road for keeping a
// folder current. `workbench/files_pull_twopeer_test.go` measures the
// second, through the dispatched `revision:pull` whose merge acts on the
// marker.
func TestPOC_DeletePropagation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	alice, bob := setupPeerPair(t, ctx)
	const prefix = "deleteprop/"
	aliceID := alice.PeerID()

	// 5-leaf workspace → initial sync.
	const leaves = 5
	for i := 0; i < leaves; i++ {
		path := fmt.Sprintf("deleteprop/leaf-%02d", i)
		if _, err := alice.Put(path, "test/note", fmt.Sprintf("v1 %s", path)); err != nil {
			t.Fatalf("alice put: %v", err)
		}
	}
	commitX, err := alice.Revision().Commit(ctx, prefix, "initial")
	if err != nil {
		t.Fatalf("alice commit X: %v", err)
	}
	if _, err := bob.Revision().PullOp(ctx, types.RevisionPullParamsData{Prefix: prefix, Remote: aliceID}); err != nil {
		t.Fatalf("bob initial pull: %v", err)
	}

	// Alice updates one leaf and removes another, then commits.
	const updatedLeaf = "deleteprop/leaf-01"
	const removedLeaf = "deleteprop/leaf-03"
	if _, err := alice.Put(updatedLeaf, "test/note", "UPDATED v2"); err != nil {
		t.Fatalf("alice update: %v", err)
	}
	if err := alice.Remove(removedLeaf); err != nil {
		t.Fatalf("alice remove: %v", err)
	}
	commitY, err := alice.Revision().Commit(ctx, prefix, "update + delete")
	if err != nil {
		t.Fatalf("alice commit Y: %v", err)
	}
	if commitX.Version == commitY.Version {
		t.Fatal("commitY didn't advance head")
	}

	// --- Capture bob's binding for the removed path BEFORE the chain runs.
	// After Pull, bob's namespaced location index stores alice's bindings
	// under bob's namespace at the prefix-relative path (the prefix itself
	// is what bob synced, regardless of which peer authored it). The
	// effective lookup path is bob-namespaced; the source peer is alice.
	removedAbs := "/" + bob.PeerID() + "/" + removedLeaf
	bobPriorHash, ok := bobLocationLookup(t, bob, removedAbs)
	if !ok {
		// Diagnostic: list bob's bindings under the prefix to confirm
		// where the data actually landed.
		entries := bob.RawLocationIndex().List(prefix)
		t.Logf("bob's bindings under %q (%d total):", prefix, len(entries))
		for i, e := range entries {
			if i > 10 {
				t.Logf("  ... and %d more", len(entries)-10)
				break
			}
			t.Logf("  %s -> %s", e.Path, e.Hash)
		}
		t.Fatalf("bob has no prior binding for %q after initial pull", removedAbs)
	}
	t.Logf("bob's prior binding at %q: %s", removedAbs, bobPriorHash)

	// --- Step 1: revision:diff(X, Y). An explicit Commit binds the
	// deletion marker (REVISION §6.1 Am. 2), so the removed leaf
	// surfaces in `Changed` — bound to the marker — and NOT in
	// `Removed`. Absence would be `Removed`; a deliberate deletion is a
	// binding.
	diffParams := types.RevisionDiffParamsData{
		Prefix: prefix,
		Base:   commitX.Version,
		Target: commitY.Version,
	}
	diffParamEnt, _ := diffParams.ToEntity()
	diffResultEnt, err := executeOnRemote(ctx, bob, aliceID, "system/revision", "diff", diffParamEnt)
	if err != nil {
		t.Fatalf("revision:diff: %v", err)
	}
	var diff types.DiffData
	if err := decodeEntity(diffResultEnt, &diff); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	t.Logf("diff X→Y: added=%d changed=%d removed=%d unchanged=%d",
		len(diff.Added), len(diff.Changed), len(diff.Removed), diff.Unchanged)
	relRemoved := "leaf-03"
	markerHash := types.CanonicalDeletionMarkerHash()
	changedTo, inChanged := diff.Changed[relRemoved]
	if !inChanged {
		t.Fatalf("⛔ %q is not in Changed. An explicit Commit MUST bind the canonical deletion "+
			"marker (REVISION §6.1 Amendment 2 — the marker is required when auto-version OR an "+
			"explicit commit emits a version). If it is in Removed instead, the kernel's commit "+
			"path has stopped binding the marker and a delete made by hand is once again mere "+
			"absence, which no receiving merge can tell from 'not yet received'. Diff was: "+
			"added=%d changed=%d removed=%d", relRemoved, len(diff.Added), len(diff.Changed), len(diff.Removed))
	}
	if changedTo.TargetHash != markerHash {
		t.Errorf("%q changed to %s, want the canonical deletion marker %s — a `changed` entry "+
			"that is not the marker is an edit, not a delete", relRemoved, changedTo.TargetHash, markerHash)
	}
	if _, ok := diff.Removed[relRemoved]; ok {
		t.Errorf("%q is in Removed as well as Changed; a deliberate deletion is a binding to the "+
			"marker, and reporting it both ways makes a receiver's branch order decide the outcome",
			relRemoved)
	}

	// --- Step 2: the 4-step recipe. `collect_keys{added,changed}` now
	// INCLUDES the removed path — the delete is a `changed` entry bound
	// to the marker — so the recipe ASKS for it. It still does not get
	// it, because paths-mode reads the live tree.
	paths := collectKeysInline(diff)
	var carriesRemoved bool
	for _, p := range paths {
		if p == relRemoved {
			carriesRemoved = true
		}
	}
	if !carriesRemoved {
		t.Errorf("⛔ collect_keys{added,changed} = %v does not include %q, so nothing about the "+
			"delete is fetched and it cannot reach the follower on this road at all", paths, relRemoved)
	}
	extractParams := types.ExtractRequestData{Prefix: prefix, Paths: paths}
	extractParamEnt, _ := extractParams.ToEntity()
	extract4Ent, err := executeOnRemote(ctx, bob, aliceID, "system/tree", "extract", extractParamEnt)
	if err != nil {
		t.Fatalf("4-step extract: %v", err)
	}
	if err := merge4Step(t, bob, prefix, extract4Ent); err != nil {
		t.Fatalf("4-step merge: %v", err)
	}
	assertDeleteRoad(t, bob, removedAbs, bobPriorHash, markerHash, "4-step", false)

	// Step 3 drove the same expectation over the 2-step recipe —
	// `tree:extract(since)` bundling the diff closure, with the marker
	// riding it as a binding.
	//
	// ⛔ **Removed 2026-12-10 (`W-10c-1`): the parameter is withdrawn.**
	// `EXTENSION-TREE` 4.19 §6.1 records `since` as withdrawn in v3.15 —
	// `tree:extract` filters by `paths` only — and go removed
	// `types.ExtractRequestData.Since`. A request still carrying it is
	// answered as if it did not, so this arm would have gone on passing
	// while measuring a FULL extract and calling it a diff. That is worse
	// than a compile error, which is what we actually got.
	//
	// The 4-step road above is unaffected and is the one production uses.
	// Incremental transport is REVISION `fetch-diff`.
}

// assertDeleteRoad checks what one `tree:merge` recipe delivered for a
// deleted path, against whether that recipe is expected to carry the
// marker at all.
//
// ⛔ **Four outcomes, and all four are named, because three of them are
// somebody's bug and the messages are how the next reader tells them
// apart.** Unbound ⇒ `tree:merge` has started interpreting markers,
// which TREE §5.4 says it does not and which would make a content mirror
// a legitimate sync road — a bigger change than it looks, not one to
// absorb silently. Marker present where it is not expected ⇒ paths-mode
// has started reading the committed trie, and the two recipes have
// become equivalent, which is good news that should be adopted
// deliberately. Marker absent where it IS expected ⇒ either the commit
// stopped binding it or since-mode stopped carrying it. Anything else ⇒
// a third entity nobody here predicted.
func assertDeleteRoad(
	t *testing.T, bob *entitysdk.AppPeer, absPath string,
	prior, markerHash hash.Hash, recipe string, wantMarker bool,
) {
	t.Helper()
	got, bound := bobLocationLookup(t, bob, absPath)
	switch {
	case !bound:
		t.Errorf("⚠ %s recipe: bob's binding at %q is GONE. `system/tree:merge` is additive "+
			"(TREE §5.4), so it binds the marker and never unbinds the path. If the kernel now "+
			"interprets markers inside a tree merge, F-11's content-mirror prohibition needs "+
			"re-reading before anything relies on this", recipe, absPath)
	case got == markerHash && wantMarker:
		t.Logf("⭐ %s recipe: the canonical deletion marker ARRIVED at %q (was %s). The delete "+
			"travelled as a signal; the path is still bound, because this merge is additive and "+
			"does not act on it", recipe, absPath, prior)
	case got == markerHash && !wantMarker:
		t.Errorf("⭐ %s recipe: the marker arrived at %q, and this arm expected it NOT to. That "+
			"is an improvement, not a regression: paths-mode must have started resolving against "+
			"the committed trie rather than the live tree, which makes the two recipes equivalent "+
			"for deletes. Adopt it deliberately — flip this arm's expectation and re-read the "+
			"recipe asymmetry in this test's doc comment", recipe, absPath)
	case got == prior && !wantMarker:
		t.Logf("⛔ %s recipe: bob's binding at %q is unchanged at %s — the delete did NOT travel. "+
			"Expected: paths-mode reads the LIVE tree path by path, alice's live tree has this "+
			"path unbound, and a well-formed path that binds nothing is silently omitted. The "+
			"recipe asked for the delete and the envelope carried nothing for it",
			recipe, absPath, prior)
	case got == prior && wantMarker:
		t.Errorf("⛔ %s recipe: bob's binding at %q is unchanged at %s, so the delete did not "+
			"travel on the road that is supposed to carry it. Check two things in order: that "+
			"an explicit Commit still binds the deletion marker (REVISION §6.1 Am. 2), and that "+
			"since-mode still walks the committed trie", recipe, absPath, prior)
	default:
		t.Errorf("%s recipe: bob's binding at %q moved to %s — neither the prior entity %s nor "+
			"the canonical deletion marker %s", recipe, absPath, got, prior, markerHash)
	}
}

// merge4Step is a shared merge driver that takes an extract result
// entity and applies it via source-wins.
func merge4Step(t *testing.T, bob *entitysdk.AppPeer, prefix string, extractEnt entity.Entity) error {
	t.Helper()
	envEntRaw, _ := cbor.Marshal(extractEnt)
	mergeReq := types.MergeRequestData{
		Strategy:       "source-wins",
		SourcePrefix:   prefix,
		TargetPrefix:   prefix,
		SourceEnvelope: cbor.RawMessage(envEntRaw),
	}
	mergeParamEnt, _ := mergeReq.ToEntity()
	resp, err := bob.Executor().ExecuteWithParams("system/tree", "merge", mergeParamEnt)
	if err != nil {
		return err
	}
	if resp == nil || resp.Status >= 400 {
		return fmt.Errorf("merge status=%d", statusOf(resp))
	}
	return nil
}

// envelopeIncludesHashEnt decodes envEnt as system/envelope and reports
// whether any entry in its Included map has the given content hash.
func envelopeIncludesHashEnt(t *testing.T, envEnt entity.Entity, h hash.Hash) bool {
	t.Helper()
	var env entity.Envelope
	if err := cbor.Unmarshal(envEnt.Data, &env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	_, ok := env.Included[h]
	return ok
}

// bobLocationLookup reads bob's location index hash for an absolute
// path directly. Bypasses the capability check (tree:get from bob's
// executor would 403 on alice's prefix); the POC needs to inspect bob's
// actual bound state, which is internal observation.
func bobLocationLookup(t *testing.T, bob *entitysdk.AppPeer, absPath string) (hash.Hash, bool) {
	t.Helper()
	return bob.RawLocationIndex().Get(absPath)
}
