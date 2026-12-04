package entitysdk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// The subscription bridge (SDK-ALIGNMENT §7.3): AppPeer.Subscribe
// dispatches through system/subscription and surfaces dispatched
// notifications as a native Go channel. The bridge owns the inbox
// path + channel handler + delivery token lifecycle so callers never
// touch handler.Handler, capability tokens, or signatures.
//
// Layering: this IS the dispatched notification surface. Every event
// reaches the subscriber through a full EXECUTE dispatch — capability
// check on delivery, handler resolution, signed envelope — matching
// the cross-peer case. For same-process observation without
// capability enforcement, use Store.Watch (§7.1).
//
// Handler registration goes through AppPeer.RegisterHandler (§11.5),
// which writes the manifest, interface, and (when scoped) grant
// entities alongside the dispatch-index binding. Subscription.Close
// tears all three down via HandlerHandle.Close.

// deliveryTokenTTL is how long a minted delivery token authorizes
// deliveries for, and therefore **how long any subscription this SDK
// creates keeps working.**
//
// ⛔ **Nothing renews it.** When it passes, the publisher's deliveries
// stop being authorized and `EXTENSION-SUBSCRIPTION` §5.4 deletes the
// subscription — so every [AppPeer.Watch], [AppPeer.SubscribeAt] and
// folder sync built on them stops after this long. The subscriber is
// not told: a delivery that is no longer authorized is refused at the
// publisher and the only thing that reaches this side is the absence of
// events. **`SDK-OPERATIONS` §6.1 forbids a watch dropping silently**,
// so the silence is the defect and not the duration.
//
// ⚠ **Renewal is not buildable here yet, and the reason is an address.**
// §5.3 keys a renewal on (subscriber, pattern, deliver_uri), and this
// SDK's deliver_uri is a per-subscription inbox — `system/inbox/sdk-sub-{random}`
// — whose id is new at every restart, so the key can never match a
// prior subscription's. Arch owns the spelling the inbox must have
// (`A-19e-7`) and routed that reasoning in
// `ROUTING-2026-11-19-h-entity-workbench-go-every-sdk-subscription-dies-at-24-hours-and-the-spec-never-said-how-long-one-lives`
// with *"do not build renewal on the per-subscription inbox."*
//
// ⇒ **What this SDK does until then is make the stop observable**:
// [Subscription.DeliveryExpiresAt] and [RawSubscription.DeliveryExpiresAt]
// say when it happens, [Subscription.Done] fires when it does, and the
// event log records it. That is the half of §6.1 that can be kept
// without the spec sentence.
//
// ⚠ **A `var` and not a `const`, so that a test can compress it.** A
// gate on behaviour that only happens after a day is a gate nobody
// runs; `subscription_expiry_test.go` sets this to milliseconds, which
// is the only way the stop is exercised at all. It is not a knob and
// nothing outside tests assigns it — the value a caller is shown comes
// from the token, not from reading this.
var deliveryTokenTTL = 24 * time.Hour

// Subscription is an active dispatched subscription. Events arrive on
// the channel returned by Events(). Close to unsubscribe and tear
// down the per-subscription inbox.
//
// ⚠ **It stops delivering at [Subscription.DeliveryExpiresAt]** — see
// [deliveryTokenTTL]. Select on [Subscription.Done] beside
// [Subscription.Events] if the consumer needs to know.
type Subscription struct {
	id         string
	subID      string // engine-assigned subscription ID
	pattern    string
	inboxPath  string
	remotePeer string // empty = local; non-empty = subscription stored on this peer
	events     chan ChangeEvent
	ap         *AppPeer
	ch         *channelInboxHandler
	handle     *HandlerHandle

	// deliveryExpiresAt is when this subscription's delivery token stops
	// authorizing deliveries. Carried rather than recomputed so that the
	// value a caller is shown is the one that was signed.
	deliveryExpiresAt time.Time

	// expired is closed when deliveryExpiresAt passes, by expiryTimer.
	// Closed by Close too, so a consumer selecting on it is woken either
	// way and must not read "closed" as "expired" — ask
	// Subscription.Expired, which compares the clock.
	expired     chan struct{}
	expiryTimer *time.Timer

	mu     sync.Mutex
	closed bool
}

// RemotePeer returns the peer-id whose namespace this subscription
// observes. Empty string for local subscriptions.
func (s *Subscription) RemotePeer() string { return s.remotePeer }

// RawSubscription represents an active subscription whose
// notifications dispatch to a caller-supplied delivery URI rather
// than the SDK's Go-channel inbox. Used to compose subscription +
// continuation chains where the deliveries land at an inbox path
// that already has a continuation entity bound.
//
// Close dispatches unsubscribe at the (possibly remote) subscription
// handler. The caller is responsible for tearing down the
// continuation entities that consume the deliveries.
//
// ⚠ **It stops delivering at [RawSubscription.DeliveryExpiresAt]** — see
// [deliveryTokenTTL]. There is no channel to signal on here: this form
// delivers to a continuation, not to Go code, so a caller that needs to
// act on the stop has to hold the time and check it. `workbench`'s
// folder sync is that caller.
type RawSubscription struct {
	ap         *AppPeer
	subID      string
	pattern    string
	deliverURI string
	remotePeer string

	// deliveryExpiresAt is when the delivery token stops authorizing
	// deliveries. See Subscription.deliveryExpiresAt.
	deliveryExpiresAt time.Time
}

// DeliveryExpiresAt is when this subscription's delivery token stops
// authorizing deliveries — after which notifications are refused at the
// publisher and nothing arrives. See [deliveryTokenTTL] for why nothing
// renews it yet.
func (rs *RawSubscription) DeliveryExpiresAt() time.Time {
	if rs == nil {
		return time.Time{}
	}
	return rs.deliveryExpiresAt
}

// ID returns the engine-assigned subscription ID.
func (rs *RawSubscription) ID() string { return rs.subID }

// Pattern returns the subscription pattern.
func (rs *RawSubscription) Pattern() string { return rs.pattern }

// DeliverURI returns the URI deliveries are dispatched to.
func (rs *RawSubscription) DeliverURI() string { return rs.deliverURI }

// RemotePeer returns the peer-id whose subscription registry holds
// this subscription. Empty string for local-only subscriptions.
func (rs *RawSubscription) RemotePeer() string { return rs.remotePeer }

