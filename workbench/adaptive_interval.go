package workbench

import "time"

// adaptive_interval.go — **the one home for the adaptive-cadence rule.**
//
// # Why this file exists rather than a second copy of the rule
//
// `shellcmd/catchup.go` earned this rule on the 2026-09-07 saturation
// measurement and the operator's correction to it: a loop whose only local
// signal is *did my last pass find anything* runs at a floor while it is
// finding things, backs off geometrically when it is not, and the **ceiling it
// backs off to is derived from what a pass costs** rather than being a flat
// constant. The derivation is the part that was paid for twice — a flat
// ten-minute ceiling bought a saving nothing needed and paid for it in the one
// currency this product is judged in (*"doubling exponentially is not the right
// frequency, it grows too quickly"*).
//
// `FolderFollow` now needs the same rule for `APP-CONVENTION-FILES` A10-1's
// timer. ⇒ **The rule moved here and `catchup.go` delegates to it**, rather
// than the follow loop growing a second implementation. The two loops differ in
// their *signal* and in their *band*, and not in the shape of the rule:
//
//	loop                  busy means                        band
//	catch-up (mirror)     recovered or incomplete > 0       5 s … 60 s … 10 min
//	folder follow (FILES) bytes pending, or a conflict      5 s … 60 s … 10 min
//
// ⚠ **A failed run is NOT busy, in either loop.** An unreachable counterpart
// backs off — hammering it converges nothing and is the shape A10-1's SHOULD
// names (*a holder found unreachable ends the byte leg toward that holder for
// this run*). *Busy* means **this side has work it can make progress on.**

// AdaptiveIntervalBand is one adaptive loop's four numbers. A band plus the
// `busy` signal is the whole rule; nothing else about a loop enters it, which
// is what lets two loops share one implementation and keep their own rates.
type AdaptiveIntervalBand struct {
	// Base is where a settled loop rests when a pass costs nothing
	// measurable, and is the floor of the derived ceiling.
	Base time.Duration
	// Min is the interval while there is work to do.
	Min time.Duration
	// Max is the HARD ceiling — the longest this loop ever waits, whatever a
	// pass costs. It is not the resting rate; see SettledCeiling.
	Max time.Duration
	// BackoffFactor is how fast a settled loop backs off. 2 doubles.
	BackoffFactor int
	// IdleDutyDivisor bounds what an idle loop may cost: the resting interval
	// is at least this many times one pass's duration, so a settled loop
	// occupies at most 1/N of the wall clock. 100 → 1%.
	IdleDutyDivisor int
}

// SettledCeiling is how far a loop whose passes cost passDuration may back off.
//
// Derived rather than constant, which is the correction the operator made to
// the first version of this rule. An idle pass costs ~0.24 ms/file
// (`SYNC-LIMITS` §1), so for a 100-divisor band based at a minute:
//
//	   files   pass    ceiling  steady-state duty
//	     10    ~0 s      60 s   negligible
//	  1,000   0.24 s     60 s   0.4 %
//	 10,000   2.4 s       4 min 1 %
//	100,000    24 s      10 min 4 %   (hard cap)
//
// An ordinary folder therefore rests at the base rate, while a folder big
// enough for a pass to actually cost something still backs away from it.
func (b AdaptiveIntervalBand) SettledCeiling(passDuration time.Duration) time.Duration {
	ceiling := passDuration * time.Duration(b.IdleDutyDivisor)
	if ceiling < b.Base {
		ceiling = b.Base
	}
	if ceiling > b.Max {
		ceiling = b.Max
	}
	return ceiling
}

// Next is the adaptive rule, as a pure function so it is tested without a
// clock.
//
// A busy pass drops straight to the floor: there is work and more is coming.
// Anything else backs off geometrically toward [AdaptiveIntervalBand.SettledCeiling].
//
// The ramp is a GRADIENT and `Base` is only where it starts, not a floor it
// snaps back to — an earlier version clamped the way up at the base, which made
// the loop jump 5 s → 60 s in one step the moment a burst ended, losing every
// rate in between, which are exactly the ones worth having while a copy is
// still trickling in. Recovery is deliberately asymmetric: back off gently,
// return to the floor in ONE step, because being slow to notice a burst is the
// failure a person feels and being slow to relax is not.
//
// The anti-churn floor is the last clause: the next wait is never shorter than
// the pass that just ran, so a loop can never occupy more than half the wall
// clock however far behind it is.
func (b AdaptiveIntervalBand) Next(current, passDuration time.Duration, busy bool) time.Duration {
	var next time.Duration
	if busy {
		next = b.Min
	} else {
		next = current * time.Duration(b.BackoffFactor)
		if next < b.Min {
			next = b.Min
		}
		if ceiling := b.SettledCeiling(passDuration); next > ceiling {
			next = ceiling
		}
	}
	if next < passDuration {
		next = passDuration
	}
	return next
}
