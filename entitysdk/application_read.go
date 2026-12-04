// Application reader — the exchange plane's three operations: **decode a
// publisher's catalog and releases, attribute a release to its publisher
// (R13), and resolve a payload blob through the namespace the catalog
// declares** — plus the self-audit that makes `R7` falsifiable.
//
// # Why these three and nothing else
//
// They are the whole of what `entity-browser-rust` asked this seat for
// (`W-13`, items 1–3), and the whole of what the draft folds on: *"it folds
// once two independent hosts exchange apps through it."* Running a payload is
// not here, and under `R4` that is not a deficiency — it is the posture that
// makes `APP-4` performable at this seat.
//
// # The one type-level decision in this file
//
// **There is no `Attributed bool`.** [HeldRelease] is bytes at the right
// address; [AttributedRelease] is a type that only exists if a detached
// signature over the release's own hash verified against the publisher's key.
// `published_root.go` made the same call for the same reason — *a false
// boolean a caller forgets to check is how an unsigned root gets treated as a
// signed one* — and here it buys `APP-17` directly: *a held release presented
// by a third party with and without the publisher's detached signature,
// attributed only with it.* A caller that wants to list without verifying
// takes `HeldRelease` and cannot accidentally render it as attributed; a
// caller that adopts must name the attributed type to compile.
//
// That ordering is `R13` as written: a host **[MAY]** list a catalog without
// verifying each release, and **[MUST]** verify before adopting one or
// presenting it as attributed.
package entitysdk

import (
	"context"
	hexenc "encoding/hex"
	"fmt"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk/publishedroot"
)

// Catalog is a decoded, shape-checked `app/application/catalog`, with the
// publisher it was read under.
//
// ⚠ **It is not a verified publication.** The catalog lies inside the
// publisher's published-root prefix (§3), so the publisher's signed root is
// what commits to these bytes — and checking that is a separate act, through
// [AppPeer.ReadPublishedRoot]. A caller that needs *"the publisher signed a
// root that commits to this catalog"* composes the two; this type claims only
// *"these bytes were at the publisher's catalog path and are a well-formed
// catalog."*
type Catalog struct {
	// Publisher is the namespace the catalog was read under.
	Publisher string
	// Entity is the catalog entity, with its recomputed content hash.
	Entity entity.Entity
	Data   CatalogData
}

// HeldRelease is a release this peer holds: decoded, shape-checked, and found
// at the §3 path whose hex segment is its own hash.
//
// **Held is a real state and it is most of what this host does** (R4). A
// holder keeps the bytes, shows them, and serves them onward, whether or not
// it can run them and whether or not it has attributed them.
type HeldRelease struct {
	// Publisher is the namespace the release was read under, which R1 and §3
	// make equal to the release's own `publisher` field — checked on read.
	Publisher string
	// Entity carries the RECOMPUTED content hash, so a caller comparing it
	// against a catalog entry or an adoption pin is comparing against the
	// bytes rather than against a claim.
	Entity entity.Entity
	Data   ReleaseData
}

// AttributedRelease is a [HeldRelease] whose publisher's detached signature
// over the release's own hash verified (R13).
//
// **A value of this type cannot be constructed without the check**, which is
// the point. See the package note.
type AttributedRelease struct {
	HeldRelease
	// Signature is what was verified, kept so a caller can record it.
	Signature types.SignatureData
	// SignaturePath is where it was resolved from. A host presenting
	// attribution to a person should be able to say where the evidence was,
	// and a third-party presentation (APP-17) is exactly the case where that
	// matters.
	SignaturePath string
}

// ReadApplicationCatalog reads and decodes `publisher`'s catalog at §3's
// pinned path.
//
// The read is a dispatched `tree:get` inside `publisher`'s namespace, so it
// works unchanged against a remote peer (after [AppPeer.Connect]) and against
// a local hold of that namespace — which is the same property that makes a
// third party able to present a publisher's catalog at all.
func (a *AppPeer) ReadApplicationCatalog(ctx context.Context, publisher string) (Catalog, error) {
	_ = ctx
	if publisher == "" {
		return Catalog{}, NewError(400, "invalid_peer", "publisher is empty")
	}
	path := ApplicationCatalogTreePath(publisher)
	ent, found, err := a.Get(path)
	if err != nil {
		return Catalog{}, WrapError(StatusOf(err), "catalog_get_failed", "tree:get "+path, err)
	}
	if !found {
		return Catalog{}, NewError(404, "no_catalog",
			"no catalog bound at "+path+" — this publisher lists no apps, which is a different fact "+
				"from a catalog that lists none")
	}
	data, err := CatalogFromEntity(ent)
	if err != nil {
		return Catalog{}, err
	}
	return Catalog{Publisher: publisher, Entity: ent, Data: data}, nil
}

