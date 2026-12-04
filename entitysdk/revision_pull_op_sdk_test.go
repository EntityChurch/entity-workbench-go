package entitysdk_test

import (
	"context"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// Tier: component (TESTING-STRATEGY §2) — one real peer and its real
// revision handler, no network.
//
// ⚠ **The dispatched `pull` op itself is already driven, next door.**
// `revision_pull_op_test.go` has exercised it since Phase C work through
// raw `Executor().ExecuteWithParams` — a 50-leaf two-peer DAG advance,
// the repeat-pull idempotency arm, and the missing-remote error path.
// What was missing was a **typed SDK method and a caller**, so this file
// covers only what the wrapper adds: the direction guard, and our
// `merge-config` wiring against the real handler. **Do not duplicate the
// op's own arms here.**

// TestPullOpRefusesARemoteTargetedClient pins the one guard that cannot
// be recovered from downstream: `pull` is dispatched on the FOLLOWER, so
// a client targeting a remote peer would ask THAT peer to pull, and the
// two calls are indistinguishable at the call site.
//
// ⚠ The refusal is deliberately not a 403 or a kernel error — it never
// reaches the wire. A direction inversion that dispatches successfully
// is the shape this repo has shipped before: the operation succeeds, the
// wrong side converges, and nothing reports anything.
func TestPullOpRefusesARemoteTargetedClient(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = ap.RevisionAt("some-other-peer").PullOp(ctx, types.RevisionPullParamsData{
		Prefix: "files/abc/", Remote: "some-other-peer",
	})
	if err == nil {
		t.Fatal("PullOp on a remote-targeted client was accepted — that call asks the REMOTE to " +
			"pull, which is a different operation needing a grant on their side")
	}
	// Keyed on the CODE, not the status: the point is that OUR guard
	// fired before dispatch, and a 400 from the kernel would read the
	// same.
	if code := entitysdk.CodeOf(err); code != "wrong_dispatch_target" {
		t.Errorf("want code wrong_dispatch_target, got %q (%v)", code, err)
	}

	// Control: the same call on a local client is NOT refused by this
	// guard. It fails later, on the wire, for the honest reason that the
	// peer is not connected — which is what a refusal arm with no
	// acceptance arm would hide (GUIDE-CONFORMANCE §2.4a).
	_, err = ap.Revision().PullOp(ctx, types.RevisionPullParamsData{
		Prefix: "files/abc/", Remote: "some-other-peer",
	})
	if err == nil {
		t.Fatal("pulling from an unconnected peer succeeded")
	}
	if code := entitysdk.CodeOf(err); code == "wrong_dispatch_target" {
		t.Errorf("the local-client call was refused by the direction guard too: %v", err)
	}
}

// TestPullOpCarriesThePerCallRule pins H-7's half of the surface: the
// rule travels on the call, and a value this extension does not admit is
// refused **before anything is fetched**.
//
// ⭐ **The ordering is the measurement, and it is observable without a
// second peer.** `Remote` names a peer this process has never connected
// to, so a pull that got as far as its outbound fetch could only fail
// with a transport error. It fails with `invalid_strategy` instead,
// which says the rule was validated first. That makes a bad rule cost no
// round trip — and it is why `workbench.PullFilesFolder` can pass the
// rule unconditionally instead of pre-flighting it.
//
// ⛔ The asymmetry again, now on the call rather than on a config:
// `keep-both` is a `Strategy` and never a `DeletionResolution`. A host
// that carried a folder's rule onto the wrong field would fail **only
// for a folder with a non-default rule**, which is the kind of bug that
// ships.
func TestPullOpCarriesThePerCallRule(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// ⚠ **The remote has to DECODE as a peer-id**, and this fixture said
	// `"a-peer-we-never-connected-to"` until 2026-11-22. core-go's pull
	// validates in the order prefix → remote → rule → capability →
	// outbound (`ext/revision/pull.go`), and at `3bc8863a` the remote
	// check became *"remote must be a peer-id: … does not decode as one"*
	// — so every arm here was answered `invalid_params` by the wrong
	// check, and the test reported that the RULE was unchecked. The
	// property it asserts is intact; the fixture was measuring the gate
	// before it.
	//
	// A second peer's id, never dialled: valid to parse, unreachable to
	// reach, which is what makes the *"a bad rule must not cost a round
	// trip"* claim meaningful. (D30 — a fixture's properties are part of
	// the claim.)
	unreachable, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer (the peer we will never dial): %v", err)
	}
	unreachableID := unreachable.PeerID()
	if err := unreachable.Close(); err != nil {
		t.Fatalf("closing it: %v", err)
	}

	bad := []struct {
		what               string
		strategy, deletion string
	}{
		{"an unknown strategy", "not-a-strategy", "preserve-on-conflict"},
		{"keep-both on the deletion field", "three-way", "keep-both"},
		{"an unknown deletion_resolution", "three-way", "not-a-resolution"},
	}
	for _, c := range bad {
		_, err := ap.Revision().PullOp(ctx, types.RevisionPullParamsData{
			Prefix:             "files/abc/",
			Remote:             unreachableID,
			Strategy:           c.strategy,
			DeletionResolution: c.deletion,
		})
		if err == nil {
			t.Errorf("%s was accepted on a pull", c.what)
			continue
		}
		if code := entitysdk.CodeOf(err); code != "invalid_strategy" {
			t.Errorf("%s answered %q, want invalid_strategy — a code from the transport instead "+
				"means the rule was not checked until after the outbound fetch, and a bad rule "+
				"then costs a round trip against a peer that may not be reachable: %v",
				c.what, code, err)
		}
	}

	// The acceptance arm, without which the refusals above would be
	// satisfied by a handler that rejected every rule
	// (GUIDE-CONFORMANCE §2.4a). A rule the extension admits gets PAST
	// validation and fails later, for the honest reason that the peer is
	// not connected.
	_, err = ap.Revision().PullOp(ctx, types.RevisionPullParamsData{
		Prefix:             "files/abc/",
		Remote:             unreachableID,
		Strategy:           "three-way",
		DeletionResolution: "three-way-fallthrough",
	})
	if err == nil {
		t.Fatal("a pull from an unconnected peer succeeded")
	}
	if code := entitysdk.CodeOf(err); code == "invalid_strategy" {
		t.Errorf("three-way/three-way-fallthrough — F-13's own fallback, which every folder pull "+
			"may carry — was refused as an invalid rule: %v", err)
	}
}

