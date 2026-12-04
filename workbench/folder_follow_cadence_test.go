package workbench

// The follow loop's timer and its cadence — `APP-CONVENTION-FILES` A10-1's
// `[MUST]`, arch `A-26f-1`, and `W-25d-1` (our own ask, which A10-1 answered).
//
// ⭐ **What A10-1 makes a MUST, and why a subscription was never enough.**
// *A file this device keeps and lacks is asked for again on a later run, with
// no further write to the folder at either end.* Every trigger this loop had
// before the timer — the catch-up run at start, and the counterpart's head
// moving — depends on somebody **writing**. So a file the holder once failed
// to serve waited until a person edited the folder, with the records converged,
// the head equal at both ends, nothing retrying and nothing reporting a
// problem. `FILES-SWEEP-RETRIES` is the requirement's falsifier at two peers;
// these are the unit-tier arms under it.
//
// Tier: unit (TESTING-STRATEGY) — the pure cadence rule and the pure busy
// predicate, no clock, no peer, no dispatch. A timer firing against two real
// peers is `FILES-SWEEP-RETRIES`'s job in the I1 run.

import (
	"testing"
	"time"
)

// TestARunThatOnlyFailedIsNotBusy — the arm that keeps an unreachable
// counterpart from being hammered.
func TestARunThatOnlyFailedIsNotBusy(t *testing.T) {
	run := FolderFollowRun{Trigger: FolderFollowTriggerTimer, Err: "pull: dial tcp: refused"}
	if run.busy() {
		t.Error("a failed run must not be busy — a 5-second retry against a peer that is " +
			"switched off converges nothing and is what A10-1's unreachable-holder SHOULD " +
			"tells a host not to do")
	}
}

// TestAFolderWhoseOnlyGapIsTooLargeSettles is the D-5 interaction, and it is
// the subtle one.
//
// Such a folder is **pending forever**: the holder is reachable and serving,
// and this connection cannot carry the file. A loop that read Pending as busy
// would sit at the floor re-asking for it until the process ended.
func TestAFolderWhoseOnlyGapIsTooLargeSettles(t *testing.T) {
	run := FolderFollowRun{Trigger: FolderFollowTriggerTimer, Pending: 1, Retryable: 0}
	if run.busy() {
		t.Fatal("⛔ a run whose only gap is a too-large file is busy, so this follower " +
			"will never back off and will never succeed — D-5 exists to end exactly " +
			"this loop")
	}

	// And it does in fact rest, rather than merely not being busy.
	//
	// ⚠ **It rests AT the base rate and does not climb past it**, which is the
	// operator's correction to the first version of this rule: the ceiling is
	// derived from pass cost, and a cheap folder's ceiling IS the base. An
	// earlier draft of this test asserted *backs off past the base* and failed
	// — the test was wrong, not the band. What matters is that it leaves the
	// 5-second floor.
	next := folderFollowBand.Next(DefaultFolderFollowInterval, time.Millisecond, run.busy())
	if next == folderFollowBand.Min {
		t.Errorf("a settled follower is still at the %v floor; it must rest", folderFollowBand.Min)
	}
	if next != DefaultFolderFollowInterval {
		t.Errorf("a settled follower over a cheap folder rests at %v, got %v",
			DefaultFolderFollowInterval, next)
	}
}

// TestARetryableGapIsBusy is the positive half: a file the holder could serve
// on another run drops the loop to its floor.
func TestARetryableGapIsBusy(t *testing.T) {
	run := FolderFollowRun{Trigger: FolderFollowTriggerTimer, Pending: 3, Retryable: 3}
	if !run.busy() {
		t.Fatal("a folder still missing bytes the holder can serve must be busy, " +
			"or a person watching an incomplete folder waits a minute per file")
	}
	next := folderFollowBand.Next(10*time.Minute, time.Millisecond, run.busy())
	if next != folderFollowBand.Min {
		t.Errorf("a busy run must drop straight to the floor in ONE step; got %v, want %v",
			next, folderFollowBand.Min)
	}
}

