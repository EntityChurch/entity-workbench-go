package shellcmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// cmd_folder_dial_in_test.go — **the shape a browser is in.**
//
// Tier: integration over two real peers, two shells and a real connection
// (TESTING-STRATEGY §3).
//
// Every cross-implementation folder run that was green before 2026-11-28 had
// BOTH peers dial (`scripts/folder-sync-ws.sh` phase 2), and that is the one
// configuration in which this defect is invisible. `entity-browser-rust` ran
// the other shape — their peer dials our `entity-shell -listen ws://…` and we
// never dial them, because **a browser cannot listen** — and increment 1 was
// blocked at our first step: `peer ls` listed nothing and both `folder share`
// and `folder follow` answered *not connected* for the short alias AND for the
// full peer-id. There was no argument that worked (`BW-28d-2`).
//
// The two arms below are that run, in-process:
//
//   - `…ADialedInPeerIsNameable` — the holder is ours, the dialer is theirs.
//   - `…AFollowOfADialerTurnsVersionsOn` — `BW-28e-1`: the follow that joins
//     left versions OFF at the follower, so the follower's own edits minted no
//     version and never travelled, with both ends reporting success.
//
// ⚠ **Neither arm asserts on a reconnect.** A peer that dialed us cannot be
// dialled back (its observed address is an ephemeral source port), so the
// grant lands at the handshake THEY make next — which is why browser-rust's
// own gate allows one re-dial. Asserting delivery here would be asserting
// something this process cannot cause.

// TestCmdFolder_ADialedInPeerIsNameable is the arm that was red before
// `peer_ref.go`: a peer with no alias, which we cannot dial, reached us, and a
// person at this shell can name it.
func TestCmdFolder_ADialedInPeerIsNameable(t *testing.T) {
	holderSh, dialerSh, _, addr := followPair(t)

	folder, err := workbench.CreateFilesFolder(holderSh.Local.Peer.Store(), "Shared with a page")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}

	// THEY dial US, and we never dial them. This is the only connection in
	// this test, and it is in the direction a browser can make.
	run(t, dialerSh, cmdConnect, "holder", addr)
	dialerID := dialerSh.Local.Peer.PeerID()

	// Give the accept side a moment to finish the session handshake, which is
	// what populates the inbound connection's remote peer-id.
	if !pollUntil(5*time.Second, func() bool {
		for _, p := range holderSh.Local.Peer.ConnectedPeers() {
			if p.PeerID == dialerID {
				return true
			}
		}
		return false
	}) {
		t.Fatal("the holder never saw an inbound connection from the dialer")
	}

	// (1) Discoverability. A name a person cannot find is not a surface.
	listed := run(t, holderSh, cmdPeer, "ls")
	if !strings.Contains(listed, dialerID[:8]) {
		t.Errorf("`peer ls` does not show the peer that dialed us, so a person has no way to "+
			"learn what to type: %q", listed)
	}
	if !strings.Contains(listed, "inbound") {
		t.Errorf("`peer ls` does not say the connection is inbound, which is the whole reason "+
			"it cannot be dialled back: %q", listed)
	}

	// (2) The share, by the short id-derived alias — browser-rust's first
	// attempt, which answered `not connected: 2keff6wh`.
	short := strings.ToLower(dialerID[:8])
	out := run(t, holderSh, cmdFolder, "share", folder.ID, short)
	if !strings.Contains(out, "may now read folder "+folder.ID) {
		t.Fatalf("`folder share <id> <short-alias-of-a-dialed-in-peer>` said: %q", out)
	}
	// The honest sentence about when it takes effect, for a peer we cannot
	// reconnect: a grant is authority at a handshake, and the next handshake
	// is theirs to make.
	if !strings.Contains(out, "next handshake") {
		t.Errorf("the share does not say the grant waits for their next handshake, which for a "+
			"peer we cannot dial is the only way it ever applies: %q", out)
	}

	// (3) The grant is keyed on the peer-id, not on the name we resolved
	// through. That is the claim that makes the alias arm safe.
	shares, undecodable := workbench.LoadFilesShares(holderSh.Local.Peer.Store())
	if len(undecodable) > 0 {
		t.Fatalf("undecodable share records: %v", undecodable)
	}
	found := false
	for _, s := range shares {
		if s.FolderID == folder.ID && s.PeerID == dialerID {
			found = true
		}
	}
	if !found {
		t.Fatalf("the share was not recorded against the dialer's peer-id %s: %+v", dialerID, shares)
	}

	// (4) The full peer-id is accepted too — their gate's second attempt.
	out = run(t, holderSh, cmdFolder, "unshare", folder.ID, dialerID)
	if !strings.Contains(out, "no longer has folder "+folder.ID) {
		t.Fatalf("`folder unshare <id> <full-peer-id>` said: %q", out)
	}

	// (5) And the peer is bound from then on, so the name is stable.
	if alias := holderSh.AliasFor(dialerID); alias != short {
		t.Errorf("after being named once, the dialer's alias is %q, want %q — a name that does "+
			"not stick means every verb has to be told the peer-id again", alias, short)
	}
	// ⛔ With NO address: an inbound connection's remote address is the
	// dialer's ephemeral port, and recording it would make the next share tear
	// down a working connection and fail to replace it.
	if pc, ok := holderSh.Conns[short]; !ok || pc.Address != "" {
		t.Errorf("the adopted peer carries address %q; it must be empty, or "+
			"`dialableAddressFor` will hand a reconnect an ephemeral source port",
			holderSh.Conns[short].Address)
	}
}

