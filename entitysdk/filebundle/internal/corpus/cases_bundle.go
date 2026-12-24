package corpus

import (
	"fmt"

	"github.com/fxamacker/cbor/v2"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk/filebundle"
)

// EntrySpec declares one binding of a bundle case, in terms a second
// implementation can build from without reading this code.
//
// `Content` is a LABEL, not a hash: a case says *"a file whose bytes are
// case OC-2's"*, and each implementation computes that blob itself. Naming a
// hash here would hand the other stack the answer, which is the one thing
// this corpus must not do.
type EntrySpec struct {
	Path string `json:"path"`
	// Kind is "file", "link", "directory" or "deletion-marker".
	Kind string `json:"kind"`
	// Content, for a file, is the id of the [BlobCase] whose bytes it holds.
	Content string `json:"content,omitempty"`
	// Executable is written only when true, mirroring §2's encoding rule.
	Executable bool `json:"executable,omitempty"`
	// Target, for a link, is the target bytes as a hex string — hex and not
	// a JSON string because `T4` requires a non-UTF-8 target to survive,
	// and JSON cannot carry one.
	TargetHex string `json:"target_hex,omitempty"`
}

// BundleCase is one named bundle.
type BundleCase struct {
	ID string `json:"id"`
	// Kind is "tree" (rooted at a directory) or "entry" (IS one file or
	// one link). The two are different bundles with different names and
	// §2.3 holds them at different prefixes; `O17` says a name alone does
	// not say which, so a case must.
	Kind    string      `json:"kind"`
	Entries []EntrySpec `json:"entries"`
	Why     string      `json:"why"`
}

// Relation is a [PinRelational] claim: two bundle cases' names are equal, or
// they are not.
//
// ⭐ **These are the pins that do not wait for v3.9.** The cutover moves
// every blob hash, so it moves both sides of an equality the same way — a
// relation computed today is the relation after the cutover. And the
// convention's naming RULES are all relations: that a redundant `directory`
// does not change a name, that deletion history does not, that an executable
// flag does. The absolute values are the part that waits; the rules are not.
type Relation struct {
	ID    string `json:"id"`
	Left  string `json:"left"`
	Right string `json:"right"`
	// Equal is what the convention requires: true for *one name*, false for
	// *two names*.
	Equal bool   `json:"equal"`
	Row   string `json:"row"`
	Why   string `json:"why"`
}

// RefusalCase is an ill-formed set, where §2.1 makes the refusal itself the
// fixture value: *"an error naming each failing path and rule."*
type RefusalCase struct {
	ID      string      `json:"id"`
	Kind    string      `json:"kind"`
	Entries []EntrySpec `json:"entries"`
	// Expect is the (path, rule) pairs the refusal must name. This is the
	// fixture VALUE and it is agreeable today — so unlike a hash, it is
	// stated, and two stacks compare what they produced against it AND
	// against each other.
	Expect []Violation `json:"expect"`
	// Posture says which parties refuse. W1–W5 refuse at every posture;
	// W6 refuses at naming and holding, and is reported at raising and
	// materializing (arch's `A-08d-1`).
	Posture string `json:"posture"`
	Row     string `json:"row"`
}

// Violation is one (path, rule) pair of a refusal.
type Violation struct {
	Path string `json:"path"`
	Rule string `json:"rule"`
}

// Fixed entry labels used across cases.
const (
	blobA = "OC-2"
	blobB = "OC-3"
)

// The two spellings of one name, for `T5`. Declared as constants so the
// bytes are unambiguous in the manifest a second stack reads.
const (
	NameComposed   = "café"  // é as U+00E9
	NameDecomposed = "café" // e + COMBINING ACUTE ACCENT
)

