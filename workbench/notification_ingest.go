package workbench

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"github.com/fxamacker/cbor/v2"
)

const NotificationIngestPattern = "workbench/ingest-from-notification"

// NotificationIngestPatternDoc is the URI prefix where the workbench's
// notification-ingest handler registers. Phase E mount verbs
// subscribe their tree-event notifications to this URI; the handler
// does the full notification → FileData read → transform → tree
// bind pipeline in one step.
//
// **Why this exists.** The Phase E ingest chain as originally
// designed is a 3-step continuation chain:
//
//	subscription → local/files:read → workbench/ingest-transform → system/tree:put
//
// **Reckoning.** The original docstring claimed this
// handler existed because `resource_extract` "doesn't exist in
// today's continuation schema." That claim was wrong:
// EXTENSION-CONTINUATION v1.7+ ships `resource_extract` /
// `target_extract` / `operation_extract`, and entity-core-go has
// them fully wired (`core/types/continuation.go:30-32`,
// `ext/continuation/handler.go:377-379`).
//
// **What survives the reckoning.** Even with `resource_extract`
// available, decomposing this into the 3-step chain is harder than
// expected for two specific reasons:
//
//  1. **URI normalization.** The subscription notification's URI
//     is qualified (`/{peerID}/local/files/{root}/{relpath}`).
//     `system/tree:get` wants an unqualified tree path.
//     `resource_extract` is dotted-path navigation, not string
//     manipulation — it can't strip the `/{peerID}/` prefix from
//     a qualified URI.
//  2. **Target path computation.** Step 3's `system/tree:put`
//     needs target = `{target_prefix} + {relpath_within_source}`.
//     The target_prefix is per-mount (static at install); the
//     relpath has to be derived from the source URI. Computing
//     that requires either a chain step that handles string
//     transforms (which continuations don't), or threading both
//     prefixes through `Params` and into the transform handler's
//     output.
//
// So the single-handler shape IS load-bearing here — not because
// `resource_extract` is missing, but because chain primitives can't
// express URI normalization without an extra "string-transform"
// step or a workbench-side helper.
//
// **Feedback for T1.4** (continuation programming guide): the
// guide should call out URI-normalization-in-chains as a known
// limitation, with the recommendation "collapse to a single
// handler when the source/target shapes need string-level
// reshaping, not just field extraction."
//
// **Capability surface.** The handler uses its internal scope grant
// for system/tree:get + system/tree:put on the configured prefixes.
// The user-facing capability for invoking this handler still passes
// through the chain dispatch_capability that the mount verb mints —
// nothing about Q2 weakens the capability guarantees, which is the
// load-bearing security property. (The user's point: "the
// Capability Grant should be the limiting factor, not transforms."
// Confirmed — transforms aren't a security boundary, and we
// shouldn't be designing them as if they were.)
//
// **State.** The handler holds a map of source-prefix →
// target-prefix mappings, populated via `RegisterMount` at mount
// time. Lookup at receive time matches the notification's URI
// against registered source prefixes (longest-prefix wins). For a
// single-process peer with a handful of mounts this is fine. A
// production-scale variant would persist the mapping in the tree
// and rebuild on startup — the existing `system/config/local/files/*`
// namespace already has the data; we'd just need to load it.
type NotificationIngestHandler struct {
	mu       sync.RWMutex
	mounts   map[string]mountState // source prefix → mount config (target + dynamic filter)
	lfHelper *localfiles.Handler
}

// mountState bundles a registered mount's target prefix with any
// runtime-adjusted Include/Exclude glob filters (Phase E v2 §7.3
// workbench-application layer; localfiles' own watcher filter is
// orthogonal and persists until the next peer restart).
type mountState struct {
	target  string
	include []string
	exclude []string
}

