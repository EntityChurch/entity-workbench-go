// Package filebundle implements `APP-CONVENTION-FILE-BUNDLE` §2 — the
// entries, §2.1's well-formedness rules `W1`–`W6`, and §2.2's bundle name —
// as a PURE function over bindings.
//
// # Why this package exists before anything that uses it
//
// Every cross-stack agreement check in the build chain compares **one**
// value: a file bundle's name. The convention's own §9 marks its naming
// rules *"authored; not yet exercised"*, and it is the one part of that
// design that **cannot be corrected later** — a rebuilt reader costs a
// release, a changed name invalidates every record that cited it. So the
// name comes first, alone, with no repository, no runner and no network, and
// a fixture corpus two stacks compute independently comes second.
//
// # What a file bundle is
//
// One model for a directory of files wherever it appears — a person's
// folder, a repository's version, a build's input or output, an
// application's payload — by one criterion (§1): **an entry carries exactly
// what a materialized file system must reproduce for the files to behave the
// same.** Three entry types, one derived name. Nothing else: no time, owner,
// other permission bit, media type, size or name. The path is the name; a
// file's size is its blob's `total_size`.
//
// # The shape of this API, and the two things it refuses to guess
//
// **A bundle says which of §2.2's two cases it is.** A bundle rooted at a
// directory is named by a trie root over its bindings; a bundle that IS one
// file or one link is named by that entry's hash. ⛔ **The two are not
// distinguishable from a binding set** — *a directory holding one file* and
// *a bundle that is one file* are different bundles with different names,
// and §2.3 holds them at different prefixes (`held/tree/` vs
// `held/entry/`), which is open question `O17`. So [Bundle] carries the
// discriminator and [NewTree] / [NewEntry] are the two constructors. A
// single function taking a binding set would have had to guess, and would
// have been right about half the corpus.
//
// **W6 has two tiers and the caller decides which it can afford.** §2.1:
// a party checks the declared chunking pair always, and the chunk list
// *"where the checking party holds the file's bytes."* Hand [Bundle.Blobs] a
// [BlobSource] and the declared pair is checked; hand it one that also
// returns bytes and the split is checked too. A nil source checks neither
// and says so in the report rather than reporting a pass.
//
// # Floor format — why this can refuse outright
//
// §2.2 makes the name **derive-to-meet** in the floor content-hash format
// (`ECFv1-SHA-256`), over floor hashes all the way down, so two parties
// reach one value. We are floor-home, so today this is free. It is a trap
// the day we are not, and §2.2 anticipates exactly that, making it a MUST
// to say so rather than name a bundle in the home format.
//
// **Half of the trap is now gone, and the half that remains is a different
// one than we first routed.** We reported to core-go that
// `core/tree.StoreTrieNode` authors nodes in the process-global home
// format and that neither it nor `tree.BuildTrie` takes a format, so a
// non-floor home could not compute a name at all (measured 2026-12-08,
// `CG-08j-1`). That is fixed upstream: `tree.BuildTrieFormat` and friends
// take an `alg`, and — the part our ask missed — they carry it into
// `TriePut`'s internals, so *promoted interior nodes* are in `alg` too and
// not just the ones a build authors directly. Every trie we build for a
// name now passes [FloorAlgorithm] explicitly, whatever the home format
// is, which is why [EmptyName] no longer refuses on a non-floor home: the
// empty root has no leaves to be in the wrong format.
//
// What still refuses is the **leaves**. `BuildTrieFormat` stores binding
// value hashes as given, by design, so naming a non-empty bundle at the
// floor needs floor hashes for every entry entity — and a file entry's own
// fields carry its blob and chunk hashes, which are the home format's too.
// Converting them is not a re-encode: it needs the bytes, re-chunked and
// re-hashed at the floor. So [ErrNoFloorSupport] stays, now naming the
// blocker we can still measure rather than one that has been fixed. ⛔ **We
// have no non-floor peer to test a conversion against, so this is left
// refused rather than written blind** — a reachability-free code path that
// computes an identity is worse than an honest refusal.
package filebundle

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/tree"
	"go.entitychurch.org/entity-core-go/core/types"
)

