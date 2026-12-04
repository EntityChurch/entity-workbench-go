package entitysdk

import (
	"context"
	"errors"
	"fmt"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"
)

// ContentClient wraps system/content EXECUTE operations behind typed
// Go methods. Each ContentClient targets one peer (local or remote,
// selected at construction time via AppPeer.Content / AppPeer.ContentAt).
//
// Per EXTENSION-CONTENT v3.5 §6 (system content handler). The system
// content handler exposes capability-gated hash-addressed read access
// to the content store; it is the canonical cross-peer chunk-fetch
// surface for content not bound to a specific domain handler's
// tree-path namespace.
//
// Stage 3 use case: the cross-peer file-sync chain composes
// `local/files:read` (tree-path-scoped, narrow) with this client's
// `Get` op (namespace-scoped, broad) — local/files for the small-file
// inline-include happy path; system/content for files above the
// 64 KiB inline threshold where chunk-batch fetch is needed.
//
// **Response shape (post-F4 pin):** Per the post-A2 cycle
// close-out, CONTENT v3.6 + Go's impl converged on the spec-typed
// shape: `Found []hash.Hash` / `Missing []hash.Hash` in the response
// body, with the actual fetched entities arriving via the EXECUTE
// envelope's `Included` map. ContentClient.Get returns a wrapper
// (`ContentGetResult`) that surfaces both: the typed arrays for
// status checks, the entities map for downstream consumption. Fetched
// entities are also ingested into the local content store as a side
// effect (symmetric with RevisionClient.Fetch).
type ContentClient struct {
	ap         *AppPeer
	target     string
	contentURI string
}

// Content returns a ContentClient targeting the local peer's
// system/content handler. Reads under local-peer dispatch — used
// during workbench-internal compositions where cap discipline
// is provided by the chain dispatch capability that triggered
// the composition.
func (a *AppPeer) Content() *ContentClient {
	return &ContentClient{
		ap:         a,
		target:     a.PeerID(),
		contentURI: "system/content",
	}
}

// ContentAt returns a ContentClient targeting the named remote
// peer's system/content handler. Operations dispatch through the
// local peer's connection pool. The Stage 3 cross-peer chunk-fetch
// surface uses this.
func (a *AppPeer) ContentAt(peerID string) *ContentClient {
	return &ContentClient{
		ap:         a,
		target:     peerID,
		contentURI: extPeerURI(a.PeerID(), peerID, "system/content"),
	}
}

// PeerID returns the peer-id this ContentClient targets.
func (cc *ContentClient) PeerID() string { return cc.target }

// ContentGetResult is the workbench-side wrapper for a system/content:get
// dispatch. It carries the spec-typed response body (Found/Missing
// hash arrays) and the actual entities (from the EXECUTE envelope's
// Included map) in one struct so callers can both check status and
// consume the fetched entities.
type ContentGetResult struct {
	// Found is the array of hashes the sender had locally. Per
	// CONTENT v3.6 §6.2 (post-F4 pin).
	Found []hash.Hash

	// Missing is the array of hashes the sender did NOT have. Caller
	// treats this as L12 retry-eligible when sync-state visibility is
	// active on the sender, otherwise as terminal 404.
	Missing []hash.Hash

	// Entities maps each Found hash to its entity, as delivered via
	// the EXECUTE envelope's Included map. Mirrors what's been
	// ingested into the local content store; provided here for
	// callers that want direct access without re-reading the store.
	Entities map[hash.Hash]entity.Entity
}

