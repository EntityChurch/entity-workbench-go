package shellcmd

import (
	"fmt"
	"sort"

	"entity-workbench-go/entitysdk"
)

// cmdPeer dispatches `peer <subcommand>` — the peer-management surface
// per GUIDE-SHELL-FRAMING.md Tier E. Complements `connect`/`disconnect`
// (lifecycle) and `info` (single-peer details) with list + rename.
//
// Subcommands:
//
//	peer ls                   — compact list of all known peers
//	peer info [alias]         — detailed info (delegates to cmdInfo)
//	peer rename <old> <new>   — change the alias bound to a peer
func cmdPeer(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: peer <ls|status|info|rename> [args]")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ls", "list":
		return cmdPeerLs(sh, rest)
	case "info", "show":
		return cmdInfo(sh, rest)
	case "status":
		return cmdPeerStatus(sh, rest)
	case "rename", "mv":
		return cmdPeerRename(sh, rest)
	default:
		return Result{}, fmt.Errorf("unknown peer subcommand: %s", sub)
	}
}

// cmdPeerLs lists known peers in compact "alias  peer-id  addr" form.
// Local peer always appears first; remote peers follow in alias order.
func cmdPeerLs(sh *Shell, _ []string) (Result, error) {
	if sh.Local == nil {
		return MessageResult("(no local peer)"), nil
	}
	lines := []string{
		fmt.Sprintf("%-16s  %-14s  %s", "ALIAS", "PEER-ID", "ADDRESS"),
	}
	lines = append(lines, formatPeerRow(sh.Local, true))

	aliases := make([]string, 0, len(sh.Conns))
	for a := range sh.Conns {
		aliases = append(aliases, a)
	}
	sort.Strings(aliases)
	for _, a := range aliases {
		lines = append(lines, formatPeerRow(sh.Conns[a], false))
	}

	// ⛔ **Peers that reached US, which this listing could not see.** The alias
	// table is what `connect` writes, so a peer that dialed this shell appeared
	// nowhere — `entity-browser-rust` recorded *"W `peer ls` lists nothing"*
	// one row above the share that then failed (`BW-28d-2`). The verbs accept
	// such a peer now (`peer_ref.go`), and a name a person cannot discover is
	// D23's shape all over again: they would have to already know the peer-id
	// to type it.
	if unnamed := sh.unaliasedLivePeers(); len(unnamed) > 0 {
		lines = append(lines, "",
			fmt.Sprintf("%-16s  %-14s  %s", "(no alias)", "PEER-ID", "DIRECTION"))
		for _, p := range unnamed {
			short := p.PeerID
			if len(short) > 14 {
				short = short[:14]
			}
			lines = append(lines, fmt.Sprintf("%-16s  %-14s  %s",
				shortPeerAlias(p.PeerID), short, p.Direction+" (connected now)"))
		}
		lines = append(lines,
			"",
			"  These dialed us, so there is no address to dial back. Name one by the",
			"  alias in the first column, or by its peer-id, and it is bound from then on.")
	}
	return LinesResult(lines), nil
}

// unaliasedLivePeers is every peer holding a live connection that this shell
// has no alias for, in peer-id order.
func (sh *Shell) unaliasedLivePeers() []entitysdk.PeerInfo {
	if sh.Local == nil || sh.Local.Peer == nil {
		return nil
	}
	var out []entitysdk.PeerInfo
	seen := map[string]bool{}
	self := sh.Local.Peer.PeerID()
	for _, info := range sh.Local.Peer.ConnectedPeers() {
		if info.PeerID == "" || info.PeerID == self || seen[info.PeerID] {
			continue
		}
		if sh.AliasFor(info.PeerID) != "" {
			continue
		}
		seen[info.PeerID] = true
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PeerID < out[j].PeerID })
	return out
}

func formatPeerRow(pc *PeerConn, local bool) string {
	short := pc.PeerID
	if len(short) > 14 {
		short = short[:14]
	}
	alias := pc.Alias
	if local {
		alias += " *"
	}
	addr := pc.Address
	if addr == "" {
		// ⚠ **"(local)" for an empty address was true until peers could be
		// adopted from an inbound connection.** One of those has no address on
		// purpose (an inbound connection's remote address is the dialer's
		// ephemeral port, and dialling it is refused), and printing it as
		// *local* would say a remote peer is this machine.
		if local {
			addr = "(local)"
		} else {
			addr = "(they dialed us — no address to dial back)"
		}
	}
	return fmt.Sprintf("%-16s  %-14s  %s", alias, short, addr)
}

// cmdPeerRename retags a known peer with a new alias. The local peer
// alias and any reserved built-in pronouns are protected.
func cmdPeerRename(sh *Shell, args []string) (Result, error) {
	if len(args) < 2 {
		return Result{}, fmt.Errorf("usage: peer rename <old> <new>")
	}
	oldAlias := args[0]
	newAlias, err := NormalizeAlias(args[1])
	if err != nil {
		return Result{}, fmt.Errorf("peer rename: %w", err)
	}
	if IsReservedAlias(newAlias) {
		return Result{}, fmt.Errorf("peer rename: %q is reserved", newAlias)
	}
	if _, exists := sh.Conns[newAlias]; exists {
		return Result{}, fmt.Errorf("peer rename: %q already in use", newAlias)
	}

	pc, err := PeerRename(sh, oldAlias, newAlias)
	if err != nil {
		return Result{}, err
	}
	return MessageResult(fmt.Sprintf("renamed %s → %s (peer-id %s)", oldAlias, newAlias, shortID(pc.PeerID))), nil
}

// PeerRename is the exported verb-op (GUIDE-SHELL-FRAMING.md §8.1).
// Retags a known connection from oldAlias to newAlias. The local peer
// rename is allowed but updates sh.Local.Alias in place.
//
// Returns the updated PeerConn so callers can confirm the binding.
// Errors on unknown old alias.
func PeerRename(sh *Shell, oldAlias, newAlias string) (*PeerConn, error) {
	if sh.Local != nil && sh.Local.Alias == oldAlias {
		sh.Local.Alias = newAlias
		sh.peerMap[sh.Local.PeerID] = newAlias
		return sh.Local, nil
	}
	pc, ok := sh.Conns[oldAlias]
	if !ok {
		return nil, fmt.Errorf("peer rename: unknown alias %q", oldAlias)
	}
	delete(sh.Conns, oldAlias)
	delete(sh.peerMap, pc.PeerID)
	pc.Alias = newAlias
	sh.Conns[newAlias] = pc
	sh.peerMap[pc.PeerID] = newAlias
	return pc, nil
}

func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:12] + "..."
}
