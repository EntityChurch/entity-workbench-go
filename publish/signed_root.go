package publish

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/tree"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/publishedroot"

	"entity-workbench-go/entitysdk"
)

// SignedRoot is what the `signed_pointer` advertisement obliges this
// publisher to actually serve: the signed `system/peer/published-root`
// entity, the `system/signature` that authenticates it, and the trie
// root the two of them commit to.
//
// Before 2026-08-18 the corridor advertised
// `signed_pointer: "system/peer/published-root"` and emitted no
// signature at all — the artifact at `{manifest_url_prefix}` was the
// http-poll transport profile, which EXTENSION-NETWORK §6.5.3.1 pins
// as non-conformant in as many words ("Serving any other entity here
// — in particular a `system/peer/transport/*` profile — is
// non-conformant, however plausible it looks"). Our own consumer-side
// reader (entitysdk.AppPeer.ReadPublishedRoot) rejected our own
// publisher's output on its first gate, which is how the defect
// surfaced without a spec argument.
type SignedRoot struct {
	// Root is the `system/peer/published-root` wire entity — the body
	// MANIFEST_GET serves, 3-key ECF including its content_hash.
	Root entity.Entity
	// Signature is the `system/signature` entity bound at the
	// ENTITY-CORE-PROTOCOL §5.2 invariant pointer for Root.
	Signature entity.Entity
	// Data is Root decoded, so callers (and the CLI summary) can read
	// seq / prefix / root_hash without re-decoding.
	Data types.PublishedRootData
	// TrieRoot is the CHAMP trie root the published root commits to.
	TrieRoot hash.Hash
	// ClosureSize is how many distinct hashes the §6.5.3 publish-side
	// closure obligation contributed (trie root + interior nodes +
	// leaf-bound hashes).
	//
	// ⚠ **It said "static projection only … a live read pulls the closure
	// a node at a time, so nothing collects it publisher-side and this
	// stays zero", and that was the defect rather than a difference.**
	// Pulling a node at a time is what a READER does; it says nothing
	// about whether the nodes are fetchable, and under
	// `EXTENSION-CONTENT` §6.4.1 they were not. The closure is now
	// collected on both roads because the publishing act binds it — see
	// [bindClosureAddressable].
	ClosureSize int

	// Addressable is how many of those entities this publish BOUND at
	// `{namespace}/{hex(H)}`, which is the only thing that makes one
	// fetchable by hash (`EXTENSION-CONTENT` §6.4.2).
	//
	// It is reported separately from ClosureSize because the two answer
	// different questions — *what does the root commit to* and *what can
	// a reader get* — and for three weeks they had different answers
	// while only the first was printed.
	Addressable int

	// Bindings is how many tree bindings the root commits to. It is the
	// number [prepareMint] refuses on when it is zero, carried out so a
	// surface prints the fact rather than a proxy for it.
	//
	// NOT "how many bindings the prefix holds": since `A-38`'s ruling a
	// root declares a prefix as a BOUND and commits to a set chosen
	// within it, so the two numbers come apart for every curated publish
	// — and the one that describes what was disclosed is this one.
	Bindings int

	// ContentSet names how the binding set was chosen, or "" for the
	// prefix scan. Carried because an operator reading a publish summary
	// has no other way to tell a curated set from a scan, and after
	// `A-38` that difference is the whole of what the root discloses.
	ContentSet string

	// PriorPrefix is what this peer's PREVIOUS published root committed
	// to, or "" when this is the first publish.
	//
	// Carried because a peer has exactly ONE published root, so
	// publishing a narrower prefix silently stops committing to
	// everything outside it. That is a site going dark with a
	// correctly-signed root over the top of it — the AP97 failure one
	// move along — and the publisher is the only party who can see it
	// coming. Every surface that reports a publish compares the two.
	PriorPrefix string
}

