package entitysdk

import (
	"context"

	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/peer"
)

// nodial.go — "read only over a session already open", enforced **under**
// the dispatcher rather than in front of it.
//
// # Where the mechanism lives, and who owns it
//
// The dispatcher's, since 2026-12-10. This file is a two-function adapter
// over `core/handler`'s dial-only option and nothing else: the mark, the
// inheritance, the enforcement and the refusal are all the kernel's.
//
//   - [ContextNoDial] is `handler.ContextOpenConnectionOnly`.
//   - [NoDialFrom] is `handler.OpenConnectionOnlyFrom`.
//   - [ErrNoOpenConnection] **is** `peer.ErrNoOpenConnection`, the same
//     variable rather than a copy of its text.
//
// ⛔ **That last one does NOT mean one `errors.Is` is enough.** Measured
// 2026-12-10: a refusal for a *remote* target reaches this boundary as a
// `503` with code `no_open_connection` and `errors.Is` against the
// sentinel is **false**, because the refusal is raised in the dispatcher
// and crosses as a response rather than as a wrapped error. Always
// classify with [IsNoOpenConnection], which reads three roads and has a
// gate (`TestIsNoOpenConnection_EveryRoad`) whose whole job is to fail
// the tempting reduction to `errors.Is`.
//
// It is still not a protocol rule — nothing goes on the wire and no
// conformance row checks it. It is go's SDK-tier feature, which is the
// tier architecture ruled was right about it all along (B-505). We keep
// the SDK-facing names because they are our published surface and a
// caller should not have to care which side enforces this.
//
// # Why this file is three lines of code and used to be a mechanism
//
// Core `-I` had the mark; **0.8.4.15 removed it** on the ruling that
// *which of a peer's own dispatches may open a connection is that host's
// business, not the protocol's.* We had already shipped on it, so for one
// day the restriction was ours, enforced by the caller before each leg it
// issued. That version could not cover two things, and both are now
// covered:
//
//   - **A dial made by a sub-dispatch.** `handler`'s mark is read from
//     the calling handler's context as well as from `ctx`, so it reaches
//     a sub-dispatch at any depth — including one issued under
//     `context.Background()`, which `ext/compute` does. **That is the one
//     this repo missed for months**: the dispatch that dialled was the one
//     inside the extension, not the one in our loop.
//   - **The race** between our check and the dispatch. There is no window
//     left: `core/peer.establishRemote` is the funnel every
//     session-opening road passes through, and it reads the mark itself.
//
// Under the mark a dispatch rides an open session or is refused; no dial,
// no establishment seam, no store-and-forward, and no coalescing onto an
// establishment another dispatch started. A refusal writes no state —
// nothing was attempted, so nothing was learned about the target.
//
// ⇒ **Do not describe this as restraint-at-one-layer any more, and do not
// restate the old gap.** It was true for one day. `entity-core-go`'s
// hygiene gate (`TestEverySessionOpeningCallIsBehindTheDialOnlyFunnel`)
// parses `core/` and `ext/` and fails on a session-opening call outside
// the funnel, which is the enforcement point this claim now rests on.
//
// # ⚠ One clause where ours is NARROWER than the kernel's, on purpose
//
// The kernel carries a marked dispatch over an open session **in either
// direction** — including a reentry session the target dialled to us
// (`peer.openSessionTo` accepts `reentryEndpoint`). Our own pass-level
// checks accept an **outbound** session only, because a pass makes
// REQUESTS and a dial-by-address authorizes the dialer only (AP63), so
// their inbound connection is not a road we can read over. That
// distinction is the 2026-09-03 defect.
//
// So two checks of ours stay, and neither is the restriction any more:
//
//   - `shellcmd.CatchUpTriggered`'s pre-pass check — names the waiting
//     holder in the report without spending a dispatch.
//   - `shellcmd.noDialRefusal` — the same rule per leg, for a link that
//     drops mid-pass.
//
// **Whether a pass SHOULD read over a reentry session is a real open
// question and not this file's to settle.** Letting it would sync folders
// we currently skip; it would also turn a shut laptop's report from "we
// did not look" into an authorization refusal when the capability is not
// there. It is rowed, not flipped silently.
//
// # What is left owed
//
// `entity-core-go`'s option is go's, built ahead of the spec draft
// (`PROPOSAL-SDK-AN-OPEN-ONLY-EXECUTE-BEGINS-NO-SESSION-FOR-ANYTHING-IT-CAUSES-AND-NEVER-REACHES-THE-WIRE`,
// folding into `SDK-OPERATIONS` 1.20 once two kernels have built it). Two
// of that draft's clauses are **not** verified here: that a call's own
// result delivered to its `deliver_to` inherits the option, and that a
// continuation or subscription firing later is outside it. The second is
// the kernel's stated behaviour ("deferred work is not marked"); neither
// is exercised by anything in this tree, so neither is claimed.

// ErrNoOpenConnection is the dial-only refusal: a dispatch restricted to
// a session already open declined to proceed, because no such session was
// open to its target.
//
// It is `peer.ErrNoOpenConnection` — the kernel's own sentinel, not a
// copy — so a refusal raised under the dispatcher and one raised by a
// pass-level check in this tree classify the same.
//
// ⛔ **Do not count it as a failure.** Nothing was attempted. A
// background pass that treats it as one reports a shut laptop as a broken
// folder, and an operator who sees that will either act on nothing or
// stop reading the report. It is *"we did not look"*.
//
// Classify it with [IsNoOpenConnection], never by string.
var ErrNoOpenConnection = peer.ErrNoOpenConnection

// ContextNoDial marks ctx as belonging to work that may read only over a
// session already open.
//
// The mark is inherited by every sub-dispatch below it, at any depth, and
// is enforced by the dispatcher — so a caller does **not** have to check
// before each leg it issues, which is what this function used to require.
//
// ⚠ The mark is a local context fact. It is never on the wire and cannot
// arrive from one, so it restricts what THIS peer does and makes no claim
// about what the peer at the other end does.
//
// A marked context must not be reused for work that is allowed to dial.
func ContextNoDial(ctx context.Context) context.Context {
	return handler.ContextOpenConnectionOnly(ctx)
}

// NoDialFrom reports whether ctx carries [ContextNoDial]'s mark.
func NoDialFrom(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	return handler.OpenConnectionOnlyFrom(ctx)
}
