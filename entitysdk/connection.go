package entitysdk

import (
	"context"
	"net"
	"strings"

	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/peer"
)

// Connection is a connection to a remote peer. This is the
// entity-core-go Connection type, re-exported for SDK consumers.
// After Connect returns, the handshake has completed: ConnState()
// carries RemotePeerID and Session() carries the exchanged
// capability.
type Connection = peer.Connection

// Connect dials addr and performs the HELLO → AUTHENTICATE handshake
// per SDK-OPERATIONS §7.1. The transport is selected by URL scheme:
//
//   - "ws://..." / "wss://..." → core-go ConnectWebSocket (V7 §6.5.2b).
//   - anything else (incl. bare host:port and "tcp://...") → TCP.
//
// The returned Connection is ready for dispatched operations. Errors
// follow the spec error model:
//
//   - 500  Transport error (dial failed).
//   - 403  Handshake failed (signature / protocol / rejected).
//
// The connection is pooled by the local peer and reused for
// subsequent operations targeting the same remote peer ID.
//
// # This is a DISCOVERY dial, and under a session that has to be said out loud
//
// `§4.7` as amended by `S-2` makes **dialing name the peer**: on a session the
// responder's proof MUST name the peer the initiator expected, and a dial with
// no expected peer is a *discovery dial* that has to be asked for explicitly.
// Dialing an address and accepting whoever answers is exactly that, so this
// function says so with [peer.AcceptAnyPeer] rather than leaving the kernel to
// refuse the dial.
//
// ⚠ **It is permitted and it has a cost, which the kernel states and this
// doc repeats rather than hides:** an active party on the path that answers the
// dial learns the initiator's identity, because authenticate follows whatever
// key answered. **A caller that knows which peer it wants should call
// [AppPeer.ConnectExpecting]** — the roster, a share, a published-root read and
// every dispatched remote op all know the peer-id, and naming it is free.
//
// This is not a behaviour change: before the session was switched on, this
// dial accepted whoever answered and could not have done otherwise. What
// changed is that the posture is now declared.
func (a *AppPeer) Connect(ctx context.Context, addr string) (*Connection, error) {
	return a.connect(ctx, addr, "")
}

// ConnectExpecting dials addr and requires the responder to prove it is
// peerID (§4.7 as amended by S-2).
//
// **Prefer it to [AppPeer.Connect] wherever the peer is known.** The
// difference is not cosmetic: here a party that answers the address and cannot
// prove that identity gets nothing, and learns nothing about who dialled,
// because this peer sends no frame until the responder's proof has verified
// over the session.
func (a *AppPeer) ConnectExpecting(ctx context.Context, addr, peerID string) (*Connection, error) {
	if peerID == "" {
		return nil, NewError(400, "invalid_peer",
			"ConnectExpecting with no peer-id; use Connect for a discovery dial, which says so")
	}
	if err := crypto.PeerID(peerID).Validate(); err != nil {
		return nil, WrapError(400, "invalid_peer",
			"expected peer-id "+peerID+" is not a valid V7 §1.5 peer-id", err)
	}
	return a.connect(ctx, addr, crypto.PeerID(peerID))
}

