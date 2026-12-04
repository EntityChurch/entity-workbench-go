# Capabilities & grants

The four grant dimensions, what an absent one defaults to, the per-peer policy table, and the fixture wildcard that deletes a whole stage of the product from the suite.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- ⛔⭐ **A grant that names an operation the kernel never dispatches refuses the one it does, and it
  fails on the TEARDOWN leg where nothing is watching.** `FolderFollowerGrants` granted
  `system/subscription` × `subscribe, **cancel**` for as long as it existed. The extension's
  operations are `subscribe` / **`unsubscribe`**; **`cancel` is the name of `unsubscribe`'s INPUT
  TYPE** (`types.TypeSubscriptionCancel`), which is the whole origin of the mistake — and F-12 spells
  the watch `subscribe`, `unsubscribe`. ⇒ every follower's cancel was `403`, so `folder unfollow`
  left a subscription running at the granter. **Nothing here could see it:** both ends read the
  same wrong constant, no convergence gate exercises teardown, and the surface reports a failed
  remote cancel as a *note* (correctly — the local loop stops either way). Found by a second
  implementation **reading our grant's text against the subscription manifest**, never by running
  anything. ⇒ **When writing a grant, read the handler's `Manifest()` operation keys, not the type
  names beside them**, and gate it behaviourally — `workbench/files_follower_grant_ops_test.go`
  drives a follower that must both start and *stop* its watch. ⚠ See `TESTING-AND-SWEEPS.md`: the
  first version of that gate passed with the defect restored, because `Subscription.Close` was
  discarding the error.
- ⛔ **A6-1's member model DOUBLES the authorization surface of the follower model it replaces —
  n(n−1) policy rows for a ring against n−1 for a star.** A7-3 makes membership `pull` rung 1 under
  the **caller's** grant, so every member is a holder to every other and authors a row per
  counterpart: **6 rows at n=3, 90 at n=10.** The follower model's advantage — recorded in
  `files_pull_grants_twopeer_test.go`'s own header, *"the follower makes every call, so only the
  LEADER writes a policy entry"* — **is gone**, and the cost is nowhere in the amendment. Routed to
  arch 2026-11-28 (`W-28b-1`, our `-28-b`). ⚠ **Do not "fix" it by having a share imply a
  reciprocal grant**: that lets one peer's act author authority in another peer's name, which is
  the shape A7-2 exists to forbid.
- ⭐ **The first missing row's observable is GOOD, and both kernels agree on it — so key a harness
  on the inner code.** A member pair with only one policy row fails the reverse pull with
  **`502 remote_fetch_failed`** carrying **`403 capability_denied`, *"insufficient capability for
  handler scope"*** inside it. Prompt, with a reason — **not** the ~9 s `Unreachable` establish
  ladder a counterpart spent a session chasing. The `502` envelope is `revision:pull`'s, at eight
  sites in `../entity-core-go/ext/revision/pull.go`, **and core-rust does exactly the same**
  (`extensions/revision/src/lib.rs`; the sibling's own SDK test records *"502 remote_fetch_failed
  (inner 403)"*). ⚠ **Considered routing the envelope to core-go as a diagnosability note and
  dropped it**: the two kernels agree, so there is nothing to reconcile and a packet would have
  been a preference dressed as a defect. If it is ever raised it belongs at arch.

- **⛔ `system/capability` WAS NEVER REGISTERED BY THIS SDK, SO `revoke` ANSWERED 404 ON EVERY
  PEER WE HAVE EVER BUILT** — including every shipped binary, from the SDK's first commit until
  2026-11-23 (`717c3b1`). `[source]` `entitysdk/app.go` (the wiring, now there),
  `entitysdk/config.go::CapabilityConfig`. The four operations — `request`, `delegate`, `revoke`,
  `configure` — all returned **`404 no handler for path: system/capability`**.
  ⚠ **Three correct mechanisms hid it, and knowing them is the transferable part:** (1) the
  connect-time grant filter **drops** a policy entry naming a handler the peer does not register,
  so no grant of ours ever named it and nothing was ever refused for the want of it; (2) the half
  of the capability surface we use daily needs **no handler** — we write
  `system/capability/policy/{peer}` as a tree write (`workbench.SaveAccessPolicy`), so the policy
  road never goes near it; (3) the one operation that needed it belonged to the feature not yet
  built, so the gap and the gap's gate arrive together. ⇒ **An unregistered handler is
  indistinguishable from a working one until something dispatches to it.**
  ✅ **Gate:** `entitysdk/wired_handlers_test.go` — the registry against a **hand-written** list of
  what a default peer promises (a list derived from the registry would pass for an empty registry),
  plus a dispatch arm asserting only that the answer is **not** `no handler for path`. A 400 or 503
  is a pass: those are the handler deciding. AP133.

- **THE REVOKE ROAD, END TO END, AND THE THREE THINGS THAT ARE NOT OBVIOUS.** `[source]`
  `entitysdk/capability_withdrawal.go`, `workbench/withdrawal.go`.
  A root this peer issued is named from **core -K §5.1's issuance records** at
  `system/capability/issued/{hex(h)}` (`capability.IssuedRoot`), each binding resolving to the root
  token, whose `grantee` is an **identity hash** — derive it from a peer-id with
  `types.ComputePeerIdentityHashFromPeerID`, because the policy table is keyed by peer-id and these
  are two spellings of one party. Then:
  1. **The marker IS the revocation** (S-7). The handler also drops the token's storage-path
     binding and says in its own comment that this revokes nothing on its own — a path is an index,
     not evidence. ⇒ **There is no Level 0 substitute**; a tree write would bind a marker
     `IsRevoked` does consult, by a road that is not the operation.
  2. **The caller's grant must cover `system/capability/revocations/{hex(target)}`.** The target
     travels in **params**, where dispatch's resource dimension cannot see it, so the handler
     re-checks it itself — a grant scoped elsewhere revokes nothing and is refused 403.
  3. **Dropping an issuance record is NOT revocation** (-K §3.2). The root is then refused for want
     of evidence, and nothing records that anybody meant it to end.
  ⚠ **A fresh peer already holds ~9 issuance records** (configured authority it mints at
  construction), so any selection must filter by grantee or it will revoke the peer's own.

- **SELECTING WHICH TOKENS A WITHDRAWAL ENDS: OVERLAP, NOT EQUALITY, AND THE ERROR DIRECTION IS
  THE ARGUMENT.** `[source]` `workbench.GrantCarriesAnyOf`. A token's grant need not be byte-equal
  to the policy entry's — it may be an **attenuation**, and under §PR-8 one authority has more than
  one written form — so equality answers *no* for a token that plainly carries the withdrawn
  access, and **a wrong no leaves a live token behind.** Use the kernel's own
  `capability.PatternsOverlap`, whose error direction is specified: it *"may answer true more often
  than §5.2, never false."* A wrong **true** over-revokes, and a root is revoked whole anyway (the
  member recovers kept grants through `renew`/`request`), so **when the predicate is unsure it says
  yes.** An empty `include` means *everything*; `exclude` is deliberately **not** consulted, because
  an exclude can only narrow and narrowing is the unsafe direction here. `Peers` is not a dimension:
  it is the network dimension and a share never populates it.

