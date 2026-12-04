// Share records — APP-CONVENTION-SHARE v0.1 (arch `bb86cd1`, routed as
// ROUTING-2026-08-18-i §4).
//
// A share is a **titled grant** over the sharer's own content, plus a
// record that makes it addressable and enumerable. Three facts drive
// every decision in this file, and each is a MUST in the convention:
//
//  1. **The audience is the minted token's `grantee`.** Never the
//     grant's `peers` scope. See ValidateShareGrants — we refuse rather
//     than emit a grant that DENYs at the cross-peer seam.
//  2. **The type tag is the cross-impl contract, not the path.**
//     Cross-peer aggregation is a `type_filter` query with NO peer
//     filter, so the tag is the index key. A tag under our own app
//     prefix would make browser<->go aggregation impossible even with a
//     perfect mirror (§2).
//  3. **A group audience is a snapshot at authoring time**, materialized
//     as one audience-entry + one minted token per member. There is no
//     group identifier anywhere in the check path (§3), and a member who
//     joins later receives nothing until the share is re-authored — a
//     gap an implementation MUST surface rather than imply away (§3.2).
//
// NOT LOCKED: `ShareFollowData.Strategy` (§5). The follow vocabulary
// awaits convergence with entity-browser-rust; the rest of the
// convention is settled and this field's openness does not extend to it.
package entitysdk

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// The `app/share/*` type vocabulary (§2). These strings are the
// cross-implementation contract — they are the `type_filter` index key
// that makes a share authored in Go visible to a Rust consumer. Do not
// re-prefix them under an application namespace, and do not move them
// under `system/` (a convention adds no kernel surface).
const (
	TypeShareRecord   = "app/share/record"
	TypeShareAudience = "app/share/audience-entry"
	TypeShareFollow   = "app/share/follow"

	// TypeSharePublication is §2.5's audience-less share: `share-record`
	// **minus `audience`, and nothing else differs**. We do not EMIT one —
	// every share this product authors names a peer — but we read them,
	// because `entity-browser-rust` emits this type for the public case as
	// of their 2026-09-10 `app/share/*` alignment, and before this constant
	// existed our offer reader rejected it as *"unexpected type"* and
	// reported the peer's conformant record as malformed.
	//
	// **It is NOT a record with an empty audience, and conflating the two is
	// what `SHARE-7` exists to fail on.** §2.2 keeps an empty `audience`
	// array meaning *"an authored share with no members yet"* — i.e.
	// self-only — so decoding a publication into `ShareRecordData{}` would
	// turn *"anyone may fetch this"* into *"nobody may"* or, read the other
	// way round, turn a self-only record into a public one. The two are
	// separate types precisely so that confusion is not expressible.
	TypeSharePublication = "app/share/publication"
)

// Share target tags (§2.2). TAGGED so there is no untagged ambiguity
// between "a content-addressed object" and "a subtree".
const (
	ShareTargetBlob   = "blob"
	ShareTargetPrefix = "prefix"
)

// Audience origin values (§2.3). Informative, for UI only — `group`
// records that a group membership produced this entry AT AUTHORING
// TIME. It is never resolved at check time.
const (
	AudienceOriginDirect = "direct"
	AudienceOriginGroup  = "group"
)

// ShareTarget is what is shared — a tagged union (§2.2).
//
// The record does NOT restate the grant's scope: the grant is the
// authority and the record is the label. **A consumer MUST NOT infer
// authorization from the record.**
type ShareTarget struct {
	Tag  string     `cbor:"tag"`
	Hash *hash.Hash `cbor:"hash,omitempty"` // blob-target
	Path string     `cbor:"path,omitempty"` // prefix-target
}

// BlobTarget shares one content-addressed object.
func BlobTarget(h hash.Hash) ShareTarget { return ShareTarget{Tag: ShareTargetBlob, Hash: &h} }

