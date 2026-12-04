package entitysdk

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
)

// HandlerSpec declares a dynamic handler's tree-visible identity plus
// its authority. It maps onto system/handler/register-request
// (V7 §3.12) and becomes a system/handler/manifest entity under the
// hood, decomposed per N5 into an interface entity (public contract)
// and a handler entity (dispatch target with the security config).
//
// Pattern is the bare pattern — no leading slash. The SDK qualifies
// it to the local peer's namespace internally.
type HandlerSpec struct {
	Pattern       string
	Name          string
	Operations    map[string]types.HandlerOperationSpec
	InternalScope []types.GrantEntry
}

// HandlerFunc is the callable body the SDK binds to a pattern when
// RegisterHandler succeeds. It runs under the same contract as a
// bootstrap handler's Handle method — receives a dispatch request,
// returns a response or an error.
type HandlerFunc func(ctx context.Context, req *handler.Request) (*handler.Response, error)

// HandlerHandle is the opaque handle returned by RegisterHandler.
// Close unregisters both the dispatch index binding and the tree
// entries in reverse order (§11.5.2). Close is idempotent; repeated
// calls are no-ops.
type HandlerHandle struct {
	pattern  string
	ap       *AppPeer
	hasGrant bool
	// grantSigPath is the binding the grant's signature was written at,
	// kept so teardown removes it with the grant rather than leaving a
	// signature bound to a capability token nothing references.
	grantSigPath string

	mu     sync.Mutex
	closed bool
}

// Pattern returns the bare pattern this handler was registered at.
func (r *HandlerHandle) Pattern() string { return r.pattern }

// Close tears down the registration per §11.5.2:
//  1. Dispatch index first — stop accepting dispatch immediately.
//  2. Tree entries in reverse write order — grant, handler, interface.
//
// Safe to call more than once. Returns nil once the teardown has run.
func (r *HandlerHandle) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.mu.Unlock()

	r.ap.peer.Registry().Unregister(r.pattern)

	// Dispatch is already stopped by Unregister, so a failed unbind here
	// is not an open door — but it IS a tree that still declares a
	// handler nothing serves, and the collision check in RegisterHandler
	// reads exactly these paths, so the pattern cannot be re-registered
	// until they are gone. Every unbind is attempted before any error is
	// returned: stopping at the first failure would strand the remaining
	// three for a reason that has nothing to do with them.
	li := r.ap.peer.LocationIndex()
	var stuck []string
	tryUnbind := func(path string) {
		if err := unbindPath(li, path); err != nil {
			stuck = append(stuck, err.Error())
		}
	}
	if r.hasGrant {
		tryUnbind("system/capability/grants/" + r.pattern)
		if r.grantSigPath != "" {
			tryUnbind(r.grantSigPath)
		}
	}
	tryUnbind(r.pattern)
	tryUnbind("system/handler/" + r.pattern)
	if len(stuck) > 0 {
		return WrapError(500, "storage_error",
			"teardown of "+r.pattern+" left tree entries bound, so the pattern "+
				"will answer 409 until they are cleared: "+strings.Join(stuck, "; "),
			fmt.Errorf("%d of the handler's bindings could not be removed", len(stuck)))
	}
	return nil
}

// unbindPath removes one binding, naming the path in any error. Shared
// by RegisterHandler's compensation ledger and HandlerHandle.Close,
// which are the same four paths in the same reverse order.
//
// The error exists because core-go gave `LocationIndex.Remove` one
// (their `A-G1`): before that, a failed unbind and an absent binding
// were both `false`, and neither this ledger nor that teardown could
// tell a rollback that worked from one that silently did nothing. An
// absent binding is still not an error here — the ledger unwinds paths
// it may not have reached, and Close runs with `hasGrant` as its only
// guard, so "nothing was bound there" is an ordinary outcome for both.
func unbindPath(li store.LocationIndex, path string) error {
	if _, _, err := li.Remove(path); err != nil {
		return fmt.Errorf("%s: %v", path, err)
	}
	return nil
}

