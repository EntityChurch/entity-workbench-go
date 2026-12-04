package workbench

import (
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench/filesplane"
)

// files_pull_grants.go — the authorization the F-11 `pull` road needs, and
// which this repo shipped the road without.
//
// # Why this file exists at all
//
// `access_policy.go`'s [SyncSenderGrants] is the **mirror** road's grant
// set: subscription + content + local/files + tree, scoped to
// `local/files/{root}` prefixes. Nothing in it names `system/revision`,
// and the only `system/revision` grant anywhere in this repo's production
// code before this file was `shellcmd/cmd_revision_follow.go`'s, scoped to
// `fetch-diff` for the follow chain.
//
// So the folder road — `folder pull`, [PullFilesFolder], every `files/`
// plane measurement we have published — **had no grant set.** It worked in
// every test because both peers in the two-peer fixtures run
// `peer.OpenAccessGrants()`, which the fixture says plainly and for a
// reason that was sound when it was written: what was under test was
// convergence, and F-12 decides which grants a *share* carries.
//
// ⭐ **A wildcard in a fixture is a claim that authorization is out of
// scope, and it is only true until the feature ships.** This repo had
// already paid for that sentence once — [SyncReceiverGrants]'s own comment
// records the receiver direction every cross-peer test missed for the
// mirror road — and the pull road then shipped with the identical gap,
// because the note was filed as a fact about one road rather than as a
// rule about harnesses.
//
// # What the leader actually checks, read out of the kernel
//
// `pull` is dispatched on the FOLLOWER and the handler makes its own
// outbound EXECUTEs ([entitysdk.RevisionClient.PullOp] refuses a remote
// target for that reason). The authorization that matters is therefore
// what the **leader** demands of the follower's capability on those
// outbound calls, and there are three checks, in this order:
//
//  1. `system/revision` `fetch` at the leader's prefix —
//     `ext/revision/transfer.go` `CheckCallerPath("fetch", params.Prefix)`.
//  2. `system/revision` `fetch-entities` at the same prefix, per round of
//     the trie walk — same file, `CheckCallerPath("fetch-entities", …)`.
//  3. ⭐ **`system/tree` `get`, twice, and this is the one nobody would
//     guess.** `rootAdmitted` gates the snapshot on `historyReadable`,
//     which is `principalMayGet(prefix)` — a `system/tree` `get` on the
//     prefix, checked in TREE's frame rather than REVISION's
//     (`ext/revision/admit.go`). Then `newPathReader` asks the same
//     question **per leaf path** and drops every hash the principal may
//     not `get`.
//
// ⛔ **The failure mode of (3) is why it is worth this much prose: an
// unreadable hash is answered exactly as a hash that is not in the trie —
// `missing`, never a refusal.** core-go states the consequence in their
// `-20-d` §5: *a follower whose grant covers revision operations but not
// `get` on the prefix sees every hash as missing, and its pull ends 502.*
// So the symptom of a short grant is indistinguishable by eye from a
// substrate fault or from an empty counterpart, and `403` never appears.
//
// Bytes are a fourth check and a separate leg (F-14): the blob closure
// goes through `system/content` `get`, which is why that entry is here
// even though no part of `pull` itself fetches a byte.
//
// # The resource form, and why one pattern covers the prefix and its leaves
//
// `files/{id}/*` canonicalizes to `/{granter}/files/{id}/*`, whose §5.4
// prefix keeps the trailing slash — and the paths being checked are
// `/{leader}/files/{id}/` (the prefix, as `resolvePrefix` writes it) and
// `/{leader}/files/{id}/{rel}` (each leaf). The first is `HasPrefix`-equal
// to the pattern's prefix, so the usual *"a bare `a/b` is not matched by
// `a/b/*`"* trap does not bite here: every path this road names carries
// the slash. Written bare and never also as `/*/…`, per §PR-8 and the
// reasoning in [SyncSenderGrants].
//
// # What this grant set is NOT
//
// It is not a *share*. Nothing here decides who may receive a folder, or
// writes a record saying we offered one — that is F-12, it is arch's to
// rule, and the files plane has no share verb yet. This is the narrow
// answer to *"a counterpart is going to pull folder X from us; what is the
// least we must grant them for it to work?"*, and it is measured in
// `files_pull_grants_twopeer_test.go` entry by entry, positive arm plus one
// negative arm per entry, because a grant set justified by reasoning is how
// `SyncSenderGrants` came to carry three wildcards.

