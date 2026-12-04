// Application — `APP-CONVENTION-APPLICATION`'s four entity types: the app
// wrapper's **exchange plane**.
//
// # Two planes, and this host implements one of them
//
// The convention splits into an **exchange** plane (hold · verify · list ·
// browse · adopt · serve · fork) and an **execution** plane (run a payload of
// a kind you support). `R4` is a `[MUST NOT]` that makes the split legitimate
// rather than partial:
//
//	[MUST NOT] A host rejects a release because its `payload_kind` is unknown
//	or not runnable there; it [MUST NOT] run it either, and it [MAY] hold,
//	show and serve it.
//
// So **a Go host with no web engine is a full participant in distribution**,
// and `APP-4` — *held and shown, distinguished from rejected-as-malformed and
// from run* — is a check only a host that cannot run `web-document` can
// perform. That is why this file exists here and not only in a browser.
//
// # What this file is, and is not
//
// It is the **vocabulary and its rules**: the types, the two paths §3 pins,
// the `requires` ceiling, `R9`'s supplier/index symmetry, and `R12`'s derived
// private-state key. Everything that needs a peer, a signature or a content
// namespace — reading a publisher's catalog, verifying `R13`, resolving a
// payload blob, refusing `R7` — composes those on top and lives beside this.
//
// **`DRAFT 3` is a prototype specification and says so**: build against it,
// and it is refined by amendment as hosts build. Every rule id below is
// quoted from `DRAFT 3` + amendment 1 (2026-11-03); where this
// implementation measured something the draft had not pinned, the comment
// says so rather than implying the text decided it.
package entitysdk

