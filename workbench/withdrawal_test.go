package workbench

import (
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
)

// withdrawal_test.go — the planner half of a complete withdrawal.
//
// These are unit arms over the three decisions that are wrong in
// different directions: what was removed, which tokens carry it, and
// whether we were able to read the entry at all. The measured half — a
// live token refused on the same session — is
// `shellboot/unshare_revokes_e2e_test.go`, and neither substitutes for
// the other: a planner that names the right root proves nothing about the
// kernel refusing it, and a passing e2e proves nothing about the cases
// below that are hard to stage end-to-end.
//
// Tier: unit (TESTING-STRATEGY tier 1).

func grant(handler, op, resource string) types.GrantEntry {
	return types.GrantEntry{
		Handlers:   types.CapabilityScope{Include: []string{handler}},
		Operations: types.CapabilityScope{Include: []string{op}},
		Resources:  types.CapabilityScope{Include: []string{resource}},
	}
}

// TestGrantsRemovedBy_IsTheEntryLessWhatTheWriteLeaves pins Amendment 1's
// removed set.
func TestGrantsRemovedBy_IsTheEntryLessWhatTheWriteLeaves(t *testing.T) {
	before := []types.GrantEntry{
		grant("local/files", "read", "local/files/holidays/*"),
		grant("local/files", "read", "local/files/kept/*"),
		// A grant this host has no record of writing — written by
		// another host, or by a version of this one that predates its
		// records. SHARE-12 exists for exactly this row.
		grant("app/other", "get", "app/other/*"),
	}
	after := []types.GrantEntry{
		grant("local/files", "read", "local/files/kept/*"),
	}

	removed := GrantsRemovedBy(before, after)
	if len(removed) != 2 {
		t.Fatalf("removed %d grants, want 2: %+v", len(removed), removed)
	}
	var keys []string
	for _, g := range removed {
		keys = append(keys, GrantKey(g))
	}
	joined := strings.Join(keys, "\n")
	if !strings.Contains(joined, "holidays") {
		t.Errorf("the withdrawn folder's grant is not in the removed set:\n%s", joined)
	}
	if !strings.Contains(joined, "app/other") {
		t.Errorf("SHARE-12: a grant in the entry that this host holds no record of writing is "+
			"still removed and still revoked. It is missing:\n%s", joined)
	}
	if strings.Contains(joined, "kept") {
		t.Errorf("a grant the write LEAVES was reported removed, which would revoke access the "+
			"operator did not withdraw:\n%s", joined)
	}

	// Emptying is a step like any other (Amendment 2): withdrawing the
	// last share is a write of the empty set, and planning from the write
	// alone would give it no step.
	if got := GrantsRemovedBy(before, nil); len(got) != 3 {
		t.Errorf("a write of the EMPTY set removed %d of 3 grants — the last share must get a "+
			"step or the entry stands and the withdrawal never reports done", len(got))
	}
}

// TestGrantCarriesAnyOf_ErrsTowardsRevoking pins the selection predicate's
// error direction, which is the whole of its safety argument.
func TestGrantCarriesAnyOf_ErrsTowardsRevoking(t *testing.T) {
	removed := []types.GrantEntry{grant("local/files", "read", "local/files/holidays/*")}

	cases := []struct {
		name  string
		token []types.GrantEntry
		want  bool
		why   string
	}{
		{
			name:  "byte-equal",
			token: []types.GrantEntry{grant("local/files", "read", "local/files/holidays/*")},
			want:  true,
		},
		{
			name:  "attenuated — a narrower resource under the withdrawn prefix",
			token: []types.GrantEntry{grant("local/files", "read", "local/files/holidays/2019/*")},
			want:  true,
			why: "a token may be an attenuation of the policy entry. Equality would answer no " +
				"for a token that plainly carries the withdrawn access, and a wrong no leaves " +
				"a live token behind",
		},
		{
			name:  "wildcard resource",
			token: []types.GrantEntry{grant("local/files", "read", "*")},
			want:  true,
		},
		{
			name:  "omitted dimension means everything",
			token: []types.GrantEntry{{Handlers: types.CapabilityScope{Include: []string{"local/files"}}}},
			want:  true,
			why:   "an empty include is not an empty authority",
		},
		{
			name:  "another handler entirely",
			token: []types.GrantEntry{grant("system/subscription", "receive", "*")},
			want:  false,
			why:   "over-revoking is safe but not free: it costs the member every kept grant",
		},
		{
			name:  "same handler, a sibling folder",
			token: []types.GrantEntry{grant("local/files", "read", "local/files/kept/*")},
			want:  false,
		},
		{
			name:  "same handler and folder, a different operation",
			token: []types.GrantEntry{grant("local/files", "write", "local/files/holidays/*")},
			want:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GrantCarriesAnyOf(tc.token, removed); got != tc.want {
				t.Errorf("carries = %v, want %v. %s", got, tc.want, tc.why)
			}
		})
	}
}

