package filesplane

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
)

// Tier: unit (TESTING-STRATEGY §1) — pure functions and one CBOR
// round-trip. No store, no peer, no filesystem.

// TestFolderRecordPreservesAnUnwrittenMergeRule is the regression arm
// for a data loss this tree had not shipped yet, and it is the reason
// `FolderData.Merge` exists at all.
//
// `ecf.Decode` ignores unknown CBOR keys. So before the field existed, a
// folder record carrying F-13's `merge` — written by another of the
// person's devices and arriving through the pull that F-11 keeps the
// folder current with — would decode into a `{label}`-only struct, and
// any decode-modify-encode of it (a relabel is the obvious one) would
// re-encode WITHOUT the rule, silently deleting a setting the person
// made elsewhere, and report success.
//
// ⛔ It asserts on the re-encoded BYTES, not on the struct. A test that
// only checked `got.Merge != nil` would pass with an encoder that
// dropped the field on the way out, which is the half that loses data.
func TestFolderRecordPreservesAnUnwrittenMergeRule(t *testing.T) {
	// A record as another host would write it: a rule this tree never
	// produces, because nothing here writes one.
	foreign := FolderData{
		Label: "Photos",
		Merge: &MergeRule{Strategy: MergeStrategyKeepBoth, DeletionResolution: DeletionWins},
	}
	ent, err := foreign.ToEntity()
	if err != nil {
		t.Fatalf("encode the counterpart's record: %v", err)
	}

	got, err := FolderDataFromEntity(ent)
	if err != nil {
		t.Fatalf("decode the counterpart's record: %v", err)
	}
	if got.Merge == nil {
		t.Fatal("the rule did not survive the decode — a relabel would delete it")
	}
	if *got.Merge != *foreign.Merge {
		t.Errorf("rule decoded as %+v, want %+v", *got.Merge, *foreign.Merge)
	}

	// The modify-and-write-back half: change only the label, the way a
	// relabel verb would, and the rule must still be on the wire.
	got.Label = "Pictures"
	back, err := got.ToEntity()
	if err != nil {
		t.Fatalf("re-encode after a relabel: %v", err)
	}
	var onTheWire map[string]cbor.RawMessage
	if err := ecf.Decode(back.Data, &onTheWire); err != nil {
		t.Fatalf("decode the re-encoded record as a map: %v", err)
	}
	if _, ok := onTheWire["merge"]; !ok {
		t.Errorf("`merge` is absent from the re-encoded record (keys present: %v) — "+
			"a relabel on this device would delete the rule set on another", keysOf(onTheWire))
	}
}

// TestFolderRecordOmitsAnAbsentMergeRule is the other side of F-13's
// record rule and it is not symmetry for its own sake: *"a host writes
// `merge` only by the person's act, and never writes it to restate the
// default. An explicit default and an absent one are two different
// records of one folder"* (F-10 pins the record). A `merge` key
// appearing on every folder we mint would be a cross-peer byte
// difference against a conformant host.
func TestFolderRecordOmitsAnAbsentMergeRule(t *testing.T) {
	ent, err := FolderData{Label: "Notes"}.ToEntity()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	var onTheWire map[string]cbor.RawMessage
	if err := ecf.Decode(ent.Data, &onTheWire); err != nil {
		t.Fatalf("decode as a map: %v", err)
	}
	if _, ok := onTheWire["merge"]; ok {
		t.Error("a folder minted here carries a `merge` key; F-13 says an absent rule stays absent")
	}
	if len(onTheWire) != 1 {
		t.Errorf("record has %d keys (%v), want exactly `label`", len(onTheWire), keysOf(onTheWire))
	}
}

