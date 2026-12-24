package workbench_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_folder_mount_test.go — **a folder mounted on a disk is readable as a
// folder**, which is increment 3's first acceptance criterion
// (`DIRECTION-FILES-AND-FOLDERS.md` §10.2).
//
// # What this holds, and why it is worth a standing check
//
// F-7 says a folder's **mount** attachment is *a `DOMAIN-LOCAL-FILES` root
// mapping, with the folder's prefix as its tree prefix.* Three things have to
// be true at once for that to reach a person, and each is checked below: the
// kernel must accept the mapping, the bridge must bind the record type this
// plane reads (F-2's `app/files/file`), and the folder's own reader must decode
// what the bridge bound. **All three hold as of DOMAIN-LOCAL-FILES v1.6
// DRAFT 4 §11a L-1**, landed at the kernel in `508eb345`.
//
// ⚠ **This file began as the opposite assertion and that is the point of
// keeping it.** It was `TestSpike_AMountAtAFoldersPrefixBindsTheWrongRecordType`
// — a tripwire written to FAIL the day core-go landed §5.1, because until then
// the bridge bound `local/files/file`, the folder's reader refused it under
// F-8, and a mounted folder's files were listed by the bridge and invisible to
// the folder. It fired on 2026-11-25, the same day the kernel landed the type
// tag, and no reply was waited for. **A tripwire that has fired is a check that
// has an answer**, so the assertions are inverted here rather than deleted: the
// cheapest way to learn the record type has regressed is for this to go red
// again.
//
// The one thing it does NOT establish: that a folder's own verbs write to the
// disk. That is increment 3's second half, and at the time of writing the byte
// leg's disk write is named end to end and not built — see
// `docs/agents/memory/MOUNTS-AND-LOCAL-FILES.md`.

