package entitysdk

import (
	"context"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/tree"
	"go.entitychurch.org/entity-core-go/core/types"
)

// Tier: two-peer integration (`make test-sdk`).
//
// The merge-leaf admission rule as it applies to a standing mirror —
// G-25b-2, measured 2026-11-25 while diagnosing a `shellcmd` test that
// had been red for weeks.
//
// These tests assert the MECHANISM, one layer below the chain, because
// the chain's own symptom (an empty mirror) is the same for four
// different causes and tells you nothing. What they pin:
//
//   - a diff envelope omits leaves unchanged in its window, while the
//     snapshot trie it carries still binds them;
//   - so under a caller capability those leaves are admitted only by
//     A-67 DRAFT 3 §1's "already bound at the target" arm;
//   - therefore a bootstrap is load-bearing, and a MISSED delta is not
//     self-healing.
//
// They are deliberately written against `fetch-diff` + the admission
// predicates rather than against a running chain: a chain test can only
// say "nothing arrived", and that is exactly the observation that cost
// weeks here.

// mirrorLeafAdmission reports, for the snapshot a fetch-diff returned,
// which bindings the merge could admit and which it could not — the two
// arms that can apply to a mirror, named as A-67 DRAFT 3 §1 names them.
//
// The third arm (readable at `source_prefix` + relPath) is omitted on
// purpose and is NOT an oversight: `source_prefix` is relative, and
// core's `checkPathPerm` canonicalizes it against the LOCAL peer, while
// a mirror's data lives in the publisher's namespace. It cannot fire for
// a mirror, which is the whole reason the other two carry the weight.
func mirrorLeafAdmission(t *testing.T, client *AppPeer, env entity.Envelope, targetPrefix string) (admissible, inadmissible []string) {
	t.Helper()
	snap, err := types.SnapshotDataFromEntity(env.Root)
	if err != nil {
		t.Fatalf("fetch-diff root is not a snapshot: %v", err)
	}
	bindings, werr := tree.CollectAllBindings(client.RawContentStore(), snap.Root, "")
	if werr != nil {
		t.Fatalf("walk the diff's trie: %v", werr)
	}
	if len(bindings) == 0 {
		t.Fatal("the diff's trie bound nothing — the fixture is not exercising the rule")
	}
	for relPath, h := range bindings {
		_, supplied := env.Included[h]
		bound, ok := client.RawLocationIndex().Get(targetPrefix + relPath)
		switch {
		case supplied:
			admissible = append(admissible, relPath)
		case ok && bound == h:
			admissible = append(admissible, relPath)
		default:
			inadmissible = append(inadmissible, relPath)
		}
	}
	return admissible, inadmissible
}

func fetchDiffEnvelope(t *testing.T, ctx context.Context, client *AppPeer, remoteID, prefix string, base hash.Hash) entity.Envelope {
	t.Helper()
	envEnt, err := client.RevisionAt(remoteID).FetchDiff(ctx,
		types.RevisionFetchDiffParamsData{Prefix: prefix, Base: base})
	if err != nil {
		t.Fatalf("fetch-diff (base=%v): %v", base, err)
	}
	var env entity.Envelope
	if err := ecf.Decode(envEnt.Data, &env); err != nil {
		t.Fatalf("decode fetch-diff envelope: %v", err)
	}
	return env
}

// TestMirrorDiff_OmitsUnchangedLeavesItStillBinds is the mechanism, with
// its own control: the same call at a zero base supplies everything.
//
// If this ever reports that a diff supplies every binding, the bootstrap
// requirement documented on `shellcmd.InstallRevisionMirrorChain` has
// stopped being true and that comment is now a lie — which is the point
// of measuring it here rather than asserting it in prose.
func TestMirrorDiff_OmitsUnchangedLeavesItStillBinds(t *testing.T) {
	ctx := context.Background()
	const prefix = "shared/"

	client, server := mirrorPair(t, ctx, prefix, 1) // doc-00
	remoteID := server.PeerID()

	st1, err := server.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if _, err := server.Put(prefix+"after", "test/file", "post"); err != nil {
		t.Fatalf("second commit: %v", err)
	}
	waitForRevisionHeadToMove(t, ctx, server, prefix, st1.Head)

	// The control: a zero base is a full closure, and supplies all of it.
	full := fetchDiffEnvelope(t, ctx, client, remoteID, prefix, hash.Hash{})
	target := "/" + remoteID + "/" + prefix
	if _, bad := mirrorLeafAdmission(t, client, full, target); len(bad) != 0 {
		t.Errorf("a zero-base fetch-diff left %v inadmissible; it is supposed to carry the whole closure", bad)
	}

	// The subject: the base the chain injects yields a diff that binds
	// the unchanged leaf without supplying it.
	diff := fetchDiffEnvelope(t, ctx, client, remoteID, prefix, st1.Head)
	_, inadmissible := mirrorLeafAdmission(t, client, diff, target)
	if len(inadmissible) == 0 {
		t.Fatal("want the unchanged leaf to be inadmissible from a diff against an un-bootstrapped " +
			"target — if this is now empty, a diff carries unchanged leaves and the bootstrap " +
			"requirement on InstallRevisionMirrorChain should be revisited")
	}
	t.Logf("diff against head_1 leaves %v inadmissible (included=%d)", inadmissible, len(diff.Included))
}

