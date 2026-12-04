package shellcmd

// The host's RUN POSTURE — which payload kinds this build of entity-shell can
// execute — and the single seam a payload runtime would be added at.
//
// # Why this is its own file for a one-line answer
//
// `APP-CONVENTION-APPLICATION` R4 splits **exchange** from **execution**: a
// host that cannot run a payload kind is still a full participant in
// distributing it. That split is the reason this seat is a legitimate second
// implementation of the exchange plane at all, and `APP-4` — *a release of a
// kind the host cannot run is held, shown and served, not rejected* — is a
// conformance case **only a host that runs nothing can perform.**
//
// So "we run no payload kinds" is not a gap to be apologised for in a comment
// somewhere. It is a declared posture, it is load-bearing for a conformance
// case, and it needs exactly one home so that a surface, a verb and a future
// runtime cannot disagree about it.
//
// # The seam, stated precisely, because the question will be asked again
//
// Adding a payload runtime to this repo — an embedded web engine for
// `web-document`, the in-tree compute host for `compute-program` — is a change
// to **this function and nothing else on the exchange path.** Every reader in
// `entitysdk/application*.go` already takes `runnableKinds` as a parameter;
// none of them has a hardcoded posture to find and update. That was the point
// of threading it rather than baking it in.
//
// ⚠ **What a second build would have to keep true, and it is not automatic.**
// If a `webengine` build tag ever returns `web-document` here, this binary
// stops being able to perform `APP-4`, because `APP-4` needs a host that
// refuses. That is not an argument against building it — it is an argument
// that **both builds have to exist and both have to be exercised**, and that
// the conformance claim has to name which one it was measured on. A single
// build that runs everything would quietly delete a conformance case we
// currently cover for the whole cohort.
//
// The intended shape when it lands, so it is not re-litigated:
//
//	host_runtime.go          //go:build !webengine   → returns nil
//	host_runtime_web.go      //go:build webengine    → returns {web-document}
//
// and `make build` continues to produce the default, with the engine build a
// named, separate target. Nothing else in `shellcmd/` learns which one it is.

import "entity-workbench-go/entitysdk"

// HostRunnableKinds is the set of `payload_kind` values this build can
// execute. **It is empty, deliberately** — see the file comment.
//
// Returned as a fresh slice rather than exposed as a package var so a caller
// cannot append to the host's posture by accident. A posture that a caller can
// mutate is a posture that is not declared anywhere.
func HostRunnableKinds() []string {
	return nil
}

// HostProvidedCapabilities is what this build's runner would supply against a
// release's §5.1 `requires` list.
//
// Empty, and it stays empty while [HostRunnableKinds] is empty: R5 forbids a
// host providing an entry the release did not list, and a host that runs
// nothing provides nothing. Kept as its own function because R4 needs
// *understands the word* and *will meet it* to be separable facts —
// `entitysdk.KnownRequirements` is the first and this is the second.
func HostProvidedCapabilities() []string {
	return nil
}

// HostRunPostureNote is the one-sentence explanation a surface shows a person
// when a release is held and not run. Centralised for the same reason as the
// posture itself: the shell, the GUI and any future `-json` consumer should
// not each invent their own wording for a conformance posture.
const HostRunPostureNote = "this build runs no payload kinds, so every release is held, shown and " +
	"served onward rather than executed (APP-CONVENTION-APPLICATION R4)"

// assert at compile time that the kind constants this file reasons about are
// the SDK's and not re-spelled here. A kind name re-typed as a literal in a
// host is how two spellings of `web-document` end up in one tree.
var _ = []string{
	entitysdk.PayloadKindWebDocument,
	entitysdk.PayloadKindComputeProgram,
	entitysdk.PayloadKindEntityPeer,
}
