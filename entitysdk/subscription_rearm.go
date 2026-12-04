package entitysdk

import (
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/types"
)

// subscription_rearm.go — which of this peer's stored subscriptions a
// restart will NOT bring back, and why nothing else would tell you.
//
// # The mechanism
//
// Subscriptions are persistent extension state: the entity at
// `system/subscription/{id}` is authoritative and the engine's routing
// maps are a derived cache, rebuilt at open by `Engine.Load` (wired in
// `assembleAppPeer`). As of core-go `7ef9f367` / SUBSCRIPTION §13.1,
// `Load` re-decides each record's **disclosure verdict** under this
// peer's id and **arms nothing it cannot re-decide**: a record missing
// either the verdict or the `subscriber_capability` it was reached under
// is skipped. That is correct — a load that cannot re-decide must not
// trust — and the skip is deliberately quiet, one line in the peer's log.
//
// ⛔ **A record written before that build has neither field.** So a peer
// whose store predates it reopens with the mount listed as healthy, the
// watcher running, the subscription entity present in the tree, and no
// notification ever firing again. **That is AP39's shape and the exact end
// state the `Load` call was added to prevent, reached by a route the call
// cannot close** — and the person sees a folder that has stopped syncing,
// with every surface reporting fine.
//
// core-go told us in `ROUTING-2026-11-20-d` §5, in one sentence: *"a
// subscription made before this build does not re-arm after a restart: it
// lacks the stored pair. Subscribe again."* Acting on it needs a surface
// that can say WHICH ones, which is this file.
//
// # Why this is a read and not a repair
//
// The pair cannot be reconstructed here. The verdict is what `subscribe`
// decided over the pattern **under the subscriber's capability**, and we
// do not hold that capability — for a subscription another peer made at
// us, we never did. Re-subscribing is the subscriber's act, so the honest
// move is to name the dead records and say who must act. ⚠ **Deleting them
// would be worse than leaving them**: the record is the only evidence the
// subscription was ever made, and a surface that cleans up silently turns
// *"this stopped working"* into *"this was never set up."*
//
// ⇒ [AppPeer.UnarmedSubscriptions] is the read. `shellcmd`'s `status`
// prints it, so the fact reaches a person without anybody grepping a log.

// UnarmedSubscription is one stored subscription record the engine will
// not arm, with the reason stated in the terms the record is missing.
type UnarmedSubscription struct {
	// Path is the tree path the record is bound at, peer-qualified as
	// the location index returns it.
	Path string
	// SubscriptionID is the record's own id, which is what a subscriber
	// would have to re-subscribe to replace.
	SubscriptionID string
	// Pattern is what it watched, and the single most useful field: it
	// is what names the mount or folder that has gone quiet.
	Pattern string
	// DeliverURI is where its notifications used to go. A URI at this
	// peer means WE are the subscriber and re-subscribing is ours to do;
	// a URI at another peer means the subscriber is over there.
	DeliverURI string
	// Reason names the missing half (or both), never a generic string:
	// the two halves have different causes and the same symptom.
	Reason string
}

