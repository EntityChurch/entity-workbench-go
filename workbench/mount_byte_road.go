package workbench

import (
	"context"
	"fmt"

	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"github.com/fxamacker/cbor/v2"
)

// # A mounted file's bytes are read through the folder, and only through it
//
// `DOMAIN-LOCAL-FILES` v1.6 DRAFT 4 §3.2 is a security ruling, and this
// file is its client half. The sentence is *the folder grant is the byte
// grant*: the authority to read a mounted file's bytes IS the authority to
// read its path, because the `local/files` handler is the only component
// holding both the bytes and the path → grant relation.
//
// So §3.2 item 4: **no mounted file's chunks are bound under a
// `system/content` namespace**, except by publication (§3.4). Under the
// namespace-scoped topology — which `EXTENSION-CONTENT` §6.4.1 makes a MUST
// for any multi-party deployment — `system/content:get` therefore NEVER
// serves a mounted file, and `local/files:get-request` is the only route.
// **That is the intended state and not a gap**, which is the part this repo
// had wrong: the earlier reading was that mounted bytes had lost their road,
// and the fix attempted on 2026-11-20 (ingesting a mount's bytes into
// `system/content`) was reverted — correctly, because §3.2 item 4 forbids
// exactly it, and a per-mount content namespace gives one fact two
// authorities.
//
// # What was measured before this existed
//
// Every cross-peer folder delivery in the tree failed at the byte leg with
//
//	404 not_found: blob ecf-sha256:… not delivered
//
// from `content.EnsureClosure(…, "system/content")` aimed at the sending
// peer. The blob is on the sender's disk and in the sender's store, and the
// refusal is correct: nothing is bound at `system/content/{hex(H)}`, so by
// hash it is not held. `shellboot`'s sync suites, `shellcmd`'s Stage 3/4
// chain and the backfill all read as *the bytes never arrived*.
//
// ⭐ **The road was built at core-go `f1b94788` on 2026-11-07 and nothing
// here called it for two weeks.** Its own commit message cites this repo's
// `ROUTING-2026-11-06-c`, which is what asked for it. Arch named the gap in
// `ROUTING-2026-11-21-s-entity-workbench-go-…` §1 (ask `A-20a-1`, answered)
// — and the fair reason it was missed is that the landed v1.5 still says
// *"the remote peer does not need grants on the `local/files` handler for
// sync"*, a sentence §3.2 item 5 withdraws at the fold.
//
// # The road is two hops, and the first one is not optional
//
//  1. **`local/files:read` on the file's path at the sending peer.** This is
//     where the blob ENTITY comes from: `read` answers with the file entity
//     and, per `EXTENSION-CONTENT` §4.3, always carries the blob in
//     `Included` — plus every chunk inline when the file is ≤ 64 KiB
//     (`types.MinChunkSize`), which is most text files and every fixture in
//     this tree, so hop 2 is usually skipped entirely.
//  2. **`local/files:get-request {blob_hash, hashes}` on the same path**,
//     for whatever chunks hop 1 did not deliver. The response is
//     `system/content/content-response` — `{found, missing}` with the chunks
//     in `Included`, the same shape `system/content:get` answers in, with
//     the same frame budget, so it drains in a loop exactly as a closure
//     fetch does.
//
// ⚠ **Hop 1 cannot be replaced by a cheaper probe.** `get-request` admits
// only chunks that are IN the named blob (§3.5), so a caller must hold the
// blob's chunk list before it may ask for anything — and `system/tree:get`
// with `mode: "entity"` answers the FILE entity, which names the blob hash
// without listing its chunks. The blob is reachable by hash nowhere, by
// construction. **Asking the folder is the design, not a round trip we
// failed to optimize away.**
//
// # What this trusts, which is nothing
//
// A served chunk is stored only when it is BOTH one of the hashes the blob
// commits to AND recomputes to the hash we asked for (`recomputeServedHash`,
// `peer_source.go`). Entities in `Included` that we did not ask for are
// dropped, not stored: the lookup is keyed on OUR wanted hash rather than
// iterated over the sender's map, so a sender that files a chunk under the
// wrong name simply fails to deliver it. Yesterday's sentence — *a hash the
// caller names is authority to nothing* — read from the other end.
//
// # The grant this needs, and it is not `read` alone
//
// §3.2 item 5: a peer that syncs a folder holds `local/files` `get-request`
// on the same prefix as its `system/tree` grant. `SyncSenderGrants`
// (`access_policy.go`) grants both operations for that reason, and the
// negative arms there measure each one.
const (
	// mountByteRoadMaxRounds bounds the get-request drain. Each round must
	// place at least one chunk or the loop stops with what it has and says
	// so, so this is a backstop against a counterpart that answers 200 with
	// an empty `Included` forever — the 2026-11-21 shape, where a refusal
	// dressed as success converges to nothing. It is not a retry budget:
	// a round that makes progress does not consume it.
	mountByteRoadMaxRounds = 512
)

