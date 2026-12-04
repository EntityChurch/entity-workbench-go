package workbench_test

import (
	"context"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_pull_grants_twopeer_test.go — the F-11 pull road under SCOPED
// grants, which is the arm every folder measurement this repo has
// published was missing.
//
// ⛔ **What this file replaces.** `files_pull_twopeer_test.go`'s
// `twoConnectedPeers` runs `peer.OpenAccessGrants()` on the publishing
// peer and says so honestly — *"what is under test is the folder road, not
// the grant posture"*. That was a sound scoping decision for the
// convergence question and it means **no green result for this road, ours
// or the ones we routed to architecture, was evidence that a conforming
// host could share a folder at all.** A wildcard in a fixture is a claim
// that authorization is out of scope, and it stops being true the day the
// feature ships.
//
// Tier 3 (real-session) per `TESTING-STRATEGY.md`: two live peers, a real
// connection, no wildcard anywhere, authorization carried by the V7 §8
// policy table exactly as production would write it.
//
// ⭐ **One direction, and that is a result.** The mirror road needs MUTUAL
// authorization (`access_policy.go` property 1: the sender's delivery
// dispatches back into the receiver). The pull road does not: the follower
// makes every call, so only the LEADER writes a policy entry. Bob runs on
// the kernel's §4.4 floor in every arm below — nothing was granted to
// alice anywhere — and this is what makes `pull` the cheaper road to
// authorize as well as the one F-11 requires.

// pullRoadPeers builds two peers with NO wildcard on either side and
// returns a `connect` the caller runs after writing alice's policy.
//
// The split is forced and it is the ordering constraint
// `access_policy.go` names: a policy entry becomes authority **at the
// handshake**, so it must be written before the connection, and the
// folder ids it is scoped to only exist once alice's store does. Peers
// first, folder second, policy third, connection last.
func pullRoadPeers(t *testing.T) (alice, bob *entitysdk.AppPeer, ctx context.Context, connect func()) {
	t.Helper()
	return pullRoadPeersWithHolder(t, nil)
}

// pullRoadPeersWithHolder is [pullRoadPeers] with the HOLDER's `app/files`
// handler substituted — nil meaning the production one.
//
// It exists for the A10-1 bounds, which are about what a client does when the
// holder behaves badly (never answers), and a holder that never answers is not
// a state the real handler can be driven into from outside. The substitution
// is on alice only: bob's client is the thing under test and runs unmodified.
func pullRoadPeersWithHolder(t *testing.T, holder handler.Handler) (alice, bob *entitysdk.AppPeer, ctx context.Context, connect func()) {
	t.Helper()
	if holder == nil {
		holder = workbench.NewFilesHandler()
	}

	// ⛔ **Both peers register `app/files`, because production does on every
	// peer** (`shellboot/bootstrap.go`, `BR-22c-2`: any host that keeps the
	// `files/` domain registers it). The first run of the byte leg here
	// failed `404 handler_not_found` for exactly this reason — the handler is
	// registered in `shellboot`, which `workbench` cannot import, so a
	// fixture that builds a bare peer measures a host that serves no folder
	// bytes to anybody. A fixture missing a handler the product has is a
	// fixture measuring a different host.
	filesHandlers := []entitysdk.HandlerRegistration{{
		Pattern: workbench.FilesHandlerPattern,
		Handler: holder,
	}}

	alice, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		ListenAddr: "127.0.0.1:0",
		Handlers:   filesHandlers,
	})
	if err != nil {
		t.Fatalf("CreatePeer alice: %v", err)
	}
	t.Cleanup(func() { _ = alice.Close() })

	bob, err = entitysdk.CreatePeer(entitysdk.PeerConfig{
		Handlers: []entitysdk.HandlerRegistration{{
			Pattern: workbench.FilesHandlerPattern,
			Handler: workbench.NewFilesHandler(),
		}},
	})
	if err != nil {
		t.Fatalf("CreatePeer bob: %v", err)
	}
	t.Cleanup(func() { _ = bob.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	return alice, bob, ctx, func() {
		t.Helper()
		ready := make(chan struct{})
		listenErr := make(chan error, 1)
		go func() { listenErr <- alice.ListenReady(ctx, ready) }()
		select {
		case <-ready:
		case err := <-listenErr:
			t.Fatalf("alice listen: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("alice listen timeout")
		}
		if _, err := bob.Connect(ctx, alice.Addr().String()); err != nil {
			t.Fatalf("bob connect: %v", err)
		}
	}
}

// seedFolder puts one committed file in a new folder on alice and returns
// the folder id and the file's write result.
func seedFolder(t *testing.T, ctx context.Context, alice *entitysdk.AppPeer, label, rel string, body []byte) (string, workbench.FilesFileWrite) {
	t.Helper()
	folder, err := workbench.CreateFilesFolder(alice.Store(), label)
	if err != nil {
		t.Fatalf("CreateFilesFolder %q: %v", label, err)
	}
	write, err := workbench.WriteFilesFile(alice, folder.ID, rel, body, workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("WriteFilesFile %s/%s: %v", folder.ID, rel, err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID), "seed"); err != nil {
		t.Fatalf("commit %s: %v", filesplane.ContentPrefix(folder.ID), err)
	}
	return folder.ID, write
}

// TestFilesFolderPull_ScopedGrants_ConvergesAndBytesArrive is the
// falsifier for the claim this road shipped with: *folder pull between two
// real peers under scoped grants does not work.*
//
// Everything F-11 and F-14 promise, with `workbench.FolderPullSenderGrants`
// as the only authorization in the system: the record and its label, the
// file record, the rule comparison that needs a read of the counterpart's
// `.folder`, and then the byte leg.
func TestFilesFolderPull_ScopedGrants_ConvergesAndBytesArrive(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	body := []byte("# shared under a scoped grant\n")
	folderID, write := seedFolder(t, ctx, alice, "Scoped notes", "notes/a.md", body)

	grants := workbench.FolderPullSenderGrants([]string{folderID})
	if len(grants) == 0 {
		t.Fatal("FolderPullSenderGrants returned nothing for a valid folder id")
	}
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(), grants,
		"test: bob may pull this one folder"); err != nil {
		t.Fatalf("write alice's policy for bob: %v", err)
	}
	connect()

	res, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	if err != nil {
		t.Fatalf("pull under the scoped grant set: %v\n"+
			"  => this is the measurement the claim was waiting for: the grant set in "+
			"workbench.FolderPullSenderGrants is short, or the road needs an authority nothing names.\n"+
			"  granted: %s", err, workbench.SummarizeGrants(grants))
	}
	if res.Merge.Status != "fast_forward" {
		t.Fatalf("pull reported %q (conflicts=%v), want fast_forward — bob held no versions",
			res.Merge.Status, res.Merge.Conflicts)
	}

	// The rule round-trip, which is a dispatched `system/tree` `get` of
	// alice's `.folder` inside the same prefix. Unreadable would NOT fail
	// the pull — it silently takes F-13's fallback rule — so a short tree
	// grant has to be asserted here or it passes as a convergence.
	if !res.TheirRuleRead {
		t.Errorf("bob could not read alice's folder record under the grant; notes=%v\n"+
			"  => F-13's comparison then runs on a fallback and the pull still reports "+
			"success, so this assertion is the only thing that sees it", res.Notes)
	}
	if !res.Agreed {
		t.Errorf("two default-rule folders did not agree: ours=%+v theirs=%+v applied=%+v",
			res.OurRule, res.TheirRule, res.Applied)
	}

	arrived, found, err := workbench.LoadFilesFolder(bob.Store(), folderID)
	if err != nil || !found {
		t.Fatalf("bob has no decodable folder record at %s after the pull (found=%v err=%v)",
			filesplane.FolderPath(folderID), found, err)
	}
	if arrived.Record.Label != "Scoped notes" {
		t.Errorf("bob's label is %q, want %q", arrived.Record.Label, "Scoped notes")
	}

	fileEnt, ok := bob.Store().Get(write.Path)
	if !ok {
		t.Fatalf("bob has nothing at %s after the pull", write.Path)
	}
	arrivedFile, err := filesplane.FileDataFromEntity(fileEnt)
	if err != nil {
		t.Fatalf("bob's record at %s did not decode: %v", write.Path, err)
	}

	// ⭐ F-14's second leg under the same grant, **on A5-1's road**. This
	// assertion drove `ContentClient.FetchBlobClosure` against a per-folder
	// content namespace until 2026-11-25, and the entry that made it work was
	// the one nobody would have written (`system/content/*` as well as the
	// bare namespace, because `-L` checks `get` per hash and answers a
	// refusal as `missing`). A5-1 withdrew that whole road: the bytes are
	// read THROUGH THE FOLDER, at `app/files` `get-request` on the file's own
	// path. The old call now fails 403 here, which is the migration being
	// real rather than a rename.
	got, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("byte leg under the scoped grant: %v\n"+
			"  granted: %s", err, workbench.SummarizeGrants(grants))
	}
	if got.Fetched != 1 || got.Pending() != 0 {
		t.Fatalf("byte leg: fetched=%d pending=%d, want 1 and 0 — %s\n"+
			"  files: %+v", got.Fetched, got.Pending(), got.Summary(), got.Files)
	}
	if !bob.Store().ContentStore().Has(arrivedFile.Content) {
		t.Fatalf("the byte leg reported fetched and bob does not hold %s", arrivedFile.Content)
	}

	// Re-running it is the idempotence the caller relies on to run this after
	// every pull without asking whether it is needed.
	again, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("second byte leg: %v", err)
	}
	if again.Held != 1 || again.Fetched != 0 {
		t.Errorf("second run: held=%d fetched=%d, want 1 and 0 — a closure already here "+
			"must cost no dispatch", again.Held, again.Fetched)
	}
}