// The three entry types of §2. The convention is `app/file-bundle`; the
// word is the thing, and `app/` is a closed set this app-id is in (§7).
const (
	TypeFile      = "app/file-bundle/file"
	TypeLink      = "app/file-bundle/link"
	TypeDirectory = "app/file-bundle/directory"
)

// FloorAlgorithm is the content-hash format §2.2's derive-to-meet
// disposition pins the name to: `ECFv1-SHA-256`, format code 0x00.
const FloorAlgorithm = hash.AlgorithmSHA256

// Kind is which of §2's three entry types an entry is.
type Kind string

// The kinds, spelled as the suffix of the type path.
const (
	KindFile      Kind = "file"
	KindLink      Kind = "link"
	KindDirectory Kind = "directory"
)

// Binding is one path and the entity bound there — the input to everything
// here, because §2.1 defines a bundle as *a set of bindings* and every rule
// reads the entity, not a summary of it.
//
// Path is relative to the bundle's root and carries no peer namespace: a
// bundle is the same files whoever holds it, which is the whole point of
// the name.
type Binding struct {
	Path   string
	Entity entity.Entity
}

// Entry is a parsed §2 entry. Zero fields outside its kind are meaningful:
// Content and Executable for a file, Target for a link, nothing for a
// directory.
type Entry struct {
	Kind Kind
	// Content is a file's `system/content/blob` hash.
	Content hash.Hash
	// Executable is written only when true (§2, *one encoding per state*).
	Executable bool
	// Target is a link's target AS BYTES, exactly as the source holds it.
	// Never resolved, never followed, and not required to be UTF-8 (`T4`).
	Target []byte
}

// BundleKind is which of §2.2's two naming cases a bundle is.
type BundleKind int

const (
	// TreeBundle is a bundle rooted at a directory, named by the trie root
	// over its bindings. Held under `app/file-bundle/held/tree/{name_hex}/`.
	TreeBundle BundleKind = iota
	// EntryBundle is a bundle that IS one file or one link — a NAR whose
	// root is not a directory, a build whose output is one file — named by
	// that entry's hash. Held at `app/file-bundle/held/entry/{name_hex}`.
	EntryBundle
)

// Bundle is a file bundle as this package takes it: which naming case it
// is, its bindings, and optionally where its blobs can be read for W6.
type Bundle struct {
	Kind BundleKind
	// Bindings is the set §2.1 reads. For an EntryBundle it holds exactly
	// one binding, whose Path is ignored — the bundle has no interior
	// path, which is what makes it a different bundle from a directory
	// holding one file.
	Bindings []Binding
	// Blobs, when non-nil, is consulted for W6. Nil means W6 is NOT
	// checked and the report says so; see [Report.W6Checked].
	Blobs BlobSource
	// Chunker, when non-nil AND Blobs returns bytes, runs W6's second
	// tier: that a file's chunk list is the one §3.6.3 yields from its
	// bytes. Both are required because they are different things to hold —
	// the bytes, and the ability to split them the canonical way.
	Chunker Chunker
}

// NewTree is a bundle rooted at a directory (§2.2's first case).
func NewTree(bindings []Binding) Bundle {
	return Bundle{Kind: TreeBundle, Bindings: bindings}
}

// NewEntry is a bundle that is one file or one link (§2.2's second case).
func NewEntry(ent entity.Entity) Bundle {
	return Bundle{Kind: EntryBundle, Bindings: []Binding{{Entity: ent}}}
}

// WithBlobs returns b with a W6 blob source attached, enabling W6's
// declared-pair tier.
func (b Bundle) WithBlobs(src BlobSource) Bundle { b.Blobs = src; return b }

// WithChunker returns b with a canonical chunker attached, enabling W6's
// second tier wherever [BlobSource.Bytes] also answers.
func (b Bundle) WithChunker(c Chunker) Bundle { b.Chunker = c; return b }

