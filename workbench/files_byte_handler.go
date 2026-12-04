package workbench

// `app/files` — the handler a folder's bytes are read through.
//
// ⭐ **WHY THIS EXISTS, AND WHAT IT REPLACES.** A folder's file bytes used to
// be reachable only by naming a content NAMESPACE: `WriteFilesFile` ingested
// into `filesplane.ContentNamespace(id)` and a reader needed
// `system/content:get` on it. Arch ruled that road withdrawn — FILES
// Amendment 5 `A5-1` (`BR-22c-1`), which both application seats reached
// independently and which this repo endorsed in its `-23-a` §5 before the
// ruling landed:
//
//	a folder's bytes are read THROUGH THE FOLDER — a capability for the
//	handler's path reaches the content it manages, via `get-request` on the
//	FILE'S OWN PATH, under the read grant on that path.
//
// So a folder-reading share grants `system/tree` `get`+`list` on
// `files/{id}/*` **and** `app/files` `get-request` on `files/{id}/*`, and
// **no `system/content` entry at all**. The reason the namespace existed
// survives its retirement and is worth keeping: *a namespace that cannot be
// granted separately is not a boundary* — and the folder's own grant is a
// better boundary than a namespace nobody grants separately.
//
// ⚠ **The handler name is `app/files` and it is not ours to choose.**
// `BR-22c-2`: it sits beside its record types the way `system/tree` sits
// beside `system/tree/*`, it names no host and no app, and **any host that
// keeps the `files/` domain registers it**. `entity-browser-rust` prototyped
// the name; arch made it the one both hosts register. Do not rename it, and
// do not prefix it with this product.
//
// Tier: this is renderer-neutral business logic, so it lives in `workbench`
// (AGENTS.md — the brain, not the I/O), and the SDK registers it.

import (
	"context"
	"fmt"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench/filesplane"
)

// FilesHandlerPattern is the handler every host keeping the `files/` domain
// registers (`BR-22c-2`). Exported because a grant writer names it and a
// gate greps for it.
const FilesHandlerPattern = "app/files"

// FilesGetRequestOp is the operation a folder's bytes are read through.
// Spelled as `EXTENSION-CONTENT` §4.1–§4.2 spells it, because A5-1's whole
// argument is that the road already existed and only the name was missing.
const FilesGetRequestOp = "get-request"

// filesTreeFrame is the frame the file path's read is checked in. A
// `files/{id}/{rel}` path belongs to `system/tree`, so the caller's `get` of
// it is a TREE grant — core §6.3's frame rule. See step 2 of
// FilesGetRequest.
const filesTreeFrame = "system/tree"

// files_byte_handler.go's response type is the KERNEL's.
//
// ⛔ **It was ours for two days and is not any more, and the reason is worth
// keeping.** `deferred` and `too_large` (D-1 and D-5) were in no kernel on
// 2026-11-26, so this file carried `FilesGetResponseData` — a deliberate
// mirror of `types.ContentGetResponseData` with the two fields added under the
// proposal's own cbor keys, emitted under the kernel's type tag, documented as
// *"deleted the day core-go lands the fields"* and guarded by a tripwire that
// was supposed to fail on that day.
//
// core-go landed them (K1 step 2) and the mirror is deleted. **The tripwire
// did not fire**, and that is the finding: it compared the two types' encodings
// with only `found` and `missing` set, and both fields are `omitempty` — so the
// kernel growing them changed nothing it was looking at. The kernel's own doc
// says so in as many words (*"an empty one encodes byte-identically"*), which
// is the property that made the mirror safe and the tripwire useless at the
// same time. ⇒ **A tripwire has to be driven by the state it is waiting for**,
// not by the state it is waiting to leave. Its replacement,
// `TestKernelResponseCarriesTheTwoBudgetFields`, encodes with both fields SET.

