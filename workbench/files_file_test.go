package workbench_test

import (
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// Tier: component (TESTING-STRATEGY §2) — one real peer's store, no
// network. The store comes from `CreatePeer` and not from the cheap
// `NewStore(NewMemoryContentStore(), …)` fixture on purpose: that
// fixture has no namespacing index, so `List` hands back bare relative
// paths and every prefix-arithmetic bug in this file's call graph would
// be invisible (`tree_path.go` documents that as AP4's shape, and it has
// cost this repo five bugs).

// peerStore answers the PEER, not the store, and the rename would have
// been cosmetic: `WriteFilesFile` needs the peer, because a file's bytes
// go through the dispatched ingest while its record stays L0. Tests that
// only want the L0 handle take `.Store()` from it at the call site.
func peerStore(t *testing.T) *entitysdk.AppPeer {
	t.Helper()
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })
	return ap
}

func aFolder(t *testing.T, st *workbench.Store, label string) filesplane.Folder {
	t.Helper()
	f, err := workbench.CreateFilesFolder(st, label)
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	return f
}

// TestWriteFilesFileWritesTheConventionsRecord is the plane's first file
// record, and the assertion that matters is the TYPE.
//
// ⛔ This plane had never written a file record, so it carries no
// migration debt — *and it keeps that only while the create verb writes
// `app/files/file`.* Shipping it on `workbench.DocFileData` (which
// carries `path`, `title`, `language`, `kind` and an extension-table
// `media_type`) would manufacture the two-models-of-one-person's-files
// problem on day one.
func TestWriteFilesFileWritesTheConventionsRecord(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")

	body := []byte("the instrument said 0.\n")
	w, err := workbench.WriteFilesFile(ap, f.ID, "notes/a.md", body, workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}
	if w.Status != workbench.FilesFileWritten {
		t.Fatalf("status %q, want written", w.Status)
	}
	ent, ok := st.Get(w.Path)
	if !ok {
		t.Fatalf("nothing bound at %s", w.Path)
	}
	if ent.Type != filesplane.FileType {
		t.Fatalf("bound a %s at %s, want %s — a doc/* record here is the migration debt this "+
			"plane does not have yet", ent.Type, w.Path, filesplane.FileType)
	}
	rec, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rec.Size != uint64(len(body)) {
		t.Errorf("record size %d, want %d", rec.Size, len(body))
	}
	// The blob is real and its total_size is what the record claims.
	blobEnt, ok := st.GetByHash(rec.Content)
	if !ok {
		t.Fatalf("the record names blob %s, which is not in the store", rec.Content)
	}
	if blobEnt.Type != types.TypeContentBlob {
		t.Fatalf("the record's content is a %s, not a %s", blobEnt.Type, types.TypeContentBlob)
	}

	// The file shows up as a file in the folder, and the folder's own
	// record does not (F-1 reserves `.folder`; forget the exclusion and
	// every folder lists a phantom first file).
	var names []string
	for _, e := range st.List(filesplane.ContentPrefix(f.ID)) {
		if rel, isFile := filesplane.RelativeToFolder(e.Path, f.ID); isFile {
			names = append(names, rel)
		}
	}
	if len(names) != 1 || names[0] != "notes/a.md" {
		t.Fatalf("folder lists %v, want exactly [notes/a.md]", names)
	}
}

// TestUnchangedBytesAreNotAWrite is F-3, the plain case.
func TestUnchangedBytesAreNotAWrite(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")
	body := []byte("same bytes\n")

	first, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", body, workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	before, _ := st.Get(first.Path)

	again, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", body, workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("second write: %v", err)
	}
	if again.Status != workbench.FilesFileUnchanged {
		t.Fatalf("re-saving identical bytes reported %q — F-3 makes NOT rebinding a MUST, because "+
			"a rebind is a change to every replica and versioning records it", again.Status)
	}
	after, _ := st.Get(first.Path)
	if before.ContentHash != after.ContentHash {
		t.Fatal("the record's bytes changed on a no-op write")
	}

	// Control: different bytes DO write. Without this arm the test above
	// passes against a function that never writes anything.
	changed, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", []byte("other bytes\n"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("changed write: %v", err)
	}
	if changed.Status != workbench.FilesFileWritten {
		t.Fatalf("different bytes reported %q, want written", changed.Status)
	}
	if changed.Content == first.Content {
		t.Fatal("different bytes produced the same content hash")
	}
}

