package entitysdk_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// revision_fetch_diff_grant_test.go — what a `system/revision:fetch-diff`
// grant alone buys you, measured, because the answer is *nothing* and the
// way it says so is a 200.
//
// ⭐ **The sentence this file exists for:** a REVISION operation reads its
// own inputs in the **`system/tree` `get`** frame. `fetch-diff` admits its
// base through `versionReachable` → `historyReadable` →
// `principalMayGet(prefix)`, which is a `system/tree` `get`, and then
// filters every leaf of the target trie through the same check per bound
// path (`ext/revision/{fetch_diff,admit}.go`, core `-L` Amendment 3 item
// 6). A capability naming only `system/revision:fetch-diff` passes the
// operation's own `check_caller_path` and fails both of those.
//
// ⛔ **And the two failure modes are a refusal and a lie:**
//
//   - with a base: **404 `base_not_found`**, whose message says *"caller
//     may retry with base unset (full closure)"*;
//   - with the base unset, which is what that message tells you to do:
//     **200, with the envelope's included map emptied leaf by leaf.** A
//     follower merges an empty source and reports a healthy mirror.
//
// This repo shipped `installFollowChain` with exactly that grant set
// (`system/revision:fetch-diff` on `*`, nothing else) and every test of it
// ran against a counterpart with `OpenAccessGrants()`, where the whole
// check is skipped. `shellcmd.followChainGrants` is the fix; this is the
// measurement that makes it a fix rather than a guess, and the arm that
// would have failed before it.
//
// Tier 3 (real-session): two live peers, no wildcard, authorization
// carried by the V7 §8 policy table written before the handshake.

const fetchDiffGrantPrefix = "grantprobe/"