// Close dispatches unsubscribe at the (possibly remote) subscription
// handler. Safe to call more than once.
func (rs *RawSubscription) Close() error {
	if rs == nil || rs.subID == "" {
		return nil
	}
	cancelReq := types.SubscriptionCancelData{SubscriptionID: rs.subID}
	cancelEntity, err := cancelReq.ToEntity()
	if err != nil {
		return err
	}
	subURI := "system/subscription"
	if rs.remotePeer != "" && rs.remotePeer != rs.ap.PeerID() {
		subURI = extPeerURI(rs.ap.PeerID(), rs.remotePeer, "system/subscription")
	}
	_, err = rs.ap.executor.ExecuteWithParams(subURI, "unsubscribe", cancelEntity)
	return err
}

// SubscribeRawAt subscribes to pattern on peerID's namespace and
// configures notifications to dispatch to the caller-supplied
// deliverURI + deliverOp. Unlike Subscribe/SubscribeAt, this does
// *not* register a Go-channel inbox handler — the caller is
// responsible for ensuring deliverURI has a handler (typically a
// continuation entity bound at the path).
//
// When peerID equals the local peer, the subscription is stored
// locally; otherwise the cross-peer dispatch path with Extras-
// carried deliver_token applies (see SubscribeAt).
//
// Returns a RawSubscription whose Close cancels the subscription at
// the (possibly remote) registry.
func (a *AppPeer) SubscribeRawAt(peerID, pattern, deliverURI, deliverOp string, opts SubscribeOpts) (*RawSubscription, error) {
	if a.subEngine == nil {
		return nil, NewError(500, "subscription_disabled",
			"enable PeerConfig.Extensions.Subscription to use Subscribe")
	}
	if pattern == "" {
		return nil, NewError(400, "invalid_pattern", "pattern is empty")
	}
	if peerID == "" {
		return nil, NewError(400, "invalid_peer_id", "peerID is empty")
	}
	if deliverURI == "" || deliverOp == "" {
		return nil, NewError(400, "invalid_delivery", "deliverURI + deliverOp are required")
	}
	if verr := validateEvents(opts.Events); verr != nil {
		return nil, verr
	}

	// Mint a delivery token authorizing the subscription engine to
	// dispatch deliverOp at deliverURI. The cap's resource scope must
	// cover deliverURI; we use a per-call scope rather than a
	// wildcard so the token is least-privilege.
	//
	// ⛔ **The grantee is the DELIVERING peer, not us, and getting that
	// wrong is what took two suites red for six days.** This function
	// minted granter=grantee=self; `SubscribeAt` five hundred lines
	// below has carried the correct recipe all along, and this path
	// simply never adopted it. EXTENSION-SUBSCRIPTION §1.2 is explicit —
	// the deliver_token is A-rooted and *"A authorizes B's engine to
	// deliver to A's inbox"*, so the grantee is B, the peer whose engine
	// does the delivering. It worked anyway until core-go's subscription
	// phase 2 (`15e164de`) routed delivery through
	// `DispatchLocalEnvelopePresenting`, which refuses at the publisher,
	// before sending, when the presented token does not name the
	// delivering peer as grantee: *"the deliver_token does not name this
	// peer as grantee."* Delivery used to ride the connection's
	// capability, and that is the bypass phase 2 closed.
	//
	// The symptom was 0/50 leaves arriving with no refusal visible at
	// either end, because the refusal happens before anything is sent —
	// core-go bisected it for us (their `-11-17-b` §2, `A-G7`).
	// ⚠ **The grantee changes and the PARENT deliberately does not.**
	// `SubscribeAt` also sets `Parent` to the connection cap, for
	// validate-peer's cross-impl recipe. That is wrong here and was
	// measured wrong: a token with a parent is a LINK, so it needs its
	// whole chain resolvable in `included` — and this call's `included`
	// carries the cap, its signature and our identity, not the connection
	// cap. It also stops being a root, which is what core -K requires an
	// issuance record for. A root with no parent is the shape core-go's
	// §3 note assumes when it says this mint *"signs with bob's key
	// outside any operation of bob's, so nothing records it."*
	granteeHash := a.peer.Identity().ContentHash // local subscription: we deliver to ourselves
	if peerID != a.PeerID() {
		remoteHash, gerr := deliveryGranteeHash(peerID)
		if gerr != nil {
			return nil, WrapError(500, "grantee_underivable",
				"name the delivering peer as the delivery token's grantee", gerr)
		}
		granteeHash = remoteHash
	}
	capEntity, sigEntity, deliveryExpiresAt, err := a.mintRawDeliveryToken(deliverURI, deliverOp, granteeHash, nil)
	if err != nil {
		return nil, WrapError(500, "token_mint_failed", "mint delivery token", err)
	}
	cs := a.peer.Store()
	capHash, cerr := cs.Put(capEntity)
	if cerr != nil {
		return nil, WrapError(500, "store_failed", "store delivery token", cerr)
	}
	if _, serr := cs.Put(sigEntity); serr != nil {
		return nil, WrapError(500, "store_failed", "store delivery token sig", serr)
	}

	subscriptionHandlerURI := "system/subscription"
	if peerID != a.PeerID() {
		subscriptionHandlerURI = extPeerURI(a.PeerID(), peerID, "system/subscription")
	}

	subReq := types.SubscriptionRequestData{
		DeliverTo:      types.DeliverySpec{URI: deliverURI, Operation: deliverOp},
		DeliverToken:   capHash,
		IncludePayload: opts.IncludePayload,
		Limits:         opts.Limits,
	}
	if len(opts.Events) > 0 {
		subReq.Events = opts.Events
	}
	paramsEnt, perr := subReq.ToEntity()
	if perr != nil {
		return nil, WrapError(500, "request_build_failed", "build subscribe request", perr)
	}

	identity := a.peer.Identity()
	resp, derr := a.executor.ExecuteWithIncluded(
		subscriptionHandlerURI,
		"subscribe",
		paramsEnt,
		&types.ResourceTarget{Targets: []string{pattern}},
		map[hash.Hash]entity.Entity{
			capEntity.ContentHash: capEntity,
			sigEntity.ContentHash: sigEntity,
			identity.ContentHash:  identity,
		},
	)
	if derr != nil {
		return nil, derr
	}

	var subID string
	var result map[string]interface{}
	if err := ecf.Decode(resp.Data, &result); err == nil {
		if v, ok := result["subscription_id"].(string); ok {
			subID = v
		}
	}

	if a.eventLog != nil {
		a.eventLog.Appendf("subscribe(raw) %s at %s → deliveries authorized until %s",
			pattern, deliverURI, deliveryExpiresAt.Format(time.RFC3339))
	}

	return &RawSubscription{
		ap:                a,
		subID:             subID,
		pattern:           pattern,
		deliverURI:        deliverURI,
		remotePeer:        peerID,
		deliveryExpiresAt: deliveryExpiresAt,
	}, nil
}

