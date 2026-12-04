package entitysdk_test

import (
	"context"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/role"

	"entity-workbench-go/entitysdk"
)

// TestRoleClient_DefineAssignUnassign exercises the happy path: define a
// role, assign a peer to it, verify the assignment + role-derived cap
// are bound in the tree, then unassign and verify they're gone.
//
// Conformance check: the test runs on a default-config AppPeer (no
// explicit ExtensionsConfig.Role set), which means role is wired by
// default per the documented convention.
//
// ⚠ **The assignee is ANOTHER peer, and that is load-bearing now.** This
// test and its sibling used to assign the host's **own** identity, with
// a comment saying so — *"we use the local peer's own identity hash for
// simplicity. In practice this would be a remote peer's identity hash."*
// ROLE DRAFT 2 turned that shortcut into a distinct case with its own
// rule: **RD-SELF**, no role-derived token is minted for the host itself,
// because the host already holds every authority in its own context and a
// token it minted for itself would be stored authority that is never
// presented. So the shortcut stopped exercising the happy path and these
// tests went red against the kernel's `dev` — correctly. The in-practice
// case is now the one under test, and RD-SELF has an arm of its own
// ([TestRoleClient_AssignToTheHostItselfMintsNothing]).
func TestRoleClient_DefineAssignUnassign(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	ctx := context.Background()
	rc := ap.Role()

	assigneeHash := anotherPeersIdentity(t)

	contextName := "test-ctx"
	roleName := "reader"
	grants := []types.GrantEntry{
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"get", "list"}},
			Resources:  types.CapabilityScope{Include: []string{"public/*"}},
		},
	}

	// 1. Define the role.
	defineResult, err := rc.Define(ctx, contextName, roleName, grants, nil)
	if err != nil {
		t.Fatalf("Define: %v", err)
	}
	if defineResult.RolePath == "" {
		t.Fatalf("Define returned empty role path")
	}

	// 2. Verify the role definition is bound.
	defPath := role.RoleDefinitionPath(contextName, roleName)
	if !ap.Store().Has(defPath) {
		t.Fatalf("role definition not bound at %s", defPath)
	}

	// 3. Assign the other peer's identity to the role.
	assignResult, err := rc.Assign(ctx, contextName, assigneeHash, roleName)
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if assignResult.AssignmentPath == "" {
		t.Fatalf("Assign returned empty assignment path")
	}
	if len(assignResult.DerivedTokens) == 0 {
		t.Fatalf("Assign returned no derived tokens. ⚠ Under ROLE DRAFT 2's RD-SELF that is the " +
			"CORRECT answer when the assignee is the host itself — so check the assignee first: " +
			"this arm assigns another peer, which is the case that must mint")
	}

	// 4. Verify the assignment + at least one role-derived cap.
	asnPath := role.AssignmentPath(contextName, assigneeHash, roleName)
	if !ap.Store().Has(asnPath) {
		t.Fatalf("assignment not bound at %s", asnPath)
	}
	capPath := role.RoleDerivedTokenPath(contextName, assigneeHash, assignResult.DerivedTokens[0])
	if !ap.Store().Has(capPath) {
		t.Fatalf("role-derived cap not bound at %s", capPath)
	}

	// 5. Unassign and verify both the assignment and cap are gone.
	if _, err := rc.Unassign(ctx, contextName, assigneeHash, roleName); err != nil {
		t.Fatalf("Unassign: %v", err)
	}
	if ap.Store().Has(asnPath) {
		t.Errorf("assignment still bound after unassign: %s", asnPath)
	}
	if ap.Store().Has(capPath) {
		t.Errorf("role-derived cap still bound after unassign: %s", capPath)
	}
}

