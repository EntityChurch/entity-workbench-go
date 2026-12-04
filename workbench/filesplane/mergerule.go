package filesplane

import (
	"errors"
	"fmt"
)

// F-13's record and its vocabulary.
//
// # Why the rule is on the folder and not on this peer
//
// `EXTENSION-REVISION` §7.2 promises that two peers merging the same
// inputs produce the same version, and that promise holds only while
// they run the same merge. Its `merge-config` lives in **each peer's
// own namespace** (§2.3), so nothing in the substrate makes two of a
// person's devices hold the same one. A folder on several devices has
// several writers that must converge, which makes it a `shared`
// subject — and a `shared` subject's rule is the subject's, never the
// reader's. So the rule is a field of the folder record, which already
// travels with the folder (F-1).
//
// ⛔ **The default is a constant of the convention, never a host's
// setting.** [DefaultMergeRule] is that constant. A host that fills an
// absent rule from its own preference is the exact defect F-13 removes:
// two devices would each fill it differently and neither would be
// wrong locally.
const (
	// MergeRuleType is the rule's type tag. Like [FolderType] it is a
	// CONVENTION type and not ours to respell.
	MergeRuleType = "app/files/merge-rule"

	// MergeStrategyThreeWay resolves edit-against-edit from the common
	// ancestor. It was half of the convention default until DRAFT 6 and
	// is now what a person sets who wants it, plus the strategy half of
	// [FallbackMergeRule].
	MergeStrategyThreeWay = "three-way"
	// MergeStrategyKeepBoth keeps both sides of an edit collision, and
	// since DRAFT 6 it is half of the convention default.
	//
	// ⭐ **Q6 is closed and it was ruled yes**: what people expect of file
	// sync is two files rather than a chosen winner, and `three-way`
	// cannot merge two file records whose bytes both changed anyway —
	// `content` and `size` collide, so the path keeps whichever side
	// sorts first by hash and the losing change becomes a conflict
	// entity on the merging peer alone. See [DefaultMergeRule].
	MergeStrategyKeepBoth = "keep-both"
	// MergeStrategyManual leaves an edit collision for the person.
	MergeStrategyManual = "manual"

	// DeletionPreserveOnConflict keeps the edit when one side deleted
	// and the other edited. The convention default.
	DeletionPreserveOnConflict = "preserve-on-conflict"
	// DeletionWins unbinds the path when one side deleted and the
	// other edited.
	DeletionWins = "deletion-wins"
	// DeletionThreeWayFallthrough sends a delete-against-edit
	// collision to the three-way merge, which reports it as a conflict
	// entity rather than resolving it. It is what [AgreedMergeRule]
	// falls back to, because a reported collision is recoverable and a
	// guessed resolution is not.
	DeletionThreeWayFallthrough = "three-way-fallthrough"
)

// ErrInvalidMergeRule is the sentinel for a rule this convention does
// not admit.
var ErrInvalidMergeRule = errors.New("filesplane: invalid merge rule")

// MergeRule is F-13's `app/files/merge-rule`: how a folder resolves the
// two collisions a kept-current folder can have.
//
// ⚠ **Nothing in this tree writes one yet, and that is deliberate** —
// see [AgreedMergeRule] for the reason. The type exists so that a
// rule written by another of the person's devices SURVIVES a read and a
// re-write here, which it would not if [FolderData] had no field for
// it: `ecf.Decode` ignores unknown CBOR keys, so a decode-modify-encode
// of a record carrying `merge` would have silently deleted the person's
// rule and reported success.
type MergeRule struct {
	// Strategy resolves edit against edit.
	Strategy string `cbor:"strategy"`
	// DeletionResolution resolves delete against edit. Absent means
	// [DeletionPreserveOnConflict] — and absent is NOT the same record
	// as the value written out (F-10 pins the record), so this stays
	// omitempty and [Effective] is what callers reason with.
	DeletionResolution string `cbor:"deletion_resolution,omitempty"`
}

