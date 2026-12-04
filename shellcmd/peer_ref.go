package shellcmd

import (
	"fmt"
	"strings"

	"entity-workbench-go/entitysdk"
)

// peer_ref.go — naming a peer that reached US.
//
// # The defect this file exists for
//
// Every folder verb resolved a peer through `sh.Conns[alias]` and nothing
// else, and only `connect` (or a remembered dial address) puts an entry
// there. **So a peer that dialed this shell had no name any verb would
// accept** — `peer ls` listed nothing, `folder share <id> <their-id>` and
// `folder follow <id> <their-id>` both answered *not connected*, and there
// was no argument that would work.
//
// ⛔ **That is not a missing nicety; it is the whole product for one class of
// peer.** A browser cannot listen. `entity-browser-rust` found this running
// the native shape of increment 1 against our shipped binary at `aa5284e`
// (their `BW-28d-2`, `crossimpl_a_peer_that_only_dials_in_joins_a_folder_…`):
// their peer dials our `entity-shell -listen ws://…`, we never dial them, and
// from there a person at this shell could neither share a folder with the page
// nor follow one it holds. Every cross-impl run that was green before this had
// **both** sides dialling (`scripts/folder-sync-ws.sh` phase 2), which is
// exactly the shape that cannot show it.
//
// # What a dialed-in peer gets, and what it does NOT get
//
// It gets a **name**: the id-derived short alias `rememberAddress` already
// mints (first 8 of the peer-id, lowercased), bound on first reference so
// `peer ls` shows it afterwards. A full peer-id is accepted too, so a caller
// that holds the id needs no alias at all.
//
// ⛔ **It does NOT get an address, and that is deliberate.** An inbound
// connection's observed remote address is the dialer's ephemeral source port —
// `127.0.0.1:50026`, which looks exactly like a dialable address and is
// refused (`share_op.go`'s `dialableAddressFor` note, measured). Recording it
// would make `refreshGrantConnection` tear down a working connection and fail
// to replace it, turning a share into an outage. So the adopted PeerConn
// carries `Address: ""`, `dialableAddressFor` keeps answering *nothing to
// dial*, and the grant applies at the handshake **they** make next. That is
// AP63's asymmetry (a dial-by-address authorizes the dialer only) surfacing in
// the one place it is load-bearing, and `entitysdk.ConnectedPeers`'s own doc
// comment already named it: *an inbound-only session is a peer that can reach
// us while we cannot dispatch to them — the state in which sharing is
// half-broken, and the most likely one.*
//
// Dispatch TO them over that connection is the kernel's §6.11 reentry, which
// this repo has measured (559 µs authorized / 442 µs refused over an accepted
// connection with no renew; core-go `-28-e` §1 confirms there is no ladder to
// remove). So `folder follow` across a connection they opened is dispatchable;
// what it is NOT is re-dialable.

// connForPeerRef turns a user-typed peer reference into a connection,
// accepting three spellings in this order:
//
//  1. an alias in this shell's table — what `connect` binds, unchanged;
//  2. a full peer-id with a live connection in either direction;
//  3. the id-derived short alias (first 8 of the peer-id, case-insensitive)
//     of a peer with a live connection.
//
// (2) and (3) adopt the peer into the alias table under its short alias, so
// the name is stable for every later verb, and are the arms that make a
// dialed-in peer nameable at all.
//
// The error names what was searched rather than restating the input: the
// failure a person actually has here is *I do not know what to type*, and
// "not connected: 2keff6wh" answered that with the thing they just typed.
//
// ⚠ **Not to be confused with `ShellWorkspace.resolvePeerRef`**, which the
// LOCAL-FILES mirror road uses and which is a different contract: it passes an
// unknown ref straight through AS a peer-id without checking that any such peer
// exists. That is why `share <root> <peer>` was never blocked the way `folder
// share` was — and it is also why a typo there writes a well-formed policy row
// for a peer that does not exist. Deliberately left alone here; the two roads
// are not being merged in a fix for a blocking defect.
func (sh *Shell) connForPeerRef(ref string) (*PeerConn, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fmt.Errorf("no peer named")
	}
	if pc, ok := sh.Conns[ref]; ok && pc != nil {
		return pc, nil
	}
	if sh.Local == nil || sh.Local.Peer == nil {
		return nil, notConnectedError(ref, nil)
	}

	live := liveRemotePeerIDs(sh.Local.Peer)

	// Arm 2: a full peer-id we hold a connection for.
	if _, ok := live[ref]; ok {
		return sh.adoptLivePeer(ref), nil
	}
	// Arm 3: the short id-derived alias, which is what a caller who has only
	// seen the first 8 of an id will type, and what `rememberAddress` mints.
	// Ambiguity is refused rather than resolved to whichever map entry came
	// first — two peers sharing an 8-char prefix is rare and silently acting
	// on the wrong one is not a thing to do with a grant.
	var matches []string
	lower := strings.ToLower(ref)
	for id := range live {
		if strings.HasPrefix(strings.ToLower(id), lower) {
			matches = append(matches, id)
		}
	}
	switch len(matches) {
	case 0:
		return nil, notConnectedError(ref, live)
	case 1:
		return sh.adoptLivePeer(matches[0]), nil
	default:
		return nil, fmt.Errorf("%q matches %d connected peers — name one in full",
			ref, len(matches))
	}
}

