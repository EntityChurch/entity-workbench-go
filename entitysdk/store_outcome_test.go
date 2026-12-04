package entitysdk_test

import (
	"errors"
	"fmt"
	"testing"

	"go.entitychurch.org/entity-core-go/core/store"

	"entity-workbench-go/entitysdk"
)

// ⭐ The arm that closes `A-G2`'s loose end: **a Level 0 write whose
// change event was lost says so.**
//
// core-go split `Set`'s error channel at our request (`K-2` → their
// `A-G2`): the error is the commit side only, and a post-commit delivery
// loss (`ErrEventBufferFull`, `ErrShuttingDown`) rides
// `CascadeResult.EventDeliveryErr`. We adopted the split and deleted the
// sentinel-forgiving predicate it replaced — correctly — **and then read
// the new channel nowhere**, so for one commit a lost tree event was
// more invisible in this SDK than it had been before. `docs/STATUS.md`
// §73 recorded that as ours to close; this is the close.
//
// # Why a saturated buffer, and what it stands for
//
// A dropped event is *a write happened and nothing watching it was
// told*. In this tree that reaches the folder watcher, every cross-peer
// subscription, and the derived indexes — and the catch-up supervisor is
// what recovers it, which is why it is a latency fact and not a data
// loss (`SYNC-LIMITS-AND-FAILURE-MODES.md` §4). The one way to produce
// it deterministically is the kernel's own: a tiny event channel nobody
// drains.
//
// ⚠ **The store is built by hand here rather than through `CreatePeer`,
// and that is the point of the arm.** A peer's channel is large and
// drained, so a test that went through one would be asserting *nothing
// was dropped* — which passes whether or not this SDK can see a drop at
// all. `entitysdk.NewStore` over a `NotifyingLocationIndex` with a
// four-slot channel is the same code path a peer's store takes, with
// the one condition forced.
//
// Tier 2 (contract against the substrate) per `TESTING-STRATEGY.md`.
func TestStore_PutWithOutcome_ReportsALostChangeEvent(t *testing.T) {
	const bufferSize = 4

	cs := store.NewMemoryContentStore()
	events := make(chan store.TreeChangeEvent, bufferSize)
	done := make(chan struct{})
	defer close(done)
	li := store.NewNotifyingLocationIndex(store.NewMemoryLocationIndex(), events, done)

	st := entitysdk.NewStore(cs, li)

	// Fill the buffer. Nothing is lost yet, and the outcome must be quiet
	// — an arm that reported a loss here would pass the saturated case
	// for the wrong reason.
	for i := 0; i < bufferSize; i++ {
		path := fmt.Sprintf("filler/%d", i)
		_, out, err := st.PutWithOutcome(path, "primitive/any", map[string]interface{}{"i": i})
		if err != nil {
			t.Fatalf("put %s with the buffer not yet full: %v", path, err)
		}
		if !out.Quiet() {
			t.Fatalf("put %s reported %+v with the buffer not yet full; nothing was lost", path, out)
		}
	}

	// ⭐ Past the cap: the binding commits and the event is dropped.
	h, out, err := st.PutWithOutcome("saturated", "primitive/any",
		map[string]interface{}{"written": true})
	if err != nil {
		t.Fatalf("⛔ a post-commit delivery loss came back as the write's ERROR (%v). That is "+
			"the defect `K-2` was filed about, in the other direction: the binding landed and "+
			"every reader can see it, so answering *not written* is a lie about a write", err)
	}
	if h.IsZero() {
		t.Fatal("the write reported no content hash")
	}
	if !out.EventLost() {
		t.Fatalf("⛔ the change event was dropped and the outcome says nothing: %+v. This is the "+
			"gap §73 left — the information `bindingCommitted` used to act on wrongly now "+
			"rides a channel, and a channel nobody reads is worse than the predicate it "+
			"replaced", out)
	}
	if !errors.Is(out.EventDeliveryErr, store.ErrEventBufferFull) {
		t.Errorf("the loss is reported as %v; want the kernel's ErrEventBufferFull, because a "+
			"caller deciding whether to force a catch-up pass branches on which loss it was",
			out.EventDeliveryErr)
	}
	// A delivery loss is not a halt and not a refusal — the three are
	// different answers and this arm pins that they stay apart.
	if len(out.Halted) != 0 || len(out.Skipped) != 0 {
		t.Errorf("a delivery loss read as a halted or skipped cascade: %+v", out)
	}

	// ⛔ And the write is really there. The whole reason a post-commit
	// loss must not be an error is that the binding is readable, so the
	// arm says so rather than trusting the outcome's own account.
	if _, ok := st.Get("saturated"); !ok {
		t.Error("⛔ nothing is bound at `saturated` after a write that reported success with a " +
			"lost event. Then the loss was NOT post-commit and the kernel's contract has moved")
	}

	// `Put` keeps its two-value answer for the same write: the outcome is
	// additive, and every existing caller's behaviour is unchanged.
	if _, err := st.Put("saturated-again", "primitive/any", map[string]interface{}{"n": 2}); err != nil {
		t.Errorf("Put answered %v for a write whose event was dropped; the narrow form must keep "+
			"reporting the commit side only", err)
	}
}

// TestStore_RemoveWithOutcome_ReportsALostChangeEvent is the same close
// for the unbind, which emits a change event exactly as a bind does.
//
// ⚠ It is a separate arm rather than a loop over both because *the file
// is gone and nothing was told* is the half of a delete a sync context
// acts on: `notification_ingest.go`'s delete branch is the local record
// that someone else's delete arrived, and a dropped event there is a
// peer that stays converged on a file it no longer has.
func TestStore_RemoveWithOutcome_ReportsALostChangeEvent(t *testing.T) {
	const bufferSize = 4

	cs := store.NewMemoryContentStore()
	events := make(chan store.TreeChangeEvent, bufferSize)
	done := make(chan struct{})
	defer close(done)
	li := store.NewNotifyingLocationIndex(store.NewMemoryLocationIndex(), events, done)
	st := entitysdk.NewStore(cs, li)

	// One real binding to remove, then fill the rest of the buffer.
	if _, err := st.Put("doomed", "primitive/any", map[string]interface{}{"alive": true}); err != nil {
		t.Fatalf("put doomed: %v", err)
	}
	for i := 0; i < bufferSize; i++ {
		if _, err := st.Put(fmt.Sprintf("filler/%d", i), "primitive/any",
			map[string]interface{}{"i": i}); err != nil {
			t.Fatalf("filler put: %v", err)
		}
	}

	existed, out, err := st.RemoveWithOutcome("doomed")
	if err != nil {
		t.Fatalf("⛔ the unbind landed and its dropped event came back as the unbind's error "+
			"(%v) — the `tree:delete` defect this repo filed, one layer up", err)
	}
	if !existed {
		t.Fatal("the unbind reports nothing was bound at `doomed`, which this arm just bound")
	}
	if !out.EventLost() {
		t.Fatalf("⛔ the unbind's change event was dropped and the outcome says nothing: %+v", out)
	}
	if st.Has("doomed") {
		t.Error("⛔ `doomed` is still bound after an unbind that reported success")
	}
}