func keysOf(m map[string]cbor.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestMergeRuleValidateRefusesTheExcludedValues pins F-13's narrowing.
// Each excluded value is a specific way a person's edit is lost, so the
// cases carry the reason — a future reader tempted to widen the set has
// to argue with the reason rather than with a list.
func TestMergeRuleValidateRefusesTheExcludedValues(t *testing.T) {
	ok := []MergeRule{
		{Strategy: MergeStrategyThreeWay},
		{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionPreserveOnConflict},
		{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionWins},
		{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionThreeWayFallthrough},
		{Strategy: MergeStrategyKeepBoth},
		{Strategy: MergeStrategyManual},
	}
	for _, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", r, err)
		}
	}

	bad := []struct {
		rule MergeRule
		why  string
	}{
		{MergeRule{}, "an empty strategy is not the default; absence is at the FIELD, not inside the record"},
		{MergeRule{Strategy: "source-wins"}, "picks the winner by hash under a deterministic merge order"},
		{MergeRule{Strategy: "target-wins"}, "same, from the other side"},
		{MergeRule{Strategy: "lww"}, "degrades to a conflict anyway"},
		{MergeRule{Strategy: "handler"}, "names code at a path on one peer"},
		{MergeRule{Strategy: "three_way"}, "a near-miss spelling is not the value"},
		{MergeRule{Strategy: MergeStrategyThreeWay, DeletionResolution: "deterministic"}, "picks by hash"},
		{MergeRule{Strategy: MergeStrategyThreeWay, DeletionResolution: "keep"}, "unknown"},
	}
	for _, c := range bad {
		if err := c.rule.Validate(); err == nil {
			t.Errorf("Validate(%+v) = nil, want an error — %s", c.rule, c.why)
		}
	}
}

// TestRuleOfNeverConsultsAHostPreference pins the half of F-13 that is
// easiest to break by being helpful: *"the default is a constant of this
// convention, never a host's setting."*
func TestRuleOfNeverConsultsAHostPreference(t *testing.T) {
	if got, want := RuleOf(FolderData{Label: "x"}), DefaultMergeRule(); got != want {
		t.Errorf("RuleOf(no rule) = %+v, want the convention default %+v", got, want)
	}
	// DRAFT 6 moved the strategy half and left the deletion half alone.
	// Pinned as two separate checks on purpose: Q6 moved one of them, and
	// a single combined assertion would not say which.
	if got := DefaultMergeRule(); got.Strategy != MergeStrategyKeepBoth {
		t.Errorf("the convention default's STRATEGY is %q, want %q — DRAFT 6 closed Q6 by "+
			"ruling keep-both the default (F-13)", got.Strategy, MergeStrategyKeepBoth)
	}
	if got := DefaultMergeRule(); got.DeletionResolution != DeletionPreserveOnConflict {
		t.Errorf("the convention default's DELETION half is %q, want %q — DRAFT 6 did not "+
			"move this one", got.DeletionResolution, DeletionPreserveOnConflict)
	}
	explicit := FolderData{Label: "x", Merge: &MergeRule{Strategy: MergeStrategyKeepBoth}}
	if got := RuleOf(explicit); got.Strategy != MergeStrategyKeepBoth {
		t.Errorf("RuleOf(explicit) = %+v, want the record's own strategy", got)
	}
	// An absent deletion_resolution inside a written rule fills from the
	// convention, not from the strategy and not from a host.
	if got := RuleOf(explicit); got.DeletionResolution != DeletionPreserveOnConflict {
		t.Errorf("RuleOf filled deletion_resolution as %q, want %q",
			got.DeletionResolution, DeletionPreserveOnConflict)
	}
}