// TestAMountAtAFoldersPrefixIsReadableAsAFolder mounts a host directory with
// the folder's prefix as its tree prefix, and holds the three facts that make
// a file written with an editor reach the folder that contains it.
func TestAMountAtAFoldersPrefixIsReadableAsAFolder(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	lf := ap.LocalFilesHandler()
	if lf == nil {
		t.Fatal("no local/files handler on this peer, so the mount road cannot be measured")
	}

	folder, err := workbench.CreateFilesFolder(ap.Store(), "Mounted")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	prefix := filesplane.ContentPrefix(folder.ID)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "on-disk.md"),
		[]byte("# written with an editor, not a verb\n"), 0o644); err != nil {
		t.Fatalf("write the host file: %v", err)
	}

	// ⭐ **FACT 1: the mapping is accepted.** The folder's own prefix as a
	// mount's tree prefix is not refused — no overlap complaint, no namespace
	// restriction. So F-7's mount attachment is expressible against today's
	// kernel, and no kernel surface is owed for it.
	retain := true
	if err := lf.AddRoot("mounted", localfiles.RootConfigData{
		Prefix:         prefix,
		FilesystemRoot: dir,
		RetainContent:  &retain,
	}, ap.RawContentStore(), ap.RawLocationIndex()); err != nil {
		t.Fatalf("AddRoot at a folder's own prefix was REFUSED: %v\n"+
			"  => this is a REGRESSION of FACT 1, and it is the expensive kind: F-7's mount "+
			"attachment is no longer expressible, and increment 3 would need a kernel surface "+
			"rather than the record-type agreement it has today", err)
	}

	// Index the directory. ⚠ `StartWatching` is the only road core-go exposes
	// for it — its **initial scan** is what binds what is already on disk,
	// which is why our own mount verb subscribes before calling it. There is
	// no exported reconcile.
	if err := lf.StartWatching(context.Background(), "mounted",
		ap.RawContentStore(), ap.RawLocationIndex(), hash.Hash{}); err != nil {
		t.Fatalf("StartWatching: %v", err)
	}
	// The initial scan is asynchronous, so poll rather than sleep once.
	deadline := time.Now().Add(5 * time.Second)
	var bound []string
	for time.Now().Before(deadline) {
		bound = nil
		for _, e := range ap.Store().List(prefix) {
			rel, under := workbench.RelativeUnder(e.Path, prefix)
			if under && rel != "" && rel != filesplane.FolderRecordName {
				bound = append(bound, rel)
			}
		}
		if len(bound) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	sort.Strings(bound)
	if len(bound) == 0 {
		t.Fatalf("nothing was bound under %s after a reconcile, so the mount indexed the "+
			"directory somewhere else — report the actual prefix before concluding anything "+
			"about record types", prefix)
	}
	t.Logf("FACT 1: a mount at a folder's own prefix is accepted, and bound %v", bound)

	// ⭐ **FACT 2: the bridge binds the record this plane reads.** This is
	// L-1: every path under a mapped prefix binds `app/files/file`, and
	// `local/files/file` is the shape of a read or write RESULT only.
	path, err := filesplane.FilePath(folder.ID, "on-disk.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	ent, found := ap.Store().Get(path)
	if !found {
		t.Fatalf("nothing at %s though %v was bound under the prefix", path, bound)
	}
	if ent.Type == localfiles.TypeFile {
		t.Fatalf("the bridge bound %s at %s — L-1 has REGRESSED at the kernel, and a mounted "+
			"folder's files are invisible to the folder again. Route it to entity-core-go the "+
			"same day; the history is in this file's own doc comment",
			localfiles.TypeFile, path)
	}
	if !workbench.IsBoundFileType(ent.Type) {
		t.Fatalf("the bridge bound %q, which this tree reads as no file record at all "+
			"(it reads %s) — the record type is a fourth thing and a packet must name it",
			ent.Type, workbench.BoundFileTypes)
	}
	t.Logf("FACT 2: the bridge bound %q at %s", ent.Type, path)

	// ⭐ **FACT 3: and so the folder's own reader decodes it**, type-first,
	// which is F-8 being satisfied rather than merely enforced.
	//
	// ⚠ **The reader is [workbench.BoundFileRecord], NOT
	// `filesplane.FileDataFromEntity`.** This assertion named the latter
	// until 2026-12-24 and went red when FILES Amendment 14 landed — but
	// the decoder was never the thing under test and it was not wrong to
	// refuse: `filesplane` is pinned to F-2's tag on purpose (F-8, and the
	// `FileType` doc comment: a CONVENTION type, not ours to respell), so
	// a decoder that accepted `app/file-bundle/file` would be the defect.
	// **The reader a mounted folder actually goes through is the bound-record
	// reader**, which admits all three tags, and pointing the check at the
	// production road is what makes FACT 3 mean what its sentence says.
	fd, ok := workbench.BoundFileRecord(ent)
	if !ok {
		t.Fatalf("the folder's own reader refused the record the bridge bound at %s (type %q); "+
			"it reads %s", path, ent.Type, workbench.BoundFileTypes)
	}
	if fd.Content.IsZero() {
		t.Error("the bound record names no blob, so the file is listed and can never become " +
			"readable (F-6 kind 2 forever)")
	}

	// ⭐ **FACT 3b: the row reaches the person.** Decoding is necessary and
	// was not sufficient — the explorer's `files` plane gated on F-2's tag
	// alone, so every Amendment 14 record fell through to the `doc/*` arm,
	// failed there, and was DROPPED. The file was bound, decodable, listed
	// by the bridge, and absent from the folder holding it; nothing errored.
	// **That is the failure this file exists to catch, and FACT 3 alone did
	// not catch it**, so the user-visible consequence is now asserted
	// directly. A size of 0 is correct and expected here: an Amendment 14
	// entry carries no size field (§2) and the blob is where a size lives.
	m := workbench.NewFileExplorerModel(ap.Store())
	defer m.Close()
	if err := m.SetFolder(folder.ID); err != nil {
		t.Fatalf("SetFolder(%s): %v", folder.ID, err)
	}
	out := m.Render()
	var row *workbench.ExplorerEntry
	for i := range out.Entries {
		if out.Entries[i].Name == "on-disk.md" {
			row = &out.Entries[i]
		}
	}
	if row == nil {
		t.Fatalf("the folder lists %d entries and on-disk.md is NOT one of them, though the "+
			"record is bound at %s and decodes: the mounted file is invisible in the folder "+
			"that contains it. Entries=%+v", len(out.Entries), path, out.Entries)
	}
	if row.IsDir {
		t.Errorf("on-disk.md listed as a directory")
	}

	// And the consequence in the shape a person would meet: the byte leg
	// counts a mounted file as a file, and — the mount retains content — as
	// one whose bytes are already on this device.
	res, err := workbench.FetchFolderBytes(context.Background(), ap, folder.ID, ap.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if res.NotAFile != 0 {
		t.Errorf("the byte leg reported NotAFile=%d for a mounted file; want 0: %+v",
			res.NotAFile, res.Files)
	}
	if res.RealFiles() != 1 {
		t.Errorf("the byte leg counted RealFiles=%d; want 1 — the mounted file is a file of "+
			"this folder: %+v", res.RealFiles(), res.Files)
	}
	if strings.Contains(res.Summary(), filesplane.FileType) {
		t.Errorf("Summary() = %q still names the record type as missing", res.Summary())
	}

	t.Logf("FACT 3: %s", res.Summary())
	t.Log("CONCLUSION — a folder mounted at its own prefix is readable as a folder: the mount " +
		"mapping, the prefix, the reconcile, the indexing and the record type all agree. What " +
		"increment 3 still owes is the other direction — a folder's own verbs reaching the disk.")
}