// PrefixTarget shares a subtree.
func PrefixTarget(path string) ShareTarget {
	return ShareTarget{Tag: ShareTargetPrefix, Path: path}
}

// Validate checks the tagged-union discipline: exactly one arm, and the
// arm's field present.
func (t ShareTarget) Validate() error {
	switch t.Tag {
	case ShareTargetBlob:
		if t.Hash == nil || t.Hash.IsZero() {
			return NewError(400, "invalid_share_target",
				"blob-target carries no hash (APP-CONVENTION-SHARE §2.2)")
		}
		if t.Path != "" {
			return NewError(400, "invalid_share_target",
				"blob-target also carries a path; the target is a tagged union with exactly one arm (§2.2)")
		}
	case ShareTargetPrefix:
		if t.Path == "" {
			return NewError(400, "invalid_share_target",
				"prefix-target carries no path (APP-CONVENTION-SHARE §2.2)")
		}
		if t.Hash != nil {
			return NewError(400, "invalid_share_target",
				"prefix-target also carries a hash; the target is a tagged union with exactly one arm (§2.2)")
		}
	default:
		return NewError(400, "invalid_share_target",
			fmt.Sprintf("share target tag %q is neither %q nor %q (§2.2)",
				t.Tag, ShareTargetBlob, ShareTargetPrefix))
	}
	return nil
}

// AudienceEntryData is one audience member's binding within a record
// (§2.3). `Grantee` IS the audience — it matches the minted token's
// grantee, which §5.2 step 3 hard-DENYs unless it equals the executing
// author.
//
// This struct is the entry's `data` MAP ONLY. On the wire an audience entry
// is a whole entity — see AudienceList.
type AudienceEntryData struct {
	Grantee string `cbor:"grantee"`
	Via     string `cbor:"via,omitempty"`
	AddedAt uint64 `cbor:"added_at"`
}

// AudienceList is a record's `audience` — and the reason it is its own type
// with its own codec is that **each element is a WHOLE ENTITY on the wire**,
// not the bare `data` map.
//
// §2.2 declares `audience: [* audience-entry]` and §2.3 declares
//
//	audience-entry = { type: "app/share/audience-entry",
//	                   data: { grantee, ? via, added_at } }
//
// The convention distinguishes the two shapes one CDDL block apart, which is
// the whole argument for this type existing: `share-target`'s arms are bare
// inline maps with **no `type` key** (`blob-target = { tag, hash }`), and
// `audience-entry` is not one. We emitted the bare form for as long as this
// type has existed, and every gate we had was green because our hand-built
// fixtures and our decoder were wrong in the same direction. It was caught by
// entity-browser-rust's own bytes arriving (ask `B-7`) —
// `share_crossimpl_test.go`.
//
// **Corrected here rather than routed**, because the convention decides it
// outright: theirs matches the CDDL and ours did not. Same call as the `sites/`
// placement (AP96).
type AudienceList []AudienceEntryData

// audienceEntryEnvelope is the wire form of one element. Key order is the
// canonical one ECF produces (`data` before `type`); nothing here relies on
// struct field order.
type audienceEntryEnvelope struct {
	Data AudienceEntryData `cbor:"data"`
	Type string            `cbor:"type"`
}

// MarshalCBOR writes each entry as a whole `app/share/audience-entry` entity.
//
// A nil list still writes `[]` and never `null`: §2.2 gives the **present and
// empty** array the meaning *"an authored share with no members yet"* — the
// self-only state — and an absent or null key is a publication's shape, which
// is the opposite meaning. SHARE-7 is the vector that fails on the confusion.
func (l AudienceList) MarshalCBOR() ([]byte, error) {
	out := make([]audienceEntryEnvelope, 0, len(l))
	for _, a := range l {
		out = append(out, audienceEntryEnvelope{Data: a, Type: TypeShareAudience})
	}
	return ecf.Encode(out)
}