// fetchMountedBlob brings the closure of blobHash across from the peer that
// holds the file, through that peer's local/files handler at sourceTreePath.
//
// sourceTreePath is the path the file has on the SENDER (`local/files/…`,
// unqualified — the peer travels in the dispatch URI, which is the
// convention `AppPeer.resolveDispatchTarget` establishes for every
// cross-peer resource). Getting this wrong is the two-root-names trap
// `blob_resolve.go`'s delete branch documents: the receiving mount is named
// after the directory the operator picked, so the sender's path and ours
// differ in every asymmetric deployment and coincide in every test that
// uses one name on both peers.
//
// Errors carry a *content.StatusError wherever a status is meaningful, so
// the caller's existing mapping (503 blob_pending_sync is retry-eligible)
// keeps working unchanged.
func fetchMountedBlob(
	ctx context.Context,
	hctx *handler.HandlerContext,
	sourcePeerID string,
	sourceTreePath string,
	blobHash hash.Hash,
) ([]entity.Entity, error) {
	if blobHash.IsZero() {
		return nil, nil
	}
	if hctx == nil || hctx.Store == nil {
		return nil, &content.StatusError{
			Status: 500, Code: "internal_error",
			Message: "no content store on the handler context",
		}
	}

	// Already complete locally: the dedup case, and the backfill case where
	// a second pass re-walks a folder whose bytes arrived on the first.
	// Checked before any dispatch — the whole closure may be here already.
	if blob, ok := localBlobClosure(hctx.Store, blobHash); ok {
		return suppliedSet(hctx.Store, blobHash, blob), nil
	}

	disp := content.AtPeer(hctx, crypto.PeerID(sourcePeerID))

	blob, err := readMountedBlob(ctx, disp, hctx.Store, sourceTreePath, blobHash)
	if err != nil {
		return nil, err
	}
	if err := drainMountedChunks(ctx, disp, hctx.Store, sourceTreePath, blobHash, blob); err != nil {
		return nil, err
	}
	return suppliedSet(hctx.Store, blobHash, blob), nil
}

// LocalBlobSupply is the set a content-mode write must CARRY for a blob
// this peer already holds: the blob entity and every chunk it commits to.
// Reports false when the closure is incomplete locally, in which case
// there is nothing to supply and the write would be refused anyway.
//
// Exported because the same requirement lands outside this package: the
// operator-driven `conflicts resolve --keep-both`
// (`shellcmd/conflict_op.go::writeSibling`) writes a blob it holds and
// must supply it too. One helper, because the next site to need it will be
// found by grepping for this name rather than by a 404 nobody expected.
func LocalBlobSupply(cs store.ContentStore, blobHash hash.Hash) ([]entity.Entity, bool) {
	if cs == nil || blobHash.IsZero() {
		return nil, false
	}
	blob, ok := localBlobClosure(cs, blobHash)
	if !ok {
		return nil, false
	}
	return suppliedSet(cs, blobHash, blob), true
}