// FolderPullSenderGrants is what the peer PUBLISHING a files-plane folder
// must grant a peer that keeps that folder current with F-11 `pull`.
//
// One entry per check the leader performs, scoped to the named folders and
// to nothing else. An empty or all-invalid id list grants nothing and
// returns nil — *share nothing* must never be the most permissive state in
// the system ([SyncSenderGrants] carries the same guard for the same
// reason).
//
// The caller writes it with [SaveAccessPolicy], keyed on the follower's
// peer-id, **before** the two peers connect: the handshake is where a
// policy entry becomes authority, so one written mid-connection changes
// nothing until they reconnect.
func FolderPullSenderGrants(folderIDs []string) []types.GrantEntry {
	var res, contentRes []string
	for _, id := range folderIDs {
		if err := filesplane.ValidateFolderID(id); err != nil {
			continue
		}
		res = append(res, filesplane.ContentPrefix(id)+"*")
		// Both spellings, for the two checks the third entry's comment
		// explains: the bare namespace is the dispatch's resource target,
		// the subtree form is `-L`'s per-leaf check at
		// `{namespace}/{hex(H)}`.
		ns := filesplane.ContentNamespace(id)
		contentRes = append(contentRes, ns, ns+"/*")
	}
	if len(res) == 0 {
		return nil
	}
	return []types.GrantEntry{
		{
			// fetch and fetch-entities, named rather than `*`: `push`
			// lives on this handler too, and a folder we publish is not
			// one we have invited anybody to write.
			Handlers:   types.CapabilityScope{Include: []string{"system/revision"}},
			Operations: types.CapabilityScope{Include: []string{"fetch", "fetch-entities"}},
			Resources:  types.CapabilityScope{Include: res},
		},
		{
			// The admission read, in TREE's frame — the prefix for the
			// history and each leaf path for the hash. Also what carries
			// the counterpart's folder record to a puller:
			// `readCounterpartRule` dispatches `system/tree` `get` at
			// `files/{id}/.folder`, which is inside this same prefix.
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"get"}},
			Resources:  types.CapabilityScope{Include: res},
		},
		{
			// F-14's second leg, **scoped to this folder's own content
			// namespace** (`W-21s-1`, answered 2026-11-22). It read
			// `system/content` + `system/content/*` until then, which is
			// *every blob bound in the published namespace on this peer* —
			// other folders' bytes and anything else ingested there. Arch
			// named it: `A4-2` makes a grant over `system/content/*` for
			// another person a **MUST NOT**, because `content:get`'s resource
			// is a namespace and F-12's *"`system/content` `get` over the
			// folder's prefix"* names a grant that cannot be written. The fix
			// had to be on the WRITE side first —
			// `filesplane.ContentNamespace(id)`, where `WriteFilesFile` now
			// ingests — and this entry follows it.
			//
			// ⚠ **Measured, and by a test rather than by a verb.** F-14's byte
			// leg is `ContentClient.FetchBlobClosure` and the two-peer arms
			// drive it explicitly after the pull
			// (`files_pull_twopeer_test.go`, `files_pull_grants_twopeer_test.go`
			// — which has a negative half per entry). **No shipped verb runs
			// it**: a pull converges the RECORDS, and `files_file.go`'s
			// *listed-but-no-bytes* arm is where a reader lands today. So this
			// entry is exercised and the road it authorizes is not yet reachable
			// by a person — two different facts, and the second one is a row in
			// the handoff, not a caveat on the grant.
			//
			// **Two resource patterns for one operation**, which is not
			// redundancy — they are two different checks on the same call:
			//
			//   - `system/content` is the DISPATCH's resource target (§6.3
			//     requires `get` to name a namespace; the hashes travel in
			//     params). Dimension 3 matches the target exactly, and
			//     `system/content/*` does not self-match the bare prefix.
			//   - `system/content/*` is the per-leaf check `-L` added:
			//     `getAdmitted` asks `check_caller_path` for `get` on
			//     `{namespace}/{hex(H)}` in the content frame, so a grant
			//     that names only the namespace is refused **every single
			//     hash** — and the refusal is answered as a hash not held
			//     (`missing`), never as a 403.
			//
			// ⚠ So a grant set written against the pre-`-L` kernel reads as
			// correct and serves nothing. Scoping the leaf half further —
			// to the hashes of one folder's files — is the open question
			// `access_policy.go` tracks, and it is the same question for
			// both roads.
			Handlers:   types.CapabilityScope{Include: []string{"system/content"}},
			Operations: types.CapabilityScope{Include: []string{"get"}},
			Resources:  types.CapabilityScope{Include: contentRes},
		},
	}
}