// TestRoleClient_ExcludeSweepsCaps verifies the layer-1 sweep semantic
// of EXTENSION-ROLE §6.1: when a peer is excluded in a context, all
// role-derived caps issued to that peer in that context are revoked.
func TestRoleClient_ExcludeSweepsCaps(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	ctx := context.Background()
	rc := ap.Role()

	// Another peer, per RD-SELF — see [TestRoleClient_DefineAssignUnassign].
	// A sweep arm needs a cap to sweep, and the host's own assignment
	// deliberately mints none.
	assigneeHash := anotherPeersIdentity(t)
	contextName := "exclude-ctx"
	roleName := "writer"
	grants := []types.GrantEntry{
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"put"}},
			Resources:  types.CapabilityScope{Include: []string{"scratch/*"}},
		},
	}

	if _, err := rc.Define(ctx, contextName, roleName, grants, nil); err != nil {
		t.Fatalf("Define: %v", err)
	}
	asn, err := rc.Assign(ctx, contextName, assigneeHash, roleName)
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	// Checked rather than indexed. This line was `asn.DerivedTokens[0]`
	// and it PANICKED when RD-SELF landed — an index out of range, which
	// reports as a crash in our SDK rather than as "the kernel minted
	// nothing, and here is why it might be right to".
	if len(asn.DerivedTokens) == 0 {
		t.Fatalf("Assign minted no role-derived token for another peer, so there is no cap for " +
			"the exclude sweep to revoke and this arm would pass by measuring nothing")
	}
	capPath := role.RoleDerivedTokenPath(contextName, assigneeHash, asn.DerivedTokens[0])
	if !ap.Store().Has(capPath) {
		t.Fatalf("role-derived cap not bound at %s before exclude", capPath)
	}

	// Exclude — the layer-1 sweep should revoke the cap.
	if _, err := rc.Exclude(ctx, contextName, assigneeHash); err != nil {
		t.Fatalf("Exclude: %v", err)
	}
	excPath := role.ExclusionPath(contextName, assigneeHash)
	if !ap.Store().Has(excPath) {
		t.Errorf("exclusion entity not bound at %s", excPath)
	}
	if ap.Store().Has(capPath) {
		t.Errorf("role-derived cap still bound after exclude (sweep failed): %s", capPath)
	}

	// Re-assigning while excluded should fail per layer-2 check (§6.5 IA12).
	_, err = rc.Assign(ctx, contextName, assigneeHash, roleName)
	if err == nil {
		t.Errorf("Assign of excluded peer succeeded; expected failure")
	} else if !entitysdk.IsForbidden(err) {
		t.Errorf("Assign of excluded peer: expected 403, got %v (status %d)",
			err, entitysdk.StatusOf(err))
	}

	// Unexclude does NOT auto-restore caps (§6.4); re-assignment is required.
	if _, err := rc.Unexclude(ctx, contextName, assigneeHash); err != nil {
		t.Fatalf("Unexclude: %v", err)
	}
	if ap.Store().Has(excPath) {
		t.Errorf("exclusion entity still bound after unexclude: %s", excPath)
	}
	if ap.Store().Has(capPath) {
		t.Errorf("role-derived cap reappeared after unexclude (should require re-assign): %s",
			capPath)
	}
}

// anotherPeersIdentity is a real identity hash belonging to a peer that
// is not the host — the assignee every minting arm needs under RD-SELF.
//
// A whole second peer rather than a synthesized hash, because a
// synthesized one would also have to not collide with the host's and not
// be the zero hash (which `assign` refuses at the role layer per SEC-18),
// and a peer that really has an identity gets both for free.
func anotherPeersIdentity(t *testing.T) hash.Hash {
	t.Helper()
	other, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer(assignee): %v", err)
	}
	t.Cleanup(func() { _ = other.Close() })
	h := other.IdentityHash()
	if h.IsZero() {
		t.Fatal("the assignee peer has a zero identity hash; check Identity() wiring")
	}
	return h
}

// TestRoleClient_AssignToTheHostItself pins what the LANDED kernel does
// when a host assigns a role to itself: it records the assignment **and
// mints one role-derived token**.
//
// ⛔ **This test used to assert the opposite, and the opposite was a
// declined draft.** ROLE DRAFT 2's **RD-SELF** said *"no role-derived
// token is minted for the host itself — the host already holds every
// authority in its own context (core §5.5 Root trust), so a token it
// minted for itself is stored authority (core §6.2 rule 3), never
// presented, and would grant nothing."* We adopted that on 2026-11-12
// and renamed this arm `…MintsNothing`. **Arch declined the draft and
// core-go reverted it the same day** (`86a56b03`, *"-A and ROLE DRAFT 2
// come out; both drafts are declined; neither was folded"*), which is why
// this arm was red at the 11-19 sweep. ROLE is deferred with the identity
// cluster rework until after the release, so RD-SELF may well come
// back — **and if it does, this arm fails and says exactly that**, which
// is the behaviour wanted from a tripwire over a rule in flux.
//
// ⭐ **The thing worth keeping is not about roles.** We adapted an SDK to
// a draft that was withdrawn hours later, and the adaptation that broke
// `Delegate` (its `context`/`role` fields) **still compiled** — so the
// only arm that was red was this one, pointing at the wrong rule, and the
// actual break had no arm at all until `TestRoleClient_Delegate` below.
//
// Tier: contract test against the substrate — it pins the kernel's rule,
// not ours.
func TestRoleClient_AssignToTheHostItself(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	ctx := context.Background()
	rc := ap.Role()
	const contextName, roleName = "self-ctx", "operator"

	if _, err := rc.Define(ctx, contextName, roleName, []types.GrantEntry{
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"get"}},
			Resources:  types.CapabilityScope{Include: []string{"public/*"}},
		},
	}, nil); err != nil {
		t.Fatalf("Define: %v", err)
	}

	self := ap.IdentityHash()
	res, err := rc.Assign(ctx, contextName, self, roleName)
	if err != nil {
		t.Fatalf("⛔ assigning the host itself was REFUSED (%v). A host that cannot hold a role "+
			"in its own context cannot be named in one, and neither the landed rule nor the "+
			"declined draft rejects the assignment", err)
	}
	if len(res.DerivedTokens) != 1 {
		t.Errorf("the host minted %d role-derived token(s) for itself, want 1. ⚠ **0 is ROLE "+
			"DRAFT 2's RD-SELF, which arch DECLINED and core-go reverted in 86a56b03** — if "+
			"this is 0 the draft (or its successor in the identity-cluster rework) has landed "+
			"at the kernel, and this arm plus shellcmd's `caps issued: 0` sentence are what "+
			"move with it", len(res.DerivedTokens))
	}
	if res.AssignmentPath == "" {
		t.Error("the result names no assignment path, so nothing records that the host holds " +
			"this role")
	}
	if asnPath := role.AssignmentPath(contextName, self, roleName); !ap.Store().Has(asnPath) {
		t.Errorf("⛔ no assignment bound at %s — losing it would make the host's own role "+
			"unreadable from its own tree", asnPath)
	}
	// The minted token is bound where the path says, which is the half a
	// delegation then depends on: `delegate` reads the delegator's
	// linkage entity to pick the parent cap (SI-22), so a self-assignment
	// that minted nothing would make `Delegate` answer
	// `500 … linkage is not bound`.
	if len(res.DerivedTokens) == 1 {
		capPath := role.RoleDerivedTokenPath(contextName, self, res.DerivedTokens[0])
		if !ap.Store().Has(capPath) {
			t.Errorf("the result names a derived token that is not bound at %s", capPath)
		}
	}
}

