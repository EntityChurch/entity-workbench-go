// Package filesplane carries this repo's vocabulary for **the person's
// files** — the `files/` plane that `GUIDE-PEER-CONCERNS-AND-NAMESPACES`
// §4.2a specifies and that nothing in this tree authored before this
// package existed.
//
// # The distinction this package exists to hold
//
// §4.2a draws a line that is easy to miss because both sides have
// similar-sounding names, and it writes the second half as a warning:
//
//	files/            a person's own content, with THE PEER as authority
//	imports/{stamp}/  a subgraph that arrived, staged until placed
//	local/files/{r}/  a host filesystem subtree, with THE DISK as authority
//
// `local/files/` is reached through the local-files handler and is *the
// machine's* files. This package is the other plane: entities the peer is
// the authority for, which outlive any application and any disk.
//
// A folder here is **not** a directory. It has no path on any host, it
// needs no mount, and it is meaningful on a peer that has no filesystem
// at all. A mount is a separate, optional binding of a folder to a host
// directory — that is `DOMAIN-LOCAL-FILES`' job and it is not this
// package's.
//
// # The invariant, and it is checked
//
// **No file in this package may import a filesystem.** Not `os`, not
// `io/fs`, not `path/filepath`, not `syscall`. The whole claim of the
// `files/` plane is that the nouns do not need a disk underneath them,
// and an import is how that claim would quietly stop being true.
// `TestVocabularyNeedsNoFilesystem` enforces it by parsing this
// directory, so it fails in the ordinary sweep rather than at a
// cross-compile somebody remembers to run.
//
// Note `path` IS permitted and `path/filepath` is not: tree paths are
// always forward-slashed and are not host paths. That is the entire
// difference, and conflating the two is how a host separator reaches a
// wire path.
//
// # ⭐ No longer provisional — the spike's position was RULED, and three
// details of it were ruled against (adopted 2026-11-11)
//
// This package doc used to say: *"`FolderType`'s tag and `FolderData`'s
// shape are ours, proposed, and not ruled … arch has not specified a
// folder entity, and `DIRECTION-FILES-AND-FOLDERS.md` §7 records 'does a
// folder need its own entity, or is a prefix plus a label enough?' as
// genuinely open. This package takes the position that it does, so that
// the question can be answered by something that runs."*
//
// **It was answered.** `PROPOSAL-APP-CONVENTION-FILES` DRAFT 3
// (2026-11-10, *"a prototype specification: build against it"*) carries
// **F-1 `[MUST]`**, and its §8 addresses this seat by name: *"a host with
// a disk (a desktop host) … a provisional folder type with an `id` field
// becomes `app/files/folder` at `.folder`, without the field."* The
// position held — a folder IS its own entity — and three specifics did
// not:
//
//   - **The tag is `app/files/folder`**, not our `doc/files-folder`. It
//     is a convention type now, so it leaves our application namespace.
//   - **The record binds INSIDE the prefix, at `files/{id}/.folder`**, not
//     at `files/{id}`. ⭐ This is the one that was a latent bug and not a
//     spelling: F-7 binds every attachment to *the folder's prefix* and
//     F-11 keeps a folder current by `pull` **on that prefix**, so a
//     record at `files/{id}` sits OUTSIDE what a pull carries — a folder
//     would have arrived on the other device with its files and no
//     record, and the receiver would have had to invent a label. The
//     spec's own words: *"the record is inside the prefix, so it travels
//     with the folder … a relabel on one device reaches the others."*
//   - **The record carries `label` and nothing else.** Our `id` field is
//     dropped — the path already carries it, and F-10 pins the record, so
//     a second home for one fact is a cross-peer byte difference. Our
//     `created_at_millis` goes with it for the same reason.
//
// `.folder` is **reserved** at the top of a folder (F-1, restated in
// F-4): no file is bound there, and a disk entry of that name at a
// mount's root is a conflict the bridge reports. [FilePath] refuses it.
//
// And the id is now governed: **opaque, minted at creation, never
// changing, ≥128 bits from a random source, and never derived from the
// label** (F-1). [MintFolderID] is the only thing that should produce
// one; `workbench.FolderID`'s derive-from-the-root-name scheme is the
// *shared-folder relationship* key and is not this.
//
// # DRAFT 4, read 2026-11-11 — what it added, and which halves are here
//
// DRAFT 3 → 4 answered our one ask and added two rules. The ask:
// **`.folder` is reserved at the folder's TOP LEVEL only**, which is the
// reading [FilePath] already implemented against F-5 rather than
// assuming — a `.folder` in a directory *inside* a folder is an ordinary
// file and travels. `FILES-DOT-FOLDER-DEPTH` is the check for it.
//
//   - **F-13 — a folder's merge rule is the folder's. ADOPTED**, as
//     [MergeRule] on [FolderData.Merge], with [AgreedMergeRule] for
//     the compare-before-merge. ⚠ We read, preserve and honour a rule
//     and deliberately **write none** — see [AgreedMergeRule] for why
//     that is a sequencing constraint and not an unfinished half.
//     ⛔ **And the step F-13 names cannot be performed as written.** A
//     `merge-config` is **global on a peer** and its `pattern` matches
//     paths **relative to the prefix being merged**, so nothing can
//     name a folder — `EXTENSION-REVISION` v3.16 §4.4.18 says so in its
//     own pseudocode. `workbench.PullFilesFolder` writes the agreed rule
//     globally immediately before the pull and removes it immediately
//     after; that function's doc carries the two costs. Routed as A-67.
//   - **F-14 — a pull converges the RECORDS; the bytes are a second
//     leg. MEASURED** (2026-11-11, fourth session): after a
//     `fast_forward` pull the receiving peer holds the records and
//     **does not hold the blob**, and the second leg fetches it by hash.
//     Its three MUST NOTs are held by the SHAPE of the result rather
//     than by a comment — `workbench.FilesFolderPull` has no field that
//     says the folder is on this device. A host **MUST NOT** report a
//     pull's success as the folder being here; a file whose bytes are
//     not here is **listed, not absent**, and is described as *not
//     available until the holder is reachable* — **never** *missing*,
//     *empty* or *deleted*; and a *keep on this device* choice is
//     recorded **off** the folder, because anything under the prefix
//     travels to every device. F-13 and F-14 are one principle from two
//     sides: what every device must agree on is carried by the folder,
//     what may differ per device never is.
//   - **F-11 gained a MUST: a host reaches `pull` as ONE dispatchable
//     operation**, and MUST NOT write its own convergence walk in its
//     place. **IMPLEMENTED** as `entitysdk.RevisionClient.PullOp`, which
//     dispatches the kernel's own op (`ext/revision/pull.go`, offered
//     since the v0.8.0 release). That handler's comment gives F-11's
//     reason independently: folding the trie walk into one op "is what
//     makes the operation chain-expressible; continuation transforms
//     cannot iterate on the caller side". ⛔ `RevisionClient.Pull` is a
//     CALLER-SIDE composition and is no longer this plane's road — it
//     stays for callers that want the loop in their own process.
//     ⛔ **And a delete travels only if the folder carries F-7's
//     versions attachment**, because the canonical deletion marker is
//     emitted by the auto-versioner and by nothing on the manual-commit
//     road. Measured both ways in
//     `workbench/files_pull_twopeer_test.go`; routed as A-68.
//   - **Renamed:** the attachment is **versions** (`EXTENSION-REVISION`),
//     never `EXTENSION-HISTORY`, and the *history grant* is the
//     *versions grant*. `EXTENSION-HISTORY` is a separate audit a host
//     may offer, not part of any share by this convention.
//
// # F-2 is implemented, and this plane still carries no migration debt
//
// F-2 defines a file record as `{content, size, media_type?,
// modified_at?}` and **nothing a disk observed** — see [FileData],
// which is the type and the reasoning. [WriteFilesFile] in `workbench`
// is the only writer, and it writes this tag.
//
// ⚠ **The contrast is still worth knowing, because it is the shape this
// plane must not adopt.** `workbench.DocFileData` carries `path`,
// `title`, `language`, `kind` and an extension-table `media_type` —
// five observations. That is NOT a violation: it is the mount road's
// record and it predates this convention. But this plane had never
// written a file record before F-2 landed here, so it holds **no**
// migration debt, and it keeps that only while every writer here writes
// `app/files/file`. The check is on the ENCODED bytes
// (`filerecord_test.go`), not on the Go struct, because a struct test
// passes against any future encoder that puts one of those keys on the
// wire.
package filesplane

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
)

