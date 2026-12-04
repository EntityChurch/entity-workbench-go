package entitysdk

import (
	"fmt"
	"time"

	"go.entitychurch.org/entity-core-go/core/capability"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/peer"
	"go.entitychurch.org/entity-core-go/core/types"
)

// keepSignature persists a signature entity AND binds it at the V7 §3.5
// invariant pointer for its target — `system/signature/{target_hex}` in
// the local peer's namespace.
//
// ⛔ **A content-store `Put` alone does not make a signature findable,
// and for eight months this SDK assumed it did.** The reason is worth
// stating exactly, because the loose version of it ("a verifier resolves
// through the location index") is wrong about who reads what:
//
//   - A content store is addressed BY CONTENT HASH. A cap's granter and
//     grantee are hashes carried inside the cap entity, so an identity is
//     an ordinary `cs.Get` — but a detached signature's hash is named by
//     NOTHING. Its content is `{target, signer, signature_bytes}`, and
//     `signature_bytes` cannot be recomputed without the private key. So
//     no verifier can derive the hash to look it up. **An unindexed
//     signature is not "hard to find"; it is unaddressable.** That is why
//     the pointer exists, and it is why a `Put` with no bind is a no-op
//     for every reader.
//   - `VerifyChain` reads only `included` (`core/capability/delegation.go`,
//     `signaturesOver`). It never touches the location index. What reads
//     the index is the BUNDLER on the signing side —
//     `capability.CollectChainBundle` → `findBoundSignature` →
//     `li.Get(types.InvariantSignaturePath(signerPeerID, target))` — which
//     is what assembles `included` in the first place, and which treats an
//     absent pointer exactly like an absent signature.
//
// ⇒ **There are exactly two ways to make a detached signature reachable,
// and the bug was using neither**: bind it at the pointer (this function —
// for anything that may be verified later, or by someone else), or hand it
// to the caller for `included` (what `mintSubscriberToken` does, and what
// core-go's own `mintDeliverToken` does by returning cap + sig + identity
// — `core/protocol/local.go:595`). So the signature existed, verified, and
// was unreachable.
//
// It stayed invisible because nothing verified a locally-minted
// capability. core-go `c540e33` (*verify a stored dispatch_capability at
// install and at every advance*, cut A / G-A4) made the install path
// verify, and **ten entitysdk tests went red at once** with
// `capability_denied: no signature found for capability …`. The check
// itself is as old as the first public release; what changed is that it
// is now reached.
//
// ⛔ **THE AUTHORITY FOR THIS IS THE SPEC, NOT THE KERNEL — corrected
// 2026-11-11.** This comment used to say *"this is the binding core-go's
// own peer bootstrap does, so the convention is the kernel's rather than
// ours"*, citing `core/peer/peer.go`. That is how the fix was *found* and
// it is the wrong thing to cite, because it reads as a convention we
// matched when it is a **normative MUST we had violated.**
// `ENTITY-CORE-PROTOCOL` §3.5, normative since **v7.44**, says it
// directly and gives our own rationale back to us:
//
//	"a system/capability/token that can appear as a link … in an
//	 authority chain that is transported and re-verified away from its
//	 issuer … MUST have its signature discoverable at the invariant
//	 pointer path. Rationale: the only general, peer-agnostic mechanism
//	 that finds a detached signature to bundle it into transport is the
//	 invariant pointer path constructed from (signer, target). …
//	 **This binds the extension that locally mints such a cap** (rather
//	 than receiving it): it MUST bind the signature at the invariant
//	 pointer path."
//
// §7.45 generalizes it as *discovery locality*: anything core machinery
// must **discover** rather than fetch by a hash it already holds is
// either observationally recorded or reachable by a core-general
// constructable path. ⇒ **the design is right, it was specified, and we
// converged on it by copying a neighbour instead of reading the rule** —
// which is the one failure mode D12 (*read canonical sources*) exists
// for. Cite §3.5 here; the kernel is corroboration.
//
// ⚠ It is NOT routed through `system/signature:keep`, and that is a
// kernel gap rather than a spec gap: §6.2's signature handler is fully
// specified (0.8.3.31 / 0.8.3.32, down to the error ladder and the
// own-vs-remote distinction), and **there is no `ext/signature` in
// core-go** — so there is no handler to route to. Until there is, §3.5
// and §6.5's *"a peer that stores a signature stores it at the §3.5
// invariant pointer"* make the direct bind correct, not a shortcut. Keep
// the write in this one helper so the switch is one edit.
func keepSignature(p *peer.Peer, target hash.Hash, sigEnt entity.Entity) error {
	if _, err := p.Store().Put(sigEnt); err != nil {
		return fmt.Errorf("persist signature over %s: %w", target, err)
	}
	// ⚠ **Two different path helpers, and they agree — verified, not
	// assumed.** We bind the RELATIVE `LocalSignaturePath` while the
	// bundler resolves the ABSOLUTE `InvariantSignaturePath(signer,
	// target)`. They meet because `Peer.LocationIndex()` returns the
	// NAMESPACED index (`core/peer/peer.go:401` — `locationIndex` and
	// `namespacedIndex` are the same value), which canonicalizes an
	// unqualified path to `/{localNS}/…` per V7 §1.5, and `localNS` is
	// `string(kp.PeerID())` — the same derivation `findBoundSignature`
	// performs from the signer's public key. Bind through the raw inner
	// index instead and this silently writes a key nobody reads.
	if err := p.LocationIndex().Set(types.LocalSignaturePath(target), sigEnt.ContentHash); err != nil {
		return fmt.Errorf("bind signature over %s at its invariant pointer: %w", target, err)
	}
	return nil
}

