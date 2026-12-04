package entitysdk

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
)

// ListEntriesSorted returns entries from a LocationIndex matching the
// prefix, sorted by path. An empty prefix returns all entries.
func ListEntriesSorted(li store.LocationIndex, prefix string) []store.LocationEntry {
	entries := li.List(prefix)
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Path < entries[j].Path
	})
	return entries
}

// Store is the Level 0 direct-store surface for a local peer.
//
// Level 0 operations read and write the content store and location index
// directly, without dispatching through system/tree. They run with the
// peer's standing grant — the peer's own authority — and are intended for
// the code that built and configured the peer.
//
// The emit pathway still fires on every mutation (notifying location
// index), so history, subscription, and query-index consumers see writes
// that go through Store. What Level 0 skips is the dispatch chain:
// signature verification, capability grant check, handler resolution.
//
// If the peer was constructed with a constrained grant, Level 0 writes
// that exceed those constraints are a policy bypass, not a system
// inconsistency — the tree is correct and consumers fire, but the grant
// constraints simply aren't enforced because dispatch was not invoked.
//
// For capability-enforced operations, use the Level 1 dispatched forms on
// AppPeer (coming in a later change). See SDK-OPERATIONS §2.7 for the
// level model.
type Store struct {
	content       store.ContentStore
	locationIndex store.LocationIndex
	log           *EventLog
	peerID        string    // needed for Watch pattern canonicalization
	watchHub      *watchHub // L0 raw-sink watch fanout; nil until wired
}

// ⛔ **`bindingCommitted` used to live here, and the kernel change that
// removed it is the reason to read this note before reintroducing one.**
//
// core-go's `Set` once had ONE error channel carrying both sides of the
// commit: a storage failure (nothing landed) and a tree-event-delivery
// failure (`ErrEventBufferFull` / `ErrShuttingDown` — the binding is in
// the index and every reader can see it). The two have opposite true
// answers, so this file carried a copy of the kernel's sentinel set to
// tell them apart, and that copy went stale the day they added a third.
//
// We filed it as `K-2` and asked for one of two fixes; core-go took the
// one we ranked second-best and it is the better one (their `-11-17-b`
// §1, `A-G2`): **the channel is split.** `Set` / `SetWithContext` now
// report the commit side only — non-nil means the binding did not land —
// and a lost async event is reported out of band on
// `CascadeResult.EventDeliveryErr`, in the dropped-events counter and in
// the debug log. `core/store/notifying.go` states it at the sentinels
// themselves: they are *"never through Set's error."*
//
// ⇒ **A non-nil `Set` error is now a refusal, and there is nothing left
// to discriminate.** Any predicate here that forgives a subset of `Set`
// errors reintroduces exactly the defect this SDK shipped for months —
// `Put` answering `(hash, nil)` for a binding that never landed, and the
// markdown view one line later telling a person *saved* for a document
// that is not at its path.

// NewStore constructs a Level 0 store accessor from a peer's content
// store and location index.
func NewStore(cs store.ContentStore, li store.LocationIndex) *Store {
	return &Store{content: cs, locationIndex: li}
}

// SetLog attaches an event log for operation tracing.
func (s *Store) SetLog(log *EventLog) { s.log = log }

// Get retrieves the entity bound at path. Returns (zero, false) if no
// binding exists.
func (s *Store) Get(path string) (entity.Entity, bool) {
	h, ok := s.locationIndex.Get(path)
	if !ok {
		if s.log != nil {
			s.log.Debugf("store.get %s → not found", path)
		}
		return entity.Entity{}, false
	}
	ent, ok := s.content.Get(h)
	if ok && s.log != nil {
		s.log.Verbosef("store.get %s → %s (%d bytes)", path, ent.Type, len(ent.Data))
	}
	return ent, ok
}