const (
	// Prefix is the plane's root, relative to the peer. On a shared peer
	// the person's files nest under their identity
	// (`storage/{identity}/files/`, §4.2a) — that nesting is the shared
	// peer's concern and is deliberately not baked in here, because a
	// single-person peer must not pay for it.
	Prefix = "files/"

	// ImportsPrefix is the staging plane. §4.2a carries a MUST that an
	// arrived subgraph lands here and never directly in `files/`, so that
	// *I made this* stays distinguishable from *this showed up* until the
	// person places it.
	//
	// ⚠ Declared, NOT implemented. Nothing in this tree writes it yet.
	// It is named here so that the next reader finds the address rather
	// than inventing a different one, and so the gap is visible instead
	// of being an absence nobody can see.
	ImportsPrefix = "imports/"

	// FolderType is the folder record's type tag, per F-1. It is a
	// CONVENTION type, so unlike the rest of this repo's `doc/*` tags it
	// is not ours to respell — a host that writes a different tag writes a
	// folder no conformant counterpart can read, and F-8 makes a reader
	// check the type before decoding.
	FolderType = "app/files/folder"

	// FolderRecordName is the reserved segment the folder record binds at,
	// inside the folder's own prefix (F-1).
	//
	// ⛔ **No file is bound here.** The name is reserved at the top of a
	// folder, and a disk entry of this name at a mount's root is a
	// conflict the bridge reports rather than a file to ingest.
	FolderRecordName = ".folder"

	// FolderIDBytes is how much randomness a minted id carries. F-1 sets
	// the floor at 128 bits "so that two of a person's devices creating
	// folders while apart do not collide" — this is the floor exactly,
	// hex-encoded to 32 characters.
	FolderIDBytes = 16

	// DirectoryType is F-5's record for an EMPTY directory inside a
	// folder: *"`app/files/directory`, a record with no fields, is bound
	// at a directory's path only to hold a directory with nothing in
	// it."* Note *at* the directory's path — unlike the folder record,
	// which binds at `.folder` inside its prefix. The asymmetry is the
	// spec's and is deliberate.
	//
	// ⚠ **Declared, NOT implemented** — named here for the reason
	// [ImportsPrefix] is, so the next reader finds the address instead of
	// inventing one, and so the gap is visible rather than being an
	// absence nobody can see. Two halves are owed when F-5 is adopted:
	// writing one for an empty directory, and F-5's reader MUST — *"a
	// reader MUST treat a recorded directory and an inferred one as the
	// same directory"*. ⛔ Until then, one of these arriving by sync
	// renders in the explorer as a zero-byte FILE named for the
	// directory, because our directory rows are inferred from the paths
	// beneath them and a record-only directory has none.
	DirectoryType = "app/files/directory"
)