// ReadApplicationRelease reads one release at §3's path and checks everything
// its own bytes and its own address can decide.
//
// Four checks, and the third is the one that is free here and expensive
// anywhere else:
//
//  1. the entity is an `app/application/release` and is well formed (§2.1,
//     R3, R9);
//  2. its `publisher` field equals the namespace it was read under — R1 makes
//     `publisher` the release's own field, and §3 puts a held copy at the
//     publisher's paths, so the two are equal wherever a conformant reader
//     finds a release. A release under one peer's namespace claiming another
//     publisher is not a release that moved;
//  3. **its recomputed hash equals the hex segment of the path it was found
//     at** — which is `R2`'s detectability and `APP-11`'s whole mechanism. A
//     publisher that rebinds different bytes at an existing release path is
//     caught by arithmetic rather than by anybody's memory;
//  4. its `id` equals the `id` segment.
//
// **It does not attribute the release.** That is [AppPeer.AttributeRelease],
// and R13 makes it a separate act.
func (a *AppPeer) ReadApplicationRelease(ctx context.Context, publisher, id string, release hash.Hash) (HeldRelease, error) {
	_ = ctx
	if publisher == "" {
		return HeldRelease{}, NewError(400, "invalid_peer", "publisher is empty")
	}
	if release.IsZero() {
		return HeldRelease{}, NewError(400, "invalid_release", "release hash is zero")
	}
	path := ApplicationReleaseTreePath(publisher, id, release)
	ent, found, err := a.Get(path)
	if err != nil {
		return HeldRelease{}, WrapError(StatusOf(err), "release_get_failed", "tree:get "+path, err)
	}
	if !found {
		// R2/R11: unlisting is not erasure, so a release path that does not
		// resolve is a different and worse fact than an app being gone from
		// the catalog — a publisher [MUST NOT] unbind it (APP-18).
		return HeldRelease{}, NewError(404, "no_release",
			"no release bound at "+path+" — R2 keeps a listed-or-formerly-listed release fetchable, "+
				"so this is either a release that never existed or a publisher that unbound one")
	}
	return checkHeldRelease(publisher, id, release, path, ent)
}

// checkHeldRelease is the four checks, factored out because a release also
// arrives from a catalog walk and from a third party's presentation, and one
// copy of a normative check is one copy more than two.
func checkHeldRelease(publisher, id string, wantHash hash.Hash, where string, ent entity.Entity) (HeldRelease, error) {
	data, err := ReleaseFromEntity(ent)
	if err != nil {
		return HeldRelease{}, err
	}

	computed, err := hash.ComputeFormat(releaseHashAlgorithm(ent, wantHash), ent.Type, ent.Data)
	if err != nil {
		return HeldRelease{}, WrapError(500, "hash_failed", "recompute release content hash", err)
	}
	if computed != wantHash {
		return HeldRelease{}, NewError(409, "release_path_hash_mismatch",
			fmt.Sprintf("the release at %s hashes to %s, not to the %s its path names — R2 forbids "+
				"binding different bytes at an existing release path, and the hex segment is what "+
				"makes that detectable", where, computed, wantHash))
	}
	ent.ContentHash = computed

	if data.Publisher != publisher {
		return HeldRelease{}, NewError(400, "release_publisher_mismatch",
			fmt.Sprintf("the release at %s declares publisher %s; R1 makes `publisher` the release's "+
				"own field and §3 puts a held copy at the publisher's paths, so a release found "+
				"under one namespace claiming another publisher is a different thing at that "+
				"address", where, data.Publisher))
	}
	if id != "" && data.ID != id {
		return HeldRelease{}, NewError(400, "release_id_mismatch",
			fmt.Sprintf("the release at %s declares id %q, not the %q its path names", where, data.ID, id))
	}
	return HeldRelease{Publisher: publisher, Entity: ent, Data: data}, nil
}

// releaseHashAlgorithm picks the hash function to recompute under.
//
// A release is authored under its publisher's process-global
// `content_hash_format` (v7.67 §2.3), so **the algorithm comes from the hash
// we are checking against, not from a default** — the same call
// `publishedroot.Check` makes, and for the same reason: a reader that assumes
// SHA-256 refuses every publisher who moved.
func releaseHashAlgorithm(ent entity.Entity, want hash.Hash) byte {
	if !want.IsZero() {
		return want.Algorithm
	}
	if !ent.ContentHash.IsZero() {
		return ent.ContentHash.Algorithm
	}
	return hash.AlgorithmSHA256
}

