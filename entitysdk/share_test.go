package entitysdk

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/capability"
	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// TestShare4_PeersPopulatedIsRefused is conformance vector **SHARE-4**
// (APP-CONVENTION-SHARE §8), and arch named it as one of the two that
// "fail loudly on the intuitive-but-wrong reading".
//
// The intuitive-but-wrong reading is that `peers` carries the audience.
// It does not: `peers` is the NETWORK dimension, matched against the
// peer extracted from the request URI, and the audience is the minted
// token's `grantee` (§1.1, MUST).
//
// **The reason this vector has to exist rather than being left to
// review** is that the wrong shape PASSES local testing. Locally root,
// grantee and sole in-chain granter collapse onto one identity, so a
// share tested against one's own peer passes with `peers` populated any
// way at all. It springs apart only at the cross-peer seam, where it
// DENYs 403 carrying no indication which dimension was wrong.
//
// Tier: contract pin (cross-impl conformance vector).
func TestShare4_PeersPopulatedIsRefused(t *testing.T) {
	const local = "2KLocalPeerIdForTest"
	const bob = "2KBobTheAudienceMember"

	grants, err := ShareGrants(PrefixTarget("albums/summer/"), nil)
	if err != nil {
		t.Fatalf("ShareGrants: %v", err)
	}

	// The correct shape: `peers` omitted entirely.
	if grants[0].Peers != nil {
		t.Fatalf("ShareGrants emitted a non-nil peers scope %v — §1.1 requires it OMITTED for a share "+
			"of the sharer's own content", grants[0].Peers.Include)
	}
	if err := ValidateShareGrants(grants, local); err != nil {
		t.Fatalf("the grants we build must pass our own validator: %v", err)
	}

	// The wrong shape: the audience smuggled into the network dimension.
	wrong := append([]types.GrantEntry(nil), grants...)
	wrong[0].Peers = &types.CapabilityScope{Include: []string{bob}}

	err = ValidateShareGrants(wrong, local)
	if err == nil {
		t.Fatal("SHARE-4: a grant carrying the audience in `peers` was ACCEPTED. Every cross-peer " +
			"presentation of the resulting token DENYs 403, and local tests cannot see it.")
	}
	if !strings.Contains(err.Error(), "share_peers_populated") {
		t.Errorf("error does not carry the code: %v", err)
	}
	// The message has to name the right dimension, or the next person
	// re-derives the same bug from a vague error.
	msg := err.Error()
	for _, want := range []string{"grantee", "§1.1"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal message does not mention %q — it must point at the correct carrier: %s", want, msg)
		}
	}

	// `peers: {include: [local]}` is the documented default written out.
	// Harmless, and NOT what the rule is about — refusing it would be a
	// false positive.
	spelled := append([]types.GrantEntry(nil), grants...)
	spelled[0].Peers = &types.CapabilityScope{Include: []string{local}}
	if err := ValidateShareGrants(spelled, local); err != nil {
		t.Errorf("`peers: {include: [local_peer_id]}` is the §3.6 default spelled out and must be "+
			"accepted; refusing it is a false positive: %v", err)
	}
}