// suppliedSet is the blob and every chunk it commits to, read back out of
// the store this fetch just filled.
//
// ⭐ **It exists because holding a hash admits it for nobody, including
// ourselves.** `A-67` §15.5 / core `-L` Amendment 5 item 3 (landed at
// core-go on 2026-11-22, the same day this road did) admits the hash a
// content-mode `local/files:write` names only if it is **(a)** bound at
// `{namespace}/{hex(H)}` with the principal's `get` passing on that leaf,
// or **(b)** supplied in the request's `included`, keyed by the hash the
// peer recomputes. *That this peer HOLDS a hash admits it for no one* —
// their words — and each chunk is admitted the same way, because a hash
// inside an entity admits nothing by riding there (item 4).
//
// ⛔ **(a) is not available to us and must not be made available.** Binding
// a mounted file's chunks under a content namespace is what
// `DOMAIN-LOCAL-FILES` §3.2 item 4 forbids and what this repo tried and
// reverted on 2026-11-20. So the receiving write SUPPLIES what it fetched,
// which is also the honest shape: these are bytes we obtained through the
// sender's folder under a grant, and we are handing them to our own disk.
//
// ⚠ **The old road satisfied (a) by accident.** `content.EnsureClosure`
// ingested what it fetched, and an ingest writes the §6.4.2 binding — so
// every mounted file a peer received used to become hash-addressable on the
// receiver, servable to anyone that peer granted `system/content:get`. The
// admission rule landing and this road landing on the same day is a
// coincidence; the fact that the fix closes that exposure is not.
func suppliedSet(cs store.ContentStore, blobHash hash.Hash, blob types.ContentBlobData) []entity.Entity {
	out := make([]entity.Entity, 0, len(blob.Chunks)+1)
	if ent, ok := cs.Get(blobHash); ok {
		out = append(out, ent)
	}
	seen := make(map[hash.Hash]bool, len(blob.Chunks))
	for _, c := range blob.Chunks {
		if seen[c] {
			continue
		}
		seen[c] = true
		if ent, ok := cs.Get(c); ok {
			out = append(out, ent)
		}
	}
	return out
}

// localBlobClosure reports whether the blob AND every chunk it commits to
// are already in the local store. A blob present without its chunks is not
// a closure: it is the half-fetched state a frame-budgeted drain leaves
// behind, and treating it as complete is how a truncated file gets written.
//
// ⚠ **The chunk check is `Has` and NOT `Get`, and that is `APP-CONVENTION-FILES`
// A10-1's SHOULD:** *what a run lacks is decided from the store's presence of
// each hash, never by reading bytes it holds*, so a run's cost scales with
// what is missing rather than with the folder.
//
// ⛔ **It was `Get` until 2026-11-26, which means every sweep read every held
// byte of every kept file.** `entity-browser-rust` routed exactly this defect
// against their own loop (their `-26-a` ③, *"`hold_into` reads a held file's
// manifest and its chunks locally before it decides, so a run costs the whole
// folder"*) and we had written *not ours* into our tracker on the strength of
// this function's own comment — which said *presence* and called `Get`. ⇒ **A
// counterpart's review of their code is a question about ours**, and the
// difference between the two methods is invisible on a memory store and is the
// whole cost on a disk-backed one.
//
// The blob entity itself is still read, necessarily: its chunk list is what
// there is to check. That is one small entity per file, not the file.
func localBlobClosure(cs store.ContentStore, blobHash hash.Hash) (types.ContentBlobData, bool) {
	ent, ok := cs.Get(blobHash)
	if !ok {
		return types.ContentBlobData{}, false
	}
	blob, err := decodeBlobEntity(ent)
	if err != nil {
		return types.ContentBlobData{}, false
	}
	for _, c := range blob.Chunks {
		if !cs.Has(c) {
			return blob, false
		}
	}
	return blob, true
}

// noParams is the request body for an operation that takes none.
//
// ⚠ **`entity.Entity{}` is NOT that body over the wire**, and the
// difference is invisible in-process: a local dispatch passes the zero
// entity through untouched, while the wire refuses it at §4.11
// pre-admission with *"params is not an entity: invalid entity: type is
// empty"* before any handler sees it. `local/files:read` declares no
// `InputType` and ignores whatever arrives, so the body only has to be a
// well-formed entity — an empty `primitive/any` map is the smallest one
// there is.
//
// This cost a round of measurement: the dispatch was authorized, the
// handler was reachable, and the refusal named the envelope rather than
// anything about files.
func noParams() (entity.Entity, error) {
	// 0xa0 is canonical CBOR for the empty map. NewEntity refuses empty
	// data, so there is no shorter honest body.
	return entity.NewEntity("primitive/any", cbor.RawMessage{0xa0})
}

// decodeBlobEntity decodes a `system/content/blob`, checking the type
// first. `core/types` ships `ToEntity` and no `FromEntity` for this one, so
// the type check is ours to make and is not optional: `ecf.Decode` into a
// struct of two optional-looking fields succeeds against a surprising range
// of other entities, and a blob decoded from something else yields an empty
// chunk list — which `localBlobClosure` would then read as a complete
// closure. *A failure is never an absence.*
func decodeBlobEntity(ent entity.Entity) (types.ContentBlobData, error) {
	if ent.Type != types.TypeContentBlob {
		return types.ContentBlobData{}, fmt.Errorf(
			"entity is %q, not %s", ent.Type, types.TypeContentBlob)
	}
	var blob types.ContentBlobData
	if err := ecf.Decode(ent.Data, &blob); err != nil {
		return types.ContentBlobData{}, err
	}
	return blob, nil
}