// BlobSource reads the blobs a bundle's files name, for W6.
//
// **Two tiers, and the second is optional on purpose** (§2.1): Blob gives
// the declared `chunking` / `chunk_size` pair, which any party holding the
// entries can check. Bytes gives the file's bytes, which only a party
// holding them has — and only that party can check that the chunk list is
// the one §3.6.3 yields. A source returning (nil, false) from Bytes is
// honest, not broken: *"a party holding the entries and not the bytes
// checks the declared pair only."*
type BlobSource interface {
	// Blob returns the blob entity's data for a content hash.
	Blob(h hash.Hash) (types.ContentBlobData, bool)
	// Bytes returns the file's bytes, if this party holds them.
	Bytes(h hash.Hash) ([]byte, bool)
}

// Chunker splits bytes the way `EXTENSION-CONTENT` §3.6.3 does, for W6's
// second tier. Supplied by the caller rather than implemented here: this
// package owns the NAME, and a chunker is content's.
type Chunker interface {
	Chunks(data []byte, chunkSize uint64) []hash.Hash
}

// Violation is one failing (path, rule) pair. §2.1 requires a refusal to
// name each, which is why this carries both and never collapses to a count.
type Violation struct {
	// Rule is "W1".."W6".
	Rule string
	// Path is the failing binding's path. Empty for an EntryBundle, whose
	// entry has no interior path.
	Path string
	// Detail says what about it failed, in terms a reader can act on.
	Detail string
}

func (v Violation) String() string {
	p := v.Path
	if p == "" {
		p = "<bundle root>"
	}
	return fmt.Sprintf("%s at %q: %s", v.Rule, p, v.Detail)
}

// Report is the outcome of [Check].
type Report struct {
	// Structural holds W1–W5 failures. **Every posture refuses on these**
	// (§2.1): naming, holding, raising and materializing alike.
	Structural []Violation
	// Chunking holds W6 failures. Naming and holding refuse on these;
	// raising and materializing REPORT them and proceed, because the bytes
	// are correct and only the name is at stake.
	Chunking []Violation
	// W6Checked says whether W6 was checked at all — false when no
	// [BlobSource] was supplied. ⛔ An empty Chunking with W6Checked false
	// is NOT a pass, and a caller that reads it as one has built the
	// check-reporting-clean-while-switched-off failure.
	W6Checked bool
	// BytesChecked says whether W6's second tier ran — whether any file's
	// chunk list was checked against its actual bytes, rather than only
	// its declared pair.
	BytesChecked bool
}

// OK reports whether a party that NAMES or HOLDS the bundle may proceed:
// W1–W6 all hold. See [Report.OKToMaterialize] for the other posture.
func (r Report) OK() bool { return len(r.Structural) == 0 && len(r.Chunking) == 0 }

// OKToMaterialize reports whether a party that RAISES or MATERIALIZES the
// bundle may proceed: W1–W5 hold. W6 failures are reported, not refused.
func (r Report) OKToMaterialize() bool { return len(r.Structural) == 0 }

// Err renders the naming/holding refusal: every failing path and rule, which
// §2.1 makes the report. Returns nil when [Report.OK].
func (r Report) Err() error {
	if r.OK() {
		return nil
	}
	all := append(append([]Violation{}, r.Structural...), r.Chunking...)
	parts := make([]string, 0, len(all))
	for _, v := range all {
		parts = append(parts, v.String())
	}
	return fmt.Errorf("file bundle refused (%d violation(s)): %s",
		len(all), strings.Join(parts, "; "))
}

// ErrNoFloorSupport is returned by [Name] when the process's home
// content-hash format is not the floor.
//
// §2.2 makes this a MUST rather than a degradation: *"a peer without floor
// support cannot name a bundle and says so rather than naming one in its
// home format."* A name in the wrong format is not a worse name, it is a
// different value that two parties would disagree on silently.
// ⛔ **Its reason changed on 2026-12-09 and the old one is fixed.** It used
// to say the trie could not be built at the floor from here, which was true
// until `core/tree` gained `BuildTrieFormat` (`CG-08j-1`). The trie is now
// always built at the floor. What refuses is that the *leaf* hashes this
// process holds — every entry entity, and inside a file entry its blob and
// chunk hashes — are in the home format, and reaching their floor values
// needs the bytes re-chunked and re-hashed, not a re-encode.
var ErrNoFloorSupport = errors.New(
	"filebundle: cannot compute a bundle name: §2.2 pins the name to the ECFv1-SHA-256 floor " +
		"over floor hashes all the way down, and this process authors in another format; the trie " +
		"is built at the floor, but the entry and blob hashes it binds are this process's own and " +
		"converting them needs the bytes, not a re-encode")

