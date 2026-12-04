package shellboot_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"entity-workbench-go/shellcmd"
	"entity-workbench-go/workbench"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/localfiles"
)

// WGO-4 — what `retain_content: false` costs THIS product, measured
// rather than reasoned.
//
// # The clause under test, and why it reaches us
//
// `PROPOSAL-A-READ-DOES-NOT-COPY-THE-FILE-…` (`DOMAIN-LOCAL-FILES` v1.6,
// DRAFT 2) §2 rules that **a read indexes a file and does not copy it**:
// the blob entity persists, the CHUNKS do not. Retention becomes a
// property of the root — `root-config.retain_content`, optional, **default
// `false`** — and §2.2 carries the guard:
//
//	A root whose prefix a version history covers — EXTENSION-REVISION or
//	EXTENSION-HISTORY layered on it — MUST be configured
//	retain_content: true.
//
// ⚠ **The same bullet list exempts the shape we actually run.** It says the
// non-retaining default is for live mounts read in place *"and for
// subscription-based sync, which keeps no versions."* Our sync IS
// subscription-based (`shellcmd/sync_op.go` — `SubscribeRawAt` plus
// blob-resolve dispatch into `local/files:write`; there is no
// `EXTENSION-REVISION` follow in the shipped path). **So the sentence that
// names our mechanism exempts us, and the MUST above catches us anyway**,
// because `shellcmd/folder_history.go` installs an `EXTENSION-HISTORY`
// config over the mount root for every folder that `Receives()`. Both
// halves are true at once, and that is the finding to route: *"it is
// subscription-based sync"* is not evidence that no version history covers
// the root. We are the counterexample and, per arch, the only built
// instance of the composition.
//
// # What the measurement is for
//
// §13's third open question is *"whether `retain_content: false` is the
// right default once a version history is layered in practice."* This is
// the practice. `retain_content` does not exist in `entity-core-go`
// (`ext/localfiles/types.go:115` — `RootConfigData` has six fields and
// none is it), so v1.5 retains unconditionally and we are conformant by
// accident. **The fold flips the default underneath every root this
// product mounts**, and nothing in our tree sets or can set the flag.
//
// # The sentence in our own source that the clause invalidates
//
// `workbench/blob_resolve.go:675` — *"the replaced version is OUR OWN
// previous content, so its blob is already local by construction."* That
// **by construction** is precisely what a non-retaining root deletes, and
// it is load-bearing twice over: `conflict_record.go` derives
// `Recoverable` from *the chain was readable*, never from the chunks being
// present, and `shellcmd/conflict_op.go`'s `-keep mine` reassembles
// `MineHash` out of the content store.
//
// So the failure is not that recovery degrades. It is that **the record
// promises recovery and the verb then cannot deliver it** — a false
// promise at the surface rather than the silence §2.2 anticipates.
//
// Tier: real-session (TESTING-STRATEGY §4) — two peers from the real
// `shellboot.Bootstrap`, a real TCP connection, real files on disk.
func TestWGO4_ANonRetainingRootBreaksKeepMineWhileTheRecordStillPromisesIt(t *testing.T) {
	senderDir := t.TempDir()
	receiverDir := t.TempDir()

	sender := newSyncTestPeer(t, "wgo4-sender")
	receiver := newSyncTestPeer(t, "wgo4-receiver")
	connectPeers(t, sender, receiver)

	const folder = "retained"
	senderMount := filepath.Join(senderDir, folder)
	receiverMount := filepath.Join(receiverDir, folder)
	mkdirOrFail(t, senderMount)
	mkdirOrFail(t, receiverMount)

	senderOut := mountOrFail(t, sender, senderMount, "archives/"+folder+"/")
	mountOrFail(t, receiver, receiverMount, "archives/"+folder+"/")
	root := senderOut.RootName

	if _, err := receiver.ws.Sync(shellcmd.SyncRequest{Remote: sender.id, Root: root}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	enableHistoryFor(t, receiver, "local/files/*")

	// --- 0. THE MUST TRIGGER, asserted rather than assumed. --------------
	//
	// §2.2 keys on "a root whose PREFIX a version history covers". The root
	// mapping's prefix is `local/files/{root}/` (`shellcmd/mount_op.go`'s
	// sourcePrefix) and the recording pattern we install for a receiving
	// folder is `local/files/{root}/*`. Equal up to the glob, so the
	// history covers exactly the root — not a subtree of it, not a
	// superset. If either string ever moves, this product's exposure to the
	// clause changes and that is worth failing a test over.
	wantPrefix := "local/files/" + root + "/"
	gotPattern := shellcmd.FolderHistoryPattern(root)
	if gotPattern != wantPrefix+"*" {
		t.Errorf("history pattern for root %q is %q, want %q — §2.2's MUST keys on "+
			"the history covering the ROOT MAPPING's prefix, and these two strings "+
			"are what make that true here", root, gotPattern, wantPrefix+"*")
	}

	// --- 1. Produce a real conflict, the shipped way. --------------------
	const contested = "contested.md"
	senderContested := filepath.Join(senderMount, contested)
	receiverContested := filepath.Join(receiverMount, contested)

	const agreed = "shared starting point\n"
	writeOrFail(t, senderContested, agreed)
	if !awaitFileContent(receiverContested, agreed, 30*time.Second) {
		t.Fatal("precondition: the seed never reached the receiver")
	}

	const mine = "the receiver's own edit, and the bytes this test is about\n"
	writeOrFail(t, receiverContested, mine)
	if !awaitChainDepth(t, receiver, root, contested, 2, 20*time.Second) {
		t.Fatal("precondition: the receiver's own edit never reached its tree")
	}

	const theirs = "the sender's edit\n"
	writeOrFail(t, senderContested, theirs)
	if !awaitFileContent(receiverContested, theirs, 30*time.Second) {
		got, _ := os.ReadFile(receiverContested)
		t.Fatalf("the delivery never landed (on disk: %q)", got)
	}

	conflicts := awaitConflicts(t, receiver, 1, 20*time.Second)
	if len(conflicts) != 1 {
		t.Fatalf("precondition: %d conflicts recorded, want 1", len(conflicts))
	}
	c := conflicts[0]
	if !c.Recoverable {
		t.Fatalf("precondition: the conflict at %s is recorded NOT recoverable while "+
			"recording was on", c.Path)
	}
	if c.MineHash.IsZero() {
		t.Fatal("precondition: the conflict carries no replaced-version hash")
	}

	// --- 2. Read the blob the record points at, and its chunks. ----------
	cs := receiver.ws.Local.Peer.RawContentStore()
	blobEnt, ok := cs.Get(c.MineHash)
	if !ok {
		t.Fatalf("precondition: no blob entity at the replaced version's hash %s", c.MineHash)
	}
	var blob types.ContentBlobData
	if err := ecf.Decode(blobEnt.Data, &blob); err != nil {
		t.Fatalf("decode blob at %s: %v", c.MineHash, err)
	}
	if len(blob.Chunks) == 0 {
		t.Fatalf("the blob at %s names no chunks; this test's whole subject is the "+
			"chunks, so a zero-chunk blob means the shape moved", c.MineHash)
	}

	// ANTI-VACUITY, FIRST ARM: v1.5 retains, so the chunks are here NOW.
	// Without this, a build that never persisted them would pass §3's
	// assertion below while measuring nothing.
	saved := make(map[hash.Hash]entity.Entity, len(blob.Chunks))
	for _, ch := range blob.Chunks {
		ent, present := cs.Get(ch)
		if !present {
			t.Fatalf("chunk %s of the replaced version is ALREADY absent — this peer is "+
				"not retaining, so the measurement below cannot distinguish the "+
				"simulated v1.6 default from the state it started in", ch)
		}
		saved[ch] = ent
	}
	t.Logf("MEASURED: v1.5 retains — blob %s, total_size %d, %d chunk(s) present in the "+
		"content store", c.MineHash, blob.TotalSize, len(blob.Chunks))

	// --- 3. Simulate a non-retaining root. ------------------------------
	//
	// §2.1 keeps the BLOB ENTITY and drops the chunks, so that is exactly
	// what this does — remove the chunks, leave the blob. A test that
	// removed the blob too would be measuring a different and easier
	// failure (a dangling reference), not the one the clause creates.
	for _, ch := range blob.Chunks {
		if !cs.Remove(ch) {
			t.Fatalf("could not remove chunk %s", ch)
		}
	}

	// --- 4. The RECORD still promises recovery, and the REPORT does not. -
	//
	// Both halves matter and they are different claims. The persisted
	// boolean is a historical fact and is deliberately left alone — it
	// records what was true when the collision was detected. What `A-54`
	// binds is the REPORT.
	reread, _ := receiver.ws.Conflicts()
	if len(reread) != 1 || !reread[0].Recoverable {
		t.Errorf("after the chunks went away the record reads %v — the point of this "+
			"arm is that it still says Recoverable, because Recoverable is derived "+
			"from the CHAIN being readable and nothing re-checks the bytes", reread)
	}

	// A-54, implemented here whatever arch rules: a host MUST NOT report a
	// recorded version as recoverable unless its bytes resolve now.
	rec := workbench.RecoveryFor(cs, reread[0])
	if rec != workbench.RecoveryBytesGone {
		t.Errorf("RecoveryFor reports %q, want %q — the report is what A-54 binds, "+
			"and `not-recorded` here would send the operator to turn on recording "+
			"that was already on", rec, workbench.RecoveryBytesGone)
	}
	line := reread[0].Summary(rec)
	if strings.Contains(line, "still recoverable") {
		t.Errorf("the operator-facing line offers a restore that cannot happen:\n  %s", line)
	}
	if !strings.Contains(line, "NO LONGER recoverable") {
		t.Errorf("the line does not distinguish an evicted version from one that was "+
			"never recorded:\n  %s", line)
	}

	// And the text surface composes from the same derivation, so a listing
	// and the verb's refusal cannot disagree.
	for _, l := range shellcmd.ConflictSummaryLines(cs, reread) {
		if strings.Contains(l, "still recoverable") {
			t.Errorf("`conflicts` still offers the restore:\n  %s", l)
		}
	}

	// --- 5. And the verb cannot deliver it. ------------------------------
	_, err := receiver.ws.ResolveConflict(c.Key(), workbench.ConflictKeptMine)
	if err == nil {
		got, _ := os.ReadFile(receiverContested)
		t.Fatalf("`-keep mine` SUCCEEDED with the replaced version's chunks absent "+
			"(on disk: %q). Either the restore stopped reading the content store, or "+
			"something else is holding those bytes — both change what §2.2 costs us "+
			"and both want re-measuring before the packet is believed", got)
	}
	if !strings.Contains(err.Error(), "no longer in this peer's content store") {
		t.Errorf("`-keep mine` failed with %q; the operator-facing cause should name "+
			"the content store, because on a non-retaining root this is the COMMON "+
			"case and not a corruption", err)
	}
	if strings.Contains(err.Error(), "had no change recording") {
		t.Errorf("the refusal blames absent recording: %q. Recording WAS on — that "+
			"is why there is a record at all — so this sends the operator to switch "+
			"on something already switched on. The two causes are different states "+
			"(workbench.RecoveryNotRecorded vs RecoveryBytesGone)", err)
	}
	if got, _ := os.ReadFile(receiverContested); string(got) != theirs {
		t.Errorf("a failed restore changed the disk to %q — a refusal must leave the "+
			"folder as it found it", got)
	}
	t.Logf("MEASURED: with the chunks gone, the record still reports Recoverable=true "+
		"and `-keep mine` refuses: %v", err)

	// --- 6. ANTI-VACUITY, SECOND ARM: the chunks are the sole cause. -----
	//
	// Put them back and the same call on the same record succeeds. Without
	// this arm, a `-keep mine` broken for any other reason — a bad mount
	// lookup, a permissions problem in the temp dir — would read as a
	// confirmed measurement of the retention clause.
	for ch, ent := range saved {
		if _, err := cs.Put(ent); err != nil {
			t.Fatalf("restore chunk %s: %v", ch, err)
		}
	}
	out, err := receiver.ws.ResolveConflict(c.Key(), workbench.ConflictKeptMine)
	if err != nil {
		t.Fatalf("with the chunks restored, `-keep mine` still failed: %v — so the "+
			"refusal above was NOT the retention clause and this test proves nothing "+
			"about it", err)
	}
	if !out.Restored {
		t.Fatal("resolve reported no restore after the chunks were put back")
	}
	if !awaitFileContent(receiverContested, mine, 20*time.Second) {
		got, _ := os.ReadFile(receiverContested)
		t.Fatalf("the receiver's version was not restored (on disk: %q)", got)
	}
	t.Log("MEASURED: the chunks are the sole cause — same record, same call, " +
		"succeeds once they are back")
}

// WGO-4, the second half: can this product express the flag at all?
//
// A pure inventory assertion, and it is here because the answer decides
// whether the clause is an adoption task or a blocked one. `retain_content`
// is a field on `local/files/root-config`; our mount verb builds that
// struct at `shellcmd/mount_op.go:297`. If the kernel ever grows the field,
// THIS test is what notices, and the adoption is one line in that literal
// plus a decision about which roots get it.
//
// ⚠ Pinned deliberately as *the field is absent*, and the arm that makes
// that honest is the second one. `MOUNTS-AND-LOCAL-FILES.md` carries the
// rule this obeys: a gate asserting an absence cannot tell the blocker from
// our own failure to adopt the fix, so assert the UPSTREAM CONDITION — here
// the kernel's own struct — rather than a boolean we control.
//
// Tier: unit.
func TestWGO4_TheRetentionFlagDoesNotExistToSetYet(t *testing.T) {
	// The kernel's own struct, read through its `cbor` tags — the wire
	// names, which is what the clause is written in.
	rt := reflect.TypeOf(localfiles.RootConfigData{})
	tags := make([]string, 0, rt.NumField())
	for i := range rt.NumField() {
		tag := rt.Field(i).Tag.Get("cbor")
		if name, _, _ := strings.Cut(tag, ","); name != "" {
			tags = append(tags, name)
		}
	}

	for _, name := range tags {
		if name == "retain_content" {
			t.Fatal("⭐ `retain_content` IS in the kernel's root-config now. " +
				"`DOMAIN-LOCAL-FILES` v1.6 §2.2 then applies directly: every root " +
				"this product mounts for a RECEIVING folder must set it true, " +
				"because shellcmd/folder_history.go layers EXTENSION-HISTORY over " +
				"the root's own prefix. Set it in shellcmd/mount_op.go's " +
				"RootConfigData literal, and delete this test — the finding has " +
				"become an adoption.")
		}
	}

	// THE ARM THAT MAKES THE ABSENCE HONEST. The absence above is only
	// evidence if this is the struct the mount path actually writes; a
	// renamed or relocated type would make the loop above pass by reading
	// nothing. `publish_descriptors` is the field v1.6 §3.4 REPLACES with
	// `publish_namespace`, so its presence pins the pre-fold shape.
	if !slices.Contains(tags, "publish_descriptors") {
		t.Errorf("root-config's wire names are %v — `publish_descriptors` is gone, so "+
			"this is no longer the pre-v1.6 shape and the absence of retain_content "+
			"above is not a measurement of anything", tags)
	}
	t.Logf("MEASURED: root-config carries %d fields and none is retain_content: %v",
		len(tags), tags)
}