// TestRoleClient_Delegate is the arm this repo did not have, and the one
// that would have caught a `Delegate` that was refused on every call for
// a week ([entitysdk.RoleClient.Delegate] carries the story).
//
// It drives §5.6's member-to-member delegation end to end against the
// landed kernel: the host defines a role, holds it itself (which is what
// mints the parent cap SI-22 needs), and delegates a literal subset of
// its grants to another peer.
//
// ⚠ **The delegator must be the local peer and that is the kernel's rule,
// not the fixture's convenience** — SI-19 refuses
// `400 delegator_must_be_local_peer` when `ctx.author != ctx.local_peer`.
// So "the host delegates its own role" is the only shape this op has at
// one seat, and the assignee being another peer is what makes it a
// delegation rather than a self-mint.
func TestRoleClient_Delegate(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	ctx := context.Background()
	rc := ap.Role()
	const contextName, roleName = "delegate-ctx", "editor"

	grants := []types.GrantEntry{
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"get", "put"}},
			Resources:  types.CapabilityScope{Include: []string{"shared/*"}},
		},
	}
	if _, err := rc.Define(ctx, contextName, roleName, grants, nil); err != nil {
		t.Fatalf("Define: %v", err)
	}

	// The delegator is this peer, per SI-19, and it has to HOLD the role:
	// `delegate` refuses 403 delegator_role_not_held otherwise.
	delegator := ap.IdentityHash()
	if _, err := rc.Assign(ctx, contextName, delegator, roleName); err != nil {
		t.Fatalf("Assign (the delegator must hold the role): %v", err)
	}

	// An attenuation of the role's own grants, per RL2: `get` only, and
	// a narrower resource. A scope that is NOT an attenuation is refused
	// 403 delegator_authority_insufficient, which is a different failure
	// from the one this arm is for.
	scope := []types.GrantEntry{
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"get"}},
			Resources:  types.CapabilityScope{Include: []string{"shared/*"}},
		},
	}
	res, err := rc.Delegate(ctx, contextName, roleName, delegator, anotherPeersIdentity(t), scope, nil)
	if err != nil {
		t.Fatalf("⛔ Delegate: %v\n"+
			"  `400 invalid_delegate_request: context is required` means the request body has "+
			"stopped carrying `context`/`role` — the ROLE DRAFT 2 shape, which arch declined "+
			"and core-go reverted in 86a56b03. The body carries both, AND they must match the "+
			"resource path.", err)
	}
	if res.DelegationTokenHash.IsZero() {
		t.Error("Delegate succeeded and named no delegation token; a delegation that issued " +
			"nothing is not a delegation")
	}
}

// TestRoleClient_DefaultOff confirms that ExtensionsConfig.Role with
// Disabled: true opts the role extension out of CreatePeer's default-on
// posture. After opt-out, role ops return 404 (handler not registered;
// longest-prefix-miss).
func TestRoleClient_DefaultOff(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		Extensions: entitysdk.ExtensionsConfig{
			Role: &entitysdk.RoleConfig{Disabled: true},
		},
	})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	rc := ap.Role()
	_, err = rc.Define(context.Background(), "ctx", "role", nil, nil)
	if err == nil {
		t.Fatalf("Define succeeded with role disabled; expected 404")
	}
	if entitysdk.StatusOf(err) != 404 {
		t.Errorf("expected 404 for disabled role, got status %d (%v)",
			entitysdk.StatusOf(err), err)
	}
}