// recordRootIssuance writes the issuance record for a root capability
// this peer has just signed — `system/capability/issued/{hex(h)}` → h,
// in the local peer's namespace.
//
// ⛔ **A root with no issuance record is refused `403
// capability_denied`, and the token verifies perfectly.** core
// post-0.8.3.33 **-K** (§5.1 issuance records, §5.5 root trust) makes a
// root this peer signed honored *only while this peer holds its own
// record of having issued it*. Before -K, root trust consulted nothing
// stored, so a token was its own evidence and a peer that kept its key
// and lost its tree re-admitted every root it had ever issued — revoked
// ones included (keystone F271). The record is written before the root
// leaves the peer.
//
// **A record is not authority, and three distinctions matter:** a root
// still needs its signature and its chain (`VerifyChain`); a record
// cannot un-revoke, because `IsRevoked` is consulted beside it and never
// instead; and a record may be dropped at any time, after which the root
// is refused — which is not revocation.
//
// ⚠ **This is the SECOND pointer the kernel looks at that a mint has to
// write, and we shipped the first one unwritten for eight months** —
// see `keepSignature` above, where the signature existed, verified, and
// was unreachable because nothing bound it at the V7 §3.5 invariant
// pointer. Same shape, same cost: a thing minted correctly and not bound
// where the reader looks. That is why both live in this one file, next
// to each other: **a new root-minting site needs both calls, and the
// place to find that out is here.**
//
// Absent-by-design cases are left to the caller: a token WITH a parent
// is not a root and `capability.RecordIssuance` refuses it by name, so
// callers that may mint either must only call this for the root case.
func recordRootIssuance(p *peer.Peer, root entity.Entity) error {
	if err := capability.RecordIssuance(p.Store(), p.LocationIndex().Set, root); err != nil {
		return fmt.Errorf(
			"record issuance of root %s (without it this peer refuses every "+
				"delivery under it, core -K §5.5): %w", root.ContentHash, err)
	}
	return nil
}

