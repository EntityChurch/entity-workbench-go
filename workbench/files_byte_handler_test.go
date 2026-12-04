package workbench

// `app/files` `get-request` — FILES Amendment 5 `A5-1` / `A5-2`, arch
// `A-23b-2`.
//
// ⭐ **THE ROW THAT MATTERS IS THE REFUSAL SHAPE, not the happy path.** A5-1
// rules two inadmissible cases to `missing` *as a hash not held*, where
// `entity-browser-rust`'s prototype answered `409 hash_mismatch` and `400`.
// Core `-L` L2 is the reason: an inadmissible hash is answered exactly as an
// absent one, so the answer is not an oracle for what this peer holds. A test
// that only proves the bytes come back cannot tell the two implementations
// apart, and a reader of a cross-host share would see two shapes.
//
// Tier: unit (TESTING-STRATEGY) — real records, real store and index, real
// handler body, no peer and no dispatch. The authorization step
// (`CheckCallerPath`) is exercised by the dispatched arms in
// `files_pull_grants_twopeer_test.go`; a hand-built context with no caller
// capability takes the peer's-own-act branch, which is stated at each
// assertion rather than left implicit.

import (
	"context"
	"testing"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"

	"entity-workbench-go/workbench/filesplane"
)

const byteHandlerPeerID = "TestPeer1234567890abcdefghijklmnopqrstuvwxyz01"

type byteRig struct {
	t  *testing.T
	cs store.ContentStore
	li store.LocationIndex
}

func newByteRig(t *testing.T) *byteRig {
	t.Helper()
	return &byteRig{t: t, cs: store.NewMemoryContentStore(), li: store.NewMemoryLocationIndex()}
}

// writeFile stores a blob + chunks and binds an `app/files/file` naming it at
// `files/{id}/{rel}`, returning the blob hash and its chunk hashes.
func (r *byteRig) writeFile(id, rel string, body []byte) (hash.Hash, []hash.Hash) {
	r.t.Helper()
	ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
	blobEnt, chunkEnts, err := content.BuildBlob(body, ranges, types.ChunkingFastCDC, types.DefaultChunkSize)
	if err != nil {
		r.t.Fatalf("BuildBlob: %v", err)
	}
	var chunks []hash.Hash
	for _, c := range chunkEnts {
		if _, err := r.cs.Put(c); err != nil {
			r.t.Fatalf("put chunk: %v", err)
		}
		chunks = append(chunks, c.ContentHash)
	}
	if _, err := r.cs.Put(blobEnt); err != nil {
		r.t.Fatalf("put blob: %v", err)
	}
	rec := filesplane.FileData{Content: blobEnt.ContentHash, Size: uint64(len(body))}
	ent, err := rec.ToEntity()
	if err != nil {
		r.t.Fatalf("FileData.ToEntity: %v", err)
	}
	fh, err := r.cs.Put(ent)
	if err != nil {
		r.t.Fatalf("put file record: %v", err)
	}
	path, err := filesplane.FilePath(id, rel)
	if err != nil {
		r.t.Fatalf("FilePath: %v", err)
	}
	if err := r.li.Set(path, fh); err != nil {
		r.t.Fatalf("li.Set: %v", err)
	}
	return blobEnt.ContentHash, chunks
}

// get drives the handler for one path and hash list.
func (r *byteRig) get(path string, hashes []hash.Hash) *handler.Response {
	r.t.Helper()
	params, err := types.ContentGetRequestData{Hashes: hashes}.ToEntity()
	if err != nil {
		r.t.Fatalf("params: %v", err)
	}
	resp, err := FilesGetRequest(context.Background(), &handler.Request{
		Path:      FilesHandlerPattern,
		Operation: FilesGetRequestOp,
		Params:    params,
		Context: &handler.HandlerContext{
			Store:          r.cs,
			LocationIndex:  r.li,
			HandlerPattern: FilesHandlerPattern,
			Origin:         handler.OriginPeer,
			LocalPeerID:    byteHandlerPeerID,
			Resource:       &types.ResourceTarget{Targets: []string{path}},
		},
	})
	if err != nil {
		r.t.Fatalf("FilesGetRequest: %v", err)
	}
	return resp
}

// absentHash is a hash this peer provably does not hold: a real entity's
// content hash, built and deliberately NOT stored. Hand-writing a hex digest
// would be the obvious alternative and it is worse — a string that is not a
// well-formed hash of this build's format is rejected before the admission
// branch under test is ever reached, so the test would pass for the wrong
// reason.
func absentHash(t *testing.T, marker string) hash.Hash {
	t.Helper()
	ent, err := filesplane.FileData{Content: hash.Hash{}, Size: uint64(len(marker))}.ToEntity()
	if err != nil {
		t.Fatalf("build an absent hash: %v", err)
	}
	return ent.ContentHash
}

