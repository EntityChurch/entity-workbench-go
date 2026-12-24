// Package corpus defines the cross-implementation fixture corpus for
// `APP-CONVENTION-FILE-BUNDLE`'s name, and computes this stack's side of it.
//
// ⛔ **It is under `internal/` on purpose.** `entitysdk`'s exported API is
// this repo's public surface; a fixture harness is a development instrument
// and must not become something another repo pins a version against. The
// thing that IS public is the naming function in the parent package. Go's
// own rule enforces the boundary, so it cannot drift.
//
// # The discipline, which matters more than the corpus
//
// **The manifest carries NO values.** Each implementation computes every
// case from the case's declared inputs alone, writes its own results file,
// and a case is `agreed` only when **two independent computations match**. A
// mismatch publishes BOTH values and names neither as right.
//
// ⚠ **Values computed by one implementation and confirmed by the other are
// cohort consistency, not convergence.** That is why the manifest cannot
// carry a value: a second stack handed an expected hash is no longer an
// independent oracle, it is a stack debugging until it matches. The shape of
// this file is the whole guarantee, and it is cheap to destroy — adding one
// `"expected"` field would do it.
//
// # Why most absolute values are PENDING, and what is agreeable today
//
// `EXTENSION-CONTENT` v3.9 gives the blob a `sizes` field, and the
// one-chunker cutover fixes `chunking: 1` / 1 MiB for every producer. The
// two travel as a single cutover, so **every blob hash changes once**.
// Measured 2026-12-08: the kernel's `types.ContentBlobData` has no `sizes`
// field, so the shape has not landed. Arch's instruction is that the corpus
// computes in that shape **from the start**, so nothing it pins is computed
// twice.
//
// So pins are split by what the cutover can move:
//
//   - [PinAbsolute] — a hash. A blob hash, or a bundle name over `file`
//     entries, which contains blob hashes. **All of these wait for v3.9.**
//   - [PinRelational] — *these two cases have the same name*, or *different
//     names*. ⭐ **Invariant under the cutover**, because it moves every blob
//     hash the same way. Agreeable TODAY, and it is where the convention's
//     naming rules actually live: that a redundant `directory` does not
//     change a name, that deletion history does not, that an executable flag
//     does.
//   - [PinRefusal] — the (path, rule) pairs an ill-formed set is refused
//     with. §2.1 makes the refusal the report, so it is itself a fixture
//     value. Agreeable TODAY.
//
// ⛔ **And one constraint that is measured, not assumed: no case may be cut
// by scanning a peer tree.** A whole-peer scanned publish commits to the
// peer's own bootstrap records, which are stamped `time.Now()`, so identical
// inputs give a different answer per run (four runs, four roots, measured
// 2026-12-08). A corpus whose point is independent computation cannot have a
// wall clock in its preimage. Every case here is built from declared bytes
// and declared entries, and nothing here touches a peer.
package corpus

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// Version is the corpus revision. It changes when a case is added, removed
// or redefined — never when a value is filled in.
const Version = "1"

// BlobShape names the blob shape every value in this corpus is computed in.
// A results file carrying another shape is not comparable.
const BlobShape = "EXTENSION-CONTENT v3.9 (sizes, one chunker)"

// PinKind is what a case asks two implementations to agree on.
type PinKind string

const (
	// PinAbsolute is a hash value. Waits for the v3.9 cutover.
	PinAbsolute PinKind = "absolute"
	// PinRelational is an equality or inequality between two cases' names.
	// Invariant under the cutover; agreeable today.
	PinRelational PinKind = "relational"
	// PinRefusal is the set of (path, rule) pairs a refusal names.
	// Agreeable today.
	PinRefusal PinKind = "refusal"
)

// Generator names how a case's bytes are produced. Declared rather than
// shipped, so the corpus is a short document instead of 20 MiB of files and
// two stacks provably start from the same bytes.
type Generator string

const (
	// GenZero is `length` zero bytes.
	GenZero Generator = "zero"
	// GenSeeded is `length` bytes of the keystream defined by [SeededBytes].
	GenSeeded Generator = "seeded"
)

// Bytes is one case's byte input.
type Bytes struct {
	Generator Generator `json:"generator"`
	Length    int       `json:"length"`
	// Seed is the named seed for GenSeeded. Part of the case's identity.
	Seed string `json:"seed,omitempty"`
}

// SeededBytes is the corpus's pseudorandom byte source:
//
//	out[i] = SHA256( seed_utf8 || u64le(i / 32) )[ i mod 32 ]
//
// ⛔ **A language's standard PRNG is NOT a specification.** Go's
// `math/rand`, Rust's `StdRng` and Python's `random` all produce different
// streams from the same integer seed, so "random bytes from a named seed"
// would have given three stacks three different corpora and a mismatch that
// looked like a chunker disagreement. SHA-256 in counter mode is the cheapest
// construction every implementation in this cohort already has, and it is
// stated here in one line so it can be reimplemented without reading this
// code.
func SeededBytes(seed string, length int) []byte {
	out := make([]byte, 0, length)
	var ctr uint64
	buf := make([]byte, len(seed)+8)
	copy(buf, seed)
	for len(out) < length {
		binary.LittleEndian.PutUint64(buf[len(seed):], ctr)
		sum := sha256.Sum256(buf)
		out = append(out, sum[:]...)
		ctr++
	}
	return out[:length]
}