// liveRemotePeerIDs is the set of peer-ids this peer holds a connection for,
// in either direction, excluding ourselves.
//
// Inbound is the arm that matters and it is also the arm that is easy to lose:
// `ConnectedPeers` reports both directions, and a filter for `Outbound()` here
// would reintroduce the exact defect this file fixes.
func liveRemotePeerIDs(ap *entitysdk.AppPeer) map[string]string {
	out := map[string]string{}
	self := ap.PeerID()
	for _, info := range ap.ConnectedPeers() {
		if info.PeerID == "" || info.PeerID == self {
			continue
		}
		// Last writer wins on direction; the id is what we key on, and a peer
		// connected both ways is still one peer.
		out[info.PeerID] = info.Direction
	}
	return out
}

// adoptLivePeer binds the id-derived short alias for a peer we hold a live
// connection to but have no alias for, and returns it. Address is left empty
// — see this file's header.
//
// If the short alias is taken by somebody else, the PeerConn is returned
// WITHOUT being bound: the verb still works (it needs a peer-id), and
// inventing a second name for a peer that already has one is the thing
// `rememberAddress` deliberately does not do.
func (sh *Shell) adoptLivePeer(peerID string) *PeerConn {
	if alias := sh.AliasFor(peerID); alias != "" {
		if pc, ok := sh.Conns[alias]; ok && pc != nil {
			return pc
		}
	}
	pc := &PeerConn{
		Alias:  shortPeerAlias(peerID),
		PeerID: peerID,
		Peer:   sh.Local.Peer,
	}
	if pc.Alias == "" {
		pc.Alias = peerID
		return pc
	}
	if _, taken := sh.Conns[pc.Alias]; taken {
		return pc
	}
	sh.addConn(pc)
	return pc
}

// shortPeerAlias is the id-derived alias shape, spelled once. It is
// `rememberAddress`'s, and the two must not drift: a peer adopted here and
// then dialed must land on the same name, or a person gets two aliases for
// one peer.
func shortPeerAlias(peerID string) string {
	short := peerID
	if len(short) > 8 {
		short = short[:8]
	}
	alias, err := NormalizeAlias(strings.ToLower(short))
	if err != nil || alias == "" || IsReservedAlias(alias) {
		return ""
	}
	return alias
}

// notConnectedError says what was searched and what the person can type,
// because the state it reports is one where they have no way to guess.
func notConnectedError(ref string, live map[string]string) error {
	if len(live) == 0 {
		return fmt.Errorf("not connected: %s — no alias of that name, and this peer holds "+
			"no connection to anybody (`connect <alias> <addr>` dials one; a peer that dials "+
			"US is nameable by its peer-id as soon as it does)", ref)
	}
	var ids []string
	for id, dir := range live {
		ids = append(ids, fmt.Sprintf("%s (%s)", shortOrFull(id), dir))
	}
	return fmt.Errorf("not connected: %s — no alias of that name and no connected peer with "+
		"that id. Connected now: %s. Name one by its peer-id or the first 8 of it",
		ref, strings.Join(ids, ", "))
}

func shortOrFull(peerID string) string {
	if len(peerID) > 8 {
		return peerID[:8]
	}
	return peerID
}