// TestCmdFolder_AFollowOfADialerTurnsVersionsOn is `BW-28e-1`: the follower
// joined and its own edits could never travel, because the folder it joined
// had versions off and a write therefore minted no version.
//
// It is the worst failure available in a cross-implementation run — green at
// both ends, nothing moved, no error — and it is the same class the share verb
// already warns about, seen from the follower's side.
func TestCmdFolder_AFollowOfADialerTurnsVersionsOn(t *testing.T) {
	holderSh, followerSh, ctx, addr := followPair(t)
	folderID := seedFollowedFolder(t, ctx, holderSh, followerSh, "Shared notes", "a.md", "first\n")

	run(t, followerSh, cmdConnect, "holder", addr)

	// Before the follow: the follower has no folder and so no versions.
	if _, on := workbench.FilesFolderVersionsEnabled(followerSh.Local.Peer.Store(), folderID); on {
		t.Fatal("versions were already on before the follow — this test would prove nothing")
	}

	out := run(t, followerSh, cmdFolder, "follow", folderID, "holder")
	if !strings.Contains(out, "following "+folderID) {
		t.Fatalf("`folder follow` said: %q", out)
	}

	// ⛔ The assertion that was red: a member's own edits must be able to
	// travel, which means a version gets minted for them.
	v, on := workbench.FilesFolderVersionsEnabled(followerSh.Local.Peer.Store(), folderID)
	if !on {
		t.Fatalf("after `folder follow`, versions are OFF for %s (%+v) — this follower is a "+
			"member whose own edits mint no version, so they never travel and both ends "+
			"report success", folderID, v)
	}
	if !strings.Contains(out, "versions") {
		t.Errorf("the follow turned versions on and did not say so: %q", out)
	}

	// ⛔ **And it is not merely a config.** The measurement browser-rust made
	// is about the HEAD: *C's `folder write` printed a content hash, B's
	// doorbell rang, and B's pull of C answered `already_in_sync` with C's
	// head unmoved.* A config check alone would pass against a host whose
	// auto-versioner never fires, so the gate reads the head either side of
	// one write by the follower.
	prefix := filesplane.ContentPrefix(folderID)
	before := headHashAt(t, ctx, followerSh, prefix)
	if _, err := workbench.WriteFilesFile(followerSh.Local.Peer, folderID, "from-follower.md",
		[]byte("mine\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("the follower's write: %v", err)
	}
	if !pollUntil(10*time.Second, func() bool {
		return headHashAt(t, ctx, followerSh, prefix) != before
	}) {
		t.Fatalf("the follower's own write did not move its head (still %s), so nothing of "+
			"theirs can ever be pulled and the holder's pull answers already_in_sync", before)
	}
}

// pollUntil polls every 100 ms up to timeout. The in-package twin of the
// external test package's `waitFor`, which this file cannot reach.
func pollUntil(timeout time.Duration, predicate func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if predicate() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return predicate()
}

// headHashAt is the shell's own peer's head for a prefix.
func headHashAt(t *testing.T, ctx context.Context, sh *Shell, prefix string) hash.Hash {
	t.Helper()
	st, err := sh.Local.Peer.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("revision status at %s: %v", prefix, err)
	}
	return st.Head
}

// TestCmdFolderRm_ExpectIsTheListingsHash is FILES **A12-4**'s compare-and-remove
// **through the verb a person types**, which is the half that did not exist.
//
// Tier: integration over one real peer (TESTING-STRATEGY §3).
//
// ⛔ **`workbench.DeleteFilesFileExpecting` was built on 2026-11-27 and nothing
// a person could run reached it for a day** — `make reachability` said so, in
// those words, and it is the fourth time this repo has shipped a model with no
// surface. A12-4 then made the compare-and-remove a MUST for a caller that
// listed first, so the gap stopped being cosmetic.
func TestCmdFolderRm_ExpectIsTheListingsHash(t *testing.T) {
	sh, _, _, _ := followPair(t)

	folder, err := workbench.CreateFilesFolder(sh.Local.Peer.Store(), "Remove by hash")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	first, err := workbench.WriteFilesFile(sh.Local.Peer, folder.ID, "a.md",
		[]byte("what the listing showed\n"), workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}
	listed := first.Content

	// The file changes under the person — somebody else's edit arriving, or
	// their own other device. This is the whole case A12-4 exists for.
	if _, err := workbench.WriteFilesFile(sh.Local.Peer, folder.ID, "a.md",
		[]byte("what is actually there now\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("the second write: %v", err)
	}

	// ⛔ A remove naming the hash the listing showed must NOT happen.
	if _, err := cmdFolder(sh, []string{"rm", folder.ID, "a.md", "--expect", listed.String()}); err == nil {
		t.Fatal("`folder rm --expect <the stale hash>` removed the file. A12-4: on a mismatch " +
			"the remove does not happen and the person is told — a surface that removes what " +
			"it did not read is the deputy this rule exists to stop")
	}

	// The file is still there, which is the claim that matters.
	path, _ := filesplane.FilePath(folder.ID, "a.md")
	if _, found := sh.Local.Peer.Store().Get(path); !found {
		t.Fatal("the refused remove removed it anyway")
	}

	// A bare `folder rm` still works — a path typed at a prompt was read from
	// nothing, so a zero expectation is A12-4-conformant and must not have
	// become harder.
	out := run(t, sh, cmdFolder, "rm", folder.ID, "a.md")
	if !strings.Contains(out, "removed a.md") {
		t.Fatalf("`folder rm` without --expect said: %q", out)
	}
}