// FolderData is one folder of the person's files.
//
// Compare `workbench.FolderData`, which is the *shared-folder
// relationship* record and whose `Path` and `Root` are mandatory — it
// cannot name a folder that has no host directory. That is the weld this
// type exists without: there is no path here, and there is no mount.
// Whether a folder is materialized anywhere, and whether it is shared
// with anyone, are separate optional bindings that name a folder by ID.
// ⛔ **Two fields, and the two that were here are gone on purpose.** F-1
// defines the record as `{label, merge?}`; F-10 pins the record, so an
// extra member is a difference two conformant hosts would observe across
// a peer boundary. `id` left because the path carries it (F-5's *one
// fact, one home*) — see [Folder], which is where the id and the record
// meet. `created_at_millis` left because it is nobody else's fact: a
// folder's creation time is not something a counterpart can verify or
// needs, and a surface that wants it can keep it locally outside this
// plane.
type FolderData struct {
	// Label is what a person calls it. Unlike a mount's label there is no
	// basename to default to — a folder with no disk has no basename — so
	// an empty Label means "render the id", which is what F-1 permits
	// ("a host MAY show the id when a folder has no record").
	Label string `cbor:"label"`
	// Merge is F-13's rule for how this folder resolves a collision,
	// absent meaning the convention's own default ([DefaultMergeRule]).
	//
	// ⚠ **Nothing in this tree writes it, and the field is here anyway**,
	// which is the point: `ecf.Decode` ignores unknown CBOR keys, so
	// before this field existed a decode-modify-encode of a record
	// carrying `merge` — a relabel, say — would have silently deleted a
	// rule the person set on another device and reported success. The
	// rule is read, preserved and honoured here; writing one waits on a
	// second host implementing F-13's comparison ([AgreedMergeRule]).
	Merge *MergeRule `cbor:"merge,omitempty"`
}

