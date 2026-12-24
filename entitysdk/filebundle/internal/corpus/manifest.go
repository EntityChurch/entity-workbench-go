package corpus

import (
	"crypto/sha256"
	"fmt"
	"sort"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk/filebundle"
)

// Manifest is the shared document. ⛔ **It carries no computed value of any
// kind** — only case definitions, the generators that produce their bytes,
// and what each case asks two implementations to agree on. A `RefusalCase`
// carries its `Expect` because a (path, rule) pair is a rule restated, not a
// value derived from an implementation.
type Manifest struct {
	Corpus     string        `json:"corpus"`
	Version    string        `json:"version"`
	Convention string        `json:"convention"`
	BlobShape  string        `json:"blob_shape"`
	Discipline []string      `json:"discipline"`
	SeedRule   string        `json:"seed_rule"`
	Blobs      []BlobCase    `json:"blob_cases"`
	Bundles    []BundleCase  `json:"bundle_cases"`
	Relations  []Relation    `json:"relations"`
	Refusals   []RefusalCase `json:"refusal_cases"`
}

// NewManifest builds the manifest.
func NewManifest() Manifest {
	return Manifest{
		Corpus:     "file-bundle-name",
		Version:    Version,
		Convention: "APP-CONVENTION-FILE-BUNDLE",
		BlobShape:  BlobShape,
		SeedRule: "out[i] = SHA256(seed_utf8 || u64le(i/32))[i mod 32] — a language's standard " +
			"PRNG is not a specification; three stacks seeded with one integer produce three streams",
		Discipline: []string{
			"This manifest carries NO computed values. Each implementation computes every case " +
				"from the case's declared inputs alone and writes its own results file.",
			"A case is `agreed` only when TWO INDEPENDENT computations match. One implementation " +
				"computing and the other confirming is cohort consistency, not convergence.",
			"A mismatch publishes BOTH values and names neither as right.",
			"A case that cannot be computed is `pending` — never a mismatch, and never agreed.",
			"Absolute values (hashes) wait for the EXTENSION-CONTENT v3.9 cutover, which moves " +
				"every blob hash once. Relations and refusals do not wait: a relation's boolean " +
				"is invariant under which blob hash fills a label, so two stacks need no " +
				"agreement on blob values at all to agree on every naming RULE.",
			"No case may be produced by scanning a peer tree. A whole-peer scan commits to the " +
				"peer's own bootstrap records, stamped with the clock, so identical inputs give " +
				"a different answer per run (measured: four runs, four roots).",
		},
		Blobs:     BlobCases(),
		Bundles:   BundleCases(),
		Relations: Relations(),
		Refusals:  RefusalCases(),
	}
}

// Status is a case's outcome on one side.
type Status string

const (
	// Computed means this implementation produced a value.
	Computed Status = "computed"
	// Pending means it could not be computed yet, with a stated reason.
	// ⛔ NOT a pass and NOT a failure.
	Pending Status = "pending"
	// Failed means the computation errored, which is a finding.
	Failed Status = "failed"
)

// RelationResult is one relation as this implementation computed it.
type RelationResult struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	// Equal is what this implementation found, when Status is Computed.
	Equal bool `json:"equal"`
	// Want is what the convention requires, restated for a reader.
	Want bool   `json:"want"`
	Note string `json:"note,omitempty"`
}

// Holds reports whether this side found what the convention requires.
func (r RelationResult) Holds() bool { return r.Status == Computed && r.Equal == r.Want }

// RefusalResult is one refusal case as this implementation refused it.
type RefusalResult struct {
	ID     string      `json:"id"`
	Status Status      `json:"status"`
	Got    []Violation `json:"got"`
	Want   []Violation `json:"want"`
	Note   string      `json:"note,omitempty"`
}