// connect is the dial both entry points share. An empty `expect` means a
// discovery dial.
func (a *AppPeer) connect(ctx context.Context, addr string, expect crypto.PeerID) (*Connection, error) {
	if addr == "" {
		return nil, NewError(400, "invalid_address", "empty connect address")
	}

	var conn *Connection
	var err error
	if strings.HasPrefix(addr, "ws://") || strings.HasPrefix(addr, "wss://") {
		conn, err = a.peer.ConnectWebSocket(ctx, addr)
	} else {
		// core-go's TCP Connect does net.Dial("tcp", addr) — passing a
		// "tcp://host:port" URL straight through trips
		// net.SplitHostPort's "too many colons" check. Strip the scheme
		// here so callers can pass either bare host:port or the URL
		// form (symmetric with RegisterRemote below).
		conn, err = a.peer.Connect(ctx, strings.TrimPrefix(addr, "tcp://"))
	}
	if err != nil {
		return nil, WrapError(500, "transport_failed", "dial "+addr, err)
	}
	// Declared BEFORE PerformConnect, because the session's first act is the
	// responder's proof and the expectation is what that proof is checked
	// against. Setting it afterwards would be checking nothing.
	if expect != "" {
		conn.ExpectPeer(expect)
	} else {
		conn.AllowDiscovery(peer.AcceptAnyPeer)
	}
	if err := conn.PerformConnect(ctx); err != nil {
		conn.Close()
		return nil, WrapError(403, "handshake_failed", "handshake with "+addr, err)
	}

	cs := conn.ConnState()
	if cs == nil || cs.RemotePeerID == "" {
		conn.Close()
		return nil, NewError(500, "handshake_incomplete",
			"handshake completed without remote peer-id")
	}
	peerID := crypto.PeerID(cs.RemotePeerID)

	// Seed the transport-profile entity so the dispatcher's remote
	// path can resolve {peerID} → addr if the pool entry is later
	// evicted. Core-go has one RegisterRemote* per transport; route
	// by the same scheme we dialed with. Strip a "tcp://" prefix the
	// caller may have included — RegisterRemote (TCP) expects bare
	// host:port.
	var regErr error
	switch {
	case strings.HasPrefix(addr, "ws://"), strings.HasPrefix(addr, "wss://"):
		regErr = a.peer.RegisterRemoteWS(peerID, addr)
	case strings.HasPrefix(addr, "tcp://"):
		regErr = a.peer.RegisterRemote(peerID, strings.TrimPrefix(addr, "tcp://"))
	default:
		regErr = a.peer.RegisterRemote(peerID, addr)
	}
	if regErr != nil {
		conn.Close()
		return nil, WrapError(500, "register_remote_failed",
			"register transport for "+string(peerID), regErr)
	}

	// Cache the connection in the remote pool so subsequent dispatched
	// ops reuse it instead of dialing fresh. If a race resolved in favor
	// of an existing pool entry, AddRemoteConnection closes our conn and
	// returns the pooled one — callers see whichever connection the pool
	// is using, never an orphan.
	pooled, err := a.peer.AddRemoteConnection(peerID, conn)
	if err != nil {
		conn.Close()
		return nil, WrapError(500, "pool_insert_failed",
			"add remote connection for "+string(peerID), err)
	}
	return pooled, nil
}

// Disconnect closes the cached pooled connection (if any) to the
// remote peer-id and removes its transport-address entry from the
// local peer's tree. After Disconnect, dispatching to URIs naming
// peerID will fail address resolution unless re-registered via
// Connect or RegisterRemote.
//
// No-op if the peer-id is not currently known. Safe to call after
// the connection has been closed by the remote side.
func (a *AppPeer) Disconnect(peerID string) {
	if peerID == "" {
		return
	}
	a.peer.RemoveRemote(crypto.PeerID(peerID))
}

// Listen binds the configured listen address and accepts incoming
// connections until ctx is cancelled. Requires PeerConfig.ListenAddr
// to be set at CreatePeer time.
//
// Per SDK-OPERATIONS §7.2, returns 400 if no address was configured
// and 500 on transport failure.
func (a *AppPeer) Listen(ctx context.Context) error {
	if err := a.peer.Listen(ctx); err != nil {
		// Distinguish the "no listen address" config error from
		// generic transport errors.
		if err.Error() == "no listen address configured" {
			return NewError(400, "no_listen_addr",
				"Listen called on peer built without ListenAddr")
		}
		return WrapError(500, "listen_failed", "listen", err)
	}
	return nil
}

