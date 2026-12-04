package shellboot_test

// mount_byte_road_largefile_test.go — TIER 3 (two real peers over TCP, no
// wildcard anywhere).
//
// # Why a file bigger than 64 KiB is its own test
//
// The mount byte road (`workbench/mount_byte_road.go`) is two hops:
// `local/files:read` for the blob entity, then `local/files:get-request`
// for its chunks. ⛔ **`read` carries the chunks inline when the file is
// ≤ 64 KiB** (`types.MinChunkSize`, CONTENT §4.3's inline-include
// threshold) — and EVERY fixture file in this repository is a line of
// text. So when the road landed, 21 red suites went green **without hop 2
// ever dispatching once.**
//
// The tell was sitting in the green: `policy_probe_test.go` carries a
// hand-copied sender grant set with `local/files` `read` and no
// `get-request`, and it passed. A grant that is never exercised and a
// grant that is not needed look identical from a test table.
//
// ⭐ **The transferable shape, and this repo has now paid for it twice in
// two days.** Yesterday: a fixture's wildcard is a claim that
// authorization is out of scope, and it expires when the feature ships.
// Today: **a fixture's SIZE is a claim too.** Every file in the corpus
// sitting under one threshold silently deleted a whole leg of the protocol
// from the test surface — no wildcard involved, nothing marked as skipped,
// and a passing suite as the evidence.
//
// # What this drives that nothing else does
//
//   - hop 2 at all: one `get-request` dispatch, authorized by the
//     sender's per-peer policy entry;
//   - the multi-chunk drain: ~3 MiB against a 1 MiB FastCDC target cuts
//     several chunks, so `missingChunks` is non-trivial and the blob's
//     order is what reassembly depends on;
//   - the byte-exactness of a file that no single response could carry
//     inline.
//
// # What it does NOT drive, stated so nobody reads more into a green run
//
//   - **The frame-budget round trip.** `get-request` fills a 16 MiB
//     response budget and returns the rest as `missing`; 3 MiB fits in
//     one round, so the drain loop runs exactly once. A file over the
//     budget is the arm that would prove the loop, and it is not here
//     because this suite is already the slow one.
//   - **A chunk cut from disk on demand.** go persists every chunk it
//     indexes, so `cut_chunk` (§4.6) is unreachable at this
//     implementation.
//   - **Anything about `publish`.** These bytes are never hash-addressable
//     (§3.2 item 4); that is the point.

import (
	"bytes"
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/shellboot"
	"entity-workbench-go/shellcmd"
	"entity-workbench-go/workbench"
)

// ⛔ **The fixture is named `.dat` and that is load-bearing.** `*.bin` is
// in `shellcmd.defaultMountExclude`, which every mount applies unless the
// caller passes `-exclude` — correctly, because the watcher reads an
// admitted file whole. The first draft of this test used `big.bin`, so the
// sender's watcher never bound it, nothing was ever fetched, and **the
// negative arm below passed for a reason that had nothing to do with the
// grant.** It was the positive arm failing that exposed it.
//
// ⭐ That is the same lesson as the size one, one turn later: **a fixture's
// NAME is a claim too.** A negative arm whose subject the product filters
// out before any authorization runs is a green row measuring nothing, and
// it reads exactly like a boundary that holds.

// largeBody is deterministic and incompressible-ish: FastCDC cuts on
// content, so a 3 MiB run of one byte is not a multi-chunk file in any
// reliable way. Seeded, so a failure is reproducible.
func largeBody(t *testing.T, size int) []byte {
	t.Helper()
	b := make([]byte, size)
	r := rand.New(rand.NewSource(0x5EED))
	if _, err := r.Read(b); err != nil {
		t.Fatalf("build body: %v", err)
	}
	return b
}