// WriteOutcome is everything a Level 0 write can say about itself beyond
// *the binding landed* — the out-of-band half of the channel core-go
// split for us (their `A-G2`, our `K-2`).
//
// ⛔ **It exists because the alternative is a signature that cannot
// express the facts, and this repo has already paid for that twice.** A
// `(hash, error)` says *committed* or *refused*, and a write has three
// more things it can be: committed with the change event lost, committed
// with a cascade consumer halted, and **refused with a nil error** (the
// cascade-depth case). A rule stated about one call site is enforced
// once per call site; a rule stated about the signature is enforced
// once.
//
// ⚠ **Reporting, not deciding.** Which of these a *caller* must treat as
// a failure is not settled: `W-3` is open with architecture (does
// `SYSTEM-COMPOSITION`'s answer-contract bind an in-process surface, or
// only a dispatch boundary?). Until it is ruled, `Put` keeps its answer
// and this type carries the rest — except the one case where *the
// binding did not land*, which is a refusal under any ruling and is
// returned as an error.
type WriteOutcome struct {
	// EventDeliveryErr is a loss AFTER the commit: the binding is in the
	// index and every reader can see it, but the async change event could
	// not be delivered (`ErrEventBufferFull`, `ErrShuttingDown`). ⚠ **In
	// this tree that means a watcher, a subscription or a derived index
	// did not hear about a write that happened** — the catch-up pass is
	// what recovers it, so this is a latency fact, not a loss of data.
	EventDeliveryErr error
	// Halted names the sync-phase cascade consumers that refused. The
	// binding committed before they ran (cascade semantics §3.1), so a
	// halt is not an unbind.
	Halted []string
	// Skipped names consumers that were not run.
	Skipped []string
}

// EventLost reports whether the change event for this write was dropped.
func (o WriteOutcome) EventLost() bool { return o.EventDeliveryErr != nil }

// Quiet reports whether there is nothing here worth a caller's attention.
func (o WriteOutcome) Quiet() bool {
	return o.EventDeliveryErr == nil && len(o.Halted) == 0 && len(o.Skipped) == 0
}

// Put constructs an entity from typeName + data, stores it, and binds
// path to its content hash. Returns the stored entity's content hash.
//
// A write whose change event was lost or whose cascade halted still
// returns a nil error here — see [WriteOutcome] for why, and
// [Store.PutWithOutcome] for the form that hands those facts back.
func (s *Store) Put(path, typeName string, data interface{}) (hash.Hash, error) {
	h, _, err := s.PutWithOutcome(path, typeName, data)
	return h, err
}

// PutWithOutcome is [Store.Put] with the out-of-band half of the write's
// answer ([WriteOutcome]) instead of discarded.
//
// ⭐ **It is the close of the loose end `A-G2` left.** core-go split
// `Set`'s error channel at our request: the error is now the commit side
// only, and a lost Phase 2 event rides `CascadeResult.EventDeliveryErr`.
// We adopted the split, deleted the sentinel-forgiving predicate it
// replaced — and then read the new channel nowhere, so for one commit a
// lost tree event was *more* invisible here than before.
func (s *Store) PutWithOutcome(path, typeName string, data interface{}) (hash.Hash, WriteOutcome, error) {
	raw, err := encodeData(data)
	if err != nil {
		return hash.Hash{}, WriteOutcome{}, WrapError(400, "encode_failed", "store.put encode", err)
	}
	ent, err := entity.NewEntity(typeName, raw)
	if err != nil {
		return hash.Hash{}, WriteOutcome{}, WrapError(400, "invalid_entity", "store.put entity", err)
	}
	h, err := s.content.Put(ent)
	if err != nil {
		return hash.Hash{}, WriteOutcome{}, WrapError(500, "storage_error", "store.put content", err)
	}

	// The bind is the commit. Since core-go split `Set`'s error channel
	// (their `A-G2`), a non-nil error here means the binding did not land,
	// with no subset to forgive — see the note above `NewStore`.
	//
	// ⚠ **Through `SetWithContext` with a nil context, which is what
	// `Set` itself is** (`notifying.go`: `Set` is `setInternal(path, h,
	// nil)` with the cascade result dropped). So this is the same write,
	// and the only difference is that its second answer survives.
	cr, bindErr := s.bind(path, h)
	if bindErr != nil {
		return hash.Hash{}, WriteOutcome{}, WrapError(500, "storage_error", "store.put bind", bindErr)
	}

	// ⛔ **The one case a `(hash, error)` cannot carry, and it is a
	// REFUSAL.** A cascade-depth refusal returns a cascade result saying
	// `BindingCommitted: false` **with a nil error** — nothing landed and
	// the write looks successful. It is unreachable from here today
	// (the depth check needs a non-nil mutation context and L0 passes
	// none), so this arm is a guard and not a fix for an observed bug:
	// the write that would reach it is the one someone adds later.
	if cr != nil && !cr.BindingCommitted {
		return hash.Hash{}, outcomeOf(cr), WrapError(500, "cascade_refused",
			"store.put bind at "+path+": the binding did not commit (cascade depth refusal) — "+
				"nothing is bound at this path", nil)
	}

	out := outcomeOf(cr)
	if s.log != nil {
		if out.EventLost() {
			// Info level, not verbose: a write nobody was told about is
			// the kind of thing an operator is reading the log to find.
			s.log.Appendf("store.put %s: the binding landed and its change event was LOST (%v) "+
				"— watchers, subscriptions and derived indexes did not hear this write; the "+
				"next catch-up pass is what recovers it", path, out.EventDeliveryErr)
		}
		if len(out.Halted) > 0 {
			s.log.Appendf("store.put %s: the binding landed and %d cascade consumer(s) halted: %v",
				path, len(out.Halted), out.Halted)
		}
		s.log.Verbosef("store.put %s → %s (%d bytes)", path, typeName, len(raw))
	}
	return h, out, nil
}