// NewNotificationIngestHandler returns a new handler. The
// localfiles handler ref is captured so the ingest handler can
// share its root-mapping convention (path normalization,
// case-folding, etc.) — today we don't actually use it for
// resolution since the FileData is already in the tree, but the
// reference is held in case future iterations need fs path
// validation.
func NewNotificationIngestHandler(lf *localfiles.Handler) *NotificationIngestHandler {
	return &NotificationIngestHandler{
		mounts:   make(map[string]mountState),
		lfHelper: lf,
	}
}

// RegisterMount associates a source prefix in the local-files
// namespace with a target prefix in the workbench's revision-
// tracked namespace. Called by the mount verb after AddRoot. Both
// prefixes are normalized to end with "/". Initial filters are
// empty (all files pass); use SetMountFilters to adjust at runtime.
func (h *NotificationIngestHandler) RegisterMount(sourcePrefix, targetPrefix string) {
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}
	if !strings.HasSuffix(targetPrefix, "/") {
		targetPrefix += "/"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	// Preserve any existing filters on the mount; RegisterMount is
	// called from both fresh-mount and restart-restore paths.
	prev := h.mounts[sourcePrefix]
	h.mounts[sourcePrefix] = mountState{
		target:  targetPrefix,
		include: prev.include,
		exclude: prev.exclude,
	}
}

// SetMountFilters replaces the workbench-application filter for a
// registered mount. Patterns use filepath.Match glob syntax (matched
// against the basename, mirroring localfiles' own filter semantics).
// `include` empty = pass everything; non-empty = at least one match
// required. `exclude` always wins. Returns false if no mount is
// registered for the source prefix.
//
// Note (Phase E v2 §7.3): localfiles' own watcher filter is NOT
// reconfigured by this call — the watcher will still emit FileData
// entities for non-matching files. The workbench filter suppresses
// only the workbench-owned doc/markdown-file cascade at the target
// prefix. Operators tightening filters should run `mount sweep` to
// clean up source-prefix residue. Full runtime reconfiguration
// requires the core-go UpdateRootFilters API.
func (h *NotificationIngestHandler) SetMountFilters(sourcePrefix string, include, exclude []string) bool {
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ms, ok := h.mounts[sourcePrefix]
	if !ok {
		return false
	}
	ms.include = append([]string(nil), include...)
	ms.exclude = append([]string(nil), exclude...)
	h.mounts[sourcePrefix] = ms
	return true
}

// MountFilters returns the current filter for a mount, or empty
// slices if none. For operator inspection / shell display.
func (h *NotificationIngestHandler) MountFilters(sourcePrefix string) (include, exclude []string, ok bool) {
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	ms, ok := h.mounts[sourcePrefix]
	if !ok {
		return nil, nil, false
	}
	return append([]string(nil), ms.include...), append([]string(nil), ms.exclude...), true
}

// UnregisterMount removes a source-prefix mapping. Used by unmount.
func (h *NotificationIngestHandler) UnregisterMount(sourcePrefix string) {
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.mounts, sourcePrefix)
}

func (h *NotificationIngestHandler) Name() string { return "workbench-notification-ingest" }

// Manifest declares the handler + its internal scope. The internal
// scope grants the handler authority to read entities under the
// local-files namespace and bind doc/markdown-file entities at the
// per-mount target prefixes. The grant scope is broad
// (`local/files/*` for reads, `*` for puts) because the mount set
// is dynamic — narrowing happens via the workbench's mount-verb
// cap minting, not via the handler's internal scope.
func (h *NotificationIngestHandler) Manifest() types.HandlerManifestData {
	return types.HandlerManifestData{
		Pattern: NotificationIngestPattern,
		Name:    "workbench-notification-ingest",
		Operations: map[string]types.HandlerOperationSpec{
			"receive": {InputType: "primitive/any"},
		},
		InternalScope: []types.GrantEntry{
			{
				Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
				Operations: types.CapabilityScope{Include: []string{"get", "put"}},
				Resources:  types.CapabilityScope{Include: []string{"*"}},
			},
		},
	}
}

