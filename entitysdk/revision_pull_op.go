package entitysdk

import (
	"context"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// This file carries the two operations `PROPOSAL-APP-CONVENTION-FILES`
// F-11 and F-13 name, and they were both already on the wire — what was
// missing here was a caller.
//
// # ⛔ Why [RevisionClient.Pull] is not the road, even though it works
//
// `Pull` composes `fetch` → trie walk → `fetch-entities` → `merge` **on
// the caller's side**, and it converges correctly. F-11 added a MUST
// against exactly that shape (DRAFT 4):
//
//	"A host reaches `pull` as one dispatchable operation. §4.2 classes
//	it convenience, which means an implementation holding the content
//	store can compose it. It does not mean a host can assemble it from
//	`fetch`, `fetch-entities` and `merge` over dispatch … A host whose
//	kernel does not offer `pull` cannot keep F-11, and MUST NOT write
//	its own convergence walk in its place."
//
// The kernel's own handler gives the reason independently, and it is the
// one that bites rather than a style preference — folding the trie walk
// into one operation *"is what makes the operation chain-expressible;
// continuation transforms cannot iterate on the caller side"*
// (`../entity-core-go/ext/revision/pull.go`). So the caller-side
// composition cannot carry the **standing** leg at all: a subscription on
// the counterpart's head delivers into a continuation, and a continuation
// can dispatch one operation, not run a loop.
//
// ⚠ Both roads stay. `Pull` is still the right thing for a caller that
// wants the loop in its own process (its rounds are observable, which a
// benchmark and the two-peer burst tests use). [RevisionClient.PullOp] is
// the F-11 road, and is what anything in the `files/` plane uses.
//
// # One behaviour difference, and it is deliberate on the kernel's side
//
// A remote with no versions at the prefix is a **200 with status
// `remote_empty`** from `PullOp`, where `Pull` returns a 404
// `remote_empty` error. The kernel changed this on purpose at REVISION
// v3.13 — nothing failed internally, so the declared merge-result type
// carries the outcome — and a caller that treats "no versions yet" as an
// error reports a first sync against an empty counterpart as a failure.
// Branch on `Status`, not on `err`.

// PullOp is `system/revision:pull` as ONE dispatched operation — F-11's
// road for keeping a folder current.
//
// `params.Prefix` is the prefix on THIS peer; `params.Remote` is the
// peer-id to pull from; `params.RemotePrefix` is the prefix on *that*
// peer when it differs, which is the two-people case of F-7 (each
// person's copy is a folder of their own, with its own id, so the two
// prefixes are not the same string).
//
// # The per-call merge rule (REVISION 3.17 H-7)
//
// `params` is `system/revision/pull-params`, **not** `fetch-params`: it
// is every fetch field with the same meaning and the same CBOR keys,
// plus `Strategy` and `DeletionResolution`. Both are forwarded to the
// merge, **outrank every `merge-config` on this peer for that one
// merge**, and are never stored.
//
// ⭐ **This is the surface that makes a per-subject merge rule
// expressible at all**, and it exists because we reported that it was
// not. A `merge-config` is peer-wide and its `pattern` is matched
// against the path *relative to whichever prefix is merging*, so
// `files/{id}/` has already been stripped before the pattern is
// consulted — there was no spelling of *"the rule for this folder"*.
// The road before H-7 was to write a match-all config, pull, and delete
// it, which held a peer-wide rule for the length of the pull and was
// outranked by any more specific config. That road is gone; do not
// restore it. `workbench.PullFilesFolder` is the caller.
//
// A value this extension does not admit answers **400 `invalid_strategy`
// before anything is fetched**, so a bad rule costs no round trip. Note
// the asymmetry, which is a real trap: `keep-both` is a `Strategy` and
// never a `DeletionResolution`, so a caller that carries a rule onto
// the wrong field fails **only for a subject with a non-default rule**.
//
// ⚠ A `fetch-params` entity still decodes into `pull-params` with both
// rule fields absent, so an absent rule is not an error — it means the
// §5.1 cascade decides, which for a *folder* is the thing F-13 forbids.
//
// ⛔ **It refuses a client that targets a remote peer, because the
// direction would silently invert.** `pull` is dispatched on the
// FOLLOWER: the handler makes the outbound fetches itself. So
// `peer.Revision().PullOp(…)` means *I pull from them*, while
// `peer.RevisionAt(them).PullOp(…)` would ask **them** to pull from
// whoever `params.Remote` names — a different operation, needing a grant
// on their side, and indistinguishable from the intended one at the call
// site. This repo has shipped a direction inversion before; it is
// refused by name here rather than documented.
func (rc *RevisionClient) PullOp(ctx context.Context, params types.RevisionPullParamsData) (types.RevisionMergeResultData, error) {
	if rc.target != rc.ap.PeerID() {
		return types.RevisionMergeResultData{}, NewError(400, "wrong_dispatch_target",
			"pull is dispatched on the FOLLOWER — the handler makes its own outbound fetches. "+
				"This client targets "+rc.target+", so this call would ask THAT peer to pull. "+
				"Use peer.Revision().PullOp(…) with params.Remote = "+rc.target+" to pull from it.")
	}
	paramEnt, err := params.ToEntity()
	if err != nil {
		return types.RevisionMergeResultData{}, WrapError(500, "encode_request", "encode RevisionPullParams", err)
	}
	resultEnt, err := extDispatch(rc.ap, rc.revisionURI, "pull", "", paramEnt)
	if err != nil {
		return types.RevisionMergeResultData{}, err
	}
	result, err := types.RevisionMergeResultDataFromEntity(resultEnt)
	if err != nil {
		return types.RevisionMergeResultData{}, WrapError(500, "decode_result", "decode RevisionMergeResult", err)
	}
	return result, nil
}

// MergeConfig dispatches `system/revision:merge-config` (§4.4.18) — the
// canonical write path for the merge-config namespace, and the only one:
// §2.3 declares `system/revision/config/merge/{path,type}/*`
// handler-owned, and a raw `tree:put` there bypasses the write-time
// strategy rejection that the same section pins.
//
// ⚠ **A merge config is GLOBAL on this peer, not scoped to a prefix.**
// The spec's own pseudocode says so in as many words — *"Merge configs
// are GLOBAL (not prefix-scoped) per §3.1.1 + §5.1 — their `pattern`
// field matches trie-relative paths under any prefix, so the storage
// path itself is unscoped"* — and the `pattern` is matched against the
// path **relative to whatever prefix is being merged**, so a folder id
// is not even visible to it. Callers that mean *"the rule for this
// subject"* get the rule for every merge on the peer — and what they
// want instead is [RevisionClient.PullOp]'s per-call rule (3.17 H-7),
// which outranks everything written here for one merge and is never
// stored. This remains the right surface for a rule that really is the
// peer's, such as one keyed to a file type.
func (rc *RevisionClient) MergeConfig(ctx context.Context, params types.RevisionMergeConfigParamsData) (types.RevisionMergeConfigResultData, error) {
	paramEnt, err := params.ToEntity()
	if err != nil {
		return types.RevisionMergeConfigResultData{}, WrapError(500, "encode_request",
			"encode RevisionMergeConfigParams", err)
	}
	resultEnt, err := extDispatch(rc.ap, rc.revisionURI, "merge-config", "", paramEnt)
	if err != nil {
		return types.RevisionMergeConfigResultData{}, err
	}
	var result types.RevisionMergeConfigResultData
	if err := ecf.Decode(resultEnt.Data, &result); err != nil {
		return types.RevisionMergeConfigResultData{}, WrapError(500, "decode_result",
			"decode RevisionMergeConfigResult", err)
	}
	return result, nil
}

// MergeConfigSetPath writes a path-scope merge config under name.
//
// `name` is the storage key and `cfg.Pattern` is what actually selects
// paths — they are two fields and the kernel keeps them apart (the name
// is only the final tiebreak when two configs carry the same pattern).
// A caller that sets `name` and forgets `Pattern` writes a config that
// matches nothing and reports `set`.
//
// expectedHash gates the write CAS-style against the config's current
// binding; nil writes unconditionally. Re-issuing identical content
// answers `no_change` rather than rebinding.
func (rc *RevisionClient) MergeConfigSetPath(ctx context.Context, name string, cfg types.RevisionMergeConfigData, expectedHash *hash.Hash) (types.RevisionMergeConfigResultData, error) {
	return rc.MergeConfig(ctx, types.RevisionMergeConfigParamsData{
		Scope: "path", Name: name, Action: "set", Config: &cfg, ExpectedHash: expectedHash,
	})
}

// MergeConfigDeletePath removes a path-scope merge config, returning the
// merge cascade to its §5.1 step-3 default (`three-way`). expectedHash
// gates the delete CAS-style; nil deletes unconditionally.
func (rc *RevisionClient) MergeConfigDeletePath(ctx context.Context, name string, expectedHash *hash.Hash) (types.RevisionMergeConfigResultData, error) {
	return rc.MergeConfig(ctx, types.RevisionMergeConfigParamsData{
		Scope: "path", Name: name, Action: "delete", ExpectedHash: expectedHash,
	})
}