// DefaultMergeRule is the convention's constant for a folder with no
// `merge` field: **`keep-both` with `preserve-on-conflict`** (F-13 as of
// `PROPOSAL-APP-CONVENTION-FILES` DRAFT 6, closing Q6).
//
// ⭐ **It moved from `three-way` on 2026-11-19, and the two halves of the
// move are worth keeping apart.** `preserve-on-conflict` (a delete
// against an edit keeps the edit, with no conflict entity) is unchanged.
// The strategy half changed because `three-way` cannot merge two file
// records whose bytes both changed — `content` and `size` collide — so
// under a `deterministic` merge order it keeps whichever side sorts first
// by hash and leaves the other in a conflict entity **on the merging peer
// alone**, from where a version that looks settled travels to the other
// device. `keep-both` keeps both changes as tree content, so the version
// that records the collision is settled and travels as what it is. The
// consequence DRAFT 6 draws from the pair: **a folder on the default rule
// never holds an open conflict.** A person who wants to be asked sets
// `manual`; a person who wants three-way sets `three-way`.
//
// ⚠ **This repo's standing objection to keep-both-as-default was about a
// different road, and it was MEASURED before this constant moved.**
// `SYNC-LIMITS-AND-FAILURE-MODES.md` §5 argues that a sibling copy
// written only at a one-way reader sits at a path the folder's owner
// never sees, so the two peers diverge permanently and silently. That
// argument holds for the *delivery* road it was written about and does
// **not** hold here:
// `TestFilesFolderPull_TwoPeer_KeepBoth/one way` drives exactly that
// topology through the kernel's `pull` and measures the reader's path
// following the owner's v2 → v3 → v4 while the reader's own edit stays
// beside it under one stable kept-copy name, with no conflict entity and
// no accumulation. The property that makes it converge is §2.3's, not
// F-13's: the kept copy holds the **merging** device's own change and the
// path takes the side that arrived.
//
// ⛔ The two roads still answer to two different fields — this one, and
// `workbench.FolderData.Conflict` on the delivery road (a different type
// of the same name, in the parent package) — which is routed, not
// resolved here.
func DefaultMergeRule() MergeRule {
	return MergeRule{
		Strategy:           MergeStrategyKeepBoth,
		DeletionResolution: DeletionPreserveOnConflict,
	}
}

// Validate refuses a rule F-13 excludes, naming the reason rather than
// only the value — each exclusion is a specific way a person's edit
// gets lost, and a bare "invalid" sends the reader to the spec to find
// out which.
//
// The exclusions are not stylistic. Under the `deterministic` merge
// order F-13 requires, `source-wins` and `target-wins` choose the
// winning side **by hash**, so a person's edit is discarded by byte
// order. `lww` degrades to a conflict anyway. `handler` names code at a
// path on ONE peer, which another of the person's peers need not have —
// so it is a rule that cannot travel with the folder it is written on.
func (r MergeRule) Validate() error {
	switch r.Strategy {
	case MergeStrategyThreeWay, MergeStrategyKeepBoth, MergeStrategyManual:
	case "":
		return fmt.Errorf("%w: strategy is required", ErrInvalidMergeRule)
	case "source-wins", "target-wins":
		return fmt.Errorf("%w: strategy %q picks the winner by hash under a deterministic "+
			"merge order, which discards a person's edit by byte order", ErrInvalidMergeRule, r.Strategy)
	case "lww":
		return fmt.Errorf("%w: strategy %q degrades to a conflict anyway", ErrInvalidMergeRule, r.Strategy)
	case "handler":
		return fmt.Errorf("%w: strategy %q names code at a path on one peer, which another of "+
			"the person's peers need not have", ErrInvalidMergeRule, r.Strategy)
	default:
		return fmt.Errorf("%w: unknown strategy %q", ErrInvalidMergeRule, r.Strategy)
	}
	switch r.DeletionResolution {
	case "", DeletionPreserveOnConflict, DeletionWins, DeletionThreeWayFallthrough:
	case "deterministic":
		return fmt.Errorf("%w: deletion_resolution %q picks the winner by hash, for the same "+
			"reason source-wins is excluded", ErrInvalidMergeRule, r.DeletionResolution)
	case MergeStrategyKeepBoth:
		// ⛔ The field asymmetry, named rather than left to the
		// unknown-value case below. F-13 added a sentence for it
		// because the two fields take DIFFERENT sets: `keep-both` is a
		// legal strategy and the substrate refuses it as a
		// deletion_resolution with `400 invalid_strategy` (§2.3). A host
		// that carried a folder's rule onto the wrong field would fail
		// **only for a folder with a non-default rule**, so the generic
		// "unknown value" message would send the reader looking for a
		// typo in a value that is spelled correctly and valid one field
		// over.
		return fmt.Errorf("%w: %q is a strategy and never a deletion_resolution — the two fields "+
			"take different sets, and the substrate refuses it here with 400 invalid_strategy "+
			"(check whether the rule was carried onto the wrong field)",
			ErrInvalidMergeRule, r.DeletionResolution)
	default:
		return fmt.Errorf("%w: unknown deletion_resolution %q", ErrInvalidMergeRule, r.DeletionResolution)
	}
	return nil
}