// bind writes the location-index entry, preferring the form that returns
// the cascade result.
//
// ⚠ The type assertion is the whole mechanism: `store.LocationIndex` has
// only `Set`, and `store.ContextualWriter` is the optional interface the
// notifying and namespaced indexes implement. A plain index (a test
// double, a bare map) keeps working and simply has no second answer to
// give — which is reported as an absent outcome, never as a quiet one.
func (s *Store) bind(path string, h hash.Hash) (*store.CascadeResult, error) {
	if cw, ok := s.locationIndex.(store.ContextualWriter); ok {
		return cw.SetWithContext(path, h, nil)
	}
	return nil, s.locationIndex.Set(path, h)
}

// outcomeOf lifts the kernel's cascade result into [WriteOutcome]. A nil
// result means no hooks ran and nothing was lost.
func outcomeOf(cr *store.CascadeResult) WriteOutcome {
	if cr == nil {
		return WriteOutcome{}
	}
	out := WriteOutcome{EventDeliveryErr: cr.EventDeliveryErr, Skipped: cr.Skipped}
	for _, h := range cr.Halted {
		out.Halted = append(out.Halted, h.Name)
	}
	return out
}

// PutCAS is a compare-and-swap put (SDK-OPERATIONS §3.2). The write
// applies only if the binding at path currently matches expected.
//
// Pass a zero hash.Hash to mean "path must not exist" (create-only).
//
// Returns a 409 conflict Error if the current binding does not match
// expected.
//
// Note: at Level 0 this is implemented as get-then-put; it is atomic
// against other goroutines using the same Store but NOT against
// writes issued through handler dispatch concurrently. For
// capability-enforced atomic CAS, dispatch system/tree put with
// expected_hash directly.
func (s *Store) PutCAS(path, typeName string, data interface{}, expected hash.Hash) (hash.Hash, error) {
	current, exists := s.locationIndex.Get(path)
	if expected.IsZero() {
		if exists {
			return hash.Hash{}, NewError(409, "conflict",
				"path already exists: "+path)
		}
	} else {
		if !exists {
			return hash.Hash{}, NewError(409, "conflict",
				"no binding at path: "+path)
		}
		if current != expected {
			return hash.Hash{}, NewError(409, "conflict",
				"current binding at "+path+" does not match expected hash")
		}
	}
	return s.Put(path, typeName, data)
}