// TestShare6_WithdrawalClaimsBothHalves is conformance vector
// **SHARE-6** (§8) — both halves of withdrawal.
//
// §3.1: a complete withdrawal is the policy write PLUS a `revoke` of
// every root issued to the member carrying a grant the write removed.
// *"Access ended"* is permitted **only once every revoke in step 2 has
// been answered**; until then, or if any was refused, or if the issuance
// records could not be read, a host MAY say only *"no new access"* and
// MUST NOT present the withdrawal as complete.
//
// This pins the sentences, not the mechanism, because the wrong sentence
// IS the conformance failure: a person told "access ended" when it has
// not is misinformed by the product, not by the protocol.
//
// ⛔ **Two cases here pinned a road the ruling removed, and are now the
// control that it stays removed.** They asserted that a
// `capability:request`-minted token is unrecallable and that the right
// sentence for it is *"access already granted cannot be withdrawn"*.
// Core -K §5.1 records every root a peer signs before it leaves the peer,
// so every root can be named and both mint paths revoke identically —
// the unrecallable case does not exist, and a host still printing that
// sentence is telling a person their access cannot be ended while the
// lever to end it sits in the kernel.
//
// Tier: contract pin (cross-impl conformance vector).
func TestShare6_WithdrawalClaimsBothHalves(t *testing.T) {
	cases := []struct {
		name   string
		notice ShareWithdrawalNotice
		want   string
		reject []string // substrings that MUST NOT appear
	}{
		{
			name:   "nothing done yet",
			notice: ShareWithdrawalNotice{},
			want:   "Nothing was withdrawn.",
		},
		{
			name:   "policy written, a carrying root not yet revoked",
			notice: ShareWithdrawalNotice{PolicyWritten: true, RootsCarryingWithdrawn: 1},
			want:   "No new access. Access already granted may not have ended yet.",
			reject: []string{"Access ended."},
		},
		{
			name: "both operations, every revoke answered",
			notice: ShareWithdrawalNotice{
				PolicyWritten:          true,
				RootsCarryingWithdrawn: 2,
				RootsRevoked:           2,
			},
			want: "Access ended.",
		},
		{
			name:   "policy written and no root carried a withdrawn grant",
			notice: ShareWithdrawalNotice{PolicyWritten: true},
			want:   "Access ended.",
		},
		{
			// One refusal is enough: the token it names is still live.
			name: "one revoke refused — MUST NOT claim access ended",
			notice: ShareWithdrawalNotice{
				PolicyWritten:          true,
				RootsCarryingWithdrawn: 2,
				RootsRevoked:           1,
				RevokesRefused:         1,
			},
			want:   "No new access. Access already granted may not have ended yet.",
			reject: []string{"Access ended."},
		},
		{
			// ⭐ The case the flag exists for: zero candidates because
			// we could not SEE the records. A failure is never an
			// absence, and here the absence reads as success.
			name: "records unreadable — zero candidates is not zero tokens",
			notice: ShareWithdrawalNotice{
				PolicyWritten:     true,
				RecordsUnreadable: true,
			},
			want:   "No new access. Access already granted may not have ended yet.",
			reject: []string{"Access ended."},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.notice.UserFacingClaim()
			if got != tc.want {
				t.Errorf("claim = %q, want %q", got, tc.want)
			}
			for _, bad := range tc.reject {
				if strings.Contains(got, bad) {
					t.Errorf("SHARE-6: claim %q contains %q — §3.1 forbids presenting withdrawal as "+
						"ending existing access on this path", got, bad)
				}
			}
			// §3.1's explicit prohibition: no latency may be quoted,
			// because nothing in §6.2 bounds a request-minted token's
			// lifetime by the policy entry's ttl_ms.
			for _, unit := range []string{"second", "minute", "hour", "within", "immediately"} {
				if strings.Contains(strings.ToLower(got), unit) {
					t.Errorf("claim %q quotes a withdrawal latency (%q); §3.1 forbids it — "+
						"\"bounded by TTL\" is a promise the substrate does not keep", got, unit)
				}
			}
		})
	}
}

// TestShareRecord_TargetIsATaggedUnion pins §2.2's tagging discipline.
// An untagged target would make "a hash" and "a path" ambiguous at the
// consumer, which is exactly what the tag exists to prevent.
func TestShareRecord_TargetIsATaggedUnion(t *testing.T) {
	if err := PrefixTarget("albums/summer/").Validate(); err != nil {
		t.Errorf("a well-formed prefix-target was refused: %v", err)
	}
	if err := (ShareTarget{Tag: "prefix"}).Validate(); err == nil {
		t.Error("a prefix-target with no path was accepted")
	}
	if err := (ShareTarget{Tag: "blob"}).Validate(); err == nil {
		t.Error("a blob-target with no hash was accepted")
	}
	if err := (ShareTarget{Tag: "subtree", Path: "x/"}).Validate(); err == nil {
		t.Error("an unknown tag was accepted; §2.2 admits exactly blob and prefix")
	}
	// Both arms populated is the ambiguity the tag exists to forbid.
	h, err := hash.Compute("test/note", cbor.RawMessage{0xa0})
	if err != nil {
		t.Fatalf("compute hash: %v", err)
	}
	if err := (ShareTarget{Tag: ShareTargetPrefix, Path: "x/", Hash: &h}).Validate(); err == nil {
		t.Error("both arms populated was accepted")
	}
	if err := (ShareTarget{Tag: ShareTargetBlob, Hash: &h, Path: "x/"}).Validate(); err == nil {
		t.Error("both arms populated was accepted")
	}
	if err := BlobTarget(h).Validate(); err != nil {
		t.Errorf("a well-formed blob-target was refused: %v", err)
	}
}

