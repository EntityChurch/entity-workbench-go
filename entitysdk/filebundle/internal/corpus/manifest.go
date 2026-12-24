package corpus

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"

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
			"A case that cannot be computed is `pending` — never a mismatch, and never agreed. " +
				"A case whose computation ERRORED is `failed`, which is a finding in that " +
				"stack and not a wait: reconcile exits non-zero on it.",
			"An absolute value is spelled as the hex of the hash's own bytes: the content-hash " +
				"format byte and then the digest — 66 hex digits for SHA-256, beginning `00`, " +
				"NOT the bare 64-digit digest. A side writing 64 would mismatch on every pin " +
				"while computing every hash identically.",
			"Absolute values (hashes) were pending until the EXTENSION-CONTENT v3.9 cutover, " +
				"which moved every blob hash once; it has landed and they are computed. " +
				"Relations and refusals never waited on it: a relation's boolean " +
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

// hexHash spells a hash the way every absolute pin in this corpus is
// spelled: the hex of the hash's own bytes, which is the content-hash
// format byte followed by the digest — **66 hex digits** for SHA-256, not
// 64.
//
// ⭐ This is the spelling `entity-apps` asked us to state (`WA-10b-2`), and
// it is not a free choice: a side writing the bare 64-digit digest would
// `MISMATCH` on all 24 pins while computing every hash identically, which
// is the most expensive kind of disagreement — one about notation that
// reads as one about content. It is confirmed against a third party rather
// than declared: `entity-core-go`'s own `EXTENSION-CONTENT` 3.9 §3.6.5
// vectors are 66 digits with the `00` prefix, and four of this corpus's
// inputs are the same inputs as theirs.
func hexHash(h hash.Hash) string { return hex.EncodeToString(h.Bytes()) }

// canonicalBlobHash computes a blob case's hash through the kernel's own
// canonical producer path — §1.3's one chunker, FastCDC at 1 MiB — and
// nothing else.
//
// ⛔ **It touches no peer and no store**, which is a constraint of this
// corpus and not an implementation convenience: a value cut by scanning a
// peer commits to that peer's own start-up records, which are stamped with
// the clock, so the same inputs would give a different answer on every run.
// `content.BuildCanonical` is pure; `StoreCanonical` is the one that is
// not. Do not swap them.
func canonicalBlobHash(c BlobCase) (hash.Hash, error) {
	data, err := c.Bytes.Materialize()
	if err != nil {
		return hash.Hash{}, fmt.Errorf("materialize %s: %w", c.ID, err)
	}
	blobEnt, _, err := content.BuildCanonical(data)
	if err != nil {
		return hash.Hash{}, fmt.Errorf("canonical blob for %s: %w", c.ID, err)
	}
	return blobEnt.ContentHash, nil
}

// restsOnAPlaceholder returns the id of the first blob case this bundle
// refers to that did not really compute, or "" if every one of them did.
//
// It is the guard that keeps a bundle name from being published on a
// fallback label; see the loop that calls it.
func restsOnAPlaceholder(c BundleCase, blobErr map[string]error) string {
	for _, e := range c.Entries {
		if e.Content == "" {
			continue
		}
		if blobErr[e.Content] != nil {
			return e.Content
		}
	}
	return ""
}

