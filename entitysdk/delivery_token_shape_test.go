package entitysdk_test

// delivery_token_shape_test.go — the SHAPE of a cross-peer delivery
// token, asserted field by field, each against the check that enforces
// it.
//
// # Why a shape test exists beside the delivery tests
//
// `TestSubscribeAt_CrossPeerNotification` and the two tree-follow tests
// already prove delivery works end to end. They are the right tests and
// they were useless for diagnosis: every one of the four defects below
// presented as *"did not receive within 5s"*, with the kernel's actual
// refusal discarded at both ends. Finding them took enabling the
// kernel's debug log by hand and reading core-go's source for the
// checks, one refusal at a time, because fixing each defect only moved
// the failure to the next one — the same timeout with a different
// cause.
//
// Four independent defects, all in one token, all latent for as long as
// the token existed: before core-go's subscription phase 2, delivery
// rode the connection's own wildcard capability and the deliver token's
// chain, grantee and scope were never verified. Phase 2 verifies them.
// `mintRawDeliveryToken` and `mintSubscriberToken` had DIFFERENT bugs,
// which is why fixing one path left the other broken.
//
// ⇒ This test asserts the token, not the delivery, so the next
// regression names the field. A failure here is a sentence; a failure in
// the delivery tests is a stopwatch.
//
// # The four properties and who checks each
//
//	grantee == the DELIVERING peer      core/protocol/outbound_authz.go
//	                                    presentedAuthorizes — grantee
//	                                    must be the local (delivering)
//	                                    peer or nothing relaxes
//	                                    Dimension 4
//	no Parent (the token is a ROOT)     same — the chain's root granter
//	                                    must be a single-sig granter
//	                                    equal to the target. A parent
//	                                    roots it at the connection cap's
//	                                    granter instead
//	handlers cover BOTH spellings       ext/subscription/handler.go
//	                                    validateDeliveryTokenScope wants
//	                                    the literal `system/inbox`;
//	                                    core/protocol/execute.go
//	                                    ScopeMatchingGrantForHandler
//	                                    wants the registered pattern
//	                                    `system/inbox/sdk-sub-{id}`
//	resources carry the absolute form   §5.4 canonicalizes
//	                                    `entity://{p}/x` as `/{p}/x`
//
// # What this does NOT claim
//
// Nothing cross-implementation. These are go's checks read in go's
// source; rust and py have their own and `validateDeliveryTokenScope`'s
// rust counterpart is cited in `SubscribeAt` as having its own matching
// rules. It also does not re-prove delivery — the delivery tests do
// that, and this test passing while they fail would mean the shape is
// right and something else is wrong, which is a useful thing to be able
// to tell.

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/peer"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// deliveryTokenFor subscribes bob→alice and returns the delivery token
// bob minted for it, read back out of bob's own content store by the
// hash the subscription recorded.
func deliveryTokenFor(t *testing.T) (tok types.CapabilityTokenData, aliceIDHash, bobIDHash hash.Hash, inboxPattern string) {
	t.Helper()

	mk := func(name string) *entitysdk.AppPeer {
		ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
			ListenAddr: "127.0.0.1:0",
			RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Cleanup(func() { _ = ap.Close() })
		return ap
	}
	alice, bob := mk("alice"), mk("bob")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)

	for _, ap := range []*entitysdk.AppPeer{alice, bob} {
		ready := make(chan struct{})
		errCh := make(chan error, 1)
		go func(p *entitysdk.AppPeer) { errCh <- p.ListenReady(ctx, ready) }(ap)
		select {
		case <-ready:
		case err := <-errCh:
			t.Fatalf("listen: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("listen timeout")
		}
	}
	if _, err := bob.Connect(ctx, alice.Addr().String()); err != nil {
		t.Fatalf("bob→alice: %v", err)
	}
	// BOTH directions, deliberately: the pool then holds two connections
	// to the same peer carrying opposite capabilities, which is the state
	// that made the old grantee derivation pick our own identity. A
	// one-way rig would pass against the bug.
	if _, err := alice.Connect(ctx, bob.Addr().String()); err != nil {
		t.Fatalf("alice→bob: %v", err)
	}

	sub, err := bob.SubscribeAt(alice.PeerID(), "shared/*", entitysdk.SubscribeOpts{})
	if err != nil {
		t.Fatalf("SubscribeAt: %v", err)
	}
	t.Cleanup(func() { _ = sub.Close() })

	// Find the token: it is the one capability token bob bound whose
	// handler scope is an inbox scope.
	var found *types.CapabilityTokenData
	for _, e := range bob.Store().List("") {
		ent, ok := bob.Store().GetByHash(e.Hash)
		if !ok || ent.Type != "system/capability/token" {
			continue
		}
		cd, derr := types.CapabilityTokenDataFromEntity(ent)
		if derr != nil || len(cd.Grants) == 0 {
			continue
		}
		for _, inc := range cd.Grants[0].Handlers.Include {
			if strings.HasPrefix(inc, "system/inbox") {
				found = &cd
			}
		}
		if found != nil {
			break
		}
	}
	if found == nil {
		t.Fatal("no delivery token found in bob's store — the subscribe path changed shape, " +
			"so this test can no longer see what it is asserting")
	}
	return *found, alice.IdentityHash(), bob.IdentityHash(), "system/inbox/sdk-sub-x"
}