// mintSignedRoot builds the trie over prefix, signs a published-root
// over its root hash, and binds both at their canonical paths.
//
// The trie is built directly with tree.BuildTrie rather than through a
// RootTracker sync hook, because publishing is a batch operation over an
// already-populated store: there is no event stream to ride, and a full
// build is exactly what RootTracker.Load() does at startup for a
// freshly-enabled prefix.
//
// BuildTrie writes every node it constructs into the content store, so
// the closure the §6.5.3 obligation names is resolvable locally the
// moment this returns.
//
// WHY THIS DOES NOT USE ext/publishedroot.Publisher, which is the
// engine for exactly this entity and which our own tests drive
// elsewhere: that Publisher keeps `lastSeq` and `lastHash` in process
// memory and never seeds them from the published-root already bound in
// the store. A batch publisher is a fresh process every run, so seq
// restarts at 1 and predecessor stays nil forever. Measured, not
// inferred — three consecutive publishes of three DIFFERENT roots
// through the Publisher emitted seq=1 / predecessor=nil every time.
// §6.5.6 makes both a MUST: "seq MUST increase monotonically across
// republishes and predecessor MUST carry the prior published-root
// content hash once one exists."
//
// So the seq/predecessor sourcing is ours and everything else is
// core-go's: types.PublishedRootData, types.SignatureData, the keypair,
// the §5.2 invariant pointer path, the publisher self-tag, and the
// binding order. Routed to core-go as an ask for a seeding option
// (2026-08-18); when it lands this collapses back to two calls.
func mintSignedRoot(ap *entitysdk.AppPeer, prefix string, entries []store.LocationEntry, at time.Time) (SignedRoot, error) {
	cs := ap.RawContentStore()
	li := ap.RawLocationIndex()
	peerID := ap.PeerID()

	// THE BINDING SET IS PASSED IN, NOT SCANNED, and that is `A-38`'s
	// ruling (D) in one line. `tree.BuildTrieForPrefix` derives the
	// content from the prefix; `EXTENSION-TREE` §3.3a says a prefix is a
	// BOUND and explicitly not a completeness claim, so deriving one from
	// the other is what put 386 keys in a 4-key publish. See
	// content_set.go's header.
	//
	// `entries` is what [prepareMint] returned, so the refusals and the
	// caller's [ContentSet] have both already run: this function commits
	// to what it is given and decides nothing about the set.
	trieRoot, err := tree.BuildTrie(cs, trieBindings(peerID, prefix, entries))
	if err != nil {
		return SignedRoot{}, fmt.Errorf("publish: build trie for prefix %q: %w", prefix, err)
	}
	// NOT the empty-prefix guard, however much it reads like one. A trie
	// over a prefix with no bindings has the hash of the canonical empty
	// CHAMP node — non-zero, valid, and identical under every identity —
	// so this arm has never fired for that case and cannot. It catches a
	// build that returned nothing at all, which would be a kernel fault.
	// The real refusal is in [Publish], on the binding count; see the
	// comment there for what an empty publish does to a consumer.
	if trieRoot.IsZero() {
		return SignedRoot{}, fmt.Errorf("publish: BuildTrie returned a zero root for prefix %q "+
			"with no error — there is nothing to sign and nothing to explain it", prefix)
	}

	prev, prevHash := priorPublishedRoot(cs, li)

	data := types.PublishedRootData{
		PeerID:   peerID,
		RootHash: trieRoot,
		// §3.3a: REQUIRED and MUST end with "/" — a consumer rebuilds
		// absolute paths as `prefix + relative_key`, and "" would
		// concatenate into a wrong path rather than fail. The peerID is
		// passed because the empty prefix renders as `/{peer}/`: the
		// declared shape has to be the shape `trieBindings` keyed under,
		// four lines above. See [publishedPrefix].
		Prefix:      publishedPrefix(prefix, peerID),
		Seq:         prev.Seq + 1,
		PublishedAt: uint64(at.UnixMilli()),
		Predecessor: prevHash,
	}
	rootEnt, err := data.ToEntity()
	if err != nil {
		return SignedRoot{}, fmt.Errorf("publish: encode published-root: %w", err)
	}

	kp := ap.RawPeer().Keypair()
	sigData := types.SignatureData{
		Target:    rootEnt.ContentHash,
		Signer:    ap.RawPeer().Identity().ContentHash,
		Signature: kp.Sign(rootEnt.ContentHash.Bytes()),
	}
	sigEnt, err := sigData.ToEntity()
	if err != nil {
		return SignedRoot{}, fmt.Errorf("publish: encode published-root signature: %w", err)
	}
	if _, err := cs.Put(rootEnt); err != nil {
		return SignedRoot{}, fmt.Errorf("publish: store published-root: %w", err)
	}
	if _, err := cs.Put(sigEnt); err != nil {
		return SignedRoot{}, fmt.Errorf("publish: store published-root signature: %w", err)
	}

	// ORDER IS LOAD-BEARING and is core-go's, kept verbatim: bind the
	// SIGNATURE first, the published-root second. The published-root
	// binding is what makes a new head visible, and a consumer that
	// observes the head before the signature is bound caches a head it
	// cannot verify. Same discipline as SUBSTITUTE §7.3 — bind what is
	// referenced before the reference that makes it reachable.
	//
	// The self-tag is core-go's too: a RootTracker in this process must
	// skip our writes, or binding the published-root under a tracked
	// prefix advances the tracked root, which republishes, forever.
	sr := SignedRoot{
		Root:        rootEnt,
		Signature:   sigEnt,
		Data:        data,
		TrieRoot:    trieRoot,
		PriorPrefix: prev.Prefix,
	}

	// ⭐ MAKE THE CLOSURE ADDRESSABLE, BEFORE THE HEAD IS VISIBLE.
	//
	// A live consumer walks the trie by HASH: `system/tree:get` for the
	// key, then `system/content:get` for each CHAMP node and each bound
	// body. Under `EXTENSION-CONTENT` §6.4.1's namespace-scoped topology
	// — a MUST for any multi-party deployment — `get` serves a hash only
	// when it is bound at `{namespace}/{hex(H)}`, and `tree.BuildTrie`
	// writes its nodes to the STORE, which is not that.
	//
	// ⛔ **So until 2026-11-22 a live publish advertised a root whose
	// closure nothing could fetch** — 25 `publish` failures reading *"the
	// signed root commits to CHAMP node X at depth 0, and this origin
	// does not serve it (§6.5.3 makes the closure of `root_hash` a
	// publish-side MUST)"*. The refusal was right and the accusation was
	// backwards: the origin HELD every node and had published none of
	// them. §6.5.3 is a MUST about addressability, and the static road
	// was discharging it by writing files while the live road discharged
	// it with nothing.
	//
	// **This is what publication IS**, in arch's words for the folder
	// case (`DOMAIN-LOCAL-FILES` v1.6 DRAFT 4 §3.4): the explicit act
	// that makes bytes hash-addressable. The mount road is the same
	// sentence read the other way — a mounted file's chunks MUST NOT be
	// bound here (§3.2 item 4), because nobody published them.
	//
	// ⚠ **In `mintSignedRoot` and not in [MintRoot], deliberately.**
	// `MintRoot` is the live road and [Publish] is the static one, and
	// both call this function — which is the whole reason it exists
	// (`live_and_static_test.go`: a second way to produce the artifact the
	// trust argument hangs off is the thing that must not exist). Putting
	// it on the live entry point alone would mean a peer that ran
	// `Publish` served a directory and refused its own live readers, and
	// `TestLiveAndStatic_SameSiteSameBytesDifferentLocators` is the arm
	// that reads both roads out of one act.
	//
	// Ordered before the two bindings below for the reason their own
	// comment gives: the published-root binding is what makes a head
	// visible, and a consumer that sees a head whose closure is not yet
	// addressable gets a mid-walk 404 on a root that is about to be fine.
	closure, err := collectClosure(cs, entries, Opts{})
	if err != nil {
		return SignedRoot{}, err
	}
	addSignedRootClosure(cs, &sr, closure)
	published, err := bindClosureAddressable(ap, closure, rootEnt.ContentHash, sigEnt.ContentHash)
	if err != nil {
		return SignedRoot{}, err
	}
	sr.Addressable = published

	ctx := &store.MutationContext{
		AuthorHash:     ap.RawPeer().Identity().ContentHash,
		HandlerPattern: publishedroot.PublisherHandlerPattern,
		Operation:      "publish",
	}
	if err := bindTagged(li, ctx, types.LocalSignaturePath(rootEnt.ContentHash), sigEnt.ContentHash); err != nil {
		return SignedRoot{}, err
	}
	if err := bindTagged(li, ctx, types.PublishedRootStoragePath(), rootEnt.ContentHash); err != nil {
		return SignedRoot{}, err
	}

	return sr, nil
}