- **A POLICY ENTRY HAS THREE STATES, NOT TWO, AND `configure` IS WHY IT MATTERS.** `[source]`
  `workbench.ReadAccessPolicy` (use this), `workbench.LoadAccessPolicy` (display callers only).
  `(AccessPolicy, bool)` collapses *absent*, *wrong type* and **bound-but-unresolvable** into one
  answer. `configure` **replaces** an entry, so a write over grants we cannot see removes them
  **without revoking them** and then reports the member's access ended — which is why
  `APP-CONVENTION-SHARE` §3.1 Am. 2 makes it a **MUST NOT**: an entry that cannot be read gets no
  step at all, not merely no narrowing step. D29's fourth instance, and the first applied before
  the bug rather than after it.

- **⛔ THE GRANT FOR A REVISION OPERATION IS NOT A REVISION GRANT — IT IS A `system/tree` `get`,
  AND THE REFUSAL NEVER SAYS SO.** `[source]` `../entity-core-go/ext/revision/admit.go`:
  `historyReadable` → `principalMayGet` → `CheckPathPermission("get", path, …, "system/tree", …)`.
  That read gates `versionReachable` (`diff`, `fetch-diff`, `find-ancestor`, `cherry-pick`,
  `revert`, `tag`), `rootAdmitted` (`fetch-entities`), and `newPathReader` applies it **per leaf
  path** to filter what is served. So a capability naming only `system/revision:<op>` passes the
  operation's own `check_caller_path` and then fails the admission of every version, snapshot and
  leaf it names. **Found three times in one session (2026-11-21) at three different doors, none of
  them looking related**: `shellcmd.installFollowChain` (shipped — `revision follow` answered `404
  base_not_found` on every advance, forwarded by the chain's merge as a 400 into a marker nobody
  watches), and the two sdk reds `TestTreeFollowSinceWiring_RevisionFetchDiff` and
  `TestContinuationMergeMode_MultiFieldFlatAssembly` (`404 version_not_found`).
  ⚠ **The two failure modes are a refusal AND A LIE, and the lie is what the refusal recommends**:
  with a base, `404 base_not_found: "caller may retry with base unset (full closure)"`; with the
  base unset, **200 carrying an envelope the per-leaf filter has emptied**, so a follower merges an
  empty source and every surface reports a healthy mirror. Both measured in
  `entitysdk/revision_fetch_diff_grant_test.go`; the production sets are
  `shellcmd.followChainGrants` and `workbench.FolderPullSenderGrants`. Routed as `A-21a-1`/`-2` and
  `K-21b-1`/`-2`.
