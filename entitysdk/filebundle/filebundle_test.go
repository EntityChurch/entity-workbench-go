package filebundle_test

import (
	"fmt"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk/filebundle"
)

// filebundle_test.go — `APP-CONVENTION-FILE-BUNDLE` §9's rows, as far as one
// process of one implementation can drive them.
//
// ⛔ **What these tests CANNOT settle, stated here because the convention
// says so and a reader should not have to infer it.** §9: *"Not ratifiable
// on prose. T1, T2, T9, T18, T19 and T20 are claims about what a name
// resolves to; only runs between implementations settle them. The honest
// state: authored; not yet exercised."*
//
// So what is below is **one oracle measuring itself** for every row about a
// name's VALUE. It is still worth having, and it is worth being precise
// about which half each row gets:
//
//   - **Settled here:** that a rule REFUSES what it says it refuses (W1–W6,
//     T3, T20's refusal postures), and that two bundles this convention says
//     differ DO get different names, or agree where it says they agree
//     (T2, T3a, T5, T7, T14). Those are statements about our implementation
//     of the projection, and a second implementation disagreeing with us
//     would be a finding about one of us, not about the rule.
//   - **NOT settled here:** that the name we compute is the name another
//     stack computes. That is T1/T9/T18/T19, it needs the fixture corpus,
//     and no assertion in this file should be read as evidence for it.
//
// Tier: unit (a pure function; no peer, no store, no network).

func mustFile(t *testing.T, content hash.Hash, exec bool) entity.Entity {
	t.Helper()
	e, err := filebundle.FileEntity(content, exec)
	if err != nil {
		t.Fatalf("FileEntity: %v", err)
	}
	return e
}

func mustLink(t *testing.T, target []byte) entity.Entity {
	t.Helper()
	e, err := filebundle.LinkEntity(target)
	if err != nil {
		t.Fatalf("LinkEntity: %v", err)
	}
	return e
}

func mustDir(t *testing.T) entity.Entity {
	t.Helper()
	e, err := filebundle.DirectoryEntity()
	if err != nil {
		t.Fatalf("DirectoryEntity: %v", err)
	}
	return e
}

// blobHash fabricates a distinct content hash per label. The bundle name is
// a function of the entries, and a `file` entry carries its blob's hash —
// so for every row here except W6's, the blob's own bytes are irrelevant and
// inventing a hash is honest rather than lazy.
func blobHash(t *testing.T, label string) hash.Hash {
	t.Helper()
	ent, err := entity.NewEntity("test/bytes", cbor.RawMessage(mustCBOR(t, label)))
	if err != nil {
		t.Fatalf("NewEntity: %v", err)
	}
	return ent.ContentHash
}

func mustCBOR(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := ecf.Encode(v)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	return raw
}

func mustName(t *testing.T, b filebundle.Bundle) hash.Hash {
	t.Helper()
	n, err := filebundle.Name(b)
	if err != nil {
		t.Fatalf("Name: %v", err)
	}
	return n
}

