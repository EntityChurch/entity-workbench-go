package entitysdk_test

import (
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// TestRelativeDeliverToURIIsLocal is the **adopted** form of a tripwire
// that fired, and the shape is deliberate: it was inverted, not deleted.
//
// # What it used to pin
//
// `system/delivery-spec.uri` is typed `system/tree/path`
// (`ENTITY-CORE-PROTOCOL` §3.11), and V7 §1.4 is explicit:
//
//	"URIs in protocol messages MAY be fully qualified or peer-relative.
//	 Peer-relative URIs (no `entity://` prefix) are implicitly scoped to the
//	 local peer."
//
// So `deliver_to = {uri: "system/tree", operation: "get"}` is a legal
// delivery spec naming a handler on the local peer, and the go kernel
// refused it: `protocol.Dispatcher.DeliverTokenGrant` parsed the field
// with `entity.ParseURI`, which returns `missing scheme prefix` for
// anything without `entity://`. The grant was never built, the token was
// never minted, and the dispatch came back `400 missing_deliver_token` —
// a code that names an absent credential for a caller who supplied a
// well-formed path. It cost this repo four red SDK tests and most of a
// session's diagnosis. We routed it; go fixed it (`qualifyDeliveryURI`,
// `core/protocol/deliver_token.go`) and now qualifies the URI **before**
// parsing it, with the not-another-peer guard running on the result.
//
// # Why this file still exists
//
// ⛔ **A gate deleted on a green-to-red transition is how this repo has
// twice un-adopted something it had adopted.** The old test's own
// adoption note said *delete this test*, and deleting it would have left
// the behaviour we asked for with nothing watching it: a kernel that
// regressed `qualifyDeliveryURI` would take us back to eight causes
// behind one code, with no arm naming the cause. So the tripwire is
// inverted into the positive it was always the falsifier for, and the
// thing it now pins is the fix.
//
// # The three refusal arms are part of the claim
//
// *Qualified* is not *unguarded*. A peer-relative path lands in **this**
// peer's namespace; a path naming another peer is still refused, and the
// absolute form is still honoured as written. Without those arms a
// kernel that accepted every URI unconditionally would pass the
// acceptance arm (GUIDE-CONFORMANCE §2.4a).
//
// Tier: contract test against the substrate (TESTING-STRATEGY tier 2) —
// it owns no behaviour of ours, it pins the kernel's.
func TestRelativeDeliverToURIIsLocal(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	dispatcher := ap.RawPeer().Dispatcher()
	if dispatcher == nil {
		t.Fatal("no dispatcher on the peer — the surface this gate watches has moved")
	}

	// ⭐ The adopted behaviour: schemeless, and it mints.
	relative := &types.DeliverySpec{URI: "system/tree", Operation: "get"}
	if _, err := dispatcher.DeliverTokenGrant(relative); err != nil {
		t.Fatalf("⛔ the spec-legal peer-relative deliver_to %q was refused: %v\n"+
			"V7 §1.4 scopes a schemeless URI to the local peer, and the kernel qualifies it "+
			"before parsing (qualifyDeliveryURI). If this is back to \"missing scheme prefix\", "+
			"that qualify step has regressed, and the three continuation tests in this package "+
			"will need their entity:// workaround back", relative.URI, err)
	}

	// The absolute form, unchanged — this is what the three continuation
	// tests used to have to spell out by hand.
	qualified := &types.DeliverySpec{
		URI:       "entity://" + ap.PeerID() + "/system/tree",
		Operation: "get",
	}
	if _, err := dispatcher.DeliverTokenGrant(qualified); err != nil {
		t.Fatalf("the fully-qualified form is refused (%v) — the two spellings must name the "+
			"same handler on this peer", err)
	}

	// ⛔ Refusal arm 1: another peer. The guard runs on the QUALIFIED
	// result, so this is the arm that proves qualification did not
	// quietly become "accept anything". A delivery spec that could name
	// another peer's handler would mint a token for a grant this peer
	// has no standing to give.
	foreign := &types.DeliverySpec{
		URI:       "entity://some-other-peer-entirely/system/tree",
		Operation: "get",
	}
	if _, err := dispatcher.DeliverTokenGrant(foreign); err == nil {
		t.Error("⛔ a deliver_to naming ANOTHER peer was accepted — the not-another-peer guard " +
			"must run after qualification, or a relative-path fix has opened a cross-peer hole")
	}

	// ⛔ Refusal arm 2: a path this peer serves nothing at. Kept because
	// it is what the old tripwire's fixture actually hit once the parse
	// error went away — the refusal moved from "missing scheme prefix"
	// to "no handler serves …", which is how we knew the fix had landed
	// rather than the surface having moved.
	unserved := &types.DeliverySpec{URI: "app/nothing/serves/this", Operation: "deliver"}
	_, unservedErr := dispatcher.DeliverTokenGrant(unserved)
	if unservedErr == nil {
		t.Error("a deliver_to naming a path no handler serves was accepted")
	} else if strings.Contains(unservedErr.Error(), "missing scheme prefix") {
		t.Errorf("⛔ a schemeless path is STILL being refused at the parse (%v) — the fix is "+
			"only half present: it qualifies some URIs and not others", unservedErr)
	}
}