- **⭐ THE F-11 PULL ROAD'S GRANT SET EXISTS, IS MEASURED, AND NEEDS ONE DIRECTION ONLY.**
  `workbench.FolderPullSenderGrants` (`workbench/files_pull_grants.go`): revision
  `fetch`+`fetch-entities`, tree `get`, content `get`, all scoped to `files/{id}/*` per folder. The
  2026-11-20 claim that *folder pull under scoped grants does not work* is **falsified** —
  `workbench/files_pull_grants_twopeer_test.go`, no wildcard anywhere, record + label + file +
  F-14's byte leg all arrive. Each entry has a negative arm, and what they measure is worth knowing
  before you debug one: no revision ⇒ `403 insufficient capability for handler scope`; **no tree
  `get` ⇒ `502 incomplete_fetch: 1 entities still missing, remote returned 0`, with no refusal
  anywhere in it**; no content ⇒ the folder arrives and the bytes do not (F-14's split); an
  ungranted folder ⇒ a clean `403` naming the path. ⇒ **Unlike the mirror road, pull needs
  ONE-DIRECTIONAL authorization** — the follower makes every call, so only the leader writes a
  policy entry (in every arm the follower granted the leader nothing). `access_policy.go`'s
  property 1 (*a sync is mutual authorization*) is true of the mirror road and **false of this
  one**; reading it as general gets you two policy writes and a confusing afternoon.
- **⚠ `system/content:get` NEEDS TWO RESOURCE PATTERNS, AND A SET WITH ONE SERVES NOTHING.** The
  dispatch's resource target is the bare namespace (§6.3), and `-L`'s `getAdmitted` additionally
  checks the caller's `get` on `{namespace}/{hex(H)}` **per hash**, in the content frame — a
  refusal answered exactly as a hash not held. So an entry must carry **both** `system/content` and
  `system/content/*`. Ours carried only the bare form on both roads until 2026-11-21, which reads
  as correct and serves no byte while reporting `missing`.

- **⛔ A GRANT ANSWERS *MAY YOU CALL ME*. IT NEVER ANSWERS *WHAT MAY YOU SAY* — and a handler that
  routes on its payload decides authorization where no capability check can reach.** Found
  2026-11-19 in `workbench/blob_resolve.go`: the file-delivery handler took the **source peer-id
  and path out of the notification**, a value the delivering peer composes, and matched the mount
  map on the **prefix alone**. Every peer whose folder this one had accepted holds exactly one
  grant — `workbench/blob-resolve:receive` — and that grant was enough to name *another* peer's
  folder prefix and have bytes written into that folder's directory, or a deletion applied to a
  file in it. The capability layer was working correctly the whole time: it authorized the call,
  which is all it is for. ⇒ **when a handler's effect depends on a field of the request, the
  identity that supplied the field is part of the authorization decision, and the handler is the
  only place that can make it.** Fixed in two halves (peer in the mount key · the notification's
  source peer must BE the delivering peer, with `hctx.Author == hctx.LocalPeerID` the named
  backfill exception and an **empty author refused rather than read as local**). Gates:
  `TestBlobResolveMountsAreKeyedOnTheSourcePeer`, `TestNoProductionCodeRegistersAWildcardMount`.
  ⭐ **The unsafe form is NAMED (`RegisterMountAnyPeer`) precisely so a gate can grep for it** — an
  empty-peer `RegisterMount("", …)` would have been the same hole with nothing to search for.
- **⭐ A SUBSCRIBER'S OWN SUBSCRIBE IS A RECEIVER-SIDE AUTHORIZATION, BY CONSTRUCTION.** `Sync`
  mints a delivery token whose grantee is the publisher, scoped to the subscriber's own handler;
  `EXTENSION-SUBSCRIPTION` §1.2 (*"A authorizes B's engine to deliver to A's handler"*) makes that
  the half we used to believe only `accept` supplied. So **`accept`'s policy row is not what makes
  a delivery possible** — it is the standing, operator-visible authorization that `access` lists,
  which a delivery token in the capability tree is not. Ruled 2026-11-19; the arms are in
  `shellboot/flow_e2e_test.go` and the reasoning is in `FOLDER-SHARING-AND-SYNC.md`.


- **⭐ `system/role:assign` MINTS NOTHING WHEN THE ASSIGNEE IS THE HOST ITSELF — and the
  assignment is still recorded.** ROLE DRAFT 2's **RD-SELF**: the host already holds every
  authority in its own context (core §5.5 root trust), so a token it minted for itself at a
  caller's request is **stored authority** (core §6.2 rule 3) that is never presented and grants
  nothing. Symptom when this surprises you: `Assign` returns 200 with an `AssignmentPath` and an
  **empty `DerivedTokens`**. ⛔ *Minted nothing* is not *refused* — a surface that treats an empty
  `DerivedTokens` as failure reports an error for an operation that succeeded, and one that skips
  binding the assignment loses the record of who holds the role. Gate:
  `entitysdk/role_test.go::TestRoleClient_AssignToTheHostItselfMintsNothing`. The same rule
  refuses a `:delegate` naming the host, by name, with `400 invalid_params`.
- **⚠ THREE OF OUR ROLE TESTS BROKE ON RD-SELF BECAUSE THEY ASSIGNED THE HOST TO ITS OWN ROLE AS A
  SHORTCUT**, with a comment admitting it: *"we use the local peer's own identity hash for
  simplicity. In practice this would be a remote peer's identity hash."* **A convenience that
  stands in for the real case is a test of whatever the kernel later decides that case means.** One
  of the three did not fail an assertion but **panicked on `DerivedTokens[0]`**, which presents as
  a crash in our SDK rather than as a kernel answering differently — so index a result slice only
  after checking it, in a test as much as in product code. `anotherPeersIdentity(t)` is the helper;
  a whole second peer, because a synthesized hash would also have to avoid colliding with the
  host's and avoid the zero hash (which `assign` refuses at the role layer per SEC-18).
- **`system/role:delegate` is live, and its context and role name ride the RESOURCE PATH, not the
  request body.** `RoleDelegateRequestData` dropped its `Context` and `Role` fields in ROLE
  DRAFT 2 — the handler reads them back out of the delegator's assignment path
  (`ParseAssignmentPath`), so the body fields were restating what the path said. **`scope` is now
  required**: an empty or nil scope is `400 invalid_delegate_request`, because a delegation
  carrying no grants is meaningless. `entitysdk.RoleClient.Delegate` refuses that by name rather
  than spending a round trip, and the old *"the Go handler returns 501 not_implemented"* note is
  gone.
- **AN ABSENT CAPABILITY DIMENSION IS A DEFAULT, NOT AN ABSENCE — AND HERE THE DEFAULT IS "THIS
  PEER ONLY"** (AP85–AP87, 2026-09-10). The kernel made the executing handler's own grant the
  gate on outbound sub-dispatch (0.8.2.19 Delta E1 / F67). §5.2 Dimension 4 defaults an absent
  `peers` scope to `{include:[local_peer_id]}` and **still checks it**, so `blob-resolve` — which
  had never declared one, correctly, because nothing used to consult a handler's internal scope
  outbound — became able to fetch only from itself. **Every file transfer in the product
  stopped**: `make twopeer-sync` 35 checks / 18 failed, not a byte in either direction, *with
  `OpenAccess: true` as well as without* — `peer.OpenAccessGrants()` has the same hole, so the
  cohort's development wildcard is not open access under E1.
  Four things to carry, each of which cost real time:
  **The scope lives in ONE place** — `workbench.BlobResolveInternalScope`, read by the manifest,
  by the chain capability `Sync` mints, and by the migration. Widen it there or not at all.
  **A DELIVERY AND A BACKFILL RUN THE SAME HANDLER UNDER TWO DIFFERENT AMBIENT GRANTS.** A
  catch-up originates locally, under the peer's installed handler grant; a subscription delivery
  runs under the subscription's `dispatch_capability`. Fix one and the symptom is *"`resync`
  works, live delivery does not"*, which reads as a subscription fault and sends you to the wrong
  half of the system. When a handler has more than one entry point, enumerate the ambient
  authority of each.
  **HANDLER GRANTS ARE INSTALL-ONCE, so a manifest change reaches no peer that already exists** —
  and **every test in this repo runs on a memory store, which always mints fresh**, so the
  manifest fix alone is green everywhere and inert on every real machine.
  `entitysdk.AppPeer.RemintHandlerGrant` runs from `Bootstrap`, idempotent **by content** (the
  mint embeds a `CreatedAt`; an unconditional re-mint moves the grant's content hash every
  launch). Gate it across a **process** boundary, with a control arm that installs the OLD shape
  and asserts the failure — without which it passes against a build where the field does nothing.
  Generalise past capabilities: **anything the kernel writes once at construction is invisible to
  a suite whose fixtures are all freshly constructed.**
  **When a whole suite goes red at once with an authorization code, suspect the authority model
  changed before you suspect your diff.** *Everything* is not the shape of a code change.
  Still open and not ours: E1 also strands `system/revision:pull` and the tree-follow fetch-diff
  (4 `entitysdk` tests, confirmed pre-existing by stashing our fix). That handler declares no
  `InternalScope`, so it takes the kernel's `defaultHandlerSelfGrant`, which omits `Peers` on
  purpose — while `pull`'s whole job is to reach another peer. Routed:
  `docs/status/ROUTING-2026-09-10-a-entity-core-go-e1-breaks-cross-peer-ops.md`, core-go tracker
  rows 15–16. **Do not shim it locally** — that hides a cohort-wide question.
  ⛔ **IT IS 20 TESTS AND NOT 4, AND SIXTEEN OF THEM DO NOT CARRY THE E1 CODE** (measured
  2026-09-15). The sweep is **8/10, 20 failures**: 4 in `entitysdk` showing `403 capability_denied`
  outright, and **16 in `shellcmd`** — the `TestE2E_*` local-files replication family — showing
  `502 remote_fetch_failed` at `failed_uri=system/revision` with **zero `capability_denied` in the
  entire log**. Same cause. `ext/revision/pull.go:91-93` formats the downstream failure as
  `status=%d` and **drops the code**, and `ChainErrorLostData` has no message field at all, so the
  403 survives only in a response nothing logs: `revision:pull` answers
  `502 (remote_fetch_failed): revision/fetch on <peer>: status=403`, recoverable **only by running
  one test by hand**. ⭐ **This session re-verified the prior handoff's "all 20 are E1", concluded
  from the logs that the 16 were NOT, and held that until the hand-run refuted it** — so the
  artifacts actively support the wrong conclusion, which is why it is routed
  (`ROUTING-2026-09-15-h-…`, core-go row **21**) rather than just noted. **And they are NOT
  load-dependent**: 4 of the 16 run alone, 56 s, 4/4 fail, one reporting the receiver's revision
  head still at `ecf-sha256:0000…`. Do not reach for this file's three documented load-dependent
  tests to explain them. `[not measured: that all sixteen share the one cause — four were re-run,
  twelve are inferred from the same suite, handler and code.]`
  ✅ **CLOSED BY CORE-GO 2026-09-17, and the inference above was right: 16 of the 16 went green on
  one fix.** `ext/revision` declares an `InternalScope` (entry 1 reproduces the default self-grant
  verbatim; entry 2 gives `system/revision` `fetch`/`fetch-entities` a peers wildcard — narrow in the
  three dimensions a handler can name, wildcard only in the one it cannot), `OpenAccessGrants` grew
  its `Peers:["*"]`, and `pull`'s 502 wrapper now carries the downstream code. **Measured here against
  their tree: `shellcmd` 16 → 1, `entitysdk` 4 → 2, sweep 20 → 6.** *Do not shim it locally* was the
  right call and this is the payout.
  ⛔ **WHAT REMAINS IS A DIFFERENT HANDLER AND A BIGGER QUESTION — core-go tracker row 23.** Entry 2
  deliberately does not carry `fetch-diff`, and that is not the gap: a **continuation** step whose
  target is remote is denied whatever the operation, because the advance executes as
  `ext/continuation`'s handler, which declares no `InternalScope` at all. Measured: widening the
  step's own minted credential to `Handlers:["*"] Operations:["*"]` changes nothing, so the credential
  is not the limiting factor — under E1 a target-minted credential relaxes Dimension 4 and **cannot
  supply a grant**, which is exactly what `EXTENSION-CONTINUATION` §4.2 case 3's `dispatch_capability`
  was the mechanism for. **Three tests measured with that shape** (all `entitysdk`). A fourth red,
  `shellcmd`'s `TestInstallRevisionMirrorChain_…`, is a continuation mirror chain that delivers
  nothing and, hand-run, carries **no code and no chain-error marker at all** — consistent, *not
  established*, and deliberately not folded in: this file's own row-21 entry is about that exact
  inference going wrong in the opposite direction. **Held, not routed** — it blocks nothing shipped
  and that tier is at a release cut.
  ✅ **THE FOURTH RED WAS NOT THIS AT ALL, IT WAS OURS, AND GROUPING IT HERE IS WHAT COST THE WEEKS
  — CLOSED 2026-11-25 (`G-25b-2`).** The test installed the mirror chain and never bootstrapped it,
  which no caller does. **Now two checks** — `…MirrorChain_DeliversIntoPublisherNamespace`
  (bootstraps; green in 1.5 s, not a 21 s timeout) and
  `…MirrorChain_WithoutBootstrapRefusesObservably` — plus the mechanism one layer down in
  `entitysdk/mirror_admission_test.go`, and the requirement documented on the installer itself.
  **`shellcmd` is fully green.** ⇒ **The reasoning failure and its rule are `AP138`; read it there,
  not here.** This row keeps only the correction it owes: *the three above are a measured cohort,
  this was never a member of it, and `consistent, not established` was the hedge that let it sit.*
  ⭐ **2026-10-01: THE MECHANISM IS NOW LANDED NORMATIVE TEXT, SO THIS STOPPED BEING A QUESTION AND
  BECAME AN IMPLEMENTATION DEFECT — and the "credential is not the limiting factor" measurement was
  right for a reason nothing could name at the time.** Two sentences arrived: **`0.8.3.2`** — the
  serve bound is the ceiling on a caller-serving access, is *the handler's own grant when no
  `max_scope` is declared*, and **a handler whose caller-serving reach exceeds its own grant MUST
  declare `max_scope`**; and **`EXTENSION-CONTINUATION` 1.26 §3.6b** — the advance's Level 2 is
  `check_caller_path` with `dispatch_capability` as the principal capability **and the target
  handler's serve bound as the ceiling**. ⇒ widening the credential could never have worked: the
  credential is the principal half, and the half that denies is the **ceiling**, which is
  `ext/continuation`'s own `Peers`-less default grant. Measured in their tree: `ext/continuation`
  declares **neither `InternalScope` nor `MaxScope`** (grep both over `ext/continuation/` — zero
  hits), while `ext/revision` got exactly that treatment on 2026-09-17 and that is the fix that
  closed 16 of ours. **The remedy is named, is theirs, and has a two-week-old precedent on a sibling
  handler in the same tree.**
  ⭐ **And the control arm exists now, for free, as a side effect of AP118.**
  `TestContShard_JoinEqualsHostManaged` is a **single-peer** continuation fork → join barrier →
  stitch dispatch, three generations, two engines, checked against a Life oracle with an
  anti-vacuity arm — it was red for AP118's reason and is now green. So the falsifier and its
  control differ **only in the peers dimension**: same handler, same mechanism, local passes,
  cross-peer refused. Routed 2026-10-01 with both arms. **Still do not shim it locally.**
- **A HANDLER WITH NO GRANT IS NOW A HANDLER NOTHING CAN CALL** (AP118, fixed 2026-10-01).
  `0.8.3.13` made §6.8's presence check a **dispatch gate**: the grant entity at
  `system/capability/grants/{pattern}` must exist and validate, or the EXECUTE is
  `403 permission_denied` with **no fall-back to the caller's capability**
  (`ENTITY-CORE-PROTOCOL` §6.8 presence; the refusal site is core-go
  `core/protocol/execute.go::loadValidatedGrant`). `RegisterHandler` wrote the grant only
  for a non-empty `InternalScope`, so every nil-scope handler became dead on arrival —
  **17 of 25 sweep failures, wearing four different faces** (subscriptions accepting and
  never delivering, `shell tail` / `inspect watch` timing out, compute drop-down returning
  `compute/error`, chains stalling). **The shape to write for a handler that needs no
  authority is the EMPTY `grants` array**, which §6.8 blesses by name as *the ceiling of
  nothing* — presence is what dispatch requires, and neither `ValidateStructure` nor
  `VerifyHandlerGrant` requires a non-empty set. Now a check, in both directions
  (`register_handler_test.go`, `subscription_bridge_test.go`).
  **And bind the signature, do not merely store it.** Validation resolves it from the
  grant's content hash through `types.LocalSignaturePath`, so a grant whose signature is
  only in the content store fails identically to one never written — and **this is
  invisible in every test in this repo**, because `loadValidatedGrant` skips validation
  when the dispatcher has no local identity wired. `handler_grant_remint.go` had the
  correct shape and the reason in a comment; `mintHandlerGrant` was the second writer and
  did not.
  ⚠ **When a whole suite goes red at once with an authorization code, read the kernel's
  commit log before your own diff** — the entry above says this and it was right twice.
- **SHARING ONE FOLDER USED TO GRANT A READ OF THE WHOLE TREE** (AP90, fixed 2026-09-10).
  `workbench.SyncSenderGrants` carried `Resources: ["*"]` on three of its four entries, and the
  reconciler writes that row verbatim — so *"share this folder"* authorized every entity and
  every mounted file on the machine. Measured across the wire
  (`shellboot/share_scope_probe_test.go`): a file from an unshared folder came back, **including
  its `content` hash**, which is the next thing `system/content:get` needs. Its doc comment
  claimed the set was "the minimum established by" a delegation test — true of the **handler
  list**, false of the resources, because that test's negative arm drops a whole handler and
  never narrows a cell. **A grant has four dimensions and "minimal" is a claim about all four.**
  Now derived per folder from `workbench.SharedScope`, which carries **this peer's `LocalRoot`
  and the OWNER's `FolderID`** — derive either from the other and you name an id nobody holds on
  any folder received and republished under `both`.
  **`system/content` IS scopeable and we are not scoping it** — an earlier version of this bullet
  said the opposite and was wrong. `EXTENSION-CONTENT` §6.4.2 binds each hash into the tree at
  `{namespace}/{hex(H)}` (lookup is one `tree:get`), and §6.4.1 makes namespace-scoped topology a
  **MUST for multi-party deployments**; the flat mode we run — bare `system/content` namespace, no
  `system/content:ingest` call anywhere in this tree — is the opt-in single-trust-domain one that
  the same section says MUST NOT be the default and calls **"out-of-spec and security-defective"**
  for multi-party. **Not fixable here alone:** core-go implements the ingest binding
  (`bindHashTreePresence`) and **not** the get consult (`handleGet` is a bare store lookup), so
  scoping our grant narrows which label we may claim, not which bytes we may get. Both halves are
  routed.
  **AND FOR MOUNTED FILE BYTES IT IS NOT OURS AT ALL — `local/files` IS THE CHUNKER AND IT NEVER
  CALLS `ingest`** (measured 2026-09-10 on an operator question; the framing was the finding).
  `ext/localfiles/watcher.go:327-345` runs FastCDC and `contentStore.Put`s the blob and every chunk
  **directly**, so `bindHashTreePresence` — the only writer of the §6.4.2 binding — is *unreachable
  for file bytes whatever the app tier does*; and `DOMAIN-LOCAL-FILES` §3.1 pins that handler's
  internal scope to the **bare** namespace, so it is conformant while §6.4.1 says that topology MUST
  NOT be the default. **The party that holds the path→grant relation is the party doing the
  chunking**, which is why the namespace is `local/files`'s to derive (from the mount root — already
  the boundary a share names) and not an application's to remember. Asks: arch **A-20**, core-go row
  **20**, packet `ROUTING-2026-09-10-e-…`. **Do not scope our own grants before A-20 answers** — a
  product that looks namespace-scoped while every file byte stays unbound has deleted the only signal
  that the boundary is missing. We *do* chunk for our own documents at three sites
  (`workbench/markdown_view_model.go:178`, `mount_sweep.go:209`, `ingest_tree.go:140`) using their
  `chunker.ChunkFastCDC` at `types.DefaultChunkSize`, so the bytes agree by construction; what those
  sites cannot do is know a namespace.
  **Until all of that lands the tree grant is the operative boundary** — widen it and you have
  re-opened this. `ShareOfferPrefix+"*"` is the one wildcard left and is named in the source as a
  known disclosure. Note `APP-CONVENTION-SHARE` §2.2 had already ruled this — *"`target` is what
  the grant's `resources` scope covers"* — so it was non-conformance, not just a leak; A-14 asks
  arch whether that rule is conformance-checkable, since nothing anywhere compared the two.
