package corpus

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// corpus_test.go — the harness's own gates.
//
// ⚠ **None of these settles a single cross-implementation claim**, and that
// is not a weakness of the tests: the corpus is settled by a second stack's
// results file, which is what [Reconcile] takes two of. What these gates
// hold is that OUR side is computable, that it computes what the convention
// requires, and that the manifest has not quietly acquired an answer key.
//
// Tier: unit.

// TestTheManifestCarriesNoComputedValue is the discipline as a CHECK rather
// than as a paragraph.
//
// ⭐ **This is the one gate that protects the corpus's whole worth.** The
// manifest must carry case definitions and nothing an implementation
// derived, because a second stack handed an expected hash stops being an
// independent oracle and becomes a stack debugging until it matches — which
// is cohort consistency wearing convergence's clothes. Adding one
// `"expected"` field would destroy that, silently, in a diff that looks
// helpful.
//
// So: serialize the manifest and refuse anything that looks like a hash.
func TestTheManifestCarriesNoComputedValue(t *testing.T) {
	raw, err := json.Marshal(NewManifest())
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}

	// A wire hash is 33 bytes → 66 hex chars; a bare digest is 64. Catch
	// any run of 32+ hex characters, which no case definition has a reason
	// to contain.
	hexRun := regexp.MustCompile(`[0-9a-fA-F]{32,}`)
	if m := hexRun.FindAllString(string(raw), -1); len(m) > 0 {
		t.Errorf("the manifest contains %d hash-shaped string(s), i.e. an answer key: %v\n"+
			"A second implementation handed an expected value is no longer an independent "+
			"oracle. If one of these is a legitimate case input, narrow this gate "+
			"deliberately rather than deleting it.", len(m), m)
	}

	// And the word itself, since a field named for an answer is the shape
	// this goes wrong in.
	for _, banned := range []string{`"expected"`, `"want_hash"`, `"name_hex"`, `"value"`} {
		if strings.Contains(string(raw), banned) {
			t.Errorf("the manifest carries a %s field", banned)
		}
	}
}

// TestOurSideComputesWhatTheConventionRequires runs this stack's results and
// asserts every relation and every refusal holds.
//
// A relation that does not hold here is a defect in our naming function or
// in our reading of the convention — found before a second stack has to
// find it for us, which is the cheap order.
func TestOurSideComputesWhatTheConventionRequires(t *testing.T) {
	res, err := Compute("entity-workbench-go")
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}

	if len(res.Relations) == 0 || len(res.Refusals) == 0 {
		t.Fatal("the corpus computed no relations or no refusals; this test measured nothing")
	}

	for _, r := range res.Relations {
		if r.Status != Computed {
			t.Errorf("relation %s did not compute (%s): %s", r.ID, r.Status, r.Note)
			continue
		}
		if !r.Holds() {
			t.Errorf("relation %s: we computed equal=%v, the convention requires %v",
				r.ID, r.Equal, r.Want)
		}
	}

	for _, x := range res.Refusals {
		if x.Status != Computed {
			t.Errorf("refusal %s did not compute (%s): %s", x.ID, x.Status, x.Note)
			continue
		}
		if !x.Holds() {
			t.Errorf("refusal %s: we named %v, the convention requires every one of %v",
				x.ID, x.Got, x.Want)
		}
	}
}

// TestAbsolutePinsArePendingAndSayWhy holds the honest-reporting line: the
// absolute half of this corpus is NOT computed, and must say so rather than
// report an empty pass.
//
// ⛔ When v3.9 lands this test is the one that should fail, and its failure
// is the signal to compute. It is written to fail loudly in that direction
// rather than to be edited away: if a pin is suddenly computable, the note
// explaining why it was not becomes a lie.
func TestAbsolutePinsArePendingAndSayWhy(t *testing.T) {
	res, err := Compute("entity-workbench-go")
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}

	available, why := BlobsAvailable()
	all := append(append([]AbsoluteResult{}, res.BlobHashes...), res.BundleNames...)
	if len(all) == 0 {
		t.Fatal("no absolute pins at all; the corpus is not shaped to carry them")
	}

	for _, a := range all {
		switch {
		case available && a.Status != Computed:
			t.Errorf("pin %s is %s although the v3.9 shape is available", a.ID, a.Status)
		case !available && a.Status != Pending:
			t.Errorf("pin %s is %s; with no v3.9 shape it must be pending — a computed value "+
				"here is pinned in the pre-cutover shape and will be computed twice",
				a.ID, a.Status)
		case !available && a.Note == "":
			t.Errorf("pin %s is pending with no reason; a pending pin that does not say why "+
				"reads as an oversight and gets filled in by somebody", a.ID)
		}
	}

	if !available && !strings.Contains(why, "sizes") {
		t.Errorf("the pending reason does not name the missing field: %q", why)
	}
}

