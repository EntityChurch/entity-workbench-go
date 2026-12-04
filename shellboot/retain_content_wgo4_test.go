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

// WGO-4, the second half: this product DOES express the flag, and every
// root it mounts sets it.
//
// ⭐ **This test used to assert the opposite, and the flip is the point.**
// It was pinned as *`retain_content` does not exist to set yet* — a
// tripwire designed to go red the moment the kernel grew the field, with
// the adoption instructions in its own failure message. It fired on
// 2026-11-11 against core-go `f4ebd53` (`get-request` and `retain_content`
// landed in their `f1b9478`, reported to us in
// `ROUTING-2026-11-07-c` §3). So the finding became an adoption, and this
// is the adoption's standing check rather than a deleted test: the
// instruction said *delete this*, but a deleted gate is how an adoption
// silently un-adopts.
//
// What it now pins: the mount verb's root-config sets `retain_content`
// true. `DOMAIN-LOCAL-FILES` v1.6 §2.2 makes it a MUST for a root a
// version history covers, and `shellcmd/folder_history.go` layers
// EXTENSION-HISTORY over a receiving folder's own root prefix. Without it
// the handler may drop the chunks of blobs it produced, which is exactly
// the recovery failure the first half of this file measures.
//
// ⚠ **It does not measure retention behaviour, and cannot today.** core-go
// persists every chunk on every read regardless of the flag (v1.5; v1.6's
// read-does-not-copy rule is arch's cut C), so the flag is a declaration
// at this tip and this is a declaration check. The behavioural arm becomes
// writable when cut C lands.
//
// Tier: unit.
func TestWGO4_EveryMountedRootDeclaresRetainContent(t *testing.T) {
	// THE ARM THAT KEEPS THE OTHER ONE HONEST, kept from the tripwire and
	// inverted with it: the field has to be the one the mount path writes.
	// A renamed or relocated type would otherwise let the check below pass
	// by measuring a struct nobody uses.
	rt := reflect.TypeOf(localfiles.RootConfigData{})
	tags := make([]string, 0, rt.NumField())
	for i := range rt.NumField() {
		tag := rt.Field(i).Tag.Get("cbor")
		if name, _, _ := strings.Cut(tag, ","); name != "" {
			tags = append(tags, name)
		}
	}
	if !slices.Contains(tags, "retain_content") {
		t.Fatalf("root-config's wire names are %v — `retain_content` is GONE from the "+
			"kernel's struct, so the mount verb is setting a field that no longer "+
			"exists and this check is measuring nothing. Re-read DOMAIN-LOCAL-FILES "+
			"§2.2 before adjusting either side", tags)
	}

	// The mount verb's own root config, read back from the kernel after a
	// real mount — not the literal in our source, which is what a reader
	// would be tempted to assert and which would pass while AddRoot dropped
	// the field on the floor.
	p := newSyncTestPeer(t, "wgo4-retain")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	out := mountOrFail(t, p, dir, "docs/retain-check/")

	cfgPath := workbench.MountConfigPrefix + out.RootName
	ent, ok := p.ws.Local.Peer.Store().Get(cfgPath)
	if !ok {
		t.Fatalf("no root-config bound at %s after a successful mount", cfgPath)
	}
	cfg, err := localfiles.RootConfigDataFromEntity(ent)
	if err != nil {
		t.Fatalf("decode root-config at %s: %v", cfgPath, err)
	}
	if cfg.RetainContent == nil {
		t.Fatalf("the root-config at %s leaves retain_content ABSENT. v1.6 §2.2 makes it "+
			"a MUST for any root a version history covers, and reconcileFolderHistory "+
			"installs a history over every receiving folder's root — so a conflict "+
			"recovery on this root may find its chunks dropped once cut C lands "+
			"(that failure is measured in the first half of this file)", cfgPath)
	}
	if !*cfg.RetainContent {
		t.Fatalf("the root-config at %s sets retain_content FALSE. Absent and false are "+
			"different claims and neither is the one this product makes", cfgPath)
	}
	t.Logf("MEASURED: mount wrote retain_content=true at %s; root-config carries %d fields: %v",
		cfgPath, len(tags), tags)
}
