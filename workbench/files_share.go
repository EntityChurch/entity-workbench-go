package workbench

import (
	"fmt"
	"strings"

	"go.entitychurch.org/entity-core-go/core/ecf"
)

// files_share.go — **the declaration that a files-plane folder is shared with
// a peer.** The granting side of a folder, which this plane did not have.
//
// # The gap, measured from outside this tree
//
// `entity-browser-rust`'s `BW-25c-1` (their `-25-c`, 2026-11-25) ran their
// reader against our host and found it: **`FolderFollowerGrants` and
// `FolderPullSenderGrants` had no caller outside tests.** A person at our
// shell could `folder follow` a folder and could not share one, so their
// cross-impl rig had to call our exported Go API from a small program in their
// own tree to set the fixture up. `files_pull_grants.go` said as much in its
// own header — *"the files plane has no share verb yet"* — and the grant set
// read as covered the whole time, because a grant function with only test
// callers is indistinguishable from a reachable one by grep.
//
// # ⛔ Why this is a DECLARATION and not a policy write
//
// The obvious implementation of *"add a verb that writes
// `FolderFollowerGrants`"* is wrong in this tree, and wrong in a way that
// takes a pass of the reconciler to show up.
//
// **The access-policy row for a peer is DERIVED, never authored** —
// `shellcmd/reconcile.go`'s `desiredGrantsByPeer` recomputes the whole row
// for every peer from the declarations, and `ApplyDeclaredPolicy` writes it.
// A verb that wrote the follower grants into that row directly would have them
// erased by the next pass, which happens on a timer, on connect, and at boot.
// That is **AP68** exactly, one plane over: the mirror road's `share` once
// owned its row, and the second of two verbs to run revoked the first, so
// two-way sharing between one pair of machines authorized one direction only.
//
// ⇒ **The verb records this, the derivation reads it, and the reconciler's
// pass is what makes it authority.** The row stays a pure function of the
// declarations, which is the property that makes a restart put the substrate
// back without anybody repeating a sequence.
//
// # Why its own record kind and not `FolderData`
//
// `FolderData` is the **mirror road's** folder: it is keyed by a disk root,
// its id is `FolderID(owner, root)` = `SyncBindingKey(...)`, and it carries
// modes, conflict policy and a receiving root. A files-plane folder is
// `files/{id}/` where the id is F-1's opaque hex segment and there is no disk
// in the picture at all. The two id spaces do not overlap, so reusing
// `FolderData` would mean a grant naming `files/{mirror-road-id}/*` — a
// well-formed grant over a prefix nothing is bound at, which serves nothing
// and refuses nothing.

// FilesSharePrefix is where each files-plane share declaration is bound.
//
// Under `app/workbench/`, ours to extend, and **outside `files/`** for
// [FolderFollowPrefix]'s reason: anything under the folder's own prefix
// travels to every device that holds the folder (F-7), and *whom this device
// has shared a folder with* is a per-device fact about this peer's
// authorizations.
const FilesSharePrefix = "app/workbench/files-shares/"

// FilesShareType is the entity type at FilesSharePrefix.
const FilesShareType = "workbench/files-share"

// FilesShareData is the durable declaration of one files-plane share.
type FilesShareData struct {
	// PeerID is who we have shared the folder with.
	PeerID string `cbor:"peer_id"`
	// FolderID is the folder on THIS peer, F-1's opaque id.
	FolderID string `cbor:"folder_id"`
	// CreatedAtMillis is when the person shared it.
	CreatedAtMillis uint64 `cbor:"created_at_millis,omitempty"`
	// Follow records whether the peer may keep the folder current with a
	// STANDING follow, or only pull it on demand.
	//
	// ⭐ **A real distinction and the reason it is stored rather than
	// assumed.** The difference is one grant entry — a subscription on this
	// folder's revision head ([FolderFollowerGrants] over
	// [FolderPullSenderGrants]) — and it is the difference between *they may
	// read this folder when they ask* and *they may watch this folder change*.
	// F-12's point is that a grant discloses what the person was told it does,
	// so which of the two they chose must survive a restart rather than being
	// re-derived from a default.
	Follow bool `cbor:"follow"`
}

// FilesShareKey is the single path segment one share is stored under.
//
// Composite for [FolderFollowKey]'s reason: one peer may hold several of our
// folders and one folder may be shared with several peers, so neither half is
// unique alone. A folder id is lowercase hex (F-1) and a Base58 peer-id
// contains no `.`, so splitting on the last `.` always recovers both.
func FilesShareKey(peerID, folderID string) string {
	return peerID + "." + folderID
}

