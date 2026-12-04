package workbench

import (
	"strings"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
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
// Bytes are a fourth check and a separate leg (F-14): the blob closure goes
// through `app/files` `get-request` on the file's own path (A5-1), which is
// why that entry is here even though no part of `pull` itself fetches a byte.
// [FetchFolderBytes] is the leg, and it is reachable by a person — `folder
// pull` runs it once the records have converged.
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
	var res []string
	for _, id := range folderIDs {
		if err := filesplane.ValidateFolderID(id); err != nil {
			continue
		}
		res = append(res, filesplane.ContentPrefix(id)+"*")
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
			// F-14's second leg, on A5-1's road: **a folder's bytes are read
			// THROUGH THE FOLDER.** `app/files` `get-request` on the file's own
			// path, served by [FilesGetRequest], under the read grant on that
			// path — which is the entry above, in TREE's frame, and that is why
			// A5-1's two entries are not redundant. This one is the
			// DISPATCHER's four dimensions (handler × operation × resource),
			// reaching the handler at all; the `system/tree` `get` is what
			// reaches the file.
			//
			// ⛔ **This entry was `system/content` `get` on a per-folder
			// namespace until 2026-11-25, and A5-1 withdrew that road** —
			// *"and no `system/content` entry"*. The interim was ours and
			// browser-rust's, built independently in Am. 4's gap, and each host
			// named its namespace differently, so a folder shared from one
			// could not be read by the other. ⭐ **The correction is the
			// reusable part: a namespace is storage, and storage decides
			// nothing.** It was a second authority for a fact the folder's read
			// grant already decides, and the cost of two authorities is the
			// cases where they disagree. `filesplane.ContentNamespace` survives
			// as *where `WriteFilesFile` puts the bytes* and appears in no
			// grant; `TestFolderPullSenderGrantsNameNoContentNamespace` is the
			// enforcement point.
			//
			// ⚠ **What this does NOT reach: a version the folder has moved
			// past.** A5-1 is explicit that the path serves what the folder
			// holds *now*. An older version's bytes are the versions grant's,
			// through `fetch-entities` (H-3) — which is entry 1's
			// `fetch-entities`, and a different question from this one.
			Handlers:   types.CapabilityScope{Include: []string{FilesHandlerPattern}},
			Operations: types.CapabilityScope{Include: []string{FilesGetRequestOp}},
			Resources:  types.CapabilityScope{Include: res},
		},
	}
}

// FolderFollowerGrants is [FolderPullSenderGrants] plus the one authority a
// **standing** follower needs that a one-shot pull does not: a subscription on
// this peer's revision head for each named folder.
//
// `ourPeerID` is the GRANTER's peer-id, and it is a parameter rather than
// something this function derives because the head path is a hash of the
// **qualified** prefix `/{granter}/files/{id}/`
// (`entitysdk.RevisionHeadPath` → `revision.PrefixHash`). ⚠ Pass the wrong
// peer and you get a well-formed grant over a path that exists nowhere: the
// follower's subscribe is refused, and the refusal names a hash rather than a
// folder, so it reads as a substrate fault.
//
// ⭐ **FILES A12-2 (2026-11-28) rules this shape, and it is the one built
// here.** *"The versions grant is `system/revision` `fetch` and
// `fetch-entities` on the folder's prefix, and `system/subscription`
// `subscribe` / `unsubscribe` on `system/revision/{H}/head`, `{H}` the prefix
// hash of the granter's absolute folder prefix. It names that one path and
// never `system/revision/*`."* The reasoning below was ours before the ruling
// existed (routed as the §5 ambiguity); it is now citable, and `--pull-only`
// is A12-2's other half — **a share without the versions grant does not get
// the head watch**, which is why the entry is here and not in
// [FolderPullSenderGrants].
//
// ⛔ **Scoped to the head PATHS and not to `system/revision/*`.** The whole
// `system/revision/` subtree on this peer is every prefix's history — other
// folders, the feed, anything else under version control — and a subscription
// grant over it would let a follower watch all of them. The head of one folder
// is one path, and one path is what this grants.
//
// The operations are `subscribe` and `cancel`, named rather than `*`: the
// handler also carries the delivery machinery, and a peer we invited to watch
// one path is not one we invited to manage subscriptions here.
func FolderFollowerGrants(ourPeerID string, folderIDs []string) []types.GrantEntry {
	base := FolderPullSenderGrants(folderIDs)
	if base == nil || strings.TrimSpace(ourPeerID) == "" {
		// `share nothing` must never be the most permissive state, and a
		// missing granter id would compute head paths for the empty peer.
		return nil
	}
	var headRes []string
	for _, id := range folderIDs {
		if err := filesplane.ValidateFolderID(id); err != nil {
			continue
		}
		headRes = append(headRes, entitysdk.RevisionHeadPath(ourPeerID, filesplane.ContentPrefix(id)))
	}
	return append(base, types.GrantEntry{
		Handlers: types.CapabilityScope{Include: []string{"system/subscription"}},
		// ⛔ **`unsubscribe`, not `cancel` — and this was wrong for as long
		// as the grant has existed.** The subscription extension's
		// operations are `subscribe` and **`unsubscribe`**
		// (`../entity-core-go/ext/subscription/subscription_handler.go`);
		// `cancel` is the name of `unsubscribe`'s INPUT TYPE
		// (`types.TypeSubscriptionCancel`), which is where the mistake came
		// from. F-12 lists the watch as `subscribe`, `unsubscribe`.
		//
		// ⚠ **It failed silently in the worst place.** A grant naming an
		// operation the kernel never dispatches refuses the one it does, so
		// a follower's `folder unfollow` could never cancel its
		// subscription at the granter — and `cmdFolderUnfollow` reports a
		// failed remote cancel as a *note* rather than an error, deliberately
		// and for good reasons, so the surface said what it always says. **No
		// go↔go gate could see it either**, because both ends read the same
		// wrong constant. Found by `entity-browser-rust` from our grant's
		// text against the subscription manifest, in the first
		// cross-implementation folder run (`W-28b-2`).
		Operations: types.CapabilityScope{Include: []string{"subscribe", "unsubscribe"}},
		Resources:  types.CapabilityScope{Include: headRes},
	})
}