// ListenReady is like Listen but closes `ready` once the listener is
// bound and accepting. Useful for tests that need to synchronize a
// client Connect against the server's accept loop.
func (a *AppPeer) ListenReady(ctx context.Context, ready chan struct{}) error {
	if err := a.peer.ListenReady(ctx, ready); err != nil {
		if err.Error() == "no listen address configured" {
			return NewError(400, "no_listen_addr",
				"ListenReady called on peer built without ListenAddr")
		}
		return WrapError(500, "listen_failed", "listen", err)
	}
	return nil
}

// ListenWebSocketReady binds an HTTP listener at addr that upgrades
// urlPath to WebSocket and serves accepted connections through the
// same handshake path TCP uses (V7 §6.5.2b). If urlPath is empty,
// core-go defaults to "/ws".
//
// ready, if non-nil, is closed once the underlying listener is
// bound — mirrors ListenReady's contract.
//
// Returns when ctx is cancelled or the listener exits.
// ⚠ **It records addr on the AppPeer before binding** — see
// [AppPeer.ListenAddrForDiscovery]. core-go reports nothing about a ws
// listener through `Peer.Addr()`, so this wrapper is the only place in the
// process that ever knows the address, and a consumer that cannot find out is
// a peer that cannot be announced or advertised.
func (a *AppPeer) ListenWebSocketReady(ctx context.Context, addr, urlPath string, ready chan struct{}) error {
	a.setWSListenAddr(addr)
	if err := a.peer.ListenWebSocketReady(ctx, addr, urlPath, ready); err != nil {
		a.setWSListenAddr("")
		return WrapError(500, "listen_failed", "websocket listen "+addr, err)
	}
	return nil
}

func (a *AppPeer) setWSListenAddr(addr string) {
	a.wsListenMu.Lock()
	a.wsListenAddr = addr
	a.wsListenMu.Unlock()
}

// ListenAddrForDiscovery reports the address this peer accepts connections on,
// as a string, for the consumers that need a port: mDNS announcement, the
// self-published transport profile, and the operator's summary line.
//
// It reads, in order: the kernel's TCP read-back ([AppPeer.Addr]); the
// kernel's **ws** read-back (`Peer.WebSocketAddrs`); then the address a ws bind
// was asked for, which is all this process knows before that bind completes.
//
// ⭐ **The ws read-back is `W-27f-1`, built at core-go `3957f6f2`** on this
// seat's finding that `Peer.Addr()` covers a TCP listener only, so every
// ws-bound peer announced nothing. Preferring it is what makes **a `:0` bind
// announceable**: the kernel chose the port, and that is the one place the
// choice is readable. `Addr()` stays the TCP listener's, so a peer holding both
// is not ambiguous — and this returns the TCP one first for exactly that
// reason.
//
// ⛔ **An empty return still means "this peer cannot say where it is
// listening", and callers MUST treat it as that rather than substituting a
// guess.** What reaches it is now only the window before a bind completes: a
// requested `:0` is a bind instruction, not a dial target, so it is never
// published as one.
func (a *AppPeer) ListenAddrForDiscovery() string {
	if addr := a.peer.Addr(); addr != nil {
		return addr.String()
	}
	// ⚠ **Bind order, first entry.** A peer holding several ws listeners has
	// no one address, and discovery announces one; the first bind is the one
	// this wrapper's own `wsListenAddr` would have reported, so preferring it
	// changes no existing answer except by making it accurate.
	if addrs := a.peer.WebSocketAddrs(); len(addrs) > 0 && addrs[0] != nil {
		return addrs[0].String()
	}
	a.wsListenMu.Lock()
	ws := a.wsListenAddr
	a.wsListenMu.Unlock()
	if ws == "" {
		return ""
	}
	// Port 0 is not an address. Say unknown rather than something unusable.
	// Reached only before the listener binds — after it binds, the read-back
	// above answers with the port the kernel actually chose.
	if _, port, err := net.SplitHostPort(ws); err != nil || port == "0" {
		return ""
	}
	return ws
}

// Addr returns the listener's bound address, or nil if this peer is
// not listening.
func (a *AppPeer) Addr() net.Addr {
	return a.peer.Addr()
}