// TestW2_OneEncodingPerState is `T3`'s first clause and the reason
// [filebundle.ParseEntry] decodes to a map.
//
// ⛔ **A struct decode would have passed every arm of this test while
// enforcing nothing.** `executable: false` and an extra key are both
// silently dropped by a struct decode, and an explicit `null` is
// indistinguishable from an absent field. W2 is *"exactly its type's
// fields: no other key, no null, no `executable: false`"* — three rules a
// struct cannot see.
func TestW2_OneEncodingPerState(t *testing.T) {
	content := blobHash(t, "a")

	for _, tc := range []struct {
		name   string
		data   any
		expect string
	}{
		{
			name:   "executable: false is refused — written only when true",
			data:   map[string]any{"content": content, "executable": false},
			expect: "one encoding per state",
		},
		{
			name:   "executable: null is refused, NOT read as absent",
			data:   map[string]any{"content": content, "executable": nil},
			expect: "null means nothing for this type",
		},
		{
			name:   "an extra key is refused",
			data:   map[string]any{"content": content, "modified_at": 1700000000},
			expect: `unexpected field "modified_at"`,
		},
		{
			name:   "a file with no content is refused",
			data:   map[string]any{},
			expect: "no `content`",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ent, err := entity.NewEntity(filebundle.TypeFile, cbor.RawMessage(mustCBOR(t, tc.data)))
			if err != nil {
				t.Fatalf("NewEntity: %v", err)
			}
			_, vs := filebundle.ParseEntry(ent)
			if len(vs) == 0 {
				t.Fatalf("accepted an entry W2 refuses; data = %v", tc.data)
			}
			var found bool
			for _, v := range vs {
				if v.Rule != "W2" {
					t.Errorf("violation cited %s, want W2: %s", v.Rule, v.Detail)
				}
				if contains(v.Detail, tc.expect) {
					found = true
				}
			}
			if !found {
				t.Errorf("refusal does not say why — want a detail containing %q, got %v",
					tc.expect, vs)
			}
		})
	}

	// The control: the two LEGAL encodings are accepted, or the arms above
	// prove nothing about W2 and only that this parser refuses files.
	for _, exec := range []bool{false, true} {
		e, vs := filebundle.ParseEntry(mustFile(t, content, exec))
		if len(vs) > 0 {
			t.Fatalf("a well-formed file (executable=%v) was refused: %v", exec, vs)
		}
		if e.Executable != exec {
			t.Errorf("round-trip lost the flag: got %v, want %v", e.Executable, exec)
		}
	}
}

// TestW2_AStructDecodeCannotSeeAnyOfThis is the falsifier for
// [filebundle.ParseEntry]'s shape, and it exists so nobody "simplifies" the
// map decode into the struct that any Go author would reach for first.
//
// The claim in ParseEntry's doc comment is that a struct decode would pass
// every arm of the test above while enforcing nothing. **Asserting that in a
// comment is not evidence, so here it is measured.** All three W2 violations
// survive a struct decode silently:
//
//   - `executable: false` decodes to the same `false` an ABSENT field gives;
//   - `executable: null` decodes to the same `false` again;
//   - an extra key is dropped without a word.
func TestW2_AStructDecodeCannotSeeAnyOfThis(t *testing.T) {
	type asStruct struct {
		Content    hash.Hash `cbor:"content"`
		Executable bool      `cbor:"executable"`
	}
	content := blobHash(t, "a")

	absent := mustCBOR(t, map[string]any{"content": content})
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"executable: false", mustCBOR(t, map[string]any{"content": content, "executable": false})},
		{"executable: null", mustCBOR(t, map[string]any{"content": content, "executable": nil})},
		{"an extra key", mustCBOR(t, map[string]any{"content": content, "owner": "root"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got, base asStruct
			if err := cbor.Unmarshal(tc.data, &got); err != nil {
				t.Fatalf("a struct decode REFUSED %s (%v) — then the premise of ParseEntry's "+
					"map decode is weaker than its comment claims and the comment must change",
					tc.name, err)
			}
			if err := cbor.Unmarshal(absent, &base); err != nil {
				t.Fatalf("decode the control: %v", err)
			}
			if got != base {
				t.Fatalf("a struct decode DISTINGUISHED %s from an absent field (%+v vs %+v) — "+
					"then it could enforce part of W2 and ParseEntry's comment overstates",
					tc.name, got, base)
			}
			// And the map decode, on the same bytes, refuses.
			ent, err := entity.NewEntity(filebundle.TypeFile, cbor.RawMessage(tc.data))
			if err != nil {
				t.Fatalf("NewEntity: %v", err)
			}
			if _, vs := filebundle.ParseEntry(ent); len(vs) == 0 {
				t.Errorf("ParseEntry accepted %s", tc.name)
			}
		})
	}
}

// TestW2_ExecutableFalseIsNotEncodedAtAll is the producer half of the rule
// above: our own encoder must not write the field it refuses to read.
func TestW2_ExecutableFalseIsNotEncodedAtAll(t *testing.T) {
	ent := mustFile(t, blobHash(t, "a"), false)
	fields := map[string]cbor.RawMessage{}
	if err := cbor.Unmarshal(ent.Data, &fields); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if _, present := fields["executable"]; present {
		t.Errorf("FileEntity(…, false) encoded an `executable` field; §2 writes it only when "+
			"true, and W2 refuses `executable: false` — so our own producer would emit a "+
			"bundle our own checker refuses. fields = %v", keys(fields))
	}
	if len(fields) != 1 {
		t.Errorf("a non-executable file entry carries %d fields, want exactly `content`: %v",
			len(fields), keys(fields))
	}
}