// Handle accepts subscription-delivered notifications and runs the
// ingest pipeline. Operation MUST be "receive"; other ops 400.
func (h *NotificationIngestHandler) Handle(_ context.Context, req *handler.Request) (*handler.Response, error) {
	if req.Operation != "receive" {
		return handler.NewErrorResponse(501, "unsupported_operation",
			fmt.Sprintf("notification-ingest does not support operation %q", req.Operation))
	}
	hctx := req.Context
	if hctx == nil || hctx.Store == nil || hctx.LocationIndex == nil {
		return handler.NewErrorResponse(500, "internal_error",
			"notification-ingest requires store + location index")
	}

	// The subscription engine delivers a `system/subscription/notification`
	// entity wrapped in a `system/inbox/delivery`. Unwrap to
	// get the notification.
	notifEnt := req.Params
	if notifEnt.Type == types.TypeInboxDelivery {
		delivery, err := types.InboxDeliveryDataFromEntity(notifEnt)
		if err != nil {
			return handler.NewErrorResponse(400, "decode_delivery",
				"decode inbox delivery: "+err.Error())
		}
		// The delivery's Result is the original notification entity's data;
		// the wrapping entity type isn't preserved across the delivery wrap,
		// so reconstruct from the raw data.
		inner := entity.Entity{Type: types.TypeSubscriptionNotification, Data: delivery.Result}
		notifEnt = inner
	}
	if notifEnt.Type != types.TypeSubscriptionNotification {
		return handler.NewErrorResponse(400, "wrong_input_type",
			"expected "+types.TypeSubscriptionNotification+", got "+notifEnt.Type)
	}
	notif, err := types.SubscriptionNotificationDataFromEntity(notifEnt)
	if err != nil {
		return handler.NewErrorResponse(400, "decode_notification",
			"decode notification: "+err.Error())
	}

	// ⛔ **THIS HANDLER IS A LOCAL CASCADE STEP AND ONLY A LOCAL ONE.**
	//
	// Its subscription is made on this peer's OWN tree —
	// `SubscribeRawAt(localID, …)` in `mount_op.go` — so every legitimate
	// delivery here is local→local and `hctx.Author` is this peer. Said
	// as a refusal rather than left as a property of the caller, because
	// everything below routes on `notif.URI`, which is a value the
	// DELIVERING peer composes: a remote peer holding a grant on this
	// pattern (nothing we write issues one; `OpenAccessGrants` and a
	// `default` catch-all policy row both do) could otherwise name any
	// registered mount's prefix and have a file written to, or deleted
	// from, the operator's disk.
	//
	// It is the sibling of the defect fixed in `blob_resolve.go` on
	// 2026-11-19, and the difference is only that nothing in the shipped
	// grant set made this one reachable. **A handler whose effect depends
	// on a field of the request must establish who supplied the field —
	// a capability check authorizes the CALL and never the CONTENTS.**
	if hctx.Author != hctx.LocalPeerID {
		return handler.NewErrorResponse(403, "not_a_local_cascade",
			fmt.Sprintf("notification-ingest accepts deliveries from this peer only: it routes "+
				"on the path carried by the notification, and the mounts it routes into are "+
				"the operator's own directories (author %s, local %s)",
				hctx.Author, hctx.LocalPeerID))
	}

	// notif.URI is the qualified path that changed:
	//   /{peerID}/local/files/{root}/{relpath}
	// Strip the peer-id prefix so we can match against our mounts'
	// source prefix (which is relative — `local/files/{root}/`).
	relativeURI := stripPeerIDPrefix(notif.URI)

	// Find the matching mount (longest source-prefix match).
	h.mu.RLock()
	var sourcePrefix, targetPrefix string
	var include, exclude []string
	for sp, ms := range h.mounts {
		if strings.HasPrefix(relativeURI, sp) && len(sp) > len(sourcePrefix) {
			sourcePrefix, targetPrefix = sp, ms.target
			include, exclude = ms.include, ms.exclude
		}
	}
	h.mu.RUnlock()
	if sourcePrefix == "" {
		return handler.NewErrorResponse(404, "no_mount_for_uri",
			"no registered mount matches "+notif.URI)
	}
	relPath := strings.TrimPrefix(relativeURI, sourcePrefix)
	targetPath := targetPrefix + relPath

	// Phase E v2 §7.3 — workbench-application dynamic filter. Skip
	// non-matching files (relpath basename matched against the
	// mount's runtime include/exclude). Note this only suppresses
	// the doc/markdown-file cascade; the localfiles watcher still
	// produces FileData entities at the source prefix (full runtime
	// reconfiguration needs the core-go UpdateRootFilters API).
	if !passesMountFilter(relPath, include, exclude) {
		resultRaw, _ := ecf.Encode(map[string]interface{}{
			"skipped": true,
			"reason":  "filtered_out",
			"path":    relPath,
		})
		resultEnt, _ := entity.NewEntity("workbench/ingest-from-notification/result", cbor.RawMessage(resultRaw))
		// On a filter change, files already bound at the target
		// stay bound until the operator runs `mount sweep <root>`
		// (sweep cross-references against the live fs filter set).
		return &handler.Response{Status: 200, Result: resultEnt}, nil
	}

	// Deletion branch. Workbench-application cascade: when the source
	// FileData is removed (DOMAIN-LOCAL-FILES §5.2/§5.4 reverse_delete
	// or watcher fs-unlink TreeRemove), remove the workbench-owned
	// doc/markdown-file at archives/notes/. The target namespace is
	// workbench-internal — the cascade is an application convention,
	// not a spec'd behavior. notif.Event values follow EXTENSION-
	// SUBSCRIPTION ("created" / "updated" / "deleted").
	if notif.Event == "deleted" {
		// ⛔ **`deleted: true` is a claim, and it used to be unconditional.**
		// This cascade is the workbench-owned half of a delete that
		// originated at someone else's peer, so the only record that the
		// local copy went away is this result. `TreeRemove` discarded its
		// outcome here until core-go gave it an error channel (their
		// `A-G1`), which meant a storage failure left the doc still bound,
		// still listed, and still openable — while the result said it was
		// gone and the status said 200. In a sync context, *already gone*
		// is what a peer records as converged, and converging on a delete
		// that did not happen is the one outcome worth a refusal.
		if _, _, _, err := hctx.TreeRemove(targetPath, "receive"); err != nil {
			return handler.NewErrorResponse(500, "storage_error",
				"could not unbind "+targetPath+", the local copy is still bound: "+err.Error())
		}
		resultRaw, _ := ecf.Encode(map[string]interface{}{
			"deleted":     true,
			"target_path": targetPath,
		})
		resultEnt, _ := entity.NewEntity("workbench/ingest-from-notification/result", cbor.RawMessage(resultRaw))
		return &handler.Response{Status: 200, Result: resultEnt}, nil
	}

	// Look up the FileData entity at the source path. The localfiles
	// watcher already wrote it there — we read directly from the
	// tree, no need to dispatch local/files:read.
	hashBound, ok := hctx.LocationIndex.Get(relativeURI)
	if !ok {
		return handler.NewErrorResponse(404, "source_not_bound",
			"FileData not bound at "+relativeURI+" (watcher may have removed it)")
	}
	fileEnt, ok := hctx.Store.Get(hashBound)
	if !ok {
		return handler.NewErrorResponse(500, "store_get_failed",
			"FileData entity not in store for hash "+hashBound.String())
	}
	// The watcher binds `app/files/file` since L-1, so this reads either
	// tag — it is a BINDING we are looking at, not a read result.
	if !IsBoundFileType(fileEnt.Type) {
		return handler.NewErrorResponse(409, "wrong_source_type",
			"source entity at "+relativeURI+" is "+fileEnt.Type+", expected "+BoundFileTypes)
	}
	file, ok := BoundFileRecord(fileEnt)
	if !ok {
		return handler.NewErrorResponse(500, "decode_filedata",
			"decode the file record bound at "+relativeURI+" (type "+fileEnt.Type+")")
	}

	// Type discrimination by extension, through the registry in
	// doc_types.go. EVERY admitted file now becomes a typed document —
	// markdown, text, code, image, or the honest `doc/binary-file`
	// fallthrough. Before the registry this branch was
	// `if !isMarkdownPath { return skipped/type_not_handled }`, which
	// meant a mount of anything but markdown wrote a full source layer
	// and not one openable document, and said so nowhere an operator
	// could see it.
	//
	// The classification is by name alone and never by content. Reading
	// a 4 GB video's first chunk to learn what its extension already
	// said is a cost with no answer at the end of it.
	class := ClassifyDocPath(relPath)

	// Build the document entity. file.Content is passed through as a
	// hash ref into system/content/blob (DOMAIN-LOCAL-FILES v1.3 §2.1
	// shape) for every kind, so arbitrarily large files round-trip
	// without in-memory materialization.
	//
	// A missing blob is a partial-sync condition; surface 503 so the
	// subscription chain retries on the next sync event. The two
	// branches below differ ONLY in how much they have to read to
	// establish that: a textual kind needs the first chunk anyway (for
	// the title), a non-textual kind needs nothing but presence, and
	// paying the chunk decode to answer a question `Has` answers is how
	// an image mount becomes slower than the video it is ingesting.
	var title string
	if class.Textual {
		firstChunk, blobPresent, err := LoadMarkdownFirstChunk(hctx.Store, file.Content)
		if err != nil {
			return handler.NewErrorResponse(500, "first_chunk_failed",
				"load first chunk for "+file.Content.String()+": "+err.Error())
		}
		if !blobPresent {
			// L12 canonical name (Amendment 2 of v1.3). See parallel comment
			// in workbench/ingest_transform.go.
			return handler.NewErrorResponse(503, "blob_pending_sync",
				"blob "+file.Content.String()+" not yet in local content store")
		}
		// Only markdown carries a heading worth reading a title out of.
		// Doing the heading scan on a .go or a .csv would produce a
		// title from a comment line, which is a plausible-looking wrong
		// answer — the worst kind for a label nobody re-checks.
		if class.IsMarkdown() {
			title = extractFirstHeading(string(firstChunk))
		}
	} else if !hctx.Store.Has(file.Content) {
		return handler.NewErrorResponse(503, "blob_pending_sync",
			"blob "+file.Content.String()+" not yet in local content store")
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath))
	}

	// ⚠ **The size comes from the record where the record has one, and
	// from the blob where it does not.** A FILES Amendment 14 bundle
	// entry carries no `size` (§2), and a mounted path binds exactly
	// that — so reading `file.Size` alone wrote `size: 0` into every
	// document ingested from a mount, and a 20 MiB file listed as 0
	// bytes. The blob is the authority the amendment points at
	// (`ext/filebundle` package doc: *a file's size is its blob's
	// `total_size`*), and both arms below have already established the
	// blob is present, so this costs one store `Get` of a record we are
	// about to reference anyway and never reassembles a chunk.
	//
	// A blob that decodes to a genuine zero and an absent field are the
	// same value here, which is correct: an empty file IS zero bytes.
	size := int64(file.Size)
	if size == 0 {
		if total, present, sizeErr := BlobTotalSize(hctx.Store, file.Content); sizeErr != nil {
			return handler.NewErrorResponse(500, "blob_size_failed",
				"read total_size for "+file.Content.String()+": "+sizeErr.Error())
		} else if present {
			size = int64(total)
		}
	}

	// Markdown keeps MarkdownFileData verbatim so its entity bytes — and
	// therefore its hash, its tree binding and its revision history —
	// are untouched by the registry existing. See doc_file_data.go.
	var mdEnt entity.Entity
	if class.IsMarkdown() {
		mdEnt, err = MarkdownFileData{
			Path:    relPath,
			Title:   title,
			Content: file.Content,
			Size:    size,
		}.ToEntity()
	} else {
		mediaType := class.MediaType
		// The watcher saw the file; we saw its name. Where it recorded a
		// media type, that is the better evidence and it wins.
		if file.MediaType != nil && *file.MediaType != "" {
			mediaType = *file.MediaType
		}
		mdEnt, err = DocFileData{
			Path:      relPath,
			Title:     title,
			Content:   file.Content,
			Size:      size,
			MediaType: mediaType,
			Language:  class.Language,
			Kind:      string(class.Kind),
		}.ToEntityOfType(class.EntityType)
	}
	if err != nil {
		return handler.NewErrorResponse(500, "build_entity",
			"build "+class.EntityType+": "+err.Error())
	}

	// Compute the target tree path and bind. targetPath was already
	// computed at the top of Handle (shared with the deletion branch).
	mdHash, err := hctx.Store.Put(mdEnt)
	if err != nil {
		return handler.NewErrorResponse(500, "store_put",
			"persist doc/markdown-file: "+err.Error())
	}
	hctx.TreeSet(targetPath, mdHash, "receive")

	// Result entity is just an acknowledgement — the subscription
	// engine doesn't consume it, but it shows up in traces. entity_type
	// is carried because a trace over a mixed mount is otherwise a list
	// of paths with no indication of what each one became, and "what did
	// this file turn into" is the first question asked of it.
	resultRaw, _ := ecf.Encode(map[string]interface{}{
		"target_path":  targetPath,
		"content_hash": mdHash.Bytes(),
		"entity_type":  class.EntityType,
	})
	resultEnt, _ := entity.NewEntity("workbench/ingest-from-notification/result", cbor.RawMessage(resultRaw))
	return &handler.Response{Status: 200, Result: resultEnt}, nil
}