// TestAgreedMergeRule drives F-13's compare-before-merge, including
// the reading this tree made where the rule's text is open: an absent
// `merge` and an explicitly-written default are two different RECORDS
// and the same RULE, so they AGREE.
//
// That reading matters in the direction that is not obvious. Comparing
// records instead would send two devices that agree completely into a
// conflict entity on every collision, which is a worse outcome than the
// one F-13 is protecting against, and it would look like the rule
// working.
func TestAgreedMergeRule(t *testing.T) {
	fallthroughCfg := MergeRule{
		Strategy:           MergeStrategyThreeWay,
		DeletionResolution: DeletionThreeWayFallthrough,
	}

	cases := []struct {
		name         string
		ours, theirs MergeRule
		want         MergeRule
		wantAgreed   bool
	}{
		{
			name:   "both absent — the convention default, on both sides",
			ours:   RuleOf(FolderData{}),
			theirs: RuleOf(FolderData{}),
			want:   DefaultMergeRule(), wantAgreed: true,
		},
		{
			// DRAFT 6: the default a person's other device might have
			// written out in full is `keep-both` + `preserve-on-conflict`.
			name:   "absent against an explicitly written default — the same rule",
			ours:   RuleOf(FolderData{}),
			theirs: RuleOf(FolderData{Merge: &MergeRule{Strategy: MergeStrategyKeepBoth, DeletionResolution: DeletionPreserveOnConflict}}),
			want:   DefaultMergeRule(), wantAgreed: true,
		},
		{
			name:   "absent against an explicit strategy with no deletion half",
			ours:   RuleOf(FolderData{}),
			theirs: RuleOf(FolderData{Merge: &MergeRule{Strategy: MergeStrategyKeepBoth}}),
			want:   DefaultMergeRule(), wantAgreed: true,
		},
		{
			name:   "the person set deletion-wins on both devices",
			ours:   MergeRule{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionWins},
			theirs: MergeRule{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionWins},
			want:   MergeRule{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionWins}, wantAgreed: true,
		},
		{
			name:   "a rule in flux — the round that carries the change resolves nothing",
			ours:   MergeRule{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionWins},
			theirs: DefaultMergeRule(),
			want:   fallthroughCfg, wantAgreed: false,
		},
		{
			// ⚠ The differing strategy here used to be `keep-both`, which
			// DRAFT 6 made the default — so after the move this case was
			// asserting that a folder agreeing with the convention
			// disagrees. `three-way` is now the one a person sets.
			name:   "their strategy differs",
			ours:   DefaultMergeRule(),
			theirs: MergeRule{Strategy: MergeStrategyThreeWay},
			want:   fallthroughCfg, wantAgreed: false,
		},
		{
			name:   "a value this host does not know",
			ours:   DefaultMergeRule(),
			theirs: MergeRule{Strategy: "quantum-merge"},
			want:   fallthroughCfg, wantAgreed: false,
		},
		{
			name:   "a value this convention EXCLUDES, arriving from a host that allows it",
			ours:   DefaultMergeRule(),
			theirs: MergeRule{Strategy: "source-wins"},
			want:   fallthroughCfg, wantAgreed: false,
		},
		{
			name:   "both sides carry the same EXCLUDED value — still not resolved under it",
			ours:   MergeRule{Strategy: "source-wins"},
			theirs: MergeRule{Strategy: "source-wins"},
			want:   fallthroughCfg, wantAgreed: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, agreed := AgreedMergeRule(c.ours, c.theirs)
			if cfg != c.want || agreed != c.wantAgreed {
				t.Errorf("AgreedMergeRule(%+v, %+v) = %+v, %v; want %+v, %v",
					c.ours, c.theirs, cfg, agreed, c.want, c.wantAgreed)
			}
		})
	}
}