// TestW3W4W5_TheStructuralRefusals covers `T3`'s remaining clauses.
func TestW3W4W5_TheStructuralRefusals(t *testing.T) {
	f := mustFile(t, blobHash(t, "a"), false)

	t.Run("W3: nothing below a file", func(t *testing.T) {
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "d/f", Entity: f},
			{Path: "d/f/below", Entity: f},
		}))
		requireRule(t, rep, "W3", "d/f/below")
	})

	t.Run("W3: nothing below a link, however deep", func(t *testing.T) {
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "l", Entity: mustLink(t, []byte("elsewhere"))},
			{Path: "l/a/b/c", Entity: f},
		}))
		requireRule(t, rep, "W3", "l/a/b/c")
	})

	t.Run("W4: no directory at the root", func(t *testing.T) {
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "", Entity: mustDir(t)},
		}))
		if rep.OKToMaterialize() {
			t.Fatalf("a `directory` at the bundle root was accepted")
		}
	})

	t.Run("W5: a control character in a path", func(t *testing.T) {
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "d/\x01f", Entity: f},
		}))
		requireRule(t, rep, "W5", "d/\x01f")
	})

	t.Run("W5: an empty segment", func(t *testing.T) {
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "d//f", Entity: f},
		}))
		requireRule(t, rep, "W5", "d//f")
	})

	t.Run("W1: an alien entity type", func(t *testing.T) {
		alien, err := entity.NewEntity("app/something/else", cbor.RawMessage{0xa0})
		if err != nil {
			t.Fatalf("NewEntity: %v", err)
		}
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "f", Entity: alien},
		}))
		requireRule(t, rep, "W1", "f")
	})

	// The control: a bundle using all three entry types, with a nested
	// path and an empty directory, is accepted.
	t.Run("the control: a well-formed bundle is accepted", func(t *testing.T) {
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "src/main.go", Entity: f},
			{Path: "bin/run", Entity: mustFile(t, blobHash(t, "b"), true)},
			{Path: "link", Entity: mustLink(t, []byte("src/main.go"))},
			{Path: "empty", Entity: mustDir(t)},
		}))
		if !rep.OK() {
			t.Fatalf("a well-formed bundle was refused: %v", rep.Err())
		}
	})
}

// TestT2_TheExecutableFlagChangesTheName is `T2`, in the two shapes one
// process can drive: as bundles, and as single-file bundles.
//
// ⚠ §9 marks T2 as needing two implementations. What is settled here is the
// weaker, still necessary half: the flag is INSIDE the name's preimage, so
// our own projection does not ignore it. §2.2: *"No other projection. An
// entry carries only behaviour, so nothing inside one is ignored."*
func TestT2_TheExecutableFlagChangesTheName(t *testing.T) {
	content := blobHash(t, "same bytes")

	plain := mustFile(t, content, false)
	exec := mustFile(t, content, true)

	t.Run("as bundles", func(t *testing.T) {
		a := mustName(t, filebundle.NewTree([]filebundle.Binding{{Path: "run", Entity: plain}}))
		b := mustName(t, filebundle.NewTree([]filebundle.Binding{{Path: "run", Entity: exec}}))
		if a == b {
			t.Errorf("two bundles differing only in one file's executable flag have one name %s "+
				"— then the flag is not in the name and a program arrives unrunnable", a)
		}
	})

	t.Run("as single-entry bundles", func(t *testing.T) {
		a := mustName(t, filebundle.NewEntry(plain))
		b := mustName(t, filebundle.NewEntry(exec))
		if a == b {
			t.Errorf("two one-file bundles differing only in the flag have one name %s", a)
		}
	})

	t.Run("and the same bytes with the same flag have one name", func(t *testing.T) {
		// `T19`'s local half: the entry carries no time and no writer, so
		// two writers of the same bytes bind one entry.
		again := mustFile(t, content, true)
		if mustName(t, filebundle.NewEntry(exec)) != mustName(t, filebundle.NewEntry(again)) {
			t.Errorf("one file's bytes and flag gave two names — then an entry carries " +
				"something it should not, and dedup is broken")
		}
	})
}

