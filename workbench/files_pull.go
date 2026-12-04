package workbench

import (
	"context"
	"fmt"
	"strings"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// This file keeps a folder of the person's files current from another
// peer — `PROPOSAL-APP-CONVENTION-FILES` F-11 — under the merge rule the
// folder itself carries, F-13.
//
// # The whole of F-11 in one road
//
//	"Keeping a folder the same on two peers is `EXTENSION-REVISION`
//	`pull` on the folder's prefix: fetch, then fetch-entities, then
//	merge. [MUST] A host reaches `pull` as one dispatchable operation …
//	and MUST NOT write its own convergence walk in its place."
//
// So this calls [entitysdk.RevisionClient.PullOp] and not
// `RevisionClient.Pull`; that file's header carries the difference and
// why the caller-side composition cannot carry the standing leg at all.
//
// ⛔ **[MUST NOT] Two other roads, and both are reachable from here.**
// A *content mirror* (`fetch-diff` + `tree:merge`) is additive by
// EXTENSION-TREE §5.4, so a file deleted on one side stays on the other
// — *a delete is the one change a person most needs to travel, and it
// never does.* And copying a disk bridge's records between peers works
// only while a disk is attached on both sides, breaks for a folder held
// in a browser, and holds every file twice. A mirror remains a
// legitimate **read-only view** of another party's files; what a surface
// MUST NOT do is present one as a share or as a folder that is kept
// current. The sentence for it is *a copy, as of when it was taken*.
//
// # ⚠ F-14: what a successful pull does and does not mean
//
// A pull converges the folder's **records** — which files exist, at
// which paths, naming which content hashes. **It has not put any file's
// bytes on this device.** [MUST NOT] A host reports a pull's success as
// the folder being on this device. [FilesFolderPull] is therefore
// deliberately shaped to make that sentence hard to write: it reports
// what converged, and it has no field that says *the folder is here*.

// # ⛔ The merge-config road this plane used to take, and why it is gone
//
// **A merge config is GLOBAL on this peer and its `pattern` cannot name
// a folder.** The spec says so in its own pseudocode — *"Merge configs
// are GLOBAL (not prefix-scoped) … their `pattern` field matches
// trie-relative paths under any prefix"* — and the pattern is matched
// against the path **relative to the prefix being merged**, so
// `files/{id}/` has already been stripped before the pattern is
// consulted. There was no spelling of *"the rule for this folder"*.
//
// DRAFT 4 of F-13 asked for one anyway (*"the host sets its
// `merge-config` for the folder's prefix"*), and what this plane did was
// the nearest honest thing: write the agreed rule under a match-all
// pattern immediately before the pull and remove it immediately after.
// That road held a **peer-wide** rule for the length of every pull, was
// outranked by any more specific config on the peer, and needed a mutex
// to keep two concurrent folder pulls from running under each other's
// rule. We routed it upstream as the obstruction it was (A-67).
//
// ⭐ **It was ruled a defect in the proposal, and the fix is a kernel
// surface: `pull` carries the rule for one call** (REVISION 3.17 H-7).
// F-13 now reads *"[MUST NOT] A host writes a `merge-config` to carry a
// folder's rule"*, so the old road is not merely superseded, it is
// forbidden. The window, the mutex and the cleanup defer are all gone
// with it — a per-call value is never stored, so there is nothing to
// clean up and no interval during which another merge on this peer is
// governed by one folder's rule. `TestNothingHereWritesAMergeRule` is
// the repo-wide guard that it stays gone.

// FilesFolderPullOptions carries the one thing that is not derivable.
type FilesFolderPullOptions struct {
	// RemoteFolderID is the folder's id **on the counterpart**, when it
	// differs from ours. Empty means the same id, which is the case
	// between two of one person's devices.
	//
	// ⚠ The two-people case is not the same case, and F-7 is explicit:
	// *"accepting the share is the person's act of placing it — the
	// receiving host creates a new folder with a new id, records the
	// share as that folder's attachment, and pulls into it."* So with
	// another person the ids differ by construction, and a road that
	// could only express one id would quietly only work between a
	// person's own devices.
	RemoteFolderID string
}

// FilesFolderPull is what one pull of one folder did.
//
// ⚠ **There is deliberately no field saying the folder is on this
// device**, because F-14 makes that a MUST NOT for a pull result to
// claim: the bytes are a second leg. [FilesFolderPull.Summary] is the
// sentence to show a person.
type FilesFolderPull struct {
	// FolderID, RemotePeer and RemoteFolderID are what was pulled, from
	// where.
	FolderID       string
	RemotePeer     string
	RemoteFolderID string
	// Prefix and RemotePrefix are the two prefixes the pull named.
	Prefix       string
	RemotePrefix string

	// OurRule and TheirRule are the two effective rules F-13 compares.
	OurRule   filesplane.MergeRule
	TheirRule filesplane.MergeRule
	// TheirRuleRead is false when the counterpart's folder record could
	// not be read at all. *Could not look* is not *nothing to see*: when
	// it is false, TheirRule is not a reading of anything and Applied
	// holds the safe fallback.
	TheirRuleRead bool
	// Applied is the rule actually passed on the pull — F-13's *"both
	// halves on every pull, the default included"*, carried as the call's
	// `strategy` and `deletion_resolution` and never stored anywhere.
	// Agreed says whether it is the agreed rule (both sides equal) or
	// F-13's fallback (`three-way` + `three-way-fallthrough`, so that a
	// collision becomes a reported, recoverable conflict instead of
	// being resolved by a rule the other side does not hold).
	Applied filesplane.MergeRule
	Agreed  bool

	// Merge is the kernel's merge result. Status is the thing to branch
	// on — "fast_forward", "merged", "merged_with_conflicts",
	// "remote_empty".
	Merge types.RevisionMergeResultData

	// Notes are conditions a surface should say out loud. Each one is a
	// thing that was true and that nothing else in this struct records.
	Notes []string
}

// Summary is the one-line sentence a surface may safely say about a
// pull, phrased to keep F-14's MUST NOT: it talks about the folder's
// shape, never about the bytes being here.
func (p FilesFolderPull) Summary() string {
	switch p.Merge.Status {
	case "remote_empty":
		return fmt.Sprintf("%s has no versions of this folder yet — nothing to converge", p.RemotePeer)
	case "":
		return "the pull returned no status"
	default:
		s := fmt.Sprintf("records converged with %s (%s)", p.RemotePeer, p.Merge.Status)
		if n := len(p.Merge.Conflicts); n > 0 {
			s += fmt.Sprintf("; %d conflicted path(s) to resolve", n)
		}
		return s + ". File bytes are fetched separately, as each file is needed"
	}
}

// PullFilesFolder keeps a folder current from a counterpart, under F-13's
// compare-before-merge.
//
// The order is the rule's, and it is not interchangeable:
//
//  1. Read **our** folder record's rule — the convention default when
//     the record carries none, never a host preference (that is the
//     defect F-13 removes).
//  2. Read **the counterpart's** folder record and take its rule.
//  3. Equal ⇒ both sides pass that rule. Different, or unreadable, or
//     holding a value this host does not know ⇒ both sides pass
//     `three-way` + `three-way-fallthrough`, so the collision becomes a
//     conflict entity rather than being resolved by either rule.
//  4. Then pull, **carrying both halves on the call itself** (F-13's
//     *"on every `pull` of a folder, the default included"*).
//
// ⭐ **Why the round matters**, since the comparison looks like it could
// be skipped: a rule changed on one device reaches the other through the
// same pull that carries the colliding change. If each side resolved
// under its own rule, one would delete the file and the other keep it,
// and the next merge would choose between those two outcomes from
// whichever common ancestor it found — which is not unique. Comparing
// first means the round in which a rule changes resolves nothing by
// guessing.
//
// ⚠ **One race, inherited rather than introduced here**, and F-13 names
// it: a counterpart can change its rule between our read and the pull,
// so that one merge runs under the rule we read and the next runs under
// the agreed one — it costs a round and converges. The race-free form is
// for the merge itself to compare the rule carried by the two heads it
// merges, which is F-13's Q9 and not ours to decide.
//
// ⭐ **A second race used to be here and is gone**: while this plane
// wrote a match-all `merge-config` for the length of each pull, another
// process on this peer merging *anything* in that window merged under
// this folder's rule. H-7's per-call rule removed it, which is worth
// saying out loud because the mutex and the cleanup defer that managed
// it are gone too — their absence is the fix, not an oversight.
//
// ⚠ The results stay NAMED. The removed defer was the original reason
// (it appended to `out.Notes`, and with unnamed results that append
// landed on a copy the caller never saw — a real bug this function
// shipped once), but the signature is kept because the next deferred
// note will be written by someone who did not read this paragraph.
func PullFilesFolder(ctx context.Context, ap *entitysdk.AppPeer, folderID, remotePeer string, opts FilesFolderPullOptions) (out FilesFolderPull, err error) {
	if ap == nil {
		return FilesFolderPull{}, fmt.Errorf("PullFilesFolder: nil peer")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return FilesFolderPull{}, err
	}
	remoteID := opts.RemoteFolderID
	if remoteID == "" {
		remoteID = folderID
	}
	if err := filesplane.ValidateFolderID(remoteID); err != nil {
		return FilesFolderPull{}, fmt.Errorf("remote folder id: %w", err)
	}
	if strings.TrimSpace(remotePeer) == "" {
		return FilesFolderPull{}, fmt.Errorf("PullFilesFolder: no remote peer named")
	}
	if remotePeer == ap.PeerID() {
		return FilesFolderPull{}, fmt.Errorf(
			"PullFilesFolder: %s is this peer — a folder is kept current FROM another peer", remotePeer)
	}

	out = FilesFolderPull{
		FolderID:       folderID,
		RemotePeer:     remotePeer,
		RemoteFolderID: remoteID,
		Prefix:         filesplane.ContentPrefix(folderID),
		RemotePrefix:   filesplane.ContentPrefix(remoteID),
	}

	st := ap.Store()

	// 1. Our rule. A folder reader ALWAYS holds a rule (F-13); what it
	//    may lack is agreement. An absent record is the convention
	//    default and not an error — F-1 permits a folder with no record
	//    and F-11 makes it reachable, since a pull can deliver a file
	//    before the record.
	ours, found, loadErr := LoadFilesFolder(st, folderID)
	switch {
	case loadErr != nil:
		// Present-but-undecodable. We do not know what rule the person
		// set, so we must not guess one: the fallback is the whole point
		// of F-13's comparison.
		out.Notes = append(out.Notes, fmt.Sprintf(
			"our own folder record at %s did not decode (%v) — pulling under the fallback rule, not under a guess",
			filesplane.FolderPath(folderID), loadErr))
		out.OurRule = filesplane.DefaultMergeRule()
	case !found:
		out.Notes = append(out.Notes, fmt.Sprintf(
			"no folder record at %s yet, so this folder's rule is the convention default",
			filesplane.FolderPath(folderID)))
		out.OurRule = filesplane.DefaultMergeRule()
	default:
		out.OurRule = filesplane.RuleOf(ours.Record)
	}

	// 2. Their rule, read from their own tree at their own id.
	theirs, readOK, note := readCounterpartRule(ap, remotePeer, remoteID)
	out.TheirRule, out.TheirRuleRead = theirs, readOK
	if note != "" {
		out.Notes = append(out.Notes, note)
	}

	// 3. The comparison. An unreadable counterpart rule is NOT the
	//    default: it is an absence of agreement, which takes the
	//    fallback. Handing it the default would manufacture agreement
	//    out of a failed read, which is the shape of every lie this
	//    codebase has had to go back and fix.
	if readOK {
		out.Applied, out.Agreed = filesplane.AgreedMergeRule(out.OurRule, out.TheirRule)
	} else {
		out.Applied, out.Agreed = filesplane.FallbackMergeRule(), false
	}

	// 4. The pull itself, as ONE dispatched operation (F-11), carrying
	//    both halves of the rule on the call (F-13, REVISION 3.17 H-7).
	//
	// ⭐ **Both halves go on every pull, the default included**, and that
	// is a MUST rather than an optimisation: a per-call value outranks
	// the whole §5.1 cascade for this one merge, so passing the rule is
	// what stops an unrelated `merge-config` on this peer — an
	// operator's `*.md` rule, say — from deciding a collision that F-13
	// says the folder decides. Sending nothing is not "the default": it
	// is *whatever this peer happens to be configured for*, which is the
	// per-host rule F-13 exists to remove.
	//
	// The merge order is left at the substrate's `deterministic`
	// default, which F-13 also requires.
	res, pullErr := ap.Revision().PullOp(ctx, types.RevisionPullParamsData{
		Prefix:             out.Prefix,
		Remote:             remotePeer,
		RemotePrefix:       out.RemotePrefix,
		Strategy:           out.Applied.Strategy,
		DeletionResolution: out.Applied.DeletionResolution,
	})
	if pullErr != nil {
		return out, fmt.Errorf("pull %s from %s under %s/%s: %w",
			out.Prefix, remotePeer, out.Applied.Strategy, out.Applied.DeletionResolution, pullErr)
	}
	out.Merge = res
	return out, nil
}

// readCounterpartRule reads the counterpart's folder record from THEIR
// tree and returns its effective rule.
//
// The three outcomes are kept apart because F-13's fallback depends on
// which one happened:
//
//   - read, decoded ⇒ their rule.
//   - read, nothing there ⇒ the convention default, which is a real
//     reading: a folder with no record has the default rule, and F-13's
//     comparison is over *rules*, not over records (an absent `merge`
//     and an explicitly-written default are two records and one rule).
//   - could not read ⇒ no reading at all. The caller must not treat this
//     as the default.
func readCounterpartRule(ap *entitysdk.AppPeer, remotePeer, remoteID string) (rule filesplane.MergeRule, ok bool, note string) {
	// The handler URI names WHO we ask; the path names WHAT we ask
	// about. `entity://{peer}/files/{id}/.folder` dispatches to their
	// system/tree, which answers out of its own view.
	addr := "entity://" + remotePeer + "/" + filesplane.FolderPath(remoteID)
	ent, found, err := ap.Get(addr)
	if err != nil {
		return filesplane.MergeRule{}, false, fmt.Sprintf(
			"could not read %s's folder record at %s (%v) — pulling under the fallback rule, "+
				"because an unread rule is not an agreed one", remotePeer, addr, err)
	}
	if !found {
		return filesplane.DefaultMergeRule(), true, fmt.Sprintf(
			"%s has no folder record at %s, so their rule is the convention default", remotePeer, addr)
	}
	fd, decErr := filesplane.FolderDataFromEntity(ent)
	if decErr != nil {
		return filesplane.MergeRule{}, false, fmt.Sprintf(
			"%s's folder record at %s did not decode as a %s (%v) — pulling under the fallback rule",
			remotePeer, addr, filesplane.FolderType, decErr)
	}
	return filesplane.RuleOf(fd), true, ""
}

// MergeConfigsOnThisPeer lists the path-scope merge configs bound on
// this peer, by name.
//
// ⚠ **It is no longer a warning, and the reason is the point.** While
// this plane wrote its own match-all config, any of these could outrank
// it — the §5.1 cascade puts an exact pattern and a subtree prefix above
// a match-all one — so a pull reported them as a condition a surface
// should say out loud. Under H-7 the rule rides the call and outranks
// the whole cascade for that merge, so none of these can reach a
// folder's merge any more. `FILES-RULE-OUTRANKS-CONFIG` is the arm that
// measures that rather than trusting it, and this is what it reads.
func MergeConfigsOnThisPeer(st *Store) []string {
	const ns = "system/revision/config/merge/path/"
	var out []string
	for _, e := range st.List(ns) {
		rel, under := RelativeUnder(e.Path, ns)
		if !under || rel == "" {
			continue
		}
		out = append(out, rel)
	}
	return out
}