// mintRawDeliveryToken builds a delivery token scoped to a specific
// deliverURI + operation (least-privilege variant of
// mintSubscriberToken). Granter = local identity — we authorize routing
// into our own namespace. The grantee is the DELIVERING peer, supplied
// by the caller: see the long note at SubscribeRawAt's mint call for
// why self is wrong there and what it cost.
//
// parentCapHash makes the delegation explicit for the cross-peer case
// (the connection cap the remote conferred), matching what
// mintSubscriberToken does. When it is nil the token is a ROOT this peer
// signed, which is what makes the issuance record below necessary.
func (a *AppPeer) mintRawDeliveryToken(deliverURI, operation string,
	granteeHash hash.Hash, parentCapHash *hash.Hash) (entity.Entity, entity.Entity, time.Time, error) {

	identity := a.peer.Identity()
	kp := a.peer.Keypair()

	mintedAt := time.Now()
	now := uint64(mintedAt.UnixMilli())
	expiresAt := mintedAt.Add(deliveryTokenTTL)
	expires := uint64(expiresAt.UnixMilli())
	capData := types.CapabilityTokenData{
		Grants: []types.GrantEntry{
			{
				Handlers:   types.CapabilityScope{Include: []string{"*"}},
				Resources:  types.CapabilityScope{Include: deliveryResourceScope(deliverURI)},
				Operations: types.CapabilityScope{Include: []string{operation}},
			},
		},
		Granter:   types.SingleSigGranter(identity.ContentHash),
		Grantee:   granteeHash,
		Parent:    parentCapHash,
		CreatedAt: now,
		ExpiresAt: &expires,
	}
	capEntity, err := capData.ToEntity()
	if err != nil {
		return entity.Entity{}, entity.Entity{}, time.Time{}, fmt.Errorf("cap entity: %w", err)
	}
	sig := kp.Sign(capEntity.ContentHash.Bytes())
	sigEntity, err := types.SignatureData{
		Target:    capEntity.ContentHash,
		Signer:    identity.ContentHash,
		Signature: sig,
	}.ToEntity()
	if err != nil {
		return entity.Entity{}, entity.Entity{}, time.Time{}, fmt.Errorf("sig entity: %w", err)
	}
	// ⛔ **Record the issuance, or this peer refuses every delivery made
	// under the token it just signed.** core post-0.8.3.33 -K: a root a
	// peer signs is honored only while that peer holds its own record of
	// having issued it, a binding at `system/capability/issued/{hex(h)}`
	// written before the root leaves the peer; with no record the chain
	// is refused `403 capability_denied`. Before -K the token was its own
	// evidence, so a peer that kept its key and lost its tree re-admitted
	// every root it had ever issued, revoked ones included.
	//
	// This mint signs with the local key outside any operation of the
	// local peer's, so nothing else records it — core-go flagged exactly
	// this call site to us in their `-11-17-b` §3, and noted it holds
	// *even after* the grantee fix above.
	//
	// ⛔ **And the signature is bound at its §3.5 invariant pointer below,
	// for the reason spelled out in `mintSubscriberToken`**: under
	// deliver-token DRAFT 2 the delivery side bundles this token's chain
	// off the pointer, and the `included` road this mint used to rely on
	// is not read there.
	//
	// Only a root is recorded: `RecordIssuance` refuses a token that has
	// a parent, because what a chain needs recorded is its root, and in
	// the cross-peer case that root is the connection cap the remote
	// issued and records at its own seat. Now that this mint carries a
	// parent for the cross-peer case, that branch is a CHILD and must not
	// be recorded — recording it unconditionally refuses every cross-peer
	// subscribe at the mint, which is how this condition was found.
	if err := keepSignature(a.peer, capEntity.ContentHash, sigEntity); err != nil {
		return entity.Entity{}, entity.Entity{}, time.Time{}, err
	}
	if parentCapHash == nil {
		if err := recordRootIssuance(a.peer, capEntity); err != nil {
			return entity.Entity{}, entity.Entity{}, time.Time{}, err
		}
	}
	return capEntity, sigEntity, expiresAt, nil
}

// SubscribeOpts controls optional subscription parameters. The zero
// value omits a Limits field on the subscription request — the
// server applies its own defaults per EXTENSION-SUBSCRIPTION §2.4
// (the spec leaves server defaults implementation-defined; impls
// observed to disagree). Pass an explicit Limits to express the
// subscriber's intent, but note the server MAY tighten further (it
// MUST NOT relax) — a permissive Limits sent to an impl with
// restrictive server defaults still caps at the server's value.
// The EXTENSION-SUBSCRIPTION §3 `events` vocabulary — the complete,
// closed set. The spec pins both the enum ("created", "updated",
// "deleted") and the absent-field default (all three); core-go's
// engine emits exactly these strings (`ext/subscription/engine.go`)
// and its handler applies the same default (`handler.go`).
//
// Named here rather than spelled inline because the SDK validates
// against them: an unknown value used to pass through to the wire,
// where it silently matched no event and produced a subscription that
// delivered nothing. A typo is a caller bug, and it should surface as
// a 400 at the call, not as silence at runtime.
const (
	EventCreated = "created"
	EventUpdated = "updated"
	EventDeleted = "deleted"
)

type SubscribeOpts struct {
	// Events filters which event types to deliver. Leave empty for
	// all three (EventCreated, EventUpdated, EventDeleted). Any other
	// value is rejected with 400 invalid_events.
	Events []string

	// IncludePayload opts in to entity bundling in the delivery
	// envelope's Included map per EXTENSION-SUBSCRIPTION v3.14 §4.2.
	// When true, the engine attaches the changed entity at notif.Hash
	// to the delivery so the receiving handler can read it from
	// hctx.Included without a follow-up cross-peer GET. Essential for
	// Stage 3 cross-peer chains where the receiver needs the file
	// entity to decide what blob to fetch.
	IncludePayload bool

	// Limits sets the subscription's resource limits per
	// EXTENSION-SUBSCRIPTION §2.4. nil omits the limits field
	// entirely — server applies its own defaults. Non-nil expresses
	// the subscriber's intent; per §2.4 "If the subscriber requests
	// limits, the server MAY apply stricter limits but MUST NOT
	// apply more permissive ones." Set RateLimit to a high value
	// (e.g. 1_000_000) when probing substrate throughput on impls
	// that apply restrictive defaults (Python's hardcoded 60/min);
	// the server still caps at its own default, but the request
	// expresses workbench-side intent and is min'd with server
	// values rather than treated as opt-out.
	Limits *types.SubscriptionLimitsData
}