// filesGetRequestFrameLimit is the response budget, in the shape core-go's
// `ext/localfiles` and `ext/content` both use — the connection's configured
// budget less a margin for the envelope, read through a STRUCTURAL interface
// so this package does not import `core/protocol`.
//
// ⚠ **The margin is not decoration.** The budget bounds the whole frame and
// this function bounds only the entities inlined in it, so a response that
// filled the budget exactly would be refused on the way out by the envelope
// that carries it — which is the failure A10-3 describes from the other side.
func filesGetRequestFrameLimit(hctx *handler.HandlerContext) uint64 {
	const defaultBudget, margin uint64 = 16 * 1024 * 1024, 64 * 1024
	budget := defaultBudget
	if hctx != nil && hctx.ConnectionState != nil {
		if c, ok := hctx.ConnectionState.(interface{ EffectiveFrameBudget() uint64 }); ok {
			budget = c.EffectiveFrameBudget()
		}
	}
	if budget <= margin {
		// A budget at or under the margin cannot carry anything; 1 makes
		// every entity `too_large` rather than making the arithmetic wrap.
		return 1
	}
	return budget - margin
}

// FilesGetRequest serves `app/files` `get-request`: the blob a file record
// names, and the chunks that blob lists, for a caller who may read the
// file's own path.
//
// **The admission, in the order it is applied.** Each step is a separate
// refusal on purpose — collapsing them is how a reader learns something it
// may not read:
//
//  1. **One concrete resource path**, per §3.3's cardinality rule. A pattern
//     is `400 malformed_resource`: a grant may be written over `files/{id}/*`
//     but a *request* names one file, and serving a pattern would make one
//     call a directory read.
//
//  2. **The caller may `get` that path IN `system/tree`'S FRAME** —
//     `CheckCallerPathIn`, which is §6.8 row 1: the caller's own grant must
//     cover it AND this handler's serve bound must bound what it serves. This
//     is core `-L`'s *Readable*, anchored at the path the request names. ⛔ **A
//     hash the caller names is authority to nothing** — the hashes below are
//     a *selection* within what the record already admits, never a reach.
//
//     ⭐ **The frame is `system/tree`, not `app/files`, and that is what makes
//     A5-1's TWO grant entries make sense.** `files/{id}/{rel}` is a tree
//     path, owned by `system/tree`, and core §6.3's frame rule is that a path
//     the serving handler derives in another extension's namespace is checked
//     as *that* extension's operation. So the two entries A5-1 names are
//     checked by two different gates and neither is redundant:
//     `app/files` × `get-request` × `files/{id}/*` is the DISPATCHER's four
//     dimensions, reaching this handler at all; `system/tree` × `get` ×
//     `files/{id}/*` is this step, reaching the file.
//
//  3. **An `app/files/file` is bound there** — else `404 not_found`. A5-1
//     keeps this a 404 and says why: the caller can read the path, so the
//     answer discloses nothing.
//
//  4. **Each requested hash is the record's blob or one of that blob's
//     chunks.** Anything else is reported in `missing`, *as a hash not
//     held* — not `409`, not `400`. That is A5-1 items 1–3 and it is core
//     `-L` L2: an inadmissible hash is answered exactly as an absent one, so
//     the refusal is not an oracle for what this peer holds.
//
// ⚠ **A5-2 — the rule this check meets, and the condition under which it
// meets it.** Binding-admission §16.1 says a handler serves a blob only when
// it is admitted for *the principal whose write placed the record*, or by the
// handler's own record of what it placed. Reading the bound record satisfies
// that **while two things hold**: this peer is single-person, and **no grant
// this host writes names `put` under `files/`**. Then every record there was
// placed by the person, who reads every blob they placed. ⛔ **The day a
// grant takes writes under `files/` — a shared folder with two writers — this
// function must admit by the placing principal or by its own record, and the
// gate named below is what will tell you.** `TestNoGrantHereTakesPutUnderFiles`
// is the enforcement point, not this comment.
func FilesGetRequest(ctx context.Context, req *handler.Request) (*handler.Response, error) {
	if req.Operation != FilesGetRequestOp {
		return handler.NewErrorResponse(404, "unsupported_operation",
			FilesHandlerPattern+" serves "+FilesGetRequestOp+", not "+req.Operation)
	}
	hctx := req.Context
	if hctx == nil || hctx.Store == nil || hctx.LocationIndex == nil {
		return handler.NewErrorResponse(500, "internal_error",
			FilesGetRequestOp+" needs a store and a location index in its context")
	}

	path, resp := hctx.ResourceSubject(FilesGetRequestOp)
	if resp != nil {
		return resp, nil
	}
	if resp := hctx.CheckCallerPathIn(filesTreeFrame, "get", path); resp != nil {
		return resp, nil
	}

	rec, ok := filesFileRecordAt(hctx, path)
	if !ok {
		// 404 and not 403: step 2 already established the caller may read
		// this path, so *there is no file here* tells them nothing they
		// could not have learned from the tree (A5-1).
		return handler.NewErrorResponse(404, "not_found",
			"no "+filesplane.FileType+" is bound at "+path)
	}

	// ⭐ **FILES A12-1 (2026-11-28), and it is the sentence this host was
	// waiting for.** The input type was unspecified: §4.2 gives the fields and
	// no name, both hosts had to guess, and [filesplane.GetRequestType]'s own
	// comment ended *"do not add a tag check here without a spec sentence to
	// cite."* Arch has now decided it — the type is `app/files/get-request`,
	// `blob_hash` is **required**, and *"a handler refuses an input of any
	// other type, or one without `blob_hash`, with 400 invalid_params"* — with
	// the argument we routed: `system/content/get-request` is already a type
	// with the schema `{hashes}` (CONTENT §6.2), and a type is one schema, so
	// that name cannot also carry `blob_hash`.
	//
	// ⚠ **This is a refusal we could not have added a day earlier and must not
	// have added looser.** Until 2026-11-28 *we* sent the system type with no
	// `blob_hash`, so this check would have refused our own byte leg; the fix
	// that made us send A5-1's shape is what makes the check safe. It is
	// ordered after the §6.8 and `not_found` steps so a caller who may not read
	// the path still learns only `403` — a params refusal is about the caller's
	// own request, and answering it first would let a malformed request
	// distinguish *bound* from *not bound* at a path they cannot read.
	if req.Params.Type != filesplane.GetRequestType {
		return handler.NewErrorResponse(400, "invalid_params",
			"expected "+filesplane.GetRequestType+", got "+req.Params.Type)
	}
	getReq, declaredBlob, err := filesplane.GetRequestDataFromParams(req.Params.Data)
	if err != nil {
		return handler.NewErrorResponse(400, "invalid_params",
			"could not decode "+FilesGetRequestOp+" params")
	}
	if !declaredBlob {
		return handler.NewErrorResponse(400, "invalid_params",
			"blob_hash is required (FILES A12-1): it is the hash the caller believes this "+
				"file's record binds, and a request without it cannot be cross-checked "+
				"against the record")
	}
	if len(getReq.Hashes) == 0 {
		return handler.NewErrorResponse(400, "invalid_params", "hashes list is required")
	}

	admissible, closureOrder := admissibleForRecord(hctx, rec)

	// ⭐ **A5-1 step 2's FIRST clause, which we used to meet only by
	// accident:** *"The record's `content` is not `blob_hash` … that hash is
	// inadmissible, and it is answered exactly as a hash not held."*
	//
	// `admissibleForRecord` already derives blob and chunks from the bound
	// record, so a caller naming someone else's blob never widened what we
	// serve — the admission set has always been right. What was missing is
	// the *answer to the caller*: a reader asking about a version of the file
	// we have moved past got the same `missing` as one asking for nonsense,
	// with no way to tell those apart. Emptying the admissible set when the
	// declared blob is not this record's makes the whole request answer as
	// not-held, which is what the step says, and keeps `missing` from
	// becoming an oracle (core `-L` L2: never a `409`, never a `400`).
	//
	// ⚠ **This used to run only when a `blob_hash` was supplied**, because we
	// ourselves omitted it until 2026-11-28. A12-1 makes the field required and
	// the step above refuses its absence, so `declaredBlob` is true here by
	// construction; it is still read rather than dropped, because the
	// cross-check being conditional on the field's presence is the shape A5-1
	// states and the pair should fail together if either moves.
	if declaredBlob && getReq.BlobHash != rec.Content {
		admissible, closureOrder = nil, nil
	}

	// Non-nil so ECF encodes empty arrays rather than null — the V7 §3.3
	// array-shape contract, and the same choice the kernel's content handler
	// makes for the same reason. `deferred` and `too_large` are `omitempty`
	// and stay nil, so a response that defers nothing is unchanged on the wire.
	found := make([]hash.Hash, 0, len(getReq.Hashes))
	missing := make([]hash.Hash, 0)
	var deferredHashes, tooLarge []hash.Hash
	included := make(map[hash.Hash]entity.Entity, len(getReq.Hashes))

	// A10-3's budget. ⛔ **Before this, the loop below inlined whatever the
	// record admitted** — the blob plus its whole chunk closure — so a file
	// larger than the frame built a response the connection is required to
	// refuse on the way out, and the file was unfetchable with every layer
	// reporting success. `FILES-OVER-ONE-FRAME` is the falsifier.
	limit := filesGetRequestFrameLimit(hctx)
	var running uint64
	// Once a requested entity has not fitted, every later admissible one is
	// deferred without being measured: D-1 allows including a later smaller
	// entity, and not doing so is the simpler contract to reason about — a
	// caller's second request is the same list minus what arrived, in order.
	budgetReached := false

	for _, want := range getReq.Hashes {
		ent, held := admissible[want]
		if !held {
			// Inadmissible and not-held are ONE branch, deliberately.
			missing = append(missing, want)
			continue
		}
		if budgetReached {
			deferredHashes = append(deferredHashes, want)
			continue
		}
		size, err := encodedEntitySize(ent)
		if err != nil {
			return nil, fmt.Errorf("size %s for %s: %w", want, FilesGetRequestOp, err)
		}
		switch {
		case size > limit:
			// D-5: terminal on THIS connection and nowhere else. It goes in
			// `missing` as well as `too_large`, because `too_large` is defined
			// as a subset of `missing` — a caller that does not know the field
			// still sees a terminal answer rather than waiting forever.
			missing = append(missing, want)
			tooLarge = append(tooLarge, want)
		case running+size > limit:
			deferredHashes = append(deferredHashes, want)
			budgetReached = true
		default:
			running += size
			included[want] = ent
			found = append(found, want)
			// §4.3 inline-include: a blob is served with the chunks it lists,
			// or a reader receives a blob it cannot resolve and has to come
			// back for each chunk by name.
			//
			// ⚠ **The group is no longer all-or-nothing, and it cannot be.**
			// A blob whose closure exceeds the budget is exactly the case A10-3
			// exists for. The chunks are inlined in the blob's own order while
			// they fit; the rest are simply not included, and are NOT listed in
			// `deferred` — D-1 defines that field as *requested* hashes, and
			// these were not requested. A caller comes back for them by name,
			// which is what both hosts' byte legs already do (they re-ask by
			// what their own store still lacks).
			if want == rec.Content {
				for _, ch := range closureOrder {
					ce, ok := admissible[ch]
					if !ok {
						continue
					}
					csize, err := encodedEntitySize(ce)
					if err != nil {
						return nil, fmt.Errorf("size %s for %s: %w", ch, FilesGetRequestOp, err)
					}
					if running+csize > limit {
						break
					}
					running += csize
					included[ch] = ce
				}
			}
		}
	}

	respData := types.ContentGetResponseData{
		Found: found, Missing: missing,
		Deferred: deferredHashes, TooLarge: tooLarge,
	}
	resultEntity, err := respData.ToEntity()
	if err != nil {
		return nil, fmt.Errorf("encode %s response: %w", FilesGetRequestOp, err)
	}
	return &handler.Response{Status: 200, Result: resultEntity, Included: included}, nil
}