// Get dispatches a batched hash-addressed read against the target
// peer's system/content handler. Returns Found/Missing arrays + the
// entities themselves (from envelope.Included).
//
// Entities returned are also written to the local content store as a
// side effect — symmetric with RevisionClient.Fetch and the §7.2
// transfer pattern. Callers can re-read them via
// ap.PeerContext().Store().Get(hash) after this returns; the Entities
// map on ContentGetResult is provided for direct access.
//
// L12: when the sender has sync-state visibility (active subscription
// + inbox-feeding-store predicate) and the hash is missing, the
// response surfaces 503 blob_pending_sync — the caller treats the
// fetch as retry-eligible. Without sync-state visibility the response
// is 404 (won't ever arrive); both are conformant per spec.
func (cc *ContentClient) Get(ctx context.Context, hashes []hash.Hash) (ContentGetResult, error) {
	params := types.ContentGetRequestData{Hashes: hashes}
	paramEnt, err := params.ToEntity()
	if err != nil {
		return ContentGetResult{}, WrapError(500, "encode_request",
			"encode ContentGetRequest", err)
	}
	// CONTENT v3.6 §6.2 path_required MUST: dispatch must carry a
	// resource targeting the namespace path. For the default
	// (no-namespace) ContentClient we target "system/content"; per-
	// namespace clients would target "system/content/{namespace}".
	// Bypass extDispatch because we need the response's Included map
	// (where the fetched entities actually live). extDispatch only
	// returns the result entity; system/content:get's result carries
	// the Found/Missing arrays while the entities themselves arrive
	// via the envelope.
	resource := &types.ResourceTarget{Targets: []string{"system/content"}}
	rawResp, err := cc.ap.executor.ExecuteOnResource(cc.contentURI, "get", paramEnt, resource)
	if err != nil {
		return ContentGetResult{}, err
	}
	if rawResp == nil {
		return ContentGetResult{}, NewError(500, "no_response",
			fmt.Sprintf("%s:get: no response", cc.contentURI))
	}
	if rawResp.Status >= 400 {
		if e := ErrorFromResponse(rawResp); e != nil {
			return ContentGetResult{}, e
		}
		return ContentGetResult{}, NewError(rawResp.Status, "ext_op_failed",
			fmt.Sprintf("%s:get returned status %d", cc.contentURI, rawResp.Status))
	}
	resultEnt := rawResp.Entity()
	if resultEnt.Type != types.TypeContentGetResponse {
		return ContentGetResult{}, NewError(500, "unexpected_result_type",
			fmt.Sprintf("system/content:get expected %s, got %s",
				types.TypeContentGetResponse, resultEnt.Type))
	}
	var typed types.ContentGetResponseData
	if err := decodeContentGetResponse(resultEnt, &typed); err != nil {
		return ContentGetResult{}, WrapError(500, "decode_failed",
			"decode ContentGetResponse", err)
	}

	// Surface the envelope's Included map alongside the typed
	// response arrays. Per CONTENT v3.6 §6.2 the result body carries
	// Found/Missing as hash arrays; the entities themselves arrive
	// via the EXECUTE envelope's Included map.
	entities := make(map[hash.Hash]entity.Entity, len(rawResp.Included))
	for h, ent := range rawResp.Included {
		entities[h] = ent
	}

	// Symmetric with RevisionClient.Fetch: ingest the included
	// entities into the local content store so subsequent lookups
	// resolve.
	for _, ent := range entities {
		if _, putErr := cc.ap.peer.Store().Put(ent); putErr != nil {
			return ContentGetResult{}, WrapError(500, "ingest_failed",
				fmt.Sprintf("write fetched entity %s into local store", ent.Type), putErr)
		}
	}
	return ContentGetResult{
		Found:    typed.Found,
		Missing:  typed.Missing,
		Entities: entities,
	}, nil
}

// IngestEntities makes entities SERVABLE BY HASH under this client's
// namespace, and that is the only thing it is for.
//
// # What it buys, stated as the fact it is
//
// `EXTENSION-CONTENT` §6.4.2 binds each ingested hash into the tree at
// `{namespace}/{hex(H)}`, and §6.4.1's namespace-scoped topology — a
// **MUST for any multi-party deployment** — makes `system/content:get`
// serve a hash **only** when it is bound under the namespace the caller
// named. ⇒ An entity in the store with no such binding is *not held* to
// every reader there is, **including a reader on this same peer**. The
// store is where bytes live; the binding is what makes them addressable.
//
// ⛔ **This is the sentence 73 test failures across three suites turned
// out to be**, and it is why this method exists rather than a `Store.Put`:
// the mount road (a folder's bytes, which must NOT be bound here —
// DOMAIN-LOCAL-FILES §3.2 item 4), the publish corridor (a signed root's
// closure, which MUST), and the feed rows were one cause wearing five
// messages.
//
// `root` may be the zero entity, in which case only `included` is
// ingested. The returned hash is the root's, zero when there is no root.
//
// **Batched, because one envelope is one frame.** A large site's closure
// is hundreds of entities and `get-request`-style frame budgets apply to
// any dispatch that could leave the process; the batch size is a
// conservative count rather than a measured byte budget, since the
// alternative is an encoder-sized guess at where the limit is.
func (cc *ContentClient) IngestEntities(
	ctx context.Context,
	root entity.Entity,
	included []entity.Entity,
) (hash.Hash, int, error) {
	const batch = 128

	// ⚠ **EVERY envelope carries a root, and an envelope with only
	// `included` is refused** — `400 invalid_params: could not decode
	// envelope`, because the handler's decode arm tests
	// `env.Root.Type == ""` and treats it as a malformed envelope rather
	// than as an empty-rooted one (`ext/content/handler.go`
	// `ingestEnvelope`). So a batch's first entity is its root. That is
	// not a workaround: the §6.3 result carries `root_hash` and the root
	// back for chain composition, so an envelope without one has nothing
	// to answer with.
	all := included
	if root.Type != "" {
		all = append([]entity.Entity{root}, included...)
	}
	if len(all) == 0 {
		return hash.Hash{}, 0, nil
	}

	var rootHash hash.Hash
	count := 0
	for i := 0; i < len(all); i += batch {
		end := i + batch
		if end > len(all) {
			end = len(all)
		}
		env := entity.Envelope{Root: all[i]}
		if end > i+1 {
			env.Included = make(map[hash.Hash]entity.Entity, end-i-1)
			for _, e := range all[i+1 : end] {
				env.Included[e.ContentHash] = e
			}
		}
		h, n, err := cc.ingestEnvelope(ctx, env)
		if err != nil {
			return rootHash, count, err
		}
		if i == 0 && root.Type != "" {
			rootHash = h
		}
		count += n
	}
	return rootHash, count, nil
}

