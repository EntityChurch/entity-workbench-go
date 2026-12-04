package entitysdk

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/peer"
)

// app_close_subengine_test.go — [AppPeer.Close] calls the subscription
// engine's `Stop`, which cancels AND waits for the delivery shards before the
// store closes. core-go fixed their half and told us the caller-side half was
// ours; this file is the coverage for ours.
//
// Tier: integration under `-race` (TESTING-STRATEGY §3).
//
// ⛔ **READ THIS BEFORE TRUSTING THESE TESTS: NEITHER ONE GATES THE WAIT.**
// Checked the only way worth checking — by deleting the `Stop` call and
// re-running. **Both still pass, `-count=3`, zero data races.** So the
// assertion these tests actually carry is *Close works, is idempotent, and
// does not hang with a live subscription and deliveries in flight*, which is
// worth having and is **not** what their first draft claimed.
//
// ⚠ **The hole, named rather than papered over.** The defect is an ordering
// race inside another module: a shard mid-delivery when `peer.Close` shuts the
// store. From this side the engine exposes no *are your shards running*
// observable, the store is closed by the time anything could be read back, and
// the only remaining signal — Close taking measurably longer — is a timing
// assertion that would flake under load. ⇒ **a non-vacuous gate for this
// cannot be built from the caller's side with today's API**, and the honest
// disposition is to say so here. The gate that exists is core-go's, in their
// tree, where the shards are observable; what they asked of us is the call,
// and the call is made.
//
// ⭐ The method note is the reusable part, and it is the second time in two
// days: **a gate is vacuous until you have seen it fail.** Yesterday's was a
// `404 not_found` assertion that an unregistered handler also satisfies. This
// one was a `-race` test for a race it cannot reach. Both read as coverage.

// TestCloseWithDeliveriesInFlightDoesNotFault closes a peer while its
// subscription engine is delivering.
//
// What it establishes: Close returns without error in the overlap, and the
// process survives it. What it does NOT establish is in the file header — it
// passes with the wait removed.
func TestCloseWithDeliveriesInFlightDoesNotFault(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	serverKP, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	clientKP, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}

	server, err := CreatePeer(PeerConfig{
		Keypair:    &serverKP,
		ListenAddr: "127.0.0.1:0",
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("server CreatePeer: %v", err)
	}
	serverClosed := false
	defer func() {
		if !serverClosed {
			_ = server.Close()
		}
	}()

	client, err := CreatePeer(PeerConfig{
		Keypair:    &clientKP,
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("client CreatePeer: %v", err)
	}
	clientClosed := false
	defer func() {
		if !clientClosed {
			_ = client.Close()
		}
	}()

	ready := make(chan struct{})
	listenErr := make(chan error, 1)
	go func() { listenErr <- server.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-listenErr:
		t.Fatalf("server listen: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server not ready in 5s")
	}
	if _, err := client.Connect(ctx, server.Addr().String()); err != nil {
		t.Fatalf("connect: %v", err)
	}

	// The client watches a prefix on the server, so every write below becomes
	// a notification the SERVER's engine delivers.
	sub, err := client.SubscribeAt(server.PeerID(), "churn/*", SubscribeOpts{
		Events: []string{"created", "updated"},
	})
	if err != nil {
		t.Fatalf("SubscribeAt: %v", err)
	}
	// Drain, so the delivery path runs rather than backing up at our end and
	// turning this into a test about a full channel.
	//
	// ⚠ **The drain stops on its own signal and never on the channel closing.**
	// The first cut ranged over `sub.Events()` and waited for that goroutine at
	// the end — and `AppPeer.Close` does not close a subscription's event
	// channel, so the wait never returned and the test hung instead of failing.
	// An unbounded wait on somebody else's channel is a hang dressed as an
	// assertion.
	stopDrain := make(chan struct{})
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for {
			select {
			case <-stopDrain:
				return
			case _, ok := <-sub.Events():
				if !ok {
					return
				}
			}
		}
	}()

	// Enough writes that shards are still working when Close lands. The point
	// is the OVERLAP: closing after the engine goes quiet measures nothing.
	for i := 0; i < 400; i++ {
		if _, err := server.Put(fmt.Sprintf("churn/%d", i), "test/scalar", i); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	// No settle, on purpose.
	if err := server.Close(); err != nil {
		t.Fatalf("server Close with deliveries in flight: %v\n"+
			"  => a `subscription_stop_timeout` here means a delivery shard did not finish "+
			"in %s; anything else means Close itself broke", err, subEngineStopTimeout)
	}
	serverClosed = true

	if err := client.Close(); err != nil {
		t.Fatalf("client Close: %v", err)
	}
	clientClosed = true

	close(stopDrain)
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Error("the drain goroutine did not stop; it is leaked for the rest of this binary")
	}
}

// TestCloseIsIdempotentWithTheSubscriptionEngineStopped — `Engine.Stop` is
// documented safe to call more than once, and Close can be reached twice (a
// shutdown path and an explicit close). The second call must not block on a
// wait that has already happened.
//
// ⚠ This one is a real hazard the change introduced — Close now *waits* where
// it used to only cancel, so a second Close had somewhere new to block — but
// it is still not a gate for the wait itself: see the file header.
func TestCloseIsIdempotentWithTheSubscriptionEngineStopped(t *testing.T) {
	kp, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ap, err := CreatePeer(PeerConfig{Keypair: &kp})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	if err := ap.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- ap.Close() }()
	select {
	case <-done:
		// Any error is acceptable from a second close of the underlying peer;
		// what is not acceptable is blocking.
	case <-time.After(10 * time.Second):
		t.Fatalf("the second Close blocked for 10s — the engine wait is not idempotent, and a "+
			"shutdown path that reaches Close twice would hang (the timeout is only %s)",
			subEngineStopTimeout)
	}
}