// TestAnAbsoluteValueIsSpelledWithItsFormatByte pins the NOTATION of every
// absolute pin, which is `WA-10b-2`.
//
// ⭐ **Why notation gets its own gate.** A side writing the bare 64-digit
// digest instead of the 66-digit `[format byte || digest]` would MISMATCH
// on all 24 pins **while computing every hash identically** — the most
// expensive kind of disagreement, because it reads as one about content.
// entity-apps asked us to state the spelling in the manifest before the
// first pin was ever compared, and this is the check behind that sentence.
//
// The `00` prefix is SHA-256's format byte, confirmed against a third
// party rather than asserted: `entity-core-go`'s own EXTENSION-CONTENT 3.9
// §3.6.5 vectors are 66 digits beginning `00`, and four of this corpus's
// inputs are the same inputs as theirs.
func TestAnAbsoluteValueIsSpelledWithItsFormatByte(t *testing.T) {
	available, _ := BlobsAvailable()
	if !available {
		t.Skip("the v3.9 shape is not in this kernel, so no pin carries a value")
	}
	res, err := Compute("entity-workbench-go")
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	pins := append(append([]AbsoluteResult{}, res.BlobHashes...), res.BundleNames...)
	if len(pins) == 0 {
		t.Fatal("no absolute pins at all, so this gate measures nothing")
	}
	seen := 0
	for _, p := range pins {
		if p.Status != Computed {
			continue
		}
		seen++
		if len(p.Value) != 66 {
			t.Errorf("pin %s has a %d-digit value %q, want 66 — a bare digest is 64, and "+
				"that difference mismatches every pin while every hash is right",
				p.ID, len(p.Value), p.Value)
			continue
		}
		if p.Value[:2] != "00" {
			t.Errorf("pin %s begins %q, want the SHA-256 format byte \"00\"",
				p.ID, p.Value[:2])
		}
	}
	if seen == 0 {
		t.Error("every pin was skipped, so this gate went green without reading a value")
	}
}

// TestSeededBytesIsReproducibleAndSpecified pins the byte source, which is
// the one input two stacks must reproduce without sharing code.
func TestSeededBytesIsReproducibleAndSpecified(t *testing.T) {
	a := SeededBytes("file-bundle-corpus/v1", 100)
	b := SeededBytes("file-bundle-corpus/v1", 100)
	if string(a) != string(b) {
		t.Fatal("SeededBytes is not deterministic")
	}
	if len(a) != 100 {
		t.Fatalf("got %d bytes, want 100", len(a))
	}

	// A different seed gives a different stream, or the seed is not part of
	// the case's identity.
	if string(SeededBytes("other", 100)) == string(a) {
		t.Error("two seeds produced one stream")
	}

	// A prefix property: the first n bytes of a longer draw equal an
	// n-byte draw. Without it, a stack that generates in one pass and one
	// that generates in blocks disagree.
	long := SeededBytes("file-bundle-corpus/v1", 200)
	if string(long[:100]) != string(a) {
		t.Error("SeededBytes is not prefix-stable: a 200-byte draw does not start with the " +
			"100-byte draw, so two stacks generating in different block sizes disagree")
	}

	// Not all zero, which would make the "random" cases duplicates of the
	// all-zero ones and silently delete half the boundary set.
	var nonzero bool
	for _, c := range a {
		if c != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		t.Error("SeededBytes produced all zeros")
	}
}