// ParseEntry reads one §2 entry, enforcing W1 and W2 on it.
//
// ⛔ **It decodes to a map, not to a struct, and that is load-bearing.** W2
// is *"exactly its type's fields: no other key, no null, no
// `executable: false`"*. A struct decode silently ignores unknown keys and
// cannot tell an absent optional from an explicit null — so it would make W2
// unenforceable while looking like it enforced it. `ENTITY-NATIVE-TYPE-SYSTEM`
// §2.4 reads a null optional as absent *except where the field's definition
// says what null means*, and §2 says it means nothing here: `executable: null`
// is refused, not read as absent, because a null hashes differently.
func ParseEntry(ent entity.Entity) (Entry, []Violation) {
	var vs []Violation
	bad := func(rule, detail string) (Entry, []Violation) {
		return Entry{}, append(vs, Violation{Rule: rule, Detail: detail})
	}

	var kind Kind
	switch ent.Type {
	case TypeFile:
		kind = KindFile
	case TypeLink:
		kind = KindLink
	case TypeDirectory:
		kind = KindDirectory
	default:
		return bad("W1", fmt.Sprintf("entity type %q is not one of %s, %s, %s",
			ent.Type, TypeFile, TypeLink, TypeDirectory))
	}

	fields := map[string]cbor.RawMessage{}
	if len(ent.Data) > 0 {
		if err := cbor.Unmarshal(ent.Data, &fields); err != nil {
			return bad("W2", fmt.Sprintf("data is not a map of fields: %v", err))
		}
	}

	// isNull distinguishes an explicit CBOR null (0xf6) from an absent key,
	// which is the distinction W2 turns on.
	isNull := func(raw cbor.RawMessage) bool {
		return len(raw) == 1 && raw[0] == 0xf6
	}

	e := Entry{Kind: kind}
	switch kind {
	case KindFile:
		for k, raw := range fields {
			switch k {
			case "content":
				if isNull(raw) {
					vs = append(vs, Violation{Rule: "W2", Detail: "`content` is null"})
					continue
				}
				if err := cbor.Unmarshal(raw, &e.Content); err != nil {
					vs = append(vs, Violation{Rule: "W2",
						Detail: fmt.Sprintf("`content` is not a hash: %v", err)})
				}
			case "executable":
				if isNull(raw) {
					vs = append(vs, Violation{Rule: "W2",
						Detail: "`executable` is null; §2 says null means nothing for this type, " +
							"so it is refused rather than read as absent"})
					continue
				}
				var b bool
				if err := cbor.Unmarshal(raw, &b); err != nil {
					vs = append(vs, Violation{Rule: "W2",
						Detail: fmt.Sprintf("`executable` is not a boolean: %v", err)})
					continue
				}
				if !b {
					vs = append(vs, Violation{Rule: "W2",
						Detail: "`executable: false`; §2 writes it only when true — one encoding per state"})
					continue
				}
				e.Executable = true
			default:
				vs = append(vs, Violation{Rule: "W2",
					Detail: fmt.Sprintf("unexpected field %q on a %s entry", k, TypeFile)})
			}
		}
		if _, ok := fields["content"]; !ok {
			vs = append(vs, Violation{Rule: "W2", Detail: "a `file` entry has no `content`"})
		}

	case KindLink:
		for k, raw := range fields {
			switch k {
			case "target":
				if isNull(raw) {
					vs = append(vs, Violation{Rule: "W2", Detail: "`target` is null"})
					continue
				}
				if err := cbor.Unmarshal(raw, &e.Target); err != nil {
					vs = append(vs, Violation{Rule: "W2",
						Detail: fmt.Sprintf("`target` is not a byte string: %v", err)})
				}
			default:
				vs = append(vs, Violation{Rule: "W2",
					Detail: fmt.Sprintf("unexpected field %q on a %s entry", k, TypeLink)})
			}
		}
		if _, ok := fields["target"]; !ok {
			vs = append(vs, Violation{Rule: "W2", Detail: "a `link` entry has no `target`"})
		}

	case KindDirectory:
		for k := range fields {
			vs = append(vs, Violation{Rule: "W2",
				Detail: fmt.Sprintf("unexpected field %q on a %s entry, whose data is the empty map",
					k, TypeDirectory)})
		}
	}

	if len(vs) > 0 {
		return Entry{Kind: kind}, vs
	}
	return e, nil
}