// audienceWire admits both arms in one pass. The two shapes have disjoint key
// sets, so the discrimination is exact rather than heuristic.
type audienceWire struct {
	// The conformant arm.
	Type string            `cbor:"type"`
	Data AudienceEntryData `cbor:"data"`
	// The legacy arm — OUR OWN pre-2026-09-13 emission, which put the entry's
	// data fields at the top level of the element.
	Grantee string `cbor:"grantee"`
	Via     string `cbor:"via"`
	AddedAt uint64 `cbor:"added_at"`
}

// UnmarshalCBOR reads the conformant form and, READ-ONLY, the legacy bare-data
// form this SDK used to write.
//
// The legacy arm is a migration, not leniency (cf. AP33): those bytes are in
// real trees on real peers because we put them there, and every share offer an
// operator has ever authored is in that shape. It is never written back — the
// next `SaveShareOffer` for a root emits the conformant form — which is the
// same posture as the `content-type` → `content_type` window-state fix: the
// new spelling is written, the old one is read and then gone.
//
// A malformed element (neither arm) is an ERROR. Turning one into an entry
// with an empty grantee would put a member nobody named into an audience.
func (l *AudienceList) UnmarshalCBOR(b []byte) error {
	var wire []audienceWire
	if err := ecf.Decode(b, &wire); err != nil {
		return err
	}
	out := make(AudienceList, 0, len(wire))
	for i, w := range wire {
		switch {
		case w.Type == TypeShareAudience && w.Data.Grantee != "":
			out = append(out, w.Data)
		case w.Type == "" && w.Grantee != "":
			// Legacy. See the doc comment.
			out = append(out, AudienceEntryData{Grantee: w.Grantee, Via: w.Via, AddedAt: w.AddedAt})
		default:
			return NewError(400, "invalid_share_record",
				fmt.Sprintf("audience element %d is neither an %s entity nor this SDK's legacy "+
					"bare-data form (APP-CONVENTION-SHARE §2.3)", i, TypeShareAudience))
		}
	}
	*l = out
	return nil
}

// ShareRecordData is the share itself (§2.2).
type ShareRecordData struct {
	Title     string       `cbor:"title"`
	Target    ShareTarget  `cbor:"target"`
	Audience  AudienceList `cbor:"audience"`
	Note      string       `cbor:"note,omitempty"`
	CreatedAt uint64       `cbor:"created_at"`
}

// SharePublicationData is §2.5's audience-less share — `ShareRecordData`
// with the `audience` field removed and nothing else changed.
//
// **A publication carrying an `audience` field is invalid** (§2.5), which is
// why this is its own struct rather than the record struct with the field left
// nil: a shared struct would decode an invalid entity into a valid-looking
// value and lose the only thing that distinguishes the two types.
//
// Read-only on our side. We author no publications, so there is no `ToEntity`
// here — adding one is a product decision (it means offering a folder to
// anyone who can reach us) and not a codec convenience.
type SharePublicationData struct {
	Title     string      `cbor:"title"`
	Target    ShareTarget `cbor:"target"`
	Note      string      `cbor:"note,omitempty"`
	CreatedAt uint64      `cbor:"created_at"`
}

// Validate enforces §2.5's shape. The target rules are §2.2's, unchanged —
// the split is on the audience model and on nothing else.
func (d SharePublicationData) Validate() error {
	if err := d.Target.Validate(); err != nil {
		return err
	}
	if d.CreatedAt == 0 {
		return NewError(400, "invalid_share_publication",
			"publication carries no created_at; it is REQUIRED (APP-CONVENTION-SHARE §2.5)")
	}
	return nil
}

// ShareFollowData is a consumer's subscription to another peer's share
// (§2.4). **Strategy is NOT LOCKED** — §5 leaves the vocabulary
// undefined on purpose pending peer convergence. Do not read the rest of
// the convention's firmness as extending to it.
type ShareFollowData struct {
	Publisher string     `cbor:"publisher"`
	Record    hash.Hash  `cbor:"record"`
	Strategy  string     `cbor:"strategy,omitempty"`
	Since     *hash.Hash `cbor:"since,omitempty"`
}

