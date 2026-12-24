package entitysdk

import (
	"context"
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/tree"
	"go.entitychurch.org/entity-core-go/core/types"
)

// The Level 1 dispatched tree operations in this file go through the
// system/tree handler. Every call is capability-checked, fires the
// full emit pathway, and works the same whether the target is local
// or remote. Per SDK-OPERATIONS §2.7 / §3, these are what application
// code SHOULD use by default.
//
// Path forms accepted by Get/Put/Has/Remove/List:
//
//   - bare path             ("foo/bar")          → local
//   - "entity://{id}/foo"   (URI form)           → local if {id} is this
//                                                  peer, remote otherwise
//   - "/{id}/foo"           (peer-qualified)     → same routing rule
//
// For remote forms, the executor's URI-aware branch (executor.go)
// dispatches via peer.Dispatcher.RemoteExecute over the local peer's
// connection pool. AppPeer.Connect must have set up the connection
// (and seeded the transport address via RegisterRemote) first.
//
// For direct-store access that bypasses dispatch entirely, use
// AppPeer.Store() — see store.go. The two surfaces are intentionally
// distinct so the security boundary is visible at every call site.

// resolveDispatchTarget interprets a caller-supplied path and returns
// the handler URI to dispatch (peer-qualified for remote, bare for
// local) plus the resource path to embed in the request.
//
// Routing rule: if the input names a peer-id different from this
// AppPeer's own, return a remote-dispatch tuple; otherwise return
// a local-dispatch tuple. See SHELL-DIRECTION.md §4.4 / §4.5.1.
func (a *AppPeer) resolveDispatchTarget(path string) (handlerURI, resourcePath string) {
	const localHandler = "system/tree"
	localID := a.PeerID()

	if u, err := entity.ParseURI(path); err == nil && u.PeerID != "" {
		if u.PeerID == localID {
			return localHandler, u.Path
		}
		return "entity://" + u.PeerID + "/" + localHandler, u.Path
	}

	if strings.HasPrefix(path, "/") {
		rest := strings.TrimPrefix(path, "/")
		if idx := strings.Index(rest, "/"); idx > 0 {
			peerID := rest[:idx]
			barePath := rest[idx+1:]
			if peerID == localID {
				return localHandler, barePath
			}
			return "entity://" + peerID + "/" + localHandler, barePath
		}
	}

	return localHandler, path
}

// Get retrieves the entity bound at path via the system/tree handler.
// Returns (zero, false) if no binding exists. Path may be local or
// peer-qualified (see resolveDispatchTarget).
func (a *AppPeer) Get(path string) (entity.Entity, bool, error) {
	return a.GetContext(context.Background(), path)
}

// GetContext is [AppPeer.Get] carrying the caller's context into the
// dispatch, so that a context-borne dispatch mark reaches the kernel.
//
// Additive; `Get` is unchanged — it passes `context.Background()`,
// which is exactly what every dispatch started from before.
//
// # What it is for, and it is not a timeout
//
// A bound is one use, but the case it was added for is a pass that may
// read only over a session already open — [ContextNoDial]. The mark
// lives on the context and nowhere else, so a read that cannot carry a
// context cannot be restricted, whatever its caller intended. That is
// exactly how a documented *"this pass does not dial"* was false here
// for months: the pass had no way to say so to the layer that dials.
//
// Use it for any read made inside a pass whose dialing posture is the
// caller's to set. `shellcmd`'s timer-started catch-up pass is the first
// such caller.
//
// ⭐ **This function is why the mechanism works at all**, and that is
// unchanged by who owns the mark: core `-I` had it, 0.8.4.15 removed it,
// and since 2026-12-10 it is go's SDK-tier option, inherited by every
// sub-dispatch. All three versions read the mark off a **context**, so a
// read with no context to carry cannot be restricted however its caller
// meant it — which is how a documented *"this pass does not dial"* was
// false here for months. A marked context must still not be reused for
// work that is allowed to dial.
func (a *AppPeer) GetContext(ctx context.Context, path string) (entity.Entity, bool, error) {
	handlerURI, resourcePath := a.resolveDispatchTarget(path)
	getReq, resource, err := tree.CreateGetRequest(resourcePath, "entity")
	if err != nil {
		return entity.Entity{}, false, WrapError(400, "invalid_request", "build get request", err)
	}

	resp, err := a.executor.ExecuteOnResourceContext(ctx, handlerURI, "get", getReq, resource)
	if err != nil {
		if IsNotFound(err) {
			return entity.Entity{}, false, nil
		}
		return entity.Entity{}, false, err
	}
	return resp.Entity(), true, nil
}