// validateEvents rejects any value outside the §3 vocabulary. Empty
// is valid and means "all three" — the wire omits the field and the
// server applies the default, so we must not substitute the full set
// here (an explicit list and an absent field are different requests
// once a server tightens its own default).
//
// Duplicates are permitted: they are redundant, not ambiguous, and
// the engine matches by membership.
func validateEvents(events []string) *Error {
	for _, e := range events {
		switch e {
		case EventCreated, EventUpdated, EventDeleted:
		default:
			return NewError(400, "invalid_events",
				fmt.Sprintf("events[%q] is not one of %q, %q, %q (EXTENSION-SUBSCRIPTION §3)",
					e, EventCreated, EventUpdated, EventDeleted))
		}
	}
	return nil
}

// Events returns the read-only event channel. It is closed after
// Close is called.
func (s *Subscription) Events() <-chan ChangeEvent { return s.events }

// Pattern returns the pattern this subscription was created with.
func (s *Subscription) Pattern() string { return s.pattern }

// ID returns the engine-assigned subscription ID.
func (s *Subscription) ID() string { return s.subID }

// Close dispatches unsubscribe, tears down the per-subscription
// handler registration (dispatch index + tree entries), and closes
// the event channel. Safe to call more than once.
func (s *Subscription) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	timer := s.expiryTimer
	s.mu.Unlock()

	// Stop the expiry timer before anything else: past this point the
	// subscription is gone on purpose, and a timer firing afterwards
	// would log a STOPPED line for a subscription the caller ended
	// itself. Its `closed` check covers the race; stopping it means the
	// usual case never relies on that.
	if timer != nil {
		timer.Stop()
	}
	// Wake anyone selecting on Done(). They are told the subscription
	// stopped, not why — Expired() answers that, and it is false here.
	s.closeExpired()

	// Stop feeding the channel first so in-flight deliveries don't
	// panic-write on a closed channel. The engine may still be
	// processing an event for this subscription as we unsubscribe.
	s.ch.close()

	// Dispatch unsubscribe. Subscriber ownership check uses
	// hctx.AuthorHash, which matches because the SDK dispatches as
	// the local peer identity. For cross-peer subscriptions the
	// unsubscribe targets the remote subscription handler.
	// ⛔⭐ **The unsubscribe's error is CAPTURED and returned, and it used to
	// be discarded — which disarmed the only instrument that could see a
	// refused cancel.**
	//
	// This function has always declared `error` and always returned `nil`.
	// Both results of the dispatch below were `_`, so *the granter refused
	// us* and *the subscription is gone* were the same answer to every
	// caller — including `workbench.FolderFollow.Stop`, whose error
	// `shellcmd.cmdFolderUnfollow` renders as *"the subscription could not be
	// cancelled at <alias>"*. **That note could never fire**, so it read as a
	// safety net and was dead code for the authorization case.
	//
	// What it hid, found 2026-11-28 by `entity-browser-rust` reading our
	// grant's text against the subscription manifest: `FolderFollowerGrants`
	// named the operations `subscribe, cancel`, where the kernel dispatches
	// `subscribe` and **`unsubscribe`** (`cancel` is the input TYPE's name).
	// So every follower's cancel was refused `403`, at both seats, for as
	// long as the grant existed, and left a subscription running at the
	// granter. **Fixing the grant without this change would have left the
	// tripwire disarmed for the next one.**
	//
	// ⚠ **The teardown below is unconditional and stays that way.** The error
	// is held and returned at the very end, after the handler registration,
	// the restoration sidecar and the channels are all torn down — a remote
	// that refuses, or one that is simply switched off, must never leave
	// local state half-closed. ⇒ **A non-nil return from `Close` means *the
	// remote still thinks it is subscribed*, never *this handle is still
	// live*.** Callers that ignore it are not wrong; they are choosing the
	// local half, which is what every shutdown path wants.
	var cancelErr error
	if s.subID != "" {
		cancelReq := types.SubscriptionCancelData{SubscriptionID: s.subID}
		cancelEntity, err := cancelReq.ToEntity()
		if err != nil {
			cancelErr = fmt.Errorf("encode unsubscribe for %s: %w", s.subID, err)
		} else {
			subURI := "system/subscription"
			if s.remotePeer != "" && s.remotePeer != s.ap.PeerID() {
				subURI = extPeerURI(s.ap.PeerID(), s.remotePeer, "system/subscription")
			}
			if _, err := s.ap.executor.ExecuteWithParams(
				subURI, "unsubscribe", cancelEntity,
			); err != nil {
				cancelErr = fmt.Errorf("unsubscribe %s at %s: %w", s.subID, subURI, err)
			}
		}
	}

	// Tear down the inbox handler registration. HandlerHandle.Close
	// unregisters the dispatch index entry (§11.5.2) then removes
	// the tree entries (interface + handler + grant-if-present) in
	// reverse write order.
	_ = s.handle.Close()

	// Remove the SDK's restoration-tracking sidecar so an explicitly
	// cancelled subscription doesn't auto-restore on next restart.
	// Only meaningful for cross-peer subscriptions (no sidecar exists
	// for local subs).
	if s.remotePeer != "" && s.remotePeer != s.ap.PeerID() {
		s.ap.removeSubscriptionTracking(s.id)
	}

	close(s.events)
	return cancelErr
}

// Watch is the SDK-OPERATIONS §6.1 simple form: subscribe to all
// event types on pattern with a zero-config SubscribeOpts, returning
// the same Subscription handle. Use Subscribe directly when you need
// event-type filtering or future limits knobs.
//
// Both routes land in the same dispatched bridge (§7.3) — events
// arrive through full EXECUTE dispatch, not raw-sink fanout.
func (a *AppPeer) Watch(pattern string) (*Subscription, error) {
	return a.Subscribe(pattern, SubscribeOpts{})
}

