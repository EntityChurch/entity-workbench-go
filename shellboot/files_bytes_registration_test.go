package shellboot

// `app/files` is REGISTERED and DISPATCHABLE on a peer this product boots.
//
// ⛔ **WHY THIS TEST EXISTS, AND IT IS NOT A FORMALITY.** This repo has twice
// shipped a handler that was built, unit-tested and reachable from nothing:
//
//   - `workbench.BlobResolveHandler` had twelve test files behind it and no
//     registration outside them, so the entire cross-peer file pipeline
//     existed and no user could reach it;
//   - `ext/capability` was never wired in the SDK, so `revoke` answered
//     `404 no handler for path` on every peer this repo has ever built. It
//     stayed invisible for three sessions because the connect-time grant
//     filter DROPS a policy entry naming an unregistered handler — so no
//     grant referenced it and nothing ever failed.
//
// ⇒ **A unit test of a handler body proves the body. Only a dispatch proves
// the registration.** `workbench/files_byte_handler_test.go` calls
// `FilesGetRequest` directly and would pass just as well with the handler
// wired nowhere. This one boots the product's own bootstrap and dispatches.
//
// Tier: integration (TESTING-STRATEGY) — real peer, real dispatch, real
// capability check, no network.

import (
	"context"
	"testing"

	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// TestAppFilesHandlerIsDispatchable is the registration gate: bind a real
// file on a booted peer, dispatch `app/files` `get-request` for its blob, and
// require the BYTES BACK.
//
// ⛔ **SUCCESS IS THE SIGNAL, AND THE FIRST CUT OF THIS TEST GOT THAT WRONG.**
// It dispatched against an absent path and asserted the error code was
// `not_found`, reasoning that a registered handler answers its own
// `404 not_found` while an unregistered pattern answers the dispatcher's
// `no handler for path`. **Both carry the code `not_found`** — measured, by
// removing the registration and watching the test still pass:
//
//	code="not_found" err=sdk error 404 (not_found): no handler for path: app/files
//
// So the code discriminates nothing, and only the human-readable message did
// — which is not a contract. A gate whose mutation witness does not fire is
// not a gate, and this one's own comment had warned about this exact failure
// before falling into it.
//
// ⇒ The fixture binds a file, so the three ways this can break are three
// different answers: unregistered → a dispatch error; serve bound too narrow
// or empty → `403 capability_denied`; registered and bounded → `200` with the
// blob in `included`. **Only the last one passes.**
func TestAppFilesHandlerIsDispatchable(t *testing.T) {
	ctx := context.Background()
	ap, _, err := Bootstrap(ctx, Config{})
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	defer ap.Close()

	body := []byte("the bytes a folder read has to come back with\n")
	blob := bindAFolderFile(t, ap, "folder-reg", "notes.md", body)
	path, perr := filesplane.FilePath("folder-reg", "notes.md")
	if perr != nil {
		t.Fatalf("FilePath: %v", perr)
	}

	// ✏️ **A12-1 (2026-11-28): the params are `app/files/get-request` with the
	// record's `blob_hash`, and this test used to send
	// `types.ContentGetRequestData{Hashes}`** — the kernel's system type, with
	// no `blob_hash`. The handler was tolerant of both while §4.2's input type
	// was unspecified; it now refuses anything else with `400 invalid_params`,
	// so the old shape made this gate fail **at the handler it was proving the
	// existence of** — a registration probe reporting a params rule.
	// ⚠ Worth keeping in mind for any other probe: *reaching* a handler and
	// *satisfying* it are different claims, and a dispatchability gate that
	// asserts 200 is making the second one.
	params, pperr := filesplane.GetRequestData{BlobHash: blob, Hashes: []hash.Hash{blob}}.ToEntity()
	if pperr != nil {
		t.Fatalf("build params: %v", pperr)
	}

	resp, derr := ap.Executor().ExecuteOnResource(
		workbench.FilesHandlerPattern,
		workbench.FilesGetRequestOp,
		params,
		&types.ResourceTarget{Targets: []string{path}},
	)
	if derr != nil {
		t.Fatalf("dispatch of %s:%s failed: %v\n"+
			"  => `no handler for path` means the pattern is NOT REGISTERED "+
			"(shellboot/bootstrap.go wires it into peerCfg.Handlers; FILES A5-1 / BR-22c-2 "+
			"require every host keeping the files/ domain to register it). "+
			"`capability_denied` means the manifest's serve bound does not cover the path — "+
			"an empty InternalScope refuses every call, because §6.8 row 1 reads it as a "+
			"ceiling alongside the caller's own grant.",
			workbench.FilesHandlerPattern, workbench.FilesGetRequestOp, derr)
	}
	if resp.Status != 200 {
		t.Fatalf("status %d, want 200", resp.Status)
	}
	if _, ok := resp.Included[blob]; !ok {
		t.Errorf("the blob is not in the response's included map, so the road answered "+
			"without the bytes (included carries %d entities)", len(resp.Included))
	}
}

// bindAFolderFile puts a blob and an `app/files/file` naming it, and binds the
// record at `files/{id}/{rel}`.
//
// ⚠ **It writes through the peer's raw store and index on purpose.** The
// product's own write road (`workbench.WriteFilesFile`) still ingests into the
// folder content namespace that A5-1 retires, and that road is the NEXT
// increment — a registration gate that depended on it would go red for the
// migration's reasons rather than for its own.
func bindAFolderFile(t *testing.T, ap *entitysdk.AppPeer, id, rel string, body []byte) hash.Hash {
	t.Helper()
	cs := ap.RawContentStore()
	ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
	blobEnt, chunkEnts, err := content.BuildBlob(body, ranges, types.ChunkingFastCDC, types.DefaultChunkSize)
	if err != nil {
		t.Fatalf("BuildBlob: %v", err)
	}
	for _, c := range chunkEnts {
		if _, err := cs.Put(c); err != nil {
			t.Fatalf("put chunk: %v", err)
		}
	}
	if _, err := cs.Put(blobEnt); err != nil {
		t.Fatalf("put blob: %v", err)
	}
	rec, err := filesplane.FileData{Content: blobEnt.ContentHash, Size: uint64(len(body))}.ToEntity()
	if err != nil {
		t.Fatalf("FileData.ToEntity: %v", err)
	}
	fh, err := cs.Put(rec)
	if err != nil {
		t.Fatalf("put record: %v", err)
	}
	path, err := filesplane.FilePath(id, rel)
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	if err := ap.RawLocationIndex().Set(path, fh); err != nil {
		t.Fatalf("bind record: %v", err)
	}
	return blobEnt.ContentHash
}

// TestAppFilesHandlerServeBoundIsNarrowAndIsNotEmpty pins the manifest's one
// grant, which is the handler's SERVE BOUND.
//
// ⛔ **Both failure directions are real and they point opposite ways**, which
// is why this is one test with two halves rather than a shape assertion:
//
//   - **Empty** — the first cut, on the reasoning that a handler serving only
//     what the caller may read needs no authority. §6.8 row 1 is a
//     conjunction over the caller's grant AND the serve bound, so an empty
//     ceiling refuses every call: `403 capability_denied` from a handler that
//     is registered, dispatched and unable to serve anybody.
//   - **Wide** — `*` resources, or `put` in the operations, or a frame other
//     than `system/tree`. The ceiling would then stop bounding the road it
//     exists to bound, and the widening is invisible at every surface.
func TestAppFilesHandlerServeBoundIsNarrowAndIsNotEmpty(t *testing.T) {
	m := workbench.NewFilesHandler().Manifest()
	if m.Pattern != "app/files" {
		t.Errorf("pattern = %q, want app/files — the name is arch's (BR-22c-2)", m.Pattern)
	}
	if len(m.InternalScope) != 1 {
		t.Fatalf("internal scope has %d entries, want exactly 1 (the serve bound).\n"+
			"  => empty refuses every call (§6.8 row 1 reads it as a ceiling); more than one "+
			"entry means someone widened the road without saying which half they needed.",
			len(m.InternalScope))
	}
	g := m.InternalScope[0]
	if len(g.Handlers.Include) != 1 || g.Handlers.Include[0] != "system/tree" {
		t.Errorf("handlers = %v, want [system/tree] — the frame the path's read is checked in",
			g.Handlers.Include)
	}
	if len(g.Operations.Include) != 1 || g.Operations.Include[0] != "get" {
		t.Errorf("operations = %v, want [get] only — this handler writes nothing",
			g.Operations.Include)
	}
	for _, res := range g.Resources.Include {
		if res == "*" || res == "/*/*" {
			t.Errorf("resources include %q, which is a ceiling over the whole tree rather "+
				"than over files/", res)
		}
	}
}