// Put stores an entity at path via the system/tree handler. Returns
// the content hash of the stored entity.
func (a *AppPeer) Put(path, typeName string, data interface{}) (hash.Hash, error) {
	return a.putDispatched(path, typeName, data, nil)
}

// PutCAS is a compare-and-swap Put dispatched through system/tree.
// The write succeeds only if the current binding matches expected.
// Pass a zero hash.Hash to mean "path must not exist" — and in that
// case the handler creates without a CAS check (no equivalent of
// "create-only" at the handler layer today; use the Store L0 form if
// you need that exact semantic).
func (a *AppPeer) PutCAS(path, typeName string, data interface{}, expected hash.Hash) (hash.Hash, error) {
	var expectedPtr *hash.Hash
	if !expected.IsZero() {
		expectedPtr = &expected
	}
	return a.putDispatched(path, typeName, data, expectedPtr)
}

func (a *AppPeer) putDispatched(path, typeName string, data interface{}, expected *hash.Hash) (hash.Hash, error) {
	raw, err := encodeData(data)
	if err != nil {
		return hash.Hash{}, WrapError(400, "encode_failed", "put encode", err)
	}
	ent, err := entity.NewEntity(typeName, raw)
	if err != nil {
		return hash.Hash{}, WrapError(400, "invalid_entity", "put entity", err)
	}

	handlerURI, resourcePath := a.resolveDispatchTarget(path)
	putReq, resource, err := tree.CreatePutRequestCAS(resourcePath, &ent, expected)
	if err != nil {
		return hash.Hash{}, WrapError(400, "invalid_request", "build put request", err)
	}

	resp, err := a.executor.ExecuteOnResource(handlerURI, "put", putReq, resource)
	if err != nil {
		return hash.Hash{}, err
	}

	// The put handler's result entity contains `{content_hash: ...}` —
	// decode it out so callers get the stored hash back per spec §3.2.
	var result struct {
		ContentHash []byte `cbor:"content_hash"`
	}
	if err := ecf.Decode(resp.Data, &result); err == nil && len(result.ContentHash) > 0 {
		if h, herr := hash.FromBytes(result.ContentHash); herr == nil {
			return h, nil
		}
	}
	return ent.ContentHash, nil
}

// PutEntity stores ent verbatim at path via the system/tree handler.
// Use this when copying or replicating an existing entity: the
// content hash is preserved because no re-encoding occurs. For
// typical writes from typed Go data, use Put.
//
// **This is `SYSTEM-DATA-EXCHANGE` §2.1's required operation** — the one
// that binds *obtained bytes* rather than *data*. §2.1 names the
// alternative as the trap in as many words: *"the ordinary
// `put(path, type, data)` shape is the one a developer reaches for and it
// is the broken one"*, because re-encoding moves the content hash, and a
// detached signature binds at a pointer derived from that hash — so a
// re-encoded entity is one **nobody wrote**. Republication MUST come
// through here.
func (a *AppPeer) PutEntity(path string, ent entity.Entity) (hash.Hash, error) {
	return a.PutEntityAs(entity.Entity{}, path, ent)
}

// PutEntityAs is [AppPeer.PutEntity] under an explicit caller capability.
// A zero capability means the executor's standing owner self-cap, which is
// what a write into our own namespace wants.
//
// **Routing is unchanged, so a peer-qualified foreign path DISPATCHES TO
// THAT PEER.** For binding bytes into our own tree under somebody else's
// namespace — which is what republication does — use
// [AppPeer.PutObtainedEntity].
func (a *AppPeer) PutEntityAs(callerCap entity.Entity, path string, ent entity.Entity) (hash.Hash, error) {
	handlerURI, resourcePath := a.resolveDispatchTarget(path)
	return a.putEntityAt(callerCap, handlerURI, resourcePath, ent)
}