// TestUnchangedBytesUseTheBoundBlobsOwnChunking is the half of F-3 that
// is easy to drop, and dropping it is expensive: *"the comparison chunks
// the bytes with the bound blob's own `chunk_size` and `chunking`, never
// with a local default … without it a peer with a different default sees
// a change in every file it re-reads."*
//
// ⚠ Not only a cross-impl concern. **This tree's own default has already
// moved once** (4 MiB → 1 MiB at CONTENT v3.6), so a folder can hold a
// record written under the old one.
//
// The fixture binds a record naming a blob chunked FIXED at 64 KiB —
// neither of our defaults — and then writes the same bytes. A comparison
// using our own default computes a different blob hash and would report
// a write; the correct one re-chunks the way the bound blob says.
func TestUnchangedBytesUseTheBoundBlobsOwnChunking(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")
	body := []byte("bytes chunked another way\n")

	// 64 KiB: a fixed size that is neither of this tree's two defaults.
	//
	// ⚠ A literal on purpose. This was `types.MinChunkSize` until
	// CONTENT 3.9 retired MIN_CHUNK_SIZE and its Go constant. The
	// surviving 64 KiB constant, `types.InlineThreshold`, has the same
	// value and an unrelated meaning — §10.1's inline threshold, which
	// core's own comment says "is not a chunk-size bound" — so borrowing
	// it would leave this fixture silently measuring something else the
	// day that threshold moves. What the fixture needs is only "not our
	// default", which is a property of this test, not of the spec.
	const foreignSize uint64 = 64 * 1024
	ranges := chunker.ChunkFixed(body, foreignSize)
	foreignBlob, err := content.StoreBlob(body, ranges, types.ChunkingFixed, foreignSize, st.ContentStore())
	if err != nil {
		t.Fatalf("ingest the foreign-chunked blob: %v", err)
	}
	ourBlob, err := content.StoreBlob(body,
		chunker.ChunkFastCDC(body, types.DefaultChunkSize),
		types.ChunkingFastCDC, types.DefaultChunkSize, st.ContentStore())
	if err != nil {
		t.Fatalf("ingest our-default blob: %v", err)
	}
	if foreignBlob == ourBlob {
		t.Fatal("the fixture proves nothing: the two chunkings produced the same blob hash")
	}

	path, err := filesplane.NormalizedFilePath(f.ID, "a.txt")
	if err != nil {
		t.Fatalf("path: %v", err)
	}
	if _, err := st.Put(path, filesplane.FileType,
		filesplane.FileData{Content: foreignBlob, Size: uint64(len(body))}); err != nil {
		t.Fatalf("bind the foreign record: %v", err)
	}

	w, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", body, workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}
	if w.Status != workbench.FilesFileUnchanged {
		t.Fatalf("re-saving the same bytes over a differently-chunked blob reported %q — the "+
			"comparison used a local default instead of the bound blob's own chunking (F-3)",
			w.Status)
	}
	if w.Content != foreignBlob {
		t.Errorf("the result names %s, want the already-bound %s", w.Content, foreignBlob)
	}
}

