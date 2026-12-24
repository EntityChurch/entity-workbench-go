package entitysdk_test

import (
	"context"
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// Tier: integration (TESTING-STRATEGY.md) — one real peer, the real
// revision extension, no network.

// TestBranchSwitch_ActuallySwitches covers a method that **could not
// succeed under any input** until 2026-12-10.
//
// `BranchSwitch` sent `action: "switch"` to `system/revision:branch`,
// which accepts create, list and delete only, so it always answered
// `400 invalid_params` — and `entity-shell`'s `revision branch switch`
// verb called it, so a shipped command was broken for as long as it
// existed. Nothing covered it. That is the whole lesson: the defect was
// not subtle, it was **unreached**, and a method with no test is
// indistinguishable from one that works.
//
// What it asserts is the behaviour the name promises and the verb needs:
// after a switch, the named branch is active, and **the next commit
// advances that branch's ref** rather than only the head.
func TestBranchSwitch_ActuallySwitches(t *testing.T) {
	ctx := context.Background()
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	defer ap.Close()

	const prefix = "wt/"
	if _, err := ap.Put(prefix+"README", "test/file", "one"); err != nil {
		t.Fatalf("put: %v", err)
	}
	v1, err := ap.Revision().Commit(ctx, prefix, "v1")
	if err != nil {
		t.Fatalf("commit v1: %v", err)
	}

	// A fresh prefix has NO active branch: commit advances `head` and
	// nothing else. Asserted because it is surprising, and because the
	// rest of this test is meaningless if a branch were already active.
	if before, err := ap.Revision().BranchList(ctx, prefix); err != nil {
		t.Fatalf("branch list: %v", err)
	} else if before.Active != "" {
		t.Fatalf("premise gone: a fresh prefix already has active branch %q, so this test "+
			"is not measuring what a switch does", before.Active)
	}

	if _, err := ap.Revision().BranchCreate(ctx, prefix, "main", v1.Version); err != nil {
		t.Fatalf("branch create: %v", err)
	}

	res, err := ap.Revision().BranchSwitch(ctx, prefix, "main")
	if err != nil {
		t.Fatalf("BranchSwitch returned an error — if it is `400 invalid_params`, the "+
			"method is back to sending an action the kernel does not accept, and "+
			"`entity-shell revision branch switch` is broken again: %v", err)
	}
	if res.Active != "main" {
		t.Errorf("after switching, active branch = %q, want \"main\"", res.Active)
	}

	// The point of switching: the next commit moves the branch.
	if _, err := ap.Put(prefix+"CHANGELOG", "test/file", "two"); err != nil {
		t.Fatalf("put: %v", err)
	}
	v2, err := ap.Revision().Commit(ctx, prefix, "v2")
	if err != nil {
		t.Fatalf("commit v2: %v", err)
	}
	after, err := ap.Revision().BranchList(ctx, prefix)
	if err != nil {
		t.Fatalf("branch list after v2: %v", err)
	}
	if got := after.Branches["main"]; got != v2.Version {
		t.Errorf("main = %s after the second commit, want the new version %s — a switch "+
			"that does not make later commits advance the branch leaves a ref that is "+
			"permanently stuck at the version it was created from", got, v2.Version)
	}
}

// TestBranchSwitch_UnknownBranchIsRefused is the negative: a switch to a
// name that does not exist must fail rather than silently leaving the
// prefix on its previous branch, which would make the shell verb report
// success for a typo.
func TestBranchSwitch_UnknownBranchIsRefused(t *testing.T) {
	ctx := context.Background()
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	defer ap.Close()

	const prefix = "wt/"
	if _, err := ap.Put(prefix+"README", "test/file", "one"); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := ap.Revision().Commit(ctx, prefix, "v1"); err != nil {
		t.Fatalf("commit: %v", err)
	}

	if _, err := ap.Revision().BranchSwitch(ctx, prefix, "no-such-branch"); err == nil {
		t.Error("switching to a branch that does not exist succeeded; the shell verb would " +
			"print \"switched to branch\" for a typo and leave the user on the old branch")
	}
}

// TestCheckout_IsWhereTheActiveBranchLives records the kernel fact
// `BranchSwitch` now rests on, so that a future reader does not have to
// rediscover it from a 400: **`revision:branch` has no switch action**,
// and the active branch is set by `revision:checkout`.
func TestCheckout_IsWhereTheActiveBranchLives(t *testing.T) {
	ctx := context.Background()
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	defer ap.Close()

	const prefix = "wt/"
	if _, err := ap.Put(prefix+"README", "test/file", "one"); err != nil {
		t.Fatalf("put: %v", err)
	}
	v1, err := ap.Revision().Commit(ctx, prefix, "v1")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := ap.Revision().BranchCreate(ctx, prefix, "main", v1.Version); err != nil {
		t.Fatalf("branch create: %v", err)
	}

	// The action the old implementation sent, asserted as refused. If
	// this ever starts passing, the kernel grew a switch action and
	// BranchSwitch can go back to being one round trip.
	if _, err := ap.Revision().Branch(ctx, types.RevisionBranchParamsData{
		Prefix: prefix, Action: "switch", Name: "main",
	}); err == nil {
		t.Log("NOTE: `revision:branch` now accepts action \"switch\". BranchSwitch " +
			"routes through checkout to work around its absence and could be simplified " +
			"— check the semantics match before doing it (checkout also binds files)")
	}

	co, err := ap.Revision().Checkout(ctx, types.RevisionCheckoutParamsData{
		Prefix: prefix, Branch: "main",
	})
	if err != nil {
		t.Fatalf("checkout: %v", err)
	}
	if co.Branch != "main" {
		t.Errorf("checkout reported branch %q, want \"main\"", co.Branch)
	}
}
