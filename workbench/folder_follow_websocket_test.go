package workbench_test

import (
	"context"
	"net"
	"testing"
	"time"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// folder_follow_websocket_test.go — the folder road over WebSocket.
//
// Tier: two-peer integration. Same tier as `folder_follow_twopeer_test.go`,
// different transport, and the transport is the whole point.
//
// # Why this exists
//
// ⛔ **Every end-to-end folder run this repo has ever made used TCP.**
// `scripts/twopeer-sync.sh:110` and `scripts/threepeer-sync.sh:175` both pass a
// bare `0.0.0.0:$PORT`, which `shellboot.parseListenAddr` classifies as `tcp`.
// The fixtures in this package bind `127.0.0.1:0`, also TCP. Every `ws://` test
// in the tree is unit-level: address parsing (`entitysdk/connection_test.go`),
// transport-profile shape (`entitysdk/advertise_test.go`,
// `shellboot/advertise_test.go`), scheme routing (`workbench/browse_road_test.go`).
// **No folder, no pull and no byte leg has ever crossed a WebSocket here.**
//
// ⛔ **And increment 1 cannot use anything else.** `FILES` increment 1 is one
// folder held between a browser peer and us (arch `RELEASE-FILE-SYNC-SCOPE`
// §4). A browser cannot listen; it dials, over WebSocket. So the road the
// joint run must use is precisely the one our whole folder suite has never
// exercised.
//
// That is the shape of the `-listen` finding (`shellboot/listener.go`'s header):
// a capability wired everywhere except in the path an operator actually runs,
// green the whole time because every suite stood up its own road. A green TCP
// sweep is not evidence about ws, and until this test existed we had none.
//
// ⚠ **What a green here does and does not claim.** It claims the pull, the head
// subscription and the byte leg all cross a real WebSocket between two of our
// own peers. It claims **nothing** about another implementation: two
// workbench-go peers agreeing over ws is not file sync with a browser, exactly
// as `twopeer-sync`'s header says of itself.

// wsPullRoadPeers is pullRoadPeersWithHolder's road, bound as WebSocket.
//
// Deliberately a near-copy rather than a parameter on the shared fixture: the
// TCP fixture is load-bearing for a dozen tests and the thing under test here
// is the bind-and-dial pair, which is exactly what a shared helper would hide.
// ⚠ **alice gets no `ListenAddr`** — `ListenWebSocketReady` takes its own, and
// a peer configured for both can bind the wrong one and still look right.
func wsPullRoadPeers(t *testing.T) (alice, bob *entitysdk.AppPeer, ctx context.Context, connect func()) {
	t.Helper()

	// Both peers register `app/files`, for the reason the TCP fixture states:
	// production registers it on every peer, and a fixture missing it measures
	// a host that serves no folder bytes to anybody.
	filesHandlers := func() []entitysdk.HandlerRegistration {
		return []entitysdk.HandlerRegistration{{
			Pattern: workbench.FilesHandlerPattern,
			Handler: workbench.NewFilesHandler(),
		}}
	}

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{Handlers: filesHandlers()})
	if err != nil {
		t.Fatalf("CreatePeer alice: %v", err)
	}
	t.Cleanup(func() { _ = alice.Close() })

	bob, err = entitysdk.CreatePeer(entitysdk.PeerConfig{Handlers: filesHandlers()})
	if err != nil {
		t.Fatalf("CreatePeer bob: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	return alice, bob, ctx, func() {
		t.Helper()

		// ⛔ **The port is chosen here rather than read back, and that is a
		// defect being worked around, not a style choice.**
		// `Peer.ListenWebSocketReady` binds its own `net.Listener` and never
		// assigns `p.listener`, so `Peer.Addr()` is **nil** for a ws-bound
		// peer and `"127.0.0.1:0"` would leave this test with no dial URL to
		// form. See `shellboot/listener_websocket_test.go` for what that costs
		// the product; it is routed to core-go.
		bindAddr := "127.0.0.1:" + freeLoopbackPort(t)

		ready := make(chan struct{})
		listenErr := make(chan error, 1)
		go func() {
			listenErr <- alice.ListenWebSocketReady(ctx, bindAddr, "/ws", ready)
		}()
		select {
		case <-ready:
		case err := <-listenErr:
			t.Fatalf("alice websocket listen on %s: %v", bindAddr, err)
		case <-time.After(5 * time.Second):
			t.Fatal("alice websocket listen timeout")
		}

		dialURL := "ws://" + bindAddr + "/ws"
		if _, err := bob.Connect(ctx, dialURL); err != nil {
			t.Fatalf("bob connect over websocket to %s: %v", dialURL, err)
		}
		t.Logf("folder road bound and dialled over WebSocket: %s", dialURL)
	}
}

// freeLoopbackPort binds port 0, reads the port the kernel gave it, and
// releases it. Inherently racy — something else may take the port in the
// window — and acceptable only because the alternative is not testing the ws
// road at all. ⚠ If this ever flakes, the fix is core-go reporting a ws
// listener's bound address, not a retry loop here.
func freeLoopbackPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe for a free port: %v", err)
	}
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		_ = ln.Close()
		t.Fatalf("probe address %q: %v", ln.Addr().String(), err)
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("release probe port: %v", err)
	}
	return port
}

