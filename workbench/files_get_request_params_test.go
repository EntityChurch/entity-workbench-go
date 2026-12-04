package workbench_test

import (
	"context"
	"sync"
	"testing"

	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_get_request_params_test.go — **`W-28b-1`: A5-1's params shape on the
// wire, which no gate in this repo had ever looked at.**
//
// # ⛔ What was wrong, and why every green run missed it
//
// We sent `types.ContentGetRequestData{Hashes}` — the kernel's type for
// `system/content:get` (`EXTENSION-CONTENT` §6.2) — as the params of
// `app/files:get-request`, which is §4.2's *handler* operation and takes
// **`{blob_hash, hashes}`**. A5-1 restates it in one line: *"`EXTENSION-CONTENT`
// §4.2: `{blob_hash, hashes}` → `system/content/content-response`"*.
//
// **Found by `entity-browser-rust` on 2026-11-28, in the first folder ever
// held between two independent implementations.** Their holder answered every
// ask of ours `400 invalid_params: expected app/files/get-request, got
// system/content/get-request`, so the records crossed both ways and the bytes
// crossed one way.
//
// ⭐ **Three reasons nothing here saw it, and the third is the general one:**
//
//  1. **Our own holder never reads the params' type**, and derives its
//     admission set from the bound record rather than from `blob_hash` — so
//     go↔go the field was unused and the tag was unchecked.
//  2. **Every gate we had asserted on the BYTES ARRIVING**, which they did.
//  3. ⛔ **The two halves of this road are the same code base, so a shape
//     both ends agree on is a shape neither end checks.** That is not fixable
//     by adding a third assertion to a convergence test; it needs an
//     assertion about *what we put on the wire*, which is what this file is.
//     Compare `B-14`'s derive-to-meet measurement: the comparand both seats
//     compute, checked against the other seat's value rather than our own.
//
// ⚠ **A5-1 step 2 — the holder's half of the same amendment — is gated
// in-package instead**, where the handler can be driven directly:
// `files_byte_handler_test.go`'s
// `TestFilesGetRequest_ADeclaredBlobHashThatIsNotTheRecordsIsAnsweredAsNotHeld`.
// This file is about what we PUT ON THE WIRE, which is the half a shared code
// base cannot check by converging.
//
// Tier 3 (real-session): two live peers, a real connection, the holder's
// `app/files` handler wrapped to record what actually arrived.

// paramSpy is the real holder with a recorder in front of it. It changes no
// behaviour — it answers by delegating — so the bytes still arrive and the
// assertions below are about the envelope, not about a substitute host.
type paramSpy struct {
	*workbench.FilesHandler
	mu    sync.Mutex
	types []string
	blobs []hash.Hash
}

func (p *paramSpy) Handle(ctx context.Context, req *handler.Request) (*handler.Response, error) {
	if req != nil && len(req.Params.Data) > 0 {
		got, _, err := filesplane.GetRequestDataFromParams(req.Params.Data)
		p.mu.Lock()
		p.types = append(p.types, req.Params.Type)
		if err == nil {
			p.blobs = append(p.blobs, got.BlobHash)
		} else {
			p.blobs = append(p.blobs, hash.Hash{})
		}
		p.mu.Unlock()
	}
	return p.FilesHandler.Handle(ctx, req)
}

func (p *paramSpy) seen() ([]string, []hash.Hash) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.types...), append([]hash.Hash(nil), p.blobs...)
}

// ⭐ **Every `get-request` we send carries A5-1's `blob_hash`, and the blob it
// names is the record's `content`.**
func TestFolderGetRequest_CarriesTheRecordsBlobHash(t *testing.T) {
	spy := &paramSpy{FilesHandler: workbench.NewFilesHandler()}
	alice, bob, ctx, connect := pullRoadPeersWithHolder(t, spy)

	folderID, write := seedFolder(t, ctx, alice, "Trip", "notes/a.md",
		[]byte("bytes that need a second leg to arrive\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}),
		"alice is a holder to bob"); err != nil {
		t.Fatalf("alice's policy for bob: %v", err)
	}
	connect()

	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("bob PullFilesFolder: %v", err)
	}
	got, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("bob FetchFolderBytes: %v", err)
	}
	if got.Fetched == 0 {
		t.Fatalf("no file's bytes were fetched, so nothing asked anything: %+v", got)
	}

	tags, blobs := spy.seen()
	if len(tags) == 0 {
		t.Fatal("the holder saw no get-request params at all")
	}

	// The record's own `content` — read back from the file record rather
	// than from the write result, because the record is what A5-1 compares
	// `blob_hash` against.
	path, err := filesplane.FilePath(folderID, "notes/a.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	ent, ok := alice.Store().Get(path)
	if !ok {
		t.Fatalf("alice binds nothing at %s", path)
	}
	rec, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("decode alice's record: %v", err)
	}
	_ = write

	for i, blob := range blobs {
		if blob.IsZero() {
			t.Errorf("get-request #%d carried NO blob_hash — A5-1's params are "+
				"{blob_hash, hashes} and a conformant holder is entitled to refuse "+
				"params that are not (this is W-28b-1's shape)", i+1)
			continue
		}
		if blob != rec.Content {
			t.Errorf("get-request #%d named blob %s; the record at %s binds %s, and A5-1 "+
				"step 2 makes a mismatch inadmissible", i+1, blob, path, rec.Content)
		}
	}
	for i, tag := range tags {
		if tag != filesplane.GetRequestType {
			t.Errorf("get-request #%d's params type is %q, want %q — §4.2 names only the "+
				"OUTPUT as reused from system/content, and a counterpart that checks the "+
				"tag refuses anything else", i+1, tag, filesplane.GetRequestType)
		}
	}
	t.Logf("%d get-request(s), params type %q, blob %s", len(tags), tags[0], rec.Content)
}