// isMarkdownPath returns true when the path classifies as markdown.
//
// It used to own the extension list; the registry owns it now, and this
// is a one-line delegation kept because markdown is the one kind with
// behavior of its own at three call sites (heading-derived title, the
// MarkdownFileData shape, MarkdownFilesModel's type filter) and reading
// `ClassifyDocPath(p).IsMarkdown()` at each of them says less. The test
// that pins its answers now pins the registry's.
func isMarkdownPath(path string) bool {
	return ClassifyDocPath(path).IsMarkdown()
}

// passesMountFilter applies the runtime include/exclude filter (§7.3)
// to a relpath. Patterns are matched against the basename via
// filepath.Match (same semantics as localfiles' own filter at
// config.go:135-148). Empty include = no positive filter; non-empty
// include requires at least one match. Empty exclude = no negative
// filter; any exclude match rejects.
func passesMountFilter(relPath string, include, exclude []string) bool {
	name := filepath.Base(relPath)
	for _, p := range exclude {
		if matched, _ := filepath.Match(p, name); matched {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, p := range include {
		if matched, _ := filepath.Match(p, name); matched {
			return true
		}
	}
	return false
}

// stripPeerIDPrefix removes the leading `/{peer-id}/` from a
// qualified path. Returns the input unchanged if there's no leading
// slash or no second slash. Mirror of what the namespace machinery
// does internally — duplicated here because we don't have a public
// helper at this layer.
func stripPeerIDPrefix(qualified string) string {
	if !strings.HasPrefix(qualified, "/") {
		return qualified
	}
	rest := qualified[1:]
	i := strings.IndexByte(rest, '/')
	if i < 0 {
		return qualified
	}
	return rest[i+1:]
}