// FilesSharePath is where one share's declaration is bound.
func FilesSharePath(peerID, folderID string) string {
	return FilesSharePrefix + FilesShareKey(peerID, folderID)
}

// SaveFilesShare binds the declaration. Idempotent by path, so re-sharing a
// folder with the same peer updates rather than duplicating.
func SaveFilesShare(st *Store, d FilesShareData) error {
	if st == nil {
		return fmt.Errorf("SaveFilesShare: nil store")
	}
	if strings.TrimSpace(d.PeerID) == "" || strings.TrimSpace(d.FolderID) == "" {
		return fmt.Errorf("SaveFilesShare: peer and folder are both required")
	}
	_, err := st.Put(FilesSharePath(d.PeerID, d.FolderID), FilesShareType, d)
	return err
}

// LoadFilesShares reads every files-plane share this peer has declared.
//
// ⚠ A record that does not decode is **skipped and counted**, never read as a
// zero value — [LoadFolderFollows]'s rule, and the stakes are higher here: a
// zero `FilesShareData` names the empty peer and the empty folder, and a
// derivation that acted on one would compute a grant for nobody over nothing
// and report a share as authorized.
func LoadFilesShares(st *Store) (out []FilesShareData, undecodable []string) {
	if st == nil {
		return nil, nil
	}
	for _, e := range st.List(FilesSharePrefix) {
		rel, under := RelativeUnder(e.Path, FilesSharePrefix)
		if !under || rel == "" || strings.Contains(rel, "/") {
			continue
		}
		ent, ok := st.Get(e.Path)
		if !ok {
			continue
		}
		if ent.Type != FilesShareType {
			undecodable = append(undecodable, e.Path+" (type "+ent.Type+")")
			continue
		}
		var d FilesShareData
		if err := ecf.Decode(ent.Data, &d); err != nil {
			undecodable = append(undecodable, e.Path+" ("+err.Error()+")")
			continue
		}
		if d.PeerID == "" || d.FolderID == "" {
			undecodable = append(undecodable, e.Path+" (names no peer or no folder)")
			continue
		}
		out = append(out, d)
	}
	return out, undecodable
}

// RemoveFilesShare drops one declaration, reporting whether something was
// there — which is what lets a withdrawal verb distinguish *stopped* from
// *there was nothing to stop*.
//
// ⚠ **Removing the declaration does not revoke anything by itself.** The
// policy row is re-derived on the next pass and the peer's authority goes with
// it, **and an already-connected peer keeps what its handshake gave it until
// it reconnects** — the same truth the mirror road's `unshare` had to learn to
// say out loud. A caller that reports *access ended* without forcing that
// reconnection is reporting an intention.
func RemoveFilesShare(st *Store, peerID, folderID string) (bool, error) {
	if st == nil || peerID == "" || folderID == "" {
		return false, nil
	}
	return st.Remove(FilesSharePath(peerID, folderID))
}

// FilesSharesByPeer groups declared shares into the shape a grant derivation
// wants: peer-id → the folder ids shared with that peer, split by whether the
// peer may follow.
//
// Returned sorted by folder id within each peer, because the grant set must be
// a **pure function of the declarations**: an unstable Resources list changes
// the policy row's content hash on every pass, which the reconciler reads as a
// change, which forces a re-handshake — the loop becomes an outage generator.
// `desiredGrantsByPeer` learned this the same way and says so at its own sort.
func FilesSharesByPeer(shares []FilesShareData) (follow, pullOnly map[string][]string) {
	follow, pullOnly = map[string][]string{}, map[string][]string{}
	for _, s := range shares {
		if s.Follow {
			follow[s.PeerID] = appendSortedUnique(follow[s.PeerID], s.FolderID)
			continue
		}
		pullOnly[s.PeerID] = appendSortedUnique(pullOnly[s.PeerID], s.FolderID)
	}
	return follow, pullOnly
}

// appendSortedUnique keeps a small string slice sorted and duplicate-free.
// Insertion sort, because these lists are a person's folders: a handful, and a
// sort call per insert is cheaper to read than it is to run.
func appendSortedUnique(in []string, s string) []string {
	for _, existing := range in {
		if existing == s {
			return in
		}
	}
	at := len(in)
	for i, existing := range in {
		if s < existing {
			at = i
			break
		}
	}
	in = append(in, "")
	copy(in[at+1:], in[at:])
	in[at] = s
	return in
}