// PutObtainedEntity binds ent **into this peer's own tree** at a path under
// another peer's namespace — our own copy of their subtree, never a write
// to them.
//
// ⛔ **This exists because [AppPeer.PutEntity] cannot express it, and the
// failure is one the error message actively misdirects you about.**
// `resolveDispatchTarget` routes by peer segment, so
// `PutEntity("/{author}/app/feed/entries/{hex}", …)` resolves to
// `entity://{author}/system/tree` and asks **the author** to accept a write.
// They refuse — correctly, and with `403 capability_denied` — and the
// sentence an operator reads is indistinguishable from *"that publisher
// revoked us"*, when nothing about the author is involved at all. Measured
// building the gatherer; it is `AP11`'s shape in the write direction, where
// it costs more, because a read that went the wrong way returns somebody
// else's answer and a write that goes the wrong way asks a stranger's
// permission for a local act.
//
// So the handler is pinned LOCAL and the peer-qualified path travels as the
// resource. V7 §1.4 layer 1 gives a peer full write access to its entire
// local tree, including its cached copy of another namespace; what it does
// not do is let the owner self-cap *say so* — `["*"]` is peer-local under
// §PR-8 — which is why the capability is a parameter and
// [AppPeer.MintMirrorCapability] is how you get one.
//
// The bytes are bound verbatim, so this is `SYSTEM-DATA-EXCHANGE` §2.1's
// required operation at the address §2.2 requires.
func (a *AppPeer) PutObtainedEntity(callerCap entity.Entity, path string, ent entity.Entity) (hash.Hash, error) {
	if !strings.HasPrefix(path, "/") {
		return hash.Hash{}, NewError(400, "invalid_request",
			"an obtained entity is bound at a peer-qualified path (/{peer}/…); "+
				path+" names no namespace, so there is nothing to distinguish it from our own")
	}
	return a.putEntityAt(callerCap, "system/tree", path, ent)
}

// GetObtainedEntity reads the entity bound at an absolute, peer-qualified
// path **in the named serving peer's view** — *"what does B hold about A's
// namespace"* — and is the read twin of [AppPeer.PutObtainedEntity].
//
// ⛔ **[AppPeer.Get] cannot express this, and the way it fails is silent
// rather than loud.** `resolveDispatchTarget` routes by peer segment, so
// `Get("/{A}/system/signature/{hex}")` dispatches to **A** however firmly
// the caller meant *"ask B"*. On a republication road A is a peer the
// reader has never spoken to and must not have to: the whole proposition
// of a mirror is that the evidence survives detachment from its author.
// The read silently goes to the wrong party and comes back
// *"unreachable"*, which reads as the mirror being incomplete when the
// mirror is holding exactly the right bytes.
//
// **The handler URI names WHO YOU ASK; the resource names WHAT YOU ASK
// ABOUT** (`ENTITY-CORE-PROTOCOL` §1.4, whose cross-peer worked example is
// this operation in both directions). They are two separate fields of the
// same EXECUTE, so nothing new is needed to say it — which is why this is a
// constructor of the right message and not a new road.
//
// The path travels **verbatim**. §1.4 makes re-qualifying an
// already-absolute path a MUST NOT and names the class it belongs to —
// *"the single most-recurring cross-impl bug class"*, with the corrupt
// `/{local}//{other}/…` double segment as its signature. An inbound EXECUTE
// is never re-routed (§6.5 canonicalizes before handler resolution), so the
// serving peer answers out of its own view, definitionally.
//
// The authority is the serving peer's to decide and is expressed in the
// grant they wrote: `/{A}/system/signature/*` is the named-author form and
// `/*/system/signature/*` the all-authors one. A **bare** `system/…`
// pattern is peer-relative under §PR-8 and canonicalizes to the granter's
// own namespace, so it does not reach a foreign one — the difference is a
// leading slash, and it is the difference between a grant that works and
// one that silently covers nothing.
func (a *AppPeer) GetObtainedEntity(servingPeer, path string) (entity.Entity, bool, error) {
	if !strings.HasPrefix(path, "/") {
		return entity.Entity{}, false, NewError(400, "invalid_request",
			"an obtained entity is read at a peer-qualified path (/{peer}/…); "+path+
				" names no namespace, so there is nothing to distinguish it from the serving peer's own")
	}
	handlerURI := "system/tree"
	if servingPeer != "" && servingPeer != a.PeerID() {
		handlerURI = "entity://" + servingPeer + "/system/tree"
	}

	getReq, resource, err := tree.CreateGetRequest(path, "entity")
	if err != nil {
		return entity.Entity{}, false, WrapError(400, "invalid_request", "build get request", err)
	}
	resp, err := a.executor.ExecuteOnResource(handlerURI, "get", getReq, resource)
	if err != nil {
		if IsNotFound(err) {
			return entity.Entity{}, false, nil
		}
		return entity.Entity{}, false, err
	}
	return resp.Entity(), true, nil
}