// TestT3a_ARedundantDirectoryIsNotInTheName is `T3a` and `T11d`'s naming
// half — the merge case the removal exists for.
func TestT3a_ARedundantDirectoryIsNotInTheName(t *testing.T) {
	g := mustFile(t, blobHash(t, "g"), false)

	// One side deleted the last file in `d/` and its producer bound
	// `d → directory`; the other added `d/g`. The merge is clean.
	merged := filebundle.NewTree([]filebundle.Binding{
		{Path: "d", Entity: mustDir(t)},
		{Path: "d/g", Entity: g},
	})
	plain := filebundle.NewTree([]filebundle.Binding{
		{Path: "d/g", Entity: g},
	})

	if mustName(t, merged) != mustName(t, plain) {
		t.Errorf("a redundant `directory` changed the name — then two peers that merged cleanly "+
			"reach two names with nothing to resolve.\n  merged: %s\n  plain:  %s",
			mustName(t, merged), mustName(t, plain))
	}

	// Anti-vacuity: an `directory` entry at an EMPTY directory is NOT
	// redundant and MUST stay in the name, or the removal above is really
	// "ignore all directory entries" and an empty directory stops existing.
	withEmpty := filebundle.NewTree([]filebundle.Binding{
		{Path: "d/g", Entity: g},
		{Path: "e", Entity: mustDir(t)},
	})
	if mustName(t, withEmpty) == mustName(t, plain) {
		t.Errorf("a `directory` at an EMPTY path was dropped from the name too — then an empty " +
			"directory cannot be expressed and the removal is too broad")
	}

	// And the projection says so directly, which is what a raiser reads.
	kept := filebundle.NameBindings(merged.Bindings)
	if len(kept) != 1 || kept[0].Path != "d/g" {
		t.Errorf("NameBindings kept %d binding(s) %v; a raiser must see only `d/g`, or it emits "+
			"two entries named `d`, which git and NAR both reject", len(kept), paths(kept))
	}
}

// TestT7_DeletionMarkersAreNotTheFilesIdentity is `T7`'s naming half.
//
// **The version root is the history's identity; the bundle name is the
// files'.** Two versions with identical files and different deletion
// histories must reach one bundle name.
func TestT7_DeletionMarkersAreNotTheFilesIdentity(t *testing.T) {
	f := mustFile(t, blobHash(t, "kept"), false)

	marker, err := entity.NewEntity(types.TypeDeletionMarker, cbor.RawMessage{0xa0})
	if err != nil {
		t.Fatalf("NewEntity(deletion-marker): %v", err)
	}

	noHistory := filebundle.NewTree([]filebundle.Binding{
		{Path: "a", Entity: f},
	})
	withHistory := filebundle.NewTree([]filebundle.Binding{
		{Path: "a", Entity: f},
		{Path: "gone", Entity: marker},
		{Path: "also/gone", Entity: marker},
	})

	if mustName(t, noHistory) != mustName(t, withHistory) {
		t.Errorf("deletion history changed the bundle name.\n  no history:   %s\n  with history: %s",
			mustName(t, noHistory), mustName(t, withHistory))
	}

	// Anti-vacuity: the two binding SETS really do differ, so the equality
	// above is the projection's work and not two identical inputs.
	if len(withHistory.Bindings) == len(noHistory.Bindings) {
		t.Fatal("the two fixtures have the same number of bindings; this test measured nothing")
	}
}