// CompareAndRemove unbinds path only while `expected` is the binding
// there, and is the delete-side counterpart of [Store.PutCAS].
//
// ⭐ **Unlike `PutCAS` it is genuinely atomic**, because
// `store.LocationIndex` declares it (not an optional interface) and the
// implementation provides the atomicity — *"callers can rely on no torn
// read-modify-write window across goroutines."* The notifying index emits
// the same `deleted` change event an ordinary unbind does, so a watcher
// or a sync loop sees it; an unbind nobody is told about is the failure
// this method must not have.
//
// It exists for `APP-CONVENTION-FILES` F-11's remove under file sync, which
// `entity-browser-rust` lost data to in the blind form (`B-198`): a host
// that decides to remove a path from one view of it, and then removes the
// path, removes whatever is bound there NOW — and with a folder converging
// from another device, that is routinely a version the person never saw.
//
// Returns a 409 conflict Error when the binding does not match, including
// when nothing is bound. The caller gets the two cases apart from
// [Store.Has], deliberately: the conflict is one answer here because *the
// thing I meant to delete is not what is there* covers both.
func (s *Store) CompareAndRemove(path string, expected hash.Hash) error {
	if err := s.locationIndex.CompareAndRemove(path, expected); err != nil {
		var cas *store.CasError
		if errors.As(err, &cas) {
			if cas.NotFound {
				return WrapError(409, "conflict", "no binding at path: "+path, err)
			}
			return WrapError(409, "conflict",
				"current binding at "+path+" does not match expected hash", err)
		}
		return WrapError(500, "storage_error", "store.compare-and-remove "+path, err)
	}
	if s.log != nil {
		s.log.Verbosef("store.compare-and-remove %s (expected %s)", path, expected)
	}
	return nil
}

// List returns all entries under prefix, sorted by path. An empty
// prefix returns all entries.
func (s *Store) List(prefix string) []store.LocationEntry {
	entries := ListEntriesSorted(s.locationIndex, prefix)
	if s.log != nil {
		if prefix == "" {
			s.log.Verbosef("store.list (all) → %d entries", len(entries))
		} else {
			s.log.Verbosef("store.list %q → %d entries", prefix, len(entries))
		}
	}
	return entries
}

// Has reports whether a binding exists at path.
func (s *Store) Has(path string) bool {
	return s.locationIndex.Has(path)
}

// Remove unbinds path. The underlying entity remains in the content
// store. Returns (true, nil) if a binding existed and was removed, and
// (false, nil) if nothing was bound there.
//
// ⛔ **The error is the third answer, and this signature carries it
// because a `(T, bool)` cannot** — D29. This function returned a bare
// `bool` until core-go gave `LocationIndex.Remove` an error channel
// (their `A-G1`, our `K-1`), and over that bool *"nothing was bound
// there"* and *"the unbind failed and the binding is still bound and
// still readable"* were the same answer. That is the exact defect we
// filed against their `tree:delete` — it rendered a storage failure as
// `404 not_found` — and keeping the bool here would have left the same
// lie one layer up, in the SDK a person's delete actually travels
// through. A caller that cannot establish an unbind MUST NOT report one.
func (s *Store) Remove(path string) (bool, error) {
	existed, _, err := s.RemoveWithOutcome(path)
	return existed, err
}

// RemoveWithOutcome is [Store.Remove] with the unbind's out-of-band
// answer ([WriteOutcome]) instead of discarded — an unbind emits a change
// event exactly as a bind does, so it can be lost in exactly the same
// way, and *the file is gone and nobody was told* is the half of a delete
// a sync context cares about most.
func (s *Store) RemoveWithOutcome(path string) (bool, WriteOutcome, error) {
	var (
		existed bool
		cr      *store.CascadeResult
		err     error
	)
	if cw, ok := s.locationIndex.(store.ContextualWriter); ok {
		_, existed, cr, err = cw.RemoveWithContext(path, nil)
	} else {
		_, existed, err = s.locationIndex.Remove(path)
	}
	if err != nil {
		if s.log != nil {
			s.log.Appendf("store.remove %s: unbind failed, binding may still be bound: %v", path, err)
		}
		return false, outcomeOf(cr), WrapError(500, "storage_error", "store.remove unbind", err)
	}
	out := outcomeOf(cr)
	if s.log != nil {
		if out.EventLost() {
			s.log.Appendf("store.remove %s: the unbind landed and its change event was LOST (%v) "+
				"— nothing watching this path heard the delete", path, out.EventDeliveryErr)
		}
		if len(out.Halted) > 0 {
			s.log.Appendf("store.remove %s: the unbind landed and %d cascade consumer(s) halted: %v",
				path, len(out.Halted), out.Halted)
		}
		if existed {
			s.log.Verbosef("store.remove %s", path)
		} else {
			s.log.Debugf("store.remove %s → not found", path)
		}
	}
	return existed, out, nil
}

