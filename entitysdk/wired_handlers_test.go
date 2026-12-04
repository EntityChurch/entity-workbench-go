package entitysdk

import (
	"sort"
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"
)

// wired_handlers_test.go — IS EVERY HANDLER THIS SDK CLAIMS TO WIRE
// ACTUALLY REGISTERED?
//
// ⛔ **The finding that earned this file: `ext/capability` was never
// wired, and nothing in the tree could tell.** `system/capability:revoke`
// answered `404 no handler for path: system/capability` on every peer
// this SDK has ever built, which made `unshare` unable to perform step 2
// of `APP-CONVENTION-SHARE` §3.1's two-operation MUST — while the verb
// reported step 1 and returned success.
//
// # Why nothing caught it for the lifetime of the SDK
//
// Three mechanisms lined up, and each is individually correct:
//
//  1. **No grant named the handler**, so nothing was ever refused for the
//     want of it. The connect-time grant filter DROPS a policy entry
//     naming a handler the peer does not register — specified behaviour,
//     and right — so an unregistered handler does not even produce a
//     rejected grant.
//  2. **The policy write needed no handler.** We write
//     `system/capability/policy/{peer}` as a tree write, so the half of
//     the capability surface we used daily never went near the handler.
//  3. **The missing operation had no test**, because the feature that
//     needed it was the one not built yet. The gap and the gap's gate
//     arrive together.
//
// ⇒ **An unregistered handler is indistinguishable from a working one
// until something dispatches to it.** Hence this file: it dispatches, and
// it compares the registry against what the SDK's own configuration
// surface promises.
//
// Tier: contract pin (structural gate).

// defaultWiredHandlers is every handler pattern a default [NewAppPeer]
// registers — the SDK's standing promise, as a list, so that removing a
// wiring block is a failing test rather than a silent 404 at the first
// caller.
//
// ⚠ **This list is a CLAIM, not a mirror of the code.** It is written by
// hand on purpose: a test that derived it from the registry would pass
// for any registry at all, including an empty one. When a handler is
// added, adding its line here is the deliberate act that says *this is
// now promised*.
var defaultWiredHandlers = []string{
	"local/files",
	"system/attestation",
	"system/capability",
	"system/clock",
	"system/compute",
	"system/content",
	"system/continuation",
	"system/handler",
	"system/history",
	"system/identity",
	"system/inbox",
	"system/network",
	"system/quorum",
	"system/revision",
	"system/role",
	"system/subscription",
}

// TestDefaultPeerRegistersEveryHandlerItPromises is the structural half.
func TestDefaultPeerRegistersEveryHandlerItPromises(t *testing.T) {
	ap, err := NewAppPeer()
	if err != nil {
		t.Fatalf("NewAppPeer: %v", err)
	}
	defer func() { _ = ap.Close() }()

	registered := map[string]bool{}
	for pattern := range ap.peer.Registry().Handlers() {
		registered[pattern] = true
	}

	var missing []string
	for _, want := range defaultWiredHandlers {
		if !registered[want] {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		var have []string
		for p := range registered {
			have = append(have, p)
		}
		sort.Strings(have)
		t.Errorf("a default peer does NOT register %v.\n"+
			"  Every operation of a missing handler answers `404 no handler for path`, and no\n"+
			"  grant will ever reference it — the connect-time filter drops entries naming an\n"+
			"  unregistered handler — so nothing else in this tree will tell you.\n"+
			"  registered: %v", missing, have)
	}
}

// TestCapabilityOperationsAreDispatchable is the regression gate for the
// finding itself, and it asserts the one thing that matters: **the
// handler answers.**
//
// It deliberately does not care what the answer IS. Every op below is
// called with a deliberately invalid or empty request, so a 400 or a 503
// is a pass — those are the handler deciding. The single failure
// condition is `no handler for path`, which is the dispatcher saying
// nobody is home.
func TestCapabilityOperationsAreDispatchable(t *testing.T) {
	ap, err := NewAppPeer()
	if err != nil {
		t.Fatalf("NewAppPeer: %v", err)
	}
	defer func() { _ = ap.Close() }()

	// revoke, through the real client, with a zero target refused
	// client-side — so this arm also pins that the client refuses it
	// before the wire rather than sending a request the spec forbids.
	if _, err := ap.RevokeCapability(hash.Hash{}, "gate"); err == nil {
		t.Error("RevokeCapability accepted a ZERO token hash; §10 requires a non-zero hash")
	} else if strings.Contains(err.Error(), "no handler for path") {
		t.Errorf("revoke's own client reports no handler: %v", err)
	}

	// A real, non-zero hash that names nothing. The handler must take
	// the request and write a marker (a revocation of an unknown token
	// is still a marker — S-7: the marker IS the revocation), or refuse
	// it on its own terms. Either way it must be REACHED.
	// Format byte 0 (ecf-sha256) plus a digest that is not all zeroes —
	// a well-formed 33-byte hash that names nothing. A nonzero FORMAT
	// byte is a different hash format and is refused at construction,
	// which is how the first draft of this arm turned itself into a skip.
	raw := make([]byte, 33)
	raw[1] = 0xAB
	target, herr := hash.FromBytes(raw)
	if herr != nil {
		t.Fatalf("cannot construct a well-formed target hash: %v", herr)
	}
	if _, err := ap.RevokeCapability(target, "gate"); err != nil {
		if strings.Contains(err.Error(), "no handler for path") {
			t.Fatalf("⛔ `system/capability` is not registered: %v\n"+
				"  `revoke` is the ONLY road to a revocation marker and the marker is the\n"+
				"  revocation, so a peer in this state cannot complete a withdrawal\n"+
				"  (APP-CONVENTION-SHARE §3.1, a MUST) — and `unshare` will still report\n"+
				"  its policy write as success.", err)
		}
		// Anything else is the handler deciding, which is the pass.
		t.Logf("revoke answered %v — reached, which is what this gate asserts", err)
	}

	// The issuance-record read path, which step 2 selects roots with. On
	// a fresh peer there are no records; the assertion is that asking is
	// not an error.
	roots, problems, lerr := ap.ListIssuedRoots()
	if lerr != nil {
		t.Errorf("ListIssuedRoots on a fresh peer: %v", lerr)
	}
	if len(problems) != 0 {
		t.Errorf("a fresh peer reports issuance-record problems: %v", problems)
	}
	// Not asserted as zero: a peer mints configured authority at
	// construction and may legitimately record it. The claim is only
	// that the read works and reports no problem.
	t.Logf("fresh peer holds %d issuance record(s)", len(roots))
}