// BundleCases is the named bundles the relations below refer to.
func BundleCases() []BundleCase {
	return []BundleCase{
		{
			ID: "B-plain", Kind: "tree",
			Entries: []EntrySpec{{Path: "run", Kind: "file", Content: blobA}},
			Why:     "one non-executable file",
		},
		{
			ID: "B-exec", Kind: "tree",
			Entries: []EntrySpec{{Path: "run", Kind: "file", Content: blobA, Executable: true}},
			Why:     "T2: the same file, executable. Two names, or a program arrives unrunnable",
		},
		{
			ID: "B-one-file-in-a-dir", Kind: "tree",
			Entries: []EntrySpec{{Path: "f", Kind: "file", Content: blobA}},
			Why:     "T14: a directory holding one file — held under `held/tree/`",
		},
		{
			ID: "B-the-file-itself", Kind: "entry",
			Entries: []EntrySpec{{Kind: "file", Content: blobA}},
			Why:     "T14: a bundle that IS that file — held at `held/entry/`. A different bundle",
		},
		{
			ID: "B-redundant-dir", Kind: "tree",
			Entries: []EntrySpec{
				{Path: "d", Kind: "directory"},
				{Path: "d/g", Kind: "file", Content: blobA},
			},
			Why: "T3a/T11d: one side deleted the last file in `d/` and bound `d → directory`; " +
				"the other added `d/g`. The merge is clean and git merges it cleanly too",
		},
		{
			ID: "B-no-redundant-dir", Kind: "tree",
			Entries: []EntrySpec{{Path: "d/g", Kind: "file", Content: blobA}},
			Why:     "T3a: the same files, written without the redundant entry",
		},
		{
			ID: "B-empty-dir", Kind: "tree",
			Entries: []EntrySpec{
				{Path: "d/g", Kind: "file", Content: blobA},
				{Path: "e", Kind: "directory"},
			},
			Why: "the anti-vacuity control for T3a: a `directory` at an EMPTY path is NOT " +
				"redundant and MUST stay in the name, or an empty directory cannot be expressed",
		},
		{
			ID: "B-no-history", Kind: "tree",
			Entries: []EntrySpec{{Path: "a", Kind: "file", Content: blobA}},
			Why:     "T7: committed from a live tree, which never holds a marker",
		},
		{
			ID: "B-with-history", Kind: "tree",
			Entries: []EntrySpec{
				{Path: "a", Kind: "file", Content: blobA},
				{Path: "gone", Kind: "deletion-marker"},
				{Path: "also/gone", Kind: "deletion-marker"},
			},
			Why: "T7: the same files, written by a producer that emitted markers. One bundle " +
				"name and two version roots — the version root is the history's identity",
		},
		{
			ID: "B-composed", Kind: "tree",
			Entries: []EntrySpec{{Path: NameComposed, Kind: "file", Content: blobA}},
			Why:     "T5: é as one code point",
		},
		{
			ID: "B-decomposed", Kind: "tree",
			Entries: []EntrySpec{{Path: NameDecomposed, Kind: "file", Content: blobA}},
			Why: "T5: é as e + combining accent. ⭐ Load-bearing for a THIRD implementation: " +
				"go and rust read trie keys as identity, py read NFC, so any non-NFC key gave " +
				"py a different root",
		},
		{
			ID: "B-both-spellings", Kind: "tree",
			Entries: []EntrySpec{
				{Path: NameComposed, Kind: "file", Content: blobA},
				{Path: NameDecomposed, Kind: "file", Content: blobA},
			},
			Why: "T5: both spellings in one bundle are TWO entries. A producer that normalized " +
				"would collapse them into one, which is a different bundle",
		},
		{
			ID: "B-T1", Kind: "tree",
			Entries: []EntrySpec{
				{Path: "src/main.go", Kind: "file", Content: blobA},
				{Path: "bin/run", Kind: "file", Content: blobB, Executable: true},
				// `T4`: a target that is not valid UTF-8, so a stack holding
				// targets as strings is caught here rather than in production.
				{Path: "link", Kind: "link", TargetHex: "2e2e2fff802f78"},
				{Path: "empty", Kind: "directory"},
				{Path: NameDecomposed, Kind: "file", Content: blobA},
			},
			Why: "⭐ T1, the headline row: an executable file, a link, an empty directory and a " +
				"name with a decomposed character. Two implementations given this fixture — as " +
				"entries, and as a file system each reads directly — compute ONE name",
		},
		{
			ID: "B-empty", Kind: "tree", Entries: nil,
			Why: "T14: an empty bundle's name is EXTENSION-TREE §3's empty-root node",
		},
	}
}