// encodedEntitySize is what one entity costs in the response, measured the
// way it will be encoded.
//
// ⚠ **Not `len(ent.Data)`.** The envelope, the type tag and the hash are part
// of what the frame carries, and a budget checked against the payload alone
// under-counts every entity — which is the same correction arch put to
// `entity-browser-rust` as A-26f-4 (*count the encoded size, not
// `e.data.len()`*).
func encodedEntitySize(ent entity.Entity) (uint64, error) {
	raw, err := ecf.Encode(ent)
	if err != nil {
		return 0, err
	}
	return uint64(len(raw)), nil
}

// filesFileRecordAt reads the `app/files/file` bound at path, if one is.
//
// ⚠ **The type discrimination is `filesplane.FileDataFromEntity`'s, and this
// function deliberately does NOT repeat it.** The first cut of this did, with
// a comment reasoning from the kernel's local-files helpers — none of whose
// five `*FromEntity` functions checks the entity type, which is a defect we
// routed. **That inference does not transfer: our own decoder checks, on its
// first line.** A mutation witness is what said so — deleting the check here
// changed no test, because the decoder was already rejecting the folder
// record. A second guard that cannot fail is not defence in depth; it is a
// line that makes the real guard harder to find.
//
// It matters because a folder record, a directory record and a merge rule all
// live under `files/`, and the failure mode is *decoding the wrong record
// successfully* rather than failing (memory: MOUNTS-AND-LOCAL-FILES, the
// 11-06 spike). ⇒ **if `FileDataFromEntity` ever loses its check, this road
// opens** — which is why the test names that function as the guard.
func filesFileRecordAt(hctx *handler.HandlerContext, path string) (filesplane.FileData, bool) {
	fh, ok := hctx.LocationIndex.Get(path)
	if !ok {
		return filesplane.FileData{}, false
	}
	ent, ok := hctx.Store.Get(fh)
	if !ok {
		return filesplane.FileData{}, false
	}
	rec, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		return filesplane.FileData{}, false
	}
	return rec, true
}