func (a *AppPeer) putEntityAt(callerCap entity.Entity, handlerURI, resourcePath string, ent entity.Entity) (hash.Hash, error) {
	putReq, resource, err := tree.CreatePutRequest(resourcePath, &ent)
	if err != nil {
		return hash.Hash{}, WrapError(400, "invalid_request", "build put request", err)
	}
	resp, err := a.executor.executeAs(callerCap, handlerURI, "put", putReq, resource)
	if err != nil {
		return hash.Hash{}, err
	}

	var result struct {
		ContentHash []byte `cbor:"content_hash"`
	}
	if err := ecf.Decode(resp.Data, &result); err == nil && len(result.ContentHash) > 0 {
		if h, herr := hash.FromBytes(result.ContentHash); herr == nil {
			return h, nil
		}
	}
	return ent.ContentHash, nil
}

// Has reports whether path is currently bound. Wraps a dispatched
// get with mode=hash per SDK-OPERATIONS §3.5 ("MAY implement as
// get(path) != null"). Returns false on 404, propagates other errors.
func (a *AppPeer) Has(path string) (bool, error) {
	handlerURI, resourcePath := a.resolveDispatchTarget(path)
	getReq, resource, err := tree.CreateGetRequest(resourcePath, "hash")
	if err != nil {
		return false, WrapError(400, "invalid_request", "build get request", err)
	}
	_, err = a.executor.ExecuteOnResource(handlerURI, "get", getReq, resource)
	if err != nil {
		if IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Remove unbinds path via the system/tree handler. Implemented as a
// dispatched put with an empty entity payload — the tree handler
// treats that as an unbind (core/tree/handler.go handlePut).
//
// Returns a 404 SDK Error when path is not bound. Per SDK-OPERATIONS
// §3.4 implementations MAY silently succeed on 404; callers that want
// that behavior should check IsNotFound and discard.
func (a *AppPeer) Remove(path string) error {
	handlerURI, resourcePath := a.resolveDispatchTarget(path)
	putReq, resource, err := tree.CreatePutRequest(resourcePath, nil)
	if err != nil {
		return WrapError(400, "invalid_request", "build put request", err)
	}
	_, err = a.executor.ExecuteOnResource(handlerURI, "put", putReq, resource)
	return err
}

// Entry is a single row returned by List. Matches SDK-OPERATIONS §3.3.
type Entry struct {
	Name        string
	Path        string
	ContentHash hash.Hash
	HasChildren bool
}

// List returns the direct children of prefix via a dispatched trailing-
// slash get (core routes that to handleListing). Rows are sorted by
// name. SDK-OPERATIONS §3.3.
func (a *AppPeer) List(prefix string) ([]Entry, error) {
	return a.ListContext(context.Background(), prefix)
}

// ListContext is [AppPeer.List] carrying the caller's context into the
// dispatch. See [AppPeer.GetContext] for what that is for — a walk is
// the other half of a pass, and a pass restricted at its reads and not
// at its listing is not restricted.
func (a *AppPeer) ListContext(ctx context.Context, prefix string) ([]Entry, error) {
	handlerURI, resourcePath := a.resolveDispatchTarget(prefix)
	listingPath := resourcePath
	if listingPath != "" && !strings.HasSuffix(listingPath, "/") {
		listingPath += "/"
	}

	getReq, resource, err := tree.CreateGetRequest(listingPath, "entity")
	if err != nil {
		return nil, WrapError(400, "invalid_request", "build list request", err)
	}
	resp, err := a.executor.ExecuteOnResourceContext(ctx, handlerURI, "get", getReq, resource)
	if err != nil {
		return nil, err
	}

	// Decode directly into a typed shape. The wire form is
	// map[name]{hash, has_children}; the SDK surfaces it as typed
	// Entry rows with Name/Path/ContentHash/HasChildren.
	type wireEntry struct {
		Hash        []byte `cbor:"hash"`
		HasChildren bool   `cbor:"has_children"`
	}
	var decoded struct {
		Path    string               `cbor:"path"`
		Entries map[string]wireEntry `cbor:"entries"`
	}
	if err := ecf.Decode(resp.Data, &decoded); err != nil {
		return nil, WrapError(500, "decode_failed", "decode listing", err)
	}

	names := make([]string, 0, len(decoded.Entries))
	for name := range decoded.Entries {
		names = append(names, name)
	}
	sort.Strings(names)

	pathPrefix := strings.TrimSuffix(prefix, "/")
	rows := make([]Entry, 0, len(names))
	for _, name := range names {
		we := decoded.Entries[name]
		var h hash.Hash
		if len(we.Hash) > 0 {
			if parsed, herr := hash.FromBytes(we.Hash); herr == nil {
				h = parsed
			}
		}
		full := name
		if pathPrefix != "" {
			full = pathPrefix + "/" + name
		}
		rows = append(rows, Entry{
			Name:        name,
			Path:        full,
			ContentHash: h,
			HasChildren: we.HasChildren,
		})
	}
	return rows, nil
}

// Snapshot captures the tree under prefix as a content-addressed Merkle
// trie, persists the snapshot envelope entity, and returns its content
// hash — the handle Diff / Merge accept. SDK-OPERATIONS §3.6.
//
// The core handler computes the trie root but intentionally does not
// persist the wrapping snapshot entity (callers that want to transmit
// it via an Extract envelope, for example, may not want it in the
// local store). The SDK persists by default so the typical
// Snapshot→Diff flow composes without the caller managing entity
// lifecycle.
func (a *AppPeer) Snapshot(prefix string) (hash.Hash, error) {
	reqEntity, err := types.SnapshotRequestData{Prefix: prefix}.ToEntity()
	if err != nil {
		return hash.Hash{}, WrapError(400, "invalid_request", "build snapshot request", err)
	}
	resp, err := a.executor.ExecuteWithParams("system/tree", "snapshot", reqEntity)
	if err != nil {
		return hash.Hash{}, err
	}
	h, perr := a.peer.Store().Put(resp.Entity())
	if perr != nil {
		return hash.Hash{}, WrapError(500, "store_failed", "persist snapshot entity", perr)
	}
	return h, nil
}

// Diff returns the structural difference between two snapshot roots.
// SDK-OPERATIONS §3.7.
//
// ⛔ **`prefix` names the anchor, and under the core's hash rule a
// snapshot NOT supplied in the request is admitted only as the current
// snapshot of a prefix the caller may `get` under.** The arm that
// admitted an arbitrary older snapshot by hash is withdrawn: *no peer
// can tell an old root of your prefix from a root of anyone else's.*
//
// ⚠ **This comment used to say the local case hides the rule. It does
// not, and believing it cost a session.** The claim was that with no
// caller capability the handler skips admission, so any two held
// snapshots diff fine (`core/tree/operations.go`, the `!capScoped(hctx)`
// arm, which reads the raw store). That arm exists — **and this SDK
// never reaches it.** `PeerOwnAct` is `CallerCapability.IsZero() &&
// Origin == OriginPeer`, and an L1 dispatch from here presents a
// capability, so even a same-process call takes the **cap-scoped** arm
// and is held to the full cross-peer admission rule. Measured, not read:
// when the trie nodes went unsupplied the answer was `502
// incomplete_walk`, which only that arm can produce.
//
// So `prefix` is not a no-op locally, and the inversion is the lesson —
// *a local test here is evidence about the cross-peer road, which is
// why it was the thing that caught this.*
//
// For a diff *between* two historical versions, this is the wrong
// operation: REVISION `diff` takes a prefix and two version hashes and
// keeps that arm ([RevisionClient.Diff]). That is the road every
// production caller here already takes.
func (a *AppPeer) Diff(prefix string, base, target hash.Hash) (types.DiffData, error) {
	reqEntity, err := types.DiffRequestData{Prefix: prefix, Base: base, Target: target}.ToEntity()
	if err != nil {
		return types.DiffData{}, WrapError(400, "invalid_request", "build diff request", err)
	}

	// ⭐ **Carry the snapshots we name.** `admit` takes a snapshot either
	// SUPPLIED in this request or as the prefix's CURRENT snapshot, so a
	// historical `base` — which is the normal case, since you diff where
	// you were against where you are — is admitted by supplying it and
	// by nothing else. [AppPeer.Snapshot] persisted both entities, so
	// this peer has them; naming them and leaving them behind is what
	// produced `404 snapshot_not_found` for a snapshot sitting in our own
	// store.
	//
	// This is the **third** place in this SDK where the same rule bit:
	// the continuation's `dispatch_capability`, REVISION `find-ancestor`'s
	// prefix, and here. The rule generalizes past any one of them —
	// *a hash the caller names is authority to nothing* — so the shape to
	// look for is **a request that names a hash and carries nothing**.
	//
	// ⭐⭐ **And the snapshot record is not the snapshot.** It is 41 bytes
	// naming a trie root (`{root: <hash>}`), so supplying it and stopping
	// there leaves the walk one hop short: the root it declares is held
	// by this peer and *held is not admitted* (A-67 DRAFT 3 Am. 1 §13.1 —
	// a non-current snapshot named by hash alone is not admitted; it
	// rides with its trie). The walk then answers **502 incomplete_walk**
	// naming the trie root, `declared_by` the snapshot record — which is
	// precisely how this read: an error that names two hashes we hold.
	// go's own validator carries the same set for the same reason
	// (`cmd/internal/validate/tree_operations.go`, `snap_before_nodes`).
	// So: carry each named snapshot's node closure, best effort over what
	// we actually hold.
	included := make(map[hash.Hash]entity.Entity, 2)
	cs := a.peer.Store()
	for _, h := range []hash.Hash{base, target} {
		if h.IsZero() {
			continue
		}
		ent, ok := cs.Get(h)
		if !ok {
			continue
		}
		included[h] = ent
		var snap types.SnapshotData
		if err := ecf.Decode(ent.Data, &snap); err != nil || snap.Root.IsZero() {
			continue
		}
		for nodeHash := range tree.CollectNodeClosure(cs, snap.Root) {
			if nodeEnt, held := cs.Get(nodeHash); held {
				included[nodeHash] = nodeEnt
			}
		}
	}

	resp, err := a.executor.ExecuteWithIncluded("system/tree", "diff", reqEntity, nil, included)
	if err != nil {
		return types.DiffData{}, err
	}
	diff, derr := types.DiffDataFromEntity(resp.Entity())
	if derr != nil {
		return types.DiffData{}, WrapError(500, "decode_failed", "decode diff", derr)
	}
	return diff, nil
}

// Merge applies source onto the target tree using the supplied strategy.
// SDK-OPERATIONS §3.8. Callers build MergeRequestData directly so the
// full set of merge knobs (strategy, dry_run, source/target prefix,
// envelope ingest) remains available without wrapping every field.
func (a *AppPeer) Merge(req types.MergeRequestData) (types.MergeResultData, error) {
	reqEntity, err := req.ToEntity()
	if err != nil {
		return types.MergeResultData{}, WrapError(400, "invalid_request", "build merge request", err)
	}
	resp, err := a.executor.ExecuteWithParams("system/tree", "merge", reqEntity)
	if err != nil {
		return types.MergeResultData{}, err
	}
	result, derr := types.MergeResultDataFromEntity(resp.Entity())
	if derr != nil {
		return types.MergeResultData{}, WrapError(500, "decode_failed", "decode merge result", derr)
	}
	return result, nil
}

// Extract returns a portable envelope of the tree under prefix from the
// given snapshot. SDK-OPERATIONS §3.9.
func (a *AppPeer) Extract(snapshot hash.Hash, prefix string, paths []string) (entity.Entity, error) {
	reqEntity, err := types.ExtractRequestData{Prefix: prefix, Paths: paths}.ToEntity()
	if err != nil {
		return entity.Entity{}, WrapError(400, "invalid_request", "build extract request", err)
	}
	resp, err := a.executor.ExecuteWithParams("system/tree", "extract", reqEntity)
	if err != nil {
		return entity.Entity{}, err
	}
	return resp.Entity(), nil
}