// Folder is a folder as a reader sees it: the id, which comes from the
// PATH, and the record, which comes from the ENTITY.
//
// It exists because F-1 deliberately keeps the id out of the record, so
// the two halves are read from two places and something has to join them.
// A reader that carried only [FolderData] would have a label and no way
// to address what it labels.
type Folder struct {
	ID     string
	Record FolderData
}

// Display is what to show a person: the label, or the id when there is no
// label. F-1 permits showing the id for a folder with no record, and the
// same is the only honest answer for a record with an empty label.
//
// It is NOT a fallback that invents a name. Deriving a label from the id
// would read as something the person chose.
func (f Folder) Display() string {
	if f.Record.Label != "" {
		return f.Record.Label
	}
	return f.ID
}

// ToEntity encodes the folder as an entity of type [FolderType].
func (d FolderData) ToEntity() (entity.Entity, error) {
	raw, err := ecf.Encode(d)
	if err != nil {
		return entity.Entity{}, fmt.Errorf("encode %s: %w", FolderType, err)
	}
	return entity.NewEntity(FolderType, cbor.RawMessage(raw))
}

// FolderDataFromEntity decodes a folder entity.
//
// It refuses a different type rather than decoding whatever happens to
// fit: `files/{id}` is a path a sync could deliver anything to, and a
// permissive decode would render a foreign entity as an empty folder.
func FolderDataFromEntity(ent entity.Entity) (FolderData, error) {
	if ent.Type != FolderType {
		return FolderData{}, fmt.Errorf("expected %s, got %s", FolderType, ent.Type)
	}
	var d FolderData
	if err := ecf.Decode(ent.Data, &d); err != nil {
		return FolderData{}, fmt.Errorf("decode %s: %w", FolderType, err)
	}
	return d, nil
}

// ErrInvalidFolderID is the sentinel for a malformed folder ID.
var ErrInvalidFolderID = errors.New("filesplane: invalid folder id")