// readMountedBlob is hop 1: `local/files:read` at the sender, for the blob
// entity and whatever chunks come inline with it.
func readMountedBlob(
	ctx context.Context,
	disp handler.Dispatcher,
	cs store.ContentStore,
	sourceTreePath string,
	blobHash hash.Hash,
) (types.ContentBlobData, error) {
	params, err := noParams()
	if err != nil {
		return types.ContentBlobData{}, &content.StatusError{
			Status: 500, Code: "internal_error", Message: err.Error(),
		}
	}
	resp, err := disp.Execute(ctx, handler.ExecuteRequest{
		URI:       "local/files",
		Operation: "read",
		Resource:  &types.ResourceTarget{Targets: []string{sourceTreePath}},
		Params:    params,
	})
	if err != nil {
		return types.ContentBlobData{}, &content.StatusError{
			Status: 503, Code: "blob_pending_sync",
			Message: fmt.Sprintf("local/files:read %s: %v", sourceTreePath, err),
		}
	}
	if resp.Status >= 400 {
		return types.ContentBlobData{}, refusal(resp, "local/files:read "+sourceTreePath)
	}

	// The blob is in Included under its own hash (CONTENT §4.3: `read`
	// always includes the blob). Looked up by the hash the delivery named,
	// so a sender answering with a DIFFERENT blob than the file entity we
	// were notified about does not get to substitute it.
	blobEnt, ok := resp.Included[blobHash]
	if !ok {
		// The sender's path holds another version now — it was edited
		// between the notification and this read. Retry-eligible, and the
		// next notification carries the newer hash.
		return types.ContentBlobData{}, &content.StatusError{
			Status: 503, Code: "blob_pending_sync",
			Message: fmt.Sprintf("local/files:read %s answered without blob %s — "+
				"the path holds another version now", sourceTreePath, blobHash),
		}
	}
	if err := storeVerified(cs, blobEnt, blobHash); err != nil {
		return types.ContentBlobData{}, &content.StatusError{
			Status: 502, Code: "served_entity_rejected",
			Message: fmt.Sprintf("blob %s from %s: %v", blobHash, sourceTreePath, err),
		}
	}
	blob, err := decodeBlobEntity(blobEnt)
	if err != nil {
		return types.ContentBlobData{}, &content.StatusError{
			Status: 502, Code: "served_entity_rejected",
			Message: fmt.Sprintf("decode blob %s: %v", blobHash, err),
		}
	}

	// Chunks that came inline (≤ 64 KiB files). Verified against the blob's
	// own list, so an extra entity in the map is ignored rather than stored.
	if _, err := harvestChunks(cs, resp.Included, blob.Chunks); err != nil {
		return types.ContentBlobData{}, err
	}
	return blob, nil
}

// drainMountedChunks is hop 2: `local/files:get-request` until the closure
// is complete, one round per frame budget.
func drainMountedChunks(
	ctx context.Context,
	disp handler.Dispatcher,
	cs store.ContentStore,
	sourceTreePath string,
	blobHash hash.Hash,
	blob types.ContentBlobData,
) error {
	for round := 0; ; round++ {
		want := missingChunks(cs, blob.Chunks)
		if len(want) == 0 {
			return nil
		}
		if round >= mountByteRoadMaxRounds {
			return &content.StatusError{
				Status: 503, Code: "blob_pending_sync",
				Message: fmt.Sprintf("get-request %s: %d chunk(s) of %s still missing after %d rounds",
					sourceTreePath, len(want), blobHash, round),
			}
		}

		params, err := localfiles.GetRequestData{BlobHash: blobHash, Hashes: want}.ToEntity()
		if err != nil {
			return &content.StatusError{
				Status: 500, Code: "internal_error",
				Message: "build get-request: " + err.Error(),
			}
		}
		resp, err := disp.Execute(ctx, handler.ExecuteRequest{
			URI:       "local/files",
			Operation: "get-request",
			Resource:  &types.ResourceTarget{Targets: []string{sourceTreePath}},
			Params:    params,
		})
		if err != nil {
			return &content.StatusError{
				Status: 503, Code: "blob_pending_sync",
				Message: fmt.Sprintf("local/files:get-request %s: %v", sourceTreePath, err),
			}
		}
		if resp.Status >= 400 {
			return refusal(resp, "local/files:get-request "+sourceTreePath)
		}

		placed, err := harvestChunks(cs, resp.Included, want)
		if err != nil {
			return err
		}
		if placed == 0 {
			// A 200 that moved nothing. Reported as what it is rather than
			// retried forever: `found`/`missing` says what the sender
			// believes it did, and the two disagreeing is the interesting
			// part of the message.
			found, missing := 0, 0
			if r, derr := types.ContentGetResponseDataFromEntity(resp.Result); derr == nil {
				found, missing = len(r.Found), len(r.Missing)
			}
			return &content.StatusError{
				Status: 502, Code: "served_nothing",
				Message: fmt.Sprintf("local/files:get-request %s answered 200 with no usable chunk "+
					"(asked %d, found %d, missing %d) for blob %s",
					sourceTreePath, len(want), found, missing, blobHash),
			}
		}
	}
}

