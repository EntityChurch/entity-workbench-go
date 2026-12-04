package workbench

import (
	"fmt"
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/capability"
	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// withdrawal.go — stopping a share, completely.
//
// `APP-CONVENTION-SHARE` §3.1 as rewritten by
// `PROPOSAL-APP-CONVENTION-SHARE-STOPPING-A-SHARE-REVOKES-WHAT-IT-DELIVERED-AND-UNDER-K-EVERY-TOKEN-CAN-BE-NAMED`
// (DRAFT 1 + Amendments 1 and 2) makes a complete withdrawal a **MUST**
// of two operations in one order. This file is the renderer-neutral half:
// it plans the withdrawal, records what it is about to remove, and
// performs the revoke. The verb (`shellcmd.Unshare`) drives it and the
// GUI drives the same functions — no renderer reimplements any of it.
//
// # The order, and why each step is where it is
//
//  1. **Read the member's entry.** The removed set is *the entry as read
//     immediately before the write, less what the write leaves*
//     (Amendment 1). It has to be read first because `configure`
//     OVERWRITES: once written, the set that was removed is not
//     recoverable from the tree, and a host that instead computed it from
//     its own earlier records would miss an entry written before those
//     records existed, or by another host, and would revoke nothing.
//     **That miss fails OPEN.**
//  2. **Record the removed set durably** (Amendment 1, a MUST) — before
//     the write, so a withdrawal interrupted between the two operations
//     is resumable. A crash after the write with no record is a member
//     holding live tokens nobody can now name.
//  3. **The policy write.** First of the two operations, and the order is
//     a rule: a revoke that runs before the write can be undone by a
//     `renew` that mints from the old policy.
//  4. **The revoke.** Every root this peer issued to that member, not
//     already revoked, carrying any grant in the recorded set.
//
// # Three rules that are easy to get subtly wrong
//
//   - **A token is found by the grants it CARRIES, never by assembling
//     what a handshake would deliver now** (Amendment 1). Re-deriving the
//     assembly would make this a second authority beside the kernel's.
//   - **An entry we cannot read gets no step at all** (Amendment 2) — not
//     merely no narrowing step. `configure` overwrites, so a write over
//     grants we cannot see removes them without revoking them. That is
//     why [ReadAccessPolicy] exists and why this file never calls
//     [LoadAccessPolicy].
//   - **Emptying is a step like any other** (Amendment 2). Withdrawing
//     the audience's last share is a write of the empty set; planning
//     from the write alone gives it no step, the entry then stands, and
//     the withdrawal never reports done.
//
// # What this does NOT do
//
// It does not visit policy entries nothing names. The withdrawal's scope
// is the keys a live share or this host's own record names (Amendment 2):
// *"an entry that neither names is not the sharer's to withdraw."* A
// grant standing in an entry nothing names is a real exposure and its
// remedy is a person's view of every grant they hold — which the
// convention explicitly puts outside itself.

// WithdrawalRecordPrefix is where a withdrawal-in-progress records what
// it is removing, keyed by the member it concerns.
//
// One record per member, overwritten by the next withdrawal from that
// member. Not keyed by folder: the removed set is a property of the
// policy entry, which is per-peer and is the union across every folder.
const WithdrawalRecordPrefix = "app/workbench/withdrawals/"

// WithdrawalRecordType is the entity type at WithdrawalRecordPrefix.
const WithdrawalRecordType = "workbench/withdrawal"

// WithdrawalRecordData is Amendment 1's durable record: what this
// withdrawal removed, written before the policy write.
//
// `Removed` is the authority to revoke against and the reason this record
// exists at all. The rest is for a person reading it after an
// interruption: a bare grant list with no note and no member is a
// forensic puzzle at exactly the moment nobody has time for one.
type WithdrawalRecordData struct {
	// PeerID is the member whose entry is being withdrawn — the policy
	// table's key, not an identity hash.
	PeerID string `cbor:"peer_id"`

	// Removed is the entry as read immediately before the write, less
	// what the write leaves. Step 2 revokes against this and nothing
	// else.
	Removed []types.GrantEntry `cbor:"removed"`

	// Kept is what the write leaves, carried so a resumed withdrawal can
	// say what it is NOT ending without re-deriving it.
	Kept []types.GrantEntry `cbor:"kept,omitempty"`

	// Note is the operator-facing reason, e.g. `unshare: photos`.
	Note string `cbor:"note,omitempty"`

	// PolicyWritten marks that step 1 has happened. A record with this
	// false is a withdrawal that was interrupted BEFORE the write; one
	// with it true was interrupted between the write and the last
	// revoke. Both resume the same way — plan from Removed — and the
	// distinction is what a surface needs to say which it was.
	PolicyWritten bool `cbor:"policy_written"`

	// Complete marks that every revoke the record implies has been
	// answered. The record is kept, not deleted, once complete: a
	// withdrawal is a thing a person did and the evidence that it
	// finished is worth more than the bytes it costs.
	Complete bool `cbor:"complete"`
}

// SaveWithdrawalRecord writes (or replaces) the record for one member.
//
// Amendment 1 makes this a MUST and makes its ORDER the point — the
// caller writes it before `configure`, and a caller that writes it
// afterwards has built the fail-open case the amendment exists to close.
func SaveWithdrawalRecord(st *Store, rec WithdrawalRecordData) error {
	if st == nil {
		return fmt.Errorf("no store")
	}
	if strings.TrimSpace(rec.PeerID) == "" {
		return fmt.Errorf("withdrawal record needs a peer id")
	}
	if strings.Contains(rec.PeerID, "/") {
		return fmt.Errorf("peer id %q contains a path separator; it is one path segment", rec.PeerID)
	}
	if _, err := st.Put(WithdrawalRecordPrefix+rec.PeerID, WithdrawalRecordType, rec); err != nil {
		return fmt.Errorf("record withdrawal from %s before writing policy "+
			"(APP-CONVENTION-SHARE §3.1 Am. 1, MUST): %w", rec.PeerID, err)
	}
	return nil
}

// ReadWithdrawalRecord reads one member's withdrawal record.
//
// `(record, present, error)` for the same reason [ReadAccessPolicy] has
// that shape: a resumed withdrawal that cannot read its own record has
// not established that there is nothing to resume.
func ReadWithdrawalRecord(st *Store, peerID string) (WithdrawalRecordData, bool, error) {
	if st == nil || peerID == "" {
		return WithdrawalRecordData{}, false, nil
	}
	path := WithdrawalRecordPrefix + peerID
	bound := st.Has(path)
	ent, ok := st.Get(path)
	if !ok {
		if bound {
			return WithdrawalRecordData{}, true, fmt.Errorf(
				"withdrawal record for %s is bound at %s and did not resolve", peerID, path)
		}
		return WithdrawalRecordData{}, false, nil
	}
	if ent.Type != WithdrawalRecordType {
		return WithdrawalRecordData{}, true, fmt.Errorf(
			"withdrawal record for %s has unexpected type %q", peerID, ent.Type)
	}
	var rec WithdrawalRecordData
	if err := ecf.Decode(ent.Data, &rec); err != nil {
		return WithdrawalRecordData{}, true, fmt.Errorf(
			"withdrawal record for %s did not decode: %w", peerID, err)
	}
	if rec.PeerID == "" {
		rec.PeerID = peerID
	}
	return rec, true, nil
}

// ListIncompleteWithdrawals returns every recorded withdrawal that is not
// marked complete, plus one problem line per record that would not read.
//
// This is the resume surface. A withdrawal interrupted by a crash leaves
// its record behind, and **nothing else in the tree says a member is
// holding tokens that were meant to end** — the policy entry is already
// gone, which is exactly what makes it look finished.
func ListIncompleteWithdrawals(st *Store) (recs []WithdrawalRecordData, problems []string) {
	if st == nil {
		return nil, nil
	}
	for _, e := range st.List(WithdrawalRecordPrefix) {
		// RelativeUnder, never TrimPrefix — Store.List returns
		// peer-qualified paths (AP58).
		peerID, under := RelativeUnder(e.Path, WithdrawalRecordPrefix)
		if !under || peerID == "" || strings.Contains(peerID, "/") {
			continue
		}
		rec, _, err := ReadWithdrawalRecord(st, peerID)
		if err != nil {
			problems = append(problems, peerID+": "+err.Error())
			continue
		}
		if rec.Complete {
			continue
		}
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].PeerID < recs[j].PeerID })
	sort.Strings(problems)
	return recs, problems
}