// BlobsAvailable says whether this stack can compute real blob hashes in the
// corpus's declared shape.
//
// ⭐ **It answers YES as of 2026-12-10, and the answer is MEASURED on every
// call rather than asserted.** It said no from 2026-12-08, when the kernel's
// `types.ContentBlobData` carried no `sizes` field: computing then would
// have pinned every value in the pre-cutover shape and computed it twice,
// which is exactly what arch's instruction forbids. `EXTENSION-CONTENT` 3.9
// has since folded and the kernel built it.
//
// ⛔ **Why this is a round trip and not a `return true`.** A capability
// check that cannot fail is the thing this corpus exists to avoid — it
// would report the shape present on the day the shape changes again, and a
// wrong *absolute* pin is the one kind of error here that cannot be
// corrected later, because a changed name invalidates every record that
// cited it. So this builds the canonical blob through the kernel's own
// producer path and reads `sizes` back off the decoded entity. The cheap
// version of this function is the expensive mistake.
//
// It carries no expected value, deliberately: it asks *can the shape be
// computed*, never *is this hash right*. The second question belongs to a
// second implementation, and [Reconcile] is the only thing that answers it.
func BlobsAvailable() (bool, string) {
	// Two inputs, because they exercise different halves of 3.9 §1.3:
	// empty content must produce `sizes: []` — present and empty, never
	// absent or null — and non-empty content must produce one size per
	// chunk. A stack that got only one of these right is not in the shape.
	for _, probe := range []struct {
		what string
		data []byte
	}{
		{"empty content", nil},
		{"one chunk of content", []byte("file-bundle-corpus/blob-shape-probe")},
	} {
		blobEnt, _, err := content.BuildCanonical(probe.data)
		if err != nil {
			return false, fmt.Sprintf(
				"the kernel's canonical blob producer refused %s: %v", probe.what, err)
		}
		var decoded types.ContentBlobData
		if err := ecf.Decode(blobEnt.Data, &decoded); err != nil {
			return false, fmt.Sprintf("a canonical blob for %s did not decode: %v",
				probe.what, err)
		}
		// nil is the pre-3.9 shape and the failure this check exists for:
		// a blob whose `sizes` did not survive the round trip is not a v3.9
		// blob, whatever the struct declares.
		if decoded.Sizes == nil {
			return false, fmt.Sprintf(
				"EXTENSION-CONTENT v3.9 is not in the sibling kernel: a canonical blob "+
					"for %s round-tripped with no `sizes` member", probe.what)
		}
		if len(decoded.Sizes) != len(decoded.Chunks) {
			return false, fmt.Sprintf(
				"a canonical blob for %s carries %d size(s) for %d chunk(s), so §2.1's "+
					"one-size-per-chunk does not hold in this kernel",
				probe.what, len(decoded.Sizes), len(decoded.Chunks))
		}
	}
	return true, ""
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

	// ⭐ The blob labels. When the shape is available these are the REAL
	// canonical blob hashes and the absolute pins are computed from them;
	// otherwise they are placeholders and only the relations and refusals
	// are answered. **Relations and refusals read the same labels either
	// way**, which is what makes them invariant under the cutover — see
	// [placeholderBlob].
	b := Builder{Blob: map[string]hash.Hash{}}
	blobErr := map[string]error{}
	for _, c := range m.Blobs {
		if !haveBlobs {
			b.Blob[c.ID] = placeholderBlob(c.ID)
			continue
		}
		h, err := canonicalBlobHash(c)
		if err != nil {
			// A case that errored is FAILED, not pending: the shape is
			// available and we could not compute it, which is a finding
			// about this stack. The label still gets a placeholder so the
			// relations that do not involve blob values still answer.
			blobErr[c.ID] = err
			b.Blob[c.ID] = placeholderBlob(c.ID)
			continue
		}
		b.Blob[c.ID] = h
	}

	// Absolute pins: the blob hashes.
	for _, c := range m.Blobs {
		switch {
		case !haveBlobs:
			res.BlobHashes = append(res.BlobHashes, AbsoluteResult{
				ID: c.ID, Status: Pending, Note: why,
			})
		case blobErr[c.ID] != nil:
			res.BlobHashes = append(res.BlobHashes, AbsoluteResult{
				ID: c.ID, Status: Failed, Note: blobErr[c.ID].Error(),
			})
		default:
			res.BlobHashes = append(res.BlobHashes, AbsoluteResult{
				ID: c.ID, Status: Computed, Value: hexHash(b.Blob[c.ID]),
			})
		}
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

	// Absolute pins: the bundle names.
	//
	// ⛔ A name is emitted ONLY when every blob it rests on was really
	// computed. A bundle name over `file` entries contains blob hashes, so
	// a name built on even one placeholder is meaningless — and unlike a
	// relation it cannot be invariant under which hash fills a label. That
	// is the distinction [placeholderBlob] exists to state, and this is the
	// loop that would destroy it if it emitted a value here on a fallback.
	for _, c := range m.Bundles {
		switch {
		case !haveBlobs:
			res.BundleNames = append(res.BundleNames, AbsoluteResult{
				ID: c.ID, Status: Pending, Note: why,
			})
		case nameErr[c.ID] != nil:
			res.BundleNames = append(res.BundleNames, AbsoluteResult{
				ID: c.ID, Status: Failed, Note: nameErr[c.ID].Error(),
			})
		default:
			if bad := restsOnAPlaceholder(c, blobErr); bad != "" {
				res.BundleNames = append(res.BundleNames, AbsoluteResult{
					ID: c.ID, Status: Failed, Note: fmt.Sprintf(
						"rests on blob case %s, which did not compute: %v", bad, blobErr[bad]),
				})
				continue
			}
			res.BundleNames = append(res.BundleNames, AbsoluteResult{
				ID: c.ID, Status: Computed, Value: hexHash(names[c.ID]),
			})
		}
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

// notComparable classifies a pair of statuses that cannot be compared, and
// says whether that is a finding.
//
// ⭐ **`failed` and `pending` are different claims and only one of them is
// clean** — `WA-10b-1`, raised by `entity-apps` on 2026-12-10 after they
// perturbed their own side eleven ways and ran our `-reconcile` on the
// results. With deletion markers kept, their `B-with-history` could not be
// named, their side reported `failed`, and this tool printed
// `pending … entity-apps=failed` and then **"all comparable claims agreed"
// with exit 0.** Our own `Status` comment already said *"Failed means the
// computation errored, which is a finding"*, and the code put it in the
// same arm as the legitimate cutover wait.
//
// ⛔ That is an instrument that cannot say no, which is the failure mode
// this repository keeps paying for: a side that crashed had a run ending
// exactly like a complete one. Pending is a state the corpus is designed to
// sit in; failed is a defect in one of the two stacks.
func notComparable(idA, idB string, sa, sb Status) (string, bool) {
	bad := sa == Failed || sb == Failed
	if bad {
		return fmt.Sprintf("⛔ FAILED   %s=%s %s=%s — a computation errored; this is a "+
			"finding in one of the two stacks, not a wait", idA, sa, idB, sb), true
	}
	return fmt.Sprintf("pending  %s=%s %s=%s", idA, sa, idB, sb), false
}

// Reconcile compares two implementations' results. ⭐ This is where `agreed`
// is decided, and it takes TWO results files because that is the whole
// discipline: there is no function here that can mark a case agreed from one
// side's output.
//
// The bool it returns is the exit status: false when anything is a finding.
// **A `pending` case leaves it true** — the corpus is meant to sit in that
// state while a second implementation catches up. **A `failed` case makes
// it false**, per [notComparable].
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
			line, finding := notComparable(a.Implementation, bb.Implementation, ra.Status, rb.Status)
			lines = append(lines, fmt.Sprintf("%-28s %s", ra.ID, line))
			if finding {
				ok = false
			}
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
			line, finding := notComparable(a.Implementation, bb.Implementation, xa.Status, xb.Status)
			lines = append(lines, fmt.Sprintf("%-28s %s", xa.ID, line))
			if finding {
				ok = false
			}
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
			// A failed absolute pin is named individually rather than
			// folded into the count: a crash on a pin is the one error
			// here that cannot be corrected later, because a published
			// name invalidates every record that cited it.
			if ra.Status == Failed || rb.Status == Failed {
				line, _ := notComparable(a.Implementation, bb.Implementation, ra.Status, rb.Status)
				lines = append(lines, fmt.Sprintf("%-28s %s", ra.ID, line))
				ok = false
				continue
			}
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