- **A WILDCARD TEST FIXTURE DELETES A STAGE OF THE PRODUCT FROM THE SUITE** (AP63). Every
  cross-peer test in this repo — twenty-four of them — runs under `peer.OpenAccessGrants()`, so
  the whole suite establishes that the transport works and **nothing at all** about permission.
  The kernel's per-peer mechanism is the V7 v7.62 §8 policy table at
  `system/capability/policy/{peer}`, unioned into the grant set by `AssembleInboundGrants`, keyed
  on `hex(identityHash)` **or the Base58 peer-id** or `default`; it had zero uses here. Turning
  the wildcard off surfaced four things, all measured in `shellboot/policy_probe_test.go`:
  **(1) a sync is MUTUAL** — the receiver dispatches in to subscribe and fetch, the publisher
  dispatches back to deliver, so both need an entry naming the other, and one direction alone
  gives you an accepted subscription and an empty folder; **(2) the grant is assembled at
  HANDSHAKE**, so a policy written on a live connection is inert until it is re-established;
  **(3) the peer that DISPATCHES is the peer that must reconnect** — a granter's reconnect does
  nothing for the grantee, who uses its own pooled outbound connection; **(4) a dial-by-address
  authorizes the DIALER ONLY** (`sendReciprocalGrant` is gated on
  `EstablishedViaRendezvousKey()`; *"a dial-by-address is asymmetric — one party requested
  service"*), so a two-way sync needs both peers to dial, each after the other's policy exists.
  The operator recipe is `docs/architecture/USAGE-SHARE-A-FOLDER.md`. The generalisation to
  carry: **when a fixture disables a mechanism wholesale, that mechanism has zero coverage
  however many tests run through it**, and the gap is invisible because everything downstream
  passes.
- **Mirroring another peer's subtree needs a capability that names their namespace.** The
  owner self-cap's `Resources: ["*"]` is peer-**local** under §PR-8, so `tree:merge` 403s on
  every `/{them}/…` target. Use `AppPeer.MintMirrorCapability` +
  `Executor.executeAs`; the destination itself comes from the publisher's signed
  published-root via `AppPeer.MirrorDestination`, never from a caller-chosen string.
- ⛔ **A signature in the content store is not a findable signature — and the reason is stronger
  than "findable": an unindexed detached signature is UNADDRESSABLE.** *(Corrected 2026-11-11: the
  first version of this entry said "a verifier resolves through the location index," which is wrong
  about who reads what. The conclusion held; the mechanism matters, because the loose version
  invites the belief that a content-store row is merely inconvenient to reach.)*
  - A content store is addressed **by content hash**. A capability's granter and grantee are
    hashes *carried inside the cap entity*, so an identity is an ordinary `Get`. A detached
    signature's hash is named by **nothing**: its content is `{target, signer, signature_bytes}`,
    and `signature_bytes` cannot be recomputed without the private key. **No verifier can derive
    the hash to look it up.** That is why the §3.5 invariant pointer exists.
  - **`VerifyChain` never touches the location index.** It reads only `included`. What reads the
    index is the **bundler on the signing side** — `CollectChainBundle` → `findBoundSignature`,
    resolving `/{signer_peer_id}/system/signature/{target_hex}` — which is what *assembles*
    `included`, and which treats an absent pointer exactly like an absent signature.
  - ⇒ **There are exactly two ways to make a detached signature reachable, and the bug was using
    neither:** bind it at the pointer (for anything verified later or by someone else), or hand it
    to the caller for `included` (what `mintSubscriberToken` does, and what the kernel's own
    `mintDeliverToken` does by returning cap + sig + identity together).
  - ⚠ **Two path helpers, and checking that they agree is the step to not skip.** We bind the
    relative `types.LocalSignaturePath`; the bundler resolves the absolute
    `types.InvariantSignaturePath(signer, target)`. They meet only because `Peer.LocationIndex()`
    returns the **namespaced** index, which qualifies an unqualified path to `/{localNS}/…`, and
    `localNS` is the same derivation the bundler performs from the signer's public key. Bind
    through the raw inner index instead and you write a key nobody reads, silently.

  A verifier that finds no pointer reports *no signature found*, which is byte-identical to the
  report for a capability nobody ever signed. **Both of our mint paths persisted and stopped for
  months**
  (`entitysdk/capability_mint.go`, and the owner self-capability in `entitysdk/app.go`): the
  signature was present, correct and cryptographically valid, and invisible. The binding to make
  is the one the kernel's own peer bootstrap performs for its owner capability — set the pointer in
  the location index, do not merely put the entity.
  ⚠ **It stayed invisible because nothing verified a locally-minted capability.** The day the
  kernel began verifying a stored dispatch capability at continuation install, **ten SDK tests went
  red in one run** with a refusal whose own text — *no signature found* — pointed at the wrong
  conclusion: the natural reading is *we are not signing*, and we were. **The generalisation worth
  more than the fix: a check that has never been reached is indistinguishable from a check that
  passes**, so an authority you mint and nobody validates is an authority of unknown shape. If you
  add a mint path, make something verify its output in the same session.
  ⛔ **And the rule is NORMATIVE and was readable the whole time — cite the spec, not the kernel.**
  `ENTITY-CORE-PROTOCOL` §3.5 has said since **v7.44** that a capability token which can appear as
  a link in a chain *transported and re-verified away from its issuer* **MUST** have its signature
  discoverable at the invariant pointer, and it states the rationale we reconstructed from scratch:
  *"the only general, peer-agnostic mechanism that finds a detached signature to bundle it into
  transport is the invariant pointer path constructed from (signer, target) … this binds the
  extension that locally mints such a cap."* §7.45 generalizes it as **discovery locality**:
  anything core machinery must *discover* rather than fetch by a held hash is either
  observationally recorded or reachable by a core-general constructable path, and relying on an
  extension-private scheme is named as the defect class. ⇒ **the fix was found by copying the
  kernel and the authority is the spec**, which is the D12 failure mode exactly — *read canonical
  sources*. When a neighbour's code answers your question, go find the sentence that made them do
  it; if there is none, that is a different and bigger finding.
  ⚠ **And the operation the specification names for this does not exist here** — a kernel gap, not
  a spec gap: §6.2's signature handler is fully specified down to its error ladder. The guidance that a
  load-bearing type should be created through its owning handler's operation points at
  `system/signature:keep`; there is no signature extension in the Go kernel, so there is no handler
  to route to and the binding is direct. Expect that to change, and keep the write in one helper so
  it is one edit when it does.

## ⭐ The one sentence 73 failures across three suites turned out to be (2026-11-22)

> **Content this host holds and has not bound at `{namespace}/{hex(H)}` is unservable to
> anybody, ITSELF INCLUDED.**

`EXTENSION-CONTENT` §6.4.2 binds each *ingested* hash into the tree at that path; §6.4.1's
namespace-scoped topology — **a MUST for any multi-party deployment** — makes `system/content:get`
serve a hash **only** when it is bound under the namespace the caller named. core-go implemented
that consult in November; before it, any hash the peer held was served, so every road in this
tree was built on the flat behaviour. **The store is where bytes live. The binding is what makes
them addressable.** One cause, five messages (`blob … not delivered`, `did not materialize`,
`never reached`, `precondition: the seed never arrived`, `this peer does not hold …`) — count the
cause, not the rows.

**It decomposes into three roads with three different right answers, and that is the part worth
carrying:**

| road | answer | why |
|---|---|---|
| a mounted file's bytes | **MUST NOT be bound.** Read through the folder: `local/files:read` then `local/files:get-request` | `DOMAIN-LOCAL-FILES` v1.6 DRAFT 4 §3.2 — the folder grant IS the byte grant; a content namespace would give one fact two authorities |
| a published root's closure | **MUST be bound**, by the publishing act | §6.5.3 makes the closure of `root_hash` a publish-side MUST, and *publication is the explicit act that makes bytes hash-addressable* (§3.4's words for the folder case) |
| a mirror's carried bodies | **bound**, by the gather | a mirror exists to be read by a third party, and a third party reads by hash |