// TestMergeConfigSetAndDelete drives the merge-config op against the
// real handler, and pins the field asymmetry F-13's vocabulary sits on
// top of.
//
// ⛔ **`keep-both` is a legal `strategy` and an ILLEGAL
// `deletion_resolution`** (§2.3 rejects it at config-write time for the
// second, with `400 invalid_strategy`). F-13 admits `keep-both` as a
// folder's edit-against-edit strategy, so a host that mapped the
// folder's rule onto the wrong field would take a 400 at pull time, on a
// folder whose rule is perfectly valid. That is cheap to get wrong and
// invisible until somebody sets a non-default rule.
func TestMergeConfigSetAndDelete(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rev := ap.Revision()

	set, err := rev.MergeConfigSetPath(ctx, "probe", types.RevisionMergeConfigData{
		Pattern:            "*",
		Strategy:           "keep-both",
		DeletionResolution: "three-way-fallthrough",
	}, nil)
	if err != nil {
		t.Fatalf("set keep-both/three-way-fallthrough: %v", err)
	}
	if set.Status != "set" {
		t.Errorf("status %q, want set", set.Status)
	}
	if set.Path == "" {
		t.Error("the result names no binding path")
	}

	// Idempotent: the same content answers no_change rather than
	// rebinding, which is what makes a set-before-every-pull cheap.
	again, err := rev.MergeConfigSetPath(ctx, "probe", types.RevisionMergeConfigData{
		Pattern:            "*",
		Strategy:           "keep-both",
		DeletionResolution: "three-way-fallthrough",
	}, nil)
	if err != nil {
		t.Fatalf("re-set: %v", err)
	}
	if again.Status != "no_change" {
		t.Errorf("re-issuing identical content answered %q, want no_change", again.Status)
	}

	// The asymmetry, in both directions.
	if _, err := rev.MergeConfigSetPath(ctx, "probe2", types.RevisionMergeConfigData{
		Pattern: "*", Strategy: "three-way", DeletionResolution: "keep-both",
	}, nil); err == nil {
		t.Error("keep-both was accepted as a deletion_resolution; §2.3 pins that rejection")
	}
	if _, err := rev.MergeConfigSetPath(ctx, "probe3", types.RevisionMergeConfigData{
		Pattern: "*", Strategy: "not-a-strategy",
	}, nil); err == nil {
		t.Error("an unknown strategy was accepted at config-write time")
	}

	del, err := rev.MergeConfigDeletePath(ctx, "probe", nil)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if del.Status != "deleted" {
		t.Errorf("delete answered %q, want deleted", del.Status)
	}
}