// MintChainCapability mints a single-sig self-capability scoped to
// the supplied grants and persists the resulting cap entity + its
// signature in the local content store. The returned entity's
// content hash is suitable as the `dispatch_capability` on
// continuations the local peer installs.
//
// **Why not OwnerCapability?** The peer's owner cap is wildcard
// across all four grant dimensions (handlers / operations /
// resources / peers). Using it as `dispatch_capability` on a chain
// means any step in the chain — and any peer participating in
// cross-peer delivery — can act with the full peer's authority.
// That's drastic overreach for a chain that only needs to read
// specific paths and write into a specific prefix. Owner-cap is
// fine for development; chains in real deployments need scoped
// caps so the capability surface is exercised the way production
// peers depend on it.
//
// **Granter / grantee shape.** This helper mints a self-cap:
// granter and grantee are both the local peer's identity hash.
// The chain installer's identity (also local) appears in the cap's
// authority chain by construction, so the R1 creator-authorization
// check at continuation install time (EXTENSION-CONTINUATION §3.2
// step 4) passes.
//
// **Persistence and revocation.** The cap entity is content-
// addressed and persisted in the content store; its signature
// is persisted as a sibling entity. The helper does NOT bind the
// cap at a tree path — callers that want revocation support
// (V7 §5.1) should write the cap at a stable tree path so the
// `is_revoked` walk can find the root. Recommended path
// convention: `system/capability/grants/chain/{chain-id}`. For
// short-lived chains where the cap is delivered alongside each
// EXECUTE and never persisted at a tree path, the cap's content-
// store row is sufficient and revocation is by entity-store
// removal (out of scope for v1).
//
// **CreatedAt non-determinism.** The cap embeds `CreatedAt` per
// CapabilityTokenData's required fields. Each mint produces a
// distinct cap. This is a known issue tracked in
// PROPOSAL-RESTART-EQUIVALENCE §5.4 (static-grant / runtime-token
// split). For chain caps it's bounded: the cap is minted ONCE per
// chain install, persisted to the content store, and referenced
// thereafter by hash. Peer restart does not re-mint — the same
// cap entity is read back. So this helper doesn't contribute to
// the per-restart leak described in §5.4.
func (a *AppPeer) MintChainCapability(grants []types.GrantEntry) (entity.Entity, error) {
	if len(grants) == 0 {
		return entity.Entity{}, NewError(400, "invalid_grants",
			"MintChainCapability requires at least one grant")
	}
	id := a.peer.Identity()
	tok := types.CapabilityTokenData{
		Grants:    grants,
		Granter:   types.SingleSigGranter(id.ContentHash),
		Grantee:   id.ContentHash,
		CreatedAt: uint64(time.Now().UnixMilli()),
	}
	if err := tok.ValidateStructure(); err != nil {
		return entity.Entity{}, WrapError(400, "invalid_token", "validate cap structure", err)
	}
	capEnt, err := tok.ToEntity()
	if err != nil {
		return entity.Entity{}, WrapError(500, "encode_cap", "encode capability token", err)
	}
	cs := a.peer.Store()
	if _, err := cs.Put(capEnt); err != nil {
		return entity.Entity{}, WrapError(500, "persist_cap", "persist capability token", err)
	}
	// Sign the cap with the local peer's keypair and keep the signature at
	// its invariant pointer, which is where a chain walk resolves it.
	kp := a.peer.Keypair()
	sig := kp.Sign(capEnt.ContentHash.Bytes())
	sigData := types.SignatureData{
		Target:    capEnt.ContentHash,
		Signer:    id.ContentHash,
		Signature: sig,
	}
	sigEnt, err := sigData.ToEntity()
	if err != nil {
		return entity.Entity{}, WrapError(500, "encode_signature",
			"encode capability signature", err)
	}
	if err := keepSignature(a.peer, capEnt.ContentHash, sigEnt); err != nil {
		return entity.Entity{}, WrapError(500, "persist_signature",
			"keep capability signature", err)
	}
	// This cap's whole purpose is to be a continuation's
	// `dispatch_capability`, and that is one of the three places core-go
	// gates on root trust: `ext/continuation/install.go` at install and
	// `core/protocol/local.go` on every stored-capability dispatch both
	// call `capability.IssuedHere`. Without the record the chain verifies
	// and is then refused `403 capability_denied`. See recordRootIssuance.
	if err := recordRootIssuance(a.peer, capEnt); err != nil {
		return entity.Entity{}, WrapError(500, "record_issuance",
			"record issuance of chain capability", err)
	}
	return capEnt, nil
}

// MintChainCapabilityBound is the bound variant: mints the cap and
// also writes it at the given tree path so revocation walks
// (V7 §5.1) can find the root. Use this for chains whose dispatch
// caps are long-lived (Phase E mount caps, Phase C follow caps).
//
// The convention `system/capability/grants/chain/{chain-id}` keeps
// chain caps under a discoverable subtree; the path is opaque to
// the capability system itself (V7 §5.1 calls it "implementation-
// defined" for non-handler-grant capabilities).
func (a *AppPeer) MintChainCapabilityBound(grants []types.GrantEntry, treePath string) (entity.Entity, error) {
	if treePath == "" {
		return entity.Entity{}, NewError(400, "invalid_path",
			"MintChainCapabilityBound requires a non-empty tree path")
	}
	capEnt, err := a.MintChainCapability(grants)
	if err != nil {
		return entity.Entity{}, err
	}
	// Bind via PutEntity so the location index is updated and
	// downstream observers see the binding event.
	if _, err := a.PutEntity(treePath, capEnt); err != nil {
		return entity.Entity{}, WrapError(500, "bind_cap",
			fmt.Sprintf("bind capability at %s", treePath), err)
	}
	return capEnt, nil
}