// TestABoundBlobsChunkSizeCannotBlockAPersonsSave holds F-3's answer for a
// blob whose declared chunking this build cannot reproduce *because of its
// parameters* rather than its algorithm.
//
// ⛔ **Every value the comparison reads is data another device supplied.**
// DOMAIN-LOCAL-FILES §5.5 requires the recompute to use the incoming blob's
// own `chunk_size`, so a record can name a blob declaring 0 — and nothing in
// the spec says what a receiver does with it (core-go `-25-k` §3, open at
// arch). Two answers were wrong before this one: it used to HANG, appending
// empty ranges until memory ran out, and after core-go's `e03e09a1` made
// `BuildBlob` refuse it, it returned an error that **failed the person's
// save**. A remote record must not be able to do either.
//
// Tier: component.
func TestABoundBlobsChunkSizeCannotBlockAPersonsSave(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")
	body := []byte("bytes whose bound blob lies about its chunk size\n")

	// A real blob, then the same blob re-declared at chunk_size 0: valid
	// chunks, an unreproducible parameter. This is the shape that arrives,
	// not a corrupt entity.
	ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
	good, err := content.StoreBlob(body, ranges, types.ChunkingFastCDC,
		types.DefaultChunkSize, st.ContentStore())
	if err != nil {
		t.Fatalf("store the well-formed blob: %v", err)
	}
	goodEnt, ok := st.ContentStore().Get(good)
	if !ok {
		t.Fatal("the blob just stored is not in the content store")
	}
	var blob types.ContentBlobData
	if err := ecf.Decode(goodEnt.Data, &blob); err != nil {
		t.Fatalf("decode the blob: %v", err)
	}
	blob.ChunkSize = 0
	zeroEnt, err := blob.ToEntity()
	if err != nil {
		t.Fatalf("re-encode at chunk_size 0: %v", err)
	}
	zeroBlob, err := st.ContentStore().Put(zeroEnt)
	if err != nil {
		t.Fatalf("store the chunk_size-0 blob: %v", err)
	}

	path, err := filesplane.NormalizedFilePath(f.ID, "a.txt")
	if err != nil {
		t.Fatalf("path: %v", err)
	}
	if _, err := st.Put(path, filesplane.FileType,
		filesplane.FileData{Content: zeroBlob, Size: uint64(len(body))}); err != nil {
		t.Fatalf("bind the record naming it: %v", err)
	}

	// The write must COMPLETE. A deadline, because the failure this guards
	// against was an unbounded loop and a hung test is a worse report than
	// a failed one.
	done := make(chan struct{})
	var w workbench.FilesFileWrite
	var writeErr error
	go func() {
		defer close(done)
		w, writeErr = workbench.WriteFilesFile(ap, f.ID, "a.txt", body, workbench.FilesFileWriteOptions{})
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatalf("WriteFilesFile did not return within 30s against a blob declaring chunk_size 0 — "+
			"the F-3 comparison is looping on a parameter it cannot reproduce, which is the "+
			"out-of-memory shape core-go measured at %d bytes", len(body))
	}

	if writeErr != nil {
		t.Fatalf("a bound blob declaring chunk_size 0 FAILED the save: %v\n"+
			"  => a record another device supplied must not be able to stop a person saving "+
			"their own file. F-3's contract for a comparison it cannot make is (false, note, nil)",
			writeErr)
	}
	if w.Status != workbench.FilesFileWritten {
		t.Errorf("status %q; want %q — a comparison that could not be made is not sameness",
			w.Status, workbench.FilesFileWritten)
	}
	if w.Note == "" {
		t.Error("the write carries no Note — F-3 records a version here that may not be a " +
			"change, and a silent one of those is the bounce F-3 exists to stop")
	}
	if !strings.Contains(w.Note, "could not be made") {
		t.Errorf("Note = %q — it does not say the comparison could not be made", w.Note)
	}
	t.Logf("the save completed and said why: %s", w.Note)
}