// RegisterHandler installs a language-native handler at spec.Pattern
// per SDK-OPERATIONS §11.5. Four mutations run in order: interface
// entity → handler entity → (optional) grant entity → dispatch index.
// If any step fails the SDK compensates by removing the writes that
// succeeded, in reverse, and returns an Error.
//
// A nil InternalScope is taken literally — the handler gets a grant
// that authorizes nothing and cannot call other handlers from its body
// (§11.5.3). The SDK never silently installs a wildcard grant.
//
// A GRANT IS ALWAYS WRITTEN, and a nil scope writes an EMPTY one
// rather than none at all (0.8.3.13). §6.8's presence check makes the
// grant entity mandatory at every dispatch: absent or invalid is
// 403 permission_denied with no fall-back to the caller's capability,
// so a handler registered without one is installed dead — it resolves,
// it is in the dispatch index, and every EXECUTE against it is refused.
// §6.8 blesses the empty `grants` array for exactly this case: it is
// "the ceiling of nothing", under which the handler dispatches and
// every impure operation in its body fails its own per-op capability
// check. That is the behaviour the nil-scope promise above describes,
// expressed the way the spec now requires.
//
// The pattern in spec is authoritative. Any pattern the body might
// self-declare is ignored.
func (a *AppPeer) RegisterHandler(spec HandlerSpec, body HandlerFunc) (*HandlerHandle, error) {
	if err := validateHandlerSpec(spec); err != nil {
		return nil, err
	}
	if body == nil {
		return nil, NewError(400, "invalid_handler_spec", "body is nil")
	}

	pattern := spec.Pattern
	ifacePath := "system/handler/" + pattern
	grantPath := "system/capability/grants/" + pattern

	li := a.peer.LocationIndex()
	registry := a.peer.Registry()

	// Collision check — either side of the tree/registry pair constitutes
	// a prior registration. Silent overwrite is not permitted (§11.5.1).
	if li.Has(pattern) || li.Has(ifacePath) {
		return nil, NewError(409, "pattern_collision",
			"a handler is already declared at pattern "+pattern)
	}
	if _, exists := registry.Handlers()[pattern]; exists {
		return nil, NewError(409, "pattern_collision",
			"a handler is already registered at pattern "+pattern)
	}

	cs := a.peer.Store()
	manifest := types.HandlerManifestData{
		Pattern:       pattern,
		Name:          spec.Name,
		Operations:    spec.Operations,
		InternalScope: spec.InternalScope,
	}

	// Compensation ledger — appended to in write order, executed in
	// reverse if any subsequent write fails (§11.5.4).
	//
	// ⛔ **A compensator that fails is not a cosmetic loss, and that is
	// why these report.** Every unbind here is a rollback of a binding
	// this function just made; if one fails, the binding stays, and the
	// collision check at the top of this function then answers
	// `409 pattern_collision` for this pattern **forever** — a handler
	// that can neither be registered nor un-registered. The caller used
	// to receive only the error that triggered the rollback, which named
	// the step that failed and said nothing about what was left behind.
	// So the residue rides the returned error. This is the same lesson
	// as the three `li.Set` calls in this sequence that were unchecked
	// while every `cs.Put` beside them was: the compensator path is
	// where an unchecked store call does the most damage, because it
	// runs precisely when something has already gone wrong.
	var compensators []func() error
	compensate := func() string {
		var stuck []string
		for i := len(compensators) - 1; i >= 0; i-- {
			if err := compensators[i](); err != nil {
				stuck = append(stuck, err.Error())
			}
		}
		if len(stuck) == 0 {
			return ""
		}
		return " (rollback incomplete — still bound, so this pattern will " +
			"answer 409 until it is cleared: " + strings.Join(stuck, "; ") + ")"
	}

	// Step 1: interface entity at system/handler/{pattern}.
	ifaceEnt, err := manifest.InterfaceData().ToEntity()
	if err != nil {
		return nil, WrapError(500, "partial_registration_failure",
			"build interface entity", err)
	}
	ifaceHash, err := cs.Put(ifaceEnt)
	if err != nil {
		return nil, WrapError(500, "partial_registration_failure",
			"store interface entity", err)
	}
	if err := li.Set(ifacePath, ifaceHash); err != nil {
		residue := compensate()
		return nil, WrapError(500, "storage_error",
			"bind interface entity at "+ifacePath+residue, err)
	}
	compensators = append(compensators, func() error { return unbindPath(li, ifacePath) })

	// Step 2: handler entity at {pattern}, referencing the interface by
	// path (N2 normalization — dispatch target carries security config
	// + an interface ref; the public contract lives on the interface).
	handlerData := types.HandlerData{
		Interface:     ifacePath,
		InternalScope: spec.InternalScope,
	}
	handlerEnt, err := handlerData.ToEntity()
	if err != nil {
		residue := compensate()
		return nil, WrapError(500, "partial_registration_failure",
			"build handler entity"+residue, err)
	}
	handlerHash, err := cs.Put(handlerEnt)
	if err != nil {
		residue := compensate()
		return nil, WrapError(500, "partial_registration_failure",
			"store handler entity"+residue, err)
	}
	if err := li.Set(pattern, handlerHash); err != nil {
		residue := compensate()
		return nil, WrapError(500, "storage_error",
			"bind handler entity at "+pattern+residue, err)
	}
	compensators = append(compensators, func() error { return unbindPath(li, pattern) })

	// Step 3: grant entity at system/capability/grants/{pattern}. ALWAYS
	// written (§11.5.1; §6.8 presence, 0.8.3.13) — a declared scope is
	// minted as given, and a nil or empty one as the empty `grants`
	// array, which §6.8 defines as the valid ceiling of nothing. This
	// step used to be conditional, and a handler registered with no
	// scope therefore dispatched nowhere once the kernel made the
	// grant's presence a dispatch gate.
	capHash, err := mintHandlerGrant(a, li, cs, spec.InternalScope)
	if err != nil {
		residue := compensate()
		return nil, WrapError(500, "partial_registration_failure",
			"mint handler grant"+residue, err)
	}
	grantSigPath := types.LocalSignaturePath(capHash)
	compensators = append(compensators, func() error { return unbindPath(li, grantSigPath) })
	if err := li.Set(grantPath, capHash); err != nil {
		residue := compensate()
		return nil, WrapError(500, "storage_error",
			"bind handler grant at "+grantPath+residue, err)
	}
	compensators = append(compensators, func() error { return unbindPath(li, grantPath) })

	// Step 4: dispatch index. Registry.Register cannot fail in the
	// current core, but we still sequence it last so tree state is
	// never ahead of the dispatch binding on a partial failure.
	registry.Register(pattern, &dynamicHandler{name: spec.Name, body: body})

	return &HandlerHandle{
		pattern:      pattern,
		ap:           a,
		hasGrant:     true,
		grantSigPath: grantSigPath,
	}, nil
}