// TestEveryCaseIsReachableAndNamed guards the case list itself: ids unique,
// relations pointing at cases that exist, every case explained.
func TestEveryCaseIsReachableAndNamed(t *testing.T) {
	m := NewManifest()

	ids := map[string]string{}
	add := func(kind, id string) {
		if prev, dup := ids[id]; dup {
			t.Errorf("duplicate case id %q (%s and %s)", id, prev, kind)
		}
		ids[id] = kind
	}
	for _, c := range m.Blobs {
		add("blob", c.ID)
		if c.Why == "" {
			t.Errorf("blob case %s has no `why`; a boundary nobody can explain is a boundary "+
				"somebody deletes", c.ID)
		}
	}
	bundles := map[string]bool{}
	for _, c := range m.Bundles {
		add("bundle", c.ID)
		bundles[c.ID] = true
		if c.Why == "" {
			t.Errorf("bundle case %s has no `why`", c.ID)
		}
	}
	for _, c := range m.Refusals {
		add("refusal", c.ID)
		if len(c.Expect) == 0 {
			t.Errorf("refusal case %s expects no violation, so it asserts nothing", c.ID)
		}
	}
	for _, r := range m.Relations {
		add("relation", r.ID)
		if !bundles[r.Left] {
			t.Errorf("relation %s points at unknown left case %q", r.ID, r.Left)
		}
		if !bundles[r.Right] {
			t.Errorf("relation %s points at unknown right case %q", r.ID, r.Right)
		}
		if r.Row == "" {
			t.Errorf("relation %s names no §9 row", r.ID)
		}
	}

	// Every bundle case should be referenced by a relation, or it is a
	// fixture nothing asserts anything about. B-T1 and B-empty are the
	// deliberate exceptions: they carry ABSOLUTE pins, which is why they
	// exist and why they have no relation.
	referenced := map[string]bool{}
	for _, r := range m.Relations {
		referenced[r.Left] = true
		referenced[r.Right] = true
	}
	for _, c := range m.Bundles {
		if c.ID == "B-T1" || c.ID == "B-empty" || c.ID == "B-both-spellings" {
			continue
		}
		if !referenced[c.ID] {
			t.Errorf("bundle case %s is in no relation and carries no absolute claim, so "+
				"nothing in the corpus asserts anything about it", c.ID)
		}
	}
}