// TestT14_TheTwoNamingCasesAreDifferentBundles is `T14`'s discrimination,
// and the reason [filebundle.Bundle] carries a kind instead of inferring one.
//
// ⛔ **A directory holding one file and a bundle that IS one file are
// different bundles with different names**, and §2.3 holds them at
// different prefixes. A single `Name(bindings)` function would have had to
// guess which, and open question `O17` says a name alone does not say.
func TestT14_TheTwoNamingCasesAreDifferentBundles(t *testing.T) {
	f := mustFile(t, blobHash(t, "only"), false)

	oneFileInADirectory := mustName(t, filebundle.NewTree([]filebundle.Binding{
		{Path: "f", Entity: f},
	}))
	theFileItself := mustName(t, filebundle.NewEntry(f))

	if oneFileInADirectory == theFileItself {
		t.Errorf("a directory holding one file and that file as a bundle have one name %s — "+
			"then `held/tree/` and `held/entry/` collide and a fetcher cannot tell them apart",
			theFileItself)
	}

	// §2.2's second case is literally the entry's hash.
	if theFileItself != f.ContentHash {
		t.Errorf("a one-file bundle's name is %s, want the entry's own hash %s",
			theFileItself, f.ContentHash)
	}

	// An empty bundle's name is EXTENSION-TREE §3's empty-root node.
	empty := mustName(t, filebundle.NewTree(nil))
	want, err := filebundle.EmptyName()
	if err != nil {
		t.Fatalf("EmptyName: %v", err)
	}
	if empty != want {
		t.Errorf("an empty bundle's name is %s, want the empty-root node %s", empty, want)
	}

	// ⛔ **And pinned absolutely, because the comparison above cannot see a
	// format mistake.** Both sides route through the same trie build, so a
	// build that authored the empty root in the wrong format would move both
	// and still agree — the shape that let a publisher and its own reader
	// cancel each other's bug for three months (2026-12-08). The literal is
	// the floor's empty root: leading `00` is the `ECFv1-SHA-256` format
	// byte, and a non-floor value fails here even when it is self-consistent.
	const emptyRootFloor = "006a22fe736e2fc785166138fc5694b508f1df0c0db87746e9e89a62253ac94997"
	if got := fmt.Sprintf("%x", want.Bytes()); got != emptyRootFloor {
		t.Errorf("the empty-root name is %s, want the ECFv1-SHA-256 floor's %s — §2.2 pins the name to the floor, so this value does not move with the home format",
			got, emptyRootFloor)
	}

	// A bundle that IS one directory entry is refused: §2.2's second case
	// is one file or one link.
	if rep := filebundle.Check(filebundle.NewEntry(mustDir(t))); rep.OKToMaterialize() {
		t.Error("a bundle that IS a `directory` entry was accepted")
	}
}

// TestT4_ALinksTargetIsBytes is `T4`: stored as bytes, never followed, and a
// non-UTF-8 target round-trips.
func TestT4_ALinksTargetIsBytes(t *testing.T) {
	// Not valid UTF-8: a lone continuation byte and a bare 0xFF. A target
	// held as a Go string and re-encoded would be replacement-charactered
	// into a different link.
	raw := []byte{0x2e, 0x2e, 0x2f, 0xff, 0x80, 0x2f, 0x78}

	ent := mustLink(t, raw)
	e, vs := filebundle.ParseEntry(ent)
	if len(vs) > 0 {
		t.Fatalf("a link with a non-UTF-8 target was refused: %v", vs)
	}
	if !filebundle.SameTarget(e.Target, raw) {
		t.Errorf("target did not round-trip: got %x, want %x", e.Target, raw)
	}

	// A link pointing outside the bundle stays a link and is still named —
	// arch's `A-08d-3`: links ARE carried and never followed. A host may
	// decline to WRITE one, and the name does not move when it does (`T22`).
	outside := filebundle.NewTree([]filebundle.Binding{
		{Path: "A", Entity: ent},
	})
	if rep := filebundle.Check(outside); !rep.OK() {
		t.Errorf("a bundle holding a link that leaves the root was refused: %v", rep.Err())
	}
}