// AttributeRelease is `R13`: resolve the publisher's detached signature over
// the release's own hash and verify it against the publisher's key.
//
// ⚠ **The target is the RELEASE entity's hash, not the publisher's published
// root.** Those are two signatures over two different things; a host that
// checks the second and reports the first has attributed nothing. The draft
// says so in R13 in as many words, and it is the mistake available to anyone
// who already has a published-root reader — which is to say, to us.
//
// The key comes from the publisher's identity-form peer-id (V7 §1.5), so
// there is no key-distribution step. For a SHA-256-form peer-id, where
// nothing is derivable, pass the key with [WithPublisherKey].
//
// **`APP-17` is this function returning an error.** A third party presenting a
// held release without the publisher's signature gets a refusal here, and a
// caller that renders [HeldRelease] instead of [AttributedRelease] has
// presented it unattributed — which is the conformant outcome, not a failure.
func (a *AppPeer) AttributeRelease(ctx context.Context, held HeldRelease, opts ...PublishedRootOption) (AttributedRelease, error) {
	_ = ctx

	o := &publishedRootOpts{}
	for _, fn := range opts {
		fn(o)
	}
	pub, keyType, err := publisherKey(held.Publisher, o)
	if err != nil {
		return AttributedRelease{}, err
	}

	sigPath := ApplicationSignatureTreePath(held.Publisher, held.Entity.ContentHash)
	sigEnt, found, err := a.Get(sigPath)
	if err != nil {
		return AttributedRelease{}, WrapError(StatusOf(err), "signature_get_failed",
			"tree:get "+sigPath, err)
	}
	if !found {
		// The distinction `publish/bz11_verification_grant_test.go` earned
		// against SITE §7, applied here: a release whose signature cannot be
		// reached is UNATTRIBUTED, and that is not the same as unsigned.
		// Saying "unsigned" would report the publisher's omission for what is
		// our own failure to reach the evidence.
		return AttributedRelease{}, NewError(404, "unattributed_release",
			"no signature bound at "+sigPath+" — this release is UNATTRIBUTED, which is not the same "+
				"claim as unsigned: R13 puts the publisher's detached signature there, and a reader "+
				"that cannot reach it has not learned the publisher did not write one")
	}

	sig, err := publishedroot.VerifySignatureOver("release", sigPath, held.Entity, sigEnt, pub, keyType)
	if err != nil {
		return AttributedRelease{}, sdkError(err)
	}
	return AttributedRelease{HeldRelease: held, Signature: sig, SignaturePath: sigPath}, nil
}

// PayloadBlob is a resolved payload: the bytes, and where the namespace
// binding that led to them was.
type PayloadBlob struct {
	Hash  hash.Hash
	Bytes []byte
	// NamespaceKey is the §6.4.2 binding the catalog's `content_namespace`
	// implies for this hash, peer-qualified. Recorded because the live road's
	// promise (§3) is that this binding exists, and a reader that resolved
	// the payload some other way has not checked it.
	NamespaceKey string
}