func (cc *ContentClient) ingestEnvelope(ctx context.Context, env entity.Envelope) (hash.Hash, int, error) {
	envRaw, err := ecf.Encode(env)
	if err != nil {
		return hash.Hash{}, 0, WrapError(500, "encode_envelope", "encode ingest envelope", err)
	}
	raw := cbor.RawMessage(envRaw)
	paramEnt, err := types.ContentIngestRequestData{Envelope: &raw}.ToEntity()
	if err != nil {
		return hash.Hash{}, 0, WrapError(500, "encode_request", "encode ContentIngestRequest", err)
	}
	// The resource target IS the namespace the bindings are written
	// under, and it must be the one a reader names on its `get`. See
	// IngestBlob for the same line and the same reason.
	resource := &types.ResourceTarget{Targets: []string{"system/content"}}
	resp, err := cc.ap.executor.ExecuteOnResource(cc.contentURI, "ingest", paramEnt, resource)
	if err != nil {
		return hash.Hash{}, 0, err
	}
	if resp == nil {
		return hash.Hash{}, 0, NewError(500, "no_response",
			fmt.Sprintf("%s:ingest: no response", cc.contentURI))
	}
	if resp.Status >= 400 {
		return hash.Hash{}, 0, NewError(resp.Status, "ingest_failed",
			fmt.Sprintf("%s:ingest returned %d", cc.contentURI, resp.Status))
	}
	var result types.ContentIngestResultData
	if err := ecf.Decode(resp.Entity().Data, &result); err != nil {
		return hash.Hash{}, 0, WrapError(500, "decode_result", "decode ContentIngestResult", err)
	}
	return result.RootHash, int(result.IngestedCount), nil
}

// FetchBlobClosure drives content.EnsureClosure against the target
// peer's system/content handler. Returns nil when the blob and all its
// chunks are present locally; returns an *Error with the partial-sync
// status (403 / 404 / 503) on failure.
//
// Per PROPOSAL-CONTENT-MATERIALIZATION v2 closure-think reframe +
// SDK-EXTENSION-OPERATIONS v0.8 §11: the §7.2 algorithm + §7.4 sender
// batching + 503 partial-sync retry all live inside the SDK helper
// now. This wrapper just builds the executor-backed Dispatcher and
// translates content.StatusError → entitysdk.Error.
//
// Idempotent + resumable: chunks already in the local content store
// are skipped (the receiver checks local presence before requesting).
// ⚠ **`namespace` became a parameter on 2026-11-22**, for the same reason
// [ContentClient.IngestBlob]'s did: under `EXTENSION-CONTENT` §6.4.1 the
// namespace is what `get` is authorized and resolved against, so a fetcher
// has to name the one the publisher bound into. `system/content` is the
// published default; a folder's bytes live in
// `filesplane.ContentNamespace(id)`. Hard-coding the default here made the
// folder road fetch from the namespace a public-site grant covers — which
// worked only because everything was bound there.
func (cc *ContentClient) FetchBlobClosure(ctx context.Context, namespace string, blobHash hash.Hash) error {
	if namespace == "" {
		return NewError(400, "namespace_required",
			"a closure fetch names the namespace the publisher bound these hashes in "+
				"(CONTENT §6.4.1): `system/content` for published content, "+
				"`filesplane.ContentNamespace(id)` for one folder's bytes")
	}
	disp := &executorDispatcher{
		executor:   cc.ap.executor,
		contentURI: cc.contentURI,
		cs:         cc.ap.peer.Store(),
	}
	if err := content.EnsureClosure(ctx, disp, blobHash, namespace); err != nil {
		var se *content.StatusError
		if errors.As(err, &se) {
			return NewError(se.Status, se.Code,
				fmt.Sprintf("blob %s on peer %s: %s", blobHash.String(), cc.target, se.Message))
		}
		return WrapError(500, "ensure_closure",
			fmt.Sprintf("blob %s on peer %s", blobHash.String(), cc.target), err)
	}
	return nil
}