// TestT5_ComposedAndDecomposedAreTwoEntries is `T5`'s naming half: a
// producer MUST NOT normalize or case-fold a name, so the two spellings of
// one name are two entries and two bundles.
//
// ⭐ This row is now load-bearing for a third implementation: trie keys are
// raw UTF-8 and no peer normalizes them, but `TREE`'s `canonical-normalize`
// cited two §5.4s and neither defines one — go and rust read identity, py
// read NFC, so any non-NFC key gave py a different root.
func TestT5_ComposedAndDecomposedAreTwoEntries(t *testing.T) {
	f := mustFile(t, blobHash(t, "x"), false)

	composed := "caf\u00e9"    // é as U+00E9
	decomposed := "cafe\u0301" // e + COMBINING ACUTE ACCENT

	if composed == decomposed {
		t.Fatal("the two spellings are byte-identical; this fixture measured nothing")
	}

	a := mustName(t, filebundle.NewTree([]filebundle.Binding{{Path: composed, Entity: f}}))
	b := mustName(t, filebundle.NewTree([]filebundle.Binding{{Path: decomposed, Entity: f}}))
	if a == b {
		t.Errorf("the composed and decomposed spellings of one name gave one bundle name %s — "+
			"then something normalized, which §2 forbids a producer from doing", a)
	}

	// Both in one bundle: two entries, not one.
	both := filebundle.NewTree([]filebundle.Binding{
		{Path: composed, Entity: f},
		{Path: decomposed, Entity: f},
	})
	if rep := filebundle.Check(both); !rep.OK() {
		t.Fatalf("a bundle holding both spellings was refused: %v", rep.Err())
	}
	if kept := filebundle.NameBindings(both.Bindings); len(kept) != 2 {
		t.Errorf("a bundle holding both spellings kept %d entries, want 2", len(kept))
	}
}

// --- W6 ---------------------------------------------------------------

// fakeBlobs is a [filebundle.BlobSource] over a fixed table. `bytes` is
// populated only for the files this party is pretending to hold.
type fakeBlobs struct {
	blobs map[hash.Hash]types.ContentBlobData
	bytes map[hash.Hash][]byte
}

func (f fakeBlobs) Blob(h hash.Hash) (types.ContentBlobData, bool) {
	b, ok := f.blobs[h]
	return b, ok
}

func (f fakeBlobs) Bytes(h hash.Hash) ([]byte, bool) {
	b, ok := f.bytes[h]
	return b, ok
}

// splitChunker is a stand-in for §3.6.3 that cuts at a fixed size. It is
// NOT FastCDC and makes no claim to be: W6's second tier here is being
// tested for whether it COMPARES, not for whether our chunker is canonical.
// A real canonical check belongs in the fixture corpus, across two stacks.
type splitChunker struct{ at int }

func (s splitChunker) Chunks(data []byte, _ uint64) []hash.Hash {
	var out []hash.Hash
	for i := 0; i < len(data); i += s.at {
		end := i + s.at
		if end > len(data) {
			end = len(data)
		}
		ent, err := entity.NewEntity("test/chunk", cbor.RawMessage(mustCBORBytes(data[i:end])))
		if err != nil {
			panic(err)
		}
		out = append(out, ent.ContentHash)
	}
	return out
}

// tamper replaces one chunk hash, keeping the chunk COUNT.
//
// ⭐ The equal-count fixture is the one that matters: the count check
// short-circuits, so without it W6's per-chunk comparison loop is never
// executed by any test and a bug in it would ship green.
func tamper(in []hash.Hash, at int, with hash.Hash) []hash.Hash {
	out := append([]hash.Hash{}, in...)
	out[at] = with
	return out
}

func blobHashFor(label string) hash.Hash {
	ent, err := entity.NewEntity("test/bytes", cbor.RawMessage(mustCBORBytes([]byte(label))))
	if err != nil {
		panic(err)
	}
	return ent.ContentHash
}

func mustCBORBytes(b []byte) []byte {
	raw, err := ecf.Encode(b)
	if err != nil {
		panic(err)
	}
	return raw
}