// TestReconcileNeedsTwoSidesAndRefusesAgreedAndWrong covers the comparison
// itself, including the case that would otherwise be the corpus's blind
// spot: **two implementations agreeing on the wrong answer.**
func TestReconcileNeedsTwoSidesAndRefusesAgreedAndWrong(t *testing.T) {
	ours, err := Compute("go")
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}

	t.Run("a side against itself agrees", func(t *testing.T) {
		theirs := ours
		theirs.Implementation = "rust"
		lines, ok := Reconcile(ours, theirs)
		if !ok {
			t.Errorf("identical sides did not reconcile:\n%s", strings.Join(lines, "\n"))
		}
		if len(lines) == 0 {
			t.Error("Reconcile produced no report")
		}
	})

	t.Run("a mismatch is reported and publishes both", func(t *testing.T) {
		theirs := ours
		theirs.Implementation = "rust"
		theirs.Relations = append([]RelationResult{}, ours.Relations...)
		theirs.Relations[0].Equal = !theirs.Relations[0].Equal
		lines, ok := Reconcile(ours, theirs)
		if ok {
			t.Error("a disagreement reconciled clean")
		}
		joined := strings.Join(lines, "\n")
		if !strings.Contains(joined, "MISMATCH") {
			t.Errorf("no mismatch reported:\n%s", joined)
		}
		if !strings.Contains(joined, "neither is named right") {
			t.Errorf("the report names a winner, which it must not:\n%s", joined)
		}
	})

	t.Run("agreed and WRONG is caught", func(t *testing.T) {
		// Both sides compute the same value, and it is not what the
		// convention requires. Two bugs that cancel is the exact shape
		// that made six corridor gates pass across two implementations
		// last week, so this corpus must not be able to bless it.
		a, b := ours, ours
		b.Implementation = "rust"
		a.Relations = append([]RelationResult{}, ours.Relations...)
		b.Relations = append([]RelationResult{}, ours.Relations...)
		a.Relations[0].Equal = !a.Relations[0].Want
		b.Relations[0].Equal = !b.Relations[0].Want
		lines, ok := Reconcile(a, b)
		if ok {
			t.Error("two implementations agreeing on the WRONG answer reconciled clean — " +
				"then this corpus blesses a cohort-wide bug")
		}
		if !strings.Contains(strings.Join(lines, "\n"), "AGREED AND WRONG") {
			t.Errorf("the report does not call it out:\n%s", strings.Join(lines, "\n"))
		}
	})

	t.Run("one side missing is pending, not agreed", func(t *testing.T) {
		theirs := Results{Corpus: ours.Corpus, Version: ours.Version,
			BlobShape: ours.BlobShape, Implementation: "rust"}
		lines, ok := Reconcile(ours, theirs)
		if ok {
			t.Error("a one-sided corpus reconciled clean")
		}
		if !strings.Contains(strings.Join(lines, "\n"), "pending") {
			t.Errorf("a missing side is not reported as pending:\n%s", strings.Join(lines, "\n"))
		}
	})

	// ⭐ WA-10b-1, raised by entity-apps on 2026-12-10 against this exact
	// code: `failed` and `pending` shared an arm, so a side whose
	// computation ERRORED produced a run that ended like a complete one —
	// "all comparable claims agreed", exit 0. Our own Status comment
	// already said failure "is a finding".
	//
	// Both arms are asserted, because the fix is the DISTINCTION and not
	// the refusal: a version that refused both would break the corpus's
	// ability to wait for a second implementation, which is the state it
	// is designed to sit in.
	t.Run("a failed side is a finding and a pending side is not", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			status     Status
			wantOK     bool
			wantReport string
		}{
			{"failed", Failed, false, "FAILED"},
			{"pending", Pending, true, "pending"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				theirs := ours
				theirs.Implementation = "entity-apps"
				// Copied, not aliased: Results holds slices, and mutating
				// a shared backing array would silently perturb `ours`
				// and make the other subtest meaningless.
				theirs.Relations = append([]RelationResult{}, ours.Relations...)
				if len(theirs.Relations) == 0 {
					t.Skip("no relations to perturb")
				}
				theirs.Relations[0].Status = tc.status
				theirs.Relations[0].Note = "simulated"

				lines, ok := Reconcile(ours, theirs)
				report := strings.Join(lines, "\n")
				if ok != tc.wantOK {
					t.Errorf("a %s side reconciled ok=%v, want %v — pending is a wait and "+
						"failed is a defect in one of the two stacks; a tool that cannot "+
						"tell them apart cannot say no", tc.status, ok, tc.wantOK)
				}
				if !strings.Contains(report, tc.wantReport) {
					t.Errorf("the report does not name it %q:\n%s", tc.wantReport, report)
				}
			})
		}
	})

	t.Run("a different blob shape is not comparable", func(t *testing.T) {
		theirs := ours
		theirs.Implementation = "rust"
		theirs.BlobShape = "EXTENSION-CONTENT v3.8"
		lines, ok := Reconcile(ours, theirs)
		if ok {
			t.Error("results from two different blob shapes were compared")
		}
		if !strings.Contains(strings.Join(lines, "\n"), "not comparable") {
			t.Errorf("the refusal does not say why:\n%s", strings.Join(lines, "\n"))
		}
	})
}

// TestTheCommittedManifestIsCurrent is the staleness gate for
// `corpus.json`, which is checked in beside this package so another
// language's implementation can read the corpus without running Go.
//
// ⛔ **A generated artifact committed next to its generator goes stale
// silently**, and this one going stale is worse than most: a second stack
// would compute a corpus we no longer define, and the mismatch would look
// like a naming disagreement. So the file is a check, not a convenience.
//
// If this fails, regenerate rather than edit:
//
//	go run ./entitysdk/filebundle/cmd/bundle-corpus -manifest \
//	    entitysdk/filebundle/internal/corpus/corpus.json
func TestTheCommittedManifestIsCurrent(t *testing.T) {
	const path = "corpus.json"

	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v — it is committed on purpose, so a counterpart can read the "+
			"corpus without running Go: %v", path, err, err)
	}

	fresh, err := json.MarshalIndent(NewManifest(), "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	fresh = append(fresh, '\n')

	if !bytes.Equal(onDisk, fresh) {
		t.Errorf("%s is stale: the case list in this package no longer matches the committed "+
			"manifest a counterpart reads. Regenerate it:\n"+
			"  go run ./entitysdk/filebundle/cmd/bundle-corpus -manifest "+
			"entitysdk/filebundle/internal/corpus/%s\n"+
			"(on disk %d bytes, fresh %d)", path, path, len(onDisk), len(fresh))
	}
}