// ToEntity encodes the record as an `app/share/record` entity.
func (d ShareRecordData) ToEntity() (entity.Entity, error) {
	if err := d.Validate(); err != nil {
		return entity.Entity{}, err
	}
	return encodeAsEntity(TypeShareRecord, d)
}

// ToEntity encodes an `app/share/audience-entry` entity.
func (d AudienceEntryData) ToEntity() (entity.Entity, error) {
	if d.Grantee == "" {
		return entity.Entity{}, NewError(400, "invalid_audience_entry",
			"audience-entry has no grantee; the grantee IS the audience (§2.3)")
	}
	return encodeAsEntity(TypeShareAudience, d)
}

// ToEntity encodes an `app/share/follow` entity.
func (d ShareFollowData) ToEntity() (entity.Entity, error) {
	if d.Publisher == "" {
		return entity.Entity{}, NewError(400, "invalid_follow", "follow names no publisher (§2.4)")
	}
	return encodeAsEntity(TypeShareFollow, d)
}

// Validate enforces the record-shape rules of §2.2.
//
// An EMPTY audience is legal — "an authored share with no members yet"
// is explicitly permitted by the CDDL. What is not legal is a malformed
// target or a duplicate grantee.
func (d ShareRecordData) Validate() error {
	if d.Title == "" {
		return NewError(400, "invalid_share_record",
			"share record has no title (§2.2); the title is human-facing and NOT an identifier")
	}
	if err := d.Target.Validate(); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(d.Audience))
	for i, a := range d.Audience {
		if a.Grantee == "" {
			return NewError(400, "invalid_share_record",
				fmt.Sprintf("audience entry %d has no grantee (§2.3)", i))
		}
		if _, dup := seen[a.Grantee]; dup {
			return NewError(400, "invalid_share_record",
				fmt.Sprintf("audience lists grantee %q twice; one entry per member, each with its own "+
					"minted token (§3)", a.Grantee))
		}
		seen[a.Grantee] = struct{}{}
		switch a.Via {
		case "", AudienceOriginDirect, AudienceOriginGroup:
		default:
			return NewError(400, "invalid_share_record",
				fmt.Sprintf("audience entry %d has via=%q; §2.3 admits only %q or %q",
					i, a.Via, AudienceOriginDirect, AudienceOriginGroup))
		}
	}
	return nil
}

// HasGroupDerivedMembers reports whether any audience entry was derived
// from a group membership at authoring time.
//
// **This is the join-side gap predicate (§3.2), and it exists to be
// rendered.** A member who joins the group AFTER the share is authored
// receives nothing until someone re-authors it — a group audience is a
// snapshot, not a live binding. An implementation MUST surface that in
// the UI rather than implying it away, so a renderer calls this and says
// so. It is not decoration.
func (d ShareRecordData) HasGroupDerivedMembers() bool {
	for _, a := range d.Audience {
		if a.Via == AudienceOriginGroup {
			return true
		}
	}
	return false
}