// Materialize produces a case's bytes.
func (b Bytes) Materialize() ([]byte, error) {
	if b.Length < 0 {
		return nil, fmt.Errorf("corpus: negative length %d", b.Length)
	}
	switch b.Generator {
	case GenZero:
		return make([]byte, b.Length), nil
	case GenSeeded:
		if b.Seed == "" {
			return nil, fmt.Errorf("corpus: a seeded case needs a named seed")
		}
		return SeededBytes(b.Seed, b.Length), nil
	default:
		return nil, fmt.Errorf("corpus: unknown generator %q", b.Generator)
	}
}

// Sizes in bytes, spelled so a reader sees the boundary rather than a number.
const (
	KiB = 1024
	MiB = 1024 * KiB
)

// BlobCase is one chunker boundary: bytes in, a blob out. What two
// implementations must agree on is the blob's hash, its chunk count, its
// chunk hashes and its `sizes`.
//
// ⭐ **This boundary set is `entity-browser-rust`'s, not ours, and the
// correction that produced it matters.** Our first proposal was
// `0 · 1 MiB · 1 MiB + 1 · 2 MiB` — **a fixed-size chunker's boundary set.**
// `chunking: 1` is FastCDC, where *exactly 1 MiB* is not where two chunkers
// part ways at all. Arch carries their set as `OC-2`…`OC-6`.
type BlobCase struct {
	ID    string  `json:"id"`
	Bytes Bytes   `json:"bytes"`
	Why   string  `json:"why"`
	Pin   PinKind `json:"pin"`
}

// BlobCases is the chunker boundary set.
func BlobCases() []BlobCase {
	const seed = "file-bundle-corpus/v1"
	return []BlobCase{
		{
			ID:    "OC-1",
			Bytes: Bytes{Generator: GenZero, Length: 0},
			Pin:   PinAbsolute,
			Why: "the empty file. `chunks: []` and `sizes: []` — §1.3's " +
				"\"a single chunk\" was wrong and is fixed (OC4). A chunker that emits one " +
				"empty chunk here disagrees with one that emits none, and nothing smaller " +
				"finds it",
		},
		{
			ID:    "OC-2",
			Bytes: Bytes{Generator: GenSeeded, Length: 256 * KiB, Seed: seed},
			Pin:   PinAbsolute,
			Why: "at or below `min_size` the remainder is one final chunk: no scan runs, so " +
				"this is the arm where a chunker's minimum is visible and its gear table is not",
		},
		{
			ID:    "OC-3",
			Bytes: Bytes{Generator: GenSeeded, Length: 256*KiB + 1, Seed: seed},
			Pin:   PinAbsolute,
			Why: "one byte over `min_size`, where the scan starts. OC-2 and OC-3 differ by one " +
				"byte and by whether any content-defined decision is taken at all",
		},
		{
			ID:    "OC-4a",
			Bytes: Bytes{Generator: GenSeeded, Length: 1*MiB - 1, Seed: seed},
			Pin:   PinAbsolute,
			Why:   "just under the mask normalization boundary",
		},
		{
			ID:    "OC-4b",
			Bytes: Bytes{Generator: GenSeeded, Length: 1 * MiB, Seed: seed},
			Pin:   PinAbsolute,
			Why:   "at the mask normalization boundary — the normalized target",
		},
		{
			ID:    "OC-4c",
			Bytes: Bytes{Generator: GenSeeded, Length: 1*MiB + 1, Seed: seed},
			Pin:   PinAbsolute,
			Why:   "one byte over it, where a normalization off by one shows",
		},
		{
			ID:    "OC-5a",
			Bytes: Bytes{Generator: GenZero, Length: 2 * MiB},
			Pin:   PinAbsolute,
			Why: "⭐ all-zero: NO content cut point exists, so every cut is forced at " +
				"`max_size`. Arch: \"the case two implementations of §3.6.3 most likely " +
				"disagree on, and the cheapest to state in a manifest\"",
		},
		{
			ID:    "OC-5b",
			Bytes: Bytes{Generator: GenZero, Length: 2*MiB + 1},
			Pin:   PinAbsolute,
			Why:   "one byte past a forced cut: the remainder is a 1-byte final chunk",
		},
		{
			ID:    "OC-5c",
			Bytes: Bytes{Generator: GenZero, Length: 5 * MiB},
			Pin:   PinAbsolute,
			Why:   "several forced cuts in a row, so an off-by-one in the forced path accumulates",
		},
		{
			ID:    "OC-6",
			Bytes: Bytes{Generator: GenSeeded, Length: 10 * MiB, Seed: seed},
			Pin:   PinAbsolute,
			Why: "where a gear-table or rolling-hash divergence shows, and nowhere smaller. " +
				"The expensive case, and the one that catches what the boundaries cannot",
		},
	}
}