// missingChunks is the blob's chunk list less what the store already holds,
// in the blob's own order — which is request order, and the order the
// sender's frame budget fills in (CONTENT §4.2).
func missingChunks(cs store.ContentStore, chunks []hash.Hash) []hash.Hash {
	var want []hash.Hash
	seen := make(map[hash.Hash]bool, len(chunks))
	for _, c := range chunks {
		if seen[c] {
			// A blob may name one chunk twice; asking twice is pointless.
			continue
		}
		seen[c] = true
		// `Has`, not `Get`: A10-1's presence SHOULD. See localBlobClosure for
		// the measurement this cost us.
		if !cs.Has(c) {
			want = append(want, c)
		}
	}
	return want
}

// harvestChunks stores the served chunks that the blob commits to, and
// returns how many it placed.
//
// It iterates over what WE asked for and looks each hash up in the served
// map — never the other way round. A sender cannot volunteer an entity into
// this store by putting it in `Included`, and `storeVerified` means it
// cannot file one under a name that is not its bytes either.
func harvestChunks(
	cs store.ContentStore,
	included map[hash.Hash]entity.Entity,
	want []hash.Hash,
) (int, error) {
	placed := 0
	for _, h := range want {
		ent, ok := included[h]
		if !ok {
			continue
		}
		if err := storeVerified(cs, ent, h); err != nil {
			return placed, &content.StatusError{
				Status: 502, Code: "served_entity_rejected",
				Message: fmt.Sprintf("chunk %s: %v", h, err),
			}
		}
		placed++
	}
	return placed, nil
}

// storeVerified puts an entity only if its bytes are the hash we wanted.
//
// Two checks, and they are not the same one twice: `recomputeServedHash`
// rejects an entity whose SELF-CLAIMED hash disagrees with its bytes, and
// the comparison against `want` rejects one that is honestly named and not
// what we asked for. The store's own Put re-derives the key a third time,
// which is what makes the store safe; this is what makes the FETCH honest,
// so a wrong answer is reported at the hop that gave it.
func storeVerified(cs store.ContentStore, ent entity.Entity, want hash.Hash) error {
	computed, err := recomputeServedHash(ent)
	if err != nil {
		return err
	}
	if computed != want {
		return fmt.Errorf("served entity is %s, asked for %s", computed, want)
	}
	stored, err := cs.Put(ent)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if stored != want {
		return fmt.Errorf("stored as %s, asked for %s", stored, want)
	}
	return nil
}

// refusal turns a 4xx/5xx dispatch answer into an error that carries the
// REFUSAL and not just the status.
//
// AP130: a test — or a log line — that prints a bare status costs a day.
// Both of the cheapest fixes on 2026-11-21 came from rendering an error
// entity that had been in hand for a day. The entity is right here.
func refusal(resp handler.ExecuteResponse, what string) error {
	code, message := "", ""
	if resp.Result.Type == types.TypeError {
		if ed, err := types.ErrorDataFromEntity(resp.Result); err == nil {
			code, message = ed.Code, ed.Message
		}
	}
	if code == "" {
		code = "dispatch_refused"
	}
	if message == "" {
		message = "no error entity in the response"
	}
	return &content.StatusError{
		Status:  resp.Status,
		Code:    code,
		Message: what + ": " + message,
	}
}