// Check runs W1–W6 over a bundle and returns the [Report]. It never writes
// anything: §2.1's refusal IS the report.
//
// ⛔ **Deletion markers are dropped before any rule runs**, and getting this
// wrong is a bug this package shipped for about an hour. §2.1: *"Deletion
// markers in a version's trie are not bindings of the bundle (§2.2) and are
// ignored here."* Stripping them only in the name projection made `Check`
// refuse, under W1, a version trie carrying its own deletion history — which
// is the ORDINARY case, since `EXTENSION-REVISION` §6.1 carries a marker
// forward at every path deleted since any ancestor. Caught by `T7`.
//
// A redundant `directory` is NOT dropped here, and that asymmetry is the
// convention's: §2.1 calls it *"redundant, not ill-formed"*, so it is a
// well-formed binding that the NAME ignores. Only the name projection
// ([NameBindings]) removes it.
func Check(b Bundle) Report {
	var r Report

	at := func(vs []Violation, path string) []Violation {
		out := make([]Violation, 0, len(vs))
		for _, v := range vs {
			v.Path = path
			out = append(out, v)
		}
		return out
	}

	if b.Kind == EntryBundle {
		switch len(b.Bindings) {
		case 1:
			e, vs := ParseEntry(b.Bindings[0].Entity)
			r.Structural = append(r.Structural, at(vs, "")...)
			if e.Kind == KindDirectory {
				r.Structural = append(r.Structural, Violation{Rule: "W4",
					Detail: "a bundle that IS one entry cannot be a `directory`: §2.2's second " +
						"case is one file or one link, and §2 forbids a `directory` at the root"})
			}
			r.checkW6(b, b.Bindings[0], e, "")
		default:
			r.Structural = append(r.Structural, Violation{Rule: "W1",
				Detail: fmt.Sprintf("a bundle named by one entry has %d bindings, not 1",
					len(b.Bindings))})
		}
		return r
	}

	// §2.1: a version's deletion markers are not bindings of the bundle.
	// Dropped here, before any rule, not just in the name.
	bindings := make([]Binding, 0, len(b.Bindings))
	for _, bd := range b.Bindings {
		if bd.Entity.Type == types.TypeDeletionMarker {
			continue
		}
		bindings = append(bindings, bd)
	}

	// W1, W2, W5 and W6 are per binding; W3 and W4 are about the set.
	parsed := make([]Entry, len(bindings))
	for i, bd := range bindings {
		e, vs := ParseEntry(bd.Entity)
		parsed[i] = e
		r.Structural = append(r.Structural, at(vs, bd.Path)...)

		// W5: every path segment is admitted by ENTITY-CORE-PROTOCOL §1.4.
		if bd.Path == "" {
			r.Structural = append(r.Structural, Violation{Rule: "W5", Path: bd.Path,
				Detail: "empty path: a bundle rooted at a directory binds nothing at its own root"})
		} else if err := store.PathRulesHold(bd.Path); err != nil {
			r.Structural = append(r.Structural, Violation{Rule: "W5", Path: bd.Path,
				Detail: err.Error()})
		} else {
			for _, seg := range strings.Split(bd.Path, "/") {
				if !store.IsSafePathSegment(seg) {
					r.Structural = append(r.Structural, Violation{Rule: "W5", Path: bd.Path,
						Detail: fmt.Sprintf("segment %q is not admitted as one path segment", seg)})
				}
			}
		}

		// W4: no `directory` is bound at the root. A tree bundle binds
		// nothing at "" at all (caught by W5 above), so what W4 names here
		// is the shape a producer actually emits.
		if e.Kind == KindDirectory && bd.Path == "" {
			r.Structural = append(r.Structural, Violation{Rule: "W4", Path: bd.Path,
				Detail: "a `directory` entry is bound at the bundle's root"})
		}

		r.checkW6(b, bd, e, bd.Path)
	}

	// W3: nothing is bound below the path of a `file` or a `link`.
	//
	// Checked by prefix over the whole set rather than per pair, because
	// the offender is any binding below the leaf — not only a direct child.
	for i, bd := range bindings {
		if parsed[i].Kind != KindFile && parsed[i].Kind != KindLink {
			continue
		}
		if bd.Path == "" {
			continue
		}
		for j, other := range bindings {
			if i == j {
				continue
			}
			if strings.HasPrefix(other.Path, bd.Path+"/") {
				r.Structural = append(r.Structural, Violation{Rule: "W3", Path: other.Path,
					Detail: fmt.Sprintf("bound below %q, which is a %s", bd.Path, parsed[i].Kind)})
			}
		}
	}

	return r
}