// TestShareRecord_ValidatesAudience pins §2.2/§2.3: an empty audience is
// LEGAL ("an authored share with no members yet"), a duplicate grantee
// is not, and `via` is closed to two values.
func TestShareRecord_ValidatesAudience(t *testing.T) {
	base := ShareRecordData{
		Title:     "Summer album",
		Target:    PrefixTarget("albums/summer/"),
		CreatedAt: 1000,
	}

	// Empty audience — explicitly permitted by the CDDL.
	if err := base.Validate(); err != nil {
		t.Errorf("an authored share with no members yet must validate (§2.2): %v", err)
	}

	dup := base
	dup.Audience = []AudienceEntryData{{Grantee: "2KBob", AddedAt: 1}, {Grantee: "2KBob", AddedAt: 2}}
	if err := dup.Validate(); err == nil {
		t.Error("a duplicate grantee was accepted; §3 is one entry + one token per member")
	}

	badVia := base
	badVia.Audience = []AudienceEntryData{{Grantee: "2KBob", Via: "team", AddedAt: 1}}
	if err := badVia.Validate(); err == nil {
		t.Error("via=\"team\" was accepted; §2.3 admits only direct or group")
	}

	noTitle := base
	noTitle.Title = ""
	if err := noTitle.Validate(); err == nil {
		t.Error("a record with no title was accepted")
	}
}

// TestShareRecord_GroupMembershipIsASnapshot pins §3.2 — the join-side
// gap. A member who joins the group AFTER authoring receives nothing
// until the share is re-authored, and an implementation MUST surface
// that rather than implying it away.
//
// The predicate exists so a renderer can say so; this pin is what stops
// it from being quietly dropped as "unused".
func TestShareRecord_GroupMembershipIsASnapshot(t *testing.T) {
	direct := ShareRecordData{
		Title:    "Direct only",
		Target:   PrefixTarget("albums/"),
		Audience: []AudienceEntryData{{Grantee: "2KBob", Via: AudienceOriginDirect, AddedAt: 1}},
	}
	if direct.HasGroupDerivedMembers() {
		t.Error("a wholly direct audience reported group-derived members")
	}

	grouped := direct
	grouped.Audience = append(append([]AudienceEntryData(nil), direct.Audience...),
		AudienceEntryData{Grantee: "2KCarol", Via: AudienceOriginGroup, AddedAt: 2})
	if !grouped.HasGroupDerivedMembers() {
		t.Error("§3.2: an audience with a group-derived member must report it so the UI can surface " +
			"the join-side gap — a later joiner receives nothing until the share is re-authored")
	}
}

