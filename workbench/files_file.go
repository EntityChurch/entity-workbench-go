package workbench

import (
	"context"
	"fmt"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// This file is the write side of the `files/` plane: placing bytes in a
// folder of the person's own files, as `PROPOSAL-APP-CONVENTION-FILES`
// F-2 shapes the record, F-3 governs the re-write and F-4 governs the
// name.
//
// ⚠ **F-9 calls this PLACING, not importing**, and the distinction is
// normative rather than vocabulary: *"opening a disk file and saving it
// into a folder, dropping a disk file onto a folder, or an app's save
// that the person directed into a folder, are each the person's act of
// placing it. The file record is written in the folder directly, as any
// write is."* `imports/{stamp}/` is for a subgraph that **arrived** from
// elsewhere and has not been placed — a different road, and not this one.

// FilesFileWriteStatus says what a write to the plane actually did.
type FilesFileWriteStatus string

const (
	// FilesFileWritten means the record was bound.
	FilesFileWritten FilesFileWriteStatus = "written"
	// FilesFileUnchanged means F-3 refused the rebind: the bytes hash to
	// the content already bound at this path.
	FilesFileUnchanged FilesFileWriteStatus = "unchanged"
)

// FilesFileWrite reports one write.
type FilesFileWrite struct {
	// Path is where the record is bound: `files/{id}/{rel}`, with rel in
	// Form C (F-4).
	Path string
	// Rel is the folder-relative name as bound — which may differ from
	// the one the caller passed, because F-4 normalizes rather than
	// refusing.
	Rel string
	// Content is the blob the record names.
	Content hash.Hash
	// Size is the byte count, which equals the blob's total_size (F-2).
	Size uint64
	// Status distinguishes a write from F-3's refusal to rebind.
	Status FilesFileWriteStatus
	// Note carries a condition a surface should say out loud rather than
	// swallow. Empty in the ordinary case. Today it has exactly one
	// producer: a bound blob whose `chunking` algorithm this build cannot
	// reproduce, so F-3's comparison could not be made and the write went
	// ahead — see [compareToBoundBlob].
	Note string
}

// FilesFileWriteOptions carries the two DECLARATIONS F-2 admits.
//
// ⛔ **Both are optional and neither may be guessed.** A host that infers
// a media type from the file's extension MUST NOT write the guess into
// the record (two hosts' extension tables differ), and `modified_at` is
// *when the writer changed the content* — never when this device
// received or re-read it. A caller with nothing to declare leaves them
// nil, which is a record with the fields absent, which is a different
// record from one carrying values (F-10 pins it).
type FilesFileWriteOptions struct {
	// MediaType is what the writer declares the bytes are. nil when
	// nobody declared one.
	MediaType *string
	// ModifiedAtMillis is ms since epoch, when the WRITER changed the
	// content. nil when there is no such declaration to carry.
	ModifiedAtMillis *uint64
}

// WriteFilesFile places bytes in a folder at rel.
//
// The name is normalized to Form C first (F-4) and `.folder` is refused
// at the top of the folder (F-1). F-3's comparison runs before any
// write: **a party that re-reads or re-saves a file whose bytes hash to
// the `content` of the record already bound at that path MUST NOT rebind
// the path**, and the comparison uses *the bound blob's own* chunk_size
// and chunking rather than a local default.
//
// ⚠ **The folder must exist.** A write to an unknown id would create a
// folder as a side effect of a typo — one with no record, which F-1
// permits and which would then be indistinguishable from a folder whose
// record has not yet arrived by pull. Either half establishes existence:
// a record at `.folder`, or anything already under the prefix.
// ⛔ **It takes the PEER and not the store, because a file is written at
// two levels and only one of them is L0.** The record is an L0 tree
// binding like everything else in this plane; the bytes go through the
// **dispatched** `system/content:ingest`, because CONTENT §6.4.1's one
// MUST has two parts — write the content store AND bind the canonical
// path — and the kernel's exported L0 helper does only the first. A blob
// ingested at L0 is held, is readable here, and is **`missing` to every
// `system/content:get`, including this peer's own**. Which is to say a
// folder written that way pulls its records to another device and
// delivers none of its files. See [entitysdk.ContentClient.IngestBlob].
func WriteFilesFile(ap *entitysdk.AppPeer, folderID, rel string, body []byte, opts FilesFileWriteOptions) (FilesFileWrite, error) {
	if ap == nil {
		return FilesFileWrite{}, fmt.Errorf("WriteFilesFile: nil peer")
	}
	st := ap.Store()
	if st == nil {
		return FilesFileWrite{}, fmt.Errorf("WriteFilesFile: nil store")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return FilesFileWrite{}, err
	}
	if !filesFolderExists(st, folderID) {
		return FilesFileWrite{}, fmt.Errorf(
			"no folder %q: nothing at %s and its prefix is empty — create one with `folder new <label>`",
			folderID, filesplane.FolderPath(folderID))
	}
	path, err := filesplane.NormalizedFilePath(folderID, rel)
	if err != nil {
		return FilesFileWrite{}, err
	}
	boundRel, ok := filesplane.RelativeToFolder(path, folderID)
	if !ok {
		// Unreachable through NormalizedFilePath, which builds the path
		// from this folder's own prefix. Kept because the alternative is
		// reporting a Rel that is not the bound name.
		return FilesFileWrite{}, fmt.Errorf("WriteFilesFile: %s is not a file inside folder %s", path, folderID)
	}

	// F-3, before anything is written or ingested.
	same, note, err := compareToBoundBlob(st, path, body)
	if err != nil {
		return FilesFileWrite{}, err
	}
	if same {
		ent, _ := st.Get(path)
		existing, decErr := filesplane.FileDataFromEntity(ent)
		if decErr != nil {
			// compareToBoundBlob only reports `same` for a decoded file
			// record, so this cannot happen without a concurrent rebind.
			return FilesFileWrite{}, fmt.Errorf("WriteFilesFile: %s changed under us: %w", path, decErr)
		}
		return FilesFileWrite{
			Path: path, Rel: boundRel, Content: existing.Content, Size: existing.Size,
			Status: FilesFileUnchanged,
		}, nil
	}
	return writeFilesFileRecord(ap, st, path, boundRel, body, opts, note)
}

// writeFilesFileRecord ingests the bytes and binds the record.
func writeFilesFileRecord(ap *entitysdk.AppPeer, st *Store, path, boundRel string, body []byte, opts FilesFileWriteOptions, note string) (FilesFileWrite, error) {
	// ⭐ **THE FOLDER'S OWN NAMESPACE, not the published default.** The
	// namespace is the authorization boundary for these bytes (CONTENT
	// §6.4.1), and `system/content` is where published closures live —
	// which means every public-site grant names it and its subtree. A
	// folder's files are not published by being written, so they are bound
	// where a grant can name this folder and nothing else
	// (`filesplane.ContentNamespace`, arch `W-21s-1`, FILES Am. 4 `A4-2`).
	folderID, ok := filesplane.FolderIDFromPath(path)
	if !ok {
		return FilesFileWrite{}, fmt.Errorf(
			"cannot derive the folder id from %q, so there is no namespace to bind its "+
				"bytes in — refusing rather than ingesting into the published default", path)
	}
	ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
	blobHash, err := ap.Content().IngestBlob(
		context.Background(), filesplane.ContentNamespace(folderID),
		body, ranges, types.ChunkingFastCDC, types.DefaultChunkSize)
	if err != nil {
		return FilesFileWrite{}, fmt.Errorf("ingest blob for %s: %w", path, err)
	}

	rec := filesplane.FileData{
		Content:    blobHash,
		Size:       uint64(len(body)),
		MediaType:  opts.MediaType,
		ModifiedAt: opts.ModifiedAtMillis,
	}
	if err := rec.Validate(); err != nil {
		return FilesFileWrite{}, err
	}
	// F-2's `size` MUST is checked against the blob we just wrote, read
	// back out of the store rather than against our own len(body). The
	// two can only differ if the ingest chunked something else, and that
	// is exactly the case a record carrying the wrong size would make
	// unobservable afterwards.
	blobEnt, ok := st.GetByHash(blobHash)
	if !ok {
		return FilesFileWrite{}, fmt.Errorf("ingest blob for %s reported %s, which is not in the store", path, blobHash)
	}
	blob, err := blobDataOf(blobEnt)
	if err != nil {
		return FilesFileWrite{}, fmt.Errorf("decode the blob just written for %s: %w", path, err)
	}
	if err := filesplane.ValidateFileAgainstBlob(rec, blob.TotalSize); err != nil {
		return FilesFileWrite{}, err
	}

	if _, err := st.Put(path, filesplane.FileType, rec); err != nil {
		return FilesFileWrite{}, fmt.Errorf("bind file record at %s: %w", path, err)
	}
	return FilesFileWrite{
		Path: path, Rel: boundRel, Content: blobHash, Size: rec.Size,
		Status: FilesFileWritten, Note: note,
	}, nil
}

// FilesDeleteRoad names how a delete becomes a version, which is the
// only way it reaches another device (F-11).
type FilesDeleteRoad string

const (
	// FilesDeleteAutoVersioned — the folder has F-7's versions
	// attachment, so the auto-versioner makes the version and binds the
	// marker. Nothing further is needed.
	FilesDeleteAutoVersioned FilesDeleteRoad = "auto-versioned"
	// FilesDeleteOnCommit — the folder has no versions attachment, so
	// this delete is not yet a version. It travels when the prefix is
	// committed, and not before.
	FilesDeleteOnCommit FilesDeleteRoad = "on-commit"
)

// FilesFileDelete reports one delete.
type FilesFileDelete struct {
	// Path and Rel are what was deleted.
	Path string
	Rel  string
	// Removed is false when nothing was bound there.
	Removed bool
	// Road is how this delete becomes a version — which is how it
	// reaches another device. It is a property of the FOLDER, decided
	// before the delete, and nothing about the delete itself.
	Road FilesDeleteRoad
	// Note is the sentence to show a person: what has to happen, if
	// anything, before this delete is on their other devices.
	Note string
}

// Travelled reports whether the delete is already a version, so that
// nothing further has to happen for it to reach a peer that pulls.
//
// ⚠ **It is not *"will this travel"*.** A delete on an unversioned
// folder travels too — on the commit road — so a caller asking the
// broader question must branch on [FilesFileDelete.Road].
func (d FilesFileDelete) Travelled() bool { return d.Road == FilesDeleteAutoVersioned }

// DeleteFilesFile removes a file from a folder.
//
// ⛔ **Whether a delete travels is decided before the delete, not by
// it.** F-11: *"a delete is a version … mere absence is not deletion."*
// Unbinding a path alone leaves a trie that merely LACKS the path, and
// the receiving merge then preserves its own binding — so the file never
// leaves the other device. What makes it a deletion is the canonical
// **deletion marker**, and the marker is bound by whatever emits the
// version.
//
// # ⭐ There are TWO roads to that version, and we had this wrong
//
// This surface used to report a single `WillTravel bool`, true exactly
// when the folder carried F-7's versions attachment, on the reasoning
// that the marker came from the auto-versioner *"and from nothing else
// on this road"*. **That was one kernel's defect read as the rule.**
// REVISION §6.1 Amendment 2 requires the marker whenever auto-version
// **or an explicit `commit`** emits a version; the go kernel's commit
// path skipped it, our two-peer arm measured the resulting behaviour,
// and we routed the conclusion upstream (A-68). Architecture declined
// the framing and filed it as a kernel defect, which go then fixed.
//
// So a bool cannot answer the question honestly: a delete on an
// unversioned folder is not *stuck here*, it is *not a version yet*,
// and committing the prefix sends it. [FilesDeleteRoad] says which case
// this is, and the note says what the person has to do.
//
// It reports rather than refuses, either way: a person deleting a file
// in their own folder is not something to block on configuration. What
// would be wrong is letting them believe it reached their other devices
// when it has not — or, now, telling them it never will when it will.
func DeleteFilesFile(st *Store, folderID, rel string) (FilesFileDelete, error) {
	return DeleteFilesFileExpecting(st, folderID, rel, hash.Hash{})
}

// DeleteFilesFileExpecting is [DeleteFilesFile] for a caller that knows
// which version of the file it is deleting.
//
// ⭐ **This is the form `entity-browser-rust`'s `BR-26b-1` asks for**: *a
// host that removes a file record by a person's act MUST remove it only
// while it is the record that act read.* A zero `expected` means *whatever
// is bound at the moment of the call*, which closes the read-to-unbind
// window and nothing more; passing the hash a surface actually showed
// somebody closes the window that matters — the one between a person seeing
// a file and deciding to delete it, which under file sync is long enough
// for another device's edit to land.
//
// A surface with a listing in front of a person SHOULD pass what it listed.
// The CLI verb does not, yet, because a path typed at a prompt was read from
// nothing; that is honest rather than a gap.
func DeleteFilesFileExpecting(st *Store, folderID, rel string, expected hash.Hash) (FilesFileDelete, error) {
	if st == nil {
		return FilesFileDelete{}, fmt.Errorf("DeleteFilesFile: nil store")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return FilesFileDelete{}, err
	}
	path, err := filesplane.NormalizedFilePath(folderID, rel)
	if err != nil {
		return FilesFileDelete{}, err
	}
	boundRel, _ := filesplane.RelativeToFolder(path, folderID)
	out := FilesFileDelete{Path: path, Rel: boundRel}

	if _, versioned := FilesFolderVersionsEnabled(st, folderID); versioned {
		out.Road = FilesDeleteAutoVersioned
		out.Note = "this folder is versioned, so the delete is already a version and reaches " +
			"every peer that pulls it (F-7, F-11)"
	} else {
		out.Road = FilesDeleteOnCommit
		out.Note = "this folder has no versions attachment, so the delete is not a version yet " +
			"and has not left this device — a delete reaches another peer only as a version " +
			"binding the deletion marker. Commit the folder's prefix and it travels; turn " +
			"versions on and every later change travels without being asked (F-7, F-11)"
	}
	// ⛔ **This is the delete a person performs, and `Removed` is what
	// they are told.** Every branch above has already decided which road
	// the delete travels and written the operator a sentence about it; if
	// the unbind itself does not land, all of that describes a deletion
	// that did not happen, for a file still bound at its path and still
	// listed in the folder. Refuse instead — the error reaches the same
	// surface the note would have.
	// ⭐ **The unbind is CONDITIONAL on the record this call read** — a
	// compare-and-remove, `entity-browser-rust`'s `B-198` class.
	//
	// They lost data to the blind form and routed it as `BR-26b-1`: a host
	// that plans a remove from one view of a path and then unbinds the path
	// **blind** unbinds whatever is there now, and under file sync *a remote
	// edit landing mid-act is the normal case, not a rare one.* They named
	// this function as the same class, for information rather than as a defect
	// claim, and they were right: it ended in an unconditional `st.Remove`.
	//
	// ⚠ **This closes the window between the read and the unbind, which is
	// the half that needs no ruling.** The other half — *the version the
	// person's ACT read*, which for a long-lived surface is older than
	// anything this call can see — needs an expectation passed in from the
	// caller, and its shape is `BR-26b-1`, owed by arch before I1's run. When
	// it lands, it is a parameter here and this read becomes the fallback.
	want := expected
	if want.IsZero() {
		ent, bound := st.Get(path)
		if !bound {
			// Nothing at the path, and the caller named no version. Keep the
			// unconditional form so *already gone* stays `Removed: false` and
			// not an error — a person deleting a file twice has not done
			// anything wrong. A caller that DID name a version gets the
			// conflict instead, because *the thing I meant to delete is not
			// there* is exactly what it asked to be told.
			removed, err := st.Remove(path)
			if err != nil {
				return FilesFileDelete{}, fmt.Errorf(
					"delete %s: the file is still bound at its path: %w", path, err)
			}
			out.Removed = removed
			return out, nil
		}
		want = ent.ContentHash
	}
	if err := st.CompareAndRemove(path, want); err != nil {
		return FilesFileDelete{}, fmt.Errorf(
			"delete %s: the file changed while this delete was being made, so nothing was "+
				"unbound — read it again and delete the version you meant (F-11; the newer "+
				"binding is almost always a change that arrived from another device): %w",
			path, err)
	}
	out.Removed = true
	return out, nil
}

// compareToBoundBlob answers F-3's question: do these bytes hash to the
// content already bound at path?
//
// ⚠ **It chunks with the BOUND blob's own `chunk_size` and `chunking`,
// never with a local default**, which is the half of F-3 that is easy to
// drop and expensive to drop: *"without it a peer with a different
// default sees a change in every file it re-reads."* Our own default has
// moved once already (4 MiB → 1 MiB), so this is not only a cross-impl
// concern — it is also this tree's own history.
//
// The three answers are distinct on purpose:
//
//   - (false, "", nil) — nothing bound, or something that is not a file
//     record. Write.
//   - (true, "", nil) — same bytes. F-3 forbids the rebind.
//   - (false, note, nil) — the bound blob declares a chunking this build
//     cannot reproduce, so the comparison **could not be made**. We do
//     not claim sameness we did not establish, so the caller writes —
//     and the note says why, because the cost is a version recording a
//     change that may not be one, and a silent one of those is the
//     bounce F-3 exists to stop.
func compareToBoundBlob(st *Store, path string, body []byte) (same bool, note string, err error) {
	ent, ok := st.Get(path)
	if !ok {
		return false, "", nil
	}
	rec, decErr := filesplane.FileDataFromEntity(ent)
	if decErr != nil {
		// Not a file record of this convention (F-8). It is not ours to
		// compare against, and overwriting it is the caller's act.
		return false, "", nil
	}
	blobEnt, ok := st.GetByHash(rec.Content)
	if !ok {
		// F-6/F-14's listed-but-no-bytes case: the record arrived and
		// the second leg has not run. We cannot compare, and writing is
		// right — the person is supplying the bytes the record names.
		return false, "", nil
	}
	blob, err := blobDataOf(blobEnt)
	if err != nil {
		return false, "", nil
	}
	var ranges []chunker.ChunkRange
	switch blob.Chunking {
	case types.ChunkingFastCDC:
		ranges = chunker.ChunkFastCDC(body, blob.ChunkSize)
	case types.ChunkingFixed:
		ranges = chunker.ChunkFixed(body, blob.ChunkSize)
	default:
		return false, fmt.Sprintf(
			"the blob bound at %s declares chunking algorithm %d, which this build cannot reproduce — "+
				"F-3's unchanged-bytes comparison could not be made, so the write went ahead and may "+
				"record a version for bytes that did not change",
			path, blob.Chunking), nil
	}
	candidate, _, buildErr := content.BuildBlob(body, ranges, blob.Chunking, blob.ChunkSize)
	if buildErr != nil {
		// ⛔ **A comparison we could not make is NOT an error of this
		// write.** `chunk_size` is a value the *sender* of a blob chose
		// (DOMAIN-LOCAL-FILES §5.5 requires the recompute to use the
		// incoming blob's own), so every parameter here is data another
		// device supplied. Returning an error let a remote record decide
		// that a person's local save fails — and the record needed no
		// malice, only a `chunk_size` of 0.
		//
		// Before core-go's `e03e09a1` this same input did something worse
		// and quieter: `ChunkFastCDC` never advanced, so the comparison
		// appended empty ranges until the machine ran out of memory (87.7 GB
		// in 56 s at their measurement, core-go
		// `ROUTING-2026-11-25-k-entity-system-architecture-entity-workbench-go-a-blob-s-chunk-size-of-zero-hung-go-s-chunker-until-the-machine-ran-out-of-memory-and-the-spec-does-not-say-what-a-receiver-does-with-it`
		// §2). Their fix turns the hang into this refusal; what the refusal
		// MEANS here was left to us, and it is the same answer the
		// unreproducible-algorithm arm above already gives.
		//
		// So: inconclusive, say why, and let the caller write. We do not
		// claim sameness we did not establish, and the cost is the one F-3
		// documents — a version recorded for bytes that may not have
		// changed, never a silent one.
		return false, fmt.Sprintf(
			"the blob bound at %s declares chunking %d at chunk_size %d, which this build "+
				"could not reproduce (%v) — F-3's unchanged-bytes comparison could not be made, "+
				"so the write went ahead and may record a version for bytes that did not change",
			path, blob.Chunking, blob.ChunkSize, buildErr), nil
	}
	return candidate.ContentHash == rec.Content, "", nil
}

// blobDataOf decodes a `system/content/blob`, checking the tag first for
// F-8's reason — the blob hash in a file record is a hash like any
// other, and what it resolves to is whatever was put there.
func blobDataOf(ent entity.Entity) (types.ContentBlobData, error) {
	if ent.Type != types.TypeContentBlob {
		return types.ContentBlobData{}, fmt.Errorf("expected %s, got %s", types.TypeContentBlob, ent.Type)
	}
	var blob types.ContentBlobData
	if err := ecf.Decode(ent.Data, &blob); err != nil {
		return types.ContentBlobData{}, err
	}
	return blob, nil
}

// filesFolderExists reports whether a folder is there at all — by its
// record, or by anything under its prefix.
//
// Both halves are needed and the second is not belt-and-braces: F-1
// permits a folder with no record, and F-11 makes it reachable, because
// a `pull` can deliver a file before the record. A check on the record
// alone would refuse a write into a folder that is demonstrably present.
func filesFolderExists(st *Store, folderID string) bool {
	if _, ok := st.Get(filesplane.FolderPath(folderID)); ok {
		return true
	}
	for _, e := range st.List(filesplane.ContentPrefix(folderID)) {
		if _, under := RelativeUnder(e.Path, filesplane.ContentPrefix(folderID)); under {
			return true
		}
	}
	return false
}