// TestFolderFollow_ConvergesOverWebSocket is the falsifier for an assumption
// nothing in this repo had tested: *that the folder road works over the only
// transport a browser peer can offer.*
//
// It is the TCP test's assertions, unchanged, on a ws road: the catch-up run,
// a head-triggered run nobody asked for, and the record AND the bytes.
func TestFolderFollow_ConvergesOverWebSocket(t *testing.T) {
	alice, bob, ctx, connect := wsPullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "Followed over ws", "notes/a.md", []byte("first\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderFollowerGrants(alice.PeerID(), []string{folderID}),
		"test: bob follows this folder over websocket"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("StartFolderFollow over ws: %v", err)
	}
	t.Cleanup(func() { _ = follow.Stop() })

	first, ok := follow.Last()
	if !ok {
		t.Fatal("StartFolderFollow returned before its catch-up run — Last() is empty")
	}
	if first.Err != "" {
		t.Fatalf("the catch-up run failed over ws: %s", first.Err)
	}
	if !first.Converged() {
		t.Fatalf("the catch-up run did not converge over ws: %+v", first)
	}

	// The head-triggered leg. A subscription over a WebSocket is a different
	// path from a subscription over TCP, and this is the arm that exercises it.
	if _, err := workbench.WriteFilesFile(alice, folderID, "notes/b.md",
		[]byte("second, over a websocket, and nobody asked\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice's second write: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folderID), "second"); err != nil {
		t.Fatalf("alice's second commit: %v", err)
	}

	run := waitForRun(t, follow, 2, "alice's second commit moving her head, over ws")
	if run.Err != "" {
		t.Fatalf("run 2 failed over ws: %s", run.Err)
	}
	if !run.Converged() {
		t.Fatalf("run 2 did not converge over ws: %+v", run)
	}

	// The record AND the bytes. The byte leg is `app/files` `get-request` over
	// the same WebSocket, and it is the half most likely to differ by
	// transport, because it is the one bounded by the connection's frame
	// budget (A10-3).
	secondPath, err := filesplane.FilePath(folderID, "notes/b.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	ent, found := bob.Store().Get(secondPath)
	if !found {
		t.Fatalf("bob has no record at %s after the head-triggered run over ws", secondPath)
	}
	fd, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("bob's record at %s did not decode: %v", secondPath, err)
	}
	if !bob.Store().ContentStore().Has(fd.Content) {
		t.Fatalf("over a WebSocket bob holds the RECORD of notes/b.md and not its bytes (%s) — "+
			"the pull crossed and the byte leg did not, which is the half a records-only "+
			"assertion would have called green", fd.Content)
	}
}

// TestFolderFollow_WebSocketHolderDialledUs is increment 1's actual topology,
// and it is the one the TCP suite has no equivalent of.
//
// ⛔ **In the TCP fixture the FOLLOWER dials the HOLDER.** In increment 1 the
// browser dials us whichever way the folder flows, so when the browser is the
// holder, **we follow a folder across a connection we accepted.**
// `entitysdk/accepted_readback_test.go` measured that a dispatch out of that
// state reaches the dialer (559 µs, no renew needed). This asks the question
// one layer up: does a whole folder converge that way.
func TestFolderFollow_WebSocketHolderDialledUs(t *testing.T) {
	// bob holds the folder and dials; alice follows across what she accepted.
	alice, bob, ctx, connect := wsPullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, bob, "Held by the dialler", "notes/a.md", []byte("first\n"))
	if err := workbench.SaveAccessPolicy(bob.Store(), alice.PeerID(),
		workbench.FolderFollowerGrants(bob.PeerID(), []string{folderID}),
		"test: alice follows a folder bob holds, over a connection bob opened"); err != nil {
		t.Fatalf("write bob's policy: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, alice, folderID, bob.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("StartFolderFollow across an ACCEPTED connection: %v\n"+
			"  This is increment 1's topology: the browser dials us and holds the folder. "+
			"A failure here is the joint run failing, and it is ours.", err)
	}
	t.Cleanup(func() { _ = follow.Stop() })

	first, ok := follow.Last()
	if !ok {
		t.Fatal("StartFolderFollow returned before its catch-up run — Last() is empty")
	}
	if first.Err != "" {
		t.Fatalf("the catch-up run failed across an accepted connection: %s", first.Err)
	}
	if !first.Converged() {
		t.Fatalf("the catch-up run did not converge across an accepted connection: %+v", first)
	}

	firstPath, err := filesplane.FilePath(folderID, "notes/a.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	ent, found := alice.Store().Get(firstPath)
	if !found {
		t.Fatalf("alice has no record at %s — she followed a folder held by the peer that "+
			"dialled her and got nothing", firstPath)
	}
	fd, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("alice's record at %s did not decode: %v", firstPath, err)
	}
	if !alice.Store().ContentStore().Has(fd.Content) {
		t.Fatalf("alice holds the RECORD and not the bytes (%s) across a connection she "+
			"accepted — the pull works in that direction and the byte leg does not", fd.Content)
	}
}