// ShareGrants builds the grant entries for a share of the sharer's own
// content — the "what is shared / how may it be touched" half of §1.
//
// **`Peers` is deliberately left nil, and that is normative** (§1.1).
// `peers` is the NETWORK dimension — which peer the grant may be used
// *against* — matched against the peer extracted from the request URI.
// For a share of our own content on our own peer, absent already means
// `{include: [local_peer_id]}`, which is exactly right. Populating it
// with the audience makes every cross-peer presentation DENY 403 with no
// indication which dimension was wrong, and it PASSES local testing,
// because locally root/grantee/granter collapse onto one identity.
//
// Operations default to read-only; a share that hands out write is an
// explicit act by the caller.
//
// ⛔ **Three defects were fixed here on 2026-11-23 and all three had
// shipped in the exported API since this function was written.** None had
// a caller outside tests — `AuthorShare` is the only one, and the product
// flow authorizes through the policy table — so nothing failed. They are
// named rather than quietly corrected because each is a different class:
//
//  1. **`operations` was defaulted to `{"tree:get", "content:get"}`, in
//     the OPERATIONS dimension, which matches bare operation names.**
//     `handlers` and `operations` are separate dimensions (protocol §3.6,
//     which §1.1's own table points at), and `idScopeMatches` compares
//     for equality unless the pattern ends `/*` — so
//     `matchesIDScope("get", {include: ["tree:get"]})` is **false** and
//     ⭐ **the default share grant authorized nothing at all.** A
//     `handler:op` pair reads like a scoping and is a typo in a
//     namespace that has no idea it is being addressed.
//  2. **A blob target set `resource = "*"`** — for `system/tree` AND
//     `system/content`, i.e. the whole tree and every bound hash, from a
//     gesture that means *share this one blob*.
//  3. **Its stated reason was false**, and that is the durable part: *"the
//     resource dimension cannot name a hash"*. `EXTENSION-CONTENT` §6.4.2
//     binds every ingested hash at `{namespace}/{hex(H)}`, **which is a
//     path a resource pattern names like any other** — the same
//     correction this repo made for `PublicSiteGrants` the day before.
//     A confident architectural sentence closed the question (AP45), and
//     the wildcard it justified outlived the fact.
//
// ⚠ **A blob bound in a non-default namespace needs
// [ShareGrantsInNamespace].** The default is `system/content`, which is
// where a published closure lives; a folder's bytes live elsewhere on
// purpose, and granting against the wrong namespace authorizes nothing —
// which a per-leaf check reports as *not held*, never as a refusal.
func ShareGrants(target ShareTarget, operations []string) ([]types.GrantEntry, error) {
	return ShareGrantsInNamespace(target, operations, DefaultContentNamespace)
}

// DefaultContentNamespace is the namespace a published closure is bound
// in — `EXTENSION-CONTENT` §6.4's default, and the one a blob share
// assumes unless told otherwise.
const DefaultContentNamespace = "system/content"

// ShareGrantsInNamespace is [ShareGrants] for a blob held in a namespace
// other than the default. For a prefix target the namespace is unused.
func ShareGrantsInNamespace(target ShareTarget, operations []string, namespace string) ([]types.GrantEntry, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	if len(operations) == 0 {
		// Read-only, as bare operation names. `get` is what both
		// handlers call the read; `list` is deliberately NOT included —
		// enumerating a prefix is a disclosure of its own and a share
		// that wants it says so.
		operations = []string{"get"}
	}
	for _, op := range operations {
		if strings.Contains(op, ":") {
			return nil, NewError(400, "share_operation_is_a_pair", fmt.Sprintf(
				"share operation %q names a handler and an operation. `operations` is its own "+
					"grant dimension (ENTITY-CORE-PROTOCOL §3.6) and is matched against bare "+
					"operation names, so %q equals no operation and the grant authorizes "+
					"NOTHING — it does not scope the handler. Pass %q and let `handlers` carry "+
					"the rest.", op, op, op[strings.Index(op, ":")+1:]))
		}
	}

	handlers := []string{"system/tree", "system/content"}
	var resource string
	switch target.Tag {
	case ShareTargetPrefix:
		resource = target.Path
		if len(resource) > 0 && resource[len(resource)-1] == '/' {
			resource += "*"
		}
	case ShareTargetBlob:
		// §6.4.2's binding IS the resource. One blob, one path, and no
		// tree grant: a blob share discloses bytes the holder already
		// names, and gives no reason to enumerate anything.
		if strings.TrimSpace(namespace) == "" {
			namespace = DefaultContentNamespace
		}
		resource = strings.TrimSuffix(namespace, "/") + "/" + hex.EncodeToString(target.Hash.Bytes())
		handlers = []string{"system/content"}
	}
	return []types.GrantEntry{{
		Handlers:   types.CapabilityScope{Include: handlers},
		Resources:  types.CapabilityScope{Include: []string{resource}},
		Operations: types.CapabilityScope{Include: operations},
		// Peers: INTENTIONALLY OMITTED — see the doc comment. This is
		// the single most-repeated error in this area (§1.1).
	}}, nil
}