// ValidateFolderID refuses an ID that cannot be a single tree-path
// segment.
//
// This is the refusal `mount <dir> <prefix>` does not have: that verb
// takes its prefix positionally with no default and no check, which is
// how a person's content can land in an application namespace — the exact
// case §4.2a's first MUST exists to stop. The address here is not a
// caller's choice, so there is nothing to get wrong.
func ValidateFolderID(id string) error {
	switch {
	case id == "":
		return fmt.Errorf("%w: empty", ErrInvalidFolderID)
	case strings.ContainsRune(id, '/'):
		return fmt.Errorf("%w: %q contains a separator; a folder id is ONE segment", ErrInvalidFolderID, id)
	case id == "." || id == "..":
		return fmt.Errorf("%w: %q is a relative-path segment", ErrInvalidFolderID, id)
	case strings.TrimSpace(id) != id:
		return fmt.Errorf("%w: %q is surrounded by whitespace", ErrInvalidFolderID, id)
	}
	// A control byte in a tree path is not renderable and not loggable
	// without escaping; refuse at the boundary rather than downstream.
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: %q holds a control character", ErrInvalidFolderID, id)
		}
	}
	return nil
}

// MintFolderID returns a new folder id per F-1: opaque, ≥128 bits of
// randomness, a valid path segment, and not derived from anything.
//
// ⚠ **It takes no label, and that is the rule rather than an omission.**
// F-1: the id "MUST NOT be derived from the label" — a label-derived id
// changes when a person renames, which is precisely what *the id never
// changes* forbids, and every attachment keys on the prefix.
//
// The error is returned rather than swallowed because a folder id with no
// entropy behind it is worse than no folder: two devices would mint the
// same one while apart, and F-1's collision floor exists for exactly that
// case. There is no fallback to a counter or a clock.
func MintFolderID() (string, error) {
	b := make([]byte, FolderIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("filesplane: mint folder id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// FolderPath is where the folder RECORD binds: `files/{id}/.folder`
// (F-1).
//
// ⚠ It is inside the folder's own prefix, which is load-bearing and not a
// layout preference: F-7 binds attachments to the folder's prefix and
// F-11 keeps a folder current by `pull` on it, so a record bound beside
// the prefix instead of within it does not travel with the folder. This
// package bound it at `files/{id}` until 2026-11-11 and would have
// delivered labelless folders to a second device.
func FolderPath(id string) string { return ContentPrefix(id) + FolderRecordName }

// ContentPrefix is the prefix every file in the folder sits under:
// `files/{id}/`. The trailing slash is part of it — a prefix without one
// matches a sibling folder whose ID shares a leading substring.
func ContentPrefix(id string) string { return Prefix + id + "/" }

// ContentNamespace is the `system/content` NAMESPACE one folder's bytes are
// ingested into — the resource target of the `ingest` that binds each hash
// at `{namespace}/{hex(H)}` per `EXTENSION-CONTENT` §6.4.2, and the one a
// reader of that folder names on its `get`.
//
// # Why it is outside `system/content/`, which is the whole point
//
// §6.4.1's namespace-scoped topology makes the namespace the authorization
// boundary for bytes, and a boundary is only a boundary if a grant can name
// one side without naming the other. **`system/content` is where PUBLISHED
// closures are bound** — it has to be, because it is the canonical default
// and therefore the only namespace a stranger's conforming consumer knows
// how to ask for. And a public-site grant needs `system/content/*` as well
// as the bare form, because `-L`'s per-leaf check runs at
// `{namespace}/{hex(H)}`.
//
// ⛔ **So a folder namespace nested under `system/content/` would be
// covered by every public-site grant we write.** `system/content/*` is a
// subtree pattern; `system/content/files/{id}/00ab…` is inside it.
// Publishing a site would hand every peer that can dial us by-hash access
// to every mounted-free folder's bytes. That is not a hypothetical: the
// bare-namespace-only grant this repo shipped until 2026-11-22 authorized
// nothing at all, and the moment it was fixed to work it would have
// authorized this too.
//
// ⇒ **The folder bytes live in the application's own subtree**, and the two
// namespaces are siblings rather than parent and child. Arch asked for
// exactly this as `W-21s-1` — *bind a shared folder's bytes in a namespace
// of their own, and narrow the grant to it* — under
// `PROPOSAL-APP-CONVENTION-FILES` Amendment 4 to DRAFT 6, whose `A4-2` says
// a grant over `system/content/*` **MUST NOT** be written for another
// person.
//
// ⚠ **Nothing requires a namespace to sit under `system/content/`.** The
// namespace is the dispatch's resource target, read by the handler as
// `hctx.ExtractResourcePath()` and used verbatim in the binding path
// (`content.BindingPath`); core-go's `system/content` is a default, not a
// root. A reader of a folder names this path the same way it would name any
// other.
func ContentNamespace(id string) string { return ContentNamespacePrefix + id }

// ContentNamespacePrefix is the parent of every folder's content namespace.
// Exported so a grant writer can say *"this folder and no other"* and a
// reader of the tree can tell these bindings from anything else.
const ContentNamespacePrefix = "app/workbench/files/content/"

// ErrReservedName is the sentinel for a file path that would collide with
// the folder record's reserved name.
var ErrReservedName = errors.New("filesplane: reserved name")

// FilePath is where one file binds: `files/{id}/{rel}`.
//
// rel is a forward-slashed path relative to the folder and may contain
// separators — nested folders inside a folder are inferred from the paths
// beneath it, exactly as the explorer already infers them, with no entity
// per level.
//
// ⛔ **It refuses `.folder` at the TOP of the folder** (F-1 reserves the
// name there; F-4 restates it as the one addition to §1.4's path rules).
// A write admitted there would overwrite the folder's own record with a
// file — losing the label, and on the next pull propagating the loss to
// every other device. The reservation is depth-one only: `notes/.folder`
// is an ordinary file, because the name is reserved *at the top of a
// folder* and a nested directory is not one.
func FilePath(id, rel string) (string, error) {
	clean := strings.TrimPrefix(rel, "/")
	if clean == FolderRecordName {
		return "", fmt.Errorf("%w: %q is reserved for the folder record at the top of a folder (F-1)",
			ErrReservedName, FolderRecordName)
	}
	return ContentPrefix(id) + clean, nil
}

// IsReservedRel reports whether a folder-relative path is the folder's
// own bookkeeping rather than one of the person's files — `.folder`
// itself, **and anything beneath it**.
//
// ⛔ **The subtree, not just the name.** F-1 reserves `.folder` at the
// top of a folder and for a long time only the record itself bound
// there, so every caller compared `rel == FolderRecordName` and was
// right. FILES Amendment 14 changed that: a mount now binds an
// `app/files/declaration` beside **each** bundle entry, at
// `files/{id}/.folder/declared/{entry_hex}/{declaration_hex}`
// (`ext/localfiles/bundle.go`). An exact-match check lets every one of
// those through as a person's file — **one phantom per real file**, so
// the error grows with the folder — and the callers that classify
// before they filter then report the kernel's own records as *not a
// file* in a sentence addressed to a person.
//
// The reservation stays depth-one with respect to NESTING: `notes/.folder`
// is an ordinary file, because the name is reserved at the top of a
// folder and a nested directory is not one. This takes a path already
// relative to the folder, so that distinction is the caller's to have
// made and this function does not re-derive it.
func IsReservedRel(rel string) bool {
	return rel == FolderRecordName || strings.HasPrefix(rel, FolderRecordName+"/")
}

// RelativeToFolder returns the folder-relative path of a tree path, and
// whether it is a FILE inside the folder.
//
// Two paths report false, for one reason — neither is a file in the
// folder, and a caller that let either through would list it as a child:
//
//   - `files/{id}` itself, the bare prefix.
//   - ⛔ `files/{id}/.folder`, the folder's own record. **This case
//     arrived with F-1**: when the record bound beside the prefix it was
//     excluded by arithmetic, and now that it binds inside the prefix it
//     has to be excluded on purpose. Forget it and every folder lists a
//     phantom first file called `.folder` whose size is the label's.
//
// It accepts a relative or a peer-qualified path (see [planeRelative]) —
// the third helper here to need that, and the third place the same
// AP58 bug was live.
func RelativeToFolder(path, id string) (string, bool) {
	rest, ok := planeRelative(path)
	if !ok {
		return "", false
	}
	rel, cut := strings.CutPrefix(rest, id+"/")
	if !cut || rel == "" || IsReservedRel(rel) {
		return "", false
	}
	return rel, true
}

// planeRelative strips a tree path down to the part inside this plane —
// the `{id}/…` remainder after `files/` — accepting the peer-relative and
// the PEER-QUALIFIED spellings of the same path.
//
// ⛔ **Both spellings reach us and taking only one is AP58, which this
// repo has now shipped three times.** `Store.List` returns qualified paths
// (`/{peer_id}/files/{id}/.folder`) while a literal in our own source is
// relative (`files/{id}/.folder`), so a helper that only does
// `HasPrefix(p, "files/")` matches NOTHING against a real store's listing
// and returns a confidently empty answer. It was live in
// `ListFilesFolders` and its own test did not catch it, because that test
// drove a store whose listing happens to be relative — **the bug surfaced
// only when a verb ran it against a real peer.**
//
// ⛔ **The peer-id segment is dropped ONLY from an ABSOLUTE path, and that
// condition is the whole correctness of this function.** A first draft
// dropped one leading segment from any path, and the package's own
// two-planes tests failed on the spot: `local/files/notes/a.md` became
// `files/notes/a.md`, so **the machine's files resolved to a folder of the
// person's own** — the single confusion this package exists to prevent
// (§4.2a draws the line and writes the second half as a warning).
//
// A leading `/` is what distinguishes the two sources: `Store.List`
// returns `/{peer_id}/…` and a literal in our source is relative with no
// slash. So an absolute path has a peer id to drop and a relative one
// does not, and `/{peer_id}/local/files/…` is still refused — the drop
// leaves `local/files/…`, which does not start at this plane.
func planeRelative(path string) (string, bool) {
	if rest, ok := strings.CutPrefix(path, Prefix); ok {
		return rest, true
	}
	if !strings.HasPrefix(path, "/") {
		return "", false
	}
	p := strings.TrimPrefix(path, "/")
	if rest, ok := strings.CutPrefix(p, Prefix); ok {
		return rest, true
	}
	// Qualified: drop exactly one leading segment — the peer id — once.
	if _, after, found := strings.Cut(p, "/"); found {
		if rest, ok := strings.CutPrefix(after, Prefix); ok {
			return rest, true
		}
	}
	return "", false
}

// IsFolderRecordPath reports whether a tree path is a folder's own record,
// and the folder id it belongs to. Accepts a relative or a peer-qualified
// path (see [planeRelative]).
//
// It exists so that a listing, a sync adapter or a watcher can tell *the
// folder's record* apart from *a file* without re-deriving the layout —
// the distinction every reader of this plane needs and the one
// [RelativeToFolder] hides by design.
func IsFolderRecordPath(path string) (string, bool) {
	rest, ok := planeRelative(path)
	if !ok {
		return "", false
	}
	id, cut := strings.CutSuffix(rest, "/"+FolderRecordName)
	if !cut || id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// FolderIDFromPath pulls the folder ID out of any path inside the plane,
// returning false for a path that is not in it. Accepts a relative or a
// peer-qualified path (see [planeRelative]).
func FolderIDFromPath(path string) (string, bool) {
	rest, ok := planeRelative(path)
	if !ok || rest == "" {
		return "", false
	}
	if idx := strings.Index(rest, "/"); idx >= 0 {
		rest = rest[:idx]
	}
	if rest == "" {
		return "", false
	}
	return rest, true
}