⇒ **Before adding any by-hash read, ask which of the three it is.** The question is not *do we
hold it* but *did anybody publish it*.

## ⛔ `system/content:get` needs TWO resource patterns, and one of them refuses silently

- `system/content` — the **dispatch's** resource target (§6.3: `get` names a namespace, the
  hashes travel in params). Dimension 3 matches exactly, and `system/content/*` does **not**
  self-match the bare prefix.
- `system/content/*` — **`-L`'s per-leaf check**: `getAdmitted` asks `check_caller_path` for `get`
  on `{namespace}/{hex(H)}` in the content frame, so a grant naming only the namespace is refused
  **every single hash**.

⚠ **And the refusal is answered as a hash NOT HELD, never as a 403.** So the symptom of a
one-pattern grant is a reader being told *"this peer does not hold ecf-sha256:…"* about content
the publisher is serving correctly. **Three grant sets in this repo learned this independently**
— `files_pull_grants.go` (2026-11-21), then `public_site_grants.go` and two test harnesses
(2026-11-22, shipped bug: a public site nobody we granted could read). If you write a
`system/content` grant, write both patterns.

## The handler's OWN outbound scope is a second gate, and it is per-operation

`BlobResolveInternalScope()` carries **two `local/files` entries and they must not be merged**:
`write`/`delete` with **no peers scope** (§5.2 Dimension 4 reads absent as *this peer only* —
materialization lands on our disk), and `read`/`get-request` with `Peers: ["*"]` and the `/*/`
resource spellings for a foreign peer. Merging them would hand a foreign-peer `write` and
`delete` on every mounted file in the house to a handler that needs two reads. Gated:
`workbench/blob_resolve_outbound_scope_test.go` (and verified non-vacuous by mutation).