// TestT20_W6RefusesAtNamingAndReportsAtMaterializing is `T20`, which is
// arch's `A-08d-1` ruling made executable: the two postures differ, and
// that difference is the whole point of the ruling.
func TestT20_W6RefusesAtNamingAndReportsAtMaterializing(t *testing.T) {
	data := []byte("the file's bytes, whatever they are")
	content := blobHash(t, "w6")

	canonical := types.ContentBlobData{
		TotalSize: uint64(len(data)),
		ChunkSize: types.DefaultChunkSize,
		Chunking:  types.ChunkingFastCDC,
		Chunks:    splitChunker{at: 8}.Chunks(data, types.DefaultChunkSize),
	}

	for _, tc := range []struct {
		name string
		blob types.ContentBlobData
		want string
	}{
		{
			name: "chunking: 0 — a fixed-size blob",
			blob: types.ContentBlobData{TotalSize: uint64(len(data)),
				ChunkSize: types.DefaultChunkSize, Chunking: types.ChunkingFixed,
				Chunks: canonical.Chunks},
			want: "canonical pair is chunking 1",
		},
		{
			name: "chunk_size 4 MiB",
			blob: types.ContentBlobData{TotalSize: uint64(len(data)),
				ChunkSize: 4 * 1024 * 1024, Chunking: types.ChunkingFastCDC,
				Chunks: canonical.Chunks},
			want: "chunk_size 4194304",
		},
		{
			name: "the canonical pair over a different split — same chunk COUNT",
			blob: types.ContentBlobData{TotalSize: uint64(len(data)),
				ChunkSize: types.DefaultChunkSize, Chunking: types.ChunkingFastCDC,
				Chunks: tamper(canonical.Chunks, 2, blobHashFor("a chunk from another split"))},
			want: "different split",
		},
		{
			name: "the canonical pair over a different split — different chunk count",
			blob: types.ContentBlobData{TotalSize: uint64(len(data)),
				ChunkSize: types.DefaultChunkSize, Chunking: types.ChunkingFastCDC,
				Chunks: splitChunker{at: 4}.Chunks(data, types.DefaultChunkSize)},
			want: "§3.6.3 yields",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fakeBlobs{
				blobs: map[hash.Hash]types.ContentBlobData{content: tc.blob},
				bytes: map[hash.Hash][]byte{content: data},
			}
			b := filebundle.NewTree([]filebundle.Binding{
				{Path: "f", Entity: mustFile(t, content, false)},
			}).WithBlobs(src).WithChunker(splitChunker{at: 8})

			rep := filebundle.Check(b)
			if !rep.W6Checked {
				t.Fatal("W6 did not run, so this arm measured nothing")
			}
			if len(rep.Chunking) == 0 {
				t.Fatalf("W6 accepted a non-canonical blob: %+v", tc.blob)
			}
			if !contains(rep.Chunking[0].Detail, tc.want) {
				t.Errorf("refusal does not name the problem — want a detail containing %q, got %q",
					tc.want, rep.Chunking[0].Detail)
			}
			if rep.Chunking[0].Path != "f" {
				t.Errorf("refusal names path %q, want %q — §2.1 requires the path", rep.Chunking[0].Path, "f")
			}

			// ⭐ THE RULING: naming and holding refuse; raising and
			// materializing report and proceed, because the bytes are
			// right and only the name is at stake.
			if rep.OK() {
				t.Error("a party that NAMES this bundle was allowed to proceed")
			}
			if !rep.OKToMaterialize() {
				t.Error("a party that MATERIALIZES this bundle was refused; arch's A-08d-1 says " +
					"it reports the path and proceeds")
			}
			if _, err := filebundle.Name(b); err == nil {
				t.Error("Name() returned a name for a bundle W6 refuses")
			}
			if _, err := filebundle.NameOfChecked(b, rep); err != nil {
				t.Errorf("NameOfChecked refused the materializing posture: %v", err)
			}
		})
	}

	// The control.
	t.Run("the control: a canonical blob is accepted", func(t *testing.T) {
		src := fakeBlobs{
			blobs: map[hash.Hash]types.ContentBlobData{content: canonical},
			bytes: map[hash.Hash][]byte{content: data},
		}
		rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
			{Path: "f", Entity: mustFile(t, content, false)},
		}).WithBlobs(src).WithChunker(splitChunker{at: 8}))
		if !rep.OK() {
			t.Fatalf("a canonical blob was refused: %v", rep.Err())
		}
		if !rep.BytesChecked {
			t.Error("the bytes tier did not run, so the control does not cover the split check")
		}
	})
}

