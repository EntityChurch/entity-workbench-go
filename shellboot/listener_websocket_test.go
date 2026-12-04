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

// TestBringUpListener_WebSocketEphemeralDoesNotPublishAPortItCannotRead is the
// arm that was red.
//
// ⭐ **The assertion is honesty, not success.** We cannot know the port — that
// is core-go's gap and it is routed. What we must not do is publish
// `ws://host:0/ws` as a dialable profile and report no error, because the
// failure then surfaces at whoever tries to dial us, which is the other
// implementation in the middle of a joint run.
func TestBringUpListener_WebSocketEphemeralDoesNotPublishAPortItCannotRead(t *testing.T) {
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
			"reads this profile dials nothing, and we reported no error. Either read the bound "+
			"port back or decline to publish and say why.", li.AdvertisedURL)
	}
	if li.AdvertisedURL == "" && li.AdvertiseErr == nil {
		t.Error("no profile published and no reason given — an operator asking " +
			"\"why can nobody reach me?\" is answered by the error fields and by nothing else")
	}

	// The operator-facing line must not present a port that was never bound
	// as an ordinary successful bind.
	if !li.PortUnknown {
		t.Error("PortUnknown is false on a ws bind whose port cannot be read back — " +
			"BoundAddr then reads as though port 0 were bound")
	}
	if s := li.Summary(); !strings.Contains(s, "cannot read back") {
		t.Errorf("Summary() = %q — it reports port 0 as though it were bound, and an operator "+
			"who takes it at face value hands out an address nothing can dial", s)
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