// checkW6 appends this binding's W6 result. It is a method so that
// W6Checked / BytesChecked can only be set where the check actually ran —
// a flag set by the caller is a flag that lies.
func (r *Report) checkW6(b Bundle, bd Binding, e Entry, path string) {
	if e.Kind != KindFile || b.Blobs == nil {
		return
	}
	r.W6Checked = true

	blob, ok := b.Blobs.Blob(e.Content)
	if !ok {
		r.Chunking = append(r.Chunking, Violation{Rule: "W6", Path: path,
			Detail: fmt.Sprintf("the blob %s this file names is not held, so its chunking "+
				"cannot be checked", e.Content)})
		return
	}
	if blob.Chunking != types.ChunkingFastCDC || blob.ChunkSize != types.DefaultChunkSize {
		r.Chunking = append(r.Chunking, Violation{Rule: "W6", Path: path,
			Detail: fmt.Sprintf("blob declares chunking %d / chunk_size %d; the canonical pair "+
				"is chunking %d (FastCDC) / chunk_size %d (1 MiB)",
				blob.Chunking, blob.ChunkSize, types.ChunkingFastCDC, types.DefaultChunkSize)})
		return
	}

	// Second tier: only a party holding the bytes AND a canonical chunker
	// can check the split.
	if b.Chunker == nil {
		return
	}
	raw, held := b.Blobs.Bytes(e.Content)
	if !held {
		return
	}
	r.BytesChecked = true
	want := b.Chunker.Chunks(raw, blob.ChunkSize)
	if len(want) != len(blob.Chunks) {
		r.Chunking = append(r.Chunking, Violation{Rule: "W6", Path: path,
			Detail: fmt.Sprintf("blob declares the canonical pair over %d chunks; §3.6.3 yields "+
				"%d from these bytes", len(blob.Chunks), len(want))})
		return
	}
	for i := range want {
		if want[i] != blob.Chunks[i] {
			r.Chunking = append(r.Chunking, Violation{Rule: "W6", Path: path,
				Detail: fmt.Sprintf("blob declares the canonical pair over a different split: "+
					"chunk %d is %s, §3.6.3 yields %s", i, blob.Chunks[i], want[i])})
			return
		}
	}
}