// Relations is every claim this corpus makes that does not wait for v3.9.
func Relations() []Relation {
	return []Relation{
		{
			ID: "R-exec", Left: "B-plain", Right: "B-exec", Equal: false, Row: "T2",
			Why: "two bundles differing only in one file's executable flag have TWO names. " +
				"§2.2: no other projection — an entry carries only behaviour, so nothing " +
				"inside one is ignored",
		},
		{
			ID: "R-naming-cases", Left: "B-one-file-in-a-dir", Right: "B-the-file-itself",
			Equal: false, Row: "T14",
			Why: "a directory holding one file and that file as a bundle are different bundles. " +
				"If these collide, `held/tree/` and `held/entry/` collide and a fetcher " +
				"cannot tell them apart",
		},
		{
			ID: "R-redundant-dir", Left: "B-redundant-dir", Right: "B-no-redundant-dir",
			Equal: true, Row: "T3a / T11d",
			Why: "a redundant `directory` is removed before the name, so two peers that merged " +
				"cleanly reach ONE name with nothing to resolve",
		},
		{
			ID: "R-empty-dir-is-not-redundant", Left: "B-empty-dir", Right: "B-no-redundant-dir",
			Equal: false, Row: "T3a (anti-vacuity)",
			Why: "the control for R-redundant-dir: if these are equal too, the removal is " +
				"\"ignore every directory entry\" and an empty directory stops existing",
		},
		{
			ID: "R-deletion-history", Left: "B-no-history", Right: "B-with-history",
			Equal: true, Row: "T7",
			Why: "deletion markers are not bindings of the bundle. The version root is the " +
				"history's identity; the bundle name is the files'",
		},
		{
			ID: "R-normalization", Left: "B-composed", Right: "B-decomposed",
			Equal: false, Row: "T5",
			Why: "the composed and decomposed spellings of one name are two names. Equal here " +
				"means something normalized, which §2 forbids a producer from doing",
		},
	}
}

// RefusalCases is the ill-formed set. Agreeable today: no hash is involved.
func RefusalCases() []RefusalCase {
	return []RefusalCase{
		{
			ID: "X-exec-false", Kind: "tree", Posture: "every", Row: "T3",
			Entries: []EntrySpec{{Path: "f", Kind: "file-raw-exec-false", Content: blobA}},
			Expect:  []Violation{{Path: "f", Rule: "W2"}},
		},
		{
			ID: "X-exec-null", Kind: "tree", Posture: "every", Row: "T3",
			Entries: []EntrySpec{{Path: "f", Kind: "file-raw-exec-null", Content: blobA}},
			Expect:  []Violation{{Path: "f", Rule: "W2"}},
		},
		{
			ID: "X-extra-key", Kind: "tree", Posture: "every", Row: "T3",
			Entries: []EntrySpec{{Path: "f", Kind: "file-raw-extra-key", Content: blobA}},
			Expect:  []Violation{{Path: "f", Rule: "W2"}},
		},
		{
			ID: "X-below-a-file", Kind: "tree", Posture: "every", Row: "T3",
			Entries: []EntrySpec{
				{Path: "leaf", Kind: "file", Content: blobA},
				{Path: "leaf/below", Kind: "file", Content: blobB},
			},
			Expect: []Violation{{Path: "leaf/below", Rule: "W3"}},
		},
		{
			ID: "X-dir-at-root", Kind: "tree", Posture: "every", Row: "T3",
			Entries: []EntrySpec{{Path: "", Kind: "directory"}},
			Expect:  []Violation{{Path: "", Rule: "W4"}},
		},
		{
			ID: "X-control-char", Kind: "tree", Posture: "every", Row: "T3 / W5",
			Entries: []EntrySpec{{Path: "d/\x01f", Kind: "file", Content: blobA}},
			Expect:  []Violation{{Path: "d/\x01f", Rule: "W5"}},
		},
		{
			ID: "X-w6-wrong-pair", Kind: "tree", Posture: "naming-and-holding", Row: "T20",
			Entries: []EntrySpec{{Path: "f", Kind: "file-noncanonical-blob", Content: blobA}},
			Expect:  []Violation{{Path: "f", Rule: "W6"}},
		},
	}
}

// --- building this stack's side ---------------------------------------