// bindClosureAddressable dispatches `system/content:ingest` for every
// entity in a published root's closure, which binds each one at
// `{namespace}/{hex(H))}` per `EXTENSION-CONTENT` §6.4.2 and is what
// makes it fetchable by hash.
//
// **Dispatched, never an L0 store write, and core-go closed that door
// deliberately.** We asked them for a helper that writes the binding
// directly (`K-20b-1` option (a)); they declined it, because an L0 tree
// write skips the tree handler's own effects — history and subscriptions
// — which is a quieter version of the same trap. `content.StoreBlob` is
// store-only and says so in its doc now; `system/content:ingest` is the
// road to content a peer will serve.
//
// Idempotent: re-publishing re-binds the same paths to the same hashes.
func bindClosureAddressable(ap *entitysdk.AppPeer, closure map[hash.Hash]entity.Entity, byPath ...hash.Hash) (int, error) {
	if len(closure) == 0 {
		return 0, nil
	}
	// ⛔ **The two entities that are reachable BY PATH are not bound here,
	// and that is a ruling** (arch `ROUTING-2026-11-22-c-entity-workbench-go-…`
	// answering `A-21a-3`): *"Do not bind signatures a second time in
	// `system/content`. A second binding is a second thing to grant and
	// revoke, and the first one is already readable to anyone whose grant
	// covers its path."*
	//
	// The published-root entity sits at `system/peer/published-root` and
	// its signature at V7 §3.5's `system/signature/{hex}`; a reader resolves
	// both through `system/tree:get` with `mode: "entity"`, which is the
	// one-hop road `fetch.LeafEntitySource` now takes. Everything else in
	// the closure — the CHAMP nodes and the bound bodies — is reachable by
	// hash and nothing else, so it must be bound.
	//
	// ⚠ The static emit still writes files for all of them. A file is not
	// a tree binding and carries no grant, so the two roads differ here on
	// purpose.
	skip := make(map[hash.Hash]bool, len(byPath))
	for _, h := range byPath {
		if !h.IsZero() {
			skip[h] = true
		}
	}
	ents := make([]entity.Entity, 0, len(closure))
	for h, ent := range closure {
		if skip[h] {
			continue
		}
		// The hash is the map's key, which is what the emit side writes
		// its filenames from; carrying it on the entity is what lets the
		// SDK batch by hash without recomputing every one.
		ent.ContentHash = h
		ents = append(ents, ent)
	}
	_, n, err := ap.Content().IngestEntities(context.Background(), entity.Entity{}, ents)
	if err != nil {
		return n, fmt.Errorf("publish: making the signed root's closure addressable "+
			"(system/content:ingest of %d entities): %w — the root would advertise a "+
			"closure no reader could fetch, so this refuses rather than publishing it", len(ents), err)
	}
	return n, nil
}