// Effective is the rule with F-13's absent-field default filled in. It
// is what the comparison and the rule passed on a `pull` reason with;
// the record itself keeps the absence.
func (r MergeRule) Effective() MergeRule {
	if r.DeletionResolution == "" {
		r.DeletionResolution = DeletionPreserveOnConflict
	}
	return r
}

// RuleOf is a folder's effective rule: its own `merge`, or the
// convention default when it carries none.
//
// A folder reader ALWAYS holds a rule — F-13 is explicit that what a
// reader may lack is *agreement*, not a rule. So this never fails and
// never consults a host preference.
func RuleOf(d FolderData) MergeRule {
	if d.Merge == nil {
		return DefaultMergeRule()
	}
	return d.Merge.Effective()
}

// AgreedMergeRule is F-13's compare-before-merge, and it is the half
// of the rule that makes two devices converge in the SAME round.
//
// Before a pull, a host reads the counterpart's folder record and
// compares its rule with its own. Equal: both sides set that rule.
// Different, or holding a value this host does not know: both sides set
// `three-way` with `three-way-fallthrough`, so the collision becomes a
// conflict entity — reported and recoverable — and nothing is resolved
// by either rule. Both sides compute the same answer from the same two
// records, so they agree about what they disagree about.
//
// ⭐ **Why the round matters.** A rule changed on one device reaches the
// other through the same pull that carries the colliding change. If
// each side resolved under its own rule, one would delete the file and
// the other keep it, and the next merge would choose between those two
// outcomes from whichever common ancestor it found — which is not
// unique. Comparing first means the round in which a rule changes
// resolves nothing by guessing.
//
// # ⛔ Two cautions, and the second is why nothing here writes a rule
//
// **Compares EFFECTIVE rules, not records.** An absent `merge` and an
// explicitly-written default are two different records (F-10) and the
// same rule, so comparing records would fall through to a conflict
// between two devices that agree completely. F-13's text says *"the
// rule"*, and an absent field's rule is the convention default — this
// reading is recorded for arch rather than assumed silently.
//
// **F-13 is only safe when BOTH hosts implement this comparison, and
// nothing lets a host detect whether its counterpart does.** A host
// that writes `merge` while its counterpart ignores F-13 gets exactly
// the divergence the rule exists to prevent: this side sets the
// fallthrough and waits, that side merges under its own `merge-config`
// and resolves. So: **do not ship a surface that writes `merge` until a
// second host implements the comparison.** Reading one, preserving one,
// and honouring one are safe today; writing one is not.
func AgreedMergeRule(ours, theirs MergeRule) (cfg MergeRule, agreed bool) {
	if ours.Validate() != nil || theirs.Validate() != nil {
		return FallbackMergeRule(), false
	}
	if ours.Effective() != theirs.Effective() {
		return FallbackMergeRule(), false
	}
	return ours.Effective(), true
}

// FallbackMergeRule is what F-13 says to merge under when the two
// sides do NOT hold the same rule: `three-way` with
// `three-way-fallthrough`, so that a collision in that merge becomes a
// conflict entity — a reported and recoverable outcome — and nothing is
// resolved by either side's rule.
//
// ⚠ **It is also the right answer when a counterpart's rule could not be
// READ**, which is a case F-13 does not name and a caller must not
// collapse into the default. *Could not look* is not *nothing to see*:
// treating an unreadable record as the convention default would
// manufacture agreement out of a failed read, and the agreement is the
// one thing the comparison exists to establish. Exported so that path
// does not have to fabricate a rule to get here.
func FallbackMergeRule() MergeRule {
	return MergeRule{
		Strategy:           MergeStrategyThreeWay,
		DeletionResolution: DeletionThreeWayFallthrough,
	}
}