// TestMirrorChain_MissedDeltaIsNotSelfHealing: the gap a bootstrap does
// NOT close, and the one with a product consequence.
//
// A bootstrap binds every leaf at the target, so the next diff's
// unchanged leaves are admissible. But the chain's base is the
// PUBLISHER's previous head, not the follower's position. A leaf changed
// inside a window the follower missed is neither supplied by the next
// diff nor bound at the target at its current hash — so the chain refuses
// from then on, and nothing in it ever recovers.
//
// ⚠ This test asserts the gap EXISTS. It is not a wish: it goes green on
// today's behavior and will go red the day a periodic reconcile, a gap
// detector, or an admission arm keyed to the source peer closes it — at
// which point this becomes the test that tells you it is closed. Routed
// to arch as `W-25f-1`.
func TestMirrorChain_MissedDeltaIsNotSelfHealing(t *testing.T) {
	ctx := context.Background()
	const prefix = "shared/"

	client, server := mirrorPair(t, ctx, prefix, 1) // doc-00
	remoteID := server.PeerID()
	target := "/" + remoteID + "/" + prefix

	// A clean bootstrap: after this, every leaf is bound at the target.
	if _, err := client.MirrorSinceLastSeen(ctx, remoteID, prefix, hash.Hash{}); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	// The missed delta: doc-00 CHANGES, and the follower does not see it.
	before, err := server.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if _, err := server.Put(prefix+"doc-00", "test/file",
		map[string]interface{}{"i": 0, "body": "changed-while-the-follower-was-away"}); err != nil {
		t.Fatalf("missed commit: %v", err)
	}
	missed := waitForRevisionHeadToMove(t, ctx, server, prefix, before.Head)

	// The next delta the follower DOES see, touching a different file.
	if _, err := server.Put(prefix+"other", "test/file", "other"); err != nil {
		t.Fatalf("observed commit: %v", err)
	}
	waitForRevisionHeadToMove(t, ctx, server, prefix, missed)

	// This is what the chain would hand the merge: base = the publisher's
	// previous head, which is the head of the MISSED commit.
	diff := fetchDiffEnvelope(t, ctx, client, remoteID, prefix, missed)
	admissible, inadmissible := mirrorLeafAdmission(t, client, diff, target)

	t.Logf("after a missed delta: admissible=%v inadmissible=%v", admissible, inadmissible)

	var sawDoc00 bool
	for _, p := range inadmissible {
		if p == "doc-00" {
			sawDoc00 = true
		}
	}
	if !sawDoc00 {
		t.Errorf("want doc-00 inadmissible after a missed delta (it is neither supplied by this "+
			"diff nor bound at the target at its current hash); inadmissible=%v. If this is now "+
			"admissible the catch-up gap is closed — say so in DIRECTION-FILES-AND-FOLDERS.md "+
			"and on W-25f-1 rather than deleting this test", inadmissible)
	}
	// The other file still goes through, which is what makes the gap
	// partial and therefore easy to miss: the mirror keeps working for
	// everything except the file that changed while nobody was looking.
	var sawOther bool
	for _, p := range admissible {
		if p == "other" {
			sawOther = true
		}
	}
	if !sawOther {
		t.Errorf("want the observed commit's own leaf to be admissible; admissible=%v", admissible)
	}
}

// waitForRevisionHeadToMove blocks until the prefix's head differs from
// prev, so the fixtures stage a real commit boundary instead of sleeping
// and hoping. Auto-version settles asynchronously.
func waitForRevisionHeadToMove(t *testing.T, ctx context.Context, p *AppPeer, prefix string, prev hash.Hash) hash.Hash {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st, err := p.Revision().Status(ctx, prefix)
		if err == nil && st.Head != prev && !st.Head.IsZero() {
			return st.Head
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("revision head for %q did not move past %s in 10s", prefix, prev.String())
	return hash.Hash{}
}