// priorPublishedRoot reads the published-root this peer already has
// bound, returning what it committed to and its content hash. Both
// zero-valued when there is none (the first publish) or when what is
// bound does not decode — a corrupt predecessor is not a reason to
// refuse to publish, but it IS a reason not to claim a chain we cannot
// substantiate.
func priorPublishedRoot(cs store.ContentStore, li store.LocationIndex) (types.PublishedRootData, *hash.Hash) {
	h, ok := li.Get(types.PublishedRootStoragePath())
	if !ok {
		return types.PublishedRootData{}, nil
	}
	ent, ok := cs.Get(h)
	if !ok {
		fmt.Printf("  warn: prior published-root %s is bound but not stored; seq restarts\n", h)
		return types.PublishedRootData{}, nil
	}
	prev, err := types.PublishedRootDataFromEntity(ent)
	if err != nil {
		fmt.Printf("  warn: prior published-root %s does not decode (%v); seq restarts\n", h, err)
		return types.PublishedRootData{}, nil
	}
	prevHash := ent.ContentHash
	return prev, &prevHash
}

// publishedPrefix renders [MintOpts.Prefix] in the §3.3a form: REQUIRED,
// and MUST end with "/".
//
// ⛔ **It MUST render the same one of EXTENSION-TREE §3.3's three
// admissible shapes that [trieBindings] keyed the trie under.** §3.3's
// table `[MUST; ruled 2026-08-08]` pairs each spelling with a key space,
// and the pairing is the whole content of the rule:
//
//	"system/"   peer-relative   → keys relative to /{peer}/system/
//	"/{peer}/"  peer-qualified  → keys relative to /{peer}/
//	"/"         universal tree  → the trim is a NO-OP, keys FULLY QUALIFIED
//
// **The empty prefix is `/{peer}/`, not `/`** — and getting that wrong is
// `BR-08i-1`, reported by `entity-browser-rust` (`ROUTING-2026-12-08-i`)
// three months after we shipped it. `Prefix` is peer-relative by contract
// and `""` means this peer's whole namespace, so `trieBindings` trims
// `QualifyPath(peerID, "")` = `/{peer}/` and the keys are peer-qualified —
// shape 2. Declaring `"/"` claimed shape 3, whose keys are fully
// qualified. A consumer joining `absolute_prefix + relative_key` then got
// `app/feed/index`, naming no peer, which arrives as a 404 and reads as a
// withholding origin rather than as our defect.
//
// ⚠ **Nothing local could see it.** `NamespacedIndex` resolves a bare path
// against the local namespace, so the under-qualified path works in the
// publisher's own store; only a consumer, who has no namespace to supply,
// is broken by it. Browser-rust's reader had the MIRROR defect — it read
// `"/"` as *no prefix* and passed a peer-relative key through — so the two
// bugs cancelled and six corridor gates passed across two
// implementations. Gate: `TestBR08i_…` in `br08i_published_prefix_test.go`.
//
// This NO LONGER mirrors core-go's unexported `publishedroot.publishedPrefix`,
// which still maps `""` → `"/"`. That is not a defect there and was not
// routed as one: its publisher only ever publishes a prefix its RootTracker
// tracks, and `tree.ValidTrackingPrefix` requires a trailing "/", so `""` is
// never tracked and the branch is unreachable (measured 2026-12-08 —
// `core/tree/root_tracker.go` `reloadConfigsLocked`, every publish gated on
// `p.tracker.Root(p.prefix)`). Our `Prefix` is a caller's argument with no
// tracker in front of it, which is why only this copy could reach it.
func publishedPrefix(prefix, peerID string) string {
	if prefix == "" {
		return store.QualifyPath(peerID, "")
	}
	if strings.HasSuffix(prefix, "/") {
		return prefix
	}
	return prefix + "/"
}