import (
	"crypto/sha256"
	hexenc "encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// The `app/application/*` type vocabulary (§2).
//
// ⚠ **Unlike `app/feed/*`, the type tag is NOT the only contract here** — §3
// pins two tree paths as well, so a reader with no reference can find a
// publisher's catalog and a holder can find a release again by hash. Both are
// below as constants.
const (
	TypeApplicationRelease      = "app/application/release"
	TypeApplicationCatalog      = "app/application/catalog"
	TypeApplicationAdoption     = "app/application/adoption"
	TypeApplicationDatasetIndex = "app/application/dataset-index"
)

// ApplicationCatalogPath and ApplicationReleasePrefix are the two paths §3
// pins, peer-relative:
//
//	/{publisher}/app/application/catalog                       catalog
//	/{publisher}/app/application/releases/{id}/{release-hex}   release
//
// **[MUST]** Both lie inside the publisher's published-root prefix
// (`EXTENSION-TREE` §3.3a), so the catalog is covered by the publisher's
// signed publication. A publisher of apps whose publish prefix excludes
// `app/application/` has published a catalog nobody can verify.
const (
	ApplicationCatalogPath   = "app/application/catalog"
	ApplicationReleasePrefix = "app/application/releases/"
)

// The payload kinds §5 names. A kind says **what runs the payload**, never how
// it is isolated — that is the host's decision under the isolation proposal.
//
// **This host runs none of them, and that is a conformant posture** (R4). The
// constants are here because holding, listing and serving a release means
// reading its declared kind and reporting it honestly.
const (
	PayloadKindWebDocument    = "web-document"
	PayloadKindComputeProgram = "compute-program"
	PayloadKindEntityPeer     = "entity-peer"
)

// The `requires` vocabulary (§5.1): a capability of the **runner**, not a
// permission from the person.
//
// ⛔ **`requires` is a restriction and it fails closed** (R4): a host
// **[MUST NOT]** run a release carrying an entry it does not understand or
// will not meet, and **[MUST NOT]** provide an entry the release did not list
// (R5). An unknown entry is therefore *more* restrictive, which is the inverse
// of core §2.10's unknown-field rule — the one place in this convention where
// an unknown value is not preserved-and-ignored.
const (
	RequiresEval   = "eval"
	RequiresWasm   = "wasm"
	RequiresWorker = "worker"
)

// KnownRequirements is the vocabulary this host understands as WORDS. It is
// deliberately not a list of what this host provides: it provides none of
// them, because it runs no payload.
//
// **Understanding a word and meeting it are different facts**, and R4 needs
// both: a host that cannot run a release says whether it refused because the
// requirement was unknown or because it will not meet a requirement it knows.
// Collapsing the two produces the one report a publisher cannot act on.
var KnownRequirements = []string{RequiresEval, RequiresWasm, RequiresWorker}

// §2.1's `app-id`, §2.3's `dataset-name` and §6.2's `slot-name` are one
// regexp, and the spec writes it three times. Named once here.
var appNameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ApplicationCatalogTreePath is §3's catalog, peer-qualified.
//
// The bare path and the peer-qualified form are kept apart for the reason
// `feed.go` gives: the bare key is the binding and is what two
// implementations compare, while the peer segment is whoever holds the bytes.
func ApplicationCatalogTreePath(peerID string) string {
	return "/" + peerID + "/" + ApplicationCatalogPath
}

// ApplicationReleaseKey is §3's release binding, peer-relative.
//
// `{release-hex}` is the release's **own** hash — lowercase hex of the full
// hash, format byte included, as core §3.5 does for invariant paths. That is
// what makes `R2` checkable by any reader: a publisher that rebinds different
// bytes at an existing release path produces an entity whose recomputed hash
// does not match the hex segment it was found under (`APP-11`).
func ApplicationReleaseKey(id string, release hash.Hash) string {
	return ApplicationReleasePrefix + id + "/" + hexenc.EncodeToString(release.Bytes())
}

// ApplicationReleaseTreePath is [ApplicationReleaseKey], peer-qualified.
func ApplicationReleaseTreePath(peerID, id string, release hash.Hash) string {
	return "/" + peerID + "/" + ApplicationReleaseKey(id, release)
}

// ApplicationSignatureTreePath is `R13`'s detached signature over a release,
// peer-qualified.
//
// ⚠ **The target is the RELEASE entity's hash, not the publisher's published
// root** — those are two signatures over two different things, and a host that
// checks the second and reports the first has attributed nothing. And as with
// a feed entry, the signature lives at the kernel's `system/signature/{hex}`
// pointer, which is **outside** `app/application/`: a publisher whose publish
// prefix covers only its own namespace publishes releases a reader cannot
// attribute.
func ApplicationSignatureTreePath(peerID string, release hash.Hash) string {
	return "/" + peerID + "/" + types.LocalSignaturePath(release)
}

// PrivateStateKey is `R12`'s key segment for per-app private state —
// `{id}-{h}`, where `h` is the lowercase hex of the **first 8 bytes of
// SHA-256 over the UTF-8 bytes of the release's `publisher` field**, the
// canonical Base58 peer-id text exactly as it appears in the release.
//
// **Pass the publisher string from the release, never a re-derived one.** The
// rule is derive-to-meet: a person's devices must compute the same key from
// the same release, so re-encoding a peer-id through any other representation
// — bytes, a different Base58 alphabet, a lowercased copy — gives a different
// key and hands one app's saves to another install of it.
//
// ⚠ **Keying on `id` alone is the defect this exists to prevent** (R1): two
// publishers may both ship `calculator`, and they are different apps.
//
// `APP-21` is *the key segment for one release, computed by two hosts* — and
// the draft says outright that **the vector is exchanged and pinned by the two
// hosts, not authored here.** So this function's output is half of a
// cross-impl comparand, and `application_test.go` carries the vector this
// seat offers.
func PrivateStateKey(id, publisher string) string {
	sum := sha256.Sum256([]byte(publisher))
	return id + "-" + hexenc.EncodeToString(sum[:8])
}

// ReleaseData is §2.1 — one immutable version of one app.
//
// **Its hash is its identity; `version` is a label for people.** Nothing in
// this convention orders two releases by `version`, and a host that sorts on
// it is showing the publisher's string, not a sequence.
type ReleaseData struct {
	// Publisher is the peer that signs this release and lists it (R1, R13).
	// It is the release's OWN field rather than an inference from where the
	// entity was found, which is what lets a third party hold and present it.
	Publisher string `cbor:"publisher"`
	// ID is unique within the publisher — never globally (R1).
	ID string `cbor:"id"`
	// Version is a label. See the type comment.
	Version string `cbor:"version"`
	// Replaces names the release this one succeeds (R6, §2.5). **A catalog
	// entry whose release does not descend from the adopted one is
	// DIFFERENT, not newer** — the chain is the only evidence of succession,
	// because a publication time is not evidence of freshness.
	Replaces *hash.Hash `cbor:"replaces,omitempty"`
	Name     string     `cbor:"name"`

	Description string `cbor:"description,omitempty"`
	Category    string `cbor:"category,omitempty"`
	// Glyph is one grapheme a host MAY show as the icon.
	Glyph string `cbor:"glyph,omitempty"`
	// Icon is R14's publisher-authored markup. **[MUST]** A host renders an
	// `svg` icon as an inert image: no script, no external reference, no
	// event handler. This SDK decodes it and never renders it; the obligation
	// lands on whatever draws it.
	Icon          *ReleaseIcon `cbor:"icon,omitempty"`
	PreferredSize *ReleaseSize `cbor:"preferred_size,omitempty"`

	// PayloadKind is §5. **[MUST NOT]** rejected for being unknown (R4).
	PayloadKind string `cbor:"payload_kind"`
	// Requires is §5.1 — a RESTRICTION that fails closed (R4).
	Requires []string `cbor:"requires,omitempty"`
	// Payload is the opaque thing a host runs, **[MUST]** as a content hash
	// and never inline bytes (R3). It is retrieved from the publisher's
	// content namespace (§3).
	Payload hash.Hash `cbor:"payload"`

	Datasets []Dataset `cbor:"datasets,omitempty"`
	// Requests is §6. **Absent means the app asks for nothing** (R5) — and an
	// absent `requests` and an empty one are the same claim, which is why
	// this is a pointer with `omitempty` rather than a value.
	Requests *Requests `cbor:"requests,omitempty"`
	// Saves is the publisher's own format number, for the publisher.
	// **[MUST NOT]** A host inspects, migrates or refuses a save because of
	// it: a host is key→blob storage for saves and nothing more.
	Saves *ReleaseSaves `cbor:"saves,omitempty"`
}

// ReleaseIcon is §2.1's `icon`. **`kind`, not `type`** — `type` is the outer
// field of every entity, and one word meaning two things inside one value is
// the confusion this convention keeps avoiding.
type ReleaseIcon struct {
	Kind string `cbor:"kind"`
	Body string `cbor:"body"`
}

// ReleaseSize is §2.1's `preferred_size`, in CSS px. **An absent axis means
// fill**, so both fields are pointers: zero and absent are different requests.
type ReleaseSize struct {
	Width  *uint64 `cbor:"width,omitempty"`
	Height *uint64 `cbor:"height,omitempty"`
}

// ReleaseSaves is §2.1's `saves`.
type ReleaseSaves struct {
	SaveFormat uint64 `cbor:"save_format"`
}

// Dataset is §2.3 — a named set of keyed data blobs an app reads.
type Dataset struct {
	Name string `cbor:"name"`
	// Supplier is who supplies the data: the publisher, a source the person
	// chose, or the person. **It is what keeps *who published this data*
	// answerable** (R9).
	Supplier string `cbor:"supplier"`
	// Index is **[MUST]** present for supplier "publisher" and **[MUST NOT]**
	// present for any other (R9).
	Index *hash.Hash `cbor:"index,omitempty"`
	// Bytes is total stored size, so a host can show weight before the pull.
	Bytes uint64 `cbor:"bytes,omitempty"`
	// RawBytes is the size once the app has decoded it, where that differs —
	// **and it is the number a person is actually deciding about.** A dataset
	// stored compressed can be several times larger unpacked, so a host
	// showing only `bytes` understates what the app will write.
	RawBytes uint64 `cbor:"raw_bytes,omitempty"`
	// Format is opaque to the host. It lets a source's or a person's data be
	// matched to what the app expects.
	Format string `cbor:"format,omitempty"`
}

// The `supplier` vocabulary (§2.3).
const (
	DatasetSupplierPublisher = "publisher"
	DatasetSupplierSource    = "source"
	DatasetSupplierPerson    = "person"
)

// Requests is §6 — everything an app asks the person to grant.
//
// **Nothing is ambient** (R5): a host **[MUST NOT]** provide a service, a
// mount, a handle or reach that the release did not declare and the person did
// not grant.
// # DRAFT 4 renamed every key here, and the renaming is the design
//
// DRAFT 3 had one vague `services` list beside `mounts` and `handles`. DRAFT 4
// §6's rule is that **each key says what it gives the app**, so a person
// reading a manifest cold can tell what was asked for without the document:
//
//	services: ["files", "workspace"]  →  files: true, workspace: true
//	handles                           →  opens        (media OR ext, not media-only)
//	—                                 →  folder_pick  (a folder, while the app runs)
//
// This repo's review of DRAFT 3 asked for exactly that split and arch adopted
// all of it (`ROUTING-2026-11-04-c-entity-workbench-go-…` §3). The old
// spellings are gone rather than aliased — see [Requests.UnknownKeys] for why
// that costs nothing and reports itself.
type Requests struct {
	// Files is §6.1 — hand a file to the person, and take files they pick. A
	// standing channel in both directions; a single pick for a single use
	// needs no request at all (R5's second exception).
	Files bool `cbor:"files,omitempty"`
	// Workspace is §6.1 — the app's own bulk storage, **outside the entity
	// system** (R17) and keyed by R12.
	Workspace bool `cbor:"workspace,omitempty"`
	// Mounts is §6.2 — standing folders, each named by a slot.
	Mounts []Mount `cbor:"mounts,omitempty"`
	// FolderPick is §6.4 — a folder the person picks **while the app runs,
	// for that use**, at [AccessModeRead] or [AccessModeWrite]. The pick is
	// the grant, and it ends with the run; an app wanting the same folder
	// every time asks for a mount slot so the person sees a standing grant
	// as one.
	FolderPick string `cbor:"folder_pick,omitempty"`
	// Opens is §6.3 — the kinds of file the app can open.
	Opens []Opens `cbor:"opens,omitempty"`
	// Reach is §7. Carried verbatim: its vocabulary is the network half of
	// the convention and this host grants none of it, so decoding it into a
	// shape would be inventing a reading of a field we never act on.
	Reach cbor.RawMessage `cbor:"reach,omitempty"`
}

// Mount is §6.2 — **the app names a slot, the person picks the folder.**
//
// The app does not name a path, and the reason is worth keeping beside the
// type: a path names *where* in someone else's files, while a slot names
// *what* the app needs, so the person grants the least that serves it.
type Mount struct {
	Name string `cbor:"name"`
	Mode string `cbor:"mode"`
	// Suggest is a hint for where a picker starts ("Music") — **never a
	// path.**
	Suggest string `cbor:"suggest,omitempty"`
	// Why is shown to the person.
	Why string `cbor:"why,omitempty"`
}

// Opens is §6.3 — a kind of file the app opens, and whether it may write that
// file back.
//
// ⚠ **`media` is OPTIONAL as of DRAFT 4, and that is a correction to how this
// type used to read.** An entry carries `media`, `ext`, or both, and a host
// **[MUST NOT]** supply a `media` an entry does not carry or drop an entry for
// lacking one. The reasoning is worth keeping beside the field: an extension
// is what a file actually carries and what a person sees, while a media type
// is usually a host's guess FROM the extension — so a guessed declaration
// differs between two hosts, and an app that opens `.m3u` playlists can now
// say so by extension alone instead of inventing a media type.
type Opens struct {
	Media string   `cbor:"media,omitempty"`
	Ext   []string `cbor:"ext,omitempty"`
	Mode  string   `cbor:"mode"`
}

// Matches reports whether a file with this extension and media type matches
// the entry, per §6.3: an extension compared **without the leading dot and
// without regard to case**, and a `type/*` media type matching every subtype
// of `type`. Either argument may be empty.
//
// Here rather than in a renderer because *Open with* is built from this
// answer, and two surfaces computing it separately is how one of them ends up
// offering an app a file it declared it cannot read.
func (o Opens) Matches(ext, media string) bool {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if ext != "" {
		for _, e := range o.Ext {
			if strings.ToLower(strings.TrimPrefix(e, ".")) == ext {
				return true
			}
		}
	}
	if media == "" || o.Media == "" {
		return false
	}
	media = strings.ToLower(media)
	want := strings.ToLower(o.Media)
	if want == media {
		return true
	}
	if suffix, ok := strings.CutSuffix(want, "/*"); ok {
		return strings.HasPrefix(media, suffix+"/")
	}
	return false
}

// The `access-mode` vocabulary (§6).
const (
	AccessModeRead  = "read"
	AccessModeWrite = "write"
)

// CatalogData is §2.4 — a publisher's current list.
type CatalogData struct {
	// ContentNamespace is where every blob a listed release names is bound
	// (§3, R16).
	//
	// ⛔ **It is not a confidentiality claim.** R16: a static publication has
	// no reader to grant, so nothing reachable from one is private, and a
	// reader **[MUST NOT]** infer confidentiality from a namespace being
	// declared. This field names the LIVE road's namespace.
	ContentNamespace string `cbor:"content_namespace"`
	// PublisherName is the publisher's **claim** about itself, exactly as
	// trustworthy as the rest of its catalog. **[MUST NOT]** A host presents
	// it as verified (R15).
	PublisherName string         `cbor:"publisher_name,omitempty"`
	Entries       []CatalogEntry `cbor:"entries"`
}

// CatalogEntry is one app's row (§2.4).
//
// **The display copies are a rendering convenience, and the release wins.**
// R3: a reader holding a release treats it as authoritative over the entry's
// copies — otherwise a catalog could show one app and ship another
// (`APP-2`).
type CatalogEntry struct {
	ID string `cbor:"id"`
	// Release is the current release, and it is AUTHORITATIVE (R3).
	Release hash.Hash `cbor:"release"`

	Name        string `cbor:"name,omitempty"`
	Glyph       string `cbor:"glyph,omitempty"`
	Category    string `cbor:"category,omitempty"`
	Description string `cbor:"description,omitempty"`
}

// AdoptionData is §2.5 — the person's record of what they took.
//
// **Where it lives is the host's choice** (it is private). §10 Q3 asks whether
// to pin that location, together with the person's sources, so a person's
// devices agree on what is installed; until it is ruled, this SDK's location
// is its own and no other seat has to match it.
type AdoptionData struct {
	// App is a PINNED reference: peer = the publisher, hash = the release
	// TAKEN. Taking an update rewrites it; not taking one is the absence of
	// an act.
	App EntityRef `cbor:"app"`
	// ID is carried so the catalog entry can be found again.
	ID string `cbor:"id"`
	// Source is a LIVE reference to the publisher's catalog.
	Source EntityRef `cbor:"source"`
	// TakenAt **orders nothing** — host clock, display only, and a reader
	// **[MUST NOT]** rely on it for correctness. Same discipline as
	// `APP-CONVENTION-FEED`'s `created_at`.
	TakenAt uint64 `cbor:"taken_at,omitempty"`
	// Granted is what the person granted (§6). **[MUST]** Anything a release
	// requests that this does not cover is asked before it is provided, and a
	// grant is **never widened by an update** (R6) — which is why the record
	// keeps the grant rather than re-reading it from the release.
	Granted  *Requests        `cbor:"granted,omitempty"`
	Datasets []AdoptedDataset `cbor:"datasets,omitempty"`
}

// AdoptedDataset records what was chosen for a `source` or `person` dataset
// (§2.5).
type AdoptedDataset struct {
	Name string    `cbor:"name"`
	Data EntityRef `cbor:"data"`
}

// DatasetIndexData is §2.3's `app/application/dataset-index`.
//
// **The host never learns what a key means, and the app never learns where the
// bytes came from.** An index is content-addressed, so a dataset shared by two
// apps, or by two publishers, is held once.
type DatasetIndexData struct {
	// Keys is entries in the whole index, across every page.
	Keys    uint64                       `cbor:"keys,omitempty"`
	Entries map[string]DatasetIndexEntry `cbor:"entries"`
	// Next is the next page, when one index would exceed a frame (§2.7).
	// **A flat chain makes a key on page N cost N reads**; §10 Q8 leaves a
	// two-level index unpinned until a dataset needs one.
	Next *hash.Hash `cbor:"next,omitempty"`
}

// DatasetIndexEntry is §2.3's `index-entry`.
type DatasetIndexEntry struct {
	Bytes    uint64    `cbor:"bytes"`
	RawBytes uint64    `cbor:"raw_bytes,omitempty"`
	Blob     hash.Hash `cbor:"blob"`
}

// Validate enforces §2.1's shape and the rules a release's own bytes can
// decide.
//
// **What it deliberately does NOT decide:** whether this host can run the
// release. R4 makes that a separate question with a separate answer, and
// conflating them is how a holder turns an unknown kind into a malformed
// release (`APP-4`). Use [ReleaseData.RunRefusal] for that.
func (d ReleaseData) Validate() error {
	if d.Publisher == "" {
		return NewError(400, "invalid_release",
			"release names no publisher; R1 makes `{publisher, id}` the app's identity and the "+
				"publisher is the release's own field")
	}
	if !appNameRE.MatchString(d.ID) {
		return NewError(400, "invalid_release",
			fmt.Sprintf("release id %q is not an §2.1 app-id (%s)", d.ID, appNameRE))
	}
	if d.Version == "" {
		return NewError(400, "invalid_release",
			"release carries no version label; §2.1 REQUIRES one even though the hash is the identity")
	}
	if d.Name == "" {
		return NewError(400, "invalid_release", "release carries no name")
	}
	if d.PayloadKind == "" {
		return NewError(400, "invalid_release",
			"release declares no payload_kind; §5 REQUIRES one. An UNKNOWN kind is a different "+
				"case and is never a refusal (R4) — this is an absent one")
	}
	// R3. A zero hash is the one inline-payload shape a decoder cannot
	// mistake for a hash, and it is also what an omitted field decodes to.
	if d.Payload.IsZero() {
		return NewError(400, "invalid_release",
			"release carries no payload hash; R3 makes the payload a content-hash and never inline "+
				"bytes, because an inline payload exceeds a frame and defeats dedup")
	}
	if d.Replaces != nil && d.Replaces.IsZero() {
		return NewError(400, "invalid_release",
			"release carries an empty `replaces`; §2.5 makes it the evidence of succession, so a zero "+
				"hash claims to descend from nothing while claiming to descend")
	}
	if d.Icon != nil && d.Icon.Kind == "" {
		return NewError(400, "invalid_release", "release icon declares no kind")
	}
	for i, ds := range d.Datasets {
		if err := ds.Validate(); err != nil {
			return fmt.Errorf("release dataset %d: %w", i, err)
		}
	}
	if d.Requests != nil {
		if err := d.Requests.Validate(); err != nil {
			return fmt.Errorf("release requests: %w", err)
		}
	}
	return nil
}

// Validate enforces R9's symmetry — the half that is easy to implement in one
// direction only.
//
// **Both arms are [MUST], and a reader refuses either as a publisher error**
// (`APP-10`): a `publisher` dataset without an index names data nobody can
// fetch, and a `source` or `person` dataset WITH one asserts the publisher
// supplied data it did not.
func (d Dataset) Validate() error {
	if !appNameRE.MatchString(d.Name) {
		return NewError(400, "invalid_release",
			fmt.Sprintf("dataset name %q is not an §2.3 dataset-name (%s)", d.Name, appNameRE))
	}
	switch d.Supplier {
	case DatasetSupplierPublisher:
		if d.Index == nil || d.Index.IsZero() {
			return NewError(400, "invalid_release",
				fmt.Sprintf("dataset %q has supplier %q and no `index`; R9 REQUIRES one, and without it "+
					"the release names data no reader can fetch", d.Name, d.Supplier))
		}
	case DatasetSupplierSource, DatasetSupplierPerson:
		if d.Index != nil {
			return NewError(400, "invalid_release",
				fmt.Sprintf("dataset %q has supplier %q and carries an `index`; R9 forbids it, because an "+
					"index here asserts the publisher supplied data it did not", d.Name, d.Supplier))
		}
	default:
		return NewError(400, "invalid_release",
			fmt.Sprintf("dataset %q declares supplier %q; §2.3 admits %q, %q and %q",
				d.Name, d.Supplier, DatasetSupplierPublisher, DatasetSupplierSource, DatasetSupplierPerson))
	}
	return nil
}

// RequestDrop is one request entry this host will not provide, and why.
//
// It exists because §6 requires the host to **say** so: *"The host says why
// the request was not provided."* A dropped request that nobody is told about
// is an app silently missing a feature, which reads to the person as the app
// being broken and to the publisher as the host being broken.
type RequestDrop struct {
	// Key is the §6 request key the entry came from (`mounts`, `opens`, …).
	Key string
	// Which identifies the entry inside its list — a slot name, a media type
	// or extension list, or an index when it has no name.
	Which string
	// Why is the operator-facing reason.
	Why string
}

// Drops lists the request entries this host will not provide.
//
// ⚠ **THIS REPLACED FOUR `400 invalid_release` REFUSALS, and the refusals were
// wrong as of DRAFT 4.** §6 is explicit in three sentences that nothing under
// `requests` refuses a release:
//
//	An unknown key ... is never a reason to refuse the release, so a
//	misspelled request is a request for nothing.
//	A request a host cannot read is not provided — never narrowed to one it
//	can. ... The host says why the request was not provided.
//	The unit dropped is the single entry: one mount, one opens entry, one
//	origin — never the whole list or the whole `requests`.
//
// So a mount declaring an unreadable `mode` used to make [ReleaseFromEntity]
// return `400 invalid_release` for the whole release — which is R4's own
// prohibition in the one place this seat is supposed to demonstrate it, since
// a release we hold and show is the entire posture `APP-4` measures here. A
// bad entry now costs the app that entry.
//
// **Never narrowed is the load-bearing half.** Downgrading an unknown `mode`
// to `read` would be a grant the person was never asked for, and it is the
// intuitive repair, so it is named here rather than left to a reader's
// judgement.
func (r Requests) Drops() []RequestDrop {
	var out []RequestDrop
	for i, m := range r.Mounts {
		switch {
		case !appNameRE.MatchString(m.Name):
			out = append(out, RequestDrop{"mounts", fmt.Sprintf("#%d %q", i, m.Name),
				fmt.Sprintf("not an §6.2 slot-name (%s), so there is no slot to fill", appNameRE)})
		case m.Mode != AccessModeRead && m.Mode != AccessModeWrite:
			out = append(out, RequestDrop{"mounts", m.Name,
				fmt.Sprintf("declares mode %q, which this host cannot read; §6 admits %q and %q, and "+
					"a mode we cannot read is NOT narrowed to %q — that would grant what the person "+
					"was never asked for", m.Mode, AccessModeRead, AccessModeWrite, AccessModeRead)})
		case strings.Contains(m.Suggest, "/"):
			out = append(out, RequestDrop{"mounts", m.Name,
				fmt.Sprintf("suggests %q; §6.2 makes `suggest` a hint for where a picker starts and "+
					"NEVER a path", m.Suggest)})
		}
	}
	for i, o := range r.Opens {
		which := o.Media
		if which == "" {
			which = strings.Join(o.Ext, ",")
		}
		if which == "" {
			which = fmt.Sprintf("#%d", i)
		}
		switch {
		case o.Media == "" && len(o.Ext) == 0:
			out = append(out, RequestDrop{"opens", which,
				"carries neither `media` nor `ext`; §6.3 [MUST]s at least one, so this entry " +
					"is dropped as a publisher error"})
		case o.Mode != AccessModeRead && o.Mode != AccessModeWrite:
			out = append(out, RequestDrop{"opens", which,
				fmt.Sprintf("declares mode %q; §6 admits %q and %q", o.Mode,
					AccessModeRead, AccessModeWrite)})
		}
	}
	if fp := r.FolderPick; fp != "" && fp != AccessModeRead && fp != AccessModeWrite {
		out = append(out, RequestDrop{"folder_pick", fp,
			fmt.Sprintf("§6.4 admits %q and %q", AccessModeRead, AccessModeWrite)})
	}
	return out
}

// Provided is `r` with every [Requests.Drops] entry removed — what a host
// would actually act on.
//
// `files`, `workspace` and `reach` pass through: the first two are booleans
// with nothing to be malformed about, and `reach` is carried verbatim because
// this host grants none of it (§7 enforcement is per payload kind, and ours
// runs nothing).
func (r Requests) Provided() Requests {
	dropped := map[string]map[string]bool{}
	for _, d := range r.Drops() {
		if dropped[d.Key] == nil {
			dropped[d.Key] = map[string]bool{}
		}
		dropped[d.Key][d.Which] = true
	}
	out := Requests{Files: r.Files, Workspace: r.Workspace, Reach: r.Reach}
	for i, m := range r.Mounts {
		if dropped["mounts"][m.Name] || dropped["mounts"][fmt.Sprintf("#%d %q", i, m.Name)] {
			continue
		}
		out.Mounts = append(out.Mounts, m)
	}
	for i, o := range r.Opens {
		which := o.Media
		if which == "" {
			which = strings.Join(o.Ext, ",")
		}
		if which == "" {
			which = fmt.Sprintf("#%d", i)
		}
		if dropped["opens"][which] {
			continue
		}
		out.Opens = append(out.Opens, o)
	}
	if len(dropped["folder_pick"]) == 0 {
		out.FolderPick = r.FolderPick
	}
	return out
}

// Validate is retained and now reports nothing, because §6 gives it nothing
// to report: every malformed unit under `requests` is an entry-level drop
// ([Requests.Drops]) and none of them refuses the release.
//
// Kept rather than deleted so that a caller doing the right thing — validating
// a release before acting on it — does not silently stop calling something.
// It returns `nil` on purpose, and the godoc says so, which is the difference
// between a stub and a hole.
func (r Requests) Validate() error { return nil }

// RunRefusal answers *may this host run this release* and returns the reason
// it may not — `nil` meaning it may.
//
// **It is the R4 decision, and it is deliberately not part of [Validate].**
// `APP-4` and `APP-12` both turn on a host keeping three outcomes apart:
//
//	malformed       — the bytes are not a release (Validate)
//	held, not run   — a well-formed release this host will not run (here)
//	run             — neither
//
// A host that returns *malformed* for the middle case has rejected a release
// for being unrunnable, which R4 forbids in as many words. **This SDK's
// `runnableKinds` is empty and that is the point**: every release is
// held-and-shown here, which is the posture that makes `APP-4` performable at
// this seat at all.
//
// `provided` is what the runner would supply. Passing a non-empty `provided`
// with an empty `runnableKinds` is a caller error the draft has no name for
// and this function does not police: the kind check fails first.
func (d ReleaseData) RunRefusal(runnableKinds, provided []string) error {
	if !containsString(runnableKinds, d.PayloadKind) {
		return NewError(422, "payload_kind_not_runnable",
			fmt.Sprintf("this host does not run payload kind %q, so the release is HELD and SHOWN and "+
				"not run (R4). That is not a rejection: the release is well formed and this host "+
				"serves it onward", d.PayloadKind))
	}
	for _, req := range d.Requires {
		if !containsString(KnownRequirements, req) {
			return NewError(422, "requirement_unknown",
				fmt.Sprintf("release requires %q, which this host does not understand; R4 fails closed, "+
					"so it is not run", req))
		}
		if !containsString(provided, req) {
			return NewError(422, "requirement_not_met",
				fmt.Sprintf("release requires %q, which this host understands and will not provide; R4 "+
					"fails closed, so it is not run", req))
		}
	}
	return nil
}

// UnknownRequirements lists the `requires` entries this host does not
// understand as words.
//
// Separate from [ReleaseData.RunRefusal] because a host SHOULD be able to tell
// a person *"this app needs something this host has never heard of"* without
// first deciding whether it would run it.
func (d ReleaseData) UnknownRequirements() []string {
	var out []string
	for _, req := range d.Requires {
		if !containsString(KnownRequirements, req) {
			out = append(out, req)
		}
	}
	return out
}

func containsString(hay []string, needle string) bool {
	for _, s := range hay {
		if s == needle {
			return true
		}
	}
	return false
}

// Validate enforces §2.4's shape.
func (d CatalogData) Validate() error {
	if d.ContentNamespace == "" {
		return NewError(400, "invalid_catalog",
			"catalog declares no content_namespace; §3 makes it where every blob a listed release "+
				"names is bound on the live road")
	}
	for i, e := range d.Entries {
		if !appNameRE.MatchString(e.ID) {
			return NewError(400, "invalid_catalog",
				fmt.Sprintf("catalog entry %d has id %q, which is not an §2.1 app-id (%s)",
					i, e.ID, appNameRE))
		}
		if e.Release.IsZero() {
			return NewError(400, "invalid_catalog",
				fmt.Sprintf("catalog entry %q names no release; R3 makes the entry's release "+
					"authoritative and a zero hash names nothing", e.ID))
		}
	}
	return nil
}

// DuplicateIDs lists each `id` the catalog carries more than once.
//
// ⭐ **Arch ruled our ask (DRAFT 4 §2.4): a catalog [MUST NOT] list an `id`
// twice, and a reader treats a duplicate as a publisher error FOR THAT `id`
// ONLY — not the whole catalog.** They then asked us to check that our own
// refusal was per-`id`, and ⛔ **it was not**: [CatalogData.Validate] returned
// `400 invalid_catalog` on the first duplicate, so one bad row took down every
// other app in the catalog. Moved here, where the unit is the id.
//
// The refusal itself was ours before it was a rule — two rows for one `id`
// make *the current release* ambiguous inside one publisher, which R1's
// `{publisher, id}` identity cannot disambiguate — and it survived the ruling
// unchanged in substance. Only its blast radius was wrong.
func (d CatalogData) DuplicateIDs() []string {
	count := make(map[string]int, len(d.Entries))
	for _, e := range d.Entries {
		count[e.ID]++
	}
	var dups []string
	for _, e := range d.Entries {
		if count[e.ID] > 1 && !containsString(dups, e.ID) {
			dups = append(dups, e.ID)
		}
	}
	return dups
}

// UsableEntries is the catalog's rows with every duplicated `id` dropped.
//
// **All rows for a duplicated id go, not the first or the last.** §2.4 makes
// the entry's release authoritative and gives a reader no tie-break, so
// picking one is a reader inventing the answer — and two hosts would invent
// different ones on the same input, which is the divergence our ask was about.
func (d CatalogData) UsableEntries() []CatalogEntry {
	dups := d.DuplicateIDs()
	if len(dups) == 0 {
		return d.Entries
	}
	out := make([]CatalogEntry, 0, len(d.Entries))
	for _, e := range d.Entries {
		if containsString(dups, e.ID) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Validate enforces §2.5's shape — the two reference TAGS above all.
//
// **`app` is a pin and `source` is live, and neither is interchangeable.** A
// live `app` would let the publisher move an adoption to different bytes
// underneath the person, which is the silent-update failure §2.5 is built to
// prevent; a pinned `source` would freeze the catalog at adoption time and the
// person would never see another release.
func (d AdoptionData) Validate() error {
	if !appNameRE.MatchString(d.ID) {
		return NewError(400, "invalid_adoption",
			fmt.Sprintf("adoption id %q is not an §2.1 app-id (%s)", d.ID, appNameRE))
	}
	if err := d.App.Validate(); err != nil {
		return fmt.Errorf("adoption app: %w", err)
	}
	if !d.App.IsPinned() {
		return NewError(400, "invalid_adoption",
			fmt.Sprintf("adoption's `app` is a %q reference; §2.5 pins the release TAKEN, and a live "+
				"one would let the publisher move an adoption to different bytes", d.App.Tag))
	}
	if err := d.Source.Validate(); err != nil {
		return fmt.Errorf("adoption source: %w", err)
	}
	if !d.Source.IsLive() {
		return NewError(400, "invalid_adoption",
			fmt.Sprintf("adoption's `source` is a %q reference; §2.5 makes it the catalog's ADDRESS, and "+
				"pinning it would freeze the catalog at adoption time", d.Source.Tag))
	}
	if d.Granted != nil {
		if err := d.Granted.Validate(); err != nil {
			return fmt.Errorf("adoption granted: %w", err)
		}
	}
	return nil
}

// Validate enforces §2.3's key rules.
//
// Keys are `"/"`-separated with **no empty, `.` or `..` segment and no leading
// `/`**. The reason is the same one §6.2 gives for slot-relative paths: a host
// that resolves a dataset key against anything on a disk must not be handed a
// key that climbs out of it.
func (d DatasetIndexData) Validate() error {
	for k, e := range d.Entries {
		if err := validateDatasetKey(k); err != nil {
			return err
		}
		if e.Blob.IsZero() {
			return NewError(400, "invalid_dataset_index",
				fmt.Sprintf("dataset index entry %q names no blob", k))
		}
	}
	if d.Next != nil && d.Next.IsZero() {
		return NewError(400, "invalid_dataset_index",
			"dataset index carries an empty `next`; an absent next and a zero one are different claims "+
				"and only the first says `this is the last page`")
	}
	return nil
}

func validateDatasetKey(k string) error {
	if k == "" {
		return NewError(400, "invalid_dataset_index", "dataset index carries an empty key")
	}
	if strings.HasPrefix(k, "/") {
		return NewError(400, "invalid_dataset_index",
			fmt.Sprintf("dataset index key %q has a leading `/`; §2.3 forbids it", k))
	}
	for _, seg := range strings.Split(k, "/") {
		switch seg {
		case "":
			return NewError(400, "invalid_dataset_index",
				fmt.Sprintf("dataset index key %q has an empty segment", k))
		case ".", "..":
			return NewError(400, "invalid_dataset_index",
				fmt.Sprintf("dataset index key %q has a %q segment; §2.3 forbids it, and a host "+
					"resolving a key against a disk must never be handed one that climbs out", k, seg))
		}
	}
	return nil
}

// ToEntity encodes the release.
func (d ReleaseData) ToEntity() (entity.Entity, error) {
	if err := d.Validate(); err != nil {
		return entity.Entity{}, err
	}
	return encodeAsEntity(TypeApplicationRelease, d)
}

// ToEntity encodes the catalog.
func (d CatalogData) ToEntity() (entity.Entity, error) {
	if err := d.Validate(); err != nil {
		return entity.Entity{}, err
	}
	return encodeAsEntity(TypeApplicationCatalog, d)
}

// ToEntity encodes the adoption record.
func (d AdoptionData) ToEntity() (entity.Entity, error) {
	if err := d.Validate(); err != nil {
		return entity.Entity{}, err
	}
	return encodeAsEntity(TypeApplicationAdoption, d)
}

// ToEntity encodes the dataset index.
func (d DatasetIndexData) ToEntity() (entity.Entity, error) {
	if err := d.Validate(); err != nil {
		return entity.Entity{}, err
	}
	return encodeAsEntity(TypeApplicationDatasetIndex, d)
}

// ReleaseFromEntity decodes a release, refusing anything that is not one.
//
// **The type check is not a formality**: an entity at a release's path whose
// tag says otherwise is not a release that moved, it is a different thing at
// that address.
//
// ⚠ **Decoding is not validating and this does both.** §2 preserves unknown
// fields and never rejects for them (core §2.10) — but a release that breaks
// R3 or R9 is a publisher error a reader **[MUST]** refuse, so the shape
// checks run here rather than waiting for a caller to remember.
func ReleaseFromEntity(e entity.Entity) (ReleaseData, error) {
	var d ReleaseData
	if e.Type != TypeApplicationRelease {
		return d, NewError(400, "invalid_release",
			fmt.Sprintf("entity type %q is not %q", e.Type, TypeApplicationRelease))
	}
	if err := ecf.Decode(e.Data, &d); err != nil {
		return ReleaseData{}, WrapError(400, "invalid_release", "decode release", err)
	}
	if err := d.Validate(); err != nil {
		return ReleaseData{}, err
	}
	return d, nil
}

// CatalogFromEntity decodes a catalog.
func CatalogFromEntity(e entity.Entity) (CatalogData, error) {
	var d CatalogData
	if e.Type != TypeApplicationCatalog {
		return d, NewError(400, "invalid_catalog",
			fmt.Sprintf("entity type %q is not %q", e.Type, TypeApplicationCatalog))
	}
	if err := ecf.Decode(e.Data, &d); err != nil {
		return CatalogData{}, WrapError(400, "invalid_catalog", "decode catalog", err)
	}
	if err := d.Validate(); err != nil {
		return CatalogData{}, err
	}
	return d, nil
}

// AdoptionFromEntity decodes an adoption record.
func AdoptionFromEntity(e entity.Entity) (AdoptionData, error) {
	var d AdoptionData
	if e.Type != TypeApplicationAdoption {
		return d, NewError(400, "invalid_adoption",
			fmt.Sprintf("entity type %q is not %q", e.Type, TypeApplicationAdoption))
	}
	if err := ecf.Decode(e.Data, &d); err != nil {
		return AdoptionData{}, WrapError(400, "invalid_adoption", "decode adoption", err)
	}
	if err := d.Validate(); err != nil {
		return AdoptionData{}, err
	}
	return d, nil
}

// DatasetIndexFromEntity decodes a dataset index page.
func DatasetIndexFromEntity(e entity.Entity) (DatasetIndexData, error) {
	var d DatasetIndexData
	if e.Type != TypeApplicationDatasetIndex {
		return d, NewError(400, "invalid_dataset_index",
			fmt.Sprintf("entity type %q is not %q", e.Type, TypeApplicationDatasetIndex))
	}
	if err := ecf.Decode(e.Data, &d); err != nil {
		return DatasetIndexData{}, WrapError(400, "invalid_dataset_index", "decode dataset index", err)
	}
	if err := d.Validate(); err != nil {
		return DatasetIndexData{}, err
	}
	return d, nil
}