// Subscribe registers for dispatched change notifications matching
// pattern on the local peer's namespace. Returns a Subscription whose
// Events() channel receives each matched event.
//
// Pattern forms per SDK-OPERATIONS §6.1:
//
//   - exact:  "knowledge/articles/intro"
//   - prefix: "knowledge/articles/*"
//
// Peer-relative patterns resolve to the local peer namespace.
//
// Requires PeerConfig.Extensions.Subscription to be enabled; returns
// a 500 subscription_disabled Error otherwise.
//
// For subscriptions on a remote peer's namespace, use SubscribeAt.
func (a *AppPeer) Subscribe(pattern string, opts SubscribeOpts) (*Subscription, error) {
	return a.SubscribeAt(a.PeerID(), pattern, opts)
}

// SubscribeAt subscribes to pattern on the peerID peer's namespace.
// When peerID equals the local peer, behaves identically to Subscribe.
// Otherwise the subscription entity is stored on the remote peer and
// its subscription engine dispatches notifications back to a local
// inbox handler at entity://{localID}/system/inbox/sdk-sub-{id}.
//
// The delivery token is rooted at the local peer (the inbox owner)
// and authorizes the "receive" operation on the inbox path; the
// remote subscription engine carries the token when dispatching back.
//
// Cross-peer subscribe requires:
//   - A connection to peerID (established via AppPeer.Connect).
//   - The remote to accept the local peer's inbound dispatches.
//     With OpenAccessGrants on the remote, no further setup is needed.
//
// Returns the same Subscription type as Subscribe; Close tears down
// the inbox handler locally and dispatches unsubscribe at the remote.
func (a *AppPeer) SubscribeAt(peerID, pattern string, opts SubscribeOpts) (*Subscription, error) {
	if a.subEngine == nil {
		return nil, NewError(500, "subscription_disabled",
			"enable PeerConfig.Extensions.Subscription to use Subscribe")
	}
	if pattern == "" {
		return nil, NewError(400, "invalid_pattern", "pattern is empty")
	}
	if peerID == "" {
		return nil, NewError(400, "invalid_peer_id", "peerID is empty")
	}
	if verr := validateEvents(opts.Events); verr != nil {
		return nil, verr
	}

	id, err := randomID()
	if err != nil {
		return nil, WrapError(500, "rand_failed", "generate subscription id", err)
	}
	inboxPath := "system/inbox/sdk-sub-" + id
	events := make(chan ChangeEvent, 64)
	ch := &channelInboxHandler{out: events}

	// Inbox handler ALWAYS lives on the local peer — the deliveries
	// come back to us regardless of where the subscription entity is
	// stored. RegisterHandler writes interface + handler + dispatch
	// index entries atomically with compensation on partial failure.
	handle, err := a.RegisterHandler(HandlerSpec{
		Pattern: inboxPath,
		Name:    "sdk-inbox-channel",
		Operations: map[string]types.HandlerOperationSpec{
			"receive": {InputType: "primitive/any"},
		},
	}, ch.Handle)
	if err != nil {
		return nil, err
	}

	// Compute the delivery URI and identify the grantee BEFORE minting
	// the token: the token's resources scope must match the request's
	// deliver_uri string exactly under cross-peer subscribe, and the
	// grantee must be the remote peer's identity (the deliverer). For
	// local subscriptions both collapse onto self.
	//
	// Why the resources field must be the qualified URI under cross-peer:
	// the remote's subscription engine (Rust per
	// extensions/subscription/src/lib.rs:791 validate_delivery_token_scope)
	// checks token.resources.include against the request's deliver_uri
	// by literal/wildcard/subtree match. A bare inbox path does not
	// match an entity:// URI; the token reads as scope-insufficient.
	deliverURI := inboxPath
	subscriptionHandlerURI := "system/subscription"
	granteeHash := a.peer.Identity().ContentHash // local subscription: we deliver to ourselves
	if peerID != a.PeerID() {
		deliverURI = fmt.Sprintf("entity://%s/%s", a.PeerID(), inboxPath)
		subscriptionHandlerURI = extPeerURI(a.PeerID(), peerID, "system/subscription")
		remoteHash, gerr := deliveryGranteeHash(peerID)
		if gerr != nil {
			_ = handle.Close()
			return nil, WrapError(500, "grantee_underivable",
				"name the delivering peer as the delivery token's grantee", gerr)
		}
		granteeHash = remoteHash
	}

	// Delivery token: granter=local peer (we authorize routing into our
	// own inbox); grantee=the deliverer (us for local, the remote peer
	// for cross-peer).
	//
	// ⛔ **No Parent, and the comment this replaces said the opposite.**
	// It read: *"Cross-peer also sets Parent=connectionCapHash to make
	// the delegation chain explicit per validate-peer's recipe
	// (forward-compat for SB1 chain-walk + Python verifier)."* A parent
	// makes this token a LINK, and `presentedAuthorizes` requires the
	// chain's **root** to be a single-sig granter equal to the target —
	// us. Chaining to the connection cap roots the token at whoever
	// granted that cap, so the publisher's own outbound gate refuses to
	// deliver and the subscriber waits forever. Measured: every
	// cross-peer subscription delivered 0 of N until this became nil.
	capEntity, sigEntity, deliveryExpiresAt, err := a.mintSubscriberToken(deliverURI, granteeHash, nil)
	if err != nil {
		_ = handle.Close()
		return nil, WrapError(500, "token_mint_failed", "mint delivery token", err)
	}

	cs := a.peer.Store()
	capHash, cerr := cs.Put(capEntity)
	if cerr != nil {
		_ = handle.Close()
		return nil, WrapError(500, "store_failed", "store delivery token", cerr)
	}
	if _, serr := cs.Put(sigEntity); serr != nil {
		_ = handle.Close()
		return nil, WrapError(500, "store_failed", "store delivery token sig", serr)
	}

	subReq := types.SubscriptionRequestData{
		DeliverTo:      types.DeliverySpec{URI: deliverURI, Operation: "receive"},
		DeliverToken:   capHash,
		IncludePayload: opts.IncludePayload,
		Limits:         opts.Limits,
	}
	if len(opts.Events) > 0 {
		subReq.Events = opts.Events
	}
	paramsEnt, perr := subReq.ToEntity()
	if perr != nil {
		_ = handle.Close()
		return nil, WrapError(500, "request_build_failed", "build subscribe request", perr)
	}

	identity := a.peer.Identity()
	resp, derr := a.executor.ExecuteWithIncluded(
		subscriptionHandlerURI,
		"subscribe",
		paramsEnt,
		&types.ResourceTarget{Targets: []string{pattern}},
		map[hash.Hash]entity.Entity{
			capEntity.ContentHash: capEntity,
			sigEntity.ContentHash: sigEntity,
			identity.ContentHash:  identity,
		},
	)
	if derr != nil {
		_ = handle.Close()
		return nil, derr
	}

	var subID string
	var result map[string]interface{}
	if err := ecf.Decode(resp.Data, &result); err == nil {
		if v, ok := result["subscription_id"].(string); ok {
			subID = v
		}
	}

	// Persist restoration-tracking sidecar for cross-peer subs so
	// RestorePriorSubscriptions can re-issue after process restart
	// per EXTENSION-SUBSCRIPTION v3.15 §5.7. Failures are non-fatal:
	// the subscription itself is alive; restoration just won't fire
	// for this entry. Tracking is a no-op for local subscriptions.
	if peerID != a.PeerID() {
		// Tracking is best-effort; failure to persist the sidecar does
		// not invalidate the live subscription. RestorePriorSubscriptions
		// just won't see this entry on next restart.
		_ = a.writeSubscriptionTracking(id, peerID, pattern, opts)
	}

	sub := &Subscription{
		id:                id,
		subID:             subID,
		pattern:           pattern,
		inboxPath:         inboxPath,
		events:            events,
		ap:                a,
		ch:                ch,
		handle:            handle,
		remotePeer:        peerID,
		deliveryExpiresAt: deliveryExpiresAt,
		expired:           make(chan struct{}),
	}

	// Make the stop observable. The timer is the whole of it: at expiry
	// the publisher's deliveries stop being authorized, and without this
	// the only thing that reaches this side is that events stop arriving.
	//
	// ⚠ The timer does NOT close the event channel. A closed channel is
	// indistinguishable from Close() to a ranging consumer, so it would
	// report the stop by making it look like a clean shutdown — which is
	// the silence wearing a different hat. `expired` is a separate
	// signal, and `events` stays open and empty.
	if until := time.Until(deliveryExpiresAt); until > 0 {
		sub.expiryTimer = time.AfterFunc(until, func() {
			sub.mu.Lock()
			already := sub.closed
			sub.mu.Unlock()
			if already {
				return
			}
			// Guarded: this runs on a timer goroutine, where a nil
			// dereference takes the host's process down rather than
			// failing one call.
			if a.eventLog != nil {
				a.eventLog.Appendf(
					"subscription %s (%s) STOPPED: its delivery token expired at %s and nothing renews it "+
						"— no further events will arrive; re-subscribe to resume",
					sub.id, pattern, deliveryExpiresAt.Format(time.RFC3339))
			}
			sub.closeExpired()
		})
	}

	if a.eventLog != nil {
		a.eventLog.Appendf("subscribe %s → deliveries authorized until %s",
			pattern, deliveryExpiresAt.Format(time.RFC3339))
	}

	return sub, nil
}

