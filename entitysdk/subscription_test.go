package entitysdk

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// TestSubscriptionExtensionDeliversThroughDispatch confirms that
// enabling the subscription extension via PeerConfig produces a peer
// where dispatched puts fire the full reactive pipeline: emit →
// subscription engine → dispatched delivery EXECUTE → stock inbox
// handler tree-write.
//
// Step 2 acceptance test for SDK-ALIGNMENT §7.5 — proves the plumbing
// end-to-end. The ergonomic subscription bridge (step 3,
// AppPeer.Subscribe) will replace the direct-engine subscribe call
// below with a dispatched Execute that carries Included.
func TestSubscriptionExtensionDeliversThroughDispatch(t *testing.T) {
	ap, err := CreatePeer(PeerConfig{
		Extensions: ExtensionsConfig{
			Subscription: &SubscriptionConfig{},
		},
	})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	defer ap.Close()

	engine := ap.subscriptionEngine()
	if engine == nil {
		t.Fatal("subscription engine was not wired")
	}

	identity := ap.peer.Identity()
	cs := ap.peer.Store()
	kp := ap.peer.Keypair()

	// The deliver token, minted by THE PRODUCT'S OWN MINT rather than by
	// hand here.
	//
	// ⛔ **This rig used to hand-roll the mint, and a hand-rolled copy of a
	// mint goes stale silently.** It built a token of the right shape —
	// single-sig granter and grantee both this identity, `system/inbox/*`
	// × `receive` × the inbox path — and `cs.Put` both entities, but wrote
	// neither POINTER the real mint writes: the signature at its V7 §3.5
	// invariant pointer and the §5.1 issuance record.
	//
	// ⚠ **That was NOT what refused this test — measured, not assumed.**
	// Writing both pointers here changed nothing; the refusal was an unset
	// `LocalIdentityHash` on the hand-built context below. The duplication
	// is removed anyway, because the token under test should be the one the
	// product ships: a pointer the kernel starts reading tomorrow is then
	// written here by construction instead of diverging quietly. ⚠ **Do not
	// re-inline this.**
	//
	// ⭐ **And it is the RAW mint, not the subscriber one, because this rig
	// delivers to the STOCK inbox handler.** The two differ in exactly the
	// dimension that matters here: `mintSubscriberToken` scopes handlers
	// `system/inbox/*`, which `AppPeer.Subscribe` can use because it also
	// registers a per-subscription handler at `system/inbox/sdk-sub-{id}`,
	// so that is the pattern the arrival resolves. This rig registers
	// nothing, so the EXECUTE resolves the **bare** `system/inbox` — and
	// §5.4 subtree matching has no bare-prefix self-match
	// (`core/capability/check.go`, `MatchesPattern`: *"`a/b/*` matches
	// `a/b/` and everything under it but NOT the bare `a/b`"*). Handlers
	// `*` is what a deliver URI served by a stock handler needs, which is
	// why `SubscribeRawAt` mints this shape and is unaffected.
	inboxURI := "system/inbox/sdk-step2-test"
	capEntity, sigEntity, _, err := ap.mintRawDeliveryToken(inboxURI, "receive", identity.ContentHash, nil)
	if err != nil {
		t.Fatalf("mintRawDeliveryToken: %v", err)
	}
	tokenHash, err := cs.Put(capEntity)
	if err != nil {
		t.Fatalf("cs.Put(cap): %v", err)
	}

	// Subscribe directly through the engine — Executor doesn't carry
	// Included yet; the bridge (step 3) closes that gap.
	subReq := types.SubscriptionRequestData{
		DeliverTo:    types.DeliverySpec{URI: inboxURI, Operation: "receive"},
		DeliverToken: tokenHash,
	}
	subReqEntity, err := subReq.ToEntity()
	if err != nil {
		t.Fatalf("subReq ToEntity: %v", err)
	}

	resp, err := engine.HandleSubscribe(context.Background(), &handler.Request{
		Path:      "system/subscription",
		Operation: "subscribe",
		Params:    subReqEntity,
		Context: &handler.HandlerContext{
			AuthorHash:  identity.ContentHash,
			LocalPeerID: kp.PeerID(),
			Store:       cs,
			// ⭐ The caller capability, which this rig did without for as
			// long as the kernel did. As of core-go `7ef9f367`
			// (SUBSCRIPTION §13.1) `subscribe` decides a DISCLOSURE VERDICT
			// over the pattern under the caller's capability and stores
			// both, so a record can be re-decided at load — and a context
			// with no caller capability is now `500 internal_error:
			// subscribe: no caller capability in the request context`.
			//
			// ⚠ The failure that led here printed `status=500` and nothing
			// else for a day, and the diagnosis carried into a handoff as
			// *"probably a stale rig, unverified"*. The kernel had written
			// the sentence; the harness threw it away. `refusalOf` is now
			// how this file reports a status (see refusal_text_test.go).
			//
			// The peer's own owner capability is the right one for a
			// white-box call the peer makes about its own namespace: it is
			// the subscriber's own (same identity), and it is what a
			// dispatched `Subscribe` would carry here.
			CallerCapability: ap.OwnerCapability(),
			// ⭐ **The second field this rig did without for as long as the
			// kernel did, and the one that was actually refusing it.**
			// Deliver-token DRAFT 2's subscribe-time provenance check
			// (`deliverTokenProvenanceRefusal` → `capability.MintedFor`)
			// requires the token's grantee to equal this field, and its
			// FIRST clause is `grantee.IsZero()` — so an unset
			// LocalIdentityHash refuses every token, however well formed,
			// with a message about the token's chain. The dispatcher
			// populates it; a hand-built context must too.
			LocalIdentityHash: identity.ContentHash,
			LocationIndex:     ap.peer.LocationIndex(),
			Resource:          &types.ResourceTarget{Targets: []string{"workspace/data/*"}},
			Included: map[hash.Hash]entity.Entity{
				capEntity.ContentHash: capEntity,
				sigEntity.ContentHash: sigEntity,
				identity.ContentHash:  identity,
			},
		},
	})
	if err != nil || resp.Status != 200 {
		t.Fatalf("subscribe: %s (err=%v)\n"+
			"  => this call hand-builds a HandlerContext, so a refusal here is as likely to be a "+
			"stale rig as a product defect: compare against what the dispatcher populates "+
			"(CallerCapability, ServeBound) before reading it as the latter.",
			refusalOf(resp), err)
	}

	// Dispatched L1 put on a matching path. Traverses:
	//   ap.Put → system/tree handler → store.Put → emit → subscription
	//   engine's tree-event sink → pattern match → engine.Deliver →
	//   dispatcher EXECUTE to inboxURI → inbox handler writes
	//   notification at inboxURI/{uuid}.
	if _, err := ap.Put("workspace/data/article-1", "test/doc",
		map[string]interface{}{"title": "hello"}); err != nil {
		t.Fatalf("L1 Put: %v", err)
	}

	// Poll for delivery — async, up to 2 seconds.
	li := ap.peer.LocationIndex()
	deadline := time.Now().Add(2 * time.Second)
	var entries []string
	for time.Now().Before(deadline) {
		found := li.List(inboxURI + "/")
		if len(found) > 0 {
			for _, e := range found {
				entries = append(entries, e.Path)
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	if len(entries) == 0 {
		t.Fatal("no notification delivered to inbox path — dispatched pipeline broken")
	}
	if len(entries) != 1 {
		t.Errorf("got %d deliveries, want 1: %v", len(entries), entries)
	}
	if !strings.Contains(entries[0], inboxURI) {
		t.Errorf("delivery path %q does not contain inboxURI %q", entries[0], inboxURI)
	}
}
