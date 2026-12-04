package shellcmd

// The files-plane share, DERIVED into the peer's policy row — arch `A-26f-3`,
// `BW-25c-1`, and `APP-CONVENTION-FILES` F-12.
//
// ⛔ **THE PROPERTY THIS FILE EXISTS FOR IS AP68, AND IT IS A REGRESSION THAT
// HAS ALREADY HAPPENED ONCE ON THE OTHER ROAD.** A peer gets **one**
// access-policy row and the row is replaced whole. The mirror road's `share`
// used to author its row directly, so the second of two verbs to run revoked
// the first and two-way sharing between one pair of machines authorized one
// direction only. The files plane now adds a *third* contributor to the same
// row.
//
// ⇒ `TestFilesShareAndMirrorShareCoexistInOneRow` is the load-bearing test
// here. Everything else is scaffolding for it.
//
// Tier: unit (TESTING-STRATEGY) — the pure derivation, no store, no peer, no
// dispatch. The dispatched arms (does the grant actually admit a pull) are
// `workbench/files_pull_grants_twopeer_test.go`'s, which drive two real peers
// entry by entry; this file asserts only that the entries reach the row.

import (
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench"
)

const (
	derivSelf = "SelfPeer1234567890abcdefghijklmnopqrstuvwxy1"
	derivPeer = "OtherPeer234567890abcdefghijklmnopqrstuvwxy2"
)

// grantsMentioning counts entries naming a handler, which is how each road is
// identified in a unioned row.
func grantsMentioning(entries []types.GrantEntry, handlerName string) int {
	n := 0
	for _, e := range entries {
		for _, h := range e.Handlers.Include {
			if h == handlerName {
				n++
			}
		}
	}
	return n
}

func resourcesOf(entries []types.GrantEntry, handlerName, op string) []string {
	for _, e := range entries {
		var hasHandler, hasOp bool
		for _, h := range e.Handlers.Include {
			if h == handlerName {
				hasHandler = true
			}
		}
		for _, o := range e.Operations.Include {
			if o == op {
				hasOp = true
			}
		}
		if hasHandler && hasOp {
			return e.Resources.Include
		}
	}
	return nil
}

// TestFilesShareDerivesTheFollowerSet is the reachability arm: a declaration
// alone produces the authority, with no policy write anywhere near the verb.
func TestFilesShareDerivesTheFollowerSet(t *testing.T) {
	shares := []workbench.FilesShareData{
		{PeerID: derivPeer, FolderID: "a1b2c3", Follow: true},
	}
	row := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]
	if len(row) == 0 {
		t.Fatal("a declared files share derived no grants at all — the declaration is " +
			"durable and nothing acts on it, which is the shape of a share that reads " +
			"as working and serves nothing")
	}
	// One entry per check the holder performs (see FolderPullSenderGrants),
	// plus the follower's subscription.
	for _, want := range []string{"system/revision", "system/tree", "app/files", "system/subscription"} {
		if grantsMentioning(row, want) == 0 {
			t.Errorf("the derived row names no %s entry; a follower needs all four", want)
		}
	}
	// Scoped to the folder and to nothing else.
	res := resourcesOf(row, "app/files", "get-request")
	if len(res) != 1 || res[0] != "files/a1b2c3/*" {
		t.Errorf("the byte road's resources are %+v, want exactly [files/a1b2c3/*]", res)
	}
}

// TestPullOnlyShareWithholdsTheSubscription proves the stored `Follow` flag is
// load-bearing rather than decorative. The difference is one entry, and it is
// the difference between *they may read this when they ask* and *they may
// watch this change* — F-12's point about a grant disclosing what the person
// was told it does.
func TestPullOnlyShareWithholdsTheSubscription(t *testing.T) {
	shares := []workbench.FilesShareData{
		{PeerID: derivPeer, FolderID: "a1b2c3", Follow: false},
	}
	row := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]
	if grantsMentioning(row, "app/files") == 0 {
		t.Fatal("a pull-only share must still reach the bytes")
	}
	if n := grantsMentioning(row, "system/subscription"); n != 0 {
		t.Errorf("a pull-only share derived %d subscription entr(ies); it must derive none, "+
			"or `--pull-only` grants exactly what it says it withholds", n)
	}
}

