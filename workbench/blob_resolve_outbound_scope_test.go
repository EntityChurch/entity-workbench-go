package workbench

// blob_resolve_outbound_scope_test.go — TIER 1 (Go unit, structural).
//
// What it pins: the SHAPE of `BlobResolveInternalScope()`, which after the
// 0.8.2.19 Delta E1 change is the ceiling on every outbound dispatch the
// blob-resolve handler makes. It proves nothing about whether a byte
// arrives — that is `shellboot`'s two-peer tier, which boots two real peers
// over TCP. It proves that the authority this handler declares has not
// quietly widened, which no two-peer test can see: a run that passes under
// a wider grant passes identically under the narrow one.
//
// # Why this file exists at all
//
// The mount byte road (2026-11-22) added a SECOND `local/files` entry to
// this scope, for `read` + `get-request` at a foreign peer. The obvious
// tidy-up — fold it into the `write`/`delete` entry already there, one
// handler, one entry — would hand a foreign-peer `write` and `delete` on
// every mounted file in the house to a handler that needed two reads.
//
// The entry that materializes files has NO peers scope, and under §5.2
// Dimension 4 an absent peers scope is `{include:[local_peer_id]}` and is
// still checked — *this peer only*. That asymmetry is the safety property,
// it is invisible in the type (`Peers` is just a nil pointer), and the
// reason to write it down is that the two entries look like duplication to
// anybody who did not know why they are separate.

import (
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"
)

// writeOps are the operations that change somebody else's disk.
var outboundWriteOps = []string{"write", "delete"}

func TestBlobResolveOutboundScope_NoWriteOperationEverAcquiresAPeersScope(t *testing.T) {
	for i, e := range BlobResolveInternalScope() {
		if e.Peers == nil {
			continue
		}
		for _, op := range outboundWriteOps {
			if scopeIncludes(e.Operations, op) {
				t.Fatalf("entry %d grants %q WITH a peers scope (%v).\n"+
					"  A peers scope is what lets this handler reach a FOREIGN peer, so\n"+
					"  this entry authorizes writing or deleting files on somebody else's\n"+
					"  machine. Materialization writes OUR disk and its entry must keep the\n"+
					"  default absent peers scope (§5.2 Dimension 4 reads absent as\n"+
					"  this-peer-only). If you merged the byte-road entry into the\n"+
					"  write/delete one, split them again.",
					i, op, e.Operations.Include)
			}
		}
	}
}

func TestBlobResolveOutboundScope_TheByteRoadIsDeclaredAtAForeignPeer(t *testing.T) {
	// The two hops of `mount_byte_road.go`. Without BOTH, a folder
	// delivers nothing: `read` is the only route to the blob entity and
	// `get-request` is the only route to its chunks.
	for _, op := range []string{"read", "get-request"} {
		found := false
		for _, e := range BlobResolveInternalScope() {
			if !scopeIncludes(e.Handlers, "local/files") || !scopeIncludes(e.Operations, op) {
				continue
			}
			if e.Peers == nil || !scopeIncludes(*e.Peers, "*") {
				continue
			}
			// The resource spelling is load-bearing and is not the same
			// question as the handler: a bare pattern canonicalizes against
			// the GRANTER under §PR-8, which is us, so it names our own
			// mount and not the one we are fetching from.
			if !scopeIncludes(e.Resources, "/*/local/files/*") {
				t.Fatalf("local/files:%s is granted at a foreign peer but its resources %v\n"+
					"  carry no `/*/` form. A bare pattern names OUR namespace under §PR-8,\n"+
					"  so this grant covers our own mount and refuses the sender's.",
					op, e.Resources.Include)
			}
			found = true
		}
		if !found {
			t.Fatalf("BlobResolveInternalScope() does not declare local/files:%s at a foreign peer.\n"+
				"  The mount byte road (DOMAIN-LOCAL-FILES v1.6 DRAFT 4 §3.2) needs both\n"+
				"  `read` (the blob entity) and `get-request` (its chunks) from the peer\n"+
				"  that holds the file. Dropping either one makes every cross-peer folder\n"+
				"  delivery fail — with a 403 naming this grant, which is at least the\n"+
				"  refusal that says where to look.", op)
		}
	}
}

func TestSyncSenderGrants_GrantTheByteRoadOnTheSharedFolderAndNowhereElse(t *testing.T) {
	grants := SyncSenderGrants([]SharedScope{{LocalRoot: "holiday", FolderID: "fid-holiday"}})

	var fileEntry *types.GrantEntry
	for i := range grants {
		if scopeIncludes(grants[i].Handlers, "local/files") {
			fileEntry = &grants[i]
			break
		}
	}
	if fileEntry == nil {
		t.Fatal("SyncSenderGrants grants nothing on local/files — a receiver cannot read a byte")
	}

	// Positive: both operations the road needs.
	for _, op := range []string{"read", "get-request"} {
		if !scopeIncludes(fileEntry.Operations, op) {
			t.Errorf("the receiver is not granted local/files:%s — operations are %v.\n"+
				"  §3.2 item 5: a peer that syncs a folder holds `get-request` on the same\n"+
				"  prefix as its `system/tree` grant. `read` is the blob entity's only route.",
				op, fileEntry.Operations.Include)
		}
	}

	// Negative, and this is the half that matters: the grant is scoped to
	// the folder we shared. A wildcard here is the 2026-09-10 defect —
	// share one folder, read every mounted file on the machine — and
	// `get-request` makes it a BYTE read rather than a metadata one.
	if scopeIncludes(fileEntry.Resources, "*") {
		t.Fatalf("local/files is granted on `*`: %v.\n"+
			"  Sharing one folder now authorizes get-request on every mounted file\n"+
			"  on this machine, which is the bytes and not just the listing.",
			fileEntry.Resources.Include)
	}
	for _, want := range []string{"local/files/holiday", "local/files/holiday/*"} {
		if !scopeIncludes(fileEntry.Resources, want) {
			t.Errorf("resources %v do not cover %q — the shared folder's own prefix",
				fileEntry.Resources.Include, want)
		}
	}
	for _, unshared := range []string{"local/files/private", "local/files/private/*"} {
		if scopeIncludes(fileEntry.Resources, unshared) {
			t.Errorf("resources %v cover %q, a folder nobody shared",
				fileEntry.Resources.Include, unshared)
		}
	}
}

// scopeIncludes is literal membership, NOT a pattern match: it answers
// "does this scope name X", which is the question a structural gate asks.
// The kernel's own matcher answers "would this scope admit X", and using it
// here would make the test agree with the capability layer about a wildcard
// instead of noticing one.
func scopeIncludes(s types.CapabilityScope, want string) bool {
	for _, v := range s.Include {
		if v == want {
			return true
		}
	}
	return false
}