// Name computes §2.2's bundle name, refusing a bundle that is not
// well-formed under W1–W6 — the naming posture.
//
// The two cases, and what is removed before the trie is built:
//
//   - **one file or one link** → that entry's hash;
//   - **rooted at a directory** → the `EXTENSION-TREE` §3.7.1 root over its
//     bindings with **every `system/deletion-marker` binding** and **every
//     `directory` entry that has a binding below it** removed. An empty
//     bundle's name is §3's empty-root node.
//
// **No other projection.** An entry carries only behaviour, so nothing
// inside one is ignored — which is why two bundles differing only in one
// file's `executable` flag have two names (`T2`).
//
// Why the two removals, both earned on a merge rather than on taste:
//
//   - A version's trie carries a deletion marker at every path deleted
//     since any ancestor, carried forward; the live tree never holds one. So
//     two versions with identical files and different deletion histories
//     have different version roots. **The version root is the history's
//     identity; the bundle name is the files'** (`T7`).
//   - One side of a merge deletes the last file in `d/` and its producer
//     binds `d → directory`; the other adds `d/g`. No path changed on both
//     sides, so the merge is clean — and git merges it cleanly too. With the
//     entry removed from the name, both peers reach one name with nothing to
//     resolve (`T3a`, `T11d`).
func Name(b Bundle) (hash.Hash, error) {
	if rep := Check(b); !rep.OK() {
		return hash.Hash{}, rep.Err()
	}
	return nameUnchecked(b)
}

// NameOfChecked computes the name for a bundle whose [Report] the caller has
// already taken and accepted. It exists so a caller that must report rather
// than refuse — §2.1's raising and materializing posture, where a W6 failure
// is reported and the work proceeds — can still reach a name without
// Check running twice.
//
// ⛔ It still refuses W1–W5: those are structural, every posture refuses on
// them, and a name over a set that fails one is not a name.
func NameOfChecked(b Bundle, rep Report) (hash.Hash, error) {
	if !rep.OKToMaterialize() {
		return hash.Hash{}, rep.Err()
	}
	return nameUnchecked(b)
}

func nameUnchecked(b Bundle) (hash.Hash, error) {
	// §2.2's derive-to-meet disposition. We are floor-home, so this holds
	// today; see ErrNoFloorSupport for why it refuses instead of degrading.
	if entity.DefaultHashAlgorithm() != FloorAlgorithm {
		return hash.Hash{}, ErrNoFloorSupport
	}

	if b.Kind == EntryBundle {
		if len(b.Bindings) != 1 {
			return hash.Hash{}, fmt.Errorf(
				"filebundle: a bundle named by one entry has %d bindings", len(b.Bindings))
		}
		return b.Bindings[0].Entity.ContentHash, nil
	}

	bindings := NameBindings(b.Bindings)
	trieBindings := make([]tree.Binding, 0, len(bindings))
	for _, bd := range bindings {
		trieBindings = append(trieBindings, tree.Binding{
			Path: bd.Path,
			Hash: bd.Entity.ContentHash,
		})
	}

	// A throwaway store: the name is a function of the bindings, and the
	// nodes the build writes on the way are not the caller's business. A
	// party that must HOLD the bundle (§2.3) commits the same bindings as a
	// version, which is a different act with a different durability.
	//
	// The floor is passed explicitly rather than left to the home format:
	// the name is §2.2's derive-to-meet value, not this peer's. On a
	// floor-home process the two agree, so this is a no-op today and a
	// correctness condition the day it is not.
	return tree.BuildTrieFormat(store.NewMemoryContentStore(), trieBindings, FloorAlgorithm)
}