// awaitFileBytes is awaitFileContent for a body too big to put in a
// failure message. It reports the size it last saw, which separates "never
// arrived" from "arrived truncated" — the second is what a half-drained
// closure would produce, and it is the failure this test exists to catch.
func awaitFileBytes(path string, want []byte, timeout time.Duration) (bool, int) {
	deadline := time.Now().Add(timeout)
	last := -1
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil {
			last = len(b)
			if bytes.Equal(b, want) {
				return true, last
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false, last
}

// byteRoadPeers brings up two peers that sync one mounted folder under the
// §8 policy table and NOTHING else — no OpenAccess on either side, no
// process-wide connection floor.
//
// senderOps is the operation list written into the sender's `local/files`
// grant entry. The positive arm passes what `workbench.SyncSenderGrants`
// ships; the negative arm passes the same set with one operation removed,
// which is the only difference between the two tests below.
func byteRoadPeers(t *testing.T, ctx context.Context, folder string, senderOps []string) (senderDir, receiverDir string, diagnose func() string) {
	t.Helper()

	senderAP, senderWS, err := shellboot.Bootstrap(ctx, shellboot.Config{
		LocalAlias: "sender", ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatalf("bootstrap sender: %v", err)
	}
	t.Cleanup(func() { senderAP.Close() })

	receiverAP, receiverWS, err := shellboot.Bootstrap(ctx, shellboot.Config{
		LocalAlias: "receiver", ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatalf("bootstrap receiver: %v", err)
	}
	t.Cleanup(func() { receiverAP.Close() })

	senderDir = filepath.Join(t.TempDir(), folder)
	receiverDir = filepath.Join(t.TempDir(), folder)
	for _, d := range []string{senderDir, receiverDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Mount first: the grant set is scoped to the root the mount names, so
	// there is nothing to authorize until the root exists.
	sOut, err := senderWS.Mount(shellcmd.MountRequest{
		FilesystemDir: senderDir, TargetPrefix: folder + "/",
	})
	if err != nil {
		t.Fatalf("sender mount: %v", err)
	}
	if _, err := receiverWS.Mount(shellcmd.MountRequest{
		FilesystemDir: receiverDir, TargetPrefix: folder + "/",
	}); err != nil {
		t.Fatalf("receiver mount: %v", err)
	}

	// The SHIPPED grant set, not a copy of it. `policy_probe_test.go`
	// copies on purpose — so that a drift between the probe and the
	// product is itself the finding — and this test wants the opposite:
	// whatever `share` actually writes is what has to carry a 3 MiB file.
	grants := workbench.SyncSenderGrants([]workbench.SharedScope{{
		LocalRoot: sOut.RootName,
		FolderID:  workbench.FolderID(senderAP.PeerID(), sOut.RootName),
	}})
	for i := range grants {
		if len(grants[i].Handlers.Include) == 1 && grants[i].Handlers.Include[0] == "local/files" {
			grants[i].Operations = types.CapabilityScope{Include: senderOps}
		}
	}

	if _, err := senderAP.Store().Put("system/capability/policy/"+receiverAP.PeerID(),
		types.TypeCapPolicyEntry, types.CapabilityPolicyEntryData{
			PeerPattern: receiverAP.PeerID(),
			Grants:      grants,
			Notes:       "byte road: the receiver may subscribe, read and fetch this folder",
		}); err != nil {
		t.Fatalf("write sender policy: %v", err)
	}

	// Delivery runs the other way — the sender's subscription engine
	// dispatches into the receiver's blob-resolve handler — so a sync is
	// mutual authorization. `policy_probe_test.go` established that the
	// hard way: granting one direction accepts the subscribe and delivers
	// nothing.
	if _, err := receiverAP.Store().Put("system/capability/policy/"+senderAP.PeerID(),
		types.TypeCapPolicyEntry, types.CapabilityPolicyEntryData{
			PeerPattern: senderAP.PeerID(),
			Grants:      workbench.SyncReceiverGrants(),
			Notes:       "byte road: this peer may deliver notifications to us",
		}); err != nil {
		t.Fatalf("write receiver policy: %v", err)
	}

	bringUpListener(t, ctx, senderAP, "sender")
	bringUpListener(t, ctx, receiverAP, "receiver")
	if _, err := receiverAP.Connect(ctx, senderAP.Addr().String()); err != nil {
		t.Fatalf("receiver → sender connect: %v", err)
	}
	if _, err := senderAP.Connect(ctx, receiverAP.Addr().String()); err != nil {
		t.Fatalf("sender → receiver connect: %v", err)
	}

	if _, err := receiverWS.Sync(shellcmd.SyncRequest{
		Remote: senderAP.PeerID(), Root: sOut.RootName,
	}); err != nil {
		t.Fatalf("sync refused under the policy table: %v", err)
	}
	// The delivery road is asynchronous and its refusal goes into the
	// subscription engine, where no assertion can see it. `Resync` drives
	// the SAME handler synchronously and returns what it refused with, so
	// a failing arm below can print the refusal instead of a timeout.
	// AP130: a test that prints a status costs a day; one that prints
	// nothing costs more.
	diagnose = func() string {
		out, err := receiverWS.Resync(senderAP.PeerID(), sOut.RootName)
		if err != nil {
			return "resync itself failed: " + err.Error()
		}
		// Summary() counts; Errors carries the refusal. A count is what
		// made two of this session's failures take a day each.
		return out.Summary() + " | " + strings.Join(out.Errors, " ; ")
	}
	return senderDir, receiverDir, diagnose
}

func TestMountByteRoad_AMultiChunkFileArrivesUnderTheShippedGrantSet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	senderDir, receiverDir, diagnose := byteRoadPeers(t, ctx, "bigroad",
		[]string{"read", "get-request"})

	// Anti-vacuity, and it is not ceremony here: it is the ≤ 64 KiB road,
	// which is the one that was already green. If the small file does not
	// arrive the harness is broken and the big file proves nothing.
	const small = "one line, inline with its own blob\n"
	if err := os.WriteFile(filepath.Join(senderDir, "small.txt"), []byte(small), 0o600); err != nil {
		t.Fatal(err)
	}
	if !awaitFileContent(filepath.Join(receiverDir, "small.txt"), small, 45*time.Second) {
		t.Fatal("the ≤ 64 KiB file did not arrive — the harness is broken, " +
			"and the multi-chunk assertion below would prove nothing")
	}

	body := largeBody(t, 3*1024*1024)
	if err := os.WriteFile(filepath.Join(senderDir, "big.dat"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	ok, sawBytes := awaitFileBytes(filepath.Join(receiverDir, "big.dat"), body, 90*time.Second)
	if !ok {
		t.Fatalf("a %d-byte file did not arrive byte-exact (last seen: %d bytes).\n"+
			"  This is hop 2 — `local/files:get-request` — and the ≤ 64 KiB file above\n"+
			"  arrived, so the subscription, the policy table and hop 1 all work.\n"+
			"  A size of 0 or -1 means no file: the chunks were refused or the drain\n"+
			"  errored. A size that is short and stable means a chunk went missing and\n"+
			"  something wrote the file anyway, which would be the worse bug.\n\n"+
			"  The same fetch, driven synchronously through resync, says:\n  %s",
			len(body), sawBytes, diagnose())
	}
}

// The negative half, one grant entry's one operation. Ratified rule (ours,
// and arch ratified it at the check-set level in `-21-s` §5): a cross-peer
// check run under a wildcard grant drives nothing, and a feature that
// crosses a peer boundary has a negative half PER GRANT ENTRY.
func TestMountByteRoad_WithoutGetRequest_TheSmallFileArrivesAndTheBigOneCannot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	// `read` only — the grant set as it shipped from 2026-11-07 until
	// 2026-11-22, and as `policy_probe_test.go` still hand-copies it.
	senderDir, receiverDir, diagnose := byteRoadPeers(t, ctx, "halfroad", []string{"read"})

	const small = "small enough to ride inline\n"
	if err := os.WriteFile(filepath.Join(senderDir, "small.txt"), []byte(small), 0o600); err != nil {
		t.Fatal(err)
	}
	if !awaitFileContent(filepath.Join(receiverDir, "small.txt"), small, 45*time.Second) {
		t.Fatal("even the ≤ 64 KiB file did not arrive without `get-request`.\n" +
			"  Then this test is measuring something else — hop 1 or the harness —\n" +
			"  and not the boundary it claims. Fix that before reading the result below.")
	}

	// ⭐ THE WHOLE POINT: the same peer, the same folder, the same
	// subscription, one operation short — and the outcome depends on the
	// file's SIZE. That is why a green suite of small fixtures could not
	// see this grant was missing.
	body := largeBody(t, 3*1024*1024)
	if err := os.WriteFile(filepath.Join(senderDir, "big.dat"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	// 20s, not the 90s above: this is waiting for something NOT to happen,
	// and the positive arm establishes that when it does happen it is well
	// inside that window.
	if ok, sawBytes := awaitFileBytes(filepath.Join(receiverDir, "big.dat"), body, 20*time.Second); ok {
		t.Fatalf("a %d-byte file arrived WITHOUT `local/files:get-request` (%d bytes).\n"+
			"  Then the bytes came by some road this grant set does not scope, and the\n"+
			"  entry we just added is not what authorizes them. Find the road before\n"+
			"  believing the positive arm.", len(body), sawBytes)
	}

	// ⭐ A failure is never an absence. *The file is not there* is the same
	// observation as *the watcher never read it*, *the subscription never
	// fired* and *the fixture name is excluded by default* — and this test
	// has already been wrong in the last of those ways. So the arm asserts
	// the REFUSAL: resync drives the same fetch synchronously and has to
	// come back naming the capability.
	said := diagnose()
	if !strings.Contains(said, "capability_denied") {
		t.Fatalf("the big file did not arrive, and the synchronous fetch does not blame\n"+
			"  the capability. It says:\n  %s\n\n"+
			"  Then this arm is passing for some other reason and is NOT measuring the\n"+
			"  `get-request` grant. `capability_denied` is what a short grant produces\n"+
			"  at hop 2; anything else means the road changed shape.", said)
	}
	t.Logf("refused, as it should be: %s", said)
}