// bindTagged writes one location-index binding carrying the publisher
// self-tag, falling back to an untagged Set on an index that does not
// implement ContextualWriter.
func bindTagged(li store.LocationIndex, ctx *store.MutationContext, path string, target hash.Hash) error {
	if cw, ok := li.(store.ContextualWriter); ok {
		if _, err := cw.SetWithContext(path, target, ctx); err != nil {
			return fmt.Errorf("publish: bind %s: %w", path, err)
		}
		return nil
	}
	if err := li.Set(path, target); err != nil {
		return fmt.Errorf("publish: bind %s: %w", path, err)
	}
	return nil
}

// addSignedRootClosure adds everything EXTENSION-NETWORK §6.5.3's
// publish-side closure obligation names to the emitted content set:
// the transitive hash-linked closure of `published-root.root_hash`
// (trie root, interior nodes, leaf-bound content hashes), the
// published-root entity itself, and its signature.
//
// The obligation is a MUST, so this deliberately does NOT run entries
// through Opts.IncludeType: a caller-supplied type filter is a choice
// about which of *its own* bindings to publish, and letting it drop an
// interior CHAMP node would leave the advertisement true and the walk
// broken — the failure mode §6.5.3 calls out by name ("every pointer
// resolves and a pinned consumer still gets nothing").
func addSignedRootClosure(cs store.ContentStore, sr *SignedRoot, closure map[hash.Hash]entity.Entity) {
	reachable := tree.CollectNodeClosure(cs, sr.TrieRoot)
	added := 0
	for h := range reachable {
		if _, seen := closure[h]; seen {
			continue
		}
		ent, ok := cs.Get(h)
		if !ok {
			// CollectNodeClosure is best-effort over a locally complete
			// trie; a miss here means the store does not hold something
			// the root commits to, which a consumer would see as a 404
			// mid-walk. Say so rather than emitting silently.
			fmt.Printf("  warn: signed-root closure: %s is unreachable locally\n", h)
			continue
		}
		closure[h] = ent
		added++
	}
	sr.ClosureSize = len(reachable)

	if _, seen := closure[sr.Root.ContentHash]; !seen {
		closure[sr.Root.ContentHash] = sr.Root
		added++
	}
	if _, seen := closure[sr.Signature.ContentHash]; !seen {
		closure[sr.Signature.ContentHash] = sr.Signature
		added++
	}
	fmt.Printf("signed root: seq=%d prefix=%q root=%s (+%d entities for the closure)\n",
		sr.Data.Seq, sr.Data.Prefix, sr.TrieRoot, added)
}