// validateHandlerSpec enforces the minimum shape spec §11.5 requires.
// Empty pattern, leading slash, and empty operations list are all 400s.
func validateHandlerSpec(spec HandlerSpec) error {
	if spec.Pattern == "" {
		return NewError(400, "invalid_handler_spec", "pattern is empty")
	}
	if strings.HasPrefix(spec.Pattern, "/") {
		return NewError(400, "invalid_handler_spec",
			"pattern must be bare (no leading slash)")
	}
	if len(spec.Operations) == 0 {
		return NewError(400, "invalid_handler_spec", "operations list is empty")
	}
	if spec.Name == "" {
		return NewError(400, "invalid_handler_spec", "name is empty")
	}
	return nil
}

// mintHandlerGrant mirrors the bootstrap flow (core/peer/peer.go
// createHandlerGrants): build a self-granted capability token
// attenuated to the declared scope, sign it, bind the signature, and
// return the token's content hash.
//
// A nil or empty scope mints the EMPTY `grants` array, not a missing
// grant — §6.8's ceiling of nothing. Neither CapabilityTokenData's
// structure check nor VerifyHandlerGrant requires a non-empty set, and
// §6.8 says so in as many words; what they do require is that the
// entity be there.
//
// THE SIGNATURE IS BOUND, NOT MERELY STORED, and this function used to
// only store it. Dispatch-time validation resolves the signature from
// the grant's content hash through types.LocalSignaturePath
// (capability.VerifyHandlerGrant step 3), so a grant whose signature
// lives only in the content store fails as `missing_signature` and is
// refused identically to a grant that was never written. The bug was
// invisible for as long as it was: validation is skipped when the
// dispatcher has no local identity wired, which is every bare-fixture
// test context.
//
// Signature first, then the grant binding by the caller — the same
// order and the same reason as RemintHandlerGrant. A death between the
// two leaves an orphan signature entity, which is harmless; the other
// order leaves a bound grant whose signature cannot be resolved, which
// takes the handler down completely.
func mintHandlerGrant(a *AppPeer, li store.LocationIndex, cs interface {
	Put(entity.Entity) (hash.Hash, error)
}, scope []types.GrantEntry) (hash.Hash, error) {
	identity := a.peer.Identity()
	kp := a.peer.Keypair()

	grants := scope
	if grants == nil {
		grants = []types.GrantEntry{}
	}
	capData := types.CapabilityTokenData{
		Grants:    grants,
		Granter:   types.SingleSigGranter(identity.ContentHash),
		Grantee:   identity.ContentHash,
		CreatedAt: uint64(time.Now().UnixMilli()),
	}
	capEntity, err := capData.ToEntity()
	if err != nil {
		return hash.Hash{}, fmt.Errorf("build cap entity: %w", err)
	}

	sig := kp.Sign(capEntity.ContentHash.Bytes())
	sigEntity, err := types.SignatureData{
		Target:    capEntity.ContentHash,
		Signer:    identity.ContentHash,
		Signature: sig,
	}.ToEntity()
	if err != nil {
		return hash.Hash{}, fmt.Errorf("build sig entity: %w", err)
	}

	capHash, err := cs.Put(capEntity)
	if err != nil {
		return hash.Hash{}, fmt.Errorf("store cap entity: %w", err)
	}
	sigHash, err := cs.Put(sigEntity)
	if err != nil {
		return hash.Hash{}, fmt.Errorf("store sig entity: %w", err)
	}
	if err := li.Set(types.LocalSignaturePath(capEntity.ContentHash), sigHash); err != nil {
		return hash.Hash{}, fmt.Errorf("bind sig entity: %w", err)
	}
	return capHash, nil
}

// dynamicHandler wraps a HandlerFunc in the handler.Handler interface
// for registry installation. Name is surfaced for the registry's debug
// output; Manifest is deliberately not implemented — the SDK wrote the
// tree entities itself, so ManifestProvider is unnecessary (and
// implementing it would duplicate the truth that already lives in the
// tree).
type dynamicHandler struct {
	name string
	body HandlerFunc
}

func (h *dynamicHandler) Name() string { return h.name }

func (h *dynamicHandler) Handle(ctx context.Context, req *handler.Request) (*handler.Response, error) {
	return h.body(ctx, req)
}