// TestReadAccessPolicy_DistinguishesAbsentFromUnreadable is the arm for
// the rule that a bool cannot express.
//
// ⛔ **Amendment 2 turns on this distinction**: an entry that cannot be
// read gets no step at all, because `configure` REPLACES — a write over
// grants we cannot see removes them without revoking them. *Absent* and
// *unreadable* lead to opposite correct actions and one of them is a
// leak, so a reader that answers `false` for both has deleted the
// question.
func TestReadAccessPolicy_DistinguishesAbsentFromUnreadable(t *testing.T) {
	s := store.NewMemoryContentStore()
	li := store.NewMemoryLocationIndex()
	st := NewStore(s, li)

	// 1. Absent.
	if _, present, err := ReadAccessPolicy(st, "nobody"); present || err != nil {
		t.Errorf("an absent entry answered present=%v err=%v, want false/nil", present, err)
	}

	// 2. Present and readable.
	grants := []types.GrantEntry{grant("local/files", "read", "local/files/holidays/*")}
	if err := SaveAccessPolicy(st, "friend", grants, "test"); err != nil {
		t.Fatal(err)
	}
	pol, present, err := ReadAccessPolicy(st, "friend")
	if err != nil || !present {
		t.Fatalf("a written entry answered present=%v err=%v", present, err)
	}
	if len(pol.Grants) != 1 {
		t.Errorf("read %d grants, want 1", len(pol.Grants))
	}

	// 3. ⭐ Bound and unresolvable — the index names a hash the content
	// store does not hold. A dropped content store, a partial restore, a
	// half-finished sync; the cause does not matter and the answer must
	// not be "no policy".
	missing, err := hash.FromBytes(make([]byte, 33))
	if err != nil {
		t.Skipf("cannot construct a non-resolving hash on this build: %v", err)
	}
	if err := li.Set(AccessPolicyPrefix+"ghost", missing); err != nil {
		t.Fatalf("seed a dangling binding: %v", err)
	}
	_, present, err = ReadAccessPolicy(st, "ghost")
	if err == nil {
		t.Errorf("⛔ a bound entry whose content does not resolve answered NO ERROR. A "+
			"withdrawal would then write over it, removing grants it never saw and never "+
			"revoked, and would report the member's access ended (§3.1 Am. 2, MUST NOT). "+
			"present=%v", present)
	}
	if !present {
		t.Errorf("an unreadable entry reported absent; it is present and that is the point")
	}

	// 4. Present with the wrong type. Same class: something is there and
	// we cannot read it as authority.
	if err := SaveWithdrawalRecord(st, WithdrawalRecordData{PeerID: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Put(AccessPolicyPrefix+"mistyped", WithdrawalRecordType,
		WithdrawalRecordData{PeerID: "mistyped"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadAccessPolicy(st, "mistyped"); err == nil {
		t.Error("an entry of the wrong type at a policy path answered no error")
	}

	// And the convenience reader stays convenient: it collapses all three
	// into "nothing usable", which is correct for a display caller and is
	// why the withdrawal path must not use it.
	if _, ok := LoadAccessPolicy(st, "ghost"); ok {
		t.Error("LoadAccessPolicy returned ok for an unreadable entry")
	}
}

// TestWithdrawalPlan_NeedsWriteCoversTheEmptyWriteAndRefusesTheUnreadable
// pins the two planning answers that are easy to collapse.
func TestWithdrawalPlan_NeedsWriteCoversTheEmptyWriteAndRefusesTheUnreadable(t *testing.T) {
	s := store.NewMemoryContentStore()
	li := store.NewMemoryLocationIndex()
	st := NewStore(s, li)

	grants := []types.GrantEntry{
		grant("local/files", "read", "local/files/holidays/*"),
		grant("local/files", "read", "local/files/kept/*"),
	}
	if err := SaveAccessPolicy(st, "friend", grants, "test"); err != nil {
		t.Fatal(err)
	}

	// The last share: the write leaves nothing.
	full := PlanWithdrawal(st, "friend", nil)
	if !full.NeedsWrite() {
		t.Errorf("a write of the empty set reported no step needed: %+v", full)
	}
	if len(full.Removed) != 2 {
		t.Errorf("removed %d of 2: %+v", len(full.Removed), full.Removed)
	}

	// One of two: the row stays, narrowed.
	partial := PlanWithdrawal(st, "friend", grants[1:])
	if !partial.NeedsWrite() || len(partial.Removed) != 1 {
		t.Errorf("a narrowing withdrawal planned wrong: needsWrite=%v removed=%+v",
			partial.NeedsWrite(), partial.Removed)
	}

	// Nothing to do: the entry already says what it should.
	same := PlanWithdrawal(st, "friend", grants)
	if same.NeedsWrite() || len(same.Removed) != 0 {
		t.Errorf("an unchanged entry planned a step: %+v", same)
	}

	// Unreadable: no step at all, not merely no narrowing step.
	missing, err := hash.FromBytes(make([]byte, 33))
	if err != nil {
		t.Skipf("cannot construct a non-resolving hash: %v", err)
	}
	if err := li.Set(AccessPolicyPrefix+"ghost", missing); err != nil {
		t.Fatal(err)
	}
	ghost := PlanWithdrawal(st, "ghost", grants)
	if !ghost.EntryUnreadable {
		t.Fatalf("an unreadable entry did not plan as unreadable: %+v", ghost)
	}
	if ghost.NeedsWrite() {
		t.Errorf("⛔ an unreadable entry planned a WRITE. Amendment 2 makes this MUST NOT: the "+
			"write would remove grants we cannot see without revoking them, even when the "+
			"step only adds. %+v", ghost)
	}
}

// TestWithdrawalRecord_SurvivesToBeResumed pins the record Amendment 1
// requires before the write.
//
// The record is the only thing in the tree that says a member is holding
// tokens that were meant to end: after step 1 the policy entry is already
// gone, which is precisely what makes an interrupted withdrawal look
// finished.
func TestWithdrawalRecord_SurvivesToBeResumed(t *testing.T) {
	s := store.NewMemoryContentStore()
	li := store.NewMemoryLocationIndex()
	st := NewStore(s, li)

	removed := []types.GrantEntry{grant("local/files", "read", "local/files/holidays/*")}
	rec := WithdrawalRecordData{
		PeerID:  "friend",
		Removed: removed,
		Note:    "unshare: holidays",
	}
	if err := SaveWithdrawalRecord(st, rec); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, present, err := ReadWithdrawalRecord(st, "friend")
	if err != nil || !present {
		t.Fatalf("read back: present=%v err=%v", present, err)
	}
	if len(got.Removed) != 1 || GrantKey(got.Removed[0]) != GrantKey(removed[0]) {
		t.Errorf("the removed set did not round-trip: %+v", got.Removed)
	}
	if got.PolicyWritten || got.Complete {
		t.Errorf("a freshly recorded withdrawal reports progress it has not made: %+v", got)
	}

	// Incomplete is what the resume surface lists.
	open, problems := ListIncompleteWithdrawals(st)
	if len(problems) != 0 {
		t.Errorf("problems listing withdrawals: %v", problems)
	}
	if len(open) != 1 || open[0].PeerID != "friend" {
		t.Fatalf("the incomplete withdrawal is not listed: %+v", open)
	}

	// Discharged only on completion, and the record is kept rather than
	// deleted: a withdrawal is a thing a person did.
	rec.PolicyWritten = true
	rec.Complete = true
	if err := SaveWithdrawalRecord(st, rec); err != nil {
		t.Fatal(err)
	}
	if open, _ := ListIncompleteWithdrawals(st); len(open) != 0 {
		t.Errorf("a completed withdrawal is still listed as open: %+v", open)
	}
	if _, present, _ := ReadWithdrawalRecord(st, "friend"); !present {
		t.Error("the completed record was deleted; it is the evidence the withdrawal finished")
	}
}