func decodeGetResponse(t *testing.T, resp *handler.Response) types.ContentGetResponseData {
	t.Helper()
	var out types.ContentGetResponseData
	if err := ecf.Decode(resp.Result.Data, &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

// TestFilesGetRequest_ServesTheBlobAndItsChunks is the positive row: the blob
// a record names comes back, and §4.3's inline include means its chunks ride
// with it rather than costing the reader a second round trip per chunk.
func TestFilesGetRequest_ServesTheBlobAndItsChunks(t *testing.T) {
	rig := newByteRig(t)
	blob, chunks := rig.writeFile("folder-1", "notes.md", []byte("the bytes of a real file\n"))
	path, _ := filesplane.FilePath("folder-1", "notes.md")

	resp := rig.get(path, []hash.Hash{blob})
	if resp.Status != 200 {
		t.Fatalf("status %d (%s), want 200", resp.Status, errCode(t, resp))
	}
	body := decodeGetResponse(t, resp)
	if len(body.Found) != 1 || body.Found[0] != blob {
		t.Errorf("found = %v, want [%s]", body.Found, blob)
	}
	if len(body.Missing) != 0 {
		t.Errorf("missing = %v, want empty", body.Missing)
	}
	if _, ok := resp.Included[blob]; !ok {
		t.Error("the blob is not in included")
	}
	for _, c := range chunks {
		if _, ok := resp.Included[c]; !ok {
			t.Errorf("chunk %s did not ride with the blob — §4.3 inline include", c)
		}
	}
}

// TestFilesGetRequest_AChunkIsServedByName is the resume case: a reader that
// already holds the blob asks for one chunk, and gets it without the blob.
func TestFilesGetRequest_AChunkIsServedByName(t *testing.T) {
	rig := newByteRig(t)
	_, chunks := rig.writeFile("folder-1", "notes.md", []byte("the bytes of a real file\n"))
	path, _ := filesplane.FilePath("folder-1", "notes.md")
	if len(chunks) == 0 {
		t.Fatal("the fixture produced no chunks, so this test measures nothing")
	}

	body := decodeGetResponse(t, rig.get(path, []hash.Hash{chunks[0]}))
	if len(body.Found) != 1 || body.Found[0] != chunks[0] {
		t.Errorf("found = %v, want [%s]", body.Found, chunks[0])
	}
	if len(body.Missing) != 0 {
		t.Errorf("missing = %v, want empty", body.Missing)
	}
}

// TestFilesGetRequest_NoRecordAtThePathIs404 — A5-1 row 1, unchanged from
// browser-rust's prototype. It stays a 404 because step 2 already established
// the caller may read the path, so the answer discloses nothing.
func TestFilesGetRequest_NoRecordAtThePathIs404(t *testing.T) {
	rig := newByteRig(t)
	blob, _ := rig.writeFile("folder-1", "notes.md", []byte("a file that does exist\n"))
	empty, _ := filesplane.FilePath("folder-1", "nothing-here.md")

	resp := rig.get(empty, []hash.Hash{blob})
	if resp.Status != 404 {
		t.Fatalf("status %d, want 404", resp.Status)
	}
	if code := errCode(t, resp); code != "not_found" {
		t.Errorf("code = %q, want not_found", code)
	}
}

// TestFilesGetRequest_ANonFileRecordAtThePathIs404 is the type check. A
// folder record lives under `files/` too, and the failure mode is decoding the
// WRONG record successfully rather than failing.
//
// ⚠ **The guard it measures is `filesplane.FileDataFromEntity`'s first line,
// not anything in the handler** — established by mutation witness: deleting a
// duplicate check in `filesFileRecordAt` changed nothing here, because the
// decoder had already refused. The duplicate was removed on that evidence.
// The live witness for this test is removing the type check from
// `FileDataFromEntity`, one layer down.
func TestFilesGetRequest_ANonFileRecordAtThePathIs404(t *testing.T) {
	rig := newByteRig(t)
	blob, _ := rig.writeFile("folder-1", "notes.md", []byte("a real file\n"))

	folder := filesplane.FolderData{Label: "Notes"}
	fent, err := folder.ToEntity()
	if err != nil {
		t.Fatalf("FolderData.ToEntity: %v", err)
	}
	fh, err := rig.cs.Put(fent)
	if err != nil {
		t.Fatal(err)
	}
	decoy, _ := filesplane.FilePath("folder-1", "decoy")
	if err := rig.li.Set(decoy, fh); err != nil {
		t.Fatal(err)
	}

	resp := rig.get(decoy, []hash.Hash{blob})
	if resp.Status != 404 {
		t.Fatalf("status %d, want 404 — a %s is not a %s",
			resp.Status, filesplane.FolderType, filesplane.FileType)
	}
}

// TestFilesGetRequest_AHashFromAnotherFileIsMissingNotAnError is ⭐ **A5-1
// rows 2 and 3, and the row this whole file exists for.**
//
// Both inadmissible cases answer `missing`, as not held:
//
//   - a hash that is neither the record's blob nor one of its chunks, but
//     which THIS PEER HOLDS (it is another file's blob, in another folder);
//   - a hash nobody has ever held.
//
// ⛔ **The two must be INDISTINGUISHABLE in the answer.** If the held-but-
// inadmissible case answered `409` or `400` while the never-held case
// answered `missing`, the pair of responses would tell a caller which hashes
// this peer holds — which is exactly the oracle core `-L` L2 closes, and the
// reason arch overruled the prototype's sharper-looking refusals.
func TestFilesGetRequest_AHashFromAnotherFileIsMissingNotAnError(t *testing.T) {
	rig := newByteRig(t)
	rig.writeFile("folder-1", "notes.md", []byte("the file being read\n"))
	otherBlob, otherChunks := rig.writeFile("folder-2", "secret.md", []byte("another folder entirely\n"))
	path, _ := filesplane.FilePath("folder-1", "notes.md")

	neverHeld := absentHash(t, "never-held")

	resp := rig.get(path, []hash.Hash{otherBlob, neverHeld})
	if resp.Status != 200 {
		t.Fatalf("status %d (%s), want 200 — an inadmissible hash is not an ERROR, it is missing",
			resp.Status, errCode(t, resp))
	}
	body := decodeGetResponse(t, resp)
	if len(body.Found) != 0 {
		t.Errorf("found = %v, want empty", body.Found)
	}
	if len(body.Missing) != 2 {
		t.Fatalf("missing = %v, want both hashes", body.Missing)
	}
	// The discriminator: the held-but-inadmissible hash is reported exactly
	// as the never-held one, and neither leaks into `included`.
	if _, leaked := resp.Included[otherBlob]; leaked {
		t.Error("another folder's blob was served through this file's path")
	}
	for _, c := range otherChunks {
		if _, leaked := resp.Included[c]; leaked {
			t.Error("another folder's chunk was served through this file's path")
		}
	}
	if len(resp.Included) != 0 {
		t.Errorf("included carries %d entities, want none", len(resp.Included))
	}
}

// TestFilesGetRequest_AMismatchedRecordLeavesTheBlobMissing is A5-1 row 2 in
// its own shape: the record's `content` names a blob this peer does not hold,
// so there is nothing admissible at all — `missing`, not `409 hash_mismatch`.
func TestFilesGetRequest_AMismatchedRecordLeavesTheBlobMissing(t *testing.T) {
	rig := newByteRig(t)
	bogus := absentHash(t, "dangling")
	rec := filesplane.FileData{Content: bogus, Size: 7}
	ent, err := rec.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	fh, err := rig.cs.Put(ent)
	if err != nil {
		t.Fatal(err)
	}
	path, _ := filesplane.FilePath("folder-1", "dangling.md")
	if err := rig.li.Set(path, fh); err != nil {
		t.Fatal(err)
	}

	resp := rig.get(path, []hash.Hash{bogus})
	if resp.Status != 200 {
		t.Fatalf("status %d (%s), want 200", resp.Status, errCode(t, resp))
	}
	body := decodeGetResponse(t, resp)
	if len(body.Missing) != 1 || body.Missing[0] != bogus {
		t.Errorf("missing = %v, want [%s]", body.Missing, bogus)
	}
}

// TestFilesGetRequest_RejectsAPatternAndAnEmptyHashList covers the two
// request-shape refusals. A pattern is refused because a grant may be written
// over `files/{id}/*` while a REQUEST names one file — serving the pattern
// would turn one call into a directory read.
func TestFilesGetRequest_RejectsAPatternAndAnEmptyHashList(t *testing.T) {
	rig := newByteRig(t)
	blob, _ := rig.writeFile("folder-1", "notes.md", []byte("a file\n"))
	path, _ := filesplane.FilePath("folder-1", "notes.md")

	t.Run("a pattern target", func(t *testing.T) {
		resp := rig.get(filesplane.ContentPrefix("folder-1")+"*", []hash.Hash{blob})
		if resp.Status != 400 {
			t.Fatalf("status %d, want 400 on a pattern resource", resp.Status)
		}
	})
	t.Run("no hashes", func(t *testing.T) {
		resp := rig.get(path, nil)
		if resp.Status != 400 {
			t.Fatalf("status %d, want 400 when the hash list is empty", resp.Status)
		}
		if code := errCode(t, resp); code != "invalid_params" {
			t.Errorf("code = %q, want invalid_params", code)
		}
	})
}

// TestFilesGetRequest_RefusesAnotherOperation pins the operation surface: the
// handler serves `get-request` and nothing else, so a future operation is a
// deliberate addition rather than something that falls through to the blob
// road by accident.
func TestFilesGetRequest_RefusesAnotherOperation(t *testing.T) {
	rig := newByteRig(t)
	rig.writeFile("folder-1", "notes.md", []byte("a file\n"))
	params, err := types.ContentGetRequestData{Hashes: []hash.Hash{{}}}.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := FilesGetRequest(context.Background(), &handler.Request{
		Path:      FilesHandlerPattern,
		Operation: "write",
		Params:    params,
		Context:   &handler.HandlerContext{Store: rig.cs, LocationIndex: rig.li},
	})
	if err != nil {
		t.Fatalf("FilesGetRequest: %v", err)
	}
	if resp.Status != 404 {
		t.Fatalf("status %d, want 404 on an operation this handler does not serve", resp.Status)
	}
}

// TestFilesHandlerSpec_DeclaresTheOperationSurface pins the declaration.
//
// ⚠ **This test used to also assert an EMPTY internal scope, and that
// assertion was wrong.** §6.8 row 1 reads the handler's serve bound as a
// CEILING alongside the caller's grant, so an empty scope refuses every call.
// The ceiling itself is asserted in `shellboot`, where a booted peer actually
// has one — a hand-built context here has no serve bound, so this file
// structurally cannot measure it. Recorded rather than silently moved: the
// temptation is to assert the scope here too, and it would pass vacuously.
func TestFilesHandlerSpec_DeclaresTheOperationSurface(t *testing.T) {
	pattern, ops := FilesHandlerSpec()
	if pattern != "app/files" {
		t.Errorf("pattern = %q, want app/files — the name is arch's (BR-22c-2), not ours", pattern)
	}
	if len(ops) != 1 {
		t.Fatalf("ops = %v, want exactly get-request", ops)
	}
	op, ok := ops[FilesGetRequestOp]
	if !ok {
		t.Fatalf("ops does not declare %s", FilesGetRequestOp)
	}
	if op.InputType != types.TypeContentGetRequest || op.OutputType != types.TypeContentGetResponse {
		t.Errorf("op types = (%s, %s), want the CONTENT get-request/response pair",
			op.InputType, op.OutputType)
	}
}

// TestNoGrantHereTakesPutUnderFiles is ⛔ **the enforcement point A5-2
// requires, and the reason reading the bound record is sufficient today.**
//
// A5-2: a handler serves a blob only when it is admitted for the principal
// whose write placed the record, or by the handler's own record. Checking the
// bound record meets that **while no grant this host writes takes `put` under
// `files/`** — then every record there was placed by the person, who reads
// every blob they placed.
//
// ⚠ **The day that stops being true, this test is what says so**, and
// `FilesGetRequest` then has to admit by the placing principal. It asserts
// over the grant sets this repo actually writes, so it cannot pass by the
// rule having moved somewhere it does not look.
func TestNoGrantHereTakesPutUnderFiles(t *testing.T) {
	grants := [][]types.GrantEntry{
		SyncSenderGrants([]SharedScope{{LocalRoot: "shared", FolderID: "folder-1"}}),
		SyncReceiverGrants(),
	}
	for _, set := range grants {
		for _, g := range set {
			for _, op := range g.Operations.Include {
				if op != "put" && op != "*" {
					continue
				}
				for _, res := range g.Resources.Include {
					if len(res) >= len(filesplane.Prefix) && res[:len(filesplane.Prefix)] == filesplane.Prefix {
						t.Errorf("a grant written here takes %q on %q, which is under %q.\n"+
							"  => FILES A5-2: once a second principal can place records under files/, "+
							"reading the bound record no longer admits the blob for its writer. "+
							"FilesGetRequest must admit by the PLACING PRINCIPAL (the write's "+
							"MutationContext) or by this handler's own record before this grant ships.",
							op, res, filesplane.Prefix)
					}
				}
			}
		}
	}
}