func TestDeliveryToken_IsRootedHereAndGranteedToTheDeliveringPeer(t *testing.T) {
	tok, aliceIDHash, bobIDHash, _ := deliveryTokenFor(t)

	// The delivering peer is ALICE: her subscription engine dispatches
	// into bob's inbox. A token granteed to bob is refused at alice's own
	// outbound gate, before anything is sent, so the subscriber sees only
	// silence.
	if tok.Grantee != aliceIDHash {
		which := "some third value"
		if tok.Grantee == bobIDHash {
			which = "the SUBSCRIBER (bob) — the defect core-go bisected for us in -11-17-b §2"
		}
		t.Errorf("delivery token grantee is %s, want the DELIVERING peer alice (%s).\n"+
			"EXTENSION-SUBSCRIPTION §1.2: the token is A-rooted and \"A authorizes B's engine to "+
			"deliver to A's inbox\", so the grantee is B — the peer whose engine delivers.",
			which, aliceIDHash)
	}

	// Granter must be bob: we authorize routing into our OWN namespace.
	if g, single := tok.Granter.SingleHash(); !single || g != bobIDHash {
		t.Errorf("delivery token granter single=%v hash=%s, want single-sig bob (%s) — "+
			"presentedAuthorizes requires the chain root to be a SINGLE-sig granter equal "+
			"to the target", single, g, bobIDHash)
	}

	// No parent. A parent makes this a link, and the root then belongs to
	// whoever granted the connection cap.
	if tok.Parent != nil {
		t.Errorf("delivery token has Parent=%s, want none. A delivery token must be a ROOT: "+
			"presentedAuthorizes resolves the chain's root and requires its granter to be the "+
			"target. Chaining to the connection cap roots it at that cap's granter, and the "+
			"publisher then refuses to deliver with \"root capability granter is not local peer\".",
			*tok.Parent)
	}
}

func TestDeliveryToken_HandlerScopeSatisfiesBothSidesChecks(t *testing.T) {
	tok, _, _, inboxPattern := deliveryTokenFor(t)
	if len(tok.Grants) == 0 {
		t.Fatal("delivery token carries no grants")
	}
	handlers := tok.Grants[0].Handlers

	// The publisher's check is a literal `system/inbox`, with a subtree
	// entry accepted via its own base-match arm.
	if !scopeCovers(handlers.Include, "system/inbox") {
		t.Errorf("handler scope %v does not cover the bare \"system/inbox\".\n"+
			"ext/subscription/handler.go validateDeliveryTokenScope hard-codes that value, so "+
			"the PUBLISHER refuses the subscribe outright: 403 deliver_token_insufficient.",
			handlers.Include)
	}

	// The subscriber's check is the per-subscription pattern Subscribe
	// registers. A scope that covers only the bare prefix is accepted by
	// the publisher and then refused here, after the notification was sent.
	if !scopeCovers(handlers.Include, inboxPattern) {
		t.Errorf("handler scope %v does not cover a per-subscription inbox pattern like %q.\n"+
			"That is the pattern the arriving EXECUTE resolves to, and "+
			"ScopeMatchingGrantForHandler matches the scope against it — so the SUBSCRIBER "+
			"answers 403 capability_denied \"insufficient capability for handler scope\" for a "+
			"token minted to reach exactly that handler.",
			handlers.Include, inboxPattern)
	}
}