// TestConflictsAreBusy — a conflicted path is work a person has to be told
// about promptly, and the next run is what re-reads the merge.
func TestConflictsAreBusy(t *testing.T) {
	run := FolderFollowRun{Conflicts: []string{"files/aa/notes.txt"}}
	if !run.busy() {
		t.Error("a run that left a conflict must be busy")
	}
}

// TestTheRestingRateIsDerivedFromPassCost is the operator's correction,
// asserted on this loop rather than only on the catch-up supervisor's.
//
// A10-1 leaves the interval to the host. The host's answer is *at most 1% of
// the wall clock*, so a cheap folder rests at the base rate and an expensive
// one backs away from its own cost — rather than every folder climbing to a
// flat ten-minute blind spot.
func TestTheRestingRateIsDerivedFromPassCost(t *testing.T) {
	for _, tc := range []struct {
		name string
		pass time.Duration
		want time.Duration
	}{
		{"a handful of files rests at the base rate", 2 * time.Millisecond, DefaultFolderFollowInterval},
		{"1k files, 0.24s, still the base rate", 240 * time.Millisecond, DefaultFolderFollowInterval},
		{"10k files, 2.4s, four minutes", 2400 * time.Millisecond, 4 * time.Minute},
		{"100k files, 24s, the hard cap", 24 * time.Second, folderFollowBand.Max},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := folderFollowBand.SettledCeiling(tc.pass); got != tc.want {
				t.Errorf("a pass costing %v rests at %v, want %v", tc.pass, got, tc.want)
			}
		})
	}
}

// TestTheLoopNeverOccupiesMoreThanHalfTheClock — the anti-churn floor. A
// folder whose pass takes longer than the interval must not pass
// back-to-back: that burns the peer and re-reads a moving target instead of
// letting a burst settle.
func TestTheLoopNeverOccupiesMoreThanHalfTheClock(t *testing.T) {
	pass := 30 * time.Second
	// Busy, which would otherwise drop to the 5-second floor.
	next := folderFollowBand.Next(folderFollowBand.Min, pass, true)
	if next < pass {
		t.Errorf("a %v pass scheduled the next run in %v — the loop would spend more "+
			"than half the wall clock converging", pass, next)
	}
}

// TestTheBandIsTheCatchUpLoopsBand documents the deliberate sharing: both
// loops exist for the same reason at the same cost, and the numbers were
// earned once. If one of them should diverge, that is a decision to make
// explicitly rather than by drift.
func TestTheBandIsTheCatchUpLoopsBand(t *testing.T) {
	if folderFollowBand.IdleDutyDivisor != 100 {
		t.Errorf("the idle duty divisor is %d, want 100 — a settled follower may cost "+
			"at most 1%% of the wall clock", folderFollowBand.IdleDutyDivisor)
	}
	if folderFollowBand.Base != DefaultFolderFollowInterval {
		t.Error("the band's base and the exported default must be the same number")
	}
	if folderFollowBand.Min >= folderFollowBand.Base || folderFollowBand.Base >= folderFollowBand.Max {
		t.Errorf("the band is not ordered: min=%v base=%v max=%v",
			folderFollowBand.Min, folderFollowBand.Base, folderFollowBand.Max)
	}
}

// TestRetryableExcludesTooLargeAndPendingIncludesIt is the accounting the two
// sentences above rest on, asserted at its source.
//
// **The two numbers answer different questions and a surface needs both:**
// *are the bytes here* (Pending — no) and *could another run bring them*
// (Retryable — no). Collapsing them is how F-14's *not available until the
// holder is reachable* gets said about a holder that is reachable.
func TestRetryableExcludesTooLargeAndPendingIncludesIt(t *testing.T) {
	b := FolderBytes{NotHeldThere: 2, Unavailable: 1, TooLarge: 3}
	if got, want := b.Pending(), 6; got != want {
		t.Errorf("Pending() = %d, want %d — a too-large file's bytes are not here", got, want)
	}
	if got, want := b.Retryable(), 3; got != want {
		t.Errorf("Retryable() = %d, want %d — another run cannot bring a too-large file "+
			"on this connection", got, want)
	}
}