// closeExpired closes the expired channel exactly once. Both the expiry
// timer and Close reach it.
func (s *Subscription) closeExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.expired:
	default:
		close(s.expired)
	}
}

// DeliveryExpiresAt is when this subscription's delivery token stops
// authorizing deliveries. Past it, notifications are refused at the
// publisher and nothing arrives here. See [deliveryTokenTTL] for why
// nothing renews it yet.
func (s *Subscription) DeliveryExpiresAt() time.Time {
	if s == nil {
		return time.Time{}
	}
	return s.deliveryExpiresAt
}

// Done is closed when this subscription stops delivering — either
// because its delivery token expired or because [Subscription.Close] was
// called. **It does not distinguish the two**; ask [Subscription.Expired]
// for that, because a consumer that treats an expiry as its own clean
// shutdown is back to the silence this exists to remove.
//
// Select on it beside [Subscription.Events]:
//
//	select {
//	case ev := <-sub.Events():
//	        …
//	case <-sub.Done():
//	        if sub.Expired() { /* re-subscribe, or tell the person */ }
//	}
func (s *Subscription) Done() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.expired
}

// Expired reports whether the delivery token's lifetime has passed. It
// compares the clock rather than sampling a flag, so it is correct for a
// caller that never selected on [Subscription.Done] — including one that
// was asleep, or a process that restored this subscription and is asking
// before the timer would next fire.
func (s *Subscription) Expired() bool {
	if s == nil || s.deliveryExpiresAt.IsZero() {
		return false
	}
	return !time.Now().Before(s.deliveryExpiresAt)
}