// EntityCount returns the number of entities in the content store.
func (s *Store) EntityCount() int {
	return s.content.Len()
}

// GetByHash returns the entity stored under content-hash h, or
// (zero entity, false) if absent. Useful for direct hash → entity
// lookups that bypass the location index — e.g. inspecting a
// revision version entity, walking a trie node, or chasing a
// content-addressed pointer surfaced in a result envelope.
func (s *Store) GetByHash(h hash.Hash) (entity.Entity, bool) {
	return s.content.Get(h)
}

// ContentStore returns the underlying ContentStore. Workbench code
// that needs to write blob + chunk entities (CONTENT v3.6 substrate)
// uses this to call content.StoreBlob directly. Prefer Put / dispatched
// ops for tree-bound writes; direct ContentStore access is the
// substrate-trusted-code path per L10.
func (s *Store) ContentStore() store.ContentStore { return s.content }

// PathCount returns the number of paths in the location index
// (SDK-OPERATIONS §8.4 path_count). Distinct from EntityCount: paths
// can share the same content hash, so PathCount ≥ EntityCount in
// general. Implemented via LocationIndex.LenPrefix("") which routes
// to a SQL COUNT(*) under the peer's namespace — O(log N) via the
// path index, not O(N).
func (s *Store) PathCount() int {
	return s.locationIndex.LenPrefix("")
}

// Watch registers for L0 raw-sink change notifications matching pattern.
// Pattern forms per SDK-OPERATIONS §6.1:
//
//   - exact:  "workspace/settings/theme"
//   - prefix: "workspace/settings/*"
//
// Peer-relative patterns are canonicalized to "/{localPeerID}/…";
// absolute patterns ("/{peerID}/…") are used as-is.
//
// WARNING: Store.Watch observes mutations directly off the local peer's
// tree-event sink. It does NOT go through handler dispatch — no
// capability check, no author, no delivery token. Use it only when the
// calling code is the peer's own code (same trust domain that holds
// the peer's standing grant). For dispatched notifications — including
// cross-peer delivery, token-gated access, or rate-limited streams —
// use AppPeer.Subscribe (see pass 2 of SDK-ALIGNMENT §7). The name
// "Store.Watch" matches the L0 naming convention on Store.Get /
// Store.Put / Store.Remove: the security boundary is visible at the
// call site.
//
// Returns an error if the watch hub is not wired (a misconfigured
// store) or the pattern is invalid.
func (s *Store) Watch(pattern string) (*StoreWatch, error) {
	if s.watchHub == nil {
		return nil, NewError(500, "watch_unavailable",
			"store has no watch hub wired; construct via CreatePeer")
	}
	match, perr := parsePattern(pattern, s.peerID)
	if perr != nil {
		return nil, perr
	}
	w := &StoreWatch{
		pattern: pattern,
		match:   match,
		events:  make(chan ChangeEvent, 64),
		done:    make(chan struct{}),
		hub:     s.watchHub,
	}
	if err := s.watchHub.register(w); err != nil {
		return nil, err
	}
	return w, nil
}

// Unwatch cancels w. Equivalent to w.Close(). Safe to call with a
// StoreWatch that's already closed.
func (s *Store) Unwatch(w *StoreWatch) {
	if w == nil {
		return
	}
	w.Close()
}