// executorDispatcher adapts the AppPeer's Executor to handler.Dispatcher
// for content.EnsureClosure. The executor handles local/remote routing
// by URI authority; we rewrite the helper's bare "system/content" URI
// to the ContentClient's pre-resolved contentURI (local or cross-peer).
//
// Satisfies handler.Dispatcher + the structural storeCarrier interface
// EnsureClosure uses to read local-presence (see ext/content/sequencer.go).
type executorDispatcher struct {
	executor   *Executor
	contentURI string
	cs         store.ContentStore
}

func (d *executorDispatcher) Store() store.ContentStore { return d.cs }

func (d *executorDispatcher) Execute(ctx context.Context, req handler.ExecuteRequest) (handler.ExecuteResponse, error) {
	uri := req.URI
	if uri == "system/content" {
		uri = d.contentURI
	}
	var resp *Response
	var err error
	if req.Resource != nil {
		resp, err = d.executor.ExecuteOnResource(uri, req.Operation, req.Params, req.Resource)
	} else {
		resp, err = d.executor.ExecuteWithParams(uri, req.Operation, req.Params)
	}
	if err != nil {
		return handler.ExecuteResponse{}, err
	}
	if resp == nil {
		return handler.ExecuteResponse{}, nil
	}
	return handler.ExecuteResponse{
		Status:   resp.Status,
		Result:   resp.Entity(),
		Included: resp.Included,
	}, nil
}

// decodeContentGetResponse decodes the response entity into its
// typed data shape. Wrapped here so we have one decode site and a
// single place to migrate when the spec/impl shape divergence on
// Found/Missing resolves (today: counters; spec: arrays).
func decodeContentGetResponse(ent entity.Entity, out *types.ContentGetResponseData) error {
	return ecf.Decode(ent.Data, out)
}

// decodeBlob decodes a system/content/blob entity into its typed shape.
func decodeBlob(ent entity.Entity, out *types.ContentBlobData) error {
	return ecf.Decode(ent.Data, out)
}