// ResolveApplicationPayload fetches a release's payload blob through the
// content namespace the catalog declares (§3's live road).
//
// Two steps, in this order, and the order is the whole content of the
// function:
//
//  1. **Check the §6.4.2 namespace binding.** `EXTENSION-CONTENT` §6.4.2
//     binds each hash at `{namespace}/{hex(H)}`, so the live road's promise —
//     *every blob a listed release names is bound in the namespace the catalog
//     declares* — is one `tree:get` away from being checked rather than
//     assumed. A publisher whose catalog declares a namespace its payload is
//     not bound in has published a catalog that is false about its own road.
//  2. **Fetch the closure by hash and reassemble.** Content addressing is what
//     makes `APP-3` — *a fetched payload whose hash differs from
//     `release.payload`* — a refusal rather than a check: the store will not
//     hand back bytes under a hash they do not have.
//
// ⛔ **What this does NOT establish, and it is the honest half.**
// `system/content:get` carries no namespace (`ContentGetRequestData` is
// `{hashes}` and nothing else), so step 2 is hash-addressed against the
// publisher's handler. Step 1 is therefore the only namespace evidence in the
// chain, and on a flat deployment it is evidence about the publisher's
// bindings rather than about what the read was scoped to. **That is `A-15` /
// `A-20`'s gap, now ruled** (arch, 2026-11-03: the folder grant is the byte
// grant, and membership is checked against the handler's own record) — and
// `R16` is the rule that keeps a reader from over-reading this: a static
// publication has no reader to grant, so **nothing reachable from one is
// private, and a declared namespace is not a confidentiality claim.**
func (a *AppPeer) ResolveApplicationPayload(ctx context.Context, cat Catalog, held HeldRelease) (PayloadBlob, error) {
	if cat.Publisher != held.Publisher {
		return PayloadBlob{}, NewError(400, "catalog_publisher_mismatch",
			fmt.Sprintf("the catalog is %s's and the release is %s's; the content namespace a catalog "+
				"declares covers the releases that catalog lists", cat.Publisher, held.Publisher))
	}
	payload := held.Data.Payload
	nsKey := "/" + cat.Publisher + "/" + cat.Data.ContentNamespace + "/" +
		hexenc.EncodeToString(payload.Bytes())

	if _, found, err := a.Get(nsKey); err != nil {
		return PayloadBlob{}, WrapError(StatusOf(err), "namespace_binding_get_failed",
			"tree:get "+nsKey, err)
	} else if !found {
		return PayloadBlob{}, NewError(404, "payload_not_in_declared_namespace",
			fmt.Sprintf("the release's payload %s is not bound at %s, which the catalog's "+
				"content_namespace %q implies under EXTENSION-CONTENT §6.4.2 — on the live road "+
				"§3 REQUIRES that binding, so the catalog is false about its own road",
				payload, nsKey, cat.Data.ContentNamespace))
	}

	// ⭐ **The namespace the catalog DECLARED, not the default.** This call
	// passed no namespace until 2026-11-22 and the helper hard-coded
	// `system/content` — eight lines below a check that resolves the
	// binding under `cat.Data.ContentNamespace`. So the code verified the
	// payload was bound where the catalog said, then fetched it from
	// somewhere else, and the two agreed only because every publisher used
	// the default. A declared field read by one check and ignored by the
	// next is the quiet half of AP125's shape.
	if err := a.ContentAt(cat.Publisher).FetchBlobClosure(ctx, cat.Data.ContentNamespace, payload); err != nil {
		return PayloadBlob{}, WrapError(StatusOf(err), "payload_fetch_failed",
			fmt.Sprintf("fetch the payload closure for %s from %s", payload, cat.Publisher), err)
	}
	bytes, found, err := ResolveBlobBytes(a.RawContentStore(), payload)
	if err != nil {
		return PayloadBlob{}, WrapError(500, "payload_reassemble_failed",
			"reassemble payload "+payload.String(), err)
	}
	if !found {
		return PayloadBlob{}, NewError(404, "payload_missing",
			"the payload closure for "+payload.String()+" fetched without error and the blob is not "+
				"in the store — a fetch that reports success and leaves nothing is the one failure "+
				"a caller cannot see from its own return value")
	}
	return PayloadBlob{Hash: payload, Bytes: bytes, NamespaceKey: nsKey}, nil
}

// SelfListedApplications lists what THIS peer has under its own
// `app/application/` namespace.
//
// **It exists so `R7` can fail.** R7 is a refusal to build, not a feature to
// omit:
//
//	[MUST NOT] A host lists or binds an app it holds under its own
//	`app/application/` namespace, or binds its blobs in its own published
//	content namespace, as a side effect of fetching, caching, previewing or
//	adopting it.
//
// A refusal that is implemented by *not writing any code* is indistinguishable
// from one that was never considered, and it stays that way right up to the
// commit that adds a convenience write. So `APP-8`'s local arm is this
// function returning empty after a fetch-and-adopt, and a gate asserts it.
//
// ⚠ **This is the arm a HOLDER can check. The other arm — that the holder's
// own published content namespace does not carry the publisher's blobs — the
// draft itself says cannot yet be demonstrated** on a host whose content store
// answers by hash regardless of namespace (§11): *until it can refuse, holding
// and serving look the same.* Do not quote this function as covering it.
func (a *AppPeer) SelfListedApplications() ([]Entry, error) {
	prefix := "/" + a.PeerID() + "/app/application/"
	entries, err := a.List(prefix)
	if err != nil {
		return nil, WrapError(StatusOf(err), "self_listing_failed", "tree:list "+prefix, err)
	}
	return entries, nil
}
