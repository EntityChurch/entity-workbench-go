package filesplane

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
)

// Tier: unit (TESTING-STRATEGY §1) — the F-2 record, the F-4 name rule,
// and the F-8 refusal. No store, no peer, no filesystem.

func aHash(t *testing.T, of string) hash.Hash {
	t.Helper()
	ent, err := entity.NewEntity("test/probe", cbor.RawMessage(mustEncode(t, of)))
	if err != nil {
		t.Fatalf("build probe entity: %v", err)
	}
	return ent.ContentHash
}

func mustEncode(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := ecf.Encode(v)
	if err != nil {
		t.Fatalf("encode %v: %v", v, err)
	}
	return raw
}

// TestFileRecordCarriesNothingADiskObserved is F-2's shape, asserted on
// the BYTES rather than on the struct.
//
// ⛔ The five field names below are the ones this repo's OTHER file
// record (`workbench.DocFileData`, the mount road's) carries, and the
// whole of F-2 is that none of them may appear here: *a record carrying
// an observation a host made is a different entity on every device that
// holds the same bytes*, so two replicas of one folder disagree about a
// file neither changed and versioning records a version for it. A struct
// test would pass against a type that merely has no Go field for them;
// this fails if any encoder, now or later, puts one on the wire.
func TestFileRecordCarriesNothingADiskObserved(t *testing.T) {
	rec := FileData{Content: aHash(t, "bytes"), Size: 11}
	ent, err := rec.ToEntity()
	if err != nil {
		t.Fatalf("ToEntity: %v", err)
	}
	if ent.Type != FileType {
		t.Errorf("type is %q, want %q", ent.Type, FileType)
	}
	for _, forbidden := range []string{"path", "name", "kind", "title", "language", "written"} {
		if bytes.Contains(ent.Data, []byte(forbidden)) {
			t.Errorf("the encoded record carries the key %q, which is an observation of one "+
				"device and false of the next (F-2)", forbidden)
		}
	}
	// And the two declarations are ABSENT, not empty: F-10 pins this
	// record, so an absent field and a written one are two different
	// records of one file and a counterpart can see the difference.
	for _, optional := range []string{"media_type", "modified_at"} {
		if bytes.Contains(ent.Data, []byte(optional)) {
			t.Errorf("nobody declared %s and the key is on the wire anyway", optional)
		}
	}
}

// TestFileRecordAbsentAndWrittenOptionalsAreDifferentRecords pins the
// F-10 consequence that makes the pointers necessary.
func TestFileRecordAbsentAndWrittenOptionalsAreDifferentRecords(t *testing.T) {
	h := aHash(t, "bytes")
	absent, err := FileData{Content: h, Size: 11}.ToEntity()
	if err != nil {
		t.Fatalf("absent: %v", err)
	}
	mt := "text/plain"
	written, err := FileData{Content: h, Size: 11, MediaType: &mt}.ToEntity()
	if err != nil {
		t.Fatalf("written: %v", err)
	}
	if absent.ContentHash == written.ContentHash {
		t.Fatal("a record with media_type absent hashes the same as one declaring it — the two " +
			"are different records of one file (F-10) and a surface that collapses them reports " +
			"a cross-peer byte difference as sameness")
	}
	// The round trip keeps the distinction, which is the half that
	// actually loses data: a decoder that read absent as "" would make a
	// relabel-style read-modify-write delete somebody's declaration.
	back, err := FileDataFromEntity(written)
	if err != nil {
		t.Fatalf("decode written: %v", err)
	}
	if back.MediaType == nil || *back.MediaType != mt {
		t.Fatalf("media_type round-tripped as %v, want %q", back.MediaType, mt)
	}
	if again, err := back.ToEntity(); err != nil {
		t.Fatalf("re-encode: %v", err)
	} else if again.ContentHash != written.ContentHash {
		t.Fatal("decode-then-encode changed the record's bytes")
	}
}

// TestFileRecordRefusesAnotherType is F-8, which is a MUST and which
// this tree has already been bitten by in the other direction.
//
// A share can deliver any entity to a path. The measured failure was a
// `doc/*` markdown record decoding cleanly as a `local/files/file` and
// reporting the CORRECT size — so the decoder has to check the tag, and
// a test has to use fields that genuinely align rather than a record
// that would fail anyway.
func TestFileRecordRefusesAnotherType(t *testing.T) {
	// Deliberately field-compatible with FileData: `content` and `size`
	// are exactly the tags that aligned last time.
	lookalike := struct {
		Content hash.Hash `cbor:"content"`
		Size    uint64    `cbor:"size"`
		Path    string    `cbor:"path"`
	}{Content: aHash(t, "bytes"), Size: 11, Path: "notes/a.md"}
	ent, err := entity.NewEntity("doc/markdown-file", cbor.RawMessage(mustEncode(t, lookalike)))
	if err != nil {
		t.Fatalf("build lookalike: %v", err)
	}
	if _, err := FileDataFromEntity(ent); err == nil {
		t.Fatal("a doc/markdown-file decoded as an app/files/file — F-8 makes checking the tag " +
			"a MUST precisely because the fields align")
	}
	// Control, per GUIDE-CONFORMANCE §2.4a: a refusal arm with no
	// acceptance arm passes against a decoder that refuses everything.
	good, err := FileData{Content: aHash(t, "bytes"), Size: 11}.ToEntity()
	if err != nil {
		t.Fatalf("build good: %v", err)
	}
	if _, err := FileDataFromEntity(good); err != nil {
		t.Fatalf("the control record was refused: %v", err)
	}
}