// TestAgreedMergeRuleIsSymmetric is the property the whole rule rests
// on: both devices compute the same answer from the same two records,
// which is what makes them converge in ONE round. An asymmetry here
// would be invisible in every single-sided test and would show up as two
// devices that never agree.
func TestAgreedMergeRuleIsSymmetric(t *testing.T) {
	rules := []MergeRule{
		DefaultMergeRule(),
		{Strategy: MergeStrategyThreeWay},
		{Strategy: MergeStrategyThreeWay, DeletionResolution: DeletionWins},
		{Strategy: MergeStrategyKeepBoth},
		{Strategy: MergeStrategyManual, DeletionResolution: DeletionThreeWayFallthrough},
		{Strategy: "source-wins"},
		{Strategy: "whatever-a-future-host-invents"},
		{},
	}
	for _, a := range rules {
		for _, b := range rules {
			cfgAB, agreedAB := AgreedMergeRule(a, b)
			cfgBA, agreedBA := AgreedMergeRule(b, a)
			if cfgAB != cfgBA || agreedAB != agreedBA {
				t.Errorf("asymmetric for %+v / %+v: (%+v,%v) one way, (%+v,%v) the other",
					a, b, cfgAB, agreedAB, cfgBA, agreedBA)
			}
		}
	}
}

// TestNothingHereWritesAMergeRule is a structural guard, not a
// behavioural one, and it is the enforcement point for the sequencing
// constraint F-13 does not state: the rule is only safe when BOTH hosts
// implement the comparison, and nothing lets a host detect whether its
// counterpart does. A host that writes `merge` while its counterpart
// ignores F-13 gets exactly the divergence the rule exists to prevent —
// this side sets the fallthrough and waits, that side resolves under its
// own config.
//
// ⛔ When a second host implements F-13's comparison, this test is what
// you delete, and deleting it is the decision. It is not a test that
// "went stale".
// ⚠ It walks the WHOLE repository, not this package. A writer would
// naturally live in `workbench/` or `shellcmd/`, so a package-local scan
// would report clean from the one directory the writer is not in — AP110
// in its most ordinary form.
func TestNothingHereWritesAMergeRule(t *testing.T) {
	writers, scanned := writersOfMergeField(t, filepath.Join("..", ".."))
	if scanned == 0 {
		t.Fatal("scanned no files — the guard would pass vacuously, which is worse than failing")
	}
	if len(writers) > 0 {
		t.Errorf("%d file(s) construct a filesplane.FolderData with Merge set: %v.\n"+
			"F-13 is only safe once a SECOND host compares rules too, and nothing lets a host "+
			"detect whether its counterpart does: a host that writes `merge` against one that "+
			"ignores F-13 gets the divergence the rule exists to prevent. Until then this tree "+
			"reads, preserves and honours a rule and writes none.\n"+
			"If a ruling has changed that, delete this test deliberately and say so in the "+
			"commit — do not relax it.", len(writers), writers)
	}
	t.Logf("scanned %d non-test .go files; no writer of FolderData.Merge", scanned)
}

// writersOfMergeField parses every non-test .go file under root and
// returns the positions of composite literals of type `FolderData` or
// `filesplane.FolderData` that set a `Merge` key.
//
// A textual grep for `Merge:` would hit this repo's several unrelated
// `Merge` fields and every comment; keying on the literal's TYPE is what
// makes the guard specific enough to be worth having.
func writersOfMergeField(t *testing.T, root string) (writers []string, scanned int) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".test-logs", "node_modules", "bin", "avalonia":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(fset, p, nil, 0)
		if perr != nil {
			// A file this repo cannot parse is a build failure the
			// ordinary suite reports; it is not this guard's to shadow.
			t.Logf("skipped unparseable %s: %v", p, perr)
			return nil
		}
		scanned++
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if !isFolderDataType(lit.Type) {
				return true
			}
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if ident, ok := kv.Key.(*ast.Ident); ok && ident.Name == "Merge" {
					writers = append(writers, fset.Position(kv.Pos()).String())
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return writers, scanned
}

func isFolderDataType(e ast.Expr) bool {
	switch typ := e.(type) {
	case *ast.Ident: // in-package: FolderData{...}
		return typ.Name == "FolderData"
	case *ast.SelectorExpr: // elsewhere: filesplane.FolderData{...}
		pkg, ok := typ.X.(*ast.Ident)
		return ok && pkg.Name == "filesplane" && typ.Sel.Name == "FolderData"
	}
	return false
}
