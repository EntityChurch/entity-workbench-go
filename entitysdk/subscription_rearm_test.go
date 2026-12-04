package entitysdk_test

import (
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// TestUnarmedSubscriptions_NamesARecordWrittenBeforeTheStoredPair is the
// gate for core-go's `-20-d` §5 check: *a subscription made before this
// build does not re-arm after a restart: it lacks the stored pair.*
//
// The fixture writes the record the way an older build left it — through
// the store, with no disclosure verdict and no subscriber capability —
// because that is the only way to produce one now: this build's
// `subscribe` persists both, so the case cannot be reached through the
// SDK's own road. ⚠ **That makes this test's own realism the thing to
// check if it ever fails:** if `subscribe` stops writing the pair, the
// POSITIVE arm below is what notices.
func TestUnarmedSubscriptions_NamesARecordWrittenBeforeTheStoredPair(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	// A live subscription, made the ordinary way. It must NOT be
	// reported: this is the arm that keeps the check from being a
	// constant true, and the arm that notices if the kernel stops
	// storing the pair.
	live, err := ap.Watch("workspace/live/*")
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	t.Cleanup(func() { _ = live.Close() })

	const oldID = "sub-from-an-older-build"
	if _, err := ap.Store().Put("system/subscription/"+oldID, types.TypeSubscription,
		types.SubscriptionData{
			SubscriptionID:   oldID,
			Pattern:          "/" + ap.PeerID() + "/archives/photos/*",
			Events:           []string{"created", "updated"},
			DeliverURI:       "entity://" + ap.PeerID() + "/workbench/blob-resolve",
			DeliverOperation: "receive",
			CreatedAt:        1,
			// No Disclosure, no SubscriberCapability — the pair §13.1
			// added. This is exactly what is on disk in any store written
			// before core-go 7ef9f367.
		}); err != nil {
		t.Fatalf("write the legacy-shaped record: %v", err)
	}

	dead := ap.UnarmedSubscriptions()
	var found *entitysdk.UnarmedSubscription
	for i := range dead {
		if dead[i].SubscriptionID == oldID {
			found = &dead[i]
		}
		if dead[i].Pattern == "/"+ap.PeerID()+"/workspace/live/*" ||
			dead[i].Pattern == "workspace/live/*" {
			t.Errorf("a subscription made through this build's own Watch is reported as "+
				"un-armable (%s) — either subscribe stopped storing §13.1's pair, or this "+
				"read is wrong about what it looks for", dead[i].Reason)
		}
	}
	if found == nil {
		t.Fatalf("the record with no stored pair was not reported; got %d row(s): %+v\n"+
			"  => a restart would drop it silently and nothing in the product would say so",
			len(dead), dead)
	}
	if found.Pattern == "" || found.Reason == "" {
		t.Errorf("the row names no pattern or no reason (%+v); the pattern is what tells an "+
			"operator WHICH mount went quiet, and without it the row is unactionable", *found)
	}
	t.Logf("reported: id=%s pattern=%s reason=%s", found.SubscriptionID, found.Pattern, found.Reason)
}