// TestDeliveryToken_ResourceScopeCarriesBothSpellings is the
// cross-implementation arm, and it is the one arm here that no
// go-to-go test can stand in for.
//
// ⛔ **An absolute-only resource scope is correct at go and REFUSED by
// rust.** Three checks read this field and they accept different
// spellings:
//
//	go, on arrival      the resource normalized to /{peer}/rest
//	go, at subscribe    three alternatives — handler path, the
//	                    deliver_to.uri as written, and the absolute
//	                    form (the third dated 2026-11-16 in its own
//	                    comment)
//	rust, at subscribe  EXACTLY ONE — the deliver_uri as written
//	                    (validate_delivery_token_scope,
//	                    extensions/subscription/src/lib.rs @ e0857af)
//
// So the scope must name BOTH the absolute form and the `entity://`
// form: the first for go's arrival check, the second for rust's
// subscribe check. Dropping either one breaks a real pairing, and
// dropping the `entity://` one breaks it **invisibly from here**,
// because every two-peer test in this repo is go-to-go.
//
// ⚠ Divergence routed, not resolved: nothing in EXTENSION-SUBSCRIPTION
// says which spelling is required, so both kernels are defensible.
func TestDeliveryToken_ResourceScopeCarriesBothSpellings(t *testing.T) {
	tok, _, _, _ := deliveryTokenFor(t)
	if len(tok.Grants) == 0 {
		t.Fatal("delivery token carries no grants")
	}
	inc := tok.Grants[0].Resources.Include

	var hasAbs, hasURI bool
	for _, r := range inc {
		switch {
		case strings.HasPrefix(r, entity.Scheme):
			hasURI = true
		case strings.HasPrefix(r, "/"):
			hasAbs = true
		default:
			t.Errorf("resource scope %q is neither absolute nor an entity:// URI — a "+
				"cross-peer delivery resource must name the peer it is in", r)
		}
	}

	if !hasAbs {
		t.Errorf("resource scope %v carries no absolute /{peer}/path entry.\n"+
			"§5.4 canonicalizes entity://{p}/x as /{p}/x, and go's ARRIVAL check compares "+
			"the scope against the normalized resource — an entity:// string matches it "+
			"neither literally, by wildcard, nor by subtree, so the subscriber answers "+
			"403 capability_denied after the notification was already sent. core-go asked "+
			"for this form by name in -11-17-b §2.", inc)
	}
	if !hasURI {
		t.Errorf("resource scope %v carries no entity:// entry.\n"+
			"core-rust's validate_delivery_token_scope compares resources against the "+
			"deliver_uri AS WRITTEN and tries no other spelling, so a go subscriber at a "+
			"RUST publisher is refused 403 deliver_token_insufficient at subscribe time. "+
			"No test in this repo can catch that — they are all go-to-go.", inc)
	}
}

// scopeCovers mirrors the matching core-go's scopeIncludes performs,
// including the arm where a trailing-`*` subtree entry also matches its
// own base — the behaviour `system/inbox/*` relies on to satisfy the
// publisher's literal `system/inbox`.
func scopeCovers(include []string, value string) bool {
	for _, inc := range include {
		if inc == "*" || inc == value {
			return true
		}
		if len(inc) > 1 && strings.HasSuffix(inc, "*") {
			prefix := inc[:len(inc)-1]
			if value == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(value, prefix) {
				return true
			}
		}
	}
	return false
}