// ValidateShareGrants refuses a share grant that carries the audience in
// its `peers` scope — APP-CONVENTION-SHARE §1.1, a MUST.
//
// We refuse rather than silently strip. Stripping would produce a
// working grant from a caller who believes they scoped it to one peer,
// which is a worse outcome than an error: they asked for something and
// would not learn they did not get it. This is the same
// refuse-don't-normalize posture as the resolver-config catch-all.
//
// **This is conformance vector SHARE-4**, named in the convention's §8 as
// one of the two that "fail loudly on the intuitive-but-wrong reading".
func ValidateShareGrants(grants []types.GrantEntry, localPeerID string) error {
	for i, g := range grants {
		if g.Peers == nil {
			continue
		}
		// `peers: {include: [local_peer_id]}` is the documented default
		// spelled out. Harmless, and not what the rule is about.
		if len(g.Peers.Include) == 1 && g.Peers.Include[0] == localPeerID && len(g.Peers.Exclude) == 0 {
			continue
		}
		return NewError(400, "share_peers_populated",
			fmt.Sprintf("share grant %d populates `peers` with %v. `peers` is the NETWORK dimension "+
				"(which peer the grant may be used AGAINST), not the audience — the audience is the "+
				"minted token's `grantee` (APP-CONVENTION-SHARE §1.1, MUST). A token minted this way "+
				"DENYs 403 at every cross-peer presentation, carrying no indication that the wrong "+
				"dimension was populated, and it PASSES local testing because root/grantee/granter "+
				"collapse onto one identity there. Omit `peers` entirely.", i, g.Peers.Include))
	}
	return nil
}

// AuthorShare builds a share record for the given audience, minting one
// capability per member (§3: per-member tokens, no group identifier in
// the check path).
//
// Returns the record entity and the minted token per grantee, in stable
// grantee order. It does NOT write to the tree — persisting the record
// and delivering the tokens are the caller's steps, and keeping them
// separate is what lets the whole authoring path be tested without a
// dispatch round trip.
//
// Withdrawal is asymmetric and this function does not hide it: see
// ShareWithdrawalNotice.
func (a *AppPeer) AuthorShare(title string, target ShareTarget, audience []AudienceEntryData,
	operations []string, createdAt uint64) (entity.Entity, map[string]entity.Entity, error) {

	grants, err := ShareGrants(target, operations)
	if err != nil {
		return entity.Entity{}, nil, err
	}
	if err := ValidateShareGrants(grants, a.PeerID()); err != nil {
		return entity.Entity{}, nil, err
	}

	rec := ShareRecordData{
		Title:     title,
		Target:    target,
		Audience:  append([]AudienceEntryData(nil), audience...),
		CreatedAt: createdAt,
	}
	if err := rec.Validate(); err != nil {
		return entity.Entity{}, nil, err
	}

	grantees := make([]string, 0, len(audience))
	for _, m := range audience {
		grantees = append(grantees, m.Grantee)
	}
	sort.Strings(grantees)

	tokens := make(map[string]entity.Entity, len(grantees))
	for _, g := range grantees {
		tok, err := a.MintCrossPeerChainCapability(g, grants, nil)
		if err != nil {
			return entity.Entity{}, nil, fmt.Errorf("share: mint for %s: %w", g, err)
		}
		tokens[g] = tok
	}

	ent, err := rec.ToEntity()
	if err != nil {
		return entity.Entity{}, nil, err
	}
	return ent, tokens, nil
}

