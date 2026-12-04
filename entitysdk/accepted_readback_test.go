package entitysdk_test

import (
	"context"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/peer"
	"go.entitychurch.org/entity-core-go/core/tree"

	"entity-workbench-go/entitysdk"
)

// accepted_readback_test.go — H3: can we read back toward a peer that dialled
// US, and what does it cost?
//
// # Tier
//
// **Go unit / package.** Two in-process peers over a real loopback socket. It
// does not prove anything about another implementation's stack; it measures
// ours on the road `FILES` increment 1 has to use.
//
// # Why this test exists, and why the shape is not negotiable
//
// `entity-browser-rust` measured, on their own stack (`DESIGN-2026-11-27-j`
// S4.2): over an **accepted** connection their native peer held no grant from
// the dialer until it renewed, and the follow-back read failed `Unreachable`
// after a **~9 s ladder — in front of every first sync after a boot.**
// Renewing first took a folder sync 12.06 s → 3.03 s.
//
// That finding is about THEIR stack and transfers to ours as an **exposure, not
// a defect** (`AUDIT-2026-11-27-b` §4a). `connect:renew` exists in the go kernel
// (`core/protocol/connect.go`, `handleRenew` in `session_connect.go`, S-6) and
// `entitysdk` + `workbench` call it **nowhere**. So the question is open here and
// cheap to close. ⚠ **Either outcome is a result. Do not claim a direction
// without this test having run.**
//
// ⛔ **The direction is the whole point.** A browser peer cannot listen — it
// dials. So in increment 1 **we are the accepting side**, and the folder's
// holder is whoever dialled us. `connection_direction_test.go` already pins the
// mechanism one layer down: a dial-by-address authorizes the DIALER only
// (AP63), so `HasOutboundConnection` is false on the accepting side while the
// session is live. This test asks the next question — whether a *dispatch* out
// of that state reaches the dialer at all, and in what time.
//
// ⚠ **`bob` must have NO listener.** A bob that listens is dialable, so
// `establishRemote` resolves a transport profile and dials a second connection
// — which measures an ordinary outbound dial and says nothing about the
// accepted one. With no listener and no published profile, core-go's §6.11
// reentry path (`reentryEndpoint`) is the only road to bob, which is exactly the
// browser's shape.
//
// ⚠ **Both peers run `OpenAccessGrants`.** That is deliberate: it takes
// capability policy OUT of the measurement, so a red here is about session
// direction and reachability and cannot be explained away as a missing grant.

// acceptedReadbackBudget is what "works" means for increment 1. A folder sync
// pays this ladder once per boot per peer, and browser-rust's number was ~9 s,
// so a bound of 2 s distinguishes "reuses the accepted connection" from "walks
// a ladder" without being so tight it measures scheduler noise.
const acceptedReadbackBudget = 2 * time.Second

