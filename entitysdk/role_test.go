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

// TestRoleClient_AssignToTheHostItselfMintsNothing pins ROLE DRAFT 2
// **RD-SELF**, and it exists because this behaviour arrived as three red
// tests rather than as a rule anybody here had read.
//
// *"No role-derived token is minted for the host itself. The host already
// holds every authority in its own context (core §5.5 Root trust); a
// token it minted for itself at a caller's request is stored authority
// (core §6.2 rule 3), never presented, so it would grant nothing."*
//
// ⭐ **The assignment is still recorded, and that is the half that is easy
// to get wrong in a surface.** *Minted nothing* is not *refused*: a host
// that treated an empty `DerivedTokens` as a failure would report an
// error for an operation that succeeded, and one that skipped binding the
// assignment would lose the record of who holds the role. Both halves are
// asserted here.
//
// Tier: contract test against the substrate — it pins the kernel's rule,
// not ours.
func TestRoleClient_AssignToTheHostItselfMintsNothing(t *testing.T) {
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
		t.Fatalf("⛔ assigning the host itself was REFUSED (%v). RD-SELF skips the mint; it does "+
			"not reject the assignment, and a host that cannot hold a role in its own context "+
			"cannot be named in one", err)
	}
	if len(res.DerivedTokens) != 0 {
		t.Errorf("⛔ the host minted %d role-derived token(s) for itself. RD-SELF forbids it: the "+
			"token is stored authority at the host, is never presented, and grants nothing — so "+
			"it is a credential in the tree that looks like authority and is not",
			len(res.DerivedTokens))
	}
	if res.AssignmentPath == "" {
		t.Error("the result names no assignment path, so nothing records that the host holds " +
			"this role")
	}
	if asnPath := role.AssignmentPath(contextName, self, roleName); !ap.Store().Has(asnPath) {
		t.Errorf("⛔ no assignment bound at %s. The mint is skipped, the ASSIGNMENT is not — "+
			"losing it would make the host's own role unreadable from its own tree", asnPath)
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