// TestFilesShareAndMirrorShareCoexistInOneRow — **AP68, asserted directly.**
//
// One peer, two roads: a mirror-road folder we publish to them and a
// files-plane folder we share with them. Both must be in the single derived
// row. A derivation that wrote either road's grants on its own would revoke
// the other, and the symptom is a working relationship breaking because an
// unrelated one was configured.
func TestFilesShareAndMirrorShareCoexistInOneRow(t *testing.T) {
	folders := []workbench.FolderData{{
		ID:         workbench.FolderID(derivSelf, "/srv/docs"),
		Root:       "/srv/docs",
		Mode:       "send",
		SharedWith: []workbench.FolderPeerData{{PeerID: derivPeer, State: workbench.FolderStateAccepted}},
	}}
	shares := []workbench.FilesShareData{
		{PeerID: derivPeer, FolderID: "a1b2c3", Follow: true},
	}

	both := desiredGrantsByPeer(derivSelf, folders, shares, nil)[derivPeer]
	mirrorOnly := desiredGrantsByPeer(derivSelf, folders, nil, nil)[derivPeer]
	filesOnly := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]

	if len(mirrorOnly) == 0 {
		t.Fatal("fixture: the mirror-road folder derived nothing, so this test cannot " +
			"tell coexistence from the files road working alone")
	}
	if len(both) < len(mirrorOnly)+len(filesOnly) {
		t.Fatalf("⛔ the union lost entries: mirror alone %d + files alone %d = %d, "+
			"together %d. One road's grants are displacing the other's, which is AP68 "+
			"and is how two-way sharing authorized one direction only.",
			len(mirrorOnly), len(filesOnly), len(mirrorOnly)+len(filesOnly), len(both))
	}
	// And the files road's own entry is present, named rather than counted —
	// a count can be satisfied by the wrong entries.
	if res := resourcesOf(both, "app/files", "get-request"); len(res) != 1 {
		t.Errorf("the files road's byte entry is missing from the unioned row; got %+v", res)
	}
}

// TestDerivedRowIsAPureFunction guards the property the reconciler depends on:
// the row's content hash decides whether a re-handshake happens, so an
// unstable ordering here is an outage generator. `desiredGrantsByPeer` sorts
// the mirror road's scopes for this reason and `FilesSharesByPeer` sorts the
// files road's for the same one.
func TestDerivedRowIsAPureFunction(t *testing.T) {
	shares := []workbench.FilesShareData{
		{PeerID: derivPeer, FolderID: "ff00", Follow: true},
		{PeerID: derivPeer, FolderID: "a1b2c3", Follow: true},
		{PeerID: derivPeer, FolderID: "0099aa", Follow: true},
	}
	first := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]
	for i := 0; i < 16; i++ {
		again := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]
		if len(again) != len(first) {
			t.Fatalf("pass %d derived %d entries where the first derived %d",
				i, len(again), len(first))
		}
		for j := range first {
			a, b := first[j].Resources.Include, again[j].Resources.Include
			if len(a) != len(b) {
				t.Fatalf("pass %d: entry %d has %d resources, first had %d", i, j, len(b), len(a))
			}
			for k := range a {
				if a[k] != b[k] {
					t.Fatalf("pass %d: entry %d resource %d is %q, first had %q — "+
						"an unstable resource list changes the row's content hash every "+
						"pass, which the reconciler reads as a change, which forces a "+
						"re-handshake", i, j, k, b[k], a[k])
				}
			}
		}
	}
}

// TestNoShareIsNotTheMostPermissiveState — the guard every grant function in
// this tree carries, asserted at the derivation.
//
// ⚠ **What is NOT in this table, and the first draft of it got this wrong:**
// `"NOT HEX"` as a folder id. It derives a grant, correctly. F-1 makes a
// folder id **opaque** — `ValidateFolderID` is a *path-segment* validator, not
// a hex one, because an id we received from another device is whatever that
// device minted. Asserting hex here would have been this test encoding our own
// `MintFolderID` as a rule the convention does not state.
//
// ⛔ **The separator case is the one that matters and it is a widening, not a
// malformation.** An id holding `/` would derive the resource
// `files/a/b/*` — a grant over a deeper, different prefix than the folder
// named, i.e. authority over something the person never shared.
func TestNoShareIsNotTheMostPermissiveState(t *testing.T) {
	for name, shares := range map[string][]workbench.FilesShareData{
		"none declared":         nil,
		"an empty folder":       {{PeerID: derivPeer, FolderID: "", Follow: true}},
		"a separator in the id": {{PeerID: derivPeer, FolderID: "a1b2c3/secret", Follow: true}},
		"a control character":   {{PeerID: derivPeer, FolderID: "a1b2\x01c3", Follow: true}},
		"no peer named":         {{PeerID: "", FolderID: "a1b2c3", Follow: true}},
	} {
		t.Run(name, func(t *testing.T) {
			row := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]
			if grantsMentioning(row, "app/files") != 0 {
				t.Errorf("%s derived a files-plane grant; `share nothing` must never be "+
					"the most permissive state", name)
			}
		})
	}
}

// TestAnOpaqueFolderIDIsShareable is the positive half of the note above: a
// non-hex id is a legal folder id (F-1, opaque) and must be shareable, because
// a folder we accepted from another device carries whatever id that device
// minted.
func TestAnOpaqueFolderIDIsShareable(t *testing.T) {
	shares := []workbench.FilesShareData{
		{PeerID: derivPeer, FolderID: "folder-from-their-device", Follow: true},
	}
	row := desiredGrantsByPeer(derivSelf, nil, shares, nil)[derivPeer]
	res := resourcesOf(row, "app/files", "get-request")
	if len(res) != 1 || res[0] != "files/folder-from-their-device/*" {
		t.Errorf("an opaque folder id must derive its own prefix; got %+v", res)
	}
}