func TestFileRecordValidate(t *testing.T) {
	empty := ""
	h := aHash(t, "bytes")
	for _, tc := range []struct {
		name string
		rec  FileData
		ok   bool
	}{
		{"bytes named", FileData{Content: h, Size: 11}, true},
		{"zero size is legal — an empty file is a file", FileData{Content: h, Size: 0}, true},
		{"no content", FileData{Size: 11}, false},
		{"media_type present and empty", FileData{Content: h, MediaType: &empty}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.rec.Validate()
			if tc.ok && err != nil {
				t.Fatalf("refused a valid record: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("admitted an invalid record")
			}
		})
	}
}

// TestFileSizeMustEqualTheBlob is F-2's one cross-field MUST: *"size:
// the blob's total_size. MUST equal it."*
func TestFileSizeMustEqualTheBlob(t *testing.T) {
	rec := FileData{Content: aHash(t, "bytes"), Size: 11}
	if err := ValidateFileAgainstBlob(rec, 11); err != nil {
		t.Fatalf("a record whose size equals the blob was refused: %v", err)
	}
	if err := ValidateFileAgainstBlob(rec, 12); err == nil {
		t.Fatal("a record claiming 11 bytes against a 12-byte blob was admitted; the size is not " +
			"an independent fact about the file")
	}
}

// TestNameIsOneStringOnEveryDevice is F-4.
//
// The decomposed/composed pair is the case that actually bites: one disk
// family stores a name's bytes verbatim and another hands back a
// decomposed form of a name it was given composed, so a folder
// replicated between them holds one file under two names and each
// replica sends the other a "new" file.
func TestNameIsOneStringOnEveryDevice(t *testing.T) {
	// Written with explicit escapes on purpose: the two spellings are
	// indistinguishable in a source file, and a fixture whose halves are
	// byte-equal would assert nothing while looking right.
	const composed = "caf\u00e9.txt"    // é as one code point
	const decomposed = "cafe\u0301.txt" // e + combining acute
	if composed == decomposed {
		t.Fatal("the fixture is not testing anything: the two spellings are byte-equal")
	}
	got, err := NormalizeName(decomposed)
	if err != nil {
		t.Fatalf("NormalizeName: %v", err)
	}
	if got != composed {
		t.Fatalf("the decomposed name normalized to %q, want the composed %q", got, composed)
	}
	if !IsNFC(composed) || IsNFC(decomposed) {
		t.Fatalf("IsNFC disagrees with NormalizeName: composed=%v decomposed=%v",
			IsNFC(composed), IsNFC(decomposed))
	}

	// ⛔ No case folding, anywhere: `Notes` and `notes` are two files.
	upper, _ := NormalizeName("Notes.txt")
	lower, _ := NormalizeName("notes.txt")
	if upper == lower {
		t.Fatal("case was folded — F-4 makes Notes and notes two files")
	}

	// ⛔ And nothing stricter than §1.4 plus the `.folder` reservation.
	// Refusing a name another conformant host stores breaks replication
	// as silently as admitting a bad one, so a space is a naming
	// character and so is everything else §1.4 admits.
	for _, admitted := range []string{
		"a name with spaces.txt", "ann\u00e9e.txt", "两个字.md", "weird-but-legal#1.txt", "a.b.c",
	} {
		if _, err := NormalizeName(admitted); err != nil {
			t.Errorf("refused %q, which §1.4 admits: %v", admitted, err)
		}
	}

	// The one refusal F-4 names.
	if _, err := NormalizeName(string([]byte{0xff, 0xfe, 'x'})); err == nil {
		t.Error("admitted a name that is not valid UTF-8 (invalid_filename)")
	}
}

// TestNormalizedFilePathHoldsTheReservation covers the depth-one
// reservation together with normalization, in that order.
func TestNormalizedFilePathHoldsTheReservation(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"

	if _, err := NormalizedFilePath(id, FolderRecordName); err == nil {
		t.Fatalf("admitted a file at %q, which would overwrite the folder's own record and "+
			"propagate the loss to every other device", FolderRecordName)
	}
	// F-5 settles that a nested one is an ordinary file, and F-4 says
	// refusing a name a counterpart stores breaks replication just as
	// silently as admitting a bad one.
	nested, err := NormalizedFilePath(id, "notes/"+FolderRecordName)
	if err != nil {
		t.Fatalf("refused a NESTED %s, which is an ordinary file: %v", FolderRecordName, err)
	}
	if !strings.HasSuffix(nested, "notes/"+FolderRecordName) {
		t.Fatalf("nested path came out as %q", nested)
	}
	// The name is normalized on the way to the path, not after it.
	p, err := NormalizedFilePath(id, "café.txt")
	if err != nil {
		t.Fatalf("NormalizedFilePath: %v", err)
	}
	if !strings.HasSuffix(p, "café.txt") {
		t.Fatalf("path %q does not end in the composed name", p)
	}
}