// TestFileWriteRefusesWhatTheConventionRefuses collects the boundary
// cases, each with the rule it belongs to.
func TestFileWriteRefusesWhatTheConventionRefuses(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")

	// F-1: the reserved name at the top of a folder. A write admitted
	// here would overwrite the folder's own record with a file, losing
	// the label and propagating the loss on the next pull.
	if _, err := workbench.WriteFilesFile(ap, f.ID, filesplane.FolderRecordName, []byte("x"),
		workbench.FilesFileWriteOptions{}); err == nil {
		t.Errorf("admitted a write at %s", filesplane.FolderRecordName)
	}
	// A folder that does not exist. Without this a typo creates a
	// recordless folder, which F-1 permits and which is then
	// indistinguishable from one whose record has not arrived yet.
	if _, err := workbench.WriteFilesFile(ap, "0123456789abcdef0123456789abcdef", "a.txt",
		[]byte("x"), workbench.FilesFileWriteOptions{}); err == nil {
		t.Error("admitted a write into a folder that does not exist")
	}
	// F-4's one refusal.
	if _, err := workbench.WriteFilesFile(ap, f.ID, string([]byte{0xff, 'x'}), []byte("x"),
		workbench.FilesFileWriteOptions{}); err == nil {
		t.Error("admitted a name that is not valid UTF-8")
	}
	// And F-4 normalizes rather than refusing: the decomposed name binds
	// at the composed path, and the result says which name it used.
	// Escapes, not literals: the two spellings are indistinguishable in
	// a source file, and a fixture whose halves are byte-equal asserts
	// nothing while looking right.
	const decomposed, composed = "cafe\u0301.txt", "caf\u00e9.txt"
	w, err := workbench.WriteFilesFile(ap, f.ID, decomposed, []byte("x"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("refused a decomposed name instead of normalizing it: %v", err)
	}
	if decomposed == composed {
		t.Fatal("the fixture is not testing anything")
	}
	if !strings.HasSuffix(w.Path, composed) || w.Rel != composed {
		t.Errorf("bound at %q with rel %q, want the composed form", w.Path, w.Rel)
	}
}

// TestDeleteSaysWhetherItTravels pins the sentence, because the two
// outcomes are each locally consistent and only a sentence tells them
// apart. The cross-peer halves are in
// `files_pull_twopeer_test.go`.
func TestDeleteSaysWhetherItTravels(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")
	if _, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", []byte("x"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("write: %v", err)
	}

	del, err := workbench.DeleteFilesFile(st, f.ID, "a.txt")
	if err != nil {
		t.Fatalf("DeleteFilesFile: %v", err)
	}
	if !del.Removed {
		t.Fatal("removed nothing")
	}
	if del.Road != workbench.FilesDeleteOnCommit {
		t.Errorf("road is %q, want %q: with no versions attachment the delete is not a version "+
			"yet, so it reaches another device only once the prefix is committed",
			del.Road, workbench.FilesDeleteOnCommit)
	}
	if del.Travelled() {
		t.Error("claims the delete is already a version, with no versions attachment on the folder")
	}
	if del.Note == "" {
		t.Error("a delete that has not left this device yet must say what sends it")
	}
	if _, stillBound := st.Get(del.Path); stillBound {
		t.Errorf("%s is still bound locally", del.Path)
	}
	// Deleting what is not there removes nothing and is not an error:
	// the caller decides whether that is worth reporting.
	again, err := workbench.DeleteFilesFile(st, f.ID, "a.txt")
	if err != nil {
		t.Fatalf("second delete errored: %v", err)
	}
	if again.Removed {
		t.Error("the second delete claims to have removed something")
	}
}

// TestDeleteNamesTheVersionItRead is `entity-browser-rust`'s `BR-26b-1`, from
// their `B-198` — a data loss they had and routed as a rule they suggest.
//
// ⛔ **The failure it forbids.** A host plans a delete from one view of a path
// and then unbinds **the path**, so what it actually unbinds is whatever is
// bound there at that instant. With a folder converging from another device
// that is routinely a version the person never saw, and the newer version is
// then unbound by an act that was about the older one. Under file sync *a
// remote edit landing mid-act is the normal case, not a rare one.*
//
// They named `DeleteFilesFile` as the same class, for information rather than
// as a defect claim, and they were right: it ended in an unconditional
// `st.Remove`.
func TestDeleteNamesTheVersionItRead(t *testing.T) {
	ap := peerStore(t)
	st := ap.Store()
	f := aFolder(t, st, "Notes")
	first, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", []byte("first"),
		workbench.FilesFileWriteOptions{})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	stale, bound := st.Get(first.Path)
	if !bound {
		t.Fatal("the fixture never bound the record")
	}

	// What sync does: a newer version of the same file lands at the path.
	if _, err := workbench.WriteFilesFile(ap, f.ID, "a.txt", []byte("second, from another device"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("second write: %v", err)
	}
	current, _ := st.Get(first.Path)
	if current.ContentHash == stale.ContentHash {
		t.Fatal("the fixture is not testing anything — the second write did not rebind")
	}

	// The act read the FIRST record, so the delete must not take the second.
	if _, err := workbench.DeleteFilesFileExpecting(st, f.ID, "a.txt", stale.ContentHash); err == nil {
		t.Error("a delete naming the version it read unbound a NEWER version instead — this is " +
			"the B-198 data loss, and the newer version is gone with no record of it")
	}
	if _, stillBound := st.Get(first.Path); !stillBound {
		t.Fatalf("%s was unbound by a delete that named a different version", first.Path)
	}

	// Naming the version that IS there deletes it.
	del, err := workbench.DeleteFilesFileExpecting(st, f.ID, "a.txt", current.ContentHash)
	if err != nil {
		t.Fatalf("DeleteFilesFileExpecting with the current version: %v", err)
	}
	if !del.Removed {
		t.Error("removed nothing while naming the bound version")
	}
	if _, stillBound := st.Get(first.Path); stillBound {
		t.Errorf("%s is still bound after a matching delete", first.Path)
	}
}