// TestW6_NotCheckedIsNotAPass is the anti-vacuity rule this repo keeps
// learning: **a check reporting clean while switched off is worse than no
// check.**
//
// §2.1 lets a party that holds the entries and not the bytes check the
// declared pair only, and a party with neither check nothing. Both are
// legitimate — so the report must distinguish *checked and clean* from *not
// checked*, or a caller reads the second as the first.
func TestW6_NotCheckedIsNotAPass(t *testing.T) {
	content := blobHash(t, "unchecked")
	bundle := filebundle.NewTree([]filebundle.Binding{
		{Path: "f", Entity: mustFile(t, content, false)},
	})

	t.Run("no blob source: W6 did not run", func(t *testing.T) {
		rep := filebundle.Check(bundle)
		if rep.W6Checked {
			t.Error("W6Checked is true with no BlobSource")
		}
		if len(rep.Chunking) != 0 {
			t.Errorf("W6 produced violations with no BlobSource: %v", rep.Chunking)
		}
		// It reports OK — which is correct, and is exactly why W6Checked
		// has to exist for a caller to read.
		if !rep.OK() {
			t.Error("a bundle with no blob source was refused; W1-W5 all hold")
		}
	})

	t.Run("entries but not bytes: the declared pair only", func(t *testing.T) {
		src := fakeBlobs{blobs: map[hash.Hash]types.ContentBlobData{
			content: {ChunkSize: types.DefaultChunkSize, Chunking: types.ChunkingFastCDC,
				Chunks: []hash.Hash{blobHash(t, "a lying split")}},
		}}
		rep := filebundle.Check(bundle.WithBlobs(src).WithChunker(splitChunker{at: 8}))
		if !rep.W6Checked {
			t.Fatal("the declared-pair tier did not run")
		}
		if rep.BytesChecked {
			t.Error("BytesChecked is true for a party that holds no bytes")
		}
		// §2.1: *"A chunk list that declares the canonical pair and splits
		// otherwise is named by such a party and refused by the first that
		// holds the bytes."*
		if !rep.OK() {
			t.Errorf("a party holding entries and not bytes refused a declared-canonical blob: %v",
				rep.Err())
		}
	})
}

// TestTheRefusalNamesEveryFailingPathAndRule is §2.1's form requirement:
// *"refuses … with an error naming each failing path and rule. It writes
// nothing else: the refusal is the report."*
//
// A refusal that stops at the first failure makes a caller fix one path per
// run, which for a bundle is the difference between one report and forty.
func TestTheRefusalNamesEveryFailingPathAndRule(t *testing.T) {
	f := mustFile(t, blobHash(t, "a"), false)
	bad, err := entity.NewEntity(filebundle.TypeFile,
		cbor.RawMessage(mustCBOR(t, map[string]any{"content": blobHash(t, "b"), "owner": "root"})))
	if err != nil {
		t.Fatalf("NewEntity: %v", err)
	}

	rep := filebundle.Check(filebundle.NewTree([]filebundle.Binding{
		{Path: "ok", Entity: f},
		{Path: "has-owner", Entity: bad},
		{Path: "ctrl\x01", Entity: f},
		{Path: "leaf", Entity: f},
		{Path: "leaf/below", Entity: f},
	}))

	msg := rep.Err().Error()
	// "ctrl" and not the raw control byte: the refusal renders paths with
	// %q, so the byte appears escaped as `\x01`.
	for _, want := range []string{"has-owner", "ctrl", "leaf/below", "W2", "W5", "W3"} {
		if !contains(msg, want) {
			t.Errorf("the refusal does not name %q:\n%s", want, msg)
		}
	}
	if contains(msg, `"ok"`) {
		t.Errorf("the refusal names a path that is fine:\n%s", msg)
	}
	if len(rep.Structural) < 3 {
		t.Errorf("got %d structural violations, want at least 3 (one per failing path): %v",
			len(rep.Structural), rep.Structural)
	}
}

// --- helpers ----------------------------------------------------------

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func requireRule(t *testing.T, rep filebundle.Report, rule, path string) {
	t.Helper()
	for _, v := range rep.Structural {
		if v.Rule == rule && v.Path == path {
			return
		}
	}
	t.Errorf("no %s violation at %q; got %v", rule, path, rep.Structural)
}

func keys(m map[string]cbor.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func paths(bs []filebundle.Binding) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, fmt.Sprintf("%q", b.Path))
	}
	return out
}