// fetchDiffPeers stands up alice (listening) and bob (not), writes
// alice's policy for bob from grants, then connects. The policy has to
// exist before the handshake — that is where it becomes authority.
func fetchDiffPeers(t *testing.T, grants []types.GrantEntry) (alice, bob *entitysdk.AppPeer, ctx context.Context) {
	t.Helper()

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{ListenAddr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("CreatePeer alice: %v", err)
	}
	t.Cleanup(func() { _ = alice.Close() })

	bob, err = entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer bob: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	if _, err := alice.Store().Put("system/capability/policy/"+bob.PeerID(),
		types.TypeCapPolicyEntry, types.CapabilityPolicyEntryData{
			PeerPattern: bob.PeerID(),
			Grants:      grants,
			Notes:       "fetch-diff grant probe",
		}); err != nil {
		t.Fatalf("write alice's policy for bob: %v", err)
	}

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

// seedTwoCommits gives alice a prefix with two versions and returns the
// FIRST version's hash — a legitimate base: a version alice holds, on this
// prefix's own history.
func seedTwoCommits(t *testing.T, ctx context.Context, alice *entitysdk.AppPeer) (firstVersion types.RevisionCommitResultData) {
	t.Helper()
	for i := 0; i < 4; i++ {
		if _, err := alice.Put(fmt.Sprintf("%sleaf-%02d", fetchDiffGrantPrefix, i),
			"test/note", "body"); err != nil {
			t.Fatalf("alice put: %v", err)
		}
	}
	first, err := alice.Revision().Commit(ctx, fetchDiffGrantPrefix, "first")
	if err != nil {
		t.Fatalf("alice commit first: %v", err)
	}
	if _, err := alice.Put(fetchDiffGrantPrefix+"leaf-02", "test/note", "changed"); err != nil {
		t.Fatalf("alice second put: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, fetchDiffGrantPrefix, "second"); err != nil {
		t.Fatalf("alice commit second: %v", err)
	}
	return first
}

func revisionOnlyGrants() []types.GrantEntry {
	return []types.GrantEntry{{
		Handlers:   types.CapabilityScope{Include: []string{"system/revision"}},
		Operations: types.CapabilityScope{Include: []string{"fetch-diff"}},
		Resources:  types.CapabilityScope{Include: []string{"*"}},
	}}
}

func revisionAndTreeGrants() []types.GrantEntry {
	return append(revisionOnlyGrants(), types.GrantEntry{
		Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
		Operations: types.CapabilityScope{Include: []string{"get"}},
		Resources:  types.CapabilityScope{Include: []string{"*"}},
	})
}

// includedCount decodes a fetch-diff result envelope and reports how many
// entities it carries. That number is the whole measurement: the status is
// 200 either way.
func includedCount(t *testing.T, resultEnt entity.Entity) int {
	t.Helper()
	var env entity.Envelope
	if err := ecf.Decode(resultEnt.Data, &env); err != nil {
		t.Fatalf("decode fetch-diff envelope: %v", err)
	}
	return len(env.Included)
}

// TestRevisionFetchDiff_RevisionOnlyGrantIsRefusedBothWays is the
// negative half, and ⭐ **this test changed shape on 2026-11-22 because the
// kernel fixed what it was pinning — which is exactly what it was built
// for.**
//
// As written on 2026-11-21 it pinned BOTH shapes of a short grant: `404
// base_not_found` with a base, and — the dangerous one — **`200` with the
// closure emptied leaf by leaf** without one, which is the retry
// `base_not_found`'s own message recommended. A follower that did as it was
// told merged an empty source, converged to nothing, and reported a healthy
// mirror.
//
// We routed that as `K-21b-1`/`-2`. core-go answered at **`31fe7fa0`**, and
// it was an inconsistency rather than a wording problem: under `-L`
// Amendment 5 item 2 a history is readable only with `get` on the prefix
// itself, go applied that on the with-base road and **not** on the no-base
// one. Now `fetch`, `fetch-diff` and `log` all answer **403** to a caller
// without it, and `base_not_found` no longer recommends the retry.
//
// ⇒ **Both arms assert a refusal now, and the no-base arm asserts that it
// is a REFUSAL rather than an empty success** — which is the property worth
// keeping, because the failure it replaces was silent convergence. If this
// arm ever goes back to 200, a follower has started mirroring nothing again
// and this is the test that says so.
func TestRevisionFetchDiff_RevisionOnlyGrantIsRefusedBothWays(t *testing.T) {
	alice, bob, ctx := fetchDiffPeers(t, revisionOnlyGrants())
	first := seedTwoCommits(t, ctx, alice)

	// (a) With a base alice holds, on her own history: refused, because
	//     the admission is a tree read and this grant has no tree in it.
	_, err := bob.RevisionAt(alice.PeerID()).FetchDiff(ctx,
		types.RevisionFetchDiffParamsData{Prefix: fetchDiffGrantPrefix, Base: first.Version})
	if err == nil {
		t.Errorf("fetch-diff with a base SUCCEEDED under a revision-only grant — then the base " +
			"admission no longer reads system/tree and followChainGrants' second entry " +
			"needs rechecking")
	} else {
		t.Logf("(a) base supplied, revision-only grant: %v", err)
	}

	// (b) The same grant, no base. ⭐ **A REFUSAL, not an empty 200.**
	resultEnt, err := bob.RevisionAt(alice.PeerID()).FetchDiff(ctx,
		types.RevisionFetchDiffParamsData{Prefix: fetchDiffGrantPrefix})
	if err == nil {
		t.Fatalf("(b) fetch-diff with NO base succeeded under a revision-only grant, "+
			"carrying %d entities.\n"+
			"  Under core -L Am. 5 item 2 a history is readable only with `get` on the prefix,\n"+
			"  and core-go made both roads agree at 31fe7fa0. A 200 here means the no-base road\n"+
			"  has gone back to answering a caller it will serve nothing to — which converges a\n"+
			"  follower to an empty mirror with every surface reporting success.",
			includedCount(t, resultEnt))
	}
	if code := entitysdk.CodeOf(err); code != "capability_denied" {
		t.Errorf("(b) no base, revision-only grant: refused with %q, want capability_denied: %v\n"+
			"  The CODE is the finding: a 403 tells a follower its grant is short, and any\n"+
			"  not-found shape tells it the counterpart has nothing.", code, err)
	} else {
		t.Logf("(b) no base, revision-only grant: %v", err)
	}
}

// TestRevisionFetchDiff_WithTheTreeGrantTheDiffIsServed is the positive
// half: the same two calls, one entry added, and both work.
func TestRevisionFetchDiff_WithTheTreeGrantTheDiffIsServed(t *testing.T) {
	alice, bob, ctx := fetchDiffPeers(t, revisionAndTreeGrants())
	first := seedTwoCommits(t, ctx, alice)

	withBase, err := bob.RevisionAt(alice.PeerID()).FetchDiff(ctx,
		types.RevisionFetchDiffParamsData{Prefix: fetchDiffGrantPrefix, Base: first.Version})
	if err != nil {
		t.Fatalf("fetch-diff with a base, under revision + tree:get: %v\n"+
			"  => the grant set in shellcmd.followChainGrants is still short of what the "+
			"operation reads", err)
	}
	// A delta from the first commit to the second: the changed leaf and
	// the trie nodes above it, never the whole trie.
	if n := includedCount(t, withBase); n == 0 {
		t.Errorf("the delta closure is empty; one leaf changed between the two commits")
	} else {
		t.Logf("delta closure: %d entities", n)
	}

	full, err := bob.RevisionAt(alice.PeerID()).FetchDiff(ctx,
		types.RevisionFetchDiffParamsData{Prefix: fetchDiffGrantPrefix})
	if err != nil {
		t.Fatalf("fetch-diff with no base, under revision + tree:get: %v", err)
	}
	fullN, deltaN := includedCount(t, full), includedCount(t, withBase)
	if fullN <= deltaN {
		t.Errorf("the bootstrap closure (%d) is not larger than the one-leaf delta (%d) — "+
			"either the base was ignored or the delta carried the whole trie", fullN, deltaN)
	}
}