// admissibleForRecord is the set one file record admits: its blob, and the
// chunks that blob lists. Nothing else, at any depth.
//
// It returns the chunk closure as an **ORDERED list of hashes** beside the
// map, so the caller can serve it alongside the blob (§4.3) without
// re-deriving it, and so that a chunk requested BY NAME is still served on its
// own — a reader that already holds the blob asks for chunks individually,
// which is the ordinary resume case.
//
// ⚠ **Ordered, where it used to be a second map, and the order is the blob's
// own.** A frame-budgeted inline closure (A10-3) includes a prefix of the
// chunks and stops; from a map that prefix is whichever ones Go's iteration
// happened to reach, so two identical requests would return different chunk
// sets and a resuming caller would re-ask for a different gap each round. The
// blob's order makes the truncation deterministic, which is what makes the
// resume converge.
//
// ⚠ **A hash absent from the store is absent from the map**, so the one
// `missing` branch covers *inadmissible* and *not held* without the caller
// having to tell them apart — which is the point (A5-1, core `-L` L2).
func admissibleForRecord(hctx *handler.HandlerContext, rec filesplane.FileData) (
	map[hash.Hash]entity.Entity, []hash.Hash,
) {
	admissible := make(map[hash.Hash]entity.Entity, 8)
	var closureOrder []hash.Hash

	blobEnt, ok := hctx.Store.Get(rec.Content)
	if !ok {
		return admissible, closureOrder
	}
	admissible[rec.Content] = blobEnt

	var blob types.ContentBlobData
	if err := ecf.Decode(blobEnt.Data, &blob); err != nil {
		// A blob we cannot decode lists no chunks we can admit. The blob
		// itself stays admissible: the caller may legitimately want the
		// record's own content hash, and refusing it here would answer a
		// decode failure of ours as a hash they may not read.
		return admissible, closureOrder
	}
	for _, ch := range blob.Chunks {
		ce, ok := hctx.Store.Get(ch)
		if !ok {
			continue
		}
		admissible[ch] = ce
		closureOrder = append(closureOrder, ch)
	}
	return admissible, closureOrder
}