func TestAcceptedConnection_ReadBackReachesTheDialer(t *testing.T) {
	aliceKP, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	bobKP, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}

	// alice = us: the listening side, the one a browser dials.
	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		Keypair:    &aliceKP,
		ListenAddr: "127.0.0.1:0",
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("alice CreatePeer: %v", err)
	}
	defer alice.Close()

	// bob = the folder's holder, shaped like a browser: NO ListenAddr, so
	// nothing of alice's can dial him and no transport profile resolves.
	bob, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		Keypair:    &bobKP,
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("bob CreatePeer: %v", err)
	}
	defer bob.Close()

	// The thing alice reads back. It lives in BOB's tree, because in a folder
	// sync the records and bytes are at the holder — the party that dialled.
	const remotePath = "demo/value"
	if _, err := bob.Store().Put(remotePath, "test/scalar", 42); err != nil {
		t.Fatalf("bob seed Put: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ready := make(chan struct{})
	listenErr := make(chan error, 1)
	go func() { listenErr <- alice.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-listenErr:
		t.Fatalf("alice listen: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("alice not listening in 2s")
	}

	// Bob dials. This is the ONLY connection in the test, and alice did not
	// open it.
	conn, err := bob.Connect(ctx, alice.Addr().String())
	if err != nil {
		t.Fatalf("bob.Connect(alice): %v", err)
	}
	defer conn.Close()

	// Alice's side is registered by her accept loop, independently of
	// bob.Connect returning. Wait for it, so a red below is about the dispatch
	// and not about a race on the pool.
	deadline := time.Now().Add(3 * time.Second)
	for !aliceSeesBob(alice, string(bobKP.PeerID())) {
		if time.Now().After(deadline) {
			t.Fatal("premise not met: alice never registered the inbound connection, " +
				"so anything measured below is not a read back over an accepted connection")
		}
		time.Sleep(25 * time.Millisecond)
	}

	// ⭐ The measurement. Nothing has renewed; this is the first dispatch after
	// the handshake, which is the state every first sync after a boot is in.
	bobPeerID := string(bobKP.PeerID())
	handlerURI := "entity://" + bobPeerID + "/system/tree"
	resourceURI := "entity://" + bobPeerID + "/" + remotePath

	getReq, resource, err := tree.CreateGetRequest(resourceURI, "entity")
	if err != nil {
		t.Fatalf("CreateGetRequest: %v", err)
	}

	start := time.Now()
	resp, execErr := alice.Executor().ExecuteOnResourceContext(ctx, handlerURI, "get", getReq, resource)
	elapsed := time.Since(start)

	// Report the number before any assertion fires: the elapsed time is the
	// finding whichever way the booleans go.
	t.Logf("read back over an ACCEPTED connection, nothing renewed: elapsed=%s err=%v", elapsed, execErr)

	if execErr != nil {
		t.Fatalf("alice could not read back toward the peer that dialled her: %v (after %s). "+
			"This is browser-rust's S4.2 finding reproduced on the go stack: in increment 1 the "+
			"browser dials US, so a folder whose holder dialled us never converges. "+
			"connect:renew (core/protocol/connect.go, S-6) is the kernel surface we call nowhere.",
			execErr, elapsed)
	}
	if resp == nil {
		t.Fatal("nil response and nil error from a read back over an accepted connection")
	}
	if resp.Status != 200 {
		t.Fatalf("status = %d, want 200 (after %s)", resp.Status, elapsed)
	}
	if got := resp.Entity(); got.Type != "test/scalar" {
		t.Errorf("entity Type = %q, want %q — alice reached bob but read the wrong record", got.Type, "test/scalar")
	}

	// ⭐ The arm that carries browser-rust's finding. A green above with a
	// ladder here is still a defect for increment 1: it is paid once per peer
	// per boot, before the first byte of a folder moves.
	if elapsed > acceptedReadbackBudget {
		t.Errorf("read back over an accepted connection took %s, over the %s budget. "+
			"browser-rust measured a ~9 s Unreachable ladder in this exact state and removed it by "+
			"renewing first (12.06 s → 3.03 s on a folder sync). A ladder here is paid in front of "+
			"every first sync after a boot.", elapsed, acceptedReadbackBudget)
	}
}

// TestAcceptedConnection_ReadBackWithoutOpenAccess is the other half of the
// measurement, and it is the half that carries browser-rust's actual sentence:
// *"over an accepted connection B holds no grant from the dialer until it
// renews."* Their symptom was `Unreachable`; the test above takes capability
// policy out of the picture on purpose, so it cannot answer this.
//
// Here **bob hands out no connection grants.** Alice is reachable-but-
// unauthorized, which is a different thing from unreachable — and telling those
// two apart at a caller is `W-27b-1`, the ask already routed to arch
// (`AUDIT-2026-11-27-b` §1): go's `remoteExecute` returns a bare `fmt.Errorf`
// for both, and the SDK maps both to `500 dispatch_failed`.
//
// ⚠ **This test asserts no outcome on success/failure — it pins the COST and
// records the shape.** What a peer's policy grants is the peer's business, and
// in increment 1 our authority arrives as a share's grant, not as open access.
// What must not happen is a ladder: a refusal that takes ~9 s is paid per peer
// per boot whether or not it was ever going to succeed.
func TestAcceptedConnection_ReadBackWithoutOpenAccess(t *testing.T) {
	aliceKP, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	bobKP, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		Keypair:    &aliceKP,
		ListenAddr: "127.0.0.1:0",
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("alice CreatePeer: %v", err)
	}
	defer alice.Close()

	// ⛔ No WithConnectionGrants: bob's default policy, not open access.
	bob, err := entitysdk.CreatePeer(entitysdk.PeerConfig{Keypair: &bobKP})
	if err != nil {
		t.Fatalf("bob CreatePeer: %v", err)
	}
	defer bob.Close()

	const remotePath = "demo/value"
	if _, err := bob.Store().Put(remotePath, "test/scalar", 42); err != nil {
		t.Fatalf("bob seed Put: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ready := make(chan struct{})
	listenErr := make(chan error, 1)
	go func() { listenErr <- alice.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-listenErr:
		t.Fatalf("alice listen: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("alice not listening in 2s")
	}

	conn, err := bob.Connect(ctx, alice.Addr().String())
	if err != nil {
		t.Fatalf("bob.Connect(alice): %v", err)
	}
	defer conn.Close()

	deadline := time.Now().Add(3 * time.Second)
	for !aliceSeesBob(alice, string(bobKP.PeerID())) {
		if time.Now().After(deadline) {
			t.Fatal("premise not met: alice never registered the inbound connection")
		}
		time.Sleep(25 * time.Millisecond)
	}

	bobPeerID := string(bobKP.PeerID())
	getReq, resource, err := tree.CreateGetRequest("entity://"+bobPeerID+"/"+remotePath, "entity")
	if err != nil {
		t.Fatalf("CreateGetRequest: %v", err)
	}

	start := time.Now()
	resp, execErr := alice.Executor().ExecuteOnResourceContext(ctx,
		"entity://"+bobPeerID+"/system/tree", "get", getReq, resource)
	elapsed := time.Since(start)

	var status uint
	if resp != nil {
		status = resp.Status
	}
	t.Logf("read back over an ACCEPTED connection, bob's DEFAULT grants: elapsed=%s status=%d err=%v",
		elapsed, status, execErr)

	// The only assertion: no ladder. Refused-fast is a fine answer;
	// refused-after-9s is browser-rust's defect wearing a different outcome.
	if elapsed > acceptedReadbackBudget {
		t.Errorf("a read back over an accepted connection took %s to resolve (status=%d err=%v), "+
			"over the %s budget. Whether it was authorized is bob's business; taking this long to "+
			"say so is ours, and it is paid in front of every first sync after a boot.",
			elapsed, status, execErr, acceptedReadbackBudget)
	}
}

func aliceSeesBob(a *entitysdk.AppPeer, peerID string) bool {
	for _, info := range a.ConnectedPeers() {
		if info.PeerID == peerID {
			return true
		}
	}
	return false
}