// TestShareGrants_TheDefaultOperationsAreMatchable is the arm for the
// defect that made this helper authorize nothing.
//
// ⛔ **The default was `{"tree:get", "content:get"}` in the OPERATIONS
// dimension.** `handlers` and `operations` are separate grant dimensions
// (ENTITY-CORE-PROTOCOL §3.6, which APP-CONVENTION-SHARE §1.1's table
// points at), and the operations matcher compares for equality unless the
// pattern ends `/*` — so a `handler:op` pair equals no operation that
// exists and the grant admitted nothing at all.
//
// ⭐ **It is checked against the KERNEL's matcher, not against a string**,
// because the defect was precisely a belief about what the kernel does
// with that string. An arm asserting `operations == ["get"]` would pass
// for `["tree:get"]` tomorrow if someone "restored" it.
//
// Tier: unit, against the kernel's own scope matcher.
func TestShareGrants_TheDefaultOperationsAreMatchable(t *testing.T) {
	grants, err := ShareGrants(PrefixTarget("albums/summer/"), nil)
	if err != nil {
		t.Fatalf("ShareGrants: %v", err)
	}
	if len(grants) != 1 {
		t.Fatalf("expected one grant entry, got %d", len(grants))
	}
	g := grants[0]

	// Driven through the KERNEL's own four-dimensional check, with one
	// peer-id for local and granter so PR-8 canonicalization lines the
	// bare pattern up with the bare path. The operation is the only
	// thing that varies between the two calls, so the difference
	// isolates the operations dimension whatever the others do.
	const peerID = crypto.PeerID("2KTestPeerIdentifierForScopeChecks")
	cap := types.CapabilityTokenData{Grants: grants}
	const path = "albums/summer/photo.jpg"

	if !capability.CheckPathPermission("get", path, cap, "system/tree", peerID, peerID) {
		t.Errorf("⛔ the default share grant does not admit `get` on %s: operations=%v resources=%v.\n"+
			"  A `handler:op` pair in the operations dimension authorizes NOTHING — it does not\n"+
			"  scope the handler, and this is checked through the kernel's own matcher because\n"+
			"  the defect was a belief about what the kernel does with that string.",
			path, g.Operations.Include, g.Resources.Include)
	}
	// And it must not quietly admit a write.
	if capability.CheckPathPermission("write", path, cap, "system/tree", peerID, peerID) {
		t.Errorf("the default share grant admits `write`; §1 makes handing out write an explicit "+
			"act by the caller: operations=%v", g.Operations.Include)
	}

	// A caller passing the old pair form is refused rather than silently
	// handed a dead grant.
	if _, err := ShareGrants(PrefixTarget("albums/summer/"), []string{"tree:get"}); err == nil {
		t.Error("a `handler:op` pair was accepted as an operation; it produces a grant that " +
			"admits nothing and reads like a scoping")
	}
}

// TestShareGrants_ABlobShareNamesTheBlobAndNotTheTree pins the resource
// narrowing, and the reason the old wildcard was defended.
//
// ⛔ The old code set `resource = "*"` for `system/tree` **and**
// `system/content`, with the comment *"the resource dimension cannot name
// a hash"*. `EXTENSION-CONTENT` §6.4.2 binds every ingested hash at
// `{namespace}/{hex(H)}`, which is a path like any other — so the
// sentence was false and the wildcard it justified handed out the whole
// tree from a gesture meaning *share this one blob*.
func TestShareGrants_ABlobShareNamesTheBlobAndNotTheTree(t *testing.T) {
	raw := make([]byte, 33)
	raw[1] = 0x5A
	h, err := hash.FromBytes(raw)
	if err != nil {
		t.Fatalf("construct a blob hash: %v", err)
	}

	grants, err := ShareGrants(BlobTarget(h), nil)
	if err != nil {
		t.Fatalf("ShareGrants(blob): %v", err)
	}
	g := grants[0]

	for _, r := range g.Resources.Include {
		if r == "*" {
			t.Fatalf("⛔ a blob share still grants `*`: resources=%v — that is the whole tree and "+
				"every bound hash on this peer", g.Resources.Include)
		}
	}
	want := DefaultContentNamespace + "/" + hex.EncodeToString(h.Bytes())
	if len(g.Resources.Include) != 1 || g.Resources.Include[0] != want {
		t.Errorf("blob share resource = %v, want exactly [%s] — §6.4.2's binding IS the resource",
			g.Resources.Include, want)
	}
	for _, hd := range g.Handlers.Include {
		if hd == "system/tree" {
			t.Errorf("a blob share grants `system/tree`: handlers=%v. Sharing bytes the holder "+
				"already names gives no reason to enumerate anything", g.Handlers.Include)
		}
	}

	// A blob held in another namespace: the grant must follow it, because
	// a grant naming the wrong namespace authorizes nothing and the
	// per-leaf check reports that as `not held`, never as a refusal.
	other, err := ShareGrantsInNamespace(BlobTarget(h), nil, "app/workbench/files/content/f1")
	if err != nil {
		t.Fatalf("ShareGrantsInNamespace: %v", err)
	}
	wantOther := "app/workbench/files/content/f1/" + hex.EncodeToString(h.Bytes())
	if other[0].Resources.Include[0] != wantOther {
		t.Errorf("namespaced blob share resource = %v, want [%s]",
			other[0].Resources.Include, wantOther)
	}
}