// FilesHandlerSpec is the declaration the SDK registers `app/files` with.
//
// **The internal scope is empty, and that is the correct answer rather than
// an omission.** This handler reads what the CALLER may read — the whole
// admission is `CheckCallerPath` plus the bound record — so it needs no
// authority of its own, and an internal scope here would be authority the
// caller did not ask for. ⚠ An empty scope is not the same as no grant: the
// SDK writes a grant that authorizes nothing, because a handler with no
// grant at all cannot be dispatched to (the defect `0.10.0`'s changelog
// closes).
// ⚠ **`HandlerOperationSpec` carries only the two type names** — there is no
// `requires_resource` to declare, so *this operation needs a resource* is
// enforced by `ResourceSubject` in the body and nowhere else. Stating it in
// the declaration is not an option we skipped; it is not a field.
func FilesHandlerSpec() (string, map[string]types.HandlerOperationSpec) {
	return FilesHandlerPattern, map[string]types.HandlerOperationSpec{
		FilesGetRequestOp: {
			InputType:  types.TypeContentGetRequest,
			OutputType: types.TypeContentGetResponse,
		},
	}
}

// FilesHandler is the registerable form: `app/files`, serving
// `get-request` and nothing else.
type FilesHandler struct{}

// NewFilesHandler builds the handler. It is stateless — everything it reads
// comes from the request's own context, which is what lets its admission be
// *the caller's* reach rather than its own.
func NewFilesHandler() *FilesHandler { return &FilesHandler{} }