// Builder turns specs into entities. It holds the blob hashes this stack
// computed for the [BlobCase]s, because a `file` entry needs one.
type Builder struct {
	// Blob maps a BlobCase id to the blob hash THIS stack computed. Empty
	// until the v3.9 shape lands; see [Builder.HaveBlobs].
	Blob map[string]hash.Hash
}

// HaveBlobs reports whether this builder can construct `file` entries — i.e.
// whether blob hashes are available at all.
//
// ⛔ A false here is why most of this corpus is PENDING rather than failing.
// A case that cannot be computed is reported as `pending`, never as a
// mismatch and never as agreed.
func (b Builder) HaveBlobs() bool { return len(b.Blob) > 0 }

// Entity builds one spec's entity.
func (b Builder) Entity(s EntrySpec) (entity.Entity, error) {
	content, ok := b.Blob[s.Content]
	needsBlob := s.Kind == "file" || s.Kind == "file-raw-exec-false" ||
		s.Kind == "file-raw-exec-null" || s.Kind == "file-raw-extra-key" ||
		s.Kind == "file-noncanonical-blob"
	if needsBlob && !ok {
		return entity.Entity{}, fmt.Errorf("no blob hash for %q", s.Content)
	}

	switch s.Kind {
	case "file", "file-noncanonical-blob":
		return filebundle.FileEntity(content, s.Executable)
	case "link":
		target, err := decodeHex(s.TargetHex)
		if err != nil {
			return entity.Entity{}, err
		}
		return filebundle.LinkEntity(target)
	case "directory":
		return filebundle.DirectoryEntity()
	case "deletion-marker":
		return entity.NewEntity(types.TypeDeletionMarker, cbor.RawMessage{0xa0})

	// The three ill-formed file encodings. They are built HERE and not by
	// FileEntity, because FileEntity deliberately cannot emit them — §2
	// writes `executable` only when true, so our own producer cannot
	// express what W2 refuses. A refusal fixture needs a way to author the
	// bytes anyway, and this is it: explicit, named, and confined to the
	// corpus.
	case "file-raw-exec-false":
		return rawFile(map[string]any{"content": content, "executable": false})
	case "file-raw-exec-null":
		return rawFile(map[string]any{"content": content, "executable": nil})
	case "file-raw-extra-key":
		return rawFile(map[string]any{"content": content, "owner": "root"})

	default:
		return entity.Entity{}, fmt.Errorf("unknown entry kind %q", s.Kind)
	}
}

func rawFile(fields map[string]any) (entity.Entity, error) {
	raw, err := ecf.Encode(fields)
	if err != nil {
		return entity.Entity{}, err
	}
	return entity.NewEntity(filebundle.TypeFile, cbor.RawMessage(raw))
}

// Bundle builds one case's [filebundle.Bundle].
func (b Builder) Bundle(c BundleCase) (filebundle.Bundle, error) {
	bindings := make([]filebundle.Binding, 0, len(c.Entries))
	for _, s := range c.Entries {
		ent, err := b.Entity(s)
		if err != nil {
			return filebundle.Bundle{}, fmt.Errorf("case %s, path %q: %w", c.ID, s.Path, err)
		}
		bindings = append(bindings, filebundle.Binding{Path: s.Path, Entity: ent})
	}
	switch c.Kind {
	case "tree":
		return filebundle.NewTree(bindings), nil
	case "entry":
		if len(bindings) != 1 {
			return filebundle.Bundle{}, fmt.Errorf("case %s: an `entry` bundle needs exactly "+
				"one entry, has %d", c.ID, len(bindings))
		}
		return filebundle.NewEntry(bindings[0].Entity), nil
	default:
		return filebundle.Bundle{}, fmt.Errorf("case %s: unknown bundle kind %q", c.ID, c.Kind)
	}
}

func decodeHex(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, fmt.Errorf("odd-length hex %q", s)
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		var hi, lo byte
		var err error
		if hi, err = hexNibble(s[2*i]); err != nil {
			return nil, err
		}
		if lo, err = hexNibble(s[2*i+1]); err != nil {
			return nil, err
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexNibble(c byte) (byte, error) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', nil
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, nil
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, nil
	}
	return 0, fmt.Errorf("not a hex digit: %q", string(c))
}