// TestFilesFolderPull_ScopedGrants_AnUngrantedFolderDoesNotTravel is the
// arm that makes the scoping a measurement rather than a spelling.
//
// This is `shellboot/share_scope_probe_test.go`'s question on the pull
// road: alice holds two folders and grants one. Before the resources were
// scoped on the mirror road, the equivalent probe read a file out of an
// unshared folder across the wire and got it.
func TestFilesFolderPull_ScopedGrants_AnUngrantedFolderDoesNotTravel(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	sharedID, _ := seedFolder(t, ctx, alice, "Shared", "shared.md", []byte("yours\n"))
	privateID, privateWrite := seedFolder(t, ctx, alice, "Private", "private.md",
		[]byte("not yours\n"))

	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{sharedID}),
		"test: one folder only"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	// The granted one works — the control arm, so a wholesale failure
	// cannot be mistaken for scoping.
	if _, err := workbench.PullFilesFolder(ctx, bob, sharedID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("the GRANTED folder did not pull: %v", err)
	}

	// The ungranted one must not arrive. Both outcomes are acceptable —
	// a refusal, or a pull that carries nothing — because the kernel
	// answers an unreadable hash as a missing one by design. What is NOT
	// acceptable is bob holding the record or the bytes.
	res, err := workbench.PullFilesFolder(ctx, bob, privateID, alice.PeerID(),
		workbench.FilesFolderPullOptions{})
	t.Logf("ungranted folder pull: err=%v status=%q", err, res.Merge.Status)

	if _, found, _ := workbench.LoadFilesFolder(bob.Store(), privateID); found {
		t.Errorf("bob holds the folder record for %s, which was never granted — "+
			"the grant is scoped to a folder id and did not hold", privateID)
	}
	if _, ok := bob.Store().Get(privateWrite.Path); ok {
		t.Errorf("bob holds the file record at %s from an ungranted folder", privateWrite.Path)
	}
	if bob.Store().ContentStore().Has(privateWrite.Content) {
		t.Errorf("bob holds the BYTES of %s from an ungranted folder", privateWrite.Path)
	}
}