func (h *FilesHandler) Name() string { return "files-bytes" }

// Manifest declares `app/files` and **the one grant that is its SERVE BOUND**
// — `system/tree` × `get` × under `files/`. This is the load-bearing part of
// the declaration rather than boilerplate, and it is read as a CEILING, never
// as authority this handler wields on its own.
//
// ⛔ **The first cut declared an EMPTY internal scope, reasoning that a
// handler serving only what the caller may read needs no authority of its
// own. That reasoning is wrong and it ships a dead handler.** §6.8 row 1 is
// a conjunction: `CheckCallerPathBounded` tests the caller's grant AND
// `hctx.ServeBound`, which the dispatcher fills from this manifest. An empty
// scope is a ceiling that authorizes nothing, so **every** call is refused
// `403 capability_denied: insufficient capability for path` — with the
// handler correctly registered, correctly dispatched, and unable to serve
// anybody. It was caught by `shellboot`'s registration gate on its first run;
// no unit test of the body could see it, because a hand-built context has no
// serve bound.
//
// The scope is the narrowest thing that still bounds the road: `get` only
// (this handler writes nothing), under `files/` only (not `*`, so it can
// never become a ceiling for some other prefix), in `system/tree`'s frame
// (the frame step 2 checks in — a bound read in a different frame from the
// check is a ceiling that does not apply).
//
// ⇒ **It cannot serve a blob the caller's own grant excludes**, which is the
// hole A5-1 closes, *and* it cannot serve anything outside `files/`.
func (h *FilesHandler) Manifest() types.HandlerManifestData {
	pattern, ops := FilesHandlerSpec()
	return types.HandlerManifestData{
		Pattern:    pattern,
		Name:       h.Name(),
		Operations: ops,
		InternalScope: []types.GrantEntry{
			{
				Handlers:   types.CapabilityScope{Include: []string{filesTreeFrame}},
				Operations: types.CapabilityScope{Include: []string{"get"}},
				Resources:  types.CapabilityScope{Include: []string{filesplane.Prefix + "*"}},
			},
		},
	}
}

// Handle serves `get-request`. See FilesGetRequest for the admission order.
func (h *FilesHandler) Handle(ctx context.Context, req *handler.Request) (*handler.Response, error) {
	return FilesGetRequest(ctx, req)
}
