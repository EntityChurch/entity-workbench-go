package shellboot_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"entity-workbench-go/shellboot"
)

// listener_websocket_test.go — what a ws listener publishes about itself.
//
// Tier: Go package integration (a real bind, a real self-published profile).
//
// # The defect these arms were written for
//
// `listener.go`'s read-back says why it exists, in its own comment: *"With
// port 0 — which the fallback always uses and which a caller may ask for
// directly — the requested address names no port at all, and every downstream
// consumer (advertise, mDNS, the panel, the operator) needs the real one."*
//
// ⛔ **On the `ws` road that read-back cannot happen.** core-go's
// `Peer.ListenWebSocketReady` binds its own `net.Listener` and never assigns
// `p.listener`, so `Peer.Addr()` returns **nil** for a ws-bound peer
// (`core/peer/peer.go`, `Addr` and `ListenWebSocketReady`). The guard at
// `listener.go:168` is `if addr := ap.Addr(); addr != nil`, so it simply does
// not fire, `BoundAddr` keeps the address we *asked* for, and:
//
//   - `advertiseListener` publishes a transport profile built from it — for an
//     ephemeral bind that is a dial URL naming **port 0**, which no peer can
//     dial and which is published with no error;
//   - mDNS resolves its port from `Peer.Addr()` too (`entitysdk/app.go`'s
//     `mdnsResolver`), so a ws peer announces nothing and `AnnounceErr` carries
//     *"peer not listening"* about a peer that is listening;
//   - `Summary()` tells the operator it is listening on the port they typed.
//
// **Why it matters now, rather than as a tidy-up:** `FILES` increment 1 is one
// folder held between a browser peer and us, a browser cannot listen, so the
// joint run is over ws. A concrete `-listen ws://host:9100/ws` is unaffected —
// the asked-for address *is* the bound one. **The ephemeral path is not**, and
// `ListenFallback` reaches it on its own the moment a port is in use.
//
// ⚠ **The upstream half is routed, not fixed here** — reporting a ws
// listener's bound address is core-go's to add. What is ours is the lie: a
// profile we publish knowing we could not read the port back. These arms pin
// the honest behaviour.

// TestBringUpListener_WebSocketConcretePortIsDialable is the control arm, and
// it is load-bearing: without it, the arms below are satisfied by a ws bind
// that is broken in every case rather than only the ephemeral one.
func TestBringUpListener_WebSocketConcretePortIsDialable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t.Setenv("HOME", t.TempDir())

	port := freeLoopbackPortForWS(t)
	cfg := shellboot.Config{
		LocalAlias: "ws-concrete",
		ListenAddr: "ws://127.0.0.1:" + port + "/ws",
	}
	ap, _, err := shellboot.Bootstrap(ctx, cfg)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	defer func() { _ = ap.Close() }()

	li, err := shellboot.BringUpListener(ctx, ap, cfg)
	if err != nil {
		t.Fatalf("BringUpListener on a concrete ws port: %v", err)
	}
	defer li.Cancel()

	t.Logf("ws concrete: BoundAddr=%q AdvertisedURL=%q AdvertiseErr=%v AnnounceErr=%v",
		li.BoundAddr, li.AdvertisedURL, li.AdvertiseErr, li.AnnounceErr)

	if !strings.Contains(li.BoundAddr, port) {
		t.Errorf("BoundAddr = %q, want it to name the port we bound (%s)", li.BoundAddr, port)
	}
	if li.AdvertisedURL == "" {
		t.Errorf("a ws listener on a concrete port published no profile (AdvertiseErr=%v) — "+
			"a peer that publishes no profile cannot be reconnected to by peer-id", li.AdvertiseErr)
	}
	if !strings.HasPrefix(li.AdvertisedURL, "ws://") {
		t.Errorf("AdvertisedURL = %q, want a ws:// dial URL", li.AdvertisedURL)
	}
	if strings.Contains(li.AdvertisedURL, ":0/") {
		t.Errorf("AdvertisedURL = %q names port 0 on a concrete bind", li.AdvertisedURL)
	}
}