// emitSignedRoot writes the two objects a consumer needs to verify the
// origin:
//
//	{out}/manifest
//	    MANIFEST_GET. The published-root as a 3-key wire entity
//	    ECF({type, data, content_hash}) per §6.5.3.1 — the signature's
//	    target is that content_hash, so unlike every other route on
//	    this surface the body is NOT the bare hashable form.
//
//	{out}/{peer_id}/system/signature/{hex}.bin
//	    The §5.2 invariant pointer as an ordinary TREE_GET leaf, so a
//	    static consumer resolves the signature by the same path a live
//	    one does (hash pointer → CONTENT_GET, two hops).
//
// The published-root binding at
// {peer_id}/system/peer/published-root/{peer_id}.bin is emitted too:
// `signed_pointer` names a *path*, and a consumer that reaches this
// origin holding that path rather than the manifest URL must find it.
func emitSignedRoot(outDir string, sr SignedRoot) (int64, error) {
	var total int64

	wire, err := ecf.Encode(sr.Root)
	if err != nil {
		return 0, fmt.Errorf("publish: encode published-root wire entity: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest"), wire, 0o644); err != nil {
		return 0, fmt.Errorf("publish: write manifest: %w", err)
	}
	total += int64(len(wire))

	peerID := sr.Data.PeerID
	routes := map[string]hash.Hash{
		types.LocalSignaturePath(sr.Root.ContentHash): sr.Signature.ContentHash,
		types.PublishedRootStoragePath():              sr.Root.ContentHash,
	}
	for bare, target := range routes {
		body, err := encodeHashPointer(target)
		if err != nil {
			return total, fmt.Errorf("publish: encode pointer for %s: %w", bare, err)
		}
		filePath := filepath.Join(outDir, peerID, filepath.FromSlash(bare)) + ".bin"
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			return total, fmt.Errorf("publish: mkdir %s: %w", filepath.Dir(filePath), err)
		}
		if err := os.WriteFile(filePath, body, 0o644); err != nil {
			return total, fmt.Errorf("publish: write %s: %w", filePath, err)
		}
		total += int64(len(body))
	}
	return total, nil
}