// TestFilesFolderPull_ScopedGrants_EachEntryIsLoadBearing drops one entry
// at a time and measures what the road does without it.
//
// ⭐ **This is the check `SyncSenderGrants` was missing**, and its doc
// comment records what that cost: that set's handler list was minimal by
// measurement and its *resources* were `*` for months, because the
// sentence *"the minimum established by a test"* was true of the rows and
// got read as being about the cells. One negative arm per entry is what
// makes a grant set a measurement.
//
// ⚠ Two of the three failures do NOT present as refusals. core-go's
// `-20-d` §5 states the reason — an unreadable hash is answered exactly as
// a hash not held — so these arms assert on *what did not arrive*, never
// on an error code.
func TestFilesFolderPull_ScopedGrants_EachEntryIsLoadBearing(t *testing.T) {
	full := workbench.FolderPullSenderGrants([]string{"placeholder-id"})
	if len(full) != 3 {
		t.Fatalf("FolderPullSenderGrants has %d entries; this test drops one at a time "+
			"and must be updated when the set changes", len(full))
	}

	cases := []struct {
		name    string
		dropped string // handler whose entry is removed
	}{
		{"no revision fetch", "system/revision"},
		{"no tree get", "system/tree"},
		{"no content get", "system/content"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			alice, bob, ctx, connect := pullRoadPeers(t)
			body := []byte("one entry short\n")
			folderID, write := seedFolder(t, ctx, alice, "Short grant", "a.md", body)

			var grants []types.GrantEntry
			for _, g := range workbench.FolderPullSenderGrants([]string{folderID}) {
				if len(g.Handlers.Include) == 1 && g.Handlers.Include[0] == tc.dropped {
					continue
				}
				grants = append(grants, g)
			}
			if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(), grants,
				"test: "+tc.name); err != nil {
				t.Fatalf("write alice's policy: %v", err)
			}
			connect()

			res, pullErr := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
				workbench.FilesFolderPullOptions{})
			_, recordHere, _ := workbench.LoadFilesFolder(bob.Store(), folderID)
			_, fileHere := bob.Store().Get(write.Path)

			var byteErr error
			if fileHere {
				if ent, ok := bob.Store().Get(write.Path); ok {
					if fd, derr := filesplane.FileDataFromEntity(ent); derr == nil {
						byteErr = bob.ContentAt(alice.PeerID()).FetchBlobClosure(ctx, filesplane.ContentNamespace(folderID), fd.Content)
					}
				}
			}
			t.Logf("%s: pull err=%v status=%q recordArrived=%v fileArrived=%v byteLeg=%v",
				tc.name, pullErr, res.Merge.Status, recordHere, fileHere, byteErr)

			switch tc.dropped {
			case "system/revision", "system/tree":
				// Without either, the folder must not converge. The
				// distinction worth keeping is in the log line above:
				// `system/revision` is a 403 at `CheckCallerPath`, and
				// `system/tree` is silence — every hash missing.
				if pullErr == nil && recordHere && fileHere {
					t.Errorf("the pull converged with no %s grant — then that entry is not "+
						"load-bearing and the set is wrong about what the road needs",
						tc.dropped)
				}
			case "system/content":
				// Records travel on revision + tree alone; F-14 says the
				// bytes are a separate leg, so this arm must show exactly
				// that split: the folder arrives, the blob does not.
				if pullErr != nil || !recordHere || !fileHere {
					t.Errorf("the record leg needs no content grant (F-14), but the pull failed: "+
						"err=%v record=%v file=%v", pullErr, recordHere, fileHere)
				}
				if byteErr == nil {
					t.Errorf("the byte leg SUCCEEDED with no system/content grant — either the " +
						"entry is unnecessary or the bytes arrived on a road this set does not name")
				}
			}
		})
	}
}