// mintSubscriberToken builds a capability token + signature authorizing
// "receive" on the per-subscription delivery URI. Caller computes the
// deliverURI shape (bare inbox path for local; entity:// URI for
// cross-peer) and the grantee (self for local; remote peer's identity
// hash for cross-peer). parentCapHash is the connection cap's hash for
// cross-peer forward-compat (SB1 chain-walk); nil for local.
//
// Handlers.Include is "system/inbox" (handler name, not a path pattern)
// matching validate-peer's recipe and what both Rust and Python
// verifiers expect.
// The third return is the expiry that was signed, so a caller holds the
// value in the token rather than recomputing the sum and hoping it
// matches. See [deliveryTokenTTL].
func (a *AppPeer) mintSubscriberToken(deliverURI string, granteeHash hash.Hash, parentCapHash *hash.Hash) (entity.Entity, entity.Entity, time.Time, error) {
	identity := a.peer.Identity()
	kp := a.peer.Keypair()

	mintedAt := time.Now()
	now := uint64(mintedAt.UnixMilli())
	expiresAt := mintedAt.Add(deliveryTokenTTL)
	expires := uint64(expiresAt.UnixMilli())
	capData := types.CapabilityTokenData{
		Grants: []types.GrantEntry{
			{
				// ⛔ **`system/inbox/*`, and the trailing `/*` is the whole
				// point: TWO checks read this scope and they want different
				// strings.** It was `system/inbox`, which satisfies only
				// the first:
				//
				//   - The PUBLISHER, at subscribe time, requires the literal
				//     `system/inbox` — `validateDeliveryTokenScope`
				//     (`ext/subscription/handler.go`) hard-codes that value.
				//   - The SUBSCRIBER, on arrival, matches the scope against
				//     the pattern the EXECUTE actually resolves to, which is
				//     the per-subscription handler `Subscribe` registers at
				//     `system/inbox/sdk-sub-{id}`
				//     (`ScopeMatchingGrantForHandler`,
				//     `core/protocol/execute.go`).
				//
				// So a bare `system/inbox` is accepted by the publisher and
				// then refused by the subscriber it was minted for —
				// `403 capability_denied: insufficient capability for
				// handler scope` — after the notification has already been
				// sent. The subtree form satisfies both by construction,
				// **because `Subscribe` also registers a per-subscription
				// handler at `system/inbox/sdk-sub-{id}`, so that longer
				// pattern is the one an arrival resolves.**
				//
				// ⛔ **CORRECTED 2026-11-24, and the previous wording would
				// have sent someone the wrong way.** It read: *"core-go's
				// own matcher is written for it: its `scopeIncludes` has an
				// explicit arm making `system/inbox/*` match the bare
				// `system/inbox` too, with the comment to say so."* There is
				// no such arm and no such function in the kernel today;
				// `MatchesPattern` (`core/capability/check.go`) says the
				// opposite in as many words — *"`a/b/*` matches `a/b/` and
				// everything under it but NOT the bare `a/b` — there is no
				// bare-prefix self-match"* — which is §5.4 as specified.
				// ⇒ **this scope works because of the handler we register,
				// not because of a matcher kindness.** A delivery URI served
				// by a STOCK handler needs handlers `*`, which is what
				// `mintRawDeliveryToken` scopes and why `SubscribeRawAt` is
				// unaffected. Measured on `TestSubscriptionExtensionDelivers
				// ThroughDispatch`, which resolves the bare handler and is
				// refused under this token.
				//
				// Latent for the same reason as the grantee and the parent:
				// until core-go's subscription phase 2 the delivery rode the
				// connection's wildcard capability, so this token's scope
				// was never the one checked. `mintRawDeliveryToken` scopes
				// handlers `*`, which is why it was unaffected — the one
				// difference that isolated this.
				Handlers:   types.CapabilityScope{Include: []string{"system/inbox/*"}},
				Resources:  types.CapabilityScope{Include: deliveryResourceScope(deliverURI)},
				Operations: types.CapabilityScope{Include: []string{"receive"}},
			},
		},
		Granter:   types.SingleSigGranter(identity.ContentHash),
		Grantee:   granteeHash,
		Parent:    parentCapHash,
		CreatedAt: now,
		ExpiresAt: &expires,
	}
	capEntity, err := capData.ToEntity()
	if err != nil {
		return entity.Entity{}, entity.Entity{}, time.Time{}, fmt.Errorf("cap entity: %w", err)
	}

	sig := kp.Sign(capEntity.ContentHash.Bytes())
	sigEntity, err := types.SignatureData{
		Target:    capEntity.ContentHash,
		Signer:    identity.ContentHash,
		Signature: sig,
	}.ToEntity()
	if err != nil {
		return entity.Entity{}, entity.Entity{}, time.Time{}, fmt.Errorf("sig entity: %w", err)
	}

	// ⛔ **Bind the signature at its §3.5 invariant pointer, because the
	// DELIVERY side bundles the chain and the `included` road does not
	// reach it.** `keepSignature`'s own doc names the two roads to make a
	// detached signature reachable and says this mint takes the second —
	// hand it to the caller for `included`. That was true of *subscribe*,
	// where this SDK assembles `included` itself, and it was sufficient
	// only while a local delivery never presented the token at all.
	//
	// Deliver-token DRAFT 2 withdrew the same-peer shortcut
	// (core-go `780a2144`): a local delivery is now authored under this
	// token and judged by the arriving peer's own dispatch chain, whose
	// bundler is `CollectChainBundle` → `findBoundSignature` →
	// `li.Get(InvariantSignaturePath(...))`. It reads the pointer and
	// nothing else, so an unbound signature is an absent one:
	// `403 capability_denied: no signature over capability … is in the
	// presented chain`, a §4.7 lost marker, and a subscriber that waits
	// forever with no refusal visible at either end.
	//
	// ⇒ **This was our non-conformance, not a kernel change.** §3.5 is
	// normative since v7.44 for any token *"that can appear as a link in
	// an authority chain that is transported and re-verified away from
	// its issuer"*, which a deliver token is on both roads; the shortcut
	// is simply what kept it unreached. Bound for the child case too: a
	// link is re-verified away from its issuer by definition.
	if err := keepSignature(a.peer, capEntity.ContentHash, sigEntity); err != nil {
		return entity.Entity{}, entity.Entity{}, time.Time{}, err
	}

	// Record the issuance when this token is a ROOT — see
	// recordRootIssuance. With a parent it is a link in the connection
	// cap's chain, whose root the REMOTE issued and records at its own
	// seat; `RecordIssuance` refuses a child by name, so the condition is
	// not an optimization.
	if parentCapHash == nil {
		if err := recordRootIssuance(a.peer, capEntity); err != nil {
			return entity.Entity{}, entity.Entity{}, time.Time{}, err
		}
	}

	return capEntity, sigEntity, expiresAt, nil
}

// deliveryResourceScope is a delivery token's resource scope: **BOTH
// spellings of the delivery path, because the two kernels accept
// different ones and a subscriber does not know which it is talking
// to.**
//
// ⛔ **The resource form is a separate defect from the grantee, it was
// the one left standing, and core-go named it for us.** Their
// `-11-17-b` §2 said to use *"the absolute resource form too
// (`/{bob}/system/inbox/…`, via `NormalizePath`)"*, with the caveat
// *"alone it fixes nothing"* — exactly how it behaved: with the grantee
// wrong, delivery was refused at the publisher's outbound gate and the
// scope was never reached, and fixing the grantee moved the refusal to
// the subscriber's arrival check, `403 capability_denied: insufficient
// capability for handler scope`.
//
// The reason one spelling is not enough is that **three checks read this
// field and they do not agree**:
//
//   - **go, on arrival** matches the dispatch's resource — normalized to
//     `/{peer}/rest` per V7 §1.4 — against `resources.include`
//     literally, by wildcard, or by subtree. An `entity://` scope string
//     matches none of those.
//   - **go, at subscribe** (`validateDeliveryTokenScope`,
//     `ext/subscription/handler.go`) tries THREE spellings: the handler
//     path, the `deliver_to.uri` as written, and the normalized absolute
//     form. Its own comment dates the third to 2026-11-16 —
//     *"until then this compared strings and refused the absolute
//     form."*
//   - ⛔ **core-rust, at subscribe** (`validate_delivery_token_scope`,
//     `extensions/subscription/src/lib.rs`) tries exactly ONE: the
//     `deliver_uri` as written. Read at rust `e0857af`.
//
// ⇒ **An absolute-only scope is correct at go and refused by rust**, and
// no go-to-go test can see it — which is how this nearly shipped. Naming
// both is not belt-and-braces: it is the only scope that satisfies a
// `deliver_to.uri` sent in `entity://` form (what every caller here
// passes, and what rust compares against) *and* the normalized resource
// the arrival check derives from it. Attenuation is unaffected: the two
// strings denote the same single path.
//
// `entity.NormalizePath` is the kernel's own reduction and the single
// place that transformation comes from: `entity://X/rest` → `/X/rest`,
// anything else unchanged. A bare peer-relative URI yields one entry,
// not two — a local subscription's deliver URI has no peer segment, the
// check canonicalizes it against the local namespace, and inventing a
// qualification here would make the local case the broken one.
//
// ⚠ **This divergence is routed, not resolved** — nothing in
// EXTENSION-SUBSCRIPTION says which spelling a deliver token's resource
// scope must carry, so both kernels are defensible and an SDK satisfying
// either one alone is refused by the other.
func deliveryResourceScope(deliverURI string) []string {
	abs := entity.NormalizePath(deliverURI)
	if abs == deliverURI {
		return []string{abs}
	}
	return []string{abs, deliverURI}
}