// UnarmedSubscriptions lists every stored subscription record this peer
// will not arm on open, sorted by path.
//
// An empty result is the ordinary case on a store written by this build:
// `subscribe` persists the pair, so only records from an older build — or
// written straight to the tree by something that bypassed `subscribe` —
// appear here. ⚠ **That makes an empty result weak evidence**: it says
// nothing about whether the subscriptions that ARE armed deliver, only
// that the engine agreed to arm them.
//
// A record that does not decode is reported rather than skipped (AP33): on
// a surface whose subject is *what has silently stopped*, the row we cannot
// read is the one most likely to matter.
//
// ⛔ **This read is a LOWER BOUND on what will not arm, and the reason is
// worth knowing before you trust a clean result.** `Load` also re-derives
// each record's verdict *from its stored capability* and declines the
// record when that capability does not resolve, is not the subscriber's
// own, or does not authorize `subscribe` over the pattern (core-go
// `7ef9f367`, SA-PY-136) — and it arms the narrower of stored and
// re-decided. We check the three conditions that are visible in the record
// itself; we do not re-derive. So a row absent from this list is *not* a
// claim that the subscription is live, and anything that wants that claim
// has to read the engine's own registered set rather than the tree, the way
// `subscription_restart_test.go` does.
func (a *AppPeer) UnarmedSubscriptions() []UnarmedSubscription {
	if a == nil || a.peer == nil {
		return nil
	}
	li := a.peer.LocationIndex()
	cs := a.peer.Store()
	if li == nil || cs == nil {
		return nil
	}

	const prefix = "system/subscription/"
	var out []UnarmedSubscription
	for _, e := range li.List(prefix) {
		// The id is the LAST segment, and a record is armed only at
		// `system/subscription/{id}` itself — the engine refuses to arm
		// one bound deeper (an exfiltration plant by anything holding
		// tree:put there), so a deeper path is not a quiet subscription,
		// it is not a subscription at all. Skip it rather than report a
		// row an operator cannot act on.
		rel := e.Path
		if i := strings.Index(rel, prefix); i >= 0 {
			rel = rel[i+len(prefix):]
		}
		if rel == "" || strings.Contains(rel, "/") {
			continue
		}
		ent, ok := cs.Get(e.Hash)
		if !ok {
			out = append(out, UnarmedSubscription{
				Path: e.Path, SubscriptionID: rel,
				Reason: "bound here but not resolvable in the content store",
			})
			continue
		}
		if ent.Type != types.TypeSubscription {
			continue
		}
		sub, err := types.SubscriptionDataFromEntity(ent)
		if err != nil {
			out = append(out, UnarmedSubscription{
				Path: e.Path, SubscriptionID: rel,
				Reason: "did not decode as a subscription: " + err.Error(),
			})
			continue
		}
		if sub.SubscriptionID != rel {
			out = append(out, UnarmedSubscription{
				Path: e.Path, SubscriptionID: sub.SubscriptionID, Pattern: sub.Pattern,
				DeliverURI: sub.DeliverURI,
				Reason:     "the record at this slot names a different subscription id (" + sub.SubscriptionID + ")",
			})
			continue
		}
		validVerdict := types.ValidSubscriptionDisclosure(sub.Disclosure)
		haveCap := !sub.SubscriberCapability.IsZero()
		absolute := strings.HasPrefix(sub.Pattern, "/")
		if validVerdict && haveCap && absolute {
			continue
		}
		reason := ""
		switch {
		case !absolute:
			// core-go `1ba25560`: `subscribe` stores only an absolute
			// pattern (`qualifyPattern`), so a relative one was planted by
			// something writing the slot directly — and the matcher reads a
			// bare `*` as every peer's paths while the capability check
			// reads it as this peer's alone. Reported rather than skipped:
			// it is a stronger finding than a missing pair, because
			// somebody wrote it.
			reason = "pattern " + quoteOrNone(sub.Pattern) + " is not absolute, and subscribe " +
				"stores none that is not — this record was written straight to the slot"
		case !validVerdict && !haveCap:
			reason = "no stored disclosure verdict and no subscriber capability — written before " +
				"SUBSCRIPTION §13.1; the subscriber must subscribe again"
		case !validVerdict:
			reason = "stored disclosure verdict is " + quoteOrNone(sub.Disclosure) +
				", which is not one of hashes/paths/event"
		default:
			reason = "no stored subscriber capability, so the verdict cannot be re-decided"
		}
		out = append(out, UnarmedSubscription{
			Path: e.Path, SubscriptionID: sub.SubscriptionID, Pattern: sub.Pattern,
			DeliverURI: sub.DeliverURI, Reason: reason,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// quoteOrNone renders an empty verdict as the word rather than as `""`,
// because *absent* and *present but unrecognised* are different findings
// and an empty pair of quotes reads as neither.
func quoteOrNone(s string) string {
	if s == "" {
		return "absent"
	}
	return `"` + s + `"`
}