// NameBindings is §2.2's projection, exported because it is the answer to
// *"what is the bundle as a whole"* and §2.2 makes that one question:
// **a bundle as a whole IS the bindings its name is computed over.**
//
// Raising a bundle into another system, serializing it, handing it on and
// materializing it all work on these — never on a version's trie as it
// stands. ⛔ Otherwise a version holding `d → directory` and `d/g` would
// raise two entries named `d`, which git and NAR both reject, and a raiser
// that dropped one would reach a different id from one that did not.
//
// The returned slice is sorted by path, so two callers see one order. The
// trie is permutation-invariant, so the order cannot move the name — it is
// for the readers, diffs and serializations that are not the trie.
func NameBindings(in []Binding) []Binding {
	kept := make([]Binding, 0, len(in))
	dirs := make([]string, 0, 8)
	for _, bd := range in {
		if bd.Entity.Type == types.TypeDeletionMarker {
			continue
		}
		if bd.Entity.Type == TypeDirectory {
			dirs = append(dirs, bd.Path)
		}
		kept = append(kept, bd)
	}

	// A `directory` entry with any binding below it is redundant.
	redundant := make(map[string]bool, len(dirs))
	for _, d := range dirs {
		for _, bd := range kept {
			if bd.Path != d && strings.HasPrefix(bd.Path, d+"/") {
				redundant[d] = true
				break
			}
		}
	}

	out := make([]Binding, 0, len(kept))
	for _, bd := range kept {
		if bd.Entity.Type == TypeDirectory && redundant[bd.Path] {
			continue
		}
		out = append(out, bd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// FileEntity builds a §2 `file` entry. `executable` is encoded only when
// true — one encoding per state, which is why this takes a bool rather than
// letting a caller write the field.
func FileEntity(content hash.Hash, executable bool) (entity.Entity, error) {
	type fileData struct {
		Content    hash.Hash `cbor:"content"`
		Executable bool      `cbor:"executable,omitempty"`
	}
	raw, err := ecf.Encode(fileData{Content: content, Executable: executable})
	if err != nil {
		return entity.Entity{}, err
	}
	return entity.NewEntity(TypeFile, cbor.RawMessage(raw))
}

// LinkEntity builds a §2 `link` entry. The target is stored as bytes,
// exactly as the source holds it, and is never resolved or followed by any
// party that produces, binds or materializes it.
func LinkEntity(target []byte) (entity.Entity, error) {
	type linkData struct {
		Target []byte `cbor:"target"`
	}
	raw, err := ecf.Encode(linkData{Target: target})
	if err != nil {
		return entity.Entity{}, err
	}
	return entity.NewEntity(TypeLink, cbor.RawMessage(raw))
}

// DirectoryEntity builds a §2 `directory` entry, whose data is the empty
// map. A producer binds one ONLY at the path of an empty directory, and
// never at the bundle's root; every other directory is inferred from the
// paths below it.
func DirectoryEntity() (entity.Entity, error) {
	raw, err := ecf.Encode(struct{}{})
	if err != nil {
		return entity.Entity{}, err
	}
	return entity.NewEntity(TypeDirectory, cbor.RawMessage(raw))
}

// HeldTreePrefix is where §2.3 binds a directory-rooted bundle's entries:
// `app/file-bundle/held/tree/{name_hex}/`, committed as a version with no
// parent. The `{name_hex}` segment is the FLOOR name (derive-to-meet), so a
// fetcher holding only the name finds the prefix; everything held there is
// the holder's home format.
func HeldTreePrefix(name hash.Hash) string {
	return fmt.Sprintf("app/file-bundle/held/tree/%x/", name.Bytes())
}

// HeldEntryPath is where §2.3 binds a bundle whose root is a file or a
// link: `app/file-bundle/held/entry/{name_hex}`.
func HeldEntryPath(name hash.Hash) string {
	return fmt.Sprintf("app/file-bundle/held/entry/%x", name.Bytes())
}

// EmptyName is the name of an empty bundle — `EXTENSION-TREE` §3's
// empty-root node (§2.2, `T14`).
//
// **This is the one name a non-floor home CAN compute**, and since
// `CG-08j-1` it does. The empty root binds nothing, so there are no leaf
// hashes to be in the wrong format — the whole value is the empty node
// authored at the floor, which `BuildTrieFormat` now does from any home.
// The refusal that used to stand here was a consequence of the trie API,
// not of §2.2.
func EmptyName() (hash.Hash, error) {
	return tree.BuildTrieFormat(store.NewMemoryContentStore(), nil, FloorAlgorithm)
}

// SameTarget reports whether two links point at the same bytes. Exists so
// callers compare targets as BYTES and are not tempted to compare them as
// strings, which would fold a non-UTF-8 target (`T4`).
func SameTarget(a, b []byte) bool { return bytes.Equal(a, b) }