// OnPrefixChange subscribes to all tree mutations under a prefix and
// delivers them to handler. This is the foundational pattern for panel
// models and other consumers that display data from a region of the
// tree: each consumer owns its prefix subscription + local view-state,
// and updates incrementally instead of re-scanning the whole tree.
//
// The handler fires for every relevant event with a ChangeEvent
// containing the qualified path, the new hash (zero on remove), and
// the event type. Handlers fetch entity bodies via Store.Get as needed
// — the SDK does not decode here because the consumer knows its own
// types better than this layer.
//
// **Seeding.** At attach time the SDK enumerates existing paths under
// prefix and delivers a synthetic ChangePut for each one before
// streaming live events. This means handlers always see "current state
// of path = X" semantics: every path the handler should care about
// arrives as a ChangePut (with the current hash) at some point — once
// from the seed, again from any subsequent mutation. Handlers must
// therefore be idempotent ("set the model's view of path P to the
// state at hash H"), not delta-oriented.
//
// **Atomicity.** The watch is registered BEFORE the seed enumerates,
// so any mutation between attach and seed-completion is captured in
// the watch buffer and delivered after the seed. The price is possible
// duplicate ChangePut for the same path (seed value + actual event
// value) — harmless for idempotent handlers.
//
// **Threading.** The handler runs on an SDK-owned goroutine. Callers
// that touch render state must marshal back to their render thread
// themselves. Slow handlers backpressure the watch chan (64-deep) and
// eventually the hub — keep handlers fast; spawn a goroutine inside
// if blocking work is required.
//
// **Cancel.** Idempotent. Closes the underlying watch and waits for
// the SDK goroutine to exit. Safe to call multiple times; safe to call
// after peer close.
//
// **Pattern.** prefix should end in `/` (e.g. `"docs/"`). SDK appends
// `*` to form the underlying Store.Watch pattern (`"docs/*"`). A
// special-case empty prefix subscribes to ALL paths under the local
// peer — used by panels like the tree-browser that legitimately
// display the whole tree.
//
// If the store has no watch hub wired (raw Store constructed without
// CreatePeer — typical in unit-test scaffolding), the seed phase
// still runs but no live updates are delivered. Cancel is a no-op
// in that case.
func (s *Store) OnPrefixChange(prefix string, handler func(ChangeEvent)) (cancel func()) {
	// Stores without a watch hub (test scaffolding) cannot deliver
	// live events. Seed-only mode: deliver one ChangePut per existing
	// entry under the prefix (or all entries when prefix is empty),
	// SYNCHRONOUSLY on the caller's goroutine so unit tests can
	// construct + assert without polling. Cancel is a no-op.
	if s.watchHub == nil {
		for _, e := range s.List(prefix) {
			handler(ChangeEvent{
				EventType: ChangePut,
				Path:      e.Path,
				NewHash:   e.Hash,
			})
		}
		return func() {}
	}

	var pattern string
	if prefix == "" {
		// "Everything under this peer." Canonicalize directly to the
		// peer-qualified wildcard; parsePattern would reject a bare "*".
		if s.peerID == "" {
			panic("entitysdk: Store.OnPrefixChange(\"\") requires the store to know its peer-id")
		}
		pattern = "/" + s.peerID + "/*"
	} else {
		pattern = prefix
		if pattern[len(pattern)-1] == '/' {
			pattern = pattern + "*"
		} else {
			pattern = pattern + "/*"
		}
	}

	w, err := s.Watch(pattern)
	if err != nil {
		panic(fmt.Sprintf("entitysdk: Store.OnPrefixChange watch failed: %v", err))
	}

	done := make(chan struct{})
	go func() {
		defer close(done)

		// Seed: deliver synthetic ChangePut for each existing entry
		// under prefix. Done on the SDK goroutine so the caller doesn't
		// block waiting for the seed (matters when N is large).
		for _, e := range s.List(prefix) {
			handler(ChangeEvent{
				EventType: ChangePut,
				Path:      e.Path,
				NewHash:   e.Hash,
			})
		}

		// Live event drain. The watch was registered before the seed,
		// so any event that fired during seeding is in the buffer and
		// will be delivered now. Some paths may double-fire (seed +
		// real event); handlers must be idempotent.
		for ev := range w.Events() {
			handler(ev)
		}
	}()

	var once sync.Once
	return func() {
		once.Do(func() {
			w.Close()
			<-done
		})
	}
}
