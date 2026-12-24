package entitysdk

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/peer"
)

// Tier: unit (TESTING-STRATEGY.md). It drives no peer and opens no
// session; what it pins is a classification, which is where this
// mechanism has actually been wrong.

// TestIsNoOpenConnection_EveryRoad pins each road [IsNoOpenConnection]
// reads, so that removing one fails here instead of in a background pass
// nobody is watching.
//
// # Why this test exists, which is not "for coverage"
//
// Until 2026-12-10 the dial-only refusal was classified by a function
// with **three** documented roads, **no test**, and a comment that had
// the roads the wrong way round: it called the `503` code road the
// legacy one that "no current peer emits", and the sentinel the only one
// this tree produces. Measurement said the opposite — the sentinel road
// does not fire for a remote target at all (see the arm below), and the
// `503` code road is the only one a real pass takes.
//
// ⛔ The dangerous consequence is a *simplification*: `ErrNoOpenConnection`
// is now literally `peer.ErrNoOpenConnection`, so reducing the whole
// function to one `errors.Is` looks like obvious tidying. It would stop
// classifying the only case that occurs, and the symptom is not an error
// — it is a shut laptop reported to an operator as a failed folder,
// which is the exact false alarm `IsNoOpenConnection` exists to prevent.
//
// ⚠ **What this test cannot tell apart, measured while writing it.**
// Deleting the *code-field* road alone does not fail it, because
// [Error.Error] renders the code in parentheses, so the message road
// rescues it. Removing both does fail it, verified by doing it. The two
// are therefore only distinguishable for an error that is not this
// package's `*Error` — which is the case that matters, since the message
// road is a fallback for exactly that. Stated rather than left for
// someone to find out by trusting a green run.
func TestIsNoOpenConnection_EveryRoad(t *testing.T) {
	remoteTargetShape := &Error{
		Status: 503,
		Code:   "no_open_connection",
		Message: "no session is open with 2K71o8L32v6u7fsVcfEskmNPxnJtspiAmviV46Z3xTsUDB, " +
			"and this dispatch may not begin one (dial-only)",
	}

	roads := []struct {
		road string
		err  error
		why  string
	}{{
		road: "the 503 code — THE ONE A REAL PASS TAKES",
		err:  remoteTargetShape,
		why: "measured 2026-12-10 against the kernel's dial-only option with this " +
			"tree's pre-leg guard disabled. If only this arm fails, the refusal for a " +
			"remote target is no longer being classified and every disconnected " +
			"folder is about to be reported as broken",
	}, {
		road: "the sentinel, wrapped",
		err:  fmt.Errorf("peer 2K71: %w", ErrNoOpenConnection),
		why: "the in-process road: shellcmd's own pass-level checks wrap it, and a " +
			"local dispatch returns it directly",
	}, {
		road: "the code in a 503's message only",
		err:  &Error{Status: 503, Code: "dispatch_failed", Message: "no_open_connection: nothing dialed"},
		why: "the defensive road, for a refusal that reaches us with the code in prose " +
			"rather than in the code field",
	}}

	for _, r := range roads {
		if !IsNoOpenConnection(r.err) {
			t.Errorf("road %q is no longer classified: %v\n  why it matters: %s",
				r.road, r.err, r.why)
		}
	}

	// ⭐ The arm that documents the measurement rather than assuming it.
	// A refusal raised inside the dispatcher crosses this boundary as a
	// response-shaped error, so the sentinel's chain does NOT survive —
	// `errors.Is` alone would miss it. Asserted, not narrated, so that the
	// day it becomes false somebody reads this comment.
	if errors.Is(remoteTargetShape, ErrNoOpenConnection) {
		t.Log("NOTE: a remote-target refusal now DOES satisfy errors.Is against the " +
			"sentinel. That is an improvement upstream, not a failure here — but the " +
			"doc comments in nodial.go and errors.go say it does not, and they should " +
			"be corrected together with this arm")
	}

	// The negative. A classifier that says yes to everything protects
	// nothing, and "do not count it as a failure" applied to a genuine
	// failure is the worse direction of this mistake.
	notRefusals := []error{
		nil,
		errors.New("no session is open"),
		&Error{Status: 503, Code: "connection_broken", Message: "the session dropped mid-send"},
		&Error{Status: 500, Code: "dispatch_failed", Message: "no transport profile for peer"},
		&Error{Status: 403, Code: "capability_denied", Message: "no grant"},
	}
	for _, err := range notRefusals {
		if IsNoOpenConnection(err) {
			t.Errorf("classified as no-open-connection and must not be: %v — a genuine "+
				"failure reported as 'we did not look' is silently dropped work", err)
		}
	}
}

// TestContextNoDialIsTheKernelsMark pins the adapter: our mark must BE
// the kernel's, in both directions.
//
// ⛔ Without this, a future edit that restored a private context key here
// would compile, keep every caller working, and silently stop the
// dispatcher from enforcing anything — the restriction would be back to
// "whatever the caller remembered to check", which is the state this
// repo was in for one day and for months before that.
func TestContextNoDialIsTheKernelsMark(t *testing.T) {
	plain := context.Background()
	if NoDialFrom(plain) {
		t.Fatal("an unmarked context reads as marked")
	}
	if handler.OpenConnectionOnlyFrom(plain) {
		t.Fatal("the kernel reads an unmarked context as marked")
	}

	marked := ContextNoDial(plain)

	// Ours is the kernel's: the dispatcher must see a mark we set.
	if !handler.OpenConnectionOnlyFrom(marked) {
		t.Error("ContextNoDial no longer sets the KERNEL's dial-only mark, so " +
			"core/peer.establishRemote will not refuse and nothing under a sub-dispatch " +
			"is restricted. This is the whole mechanism")
	}
	// And the kernel's is ours: a mark set by a handler reads here.
	if !NoDialFrom(handler.ContextOpenConnectionOnly(plain)) {
		t.Error("NoDialFrom no longer reads the kernel's mark, so a pass marked by a " +
			"handler would take this tree's unrestricted path")
	}
	if NoDialFrom(nil) {
		t.Error("NoDialFrom(nil) reads as marked")
	}

	// The sentinel is the kernel's variable, not a copy with the same
	// text. A copy would classify by neither identity nor errors.Is.
	if !errors.Is(ErrNoOpenConnection, peer.ErrNoOpenConnection) {
		t.Error("ErrNoOpenConnection is no longer peer.ErrNoOpenConnection, so an " +
			"in-process kernel refusal and this SDK's refusal classify differently")
	}
}