// IngestBlob chunks data and ingests the resulting blob + chunk
// entities through the **dispatched** `system/content:ingest`
// operation, returning the blob's content hash.
//
// ⛔ **Use this and not [content.StoreBlob], which is the kernel's L0
// helper and performs HALF of the ingest.** CONTENT §6.4.1 is a single
// MUST with two parts — *ingest into namespace P writes to the content
// store AND binds at the canonical path in the tree* — and the exported
// helper does only the first. The second part is the §6.4.2 Hash Tree
// Presence binding at `{namespace}/{hex(H)}`, written by the handler's
// `bindHashTreePresence`, and it is **what makes the bytes servable at
// all**: since core-go `e6acd925`, `system/content:get` resolves a
// requested hash through that binding and a hash *held but not bound
// there takes exactly the not-held branch* — reported `missing`, with
// nothing in `included`, deliberately so the refusal is not an oracle
// for what the peer holds.
//
// ⇒ **An L0 ingest produces content this peer will not serve to
// anybody, and nothing says so at the time.** The write succeeds, the
// bytes are readable locally through [store.ContentStore], every local
// test passes, and the failure appears only at a counterpart as
// `404 … not delivered` — which reads as a network or closure problem.
// That is how it was found: a folder pull converged its records and
// delivered none of its files.
//
// The chunks are carried as the envelope's `included` and are bound
// individually, which is also required: `buildIncludeGroup` admits each
// inline chunk the same way, so a blob whose chunks are unbound serves
// as a blob with no chunks.
//
// ⚠ **This dispatches, so it is capability-checked and it is not free.**
// `content.StoreBlob` remains the right call for content that is
// deliberately local-only and never served — and if you reach for it,
// say which of those two you mean at the call site.
//
// ⭐ **The helper was called `IngestBlob` when this was written, and that
// was the whole defect.** We routed it (`ROUTING-2026-11-20-b-entity-core-go-…`)
// and core-go took the rename the same day (`3bc228db`): the L0 helper is
// `content.StoreBlob`, its doc names `system/content:ingest` as the road
// to servable content, and there is **no alias**, so every caller had to
// look at the call and decide. They also exported `content.BindingPath`
// and deliberately did **not** add an L0 helper that writes the binding,
// because that would bypass the tree handler's own effects — which means
// *dispatch* is the only road to a bound hash, and this method is it.
// ⚠ **`namespace` became a parameter on 2026-11-22 and there is no
// one-argument form on purpose.** It used to be hard-coded to
// `"system/content"`, which is the canonical default and therefore the
// right answer for anything PUBLISHED and the wrong answer for anything
// else: a public-site grant has to name `system/content` and
// `system/content/*` to work at all (`-L`'s per-leaf check), so every hash
// bound in the default namespace is reachable by whoever holds that grant.
// A folder's bytes belong in a namespace of their own
// (`filesplane.ContentNamespace`), and making the caller say which keeps
// *published* and *private* from sharing one boundary. Arch's `W-21s-1`;
// core-go's no-alias rename of `StoreBlob` is the precedent for breaking
// the signature rather than adding a defaulted sibling.
func (cc *ContentClient) IngestBlob(
	ctx context.Context,
	namespace string,
	data []byte,
	ranges []chunker.ChunkRange,
	chunking uint64,
	chunkSize uint64,
) (hash.Hash, error) {
	if namespace == "" {
		return hash.Hash{}, NewError(400, "namespace_required",
			"ingest needs the namespace to bind under: it is the authorization "+
				"boundary for the bytes (CONTENT §6.4.1) and the name a reader must "+
				"supply on `get`. `system/content` is the published default; a folder's "+
				"bytes take `filesplane.ContentNamespace(id)`.")
	}
	blobEnt, chunkEnts, err := content.BuildBlob(data, ranges, chunking, chunkSize)
	if err != nil {
		return hash.Hash{}, WrapError(500, "build_blob", "build blob + chunks", err)
	}

	included := make(map[hash.Hash]entity.Entity, len(chunkEnts))
	for _, c := range chunkEnts {
		included[c.ContentHash] = c
	}
	env := entity.Envelope{Root: blobEnt, Included: included}
	envRaw, err := ecf.Encode(env)
	if err != nil {
		return hash.Hash{}, WrapError(500, "encode_envelope", "encode ingest envelope", err)
	}
	raw := cbor.RawMessage(envRaw)
	paramEnt, err := types.ContentIngestRequestData{Envelope: &raw}.ToEntity()
	if err != nil {
		return hash.Hash{}, WrapError(500, "encode_request", "encode ContentIngestRequest", err)
	}

	// The resource target IS the namespace the binding is written under
	// — `ExtractResourcePath` on the handler side — so it has to match
	// what Get asks for. An EMPTY resource would short-circuit the binding
	// entirely and leave the legacy flat-KV topology, which is the silent
	// half-ingest this method exists to prevent; the guard above refuses
	// an empty namespace for the same reason.
	resource := &types.ResourceTarget{Targets: []string{namespace}}
	resp, err := cc.ap.executor.ExecuteOnResource(cc.contentURI, "ingest", paramEnt, resource)
	if err != nil {
		return hash.Hash{}, err
	}
	if resp == nil {
		return hash.Hash{}, NewError(500, "no_response",
			fmt.Sprintf("%s:ingest: no response", cc.contentURI))
	}
	if resp.Status >= 400 {
		return hash.Hash{}, NewError(resp.Status, "ingest_failed",
			fmt.Sprintf("%s:ingest returned %d", cc.contentURI, resp.Status))
	}

	var result types.ContentIngestResultData
	if err := ecf.Decode(resp.Entity().Data, &result); err != nil {
		return hash.Hash{}, WrapError(500, "decode_result", "decode ContentIngestResult", err)
	}
	if result.RootHash != blobEnt.ContentHash {
		return hash.Hash{}, NewError(500, "ingest_mismatch",
			fmt.Sprintf("ingest bound %s but the blob we built is %s",
				result.RootHash, blobEnt.ContentHash))
	}
	return result.RootHash, nil
}