// GrantKey is the canonical string form of one grant entry — the
// comparison key for *is this the same grant*.
//
// Mechanical and order-sensitive within a dimension, which is what the
// policy table itself is: two entries that differ only in the order of
// their `include` members are the same authority, but this repo writes
// them from one generator in one order, so treating them as different
// costs an unnecessary rewrite and never a missed revoke. Erring that way
// round is deliberate.
func GrantKey(g types.GrantEntry) string {
	return strings.Join([]string{
		strings.Join(g.Handlers.Include, ","),
		strings.Join(g.Handlers.Exclude, ","),
		strings.Join(g.Operations.Include, ","),
		strings.Join(g.Operations.Exclude, ","),
		strings.Join(g.Resources.Include, ","),
		strings.Join(g.Resources.Exclude, ","),
	}, "|")
}

// GrantsRemovedBy is Amendment 1's removed set: `before` less `after`.
//
// ⚠ **Set difference, not "what the caller meant to remove".** The
// withdrawal's own intent is not consulted here on purpose: the entry as
// it stood may carry grants this host never wrote (another host, or a
// version of this one that predates its records), and `SHARE-12` exists
// precisely to check that those are revoked too. A grant in `before` and
// not in `after` is removed, whoever put it there.
func GrantsRemovedBy(before, after []types.GrantEntry) []types.GrantEntry {
	if len(before) == 0 {
		return nil
	}
	keep := make(map[string]struct{}, len(after))
	for _, g := range after {
		keep[GrantKey(g)] = struct{}{}
	}
	var removed []types.GrantEntry
	seen := make(map[string]struct{}, len(before))
	for _, g := range before {
		k := GrantKey(g)
		if _, kept := keep[k]; kept {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		removed = append(removed, g)
	}
	return removed
}

// GrantCarriesAnyOf reports whether a token's grants carry any of the
// grants in `removed` — the predicate step 2 selects roots by.
//
// # Why overlap and not equality
//
// A token's grant need not be byte-equal to the policy entry's: it may be
// an attenuation of it, and under §PR-8 the same authority has more than
// one written form. Equality would therefore answer *no* for a token that
// plainly carries the withdrawn access, and **a wrong "no" here leaves a
// live token behind** — the whole defect this withdrawal exists to fix.
//
// So the test is three-dimensional overlap using the kernel's own
// [capability.PatternsOverlap], whose error direction is specified and is
// the one we want: it *"may answer true more often than §5.2, never
// false."* A wrong *true* over-revokes, and a root is revoked whole
// anyway — the member recovers a kept grant through `renew` or `request`,
// which is the documented cost. A wrong *false* is an authorization hole.
// **When this function is unsure it says yes.**
//
// `Peers` is deliberately not a dimension here. It is the network
// dimension (which peer a grant may be used AGAINST) and a share never
// populates it (`entitysdk.ValidateShareGrants` refuses one that does);
// consulting it could only narrow the selection, which is the wrong
// direction.
func GrantCarriesAnyOf(tokenGrants, removed []types.GrantEntry) bool {
	for _, tg := range tokenGrants {
		for _, rg := range removed {
			if grantsOverlap(tg, rg) {
				return true
			}
		}
	}
	return false
}

func grantsOverlap(a, b types.GrantEntry) bool {
	return scopesOverlap(a.Handlers, b.Handlers) &&
		scopesOverlap(a.Operations, b.Operations) &&
		scopesOverlap(a.Resources, b.Resources)
}

// scopesOverlap reports whether two scopes could admit a common value.
//
// An EMPTY include is treated as *everything*, matching the kernel's
// reading of an omitted dimension, and `exclude` is not consulted: an
// exclude can only narrow, and narrowing this answer is the unsafe
// direction (see [GrantCarriesAnyOf]).
func scopesOverlap(a, b types.CapabilityScope) bool {
	if len(a.Include) == 0 || len(b.Include) == 0 {
		return true
	}
	for _, pa := range a.Include {
		for _, pb := range b.Include {
			if capability.PatternsOverlap(pa, pb) {
				return true
			}
		}
	}
	return false
}

// WithdrawalPlan is what a complete withdrawal from one member will do,
// computed before anything is written.
//
// A plan with `Steps` false is not a no-op to report as success: read
// `EntryUnreadable` first. The two are different answers and the surface
// has to say which one it got.
type WithdrawalPlan struct {
	// PeerID is the member.
	PeerID string

	// Before is the entry as read immediately before the write — the
	// authority Amendment 1 computes the removed set from.
	Before []types.GrantEntry

	// After is what the write will leave. Empty means the write is a
	// removal of the entry, which is a step like any other.
	After []types.GrantEntry

	// Removed is `Before` less `After`.
	Removed []types.GrantEntry

	// EntryPresent reports whether a policy entry was there at all.
	EntryPresent bool

	// EntryUnreadable marks that the entry is bound and could not be
	// read. ⛔ **A plan with this set MUST NOT be executed** — Amendment
	// 2: a sharer that cannot read a member's entry MUST NOT write it
	// until it can, because `configure` overwrites and the write would
	// remove grants nobody can now revoke.
	EntryUnreadable bool

	// Reason is the entry-unreadable cause, for the surface to print.
	Reason string
}

// NeedsWrite reports whether the entry as read differs from what the
// write would leave — Amendment 2's *"a key gets a step whenever its
// entry as read differs from the write"*, including the empty write.
func (p WithdrawalPlan) NeedsWrite() bool {
	if p.EntryUnreadable {
		return false
	}
	if !p.EntryPresent {
		return false
	}
	return len(p.Removed) > 0 || len(p.Before) != len(p.After)
}

// PlanWithdrawal reads the member's entry and computes the removed set.
//
// `after` is what the caller's write will leave — for this repo, the
// declarations' union re-derived after the withdrawal was declared. Pass
// nil for a full withdrawal; nil is a write of the empty set and is a
// step, not a no-op.
func PlanWithdrawal(st *Store, peerID string, after []types.GrantEntry) WithdrawalPlan {
	plan := WithdrawalPlan{PeerID: peerID, After: after}
	pol, present, err := ReadAccessPolicy(st, peerID)
	if err != nil {
		plan.EntryPresent = true
		plan.EntryUnreadable = true
		plan.Reason = err.Error()
		return plan
	}
	plan.EntryPresent = present
	if !present {
		return plan
	}
	plan.Before = pol.Grants
	plan.Removed = GrantsRemovedBy(pol.Grants, after)
	return plan
}

// RevokeOutcome is one root's result in step 2.
type RevokeOutcome struct {
	// Root is the token that was named.
	Root hash.Hash
	// AlreadyRevoked marks a root a marker already existed for. It
	// counts as answered: the token is ended.
	AlreadyRevoked bool
	// Error is the refusal, when the revoke was not answered. A single
	// one of these forbids "Access ended."
	Error error
}

// WithdrawalResult is both operations' outcome, as a typed value the
// surface that asked is handed.
//
// §3.1 requires the host to return the outcome of both steps to the
// surface, as a typed value, and makes the sentence a surface may print a
// part of the conformance contract rather than wording. So the sentence
// is not composed here or in any renderer: build [Notice] and print
// `UserFacingClaim()`.
type WithdrawalResult struct {
	PeerID string

	// PolicyWritten reports step 1.
	PolicyWritten bool

	// Removed is the recorded removed set the revokes were selected by.
	Removed []types.GrantEntry

	// Candidates is every issued root examined for this member.
	Candidates int

	// Revoked and Refused are step 2's two answers.
	Revoked []RevokeOutcome
	Refused []RevokeOutcome

	// Problems are the issuance records that would not read. ⚠ Their
	// presence is why zero candidates does not mean zero tokens.
	Problems []string
}

// Notice renders this result as the typed value a surface prints from.
func (r WithdrawalResult) Notice() entitysdk.ShareWithdrawalNotice {
	return entitysdk.ShareWithdrawalNotice{
		PolicyWritten:          r.PolicyWritten,
		RootsCarryingWithdrawn: len(r.Revoked) + len(r.Refused),
		RootsRevoked:           len(r.Revoked),
		RevokesRefused:         len(r.Refused),
		RecordsUnreadable:      len(r.Problems) > 0,
	}
}

// RevokeWithdrawnRoots is step 2: revoke every root this peer issued to
// `peerID` that carries a grant in `removed`.
//
// The grantee is derived from the peer-id —
// `types.ComputePeerIdentityHashFromPeerID` — because a token names its
// grantee by identity hash while the policy table is keyed by peer-id,
// and these are two spellings of one party rather than two parties.
//
// Idempotent, so a resumed withdrawal re-runs it safely: a root already
// carrying a marker is reported `AlreadyRevoked` without a dispatch, and
// the handler returns the first marker for a second revoke anyway.
//
// A refusal is **collected, never returned as the function's error**. One
// refused revoke must not abandon the rest — the remaining tokens are
// still live and still ours to end — and the caller needs the whole list
// to decide what it may tell the person. The error return is reserved for
// *we could not enumerate at all*.
func RevokeWithdrawnRoots(ap *entitysdk.AppPeer, peerID string, removed []types.GrantEntry,
	reason string) (WithdrawalResult, error) {

	res := WithdrawalResult{PeerID: peerID, Removed: removed}
	if ap == nil {
		return res, fmt.Errorf("no app peer")
	}
	if len(removed) == 0 {
		// Nothing was removed, so no token carries anything withdrawn.
		// Distinct from "we could not tell", which is the error path.
		return res, nil
	}
	grantee, err := types.ComputePeerIdentityHashFromPeerID(crypto.PeerID(peerID))
	if err != nil {
		return res, fmt.Errorf("derive identity hash for %s: %w", peerID, err)
	}

	roots, problems, err := ap.ListIssuedRoots()
	res.Problems = problems
	if err != nil {
		return res, fmt.Errorf("list issuance records (core -K §5.1): %w", err)
	}

	for _, root := range roots {
		if root.Grantee != grantee {
			continue
		}
		if !GrantCarriesAnyOf(root.Grants, removed) {
			continue
		}
		res.Candidates++
		if root.Revoked {
			res.Revoked = append(res.Revoked, RevokeOutcome{Root: root.Hash, AlreadyRevoked: true})
			continue
		}
		if _, rerr := ap.RevokeCapability(root.Hash, reason); rerr != nil {
			res.Refused = append(res.Refused, RevokeOutcome{Root: root.Hash, Error: rerr})
			continue
		}
		res.Revoked = append(res.Revoked, RevokeOutcome{Root: root.Hash})
	}
	return res, nil
}