// ShareWithdrawalNotice is what a UI is permitted to say about removing
// a member — APP-CONVENTION-SHARE §3.1, and the reason it is a typed
// value rather than a doc comment is that the wrong sentence here is a
// conformance failure, not a wording preference.
//
// A complete withdrawal is TWO operations (§3.1, a **MUST**):
//
//  1. **the policy write** — remove or empty the member's entry, after
//     which every later `request` fails subset-validation 403
//     `scope_exceeds_authority` and every later handshake delivers no
//     grant from it;
//  2. **the revoke** — `revoke` every root this peer issued to the
//     member, and has not revoked, carrying any grant the write removed.
//
// ⛔ **This type asserted the second half was impossible on one mint
// path, and that is no longer true. Corrected 2026-11-23.** It carried a
// `RequestMintedOutstanding` flag whose premise was that a
// `system/capability:request`-minted token is returned inline with no
// tree write, so the granter never holds its hash and `revoke` — keyed by
// hash — cannot name it. **Core post-0.8.3.33 -K §5.1 removed that
// premise**: every root a peer signs is recorded at
// `system/capability/issued/{hex(h)}` before it leaves the peer, so every
// root can be named, and both mint paths revoke identically. The flag,
// and the MUST NOT sentence it selected, are gone — keeping them would
// have been this SDK telling a person their access could not be ended
// while the lever to end it sat in the kernel we pin.
//
// ⚠ **The sentences are the conformance contract, not wording** (§3.1):
// *"Access ended"* is permitted **only once every revoke in step 2 has
// been answered**. Until then, or if any was refused or failed, or if the
// issuance records could not be read, a surface MAY say only *"no new
// access"* and MUST NOT present the withdrawal as complete. Nothing here
// quotes a withdrawal latency, and nothing may: no §6.2 clause bounds a
// token's life by the policy entry's `ttl_ms`.
//
// **This is conformance vector SHARE-6** (§8) — both halves — with
// `SHARE-11` (revoked whole, and the road back) and `SHARE-12` (a grant
// the sharer holds no record of writing is still revoked).
type ShareWithdrawalNotice struct {
	// PolicyWritten reports the first half: the member's policy entry
	// was removed or emptied, so no NEW token can be requested.
	PolicyWritten bool

	// RootsCarryingWithdrawn is how many issued roots were found to
	// carry a grant the write removed — step 2's work list.
	RootsCarryingWithdrawn int

	// RootsRevoked is how many of them answered a `revoke`. Equal to
	// RootsCarryingWithdrawn is the only state that permits "Access
	// ended."
	RootsRevoked int

	// RevokesRefused is how many were refused or failed. One is enough
	// to forbid the complete sentence: the token it names is still live.
	RevokesRefused int

	// RecordsUnreadable marks that the issuance records could not be
	// listed, or that a row listed and did not resolve.
	//
	// ⚠ **Its whole purpose is that zero roots to revoke has two
	// causes** — nothing was issued, or we could not see what was. A
	// surface that reads `RootsCarryingWithdrawn == 0` as *"nothing to
	// revoke"* says "Access ended." on the strength of a failed read,
	// which is the defect class arch names *a failure is never an
	// absence*.
	RecordsUnreadable bool
}

// Complete reports whether both operations are done and answered — the
// only state §3.1 permits "Access ended." in.
func (n ShareWithdrawalNotice) Complete() bool {
	return n.PolicyWritten &&
		n.RevokesRefused == 0 &&
		!n.RecordsUnreadable &&
		n.RootsRevoked == n.RootsCarryingWithdrawn
}

// UserFacingClaim returns the strongest sentence §3.1 permits for this
// withdrawal state. A renderer displays this verbatim; it must not
// compose its own.
func (n ShareWithdrawalNotice) UserFacingClaim() string {
	switch {
	case !n.PolicyWritten:
		return "Nothing was withdrawn."
	case n.Complete():
		return "Access ended."
	default:
		// The incomplete case says the one thing that is certainly true
		// and does not imply the rest. It deliberately does NOT name a
		// latency or a retry window.
		return "No new access. Access already granted may not have ended yet."
	}
}