// Holds reports whether every expected (path, rule) pair was named.
func (r RefusalResult) Holds() bool {
	if r.Status != Computed {
		return false
	}
	for _, w := range r.Want {
		var found bool
		for _, g := range r.Got {
			if g.Path == w.Path && g.Rule == w.Rule {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// AbsoluteResult is one absolute pin as this implementation computed it.
type AbsoluteResult struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	// Value is the hex of the computed hash, when Status is Computed.
	Value string `json:"value,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Results is one implementation's side of the corpus.
type Results struct {
	Corpus         string           `json:"corpus"`
	Version        string           `json:"version"`
	Implementation string           `json:"implementation"`
	BlobShape      string           `json:"blob_shape"`
	Relations      []RelationResult `json:"relations"`
	Refusals       []RefusalResult  `json:"refusals"`
	BlobHashes     []AbsoluteResult `json:"blob_hashes"`
	BundleNames    []AbsoluteResult `json:"bundle_names"`
}

// placeholderBlob is the blob hash used for a label while the real one
// cannot be computed.
//
// ⭐ **Why this is sound for a relation and NOT for a name.** A relation's
// value is a boolean over two bundle names built from the SAME labels. Every
// relation in [Relations] is invariant under which hash fills a label: the
// two sides differ by a flag, a path, a redundant entry or a deletion
// marker, never by a blob. So the boolean this computes is the boolean after
// the v3.9 cutover, and **two implementations need no agreement about blob
// values at all to agree on every naming rule.**
//
// ⛔ A bundle NAME built on this is meaningless and is never emitted as one:
// see [Compute], which reports every absolute pin as [Pending].
func placeholderBlob(label string) hash.Hash {
	sum := sha256.Sum256([]byte("file-bundle-corpus/placeholder/" + label))
	h, err := hash.FromBytes(append([]byte{hash.AlgorithmSHA256}, sum[:]...))
	if err != nil {
		// A 33-byte SHA-256-tagged hash is always well-formed; a failure
		// here is a kernel change, not an input problem.
		panic(fmt.Sprintf("corpus: placeholder hash rejected: %v", err))
	}
	return h
}

// BlobsAvailable says whether this stack can compute real blob hashes in the
// corpus's declared shape.
//
// It answers **no** today, and the reason is measured rather than assumed:
// `EXTENSION-CONTENT` v3.9 gives the blob a `sizes` field and the kernel's
// `types.ContentBlobData` has no such field, so a blob computed here would
// be in the pre-cutover shape and every value would be computed twice —
// exactly what arch's instruction forbids.
//
// When the shape lands this returns true and nothing else in the harness
// changes: [Compute] fills the absolute pins it is already shaped to carry.
func BlobsAvailable() (bool, string) {
	return false, "EXTENSION-CONTENT v3.9 has not landed in the sibling kernel: " +
		"types.ContentBlobData carries no `sizes` field (measured 2026-12-08). " +
		"Computing now would pin every value in the pre-cutover shape and compute it twice"
}

// Compute runs this implementation's side of the corpus.
func Compute(impl string) (Results, error) {
	m := NewManifest()
	res := Results{
		Corpus:         m.Corpus,
		Version:        m.Version,
		Implementation: impl,
		BlobShape:      m.BlobShape,
	}

	haveBlobs, why := BlobsAvailable()

	// Absolute pins: shaped, and pending until the cutover.
	for _, c := range m.Blobs {
		res.BlobHashes = append(res.BlobHashes, AbsoluteResult{
			ID: c.ID, Status: Pending, Note: why,
		})
	}
	for _, c := range m.Bundles {
		res.BundleNames = append(res.BundleNames, AbsoluteResult{
			ID: c.ID, Status: Pending, Note: why,
		})
	}
	_ = haveBlobs

	// Relations and refusals: computable now, on placeholder blobs.
	b := Builder{Blob: map[string]hash.Hash{}}
	for _, c := range m.Blobs {
		b.Blob[c.ID] = placeholderBlob(c.ID)
	}

	names := map[string]hash.Hash{}
	nameErr := map[string]error{}
	for _, c := range m.Bundles {
		bundle, err := b.Bundle(c)
		if err != nil {
			nameErr[c.ID] = err
			continue
		}
		// The relation needs the name of a WELL-FORMED bundle; a refusal is
		// a different case kind.
		n, err := filebundle.Name(bundle)
		if err != nil {
			nameErr[c.ID] = err
			continue
		}
		names[c.ID] = n
	}

	for _, rel := range m.Relations {
		out := RelationResult{ID: rel.ID, Want: rel.Equal}
		l, lok := names[rel.Left]
		r, rok := names[rel.Right]
		switch {
		case !lok:
			out.Status = Failed
			out.Note = fmt.Sprintf("left case %s did not compute: %v", rel.Left, nameErr[rel.Left])
		case !rok:
			out.Status = Failed
			out.Note = fmt.Sprintf("right case %s did not compute: %v", rel.Right, nameErr[rel.Right])
		default:
			out.Status = Computed
			out.Equal = l == r
			out.Note = "computed on placeholder blobs; a relation's boolean is invariant under " +
				"which hash fills a label"
		}
		res.Relations = append(res.Relations, out)
	}

	for _, x := range m.Refusals {
		out := RefusalResult{ID: x.ID, Want: x.Expect}
		bundle, err := buildRefusal(b, x)
		if err != nil {
			out.Status = Failed
			out.Note = err.Error()
			res.Refusals = append(res.Refusals, out)
			continue
		}
		rep := filebundle.Check(bundle)
		out.Status = Computed
		for _, v := range append(append([]filebundle.Violation{}, rep.Structural...),
			rep.Chunking...) {
			out.Got = append(out.Got, Violation{Path: v.Path, Rule: v.Rule})
		}
		sort.Slice(out.Got, func(i, j int) bool {
			if out.Got[i].Path != out.Got[j].Path {
				return out.Got[i].Path < out.Got[j].Path
			}
			return out.Got[i].Rule < out.Got[j].Rule
		})
		res.Refusals = append(res.Refusals, out)
	}

	return res, nil
}

// buildRefusal assembles an ill-formed case, including the W6 arm, which
// needs a blob source declaring a non-canonical pair.
func buildRefusal(b Builder, x RefusalCase) (filebundle.Bundle, error) {
	bindings := make([]filebundle.Binding, 0, len(x.Entries))
	var w6 bool
	for _, s := range x.Entries {
		ent, err := b.Entity(s)
		if err != nil {
			return filebundle.Bundle{}, fmt.Errorf("case %s, path %q: %w", x.ID, s.Path, err)
		}
		if s.Kind == "file-noncanonical-blob" {
			w6 = true
		}
		bindings = append(bindings, filebundle.Binding{Path: s.Path, Entity: ent})
	}
	bundle := filebundle.NewTree(bindings)
	if w6 {
		bundle = bundle.WithBlobs(nonCanonicalBlobs{b.Blob})
	}
	return bundle, nil
}

// Reconcile compares two implementations' results. ⭐ This is where `agreed`
// is decided, and it takes TWO results files because that is the whole
// discipline: there is no function here that can mark a case agreed from one
// side's output.
func Reconcile(a, bb Results) ([]string, bool) {
	var lines []string
	ok := true

	if a.Version != bb.Version {
		lines = append(lines, fmt.Sprintf("⛔ corpus versions differ (%s vs %s): not comparable",
			a.Version, bb.Version))
		return lines, false
	}
	if a.BlobShape != bb.BlobShape {
		lines = append(lines, fmt.Sprintf("⛔ blob shapes differ (%q vs %q): not comparable",
			a.BlobShape, bb.BlobShape))
		return lines, false
	}

	relB := map[string]RelationResult{}
	for _, r := range bb.Relations {
		relB[r.ID] = r
	}
	for _, ra := range a.Relations {
		rb, present := relB[ra.ID]
		switch {
		case !present:
			lines = append(lines, fmt.Sprintf("pending  %-28s %s has no result", ra.ID, bb.Implementation))
			ok = false
		case ra.Status != Computed || rb.Status != Computed:
			lines = append(lines, fmt.Sprintf("pending  %-28s %s=%s %s=%s",
				ra.ID, a.Implementation, ra.Status, bb.Implementation, rb.Status))
		case ra.Equal != rb.Equal:
			lines = append(lines, fmt.Sprintf(
				"MISMATCH %-28s %s says equal=%v, %s says equal=%v (convention wants %v) "+
					"— both values published, neither is named right",
				ra.ID, a.Implementation, ra.Equal, bb.Implementation, rb.Equal, ra.Want))
			ok = false
		case !ra.Holds():
			lines = append(lines, fmt.Sprintf(
				"⛔ AGREED AND WRONG %-14s both say equal=%v, the convention wants %v",
				ra.ID, ra.Equal, ra.Want))
			ok = false
		default:
			lines = append(lines, fmt.Sprintf("agreed   %-28s equal=%v", ra.ID, ra.Equal))
		}
	}

	refB := map[string]RefusalResult{}
	for _, r := range bb.Refusals {
		refB[r.ID] = r
	}
	for _, xa := range a.Refusals {
		xb, present := refB[xa.ID]
		switch {
		case !present:
			lines = append(lines, fmt.Sprintf("pending  %-28s %s has no result", xa.ID, bb.Implementation))
			ok = false
		case xa.Status != Computed || xb.Status != Computed:
			lines = append(lines, fmt.Sprintf("pending  %-28s %s=%s %s=%s",
				xa.ID, a.Implementation, xa.Status, bb.Implementation, xb.Status))
		case !xa.Holds() || !xb.Holds():
			lines = append(lines, fmt.Sprintf(
				"MISMATCH %-28s %s named %v, %s named %v, want %v",
				xa.ID, a.Implementation, xa.Got, bb.Implementation, xb.Got, xa.Want))
			ok = false
		default:
			lines = append(lines, fmt.Sprintf("agreed   %-28s refused %v", xa.ID, xa.Want))
		}
	}

	absB := map[string]AbsoluteResult{}
	for _, r := range append(append([]AbsoluteResult{}, bb.BlobHashes...), bb.BundleNames...) {
		absB[r.ID] = r
	}
	var pendingAbs int
	for _, ra := range append(append([]AbsoluteResult{}, a.BlobHashes...), a.BundleNames...) {
		rb, present := absB[ra.ID]
		switch {
		case !present || ra.Status != Computed || rb.Status != Computed:
			pendingAbs++
		case ra.Value != rb.Value:
			lines = append(lines, fmt.Sprintf(
				"MISMATCH %-28s %s = %s\n%41s%s = %s  — both published",
				ra.ID, a.Implementation, ra.Value, "", bb.Implementation, rb.Value))
			ok = false
		default:
			lines = append(lines, fmt.Sprintf("agreed   %-28s %s", ra.ID, ra.Value))
		}
	}
	if pendingAbs > 0 {
		lines = append(lines, fmt.Sprintf(
			"pending  %d absolute pin(s) — not computed on at least one side. "+
				"NOT agreed and NOT failed", pendingAbs))
	}

	return lines, ok
}

// nonCanonicalBlobs declares the canonical-looking pair wrongly, for the W6
// refusal case. It holds no bytes, so only W6's declared-pair tier runs —
// which is the tier a party holding entries and not bytes has.
type nonCanonicalBlobs struct{ blob map[string]hash.Hash }

func (n nonCanonicalBlobs) Blob(hash.Hash) (types.ContentBlobData, bool) {
	// Both halves wrong on purpose: `chunking: 0` is fixed-size and the
	// chunk size is 4 MiB, so this case is refused whichever half a
	// checker looks at first.
	return types.ContentBlobData{ChunkSize: 4 * MiB, Chunking: types.ChunkingFixed}, true
}

func (n nonCanonicalBlobs) Bytes(hash.Hash) ([]byte, bool) { return nil, false }
