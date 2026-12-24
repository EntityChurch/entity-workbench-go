package workbench_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_folder_disk_test.go — **increment 3's second half, measured: does a
// folder's content reach the disk.**
//
// Tier: integration over one real peer, a real `local/files` mount and a real
// temporary directory (TESTING-STRATEGY §3). One peer is enough and that is the
// finding: the question *"can a folder's bytes reach a host file"* does not
// need a second peer, because the write is this peer's own.
//
// ⭐ **Why this is worth running even though core-go answered the question
// "no".** core-go measured a pulled folder NOT reaching disk at go
// (`ROUTING-2026-11-28-c-…` §3) through the kernel's **reverse write**, whose
// writer is the follow capability and which fires inside the merge, before the
// bytes exist. **That is a different road from ours** — nothing in this repo
// starts the reverse-write loop — so their red says nothing about this one, in
// either direction, and the only way to know was to run it.

// TestAFoldersBytesReachTheDiskThroughItsMount is the prototype's acceptance
// run: a folder with a file written by a verb, mounted at its own prefix, and
// the bytes on the host filesystem afterwards.
func TestAFoldersBytesReachTheDiskThroughItsMount(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	lf := ap.LocalFilesHandler()
	if lf == nil {
		t.Fatal("no local/files handler, so the disk road cannot be measured")
	}

	folder, err := workbench.CreateFilesFolder(ap.Store(), "Reaches the disk")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	// The file exists in the FOLDER only — written by the folder's own verb,
	// with its bytes in the folder's content namespace. Nothing has touched a
	// filesystem at this point, which is the state a pulled folder is in once
	// its byte leg has run.
	body := []byte("# this reached the disk through the hub\n")
	if _, err := workbench.WriteFilesFile(ap, folder.ID, "notes/a.md", body,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}

	// The mount: the folder's own prefix as the root's tree prefix — F-7's
	// mount attachment, and the thing that makes the disk a member rather than
	// a destination.
	dir := t.TempDir()
	retain := true
	if err := lf.AddRoot("disk", localfiles.RootConfigData{
		Prefix:         "/" + ap.PeerID() + "/" + prefix,
		FilesystemRoot: dir,
		RetainContent:  &retain,
	}, ap.RawContentStore(), ap.RawLocationIndex()); err != nil {
		t.Fatalf("AddRoot at the folder's own prefix: %v", err)
	}
	if err := lf.StartWatching(context.Background(), "disk",
		ap.RawContentStore(), ap.RawLocationIndex(), hash.Hash{}); err != nil {
		t.Fatalf("StartWatching: %v", err)
	}

	res, err := workbench.MirrorFolderToDisk(context.Background(), ap, folder.ID)
	if err != nil {
		t.Fatalf("MirrorFolderToDisk: %v", err)
	}
	t.Logf("%s — %+v", res.Summary(), res.Files)

	if res.RealFiles() != 1 {
		t.Fatalf("the run saw %d file(s) of this convention, want 1: %+v", res.RealFiles(), res.Files)
	}
	if res.Refused > 0 {
		t.Fatalf("⛔ the write was REFUSED, and the reason is the finding to route: %+v", res.Files)
	}
	if res.BytesNotHere > 0 {
		t.Fatalf("the bytes were reported as not on this device, though the folder's own verb "+
			"wrote them here: %+v", res.Files)
	}

	// ⭐ The assertion the whole increment is about: the host file.
	onDisk := filepath.Join(dir, "notes", "a.md")
	got, rerr := os.ReadFile(onDisk)
	if rerr != nil {
		t.Fatalf("⛔ the run reported %q and there is no file at %s: %v",
			res.Summary(), onDisk, rerr)
	}
	if string(got) != string(body) {
		t.Errorf("the host file holds %q, want %q", got, body)
	}
	t.Logf("⭐ %s holds the folder's bytes — the folder → disk direction works on the "+
		"dispatched-write road", onDisk)

	// ⚠ **And it does not echo.** The watcher is running on that directory, so
	// a write that looked like a change to the watcher would be re-ingested and
	// could re-fire forever. `L-2` (bytes a bound record already names are not
	// a write) is what makes this safe, and the cheapest way to know it holds
	// is to run the mirror twice and check the record did not churn.
	before, _ := ap.Store().Get(mustPath(t, folder.ID, "notes/a.md"))
	time.Sleep(300 * time.Millisecond)
	second, err := workbench.MirrorFolderToDisk(context.Background(), ap, folder.ID)
	if err != nil {
		t.Fatalf("the second mirror run: %v", err)
	}
	t.Logf("second run: %s", second.Summary())
	after, _ := ap.Store().Get(mustPath(t, folder.ID, "notes/a.md"))
	if before.ContentHash != after.ContentHash {
		t.Errorf("⛔ the record changed across two mirror runs of identical bytes (%s → %s) — "+
			"the disk write is echoing back through the watcher, which is a peer in a write "+
			"loop with itself", before.ContentHash, after.ContentHash)
	}

	// ⭐ **And the SAME mount still carries the other direction.** This is the
	// claim that makes the disk a member rather than a destination: one root
	// mapping, changes going out through it and coming in through it. It has to
	// be asserted here and not inferred from `files_folder_mount_test.go`,
	// because that test registers the root with a RELATIVE prefix and this one
	// had to register a peer-QUALIFIED one to be reachable by a dispatched
	// write at all (see the finding in `files_folder_disk.go`). If the two
	// directions needed two prefix forms, they could not share a mount.
	if err := os.WriteFile(filepath.Join(dir, "typed-by-hand.md"),
		[]byte("# an editor wrote this\n"), 0o644); err != nil {
		t.Fatalf("write the host file: %v", err)
	}
	inbound := mustPath(t, folder.ID, "typed-by-hand.md")
	var boundType string
	ok := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if ent, found := ap.Store().Get(inbound); found {
			boundType, ok = ent.Type, true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ok {
		t.Errorf("⛔ a file written with an editor did not reach %s. With a peer-qualified "+
			"root prefix the OUT direction works and the IN direction does not, which means "+
			"one mount cannot carry both and the disk cannot be one member — route it before "+
			"building anything further on this road", inbound)
	} else if !workbench.IsBoundFileType(boundType) {
		// Asserted through the shared predicate, not against one tag:
		// the kernel's bound record has changed twice (L-1 →
		// `app/files/file`, FILES Am. 14 → `app/file-bundle/file`) and
		// what this row cares about is that the folder's own reader
		// accepts what the watcher bound, which is exactly what
		// IsBoundFileType answers.
		t.Errorf("the watcher bound %q at %s, which the folder's own reader will refuse "+
			"(it reads %s)", boundType, inbound, workbench.BoundFileTypes)
	} else {
		t.Logf("⭐ both directions on ONE mount: the editor's file is bound at %s as %s",
			inbound, boundType)
	}
}

// TestARelativeRootPrefixIsReachableFromADispatchedWrite is the other side of
// core-go's `A-28i-3` fix, measured here rather than taken on their word.
//
// ⛔ **This arm was a 404 `no_root_mapping` on 2026-11-28**, and it is the one
// condition the disk prototype shipped with: `findRootMapping` compared the
// target against the prefix **as `AddRoot` stored it**, so a root registered
// relatively — which is what every mount our own `mount` verb creates is — was
// unreachable from a top-level dispatch, whose target the dispatcher
// canonicalizes. core-go fixed both sides at `4853b2c3` (`findRootMapping` and
// `resolveFSPath`, matched on components), naming our finding.
//
// ⭐ **Why a gate here and not a note that they fixed it:** the form of the
// prefix is load-bearing for whether `folder mirror` works on a mount a person
// actually made, and the sibling is a `replace` directive — so a regression
// there arrives in our tree with no commit of ours. This is the check that
// turns *they said so* into *we measured it*, and it is what lifts the hold on
// wiring the standing trigger.
func TestARelativeRootPrefixIsReachableFromADispatchedWrite(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	lf := ap.LocalFilesHandler()
	if lf == nil {
		t.Fatal("no local/files handler, so the prefix form cannot be measured")
	}

	folder, err := workbench.CreateFilesFolder(ap.Store(), "Relative prefix")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	body := []byte("# reached a relatively-registered mount\n")
	if _, err := workbench.WriteFilesFile(ap, folder.ID, "notes/rel.md", body,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}

	// ⚠ **RELATIVE, with no peer qualification** — `files/{id}/`, the form
	// `shellcmd/mount_op.go` registers and the form LOCAL-FILES' own examples
	// use. The qualified form is already covered above; this is the one that
	// was unreachable.
	dir := t.TempDir()
	retain := true
	if err := lf.AddRoot("disk", localfiles.RootConfigData{
		Prefix:         filesplane.ContentPrefix(folder.ID),
		FilesystemRoot: dir,
		RetainContent:  &retain,
	}, ap.RawContentStore(), ap.RawLocationIndex()); err != nil {
		t.Fatalf("AddRoot at a relative prefix: %v", err)
	}

	res, err := workbench.MirrorFolderToDisk(context.Background(), ap, folder.ID)
	if err != nil {
		t.Fatalf("MirrorFolderToDisk: %v", err)
	}
	t.Logf("%s — %+v", res.Summary(), res.Files)

	if res.Refused > 0 {
		t.Fatalf("⛔ a relatively-registered root is STILL unreachable from a dispatched "+
			"write. The prototype's one condition stands, the standing trigger must stay "+
			"unwired, and the reason is here: %+v", res.Files)
	}
	if res.Written != 1 {
		t.Fatalf("the run wrote %d of %d file(s), want 1: %+v", res.Written, res.RealFiles(), res.Files)
	}
	onDisk := filepath.Join(dir, "notes", "rel.md")
	got, rerr := os.ReadFile(onDisk)
	if rerr != nil {
		t.Fatalf("the run reported %q and there is no file at %s: %v", res.Summary(), onDisk, rerr)
	}
	if string(got) != string(body) {
		t.Errorf("the host file holds %q, want %q", got, body)
	}
	t.Logf("⭐ a RELATIVE root prefix now resolves from a top-level dispatch — core-go's " +
		"A-28i-3 fix is measured from this side, and the prefix form is no longer load-bearing")
}

// TestMirrorOnAnUnmountedFolderSaysSoOnceAndNotPerFile is the edge case a
// person reaches first: they type `folder mirror` before mounting anything.
//
// ⛔ **Measured before the fix:** three files produced **three identical**
// `404 no_root_mapping` refusals, each naming a full tree path, under a
// summary reading *"0 of 3 file(s) written to disk, 3 REFUSED"*. At 200 files
// that is 200 lines stating the symptom and none stating the cause — and the
// person's actual question is *is this folder mounted?*, which nothing in the
// output answered. A root mapping covers a prefix, so the first refusal IS the
// answer for every file: the run stops and reports the condition once.
//
// ⚠ **The kernel's reason is kept, not swallowed.** One refusal with its full
// code and message stays in `Files`, because a cause that is summarized away
// cannot be routed. What changes is the count and the sentence.
func TestMirrorOnAnUnmountedFolderSaysSoOnceAndNotPerFile(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	folder, err := workbench.CreateFilesFolder(ap.Store(), "Not mounted")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	for _, rel := range []string{"a.md", "b.md", "c.md"} {
		if _, err := workbench.WriteFilesFile(ap, folder.ID, rel, []byte("x"),
			workbench.FilesFileWriteOptions{}); err != nil {
			t.Fatalf("WriteFilesFile %s: %v", rel, err)
		}
	}

	// No AddRoot anywhere — that is the whole setup.
	res, err := workbench.MirrorFolderToDisk(context.Background(), ap, folder.ID)
	if err != nil {
		t.Fatalf("MirrorFolderToDisk on an unmounted folder returned an error rather than a "+
			"reportable outcome: %v", err)
	}
	t.Logf("%s — %+v", res.Summary(), res.Files)

	if !res.NotMounted {
		t.Errorf("NotMounted is false on a folder with no root mapping — the run-level cause "+
			"is not distinguishable from a per-file refusal: %+v", res.Files)
	}
	if len(res.Files) != 1 {
		t.Errorf("the run reported %d refusals for one missing mount, want 1 — a condition "+
			"about the folder stated once per file", len(res.Files))
	}
	if res.Written != 0 {
		t.Errorf("Written = %d with nothing mounted", res.Written)
	}
	// The cause must survive in a form that can be routed.
	if len(res.Files) > 0 {
		// ⭐ Spelled out here rather than compared to `codeNoRootMapping`,
		// on purpose: comparing the production constant to itself would
		// pass however the kernel is spelled, and this assertion's whole
		// job is to go red when the kernel's spelling moves. It did, on
		// 2026-12-09 — `no_root_mapping` → `root_mapping_not_found`,
		// `DOMAIN-LOCAL-FILES` Appendix A, no alias — and this is the only
		// thing in the tree that noticed.
		if res.Files[0].Code != "root_mapping_not_found" {
			t.Errorf("the refusal's Code = %q, want root_mapping_not_found — the per-run "+
				"decision reads this field, so a blank one makes the stop a guess",
				res.Files[0].Code)
		}
		if res.Files[0].Reason == "" {
			t.Error("the kept refusal carries no reason, so the kernel's answer is lost")
		}
	}
	// And the one line a person reads has to name the condition and the remedy.
	if s := res.Summary(); !strings.Contains(s, "not mounted") {
		t.Errorf("Summary() = %q — it does not say the folder is not mounted", s)
	}

	// ⚠ **The sibling edge, in the same arm because it is the same question
	// asked of a different input:** an id for a folder this device does not
	// hold is an ERROR, not an empty successful mirror. A `0 of 0 written`
	// summary for a folder that does not exist reads as success.
	_, err = workbench.MirrorFolderToDisk(context.Background(), ap,
		"0123456789abcdef0123456789abcdef")
	if err == nil {
		t.Error("mirroring an unknown folder id returned no error — an empty run and a " +
			"missing folder are different answers")
	}
}

func mustPath(t *testing.T, folderID, rel string) string {
	t.Helper()
	p, err := filesplane.FilePath(folderID, rel)
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	return p
}