// deliveryGranteeHash is the identity hash a delivery token must name as
// its grantee: the peer that will DO the delivering, which for a
// subscription at peerID is peerID itself.
//
// ⛔ **This is the one fact the whole delivery path turns on, and it is
// derivable without a connection — which is why it no longer comes from
// one.** core-go's `presentedAuthorizes`
// (`core/protocol/outbound_authz.go`) states the sender-side contract
// exactly: a credential relaxes the handler grant's Dimension 4 only if
// **grantee == the delivering peer** and the chain's **root granter ==
// the target** — single-sig. So the token we hand the publisher must be
// rooted at US (we authorize routing into our own namespace) and must
// name THEM as grantee.
//
// It used to be read off the connection's capability, and that was wrong
// twice over: `Peer.Connections()` yields the inbound connection first,
// whose cap WE granted, so the "remote" hash was frequently our own —
// and even the correct connection cap is unnecessary, because a
// multibase peer-id contains the public key the identity hash is derived
// from. `ComputePeerIdentityHashFromPeerID` is that derivation, it is
// the same one `findBoundSignature` performs, and it cannot pick the
// wrong direction.
//
// A SHA-256-form peer-id carries no key and returns an error; the caller
// then has no way to name the grantee and must say so rather than
// substitute itself, because a token granteed to the subscriber is
// precisely the refusal this function exists to prevent.
func deliveryGranteeHash(peerID string) (hash.Hash, error) {
	h, err := types.ComputePeerIdentityHashFromPeerID(crypto.PeerID(peerID))
	if err != nil {
		return hash.Hash{}, fmt.Errorf(
			"cannot derive the delivering peer's identity hash from %s, so a delivery "+
				"token for it cannot name a grantee: %w", peerID, err)
	}
	return h, nil
}

func randomID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// channelInboxHandler is the per-subscription inbox handler body.
// AppPeer.Subscribe passes its Handle method value to RegisterHandler;
// the struct exists to own the channel, mutex, and closed flag shared
// between Handle and the teardown path.
//
// Backpressure: the send blocks when the buffer is full. A slow
// consumer stalls deliveries for this subscription only (not other
// subscriptions on the peer, and not the subscription engine for
// other subscribers). Spec §6.1 forbids silent drops; rate-limiting
// is the caller's responsibility via SubscriptionLimits (not wired
// through SubscribeOpts yet).
type channelInboxHandler struct {
	out chan ChangeEvent

	mu     sync.Mutex
	closed bool
}

// Handle is the HandlerFunc body bound to the inbox path by
// RegisterHandler. Each dispatched notification turns into one
// ChangeEvent on out.
func (h *channelInboxHandler) Handle(ctx context.Context, req *handler.Request) (*handler.Response, error) {
	if req.Operation != "receive" {
		return handler.NewErrorResponse(501, "unsupported_operation",
			"sdk-inbox-channel supports only receive")
	}

	// The engine delivers a system/subscription/notification payload
	// as Params. Decode it and translate into a ChangeEvent.
	var notif types.SubscriptionNotificationData
	if len(req.Params.Data) > 0 {
		if err := ecf.Decode(req.Params.Data, &notif); err != nil {
			return handler.NewErrorResponse(400, "invalid_notification",
				"could not decode notification: "+err.Error())
		}
	}

	et := ChangePut
	if notif.Event == "deleted" {
		et = ChangeRemove
	}
	evt := ChangeEvent{
		EventType: et,
		Path:      stripEntityURI(notif.URI),
		NewHash:   notif.Hash,
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return handler.NewErrorResponse(410, "closed",
			"subscription channel closed")
	}
	out := h.out
	h.mu.Unlock()

	select {
	case out <- evt:
	case <-ctx.Done():
		return handler.NewErrorResponse(500, "canceled", "dispatch canceled")
	}

	// Body mirrors core-go's stock inbox handler (ext/inbox/handler.go):
	// entity.NewEntity rejects nil/empty data with
	// "invalid entity: data is empty", so the receive-result entity
	// must carry a non-empty CBOR payload. Without this the handler
	// returns 500/internal_error on every dispatch — the dispatching
	// peer logs every notification as "delivery failed" (F-CIMP-2),
	// even though the ChangeEvent was already handed to the consumer
	// above via `out <- evt`.
	resultRaw, _ := ecf.Encode(map[string]interface{}{"accepted": true})
	result, err := entity.NewEntity("system/inbox/receive-result", resultRaw)
	if err != nil {
		return handler.NewErrorResponse(500, "internal_error", err.Error())
	}
	return &handler.Response{Status: 200, Result: result}, nil
}

func (h *channelInboxHandler) close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
}

// stripEntityURI normalizes notification URIs by removing the
// entity:// scheme + peer-id prefix, returning a bare path. We leave
// absolute-form URIs in place (they came in as such; caller can tell
// from the leading '/').
func stripEntityURI(uri string) string {
	const scheme = "entity://"
	if !strings.HasPrefix(uri, scheme) {
		return uri
	}
	rest := uri[len(scheme):]
	if idx := strings.Index(rest, "/"); idx >= 0 {
		return "/" + rest[:idx] + "/" + rest[idx+1:]
	}
	return rest
}