// TestBringUpListener_WebSocketEphemeralPublishesThePortTheKernelChose is the
// arm that was red, then honest-degraded, and is now the fix.
//
// ⭐ **The history is the point, so it is kept.** This arm first pinned
// *honesty, not success*: we could not read an ephemeral ws port back, so the
// requirement was to publish nothing and say why rather than advertise
// `ws://host:0/ws` to the implementation in the middle of a joint run. The
// read-back was core-go's to add, was routed as `W-27f-1`, and **was built at
// core-go `3957f6f2`** (`Peer.WebSocketAddrs`) and adopted here in
// `AppPeer.ListenAddrForDiscovery`.
//
// ⚠ **The assertion therefore INVERTS, and that is what adopting a fix looks
// like**: `PortUnknown` must now be false and the profile must name the port
// the kernel chose. Witnessed: with the adoption in place and this arm still
// asserting the degraded shape, it failed on `PortUnknown is false` and on a
// `Summary()` that no longer says *cannot read back* — the gate reporting that
// the gap closed. The degraded path is not deleted, it is now unreachable on
// this road, and `ListenAddrForDiscovery`'s empty return still governs it.
func TestBringUpListener_WebSocketEphemeralPublishesThePortTheKernelChose(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t.Setenv("HOME", t.TempDir())

	cfg := shellboot.Config{
		LocalAlias: "ws-ephemeral",
		ListenAddr: "ws://127.0.0.1:0/ws",
	}
	ap, _, err := shellboot.Bootstrap(ctx, cfg)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	defer func() { _ = ap.Close() }()

	li, err := shellboot.BringUpListener(ctx, ap, cfg)
	if err != nil {
		t.Fatalf("BringUpListener on an ephemeral ws port: %v", err)
	}
	defer li.Cancel()

	t.Logf("ws ephemeral: BoundAddr=%q AdvertisedURL=%q AdvertiseErr=%v AnnounceErr=%v",
		li.BoundAddr, li.AdvertisedURL, li.AdvertiseErr, li.AnnounceErr)

	if strings.Contains(li.AdvertisedURL, ":0/") || strings.HasSuffix(li.AdvertisedURL, ":0") {
		t.Errorf("published %q as this peer's dial URL. Port 0 is not an address: a peer that "+
			"reads this profile dials nothing, and we reported no error.", li.AdvertisedURL)
	}
	if li.AdvertisedURL == "" {
		t.Errorf("an ephemeral ws bind published NO profile (AdvertiseErr=%v). The port is "+
			"readable now (Peer.WebSocketAddrs, W-27f-1), so declining to publish is no "+
			"longer the honest answer — it is a peer nothing can reconnect to by peer-id",
			li.AdvertiseErr)
	}

	// ⭐ The inverted assertions: the port is knowable, so it must be known.
	if li.PortUnknown {
		t.Error("PortUnknown is true on an ephemeral ws bind. The kernel reports the port it " +
			"chose (Peer.WebSocketAddrs); reporting it as unknown is now a lie in the other " +
			"direction, and the operator's line says 'cannot read back' about a port we can")
	}
	if _, port, perr := net.SplitHostPort(li.BoundAddr); perr != nil || port == "0" || port == "" {
		t.Errorf("BoundAddr = %q on an ephemeral ws bind, want the port the kernel chose "+
			"(SplitHostPort err=%v)", li.BoundAddr, perr)
	}
	if s := li.Summary(); strings.Contains(s, "cannot read back") {
		t.Errorf("Summary() = %q — it still tells the operator the port is unreadable", s)
	}

	// ⚠ **And mDNS, which is the consumer that reported "peer not listening"
	// about a peer that was listening.** It resolves its port through the same
	// accessor, so it is fixed by the same adoption — and it is asserted here
	// because nothing else in the suite would notice it regressing. An
	// environment with no multicast is a skip, not a failure.
	if li.AnnounceErr != nil && strings.Contains(li.AnnounceErr.Error(), "not listening") {
		t.Errorf("Announce reported %v about a ws peer bound on %s — the mDNS resolver is not "+
			"reading the ws port back", li.AnnounceErr, li.BoundAddr)
	}
}

// freeLoopbackPortForWS binds port 0, reads the port back, and releases it.
// Racy by nature, and only needed because a ws listener will not tell us its
// own port — which is the defect under test.
func freeLoopbackPortForWS(t *testing.T) string {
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
