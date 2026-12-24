# Folder sharing & sync

The declare-then-reconcile control loop, direction, conflicts, delivery saturation and catch-up, connection reachability, and the verbs that drive all of it.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- ⛔⭐ **A TRANSITION WE DID NOT WITNESS IS NOT AN EVENT — 2026-12-08.**
  `entitysdk.OnPeerLivenessChange` delivers, *by documented design*, "once per already-recorded
  peer at subscription time so a consumer starts from a complete picture rather than an empty one
  that fills in." That is right for the renderer it was built for (`PeerLivenessModel`) and
  **wrong for anything that treats a callback as an event**: the `system/peer/status` namespace is
  durable, so on a peer with a sqlite store **every launch replays last week's `connected`**. Our
  new connection-event catch-up trigger fired 250 ms after start-up for a holder nothing was
  connected to, dialled it, and **made `FILES-RESUMES-WITHOUT-A-LINK` pass for the wrong reason** —
  found only because the falsifier run (start-up trigger deliberately downgraded) *still passed*.
  ⇒ **The fix is the subscription's own clock**: capture `uint64(time.Now().UnixMilli())` before
  subscribing and ignore any record whose `ConnectedAt` *and* `LastSeen` predate it; a zero stamp
  is history too, because a record with no time witnesses nothing
  (`shellcmd/catchup.go`, `watchForReachableHolders`). ⭐ *The generalization, and it is not about
  this one API: a seeded subscription is a read model, and a trigger built on one fires on
  history. Check whether your watch replays before you treat its callback as a happening — and a
  gate that passes in its falsifier run is telling you the mechanism you believe in is not the one
  under test.*

- ⛔⭐ **THE CATCH-UP TIMER DIALLED, FOR MONTHS, WHILE THREE DOCUMENTS SAID IT DID NOT —
  2026-12-08.** `CatchUp`'s own doc comment said *"It does not dial. `Resync` uses the sync binding
  and the pooled connection"*; `docs/STATUS.md` listed the FILES A13 requirements as *"the
  behaviour is green and nothing enforces it"*; and **FILES Amendment 13 cites this tree by file
  name as the host that built the composition.** All three were wrong in the same direction. The
  separation was real — `Resync` was the pooled road, `Reconcile` the dialing one — but **nothing
  enforced it**: a pass is many remote reads of peer-qualified paths (AP11), each goes through
  `peer.RemoteExecute` → `establishRemote` → `getRemoteConnection`, which **dials on a pool miss**,
  so a timer pass over a folder whose holder was offline dialled it every interval forever.
  ⇒ Fixed by `CatchUpTrigger` + `hasOutboundConnection` (not `IsConnected`: a pass makes requests,
  a dial authorizes the dialer, AP63), gated by
  `shellboot/files_a13_no_timer_dial_e2e_test.go`. ⭐ *A behavioural claim in a doc comment is a
  claim about what the kernel does under you, and "we never call the dialing function" is not one
  of those: the dial is three frames below the function you did call.* ⚠ **It had also been
  repeated upstream on our behalf** — when another seat writes a normative requirement citing your
  files, the citation is evidence they believed your prose, not that they measured your code.

- ⛔⭐ **THE RULE AND THE KERNEL MODE BELOW BOTH LASTED ONE DAY — WE ASKED FOR A MUST, GOT IT,
  BUILT ON IT, AND IT WAS WITHDRAWN AT EVERY TIER THE NEXT MORNING (2026-12-09).** Read this
  before the entry under it, which is kept because the way it became wrong is the lesson.
  **What happened:** core **0.8.4.15** removed `open_connection_only` (§6.8's paragraph, §6.12's
  `no_open_connection` row, §3.3's mention; `-I` marked removed), `EXTENSION-NETWORK` 1.26 removed
  §10 step 1a / §10.4 / §8.2's guard, and the app-tier rule went with them —
  `DOMAIN-LOCAL-FILES` **1.6 carries no timer/dial requirement at all**, which we checked in the
  folded text rather than inferring from the packet. Architecture's ruling: *which of a peer's own
  dispatches may open a connection is that host's business, not the protocol's* — the mark was
  never on the wire, no peer could observe it, and its only consumer was a host's own scheduling
  policy. Their §3 took the fault: *"No one at any step asked whether it was a rule between peers
  at all. It was not."*
  **What it cost us:** our tree did not build. `entitysdk/errors.go:159` referenced
  `peer.ErrNoOpenConnection`, and core-go's removal commit reasoned *"nothing in go set the mark
  outside the harness"* — **true of their repo and false of ours**, because
  `shellcmd/catchup.go` set it in production. ⇒ **A kernel seat's "nothing uses this" is scoped to
  the kernel's own tree.** We are a consumer they do not compile.
  **What we did:** kept the behaviour as a *product promise* (`docs/STATUS.md`'s known
  limitation), and moved the mark, the sentinel and the code into
  **`entitysdk/nodial.go`** — `ContextNoDial` / `NoDialFrom` / `ErrNoOpenConnection` — enforced by
  `shellcmd.noDialRefusal`, called before each of the three legs. Architecture explicitly
  permitted this: *"if you keep it, `no_open_connection` is your local code, not core's."*
  - ⛔ **Our version is strictly weaker and the gate cannot see the difference.** The kernel
    refused *inside* the dispatch, covering a dial made by a **sub-dispatch** and the race between
    a check and its dial. Ours reads the connection pool before a leg *we* issue. So the shut
    laptop (the case that recurs) is covered; a dial made underneath a leg is not.
  - ⚠ **The assertion that looks like it would catch the gap is silent.** Arm 2's
    at-the-holder count is the only one that sees a dial however it was made — and measured
    2026-12-10 with the guard disabled, the pass dies at address resolution (`no transport
    profile for peer`) before a socket opens, so the holder records nothing. The load-bearing
    assertion is `NoOpenConnection` vs `Unreachable`. **A gate can survive its mechanism being
    replaced by something weaker and stay green.**
  - ⇒ **Do not re-cite A13-1 as authority.** A withdrawn MUST quoted as a live one is how the
    citation drifts; `shellcmd/catchup.go` and the gate's header now say so in place.

- ⚠ **SUPERSEDED by the entry above — the mode this describes no longer exists.** Kept because the
  reasoning was right and the ground moved. *"A13-1's mid-pass half is CLOSED, and the fix is a
  context mark — 2026-12-08, the same day
  the gap was filed."* It was declared red here for one day. The kernel grew core `-I`
  (`handler.ContextOpenConnectionOnly(ctx)` / `WithOpenConnectionOnly()` /
  `OpenConnectionOnlyFrom(ctx)`; `peer.ErrNoOpenConnection`; `503 no_open_connection`), and a
  marked dispatch — **plus every sub-dispatch it causes on this peer** — uses a session already
  open or refuses without dialing. Our adoption: `CatchUpTriggered` marks the ctx when
  `!trigger.MayDial()`, and the ctx reaches **all three** remote reads in a pass
  (`ListContext` for the walk, `GetContext` per file, `ExecuteWithIncludedContext` for the byte
  leg). Gate: `TestFilesA13_MidPassIsRefusedByTheMark`, three arms, falsified (mark off ⇒ red).
  Previous reading, now superseded: *"`establishPoolOnly` means no §10.3 seam, not no dial"* is
  still true of that mode, and still the thing that would end the investigation with the wrong
  answer — `-I` is a separate path, not a reinterpretation of it.
  - ⛔ **Mark ALL the reads or none.** A pass restricted at its file reads but not at its walk,
    or not at the byte leg, still dials. The read this repo missed for months was the one *inside
    an extension*, not the one in the loop — a byte leg is dispatched at a LOCAL handler that
    reads remotely itself, so only a mark on that dispatch's context reaches it.
  - ⚠ **A refusal is NOT a failure and NOT `Unreachable`.** `entitysdk.IsNoOpenConnection(err)`
    classifies it; the pass reports `NotAttempted`. Measured with the mark off: the same state
    yields `500 dispatch_failed … no transport profile`, which the old code called `Unreachable` —
    a word an operator reads as *"their grant has not arrived, go and fix it"* when there is
    nothing to fix. **The mark is checked earlier than address resolution**, which is how the two
    stay distinguishable.
  - ⛔ **A pass that stops part way must resume at what it FINISHED, not at where the WALK got
    to.** `nextBackfillCursor` returns the walk's last path when truncated; using it after an
    early stop skips every file in between, silently and permanently, because the cursor is the
    only record. Hence `lastProcessed`. **This path is reasoned, not measured** — the gate loses
    the link before the walk, so the per-file loop never runs; the fixture that would drive it
    needs a folder past `backfillWalkLimit` with the link dropped between walk and read.

- ⚠ **`entitysdk` cannot register a dial address without opening a connection, and
  `Disconnect` forgets the address** (`entitysdk/connection.go`: `Disconnect` → `RemoveRemote`,
  which drops the pooled connection *and* the transport-address entry). So the state A13 is
  entirely about — **know how to reach a holder, hold no connection to it** — is not constructible
  through our own exported API: a test can only reach it via the device record plus `Reconcile`.
  It also means `FILES-NO-TIMER-DIAL`'s at-the-holder count **cannot be the primary instrument**:
  with the fix disabled the dial dies at address resolution before any socket, so the holder sees
  nothing and the load-bearing assertion is the follower-side *"the pass looked"*. ⇒ A
  `RegisterRemoteAddress(peerID, addr)` on `AppPeer` would close both; it is an SDK surface
  addition, so it is ours. Not built.

- ⛔⭐ **`folder unshare` REVOKED NOTHING, AND EVERY SENTENCE IT PRINTED WAS TRUE — 2026-11-28
  (AP148).** It removed the files-plane share declaration and called **`ApplyDeclaredPolicy`**, the
  *share* path's helper, which deliberately does not remove a policy row. With the unshared folder
  the last thing declared for that peer, `declaredGrantsFor` returns the empty set — the one input
  that helper treats as *change nothing* — so **the row survived with every folder grant in it and
  no token was ever revoked.** Both halves of `APP-CONVENTION-SHARE` §3.1 Am. 1's two-step MUST were
  missing on the folder road while the LOCAL-FILES mirror (`ShellWorkspace.Unshare`) had done them
  correctly since the rule landed. ⇒ **The fix is `WithdrawDeclaredPolicy` (step 1, which reads and
  records the removed set BEFORE the write) + `RevokeWithdrawnRoots` (step 2, which runs AFTER the
  write, because a revoke that ran first could be undone by a `renew` minting from the old
  policy)**, and a re-derive failure is now **returned as an error**: a withdrawn declaration is
  exactly what makes a surviving row unrecoverable by the next reconcile pass, which derives from
  declarations. ⚠ **Found by a fixture that would not cooperate** — a gate for browser-rust's
  `BW-28d-1` could not get a revoke to land, and printing the policy row named it. ⭐ *A helper whose
  doc comment names the other caller's verb is a helper you are probably calling wrongly.*
- ⛔⭐ **A PEER THAT ONLY DIALS IN HAD NO NAME ANY FOLDER VERB WOULD ACCEPT, AND EVERY GREEN
  CROSS-IMPL RUN HAD BOTH SIDES DIALLING — 2026-11-28 (AP149, `BW-28d-2`).** All six folder verbs
  resolved through `sh.Conns[alias]`, which only `connect` writes. **A browser cannot listen**, so
  increment 1 was blocked at step one: `peer ls` listed nothing and both the short alias and the
  full peer-id answered *not connected*. ⇒ **`shellcmd/peer_ref.go`'s `connForPeerRef`** accepts an
  alias, a full peer-id, or the id-derived short alias of any peer holding a live connection **in
  either direction**, and binds it on first reference so the name is stable; `peer ls` grew a
  section for peers that dialed us. ⛔ **With `Address: ""` — never the observed one**: an inbound
  connection's remote address is the dialer's ephemeral port, so recording it would make the next
  share tear down a working connection and fail to replace it. The grant therefore applies at the
  handshake **they** make next, which is why a browser re-dials after a share. ⚠ **Do not confuse
  `Shell.connForPeerRef` with `ShellWorkspace.resolvePeerRef`** (the mirror road's): the latter
  passes an unknown string through *as* a peer-id, which is why `share <root>` was never blocked
  this way — and also why a typo there writes a well-formed policy row for a peer that does not
  exist.
- **A follow that JOINS turns versions ON, since 2026-11-28 (`BW-28e-1`).** `folder follow`
  previously joined with versions off at the follower, so the follower's own writes minted no
  version, its head never moved, and the holder's pull answered `already_in_sync` — **green at both
  ends, nothing moved, no error**, which is the same class `folder share` already warns about seen
  from the other side. Under A6-1 a follower is a **member**, and a member whose writes mint no
  version is a member in name only. Enabled **before** the follow starts (joining is becoming a
  member, so the first merge is versioned too) and **not unwound** if the follow then fails, because
  a person who had turned versions on themselves would have them turned off by the unwind.
  ⚠ **`folder new` still leaves versions OFF** — deliberately unchanged in a commit fixing a
  blocker, and the `folder share` warning is the surface that covers it.
- ⭐ **A REVOKED SHARE STOPS BEING DELIVERED AT CORE-GO, AND THE RULE IS AT DELIVERY RATHER THAN AT
  REVOCATION — 2026-11-28, measured** (`shellcmd/cmd_folder_revoked_watch_test.go`, answering
  browser-rust's `BW-28d-1`). After a withdrawal that really revokes: the subscription entity
  **survives the revoke itself**, the next edit **does not wake the follower**, and the kernel
  **terminates** the subscription at that event — `liveAtDelivery`
  (`../entity-core-go/ext/subscription/engine.go`) re-checks the stored `subscriber_capability` for
  liveness before every `Deliver`, binds §4.7's `lost` marker and calls `terminateSubscription`.
  **core-rust keeps delivering** in the same shape, so the two kernels differ and browser-rust's
  `SPEC-AMBIGUITIES` §7 is not a two-witness gap; routed to arch as *is liveness-at-delivery
  normative?* ⚠ **The precondition is the trap: this can only fire if the granter actually revokes
  the token.** Ours did not until the entry above was fixed, and a host in that state would watch
  core-go keep delivering and attribute it to the kernel.

- ⭐ **The FILES folder model is MEMBERS, and the copy model is gone — anything in this file about
  `copy_of`, follow-backs or *"which side holds the folder"* is about a shape neither app seat now
  builds.** `APP-CONVENTION-FILES` A6-1 / A7-1 / A7-2 / A7-3, read at arch `6a8e7df`: one folder is
  `files/{id}/` with **the same id at every member**, no origin; **membership is `pull` rung 1 under
  the CALLER's grant** and nothing records it on the folder; a star is a legal choice (A6-2), not a
  fallback. **Our `folder follow <id> <alias>` is already the member shape** —
  `StartFolderFollow` sets `remoteID := folderID` unless an optional third argument names another,
  so the id is kept by default and A7-1's other half is reachable by typing it.
- ⭐ **A7-2 is a `[MUST]` and we satisfy it structurally, which is worth knowing before anyone adds
  a convenience that breaks it.** *The local `prefix` is never taken from the remote* — a value the
  remote supplies reaches only `remote` and `remote_prefix`, including a share record, an offer, a
  notification or a folder record arriving in a fetch. The convention names it as the
  confused-deputy shape and says the capability check is **structurally blind** to it: the
  receiving host is the caller and holds the capability on its own prefix, so every
  `check_caller_path` passes. Four facts make us green: **`copy_of` appears nowhere** in the
  implementation (its one match is a pin test recording that we deliberately did not build F-12's
  follow-back condition); there is **no share-discovery or follow-back pass**; `LoadFilesShares`
  reads **only our own store** at both callers; and a follow's prefix comes from the **typed
  declaration** restored out of our own store. ⚠ **A7-2 is violated by ADDING something pleasant** —
  an incoming share that offers to set itself up — which is why
  `workbench/files_prefix_is_the_callers_test.go` exists and waits **10 s** (the sibling
  implementation's red arm bound a sender's file 6.5 s after the dial).
- ⛔ **`folder share` cannot put a grant in force against a counterpart that cannot listen, and the
  browser is exactly that counterpart.** A policy row becomes authority **at the handshake**, so
  `folder share` re-dials the named peer to refresh it — and prints `! a grant takes effect at the
  next handshake` when it cannot. ⇒ **After we share a folder with a browser peer, the browser must
  re-dial us before it can pull.** Invisible in any rig where both sides dial, which is every rig
  we and the sibling seat have built so far.
- ⭐ **Both directions of one folder on one peer is a different thing from either direction alone,
  and `folder-sync-ws` phase 8 is the only place it runs.** Every gate before it ran our binary in
  **one role per peer** — peer-a holds, peer-b follows. The joint run has our shell create a folder,
  serve a counterpart's join, **and** follow their copy back, all on one id. Measured 2026-11-28:
  both directions travel, both members hold every file, and the two loops **settle**
  (`already_in_sync` / `fast_forward`) with **no `oscillation_detected` and no conflict entity** —
  so no echo between two loops and no auto-versioner racing the merge it caused. ⚠ Two members,
  not three; **a ring is measured by nobody.**
- **⛔ A STANDING MIRROR CHAIN DOES NOT CATCH UP: A MISSED DELTA IS NOT SELF-HEALING, AND IT IS
  PARTIAL SO NOTHING LOOKS WRONG.** 2026-11-25, found while diagnosing `G-25b-2`. **Open — routed as
  `W-25f-1`, pinned by `entitysdk.TestMirrorChain_MissedDeltaIsNotSelfHealing`.**
  The chain's trigger injects **the publisher's previous head** as the base, never the follower's own
  position. So a leaf changed inside a window the follower did not see is **neither supplied by the
  next diff nor bound at the target at its current hash**, and the merge's two applicable admission
  arms both fail (A-67 DRAFT 3 §1 — and the third arm cannot help a mirror, because `source_prefix`
  is relative and canonicalizes against the *local* peer while a mirror writes to `/{them}/…`).
  **The chain then refuses from then on.** ⚠ **The danger is the partialness**: the mirror keeps
  converging every *other* file, so `revision status`, the subscription and the follow all report
  healthy — the F-14 shape, a surface reporting a pull's success as the data being here.
  **A bootstrap is what makes the chain work at all** (see `CAPABILITIES-AND-GRANTS.md`, the
  `G-25b-2` closure, and `AP138`) **and it is not a cure for this** — it fixes the first delta, not a
  later gap. Our own recovery today is re-running `revision mirror`, which bootstraps again; nothing
  automatic exists.
  ⇒ **It is the RECORDS half of `W-25d-1`.** Both are the same shape one layer apart: a trigger keyed
  to *the counterpart's head moving*, where the failure that matters leaves the head exactly where it
  was. `W-25d-1` is the byte leg (holder unreachable, head current); this is the records leg (a
  delta missed, head current). **Browser-rust reached `W-25d-1` independently on a different
  substrate**, and arch's R-F3a carries it. ⚠ **If R-F3a fixes the byte retry and not this, a
  peer-run follow inherits this bug** — that sentence is the one thing we most want read before
  R-F3a is written, and it is the reason this entry exists rather than waiting for the ruling.
  Three candidate remedies, none of them ours to pick: a periodic full reconcile; a gap detector
  comparing the follower's position against the publisher's head instead of trusting
  `previous_hash`; or an admission arm that can read at the **source peer's** prefix.

- **⭐ THE RECORDS LEG IS CORE-GO'S AND THE BYTE LEG IS OURS — THE ENTRY BELOW WAS RIGHT ABOUT THE
  BYTE LEG AND WRONG TO READ THE CHOICE AS EXCLUSIVE. 2026-11-25, later the same day.**
  Both seats built a standing follow on one day from one review, neither knowing the other had:
  ours a watcher in our process (`workbench/folder_follow.go`), theirs a standing continuation
  inside the peer (`ext/revision/follow`, `fd45c386`). **Measured, not read**
  (`workbench/folder_follow_corego_spike_test.go`, two real peers):

  | question | measured |
  |---|---|
  | does `follow.Start` work on our stack? | **yes**, via `AppPeer.RawPeer()`, no wiring change |
  | under what grants? | **`FolderFollowerGrants`, unchanged** — deliberately not widened to make it pass |
  | converges with nothing of ours running? | **yes** — headless, and durable as a bound `system/continuation` |
  | does the folder then have its bytes? | ⛔ **no — 2 of 2 files had to be fetched by our byte leg** |
  | does it retire our declaration record? | **no — 0 records** in `app/workbench/folder-follows/` after their `Start` |

  ⇒ **Adopt theirs for the records leg** (it buys the one property the entry below concedes we
  gave up: a peer with no workbench loaded follows nothing), **keep ours for the byte leg, the
  F-13 rule comparison at pull time, and the declaration record.** Our `FolderFollow` becomes a
  thin supervisor over their `Follow`.
  ⚠ **The byte leg then needs a trigger that is not the remote's head — use OUR OWN head moving**,
  from whatever cause (a headless pull, a local edit, a third peer). One trigger covers all three,
  and it is what makes the pair complete instead of two halves.
  ⛔ **And the sentence to carry to any other host:** core-go's
  `TestMesh_…ByStandingFollowsAlone` writes a synthetic `app/files/test-bytes` entity as the
  file's content and says so — correctly scoped, but **a host that copies their reference exactly
  gets records convergence and empty files.** Their `-25-e` §3 now states it too: *"Your packet is
  right that it is two thirds of it."*

- **⛔ THE LIVE MIRROR ROAD HAS A TERMINATION DATE, AND WE HAVE ALREADY SEEN THE DAY AFTER IT.**
  core-go's branch `localfiles-l1-l2` makes the bridge bind **`app/files/file`** at a mount's
  paths and leaves **`local/files/file` as a read/write result that is never bound** (read
  directly off the branch). **Our mirror road reads bound `local/files/file`** —
  `workbench/files_folder.go` `localFilesRows`, `workbench/ingest_transform.go`,
  `workbench/file_explorer_model.go`. ⇒ **the day that branch merges, the only working folder sync
  this repo ships stops.**
  **Measured by accident, which is why it is believable:** while their branch sat in their working
  tree, our sweep compiled against it and produced **23 `shellboot` failures**, every one a
  share/mount/delivery test, backfill reporting `Scanned:1 Materialized:0 Skipped:1`. Re-run
  against their `dev`: **1 failure.** So the 23 are not a prediction — they are the post-merge
  world, already observed.
  ⇒ **Increment 3 (a folder on a disk) is not last because it matters least; it was last because
  it was blocked, and their branch unblocked it.** It has to exist *before* that merge.
  `DIRECTION-FILES-AND-FOLDERS.md` §11.4 carries the sequence.

- **⭐ A STANDING PULL CANNOT BE A CONTINUATION CHAIN, AND THE REASON IS THE BYTE LEG —
  2026-11-25.** The spec's shape, and core-go's recommendation, is *a continuation installed on the
  peer runs a revision pull when the head changes* — and this repo can build it (`revision follow`
  does, declaratively). **It is not sufficient for a folder.** A pull converges the folder's
  records; **the bytes are a separate, per-file, ITERATIVE leg**, and a continuation cannot iterate
  on the caller side. That is the kernel's own stated reason `pull` exists as one dispatched op
  (*"folding the trie walk into one op is what makes the operation chain-expressible; continuation
  transforms cannot iterate on the caller side"*). ⇒ **a pure-continuation standing pull converges
  listings and brings no content** — the exact hole that made `folder pull` useless to a person.
  Second reason, smaller: F-13 wants the **agreed** rule on every pull, which means reading the
  counterpart's record *at pull time*, and a continuation's params are fixed at install, so a chain
  pins the rule as it was that day. ⚠ **The cost of the watcher we built instead:** it runs in our
  process, so a peer with no workbench loaded follows nothing and nothing converges between a crash
  and the restart. Built as `workbench/folder_follow.go`; `folder follow` / `unfollow` / `follows`,
  resumed on `connect`.
- **⛔ A DECLARED FOLLOW IS NOT A RUNNING ONE, AND THE TWO READ IDENTICALLY — 2026-11-25.** A
  sync's subscription is persistent kernel state the engine rebuilds at open, so a **restored sync
  works with its handle living somewhere the workspace cannot see** (`syncSubs`' own comment says
  so). A **follow** is a goroutine: the declaration under `app/workbench/folder-follows/` survives
  a restart and the loop does not. ⇒ after a restart every follow is declared, none is running, and
  a person's folders have not converged since the process started **with nothing anywhere saying
  so.** Two halves close it: `connect` resumes what is declared for that peer
  (`RestoreFolderFollows`), and `folder follows` prints *declared* and *running* as **two columns**
  rather than one number. ⭐ The reusable shape is `SyncRow.Live`'s, again: when two facts can
  disagree, the honest surface is a distinction, never a default.
- **⛔ A `-race` TEST FOR A RACE IT CANNOT REACH IS A VACUOUS GATE, AND THIS IS THE SECOND SHAPE IN
  TWO DAYS — 2026-11-25.** `AppPeer.Close` cancelled the subscription engine and **never waited**,
  so `peer.Close` shut the store under a delivery in flight (core-go's finding; they fixed the
  engine's `Stop` to cancel *and* wait and told us the caller-side call was ours). The call is now
  made, bounded at 5s, with the timeout **reported** rather than swallowed. ⚠ **The two tests
  written for it are vacuous and say so in their own header** — checked by deleting the `Stop` call
  and re-running: both still pass, `-count=3`, zero data races. From the caller's side the engine
  exposes no *are your shards running* observable, the store is closed before anything could be
  read back, and the only remaining signal is Close taking longer, which flakes under load. ⇒ **a
  non-vacuous gate for this cannot be built from here with today's API**; the real one is core-go's.
  ⭐ **A gate is vacuous until you have seen it fail.** Yesterday's was a `404 not_found` assertion
  an unregistered handler also satisfies; this one is a race test that cannot reach the race. Both
  read as coverage.
- **⚠ AN UNBOUNDED WAIT ON SOMEBODY ELSE'S CHANNEL IS A HANG DRESSED AS AN ASSERTION —
  2026-11-25.** The close test's first cut ranged over `sub.Events()` in a goroutine and waited for
  it at the end. **`AppPeer.Close` does not close a subscription's event channel**, so the wait
  never returned: the test hung for four minutes instead of failing, and a `go test … | grep`
  showed an empty file the whole time because the pipe buffers until the process exits. Two habits
  out of one episode: a drain goroutine stops on **its own** signal, and a test run whose output
  you may need goes to a **file**, never through `grep` or `tail`.

- **⛔ THE PULL ROAD HAD NO BYTE LEG A PERSON COULD REACH, AND THE GRANT THAT AUTHORIZED IT READ AS
  COVERED FOR TWO WEEKS — 2026-11-25.** Symptom, from the outside: `folder pull` reports
  `fast_forward`, the folder lists its files, and **not one file has any content on this device.**
  Cause: F-14 makes the bytes a second leg and nothing shipped ran it — the leg existed only inside
  `files_pull_grants_twopeer_test.go`, which drove `ContentClient.FetchBlobClosure` by hand. ⭐ **A
  leg exercised only by a test is a leg the product does not have**, and the grant entry for it was
  green the whole time, which is what made it look finished. Built as
  `workbench.FetchFolderBytes` (`workbench/files_byte_fetch.go`), reachable as `folder pull` (runs
  it, reports the two legs as separate sections) and `folder fetch` (runs it alone). ⇒ **The
  generalizable tell: a result struct with no field for the thing a person wanted.**
  `FilesFolderPull` deliberately has no *the folder is here* field, to keep F-14's MUST NOT — and
  that correct shape is also what let the missing leg sit unnoticed, because nothing in the type
  was empty.
- **⛔ `harvestChunks` IS THE RIGHT RULE AND OBEYING IT LITERALLY DOUBLED EVERY ROUND TRIP —
  2026-11-25.** *Harvest only the hashes you asked for* is what stops a holder volunteering an
  entity into our store, and the first cut of the byte-leg client therefore asked for the blob,
  **threw away the chunks served inline beside it**, and came back for them in a second
  `get-request`. Measured: **a 5-byte file cost two rounds**; nothing failed, and the only evidence
  was a round count in a `t.Logf`. ⭐ **The resolution is that *what we asked for* is not only the
  literal request list:** once the blob is stored it is stored **verified**, so its chunk list is a
  statement we have authenticated rather than one the holder made in this envelope — harvesting
  those hashes IS asking for them, and a hash in `Included` the blob does not name is still
  ignored. Gate: `TestFetchFolderBytes_OneRoundForASmallFile`, which asserts the round count,
  because a correctness test cannot see this. ⚠ **And the drain loop is now unreached at 3 MiB** —
  our holder puts the whole closure in `Included` at any size — so it is a **named hole**, not
  coverage: it exists for a frame-budgeting holder and nothing measures it.
- **⚠ A5-1's TWO REFUSALS ARE DIFFERENT STATES, AND THE OBVIOUS TEST MEASURES THE WRONG ONE —
  2026-11-25.** Item 1 is *no record at the path*: `404 not_found`, which says something about the
  holder's **view of the path**. Item 2 is *the hash is not what the holder's record names*:
  answered in `missing`, **identically to a hash not held**, so the refusal is not an oracle. A
  client must map them to different states (`unavailable` vs `not_held_there`) because they send a
  person to different places, and ours does. ⛔ **Our own first arm for item 2 bound a record at a
  path the holder had nothing at — which is item 1**, and passed-by-failing until the per-file
  output was read. Item 2's real shape is the two sides' records **diverging** (A5-1's closing
  sentence: *a version the folder has moved past is not served through the path*), so the arm
  rebinds an existing path to another hash. Both in
  `TestFetchFolderBytes_AHashTheHolderCannotServeIsNotAFault`.
- **⭐ THE CONTENT-NAMESPACE BYTE ROAD IS WITHDRAWN, AND TWO HOSTS BUILT IT CORRECTLY AND
  INCOMPATIBLY — 2026-11-25.** FILES `A5-1`: a folder's bytes are read **through the folder**,
  `app/files` `get-request` on the file's own path, *and no `system/content` entry*. Both this seat
  and `entity-browser-rust` had built Amendment 4's interim — a per-folder content namespace — and
  **named it differently**, so a folder shared from one could not be read by the other while each
  was green against its own tests. ⇒ **a namespace is storage, and storage decides nothing**: it
  was a second authority for a fact the folder's read grant already decides.
  `filesplane.ContentNamespace` survives as *where `WriteFilesFile` puts the bytes* and appears in
  no grant. Gate: `TestFolderPullSenderGrantsNameNoContentNamespace` — a **negative**, because the
  defect was an entry that existed. ⚠ The failure mode here is the one no two-peer test of ours can
  see: our grant set kept working between two peers of ours the entire time.
- **⚠ A `workbench`-LEVEL TWO-PEER FIXTURE MEASURES A HOST THAT SERVES NO FOLDER BYTES —
  2026-11-25.** `app/files` is registered in `shellboot/bootstrap.go` (the SDK may not import
  `workbench`), so `pullRoadPeers`' bare `CreatePeer` peers answer every byte request
  `404 handler_not_found: no handler for path: app/files`. The fixture now registers it on **both**
  peers, as production does on every peer (`BR-22c-2`). ⇒ **a fixture missing a handler the product
  registers is a fixture measuring a different host**, and the symptom is a 404 that reads like a
  path bug.
- **⚠ `Store.List` ANSWERS PEER-QUALIFIED PATHS AND THE `filesplane` PATH HELPERS COMPOSE
  UNQUALIFIED ONES — 2026-11-25.** `List` gives `/{peer-id}/files/{id}/.folder`;
  `filesplane.FolderPath(id)` gives `files/{id}/.folder`. Comparing them for equality never
  matches, silently: the byte leg's first cut excluded the folder's own `.folder` record that way
  and reported it as *a file that is not a file*, for every folder, forever. **Every comparison
  against a listed path goes through `RelativeUnder`**, which tolerates the qualification — and the
  `.folder` exclusion is then an equality on the folder-relative name, which is also what keeps
  F-4's depth rule (a nested `.folder` is an ordinary file and travels).

- **⭐ A TIMESTAMP IS NOT CONTENT, AND THE TWO IMPLEMENTATIONS THAT GOT THIS RIGHT BOTH SPLIT IT
  OUT OF THE ADDRESSED OBJECT — 2026-11-19.** Kept as prose because it is a *design constraint*
  rather than a check: the checkable halves are already pinned in
  `workbench/files_touch_and_order_twopeer_test.go` (five arms), and this is the sentence that
  decides new work. **`git`** keeps stat data (mtime, ctime, inode, size) in **the index** — a
  disposable local cache meaning *"last I looked, this path with these stat values hashed to this
  OID"* — and never in the object, because identical content must hash identically or dedup, trees
  and packs break. **Syncthing**, the closest analogue there is (hash-based, peer-to-peer, no
  server), creates a conflict copy **only when the content actually differs**, then prefers the
  newer modification time, then the device id as a tie-break, and keeps the extension in the
  conflict name. ⇒ **a declaration a writer makes may travel in the record; an observation a
  device makes may not**, and the test for which one you are holding is: *would two devices
  holding these same bytes compute the same value?* The failure mode when that is violated is not
  a wrong timestamp — it is that **the merge cannot tell a touch from an edit**, because "both
  sides changed the record at this path" is the only question a keep-both strategy asks. Measured:
  one device edits a file, the other touches it, and both end up holding the **superseded** bytes
  at the real name with the edit exiled to a kept copy, `conflicts=0`. ⚠ **Our own write surface is
  clean** (`WriteFilesFile` short-circuits on an unchanged content hash before looking at the
  options) **and the kernel's `local/files` road is not** — `ext/localfiles/operations.go:77` and
  `watcher.go:351` both stamp `info.ModTime()`, and `guessMediaType` beside it. **Anything built on
  the mount road inherits that until `DOMAIN-LOCAL-FILES` `L-1` is built.**
- **⛔ A DELIVERY IS ROUTED ON WHAT THE SENDER SAYS, AND FOR A YEAR THE ROUTING WAS KEYED ON THE
  PREFIX ALONE.** `BlobResolveHandler.Handle` reads the **source peer-id and the path out of the
  notification**, which the delivering peer composes. A delivery arriving there establishes only
  that the sender may deliver *to that handler*: the delivery token our own `Sync` mints and the
  standing policy row `accept` writes both name the handler and the operation, and say nothing
  about which folder the sender may speak for. ⇒ **any peer whose folder this one had accepted
  could name another peer's folder prefix and have its own bytes written into that folder's
  directory, or name a deletion and have a file removed from it.** Fixed 2026-11-19 in two halves
  and **neither works alone**: the mount key carries the peer (stops a sender claiming *another's*
  id), and `Handle` requires the notification's source peer to BE the delivering peer (stops a
  sender claiming *its own* id against someone else's prefix). The one exception is by name —
  `hctx.Author == hctx.LocalPeerID`, the backfill dispatching our own synthesized notification —
  and an **empty** author is refused rather than read as local. ⭐ **The peer was in hand the whole
  time**: `SyncBindingData.RemotePeerID` is persisted and `RestoreSyncBindings` dropped it one line
  later. Gate: `TestNoProductionCodeRegistersAWildcardMount` +
  `TestBlobResolveMountsAreKeyedOnTheSourcePeer`. **The reusable shape: a grant answers *may you
  call me*; it never answers *what may you say*, and a handler that routes on the payload is
  deciding authorization in the one place no capability check can reach.**
- **⭐ `accept`'s receiver-side grant is NOT what authorizes a delivery, and has not been since
  cross-peer delivery started working — RULED 2026-11-19.** A subscriber's own `Sync` mints a
  delivery token whose grantee is the publisher on the subscriber's own handler, and
  `EXTENSION-SUBSCRIPTION` §1.2 makes that token the receiver-side authorization *by construction*.
  So `TestFlow_ShareAloneDeliversNothing`'s old premise (*sync without accept delivers nothing*)
  died, and it had been **passing because delivery was broken** — the worst reason a control arm
  can pass. **The verb keeps the grant**: `accept` places the folder, records the person's
  decision, and writes the **operator-visible** standing row that `access` lists when a person asks
  *who may deliver to me* — a delivery token is in the capability tree and appears in no listing.
  Arms: `TestFlow_ShareAloneDeliversNothing` (now: a share nobody acted on, with the offer's
  visibility asserted so it cannot pass on a share that never happened) and
  `TestFlow_SyncWithoutAcceptStillDelivers` (asserts the policy row ABSENT, so it cannot be
  measuring `accept` by another name).
- **⭐ THE FILES PLANE AND THE DELIVERY ROAD RECONCILE A FOLDER BY TWO DIFFERENT RULES, ON
  PURPOSE.** FILES DRAFT 6 made `keep-both` + `preserve-on-conflict` the convention default for an
  absent `merge` (Q6, ruled yes) and that is adopted at `filesplane.DefaultMergeRule` — it governs
  the **`pull`** road. The **delivery** road's own policy (`workbench.FolderData.Conflict`) keeps
  `record`, because a delivery is not a merge: no common ancestor, no merged version, no
  kernel-named sidecar, and nothing writes the sender a kept copy, so `keep-both` there is the
  permanent silent divergence `SYNC-LIMITS-AND-FAILURE-MODES.md` §5 describes. ⚠ **The old §5
  objection does NOT hold on the pull road** and is withdrawn there: measured in
  `TestFilesFolderPull_TwoPeer_KeepBoth/one way`, a one-way reader's path follows the owner
  v2 → v3 → v4 while its own edit stays beside it under ONE stable name. ⛔ **And the reason it
  converges is `EXTENSION-REVISION` §2.3's, not F-13's**: the kept copy holds the **merging**
  device's own change and the path takes the side that **arrived**. Reverse that and the reader
  keeps its stale edit at the path forever. F-13 does not say which side keeps the path — asked as
  `A-D6-5`.
- **⚠ `FILES-KEEP-BOTH` is green here with the two pulls SEQUENTIAL.** The follower merges, the
  leader fast-forwards onto its merged head, and that is why one round converges with the same
  path→hash mapping on both devices. Two devices merging each other's pre-merge heads at the same
  instant would each name a sidecar from the other's hash; **not measured**, and said out loud in
  the packet rather than left inside a green tick.

- **⛔ A GREEN `pull` IS NOT EVIDENCE THAT A DELETE ARRIVED — and the two outcomes are each
  locally consistent.** Symptom: a person deletes a file in a `files/` folder, the other device
  pulls, the pull reports `fast_forward`, **and the file is still there.** Nothing errors on either
  side. Cause: a delete reaches another peer **only as a version binding the canonical deletion
  marker**; a version whose trie merely *lacks* the path is absence, and **mere absence is not
  deletion** (`EXTENSION-REVISION` §4.4.4), so the receiving merge preserves its own binding —
  forever. ⭐ **There are TWO roads to that version and the marker rides both:** F-7's versions
  attachment (`workbench.EnableFilesFolderVersions`, verb `folder versions <id> on`), and an
  **explicit `commit`**. §6.1 Amendment 2 requires it from either. **First thing to check** when a
  delete does not travel: has a version been made at all — `folder versions <id>`, then whether
  anything committed the prefix. Both roads measured in
  `workbench/files_pull_twopeer_test.go` (`…_DeleteTravels`, `…_DeleteTravelsOnTheCommitRoad`).
  ⚠ Not the same road as the revision **follow** mirror (`fetch-diff` + `tree:merge`), where a
  delete never *takes effect* because `EXTENSION-TREE` §5.4 makes that merge additive — which is
  why F-11 forbids that road for keeping a folder current.
- **⛔ THIS ENTRY SAID THE OPPOSITE FOR A DAY, AND THE CORRECTION IS THE REUSABLE PART.** It read
  *"the marker is emitted by the auto-versioner, so a delete travels iff the folder carries the
  versions attachment"* — measured, both ways, in two live peers. **It was one kernel's defect
  read as the specification**: go's `handleCommit` was skipping the marker, §6.1 Am. 2 had always
  required it, and arch declined our proposed spec sentence as *"a kernel defect, not a spec gap"*.
  The same misreading had been in `entitysdk/poc_delete_propagation_test.go` since July, promoted
  there from an observation to a *"designed disposition"*. ⭐ **MEASURING IS NOT READING** — a
  measurement says what an implementation does, only the spec says whether it should; when a
  measurement implies a rule, quote the sentence it implies and check it exists. Full entry:
  **AP124**.
- **⚠ `extract(paths)` and `extract(since)` DISAGREE about whether a delete exists.** Same commit,
  both documented recipes, measured in `entitysdk/poc_delete_propagation_test.go`: the 4-step
  (`diff` → `collect_keys{added,changed}` → `extract(paths)` → `tree:merge`) **does not carry the
  delete**, because paths-mode resolves each entry against the **live** tree where a deleted path
  binds nothing, and a well-formed path that binds nothing is silently omitted (`core/tree/
  operations.go` §6.1). The 2-step (`extract(since: root)`) **does**, because since-mode walks the
  **committed** trie, which binds the marker. Each mode is locally correct; the pair is not
  substitutable. ⇒ **a hand-assembled convergence walk propagates deletes or not depending on
  which recipe it picked, with a success status either way** — which is F-11's *reach `pull` as one
  dispatched operation* earning itself on a mechanism. Routed to core-go as a judgement call.
- **A folder's merge rule rides the `pull`, and a `merge-config` MUST NOT carry one.**
  `merge-config` is **global** and its `pattern` matches paths **relative to the prefix being
  merged**, so no pattern can name a folder (`EXTENSION-REVISION` v3.16 §4.4.18 says this in its
  own pseudocode). The surface that makes a per-folder rule expressible is **3.17 H-7**:
  `revision:pull` takes `strategy` + `deletion_resolution`, forwards both to the merge, and stores
  neither.
  ⛔ **This entry used to say they *"outrank the whole §5.1 cascade for that one merge"*. That is
  FALSE under `EXTENSION-REVISION` 4.2 and it is the sentence that cost this seat three days** —
  see the per-call-road entry below. A per-call value outranks the rule record's **only at the
  paths the sync merge left open**, and *"decides only where the rule with that value in it
  decides without a record. Elsewhere the conflict stays open … A per-call value never reaches a
  path the sync merge decided"* (§5.1). It outranks a *config*, not the sync merge. `PullOp` takes
  `types.RevisionPullParamsData`; `workbench.PullFilesFolder` passes both halves on **every** pull,
  the default included — sending nothing is not *the default*, it is *whatever this peer is
  configured for*. ⛔ **Do not restore the old road**: we used to write a match-all config, pull,
  and delete it, with a mutex to bound the window; F-13 now makes that a MUST NOT and
  `TestNothingHereWritesAMergeRule` (repo-wide) is the guard. A bad rule answers **400
  `invalid_strategy` before anything is fetched**, so passing it unconditionally costs no round
  trip. ⚠ `keep-both` is a `strategy` and **never** a `deletion_resolution` — carrying the rule
  onto the wrong field fails only for a folder with a non-default rule.
- **⚠ A `FILES-RULE-OUTRANKS-CONFIG`-shaped check needs a COLLISION or it measures nothing.** A
  strategy is consulted only in the kernel's `// Both changed.` arm (`ext/revision/
  trie_merge.go`), so a *non-conflicting* edit merges cleanly with or without a per-call rule and
  the check passes against a host that passes no rule at all. Two further traps when building one:
  the three-way merge is **field-wise over the record's CBOR map**, so the two sides must change
  *different* keys (a `media_type` against a `modified_at`) — changing the bytes collides on
  `content`+`size` and is unresolvable under any rule; and those records cannot be written through
  the write surface at all, because F-3 correctly refuses to rebind a path whose bytes are
  unchanged. See `…_RuleOutranksConfig`, whose third arm is the falsifier.
- **Two auto-versioning devices editing one folder apart converge in ONE round at the go kernel,
  and the version cost is FLAT in the number of bound paths.** `FILES-EDIT-APART`, both sides
  auto-versioned and writing, one editing while the other deletes: identical head hashes after one
  mutual pull, the edit surviving under `preserve-on-conflict` with the same content hash on both,
  and **2 versions minted per pull** — the same 2 at 5 bound paths and at 13. ⭐ The flatness is the
  result: the open question (FILES §7 Q7) was whether a follower mints one auto-version *per bound
  path* on top of the fetched head, as another implementation's follower does, because that count
  grows and the devices then take more rounds to settle as the folder grows. ⚠ **It took two folder
  sizes to say so** — "+2 on four files" is equally consistent with per-merge and per-path, and one
  reading would have been reported as an answer.
- **A `pull` that reports `fast_forward` has not put any file's bytes on this device**, and that is
  measured, not a caveat: after the first pull the receiving peer holds the records and **does not
  hold the blob** (`files_pull_twopeer_test.go` logs it). The bytes are a second leg, by hash
  (`ContentAt(peer).FetchBlobClosure`). F-14 makes three sentences MUST NOTs for a surface — never
  report a pull's success as *the folder is on this device*; a file whose bytes are absent is
  *listed, not missing/empty/deleted*, described as *not available until the holder is reachable*;
  and *keep on this device* is recorded **off** the folder, because anything under the prefix
  travels. `workbench.FilesFolderPull` deliberately has **no field** that says the folder is here.

- **The flow verbs are `peers` / `share` / `offers` / `accept` / `shares` / `unshare` /
  `access`** (`shellcmd/share_op.go` + `workbench/access_policy.go`, `workbench/share_offer.go`).
  `share` writes the permission AND the offer record; `accept` writes the delivery permission and
  syncs. **The offer is a LABEL, not an authority** — `APP-CONVENTION-SHARE` §2.2 forbids
  inferring authorization from it, so seeing an offer and still getting a 403 is the two things
  being correctly separate. **The authorization is the policy table and not `AuthorShare`'s
  minted token**, and the REASON changed on 2026-11-23: it used to be that
  `ShareWithdrawalNotice` stated a `request`-minted token was *not recallable*. **That premise is
  gone** — core -K §5.1 records every root before it leaves the peer, so every token we issue can
  be named and revoked, and the notice's flag for it is deleted. The policy table is still the
  authorization because **policy is the authority and a token is one instance of it** (§3.1): the
  entry is what `renew` and `request` mint from, and a revoke that ran before the write can be
  undone by a renew minting from the old policy. ⇒ **`unshare` now does BOTH**, in that order —
  see the complete-withdrawal entry below.
  **`access` marks the peer's own kernel-seeded `*:*` row**: unlabelled it reads as a wildcard
  grant to a stranger, and hidden it would conceal a real grant.
- **⛔ `unshare` PERFORMS A TWO-OPERATION MUST, AND FOR MONTHS IT PERFORMED ONE OF THEM AND
  PRINTED A CAVEAT ABOUT THE OTHER.** `[source]` `shellcmd/share_op.go::Unshare`,
  `shellcmd.WithdrawDeclaredPolicy`, `workbench/withdrawal.go`, `entitysdk/capability_withdrawal.go`.
  `APP-CONVENTION-SHARE` §3.1 (stopping-a-share, DRAFT 1 + Am. 1, 2): the policy write **plus** a
  `revoke` of every root issued to that member carrying any grant the write removed. The order, and
  why each step is where it is:
  1. **Read the member's entry.** The removed set is *the entry as read immediately before the
     write, less what the write leaves* (Am. 1) — `configure` **overwrites**, so after the write
     that set is unrecoverable from the tree, and a host computing it from its own earlier records
     misses every grant another author put there and **fails open**.
  2. **Record it durably, BEFORE the write** (Am. 1, a MUST) — `app/workbench/withdrawals/{peer}`.
     ⭐ After step 3 the policy entry is already gone, **so this record is the only thing in the
     tree that says a member holds tokens meant to end** — which is exactly what makes an
     interrupted withdrawal look finished. `workbench.ListIncompleteWithdrawals` is the resume
     surface.
  3. **The policy write.** First by rule: a revoke before it can be undone by a `renew`.
  4. **The revoke**, selected by the grants a token CARRIES — never by re-deriving what a handshake
     would deliver now, which would make us a second authority beside the kernel's.
  ⚠ **An entry that cannot be READ gets no step at all** (Am. 2) — see the three-states entry in
  `CAPABILITIES-AND-GRANTS.md`. And **emptying is a step like any other**: withdrawing the last
  share is a write of the empty set, and planning from the write alone gives it no step, after
  which the entry stands and the withdrawal never reports done.
  ⚠ **The sentence is conformance surface, not wording.** *"Access ended."* is permitted only once
  every revoke has been **answered**; one refusal, or an unreadable issuance record, forbids it.
  `entitysdk.ShareWithdrawalNotice.UserFacingClaim()` composes it and **every renderer prints it
  verbatim** — the shell, the console and the Avalonia panel all already did, which is the single
  reason the correction reached all three surfaces in one commit.
  ✅ **Measured:** `shellboot/unshare_revokes_e2e_test.go` — SHARE-6 in its **no-reconnect** form
  (same pooled session, same token, refused `403 capability_revoked`), SHARE-11 (revoked whole, the
  kept grant back on reconnect, the withdrawn one still refused across it), SHARE-12 (a grant we
  hold no record of writing is still revoked, and it is the ONLY thing selecting that root).
  Planner arms in `workbench/withdrawal_test.go`.
  ⛔ **What it was blocked on was not a decision:** `ext/capability` was never wired, so `revoke`
  404'd. Three sessions of a tracker row read *"not started, not blocked"* and both halves were
  true. AP133, AP134.

- **A FOLDER IS ONE OBJECT ACROSS TWO PEERS, AND DIRECTION IS A PROPERTY OF IT** (S6, AP72
  + AP67's second instance). `workbench.FolderID(owner, root)` is the same string on every
  peer that participates — derived from facts both sides already hold, so it cannot be typed
  twice and needs no wire change (`app/share/*` is APP-CONVENTION-SHARE's namespace; a field
  there is a cross-impl coordination, not a local edit). Before it, `share` wrote
  `folders/{root}` and `accept` wrote `folders/{owner}.{their-root}`: **no field in common,
  so there was no object either side could name**, and every symptom the operator reported
  was that one gap. `MigrateFolderIDs` moves pre-S6 records once, at bootstrap, not in the
  loop — a control loop that rewrites declarations on every pass is a different and worse
  thing than one that reconciles substrate to them.
  **`Mode` is what the reconciler branches on now, and `IsLocal()` is not.** Origin says who
  ORIGINATED a folder; it is immutable and binary, and using it for direction is why `both`
  was inexpressible. Read direction through `Publishes()` / `Receives()`, never through
  `IsLocal()`. **An absent `Mode` means the PRE-S6 behaviour** (`EffectiveMode`: local
  publishes, received receives) and never `both` — defaulting it to `both` starts publishing
  folders an operator only ever *accepted*, over a grant that already exists, and that
  mistake is not symmetric. Set it through `ShellWorkspace.SetFolderMode` (verb: `direction`;
  panel: the Sync row's one button), never by writing the field.
  **`Mode: both` RUNS BOTH LEGS as of 2026-09-10, and the two peers DO NOT have to name the
  directory the same thing.** This entry said the opposite for four days and the correction is
  the interesting part, so both halves are kept. What was true: the owner never built the
  reverse leg, because `receiveFromPeers` admitted only peers whose state is `Accepted` while
  `declareLocalShare` writes `Offered` and acceptance is recorded in the *receiver's* tree. What
  was **wrong** was the conclusion drawn from it — that this needed a receiver→owner channel and
  was therefore one piece of work with conflict propagation. It needed neither.
  Two fixes, and both are the same move. `offered` on a folder **we own** is *our own act of
  sharing*, not a stranger's proposal, so requiring `accepted` there required a fact that
  structurally cannot arrive; and **the owner READS the receiver's record over the wire**
  (`ShellWorkspace.ObserveRemoteFolder`, `shellcmd/remote_declaration.go`) rather than waiting to
  be told — an AP11 dispatched read, authorized exactly when it is worth asking, because the
  reverse leg only exists when the receiver **publishes** and a publishing peer has already
  granted us `system/tree:get` (`SyncSenderGrants`). That read answers the root name too, which
  is the fact nothing could ever have inferred.
  **A failed read REFUSES rather than falling back to our own root name.** The binding a guess
  creates is durable and silent — a subscription to a prefix that does not exist on the far side
  is accepted, reports healthy, and delivers nothing forever. Not creating one is recoverable at
  the next pass.
  **BOTH SIDES MUST DECLARE `both`, and this is a requirement rather than a bug.** Direction is
  per-peer; a receive-only counterpart publishes nothing and grants no sender authority, so the
  owner's subscribe answers 403. `direction` now says so, on the machine the operator is looking
  at, naming the command to run on the other one. Gates:
  `shellboot/mode_both_asymmetric_roots_test.go` (bytes on disk, asymmetric roots, with the
  symmetric arm as the control that isolates the name as the variable) and
  `mode_both_reverse_leg_test.go`, whose `ReceiveOnlyCounterpart` arm is what stops the fix being
  re-broken by a helpful fallback.
  **What is STILL owed: conflict propagation.** The two were never one piece of work — that was
  the wrong inference above — but the receiver→owner channel is still genuinely needed for
  *"your change landed on my edit"* (`reviews/CONFLICT-PROPAGATION-OPTIONS-2026-09-08.md` §8).
  Note the verb takes a folder-id of `{owner-peer-id}.{sender-root}`, so an operator who accepted
  into a directory of their own choosing sees an id built from a root they never typed.
- **`direction` RECONNECTS AND RECONCILES, and until 2026-09-10 it did neither while its own doc
  comment said the reconciler had already forced the reconnect.** It rewrote the policy row and
  stopped. Grants are assembled at handshake (AP63), so the new authority was inert; and nothing
  ran a pass, so no leg was established. Two correct declarations on two machines, and the
  feature did nothing until some later pass happened to run — indistinguishable from it being
  broken. `share` and `accept` had both steps from the start; this verb was the odd one out
  because nobody ran the flow (AP71). **A false sentence in a doc comment is worse than none** —
  it is the sentence the next reader checks the behaviour against, and this one had been read at
  least twice.
- **`make threepeer-sync` runs the topologies two peers CANNOT EXPRESS.** Two peers are one edge,
  so the whole class of *"and then the third machine…"* questions had never been asked. Three
  containers, one real TCP network, every file assertion on bytes on disk at the far end.
  **Fan-out** (one folder, two receivers) reaches the per-peer policy row under a second writer —
  and the assertion that catches a clobber is **a change reaching B *after* C was added**, not
  "both got the backfill", because a second share overwriting the first row makes the *first*
  receiver go quiet. **Chain** (A→B→C) reaches whether an *ingested* file is observable to the
  receiving peer's own watcher; B forwards by publishing **its own mount**, never by republishing
  A's folder, so a forward is an operator act rather than an emergent property of receiving, and
  the safety half (a write at the middle must not reach the origin) is asserted. Both green.
  **`Mode: both` is measured with `note()`, never `ok()`** — a measurement dressed as a check is
  how an undesigned behaviour gets recorded as a passing requirement. Four peers and a triangle
  are still untested.
- **A REFRESH BUTTON ON TREE DATA IS A BUG REPORT ABOUT A MISSING SUBSCRIPTION** (AP73).
  Measured 2026-09-04: 12 of 15 panels held a tree subscription, and the 3 that did not were
  the 3 sharing panels — the only ones with Refresh buttons. `share.go` had nine exports and
  no `RegisterWake`. `workbench.WatchDeclarations` watches all four declaration prefixes;
  `SharingRegisterWake` hangs it off the **peer** handle and fans out, because `StatusRender`
  and `ShareRender` already take one and are already wake-safe. **Only the READ is wired** —
  `StatusReconcile` dials every declared device *and* writes to the tree, so wiring it to a
  wake makes a dialer out of an open panel and wakes itself forever. Before adding a refresh
  control, name the prefix and say why it cannot be watched; the one honest case here is a
  peer's offers TO us, which live in their tree and need a dispatched remote read (AP11).
- **`Sync` IS THE FRONT DOOR; the other four sharing panels are DIAGNOSTICS.** Five panels
  touched this one job (Shared Folders 10 buttons, Sharing Status 5, Local Files 5, Files 2,
  plus Peer Connections) over eighteen shell verbs — each added for a real reason, most of
  them the scar tissue of a defect this repo actually hit, and the sum unusable. `SyncPanel`
  is the two gestures and nothing else: *pick a folder → pick a peer → Share*, and *a card
  appears → pick a directory → Accept*. **Share is one gesture over two substrate steps** —
  it creates the mount itself, because the operator never says "mount"; that is a mechanism
  that leaked into the UI and it is why the flow had a step nobody could explain. Note it is
  the SURFACE creating a mount, never the reconciler, which refuses on purpose. Do not add a
  control here without asking which of the two gestures it serves; anything else belongs in
  the diagnostic panels, which are kept and not deleted.
- **THE FLOW IS A CONTROL LOOP NOW, NOT A SEQUENCE — declare, then reconcile.** Two records are
  written on purpose (`workbench/desired_state.go`): `app/workbench/devices/{peer-id}` and
  `app/workbench/folders/{folder-id}`. Everything else — the policy row, the mount, the
  subscription, the sync binding, the connection — is OUTPUT of `ShellWorkspace.Reconcile`
  (`shellcmd/reconcile.go`), which is idempotent and runs at startup, after any change, and from
  the `status` verb. `share` / `accept` / `unshare` **declare** (`shellcmd/declare.go`) and then
  DERIVE the policy row through `ApplyDeclaredPolicy` / `WithdrawDeclaredPolicy` — they do not
  write it. Read `docs/architecture/SHARING-DIRECTION.md` before touching this
  area — the argument is that a **wizard** (order-dependent, non-idempotent, with no
  representation of what it established) cannot survive a restart, and every restart defect in
  this flow is that one sentence. Four rules the loop owns and nothing else may duplicate:
  the policy row is a **union across both directions** and has exactly **one writer** (AP68 —
  it was fixed in the reconciler first, which only *healed* the clobber a pass later, and
  "the loop corrects it" is not the same as "nothing else writes it"); **a verb that changes
  what the operator wants MUST write a declaration**, because a change the declaration does not
  carry is undone by the next pass — that is how `unshare` silently reversed itself at the next
  launch; a policy change and **only** a policy change forces a re-handshake, because grants are
  assembled at handshake but reconnecting on every pass is an outage generator; and the loop
  **names** what it will not do rather than doing it — it never creates a mount (that writes to
  somebody's disk) and never deletes (that removes their files or their access).
- **A READ AND A PASS ARE DIFFERENT OPERATIONS, AND THE READING MUST SAY WHICH ONE MADE IT.**
  `ShellWorkspace.Reconcile` dials every declared peer; `StatusSnapshot` (`shellcmd/status.go`)
  reads the declarations and observes the substrate and does neither. The shell's `status` verb
  runs the loop **on purpose** — a read-only report has the same blind spot as the five verbs it
  replaced — but a *panel* refreshes, so wiring a pass to a wake or a timer turns a status
  surface into a dialer an operator leaves running overnight. Hence `StatusRender` /
  `StatusReconcile` as separate bridge exports, one shape between them, and `Reconciled` carried
  **in the outcome** rather than remembered by the caller: "verified by a pass" is a property of
  the reading, and a surface that has to recall which function it called in order to caption its
  table will eventually caption it wrong — always in the confident direction. Both entry points
  share `observeDevice` / `observeFolder` and `FolderStatus.problems()`, so a read and a pass
  cannot describe the same device, or the same fault, differently.
- **OUTBOUND AUTHORITY IS EXACTLY KNOWABLE; INBOUND IS NOT, AND NO SURFACE MAY FAKE IT.** What we
  grant a peer is our own `system/capability/policy/{peer}` row, so `DeviceStatus.OutboundGrant`
  is a fact and is printed. What *they* grant *us* lives in **their** capability table, which
  this peer cannot read — it is only ever OBSERVED, through deliveries arriving or through
  chain-errors. So the inbound direction renders as an observation (what has actually landed:
  `FilesPresent` / `FilesIngested`, and whether a subscription exists) and **never as a
  health dot**. A dot there asserts something about another machine we have no way to check, and
  it is wrong in exactly the case that matters — they revoked us and we have not tried since.
  `SharingStatusPanelTests.Inbound_Authority_Is_Stated_As_Unknowable_Not_Drawn_As_A_State` is the
  enforcement point; if it fails because someone added an inbound status field, **delete the
  field, not the test.**
- **RUN THE FLOW AND READ WHAT IT SAYS — a verb's printed guidance is a surface with no reader in
  the suite** (AP71). `share` went on telling the operator on the other machine to `mount` first
  and to `accept` without a directory for as long as S3 had been shipped, i.e. it instructed them
  to reintroduce the exact coupling S3 removed. Every gate was green; the operator doc had been
  corrected and the program had not. **When you delete or add an operator step, grep the
  PROGRAM's output for it**, not just `docs/`. `avalonia/README-SHARING.md` is the standing
  artifact for this — it is written by transcription from a real two-peer session, so writing it
  is running it.
  **AND GREP THE PUBLISHED DOCS FOR THE SENTENCE THAT USED TO BE TRUE** (AP80) — this is AP71 one
  layer out and it is the half we keep missing. A feature ships in code, in the one guide the
  session had open, and in a **plan** that now describes the past, and the plan is what a stranger
  opens to find out what the product does. Four published claims were false on 2026-09-08, each
  written by a session that shipped its feature correctly: the operator guide said concurrent
  edits were unhandled *the day after* they shipped, and the landscape doc still carried the
  provenance claim that had been retracted in `STATUS.md`, in this file and in the test, in the
  very section a reader goes to for what M3 is. **Nothing in the tree can fail on prose** — start
  from `CANONICAL-DOCS.toml`'s declared list, which is short, and search the **claim**, not the
  filename. Corollary: **a supersession recorded only in `STATUS.md` has not been recorded**,
  because nobody arrives at a topic through the rolling log; banner the document the next session
  will actually open.
- **THE FIRST CHANGE AFTER A RESTART IS NOT DELIVERED LIVE, AND THE CAUSE IS UNKNOWN — BUT IT IS
  A DELAY, NOT A LOSS, AND WE CALLED IT A LOSS FOR FIVE DAYS.**
  Measured 2026-09-03, both directions, no error on either side, `status` reporting `settled`
  throughout: restart a peer, and the next file changed never arrives while every one after it
  does. **That much still holds. The sentence that followed — *"it is not a delay, the change is
  gone, and only `resync` recovers it"* — was WRONG, and it was repeated in six documents.** It
  was written on 2026-09-03, *before the catch-up supervisor existed*, and nobody re-measured it
  after. `make twopeer-gui` PHASE 13 now does: the waived file lands **~107 s after it was
  written, with no resync and no operator action.** The mechanism predicts the number — the
  supervisor doubles its interval after every empty pass, so from a restart the passes fall at
  roughly t=0, t≈120 s, t≈360 s, and **every harness in this tree asserted on a 90-second window,
  which expires between the first two by construction.** *A window shorter than the mechanism's
  period turns a latency into a loss, and the write-up is then confidently about the wrong
  defect.* No bound is promised: the interval grows with idle time to a 10-minute ceiling, and
  `resync` / **Pull now** forces it. **Two obvious
  hypotheses are already refuted** (a missing outbound dial; a stale entry in our own pool — the
  evict-then-dial change was REVERTED rather than kept, because a cost justified by a dead
  hypothesis is not a fix). Read
  `docs/architecture/reviews/FIRST-CHANGE-AFTER-RESTART-IS-LOST-2026-09-03.md` before touching
  this — §4 lists what has not been ruled out, and the first question to answer is whether the
  loss is on the send side or the receive side, which nobody has instrumented.
- **`CandidateData.PeerID` IS EMPTY ON EVERY mDNS CANDIDATE — USE `entitysdk.CandidatePeerID`**
  (AP82, fixed 2026-09-09). Per EXTENSION-DISCOVERY §2.1 the field is null until IDENTIFY, and the
  only writer of the populated form — `discovery.Handler.PromoteSuccessor` — has **zero callers in
  either tree**. The claimed peer-id travels in the `peer_id_hint` TXT key and nowhere else. So
  reading the field is not a stricter check, it is a **guaranteed miss**, and three consumers here
  joined on it: the reconciler's address refresh, `dialableAddressFor`, and the `peers` verb.
  All three did nothing at all, for every peer, on every pass, since they were written — **the
  `peers` verb had never listed a single discovered peer.** The Nearby panel read the TXT hint and
  worked, which is why discovery looked healthy while every consumer of it was inert.
  **Two readers of one announcement using different keys, and only one of the keys is ever
  populated.** The tell is a join that silently yields nothing rather than failing; a fixture that
  fills the field in cannot reproduce it, which is AP58's shape at the level of a value. Trusting
  the hint is correct **only** for deciding where to dial a peer we have already declared — the
  peer-id is matched against a record we hold and the dial authenticates, so a false hint costs a
  failed handshake, never a wrong peer. It is not sufficient to admit a peer, mint a grant or bind
  an identity. Gates: `entitysdk/candidate_peerid_test.go`, `shellcmd/discovery_address_test.go`,
  both with an anti-vacuity arm asserting the field really is still empty.
- **A REMEMBERED ADDRESS IS A HYPOTHESIS; A LIVE ANNOUNCEMENT IS AN OBSERVATION** (fixed
  2026-09-09, found 2026-09-08 on the first real two-machine run). Measured: 45 minutes of
  `connection refused` at a port the peer had moved off, **zero** successful connections, and the
  operator's folder syncing one way because inbound worked and outbound never came up — while
  that peer sat on the LAN announcing its real address the whole time. The intent was right — a
  stored address is the only source that survives a restart — and **the error was treating
  *durable* as *authoritative*.** Now: `dialLadderFor` (`shellcmd/reconcile.go`) puts **discovery
  first and the declaration behind it**, `ensureOutboundRoute` tries EVERY address rather than the
  preferred one, and the address that answered is written back through `RememberDeviceAddress`.
  Walking the ladder is also what makes trusting the mDNS claim safe: a spoofed announcement costs
  one failed handshake and we fall through, instead of replacing a working address. Keep the
  fallback — dropping it turns "discovery first" into "discovery only" and breaks every peer that
  is asleep or on a network with no multicast.
- **A PEER WE CANNOT DISPATCH TO MUST NOT RENDER AS "CONNECTED"** (fixed 2026-09-09, same run).
  `ConnectedPeers()` is the connection **pool**: it holds sessions in both directions and tags
  neither, so an inbound-only session — they dialled us, we never dialled them — was
  indistinguishable from a working one. That is the exact state in which sharing is half-broken
  and the most likely one, since a dial-by-address authorizes only the dialer (AP63). **The panel
  and the run log contradicted each other in the same session and the reassuring one was on
  screen.** `DeviceStatus.OutboundRoute` now carries the direction, sourced from
  `dialedThisProcess`; the shell prints `inbound only`, the Sharing Status panel says *"they can
  reach us — we have no connection to them"* in Goldenrod and never DarkSeaGreen, and
  `DeviceStatus.directionProblem` is the **one writer** of the sentence, shared by the pass and
  the read so the two surfaces cannot drift. **It fires for a RECEIVE-only folder too** — that
  was a live error while writing it, and AP63 already had the answer: a sync is mutual, the
  receiver dispatches out to subscribe and pull the closure, so an unreachable peer breaks an
  incoming folder just as completely and merely presents as *"nothing is arriving"*. The
  consequence sentence differs by direction because those two symptoms send an operator to
  opposite machines.
  ✅ **Direction IS observable as of 2026-09-17 and the workaround is retired** — this bullet said
  *"not observable from core-go"*, which was true (`Connections()` concatenated and tagged nothing;
  `IsConnected` conflates the pool with the §6.11 reentry map), was routed as
  `reviews/CONNECTION-DIRECTION-AND-BILATERAL-REACH-2026-09-09.md`, and core-go answered it with
  `Connection.IsOutbound()` / `Direction()`, recorded once in `PerformConnect` (their row 13).
  `entitysdk.PeerInfo.Direction` — **declared and deliberately left empty from the day it was
  written** — is populated, and `AppPeer.HasOutboundConnection` is the question every caller was
  actually asking. `ShellWorkspace.dialedThisProcess` is **gone**.
  ⭐ **Adopting it was not tidying, and the reason generalises: a REMEMBERED ACT and a CURRENT
  FACT are different claims, and they diverge in the direction that reassures.** *"We dialled
  this peer"* stays true forever; *"we hold a connection to this peer"* stops being true the
  moment it drops. So `OutboundRoute` — the field whose entire purpose is to stop a surface
  asserting a route it does not have — went on asserting one, for the rest of the process, after
  a mid-session drop. **The workaround reproduced the defect it was built to fix, one layer in.**
  The tell is a set named after something *we did*, standing in for something that *is*.
  Second consequence, and it is a behaviour change worth knowing: the memory also suppressed
  re-dialling, so the loop could see the route was gone and decline to act. What remains is
  `dialFailedThisProcess`, a **cost bound** (do not re-walk a ten-second address ladder for a peer
  that is switched off) and not a fact about the relationship — so a dropped connection is now
  re-established by the next pass instead of waiting for an operator to type `connect`.
  Gate: `entitysdk/connection_direction_test.go`, and **the pair is the assertion, not either
  half** — both arms run against one pair of peers in one pool, so bob's view of the wire must be
  outbound and alice's view of the *same wire* inbound. A field hard-coded to either value passes
  a single-direction test; mutation-checked, and it fires.
- **AN UNREACHABLE PEER WRITES A PERMANENT ENTITY PER STATUS TRANSITION, AND THE CAUSE IS THAT
  `maintain-peer` READS AN IN-MEMORY MAP TO DECIDE WHETHER A RELATIONSHIP EXISTS** (measured
  2026-09-09; core-go's, routed as
  `reviews/CORE-GO-MAINTAIN-SESSION-DIES-AND-THE-GRAPH-DOES-NOT-2026-09-09.md`).
  The reconnect lifecycle has two halves with **different lifetimes**: the continuation graph
  (`system/inbox/network/{peer}/*`) and the lifecycle subscriptions are tree-resident and restored
  at open; the maintain **session** is a map on the handler and dies with the process. So
  `existed` is false on the first call of every new process, `maintain-peer` takes
  `dropSession` + 502 instead of the arm-the-retry + 200 branch core-go added *specifically to
  stop this marker family*, and every later peer-status transition dispatches
  `system/network:restore-subscriptions` into an empty map → **404 not_found** → one permanent
  `chain-errors/lost/…/notif-sub-…` marker, forever.
  **The op is `restore-subscriptions` and NOT `reconnect`, and the marker's own body is what
  says so** (corrected 2026-09-09 by audit, after the first write-up named `reconnect` in three
  documents). `advance.go` binds this marker **only** when the continuation has no `on_error`,
  and sets `reason` to the failed op's `code` verbatim — so `reason=not_found` reaches the
  resubscribe continuation and nothing else: `reconnect`'s continuation *has* an `on_error`
  (routing to the backoff path, which is exactly the fix that works), and the backoff's own
  `maintain-peer` answers 502 `connection_failed`. **Consequence worth more than the correction:
  the trigger is the far peer RECONNECTING TO US, not going away** — both lifecycle
  subscriptions fire on `created`/`updated` with no filter on the status value, so an
  inbound-only peer whose retry loop keeps succeeding writes one marker per success. That is why
  the cadence matched their dial interval.
  **Four arms, and the two NEGATIVES are the load-bearing ones** (`shellboot/chain_error_growth_probe_test.go`):
  a peer never reachable → 0 markers (no session, so no graph); established-then-closed in one
  process → 0; **restart, then one status transition → the operator's marker, exact shape**;
  and `CollectExpiredMarkers` on expired markers → 1→0, a **real** removal. That last arm is not
  optional — `HistoryConfigData.MaxDepth` looks identical and prunes nothing, and a second no-op
  knob would have inverted the conclusion. **So the growth is BOUNDED at one retention window**
  (24 h default, knob at `system/config/chain-errors` → `retention_ms`), ~6,000 entities at the
  observed rate — noisy, not disk-filling. Do not set a local retention override to mask it: that
  discards real chain forensics for someone else's bug, and the trigger is the peer we cannot
  reach, which the dial ladder above is the actual fix for.
  **Every arm that runs in ONE process measures zero**, and one process is what every test in both
  trees uses — the defect lives exactly at the boundary a suite does not cross.
- **THE CONNECTION IS BILATERAL IN THE PROTOCOL, AND BOTH HALVES ARE GATED OUT OF OUR TOPOLOGY**
  (measured 2026-09-09; the operator's question, and a better one than our bug).
  The kernel has **§6.11 reentry** — `registerInboundForReentry` caches every accepted connection
  by peer-id so a handler can originate back over it — and **§6.5(b) reciprocal grant**, whose own
  comment says *"that single reciprocal grant is what makes the pair symmetric"*. So "why do we
  need two one-way connections" has a real answer: **we should not, and the mechanism exists.**
  Both are gated on predicates a LAN peering never satisfies. Reentry is consulted only when
  transport-profile resolution **errors** (`establishRemote`, `core/peer/remote.go:935`) — so a
  profile that resolves to a *dead* address dials the corpse forever while the peer's live inbound
  connection sits one map lookup away, which is exactly the operator's 45 minutes. The reciprocal
  grant is sent only when `EstablishedViaRendezvousKey()`, and two laptops on a LAN dial by
  address, so it is never sent in either direction and each peer must independently dial the
  other. **Do not build around this locally** — the ask is routed in the review above; our own
  outbound dial per process is the correct workaround meanwhile.
- **THE ADDRESS AN OPERATOR TYPES IS A DURABLE FACT AND BELONGS IN THE DECLARATION.** `connect`
  used to put it in `ShellWorkspace.Conns` and the kernel's pool — both process memory — so it
  died with the process and the reconciler had nothing to dial after a restart.
  `RememberDeviceAddress` writes it to `app/workbench/devices/{peer}`, and **updates only, never
  creates**: connecting is a means, not a relationship, and dialing a peer to look at its tree
  must not enroll it in one the loop then maintains forever. Related: **our own outbound
  connection is derived runtime state that must be re-established at open** (AP62's shape again)
  — the loop does it once per process, because a connection has a direction for *authority* and
  none for *display*, so `ConnectedPeers()` says "connected" over a route we cannot dispatch on.
- **`system/network:maintain-peer` IS the reconnect engine, and we hand-rolled around it for
  months.** It connects, installs the §4.1 continuation graph, retries **forever** with derived
  backoff, and restores subscriptions on reconnect; `entitysdk.NetworkClient.MaintainPeer` wraps
  it and the handler is registered by default. It had **zero callers in shipped code** — ten
  references, nine in its own file and one in its own test — while three verbs called
  `AppPeer.Connect` once and called that a relationship. Its session map is in-memory with no
  rebuild at open, so the **caller** re-issues it per launch; that is the reconciler's job.
  `MaintainOpts.Address` is bare `host:port` — `RegisterRemote` refuses a scheme and builds a
  TCP profile, so a `ws://` address cannot be passed here at all. This is D20 aimed at our own
  SDK: **grep `../entity-core-go` AND `entitysdk/` for the thing you are about to build.**
- **A file holds what you need in order to find the tree; the tree holds everything else.**
  Identity, store path and listen address are pre-peer facts and must be on disk. Everything
  after that — devices, folders, and eventually `gui-layout.json` and `browser.json` — belongs in
  `app/workbench/`, where it is addressable, watchable and travels with the peer. The layout
  file's stated reason for being a file (a peer-id key never matches twice under an ephemeral
  default) died with the ephemeral default; migrating it is owed, and needs a read-both /
  write-tree transition so an existing install does not lose its layout.
- **A CONFLICT IS DETECTED, RECORDED, LISTED AND UNDOABLE — and the DEFAULT does not put a
  second file in the folder** (`workbench/conflict_detect.go`, `conflict_record.go`,
  `shellcmd/conflict_op.go`; verbs `conflicts` / `resolve`; the *Sharing Status* panel's fifth
  section). Before it, a delivery that landed on your edit replaced it silently — nothing was
  destroyed, the chain kept both, and the replaced version sat where no surface rendered and no
  verb reached. **A recoverable loss nobody is told about is an unrecoverable one.**
  **`EXTENSION-REVISION` §2.3's keep-both is the wrong DEFAULT here and the reason only shows
  up in the topology this product ships**: it keeps local at the path and puts the incoming
  version in a sibling, so in a one-way share the receiver stops converging to the owner's
  version and *the owner is never told*. The default converges and records what it replaced;
  `keep-both` is a per-folder declaration (`FolderData.Conflict`, absent means record — never
  keep-both, for `EffectiveMode`'s reason). **Both versions are recoverable either way; the
  difference is whether both are PRESENT** — keep the word `keep-both` for the sibling form
  only, because it is a cross-impl term and `KeepBothSuffix` is byte-identical to
  `ext/revision/strategy.go`'s naming by obligation.
  **`resolve -keep mine` writes through the FILESYSTEM, and the obvious route is a silent
  regression**: restoring through `local/files:write` records with a DELIVERY's provenance, so
  the next catch-up pass reads that head, concludes the copy is stale, and undoes the
  operator's choice minutes later with nothing said. Writing into the mounted directory makes
  the watcher record `local/files:watch`, which is the truth. It also **declines that exact
  delivery** — the resolved record is keyed on (path, mine, theirs), which is the identity of
  one collision — so a pass cannot re-materialize it. Gated by restoring and then running two
  `resync` passes.
  **THE RULE IS THE FOLDER OWNER'S, AND EACH SIDE USED TO READ ITS OWN COPY** (AP94, fixed
  2026-09-11). `FolderData.Conflict` is per peer, travels on no wire field, and was read locally by
  whichever side the collision landed on — so A could declare `record` while B declared `keep-both`,
  for one folder, and **neither machine could notice**: each side's surfaces are correct about its own
  declaration and blind to the other's. Found by arguing for the rule that forbids it; the ask we
  routed came back as *a `shared` subject MUST name its reconciliation rule*, and the first thing it
  indicted was us. `FolderID(owner, root)` already designates the owner on every peer, including
  under `Mode: both`, so no wire change was needed. Now: the reconciler reads the owner's declaration
  and records it as an **observation** (`workbench/observed_state.go` — its own prefix, its own type,
  **never a field on the declaration**, because hearsay merged into a declaration means two different
  things depending on which side of the folder you read it from), and the delivery handler reads what
  the reconciler recorded rather than dialing. **A rule we have never read HOLDS the collision**
  (`409 conflict_rule_unknown`) — nothing overwritten, deliveries unaffected, released by the next
  pass. **The receiving side's verb REFUSES** and names the machine to run it on: its copy is not
  consulted, so accepting the write would hand an operator a success line for an instruction the
  product will not carry out. **Scope the refusal to RESOLVING, never to delivering** — a hold that
  stopped the folder is a worse failure than the divergence and is indistinguishable from it in the
  moment, which is why the release is gated as carefully as the hold. **And the sentence has ONE
  writer**, on `FolderStatus.problems()`, so a read and a pass cannot describe the state differently;
  the pass adds only the fact it alone has, in the Note. **A SAFETY OUTCOME MUST NOT CONSUME A SAFETY
  BUDGET** — a held delivery was first accounted against the conflict-storm burst limiter, which is
  backwards: a hold writes nothing, so spending budget on it does not make the check stricter, it
  makes the diagnosis worse (an unreachable peer fills the window and the operator is told
  *"conflict storm"*, a fault on their own machine, when the cause is another machine). The tell is
  a counter documented as *things this process acted on*. **And ask the owner by the CANONICAL
  folder id** (`FolderID(owner, root)`), not by our local record's id — they differ only for a
  pre-S6 record `MigrateFolderIDs` could not move, and there the local id asks for a path the owner
  does not have, holding every collision **forever** while files keep flowing.
  ~~Known gap, named rather than left to be found: **there is no GUI control for the rule at
  all.**~~ — **CLOSED 2026-09-16.** `StatusSetConflictRule` (bridge) + the *Sharing Status* panel's
  per-folder rule line and toggle. It was `D23`/`AP57` in its purest form — `StatusResolveConflict`
  was exported so *resolving* was reachable, `SetFolderConflictPolicy` was not, so the read-write
  model wore a read-only surface — and `AP49` underneath it: `FolderStatus.OwnerRuleKnown` and
  `OwnerConflictPolicy` were computed on **every** reading and declared by nothing in the DTO, so
  `System.Text.Json` dropped both one field short of the screen.
  Three rules the control obeys, each already earned elsewhere in this file.
  **The control is offered on OWNED folders only** and the row otherwise names who owns it: the
  verb refuses on a folder this peer does not own, so an enabled button would be a surface
  accepting an instruction it cannot carry out, and a *disabled* one would read as a permission
  fault. **`ruleSettableHere` is its own DTO field rather than the renderer reading `local`** —
  the two are the same predicate (`OwnerOf(self) != self` ⟺ `!IsLocal()`) asked for different
  reasons, and conflating those two questions is what `AP94` is the entry about.
  **Three states, not two:** `OwnerConflictPolicy` is empty exactly when `OwnerRuleKnown` is false,
  and a renderer defaulting that to `record` deletes the one sentence that explains the symptom —
  while the rule is unread a collision is **HELD**, not applied. Gates:
  `SharingStatusPanelTests.The_Conflict_Rule_Is_Settable_Only_On_A_Folder_This_Peer_Owns` and
  `An_Unread_Owner_Rule_Says_Held_Rather_Than_Defaulting_To_Record`, each mutation-checked and each
  caught by exactly the mutation it is named for; plus
  `SyncPanelTwoPeerTests.The_Status_Envelope_Carries_The_Conflict_Rule_And_The_Export_Changes_It`,
  which is the only arm that reads what Go actually emits — **both panel tests drive
  `SeedFolderForTests` and would pass with all three fields renamed on the Go side**, rendering
  *"rule not yet read"* for every folder forever. It runs on a **test-scoped** peer because the
  fields are per folder and `BridgeFixture.DefaultPeer` is shared (`AP70`), and it carries the
  anti-vacuity arm that sets the rule **back** — without it an export that writes `keep-both`
  unconditionally passes, which is the one value that stops a folder converging.
  ⚠ **The height floor moved 900 → 960 and that is not a fix.** The two earlier raises were new
  *sections* — fixed chrome. This is a line, and sometimes a button, on every row of the **folders
  list, which has no height bound**, so the growth is per folder and no constant bounds it. The
  open item below is now one row of text closer to firing.
  **A path with no chain is NOT a conflict**, and that is the storm rule, not caution: recording
  is what the classification reads, so treating an absence as a collision conflicts a whole
  folder on the first pass after an upgrade. Carried on the record as `recoverable: false`.
  **The anti-vacuity arm is what caught the head-provenance bug** — one delivery to an edited
  file and one to an untouched file, in the same pass, asserting **exactly one** conflict.
  Without it `return conflict` passes. `SYNC-LIMITS-AND-FAILURE-MODES` §5 has all four storm
  rules and how each is met; the burst limiter is a **sliding** window (10 per 2 min) because a
  resetting counter lets 2×limit through across two adjacent windows.
- **`history query` IS the recovery surface, so it has to take the paths people type and say
  who wrote each position.** Both were broken and both were found by running the flow, not by
  reading it (AP71's shape). It passed its argument to the handler **raw**, so `@alias/…`
  matched nothing and the operator got *"(no transitions recorded — is a config installed?)"*
  — a confident diagnosis pointing at the one thing that was fine. A **bare** path must keep
  passing through untouched (the store canonicalizes it against the local peer, which works
  from any WD; `sh.Resolve` on a bare path at the REPL root yields `/local/files/…` with no
  peer in it and matches nothing), so `historyPath` resolves the `@` form **only**. And the
  renderer dropped `Handler`/`Operation`, which the recorder has always carried: on a shared
  folder that column is the whole operator story — `local/files:watch` is *you edited this*,
  `local/files:write` is *their copy replaced yours*. Note the harness consequence: a chain
  assertion that only counts positions is satisfied by four DELIVERIES, so assert that both
  provenances appear.
- **THE LIVE PATH LOSES FILES UNDER BURST, AND A FILE COSTS ~8 DELIVERY-QUEUE SLOTS, NOT ONE**
  (AP77, AP78). Measured 2026-09-07 (`make loadtest`): 2000 files into a shared folder delivers
  **676 and stops forever**, because the SENDING peer's subscription shards saturate and drop
  before anything reaches the wire — no failed delivery, no chain error, no counter that moves
  on the receiving side, both peers reporting healthy.
  **Two causes, and the second was ours.** The ring is configurable, and `entitysdk` sets 4096
  slots against core-go's 65536 on a real memory measurement (~20.3 MB/peer, eager, never
  released). 4096 was justified as core-go's *"sized for 1000+-file mount bursts"* plus 4×
  margin — **but that counted FILES and the queue counts NOTIFICATIONS**, and one mounted file
  emits the watcher's file entity, the ingest document and the blob bindings. Swept
  (`TestLoad_QueueDepthSweep`, ring × burst, supervisor off): 4096 → 675/2000; 16384 → 2000 ✓
  but 2949/10000; **65536 (core-go's own default) → 9100/10000**; 262144 → 10000 ✓. Bracketing
  those puts demand at **6.5–8.2 slots per file**. So `shellboot.DefaultDeliveryQueueSize` is
  65536 — the application tier making the opposite call to the library, exactly as it already
  does for `DisableRegistry` — and `Config.DeliveryQueueSize` exposes it, because it had been a
  documented mitigation reachable from **no frontend at all**. **And no value fixes it**: the
  cliff moves with the ring and never goes, since the producer is a person with a file manager.
  **CORRECTED: live delivery is ~2.3 s fixed + ~0.36 ms/file, and the old "~90 files/s / catch-up
  is 20× faster" was wrong** — the 90 came from a 200-file run that is almost entirely fixed
  setup, i.e. an operation's overhead divided by its file count. Leaning on catch-up is still
  right, but for the other reason: `EXTENSION-SUBSCRIPTION` §5.5 makes delivery **best-effort**
  and SHOULDs periodic reconciliation, so a subscriber that does not reconcile loses things at
  any speed. **We built that supervisor without reading §5.5 — D20 aimed at the SPEC for the
  first time**, having aimed it at the kernel four times. Routed with the layering question in
  `reviews/SUBSCRIPTION-SATURATION-AND-THE-LAYER-BOUNDARY-2026-09-07.md`; the part we cannot fix
  here is that a subscriber can neither discover the publisher's ring size nor see its drop
  counter, which is why the adaptive rate is a blind heuristic and not a feedback loop.
  A backfill pass runs ~1,900 files/s and a pass with nothing to do costs **0.24 ms/file**
  (2000 files in 472 ms), because F9 already short-circuits on an equal blob hash.
  Hence `shellcmd/catchup.go`: a 60 s supervisor that
  re-derives the truth by asking each sender what it holds. It is **on by default whenever
  `ReconcileOnStart` is** — wired in `Bootstrap` and not per-frontend, for AP67's reason — and
  it does **not dial**, which is what makes it safe on a timer where `Reconcile` is not.
  **`PeerManager.Destroy` stops it**; until 2026-09-07 it did not, and a destroyed peer left a
  goroutine taking passes against a closed store for the life of the process. **And
  `ReconcileOnStart` answers the wrong question** — it means *"I have durable declarations"*
  where the loop needs *"am I long-running"*, so an in-memory peer that accepts a share
  mid-session is still uncovered. Which surface runs it, and why defaulting it on for every peer
  is not free, is `SYNC-LIMITS-AND-FAILURE-MODES.md` §7.
  `shellcmd/delivery_health.go` surfaces the kernel's own `DroppedDeliveries()` through
  `status`; it had zero readers in this repo before that, which is **D20 aimed at the kernel
  for the fourth time.**
  ⚠ **THE 676 NOW CIRCULATES COHORT-WIDE AND IT COMES BACK RESHAPED — CHECK THE SHAPE, NOT THE
  NUMBER** (2026-11-26). Arch's DATA-EXCHANGE §18.3 cites it for *"a notification is a trigger,
  never a queue"*, i.e. as a **receiver-side** queueing lesson. It was a **sender-side** drop,
  before the wire, so receiver coalescing cannot address the case at all — and the remedy it
  actually points at (a reconcile that depends on no notification) is the one §18.3 omits.
  **This is AP138 aimed at our own data by somebody else**: the number was right, the inference
  did not follow from it, and the reshaping is invisible unless you re-read the measurement.
  ⇒ **when another seat quotes one of our measurements back at us, re-read ours before agreeing
  with theirs.** Mirror of `AGENTS.md`'s *measure it in your tree before repeating the number*,
  pointed the other way.
  ⛔ **And the reverse error is ours to avoid: `previous_hash` catches zero HERE and that does
  not transfer.** Our zero was on the **per-path** live road, where a folder writes most paths
  once, so a dropped notification has no successor to mismatch. A follow subscribed to the
  folder's **head** — one URI rewritten every commit — *does* have successors, so the gap
  comparison works there. **The residual is the tail: the last notification before the source
  goes quiet, which no comparison can ever detect.** Keep the claim at the tail; the blanket
  form is wrong and we nearly routed it. Routed as `-26-a` §2. The catch-up makes a drop a DELAY, not a loss — it is not
  backpressure, and real backpressure belongs in the kernel's queue.
  **The RATE ADAPTS, and the four properties are load-bearing** (`nextCatchUpInterval`, a pure
  function so it is gated without a clock). **The CEILING IS DERIVED FROM WHAT A PASS COSTS, not
  a constant** (`settledCeiling`, added 2026-09-08 on an operator report). The intervals double,
  so the PASSES land at t=0, 2 min, 6 min, 14 min, 24 min — four empty passes and every folder
  was on a ten-minute check, *whatever it cost to look*, which on a 1,000-file folder is 0.24 s.
  The resting interval is now at least 100× a pass (≈1% duty), floored at the base rate and still
  capped at the 10-minute hard ceiling: a ~1k-file folder rests at **60 s** (which is also
  Syncthing's default rescan interval), a 10k-file folder at 4 min, a 100k-file folder at the cap
  as before. `SYNC-LIMITS` had already named this as a known limitation — *"adapts to whether it
  is finding anything, NOT to folder SIZE"* — and it sat as a limitation rather than a bug
  because nobody had multiplied the ladder out into wall-clock latency. **A back-off whose
  ceiling is not derived from a measured cost is a latency budget nobody signed off.** The receiver cannot see the sender's counter, so
  the only local signal is *its own passes*: recovered something → we are behind; recovered
  nothing → we are not. **Recovery is asymmetric on purpose** — back off by doubling to a
  10 min ceiling, return to the 5 s floor in ONE step, because being slow to notice a burst is
  a failure an operator feels and being slow to relax is not. **The ramp up is a gradient, not
  a snap to the configured rate** — clamping it at `base` jumped 5 s → 60 s the instant a burst
  ended and discarded exactly the rates worth having while a copy trickles in, so `base` sets
  where the ramp STARTS and is not a floor. And **the wait is never shorter than the pass that
  produced it**: without that, a folder whose pass takes 20 s runs back-to-back forever, which
  burns the peer *and* re-reads a moving target. Settling first is not just cheaper, it is more
  correct — a catch-up reads CURRENT STATE rather than replaying a change stream, so one pass
  over a settled folder gets everything.
- **A BOUND WITH NO MEMORY BOUNDS THE FOLDER, NOT THE PASS** (AP93, fixed 2026-09-11). The backfill
  walk stopped at `backfillWalkLimit` (20,000) for a real reason — an unbounded walk driven by a
  remote response is a denial of service with our own CPU — reported the truncation honestly, and
  restarted from the base prefix every pass. The traversal is deterministic, so **every pass returned
  the identical prefix**: 25,000 entities, two passes, **0 new paths, 5,000 unreachable** for as long
  as they did not change again, with every gate green and the limit shown in the UI. **The tell is a
  cap on a REPEATED operation with no cursor beside it**, and the giveaway is a disclosure in the
  present tense (*"this is a prefix of the folder"*) where the honest sentence needs a future one.
  The walk now resumes after a cursor (`shellcmd/backfill_cursor.go`). Three things it cost, each
  worth knowing before touching it: **a directory must sort under its own name plus a separator, not
  its bare name** — leaves under `d` all begin with `d + "/"`, so with siblings `a` and `a.txt` the
  bare-name key emits `a/x.txt` before `a.txt` while `a.txt < a/x.txt`, and one transposed pair is a
  file the cursor skips forever, invisible in any fixture whose names do not collide at a separator;
  **the subtree prune is what makes a resumed pass cheap in ROUND TRIPS**, and its off-by-one drops a
  whole subtree while reporting a clean, complete, shorter folder, so the gate asserts the tail
  property at EVERY position rather than one; and **the supervisor had to learn the same
  distinction** — it backs off on *"recovered nothing"*, which the first segment of an oversized
  folder legitimately reports, so `CatchUpResult.Incomplete` holds the floor. Without that last part
  the fix delivers progress on every pass and an hour between passes, which is the defect rebuilt on
  top of its own repair. The cursor is **process memory** (restart re-walks from the top, files
  short-circuit on F9) because persisting it means one tree write per truncated pass on a watched
  prefix. Control arm: `TestProbe_BoundedWalkMakesNoProgress` stays pointed at the cursorless entry
  point and still measures 5,000 unreachable.
- **THE SYNC LEG HAS NO ROLLBACK FLOOR, MEASURED, AND IT IS STILL OPEN.** `fetch.Consumer.acceptSeq`
  refuses a published root whose `seq` went backwards; the sync leg has nothing. Measured
  2026-09-11 (`shellboot/sync_rollback_probe_test.go`): capture a v1 delivery while current, let v2
  land, re-dispatch v1 — **status 200, no error, and v2 is gone from disk.** What is measured is that
  the HANDLER has no ordering check, at the entry point a live delivery and a backfill both reach, so
  an **out-of-order live delivery lands here by accident with no attacker**. What is NOT measured is
  that an unauthorized remote party can trigger it — the probe does not cross the wire, and the two
  sentences are kept apart in the source because only the first is run. The probe **pins** the
  measurement rather than logging it, because the claim is carried in the specification seat's text
  (their floor row is now per-leg, partly on our reading). **Do not build the floor on content or on
  "older mtime" alone**: the control arm is a sender genuinely reverting its own file, which must
  still be followed, and a restored backup carries an old mtime.
- **RECORDING IS FLAT AND UNBOUNDED; AUTO-VERSIONING IS NEITHER — and the difference decides an
  API.** Measured (`make perfreview ARGS="-run TestFeatureCost"`). History recording: **2
  entities and ~1.2 KB per write, with latency that does not grow** (p50 141 µs at 1k writes,
  165 µs at 100k). Affordable, which is why a receiving folder turns it on. **But nothing
  prunes it**, and the cost is per WRITE not per file — a continuously-rewritten file (a log, a
  database, an editor swap file) is ~1.2 GB/day, with no error, until the disk fills.
  Revision **auto-versioning** is the opposite: ~4.5 entities per write and p50 452 µs → 7 ms
  over 5,000 writes, because each write recomputes a trie root over the whole prefix. So
  **auto-version must never be a per-folder toggle** — it is correct on a small curated prefix
  an operator points at deliberately, and a trap as a checkbox beside a shared folder. The
  numbers, the failure modes and the operator's triage order are in
  `docs/architecture/SYNC-LIMITS-AND-FAILURE-MODES.md`; read it before promising anything about
  load.
  **AND THE BOUND THE SUBSTRATE APPEARS TO OFFER IS A NO-OP — do not plan around it.**
  `types.HistoryConfigData.MaxDepth` is documented *"Max transitions per path"* and the recorder
  calls `prune` after every transition, so it reads like the fix. Measured
  (`shellboot/history_maxdepth_probe_test.go`): `max_depth=3`, twelve writes, **twelve
  transitions still reachable**. `prune` walks to the nth transition and returns having written
  nothing — and it cannot easily do otherwise, since transitions are immutable and
  content-addressed, so severing a link cascades a rewrite of the whole retained chain. Its
  comment's *"GC handles cleanup"* names a garbage collector that **does not exist anywhere in
  the cohort**. Setting it is a pure cost: an O(max_depth) walk per write, for nothing. Routed as
  `reviews/CORE-GO-HISTORY-MAXDEPTH-PRUNES-NOTHING-2026-09-07.md`; core-go's own
  `TestRecorderMaxDepthPruning` asserts `count >= maxDepth`, which passes with the feature
  deleted. **This is D20's fifth payout and the first that came back negative** — which is the
  point of running it: *"the substrate does not have this"* is worth as much as *"it does"*, and
  only one of the two is free.
- **SO THE GUARD IS TO STOP, AND STOPPING KEEPS THE OLDEST VERSIONS AND LOSES THE NEWEST — say
  that out loud rather than shipping it quietly** (`shellcmd/history_budget.go`). With no
  pruning below us and no GC, the only lever that bounds disk is to stop adding, and the trade
  is backwards for recovery. It is right for the workload it catches (nobody wants a log file's
  version history) and it is why a tripped limit is a **problem** line on every status reading
  rather than an internal event: the two remaining answers — move the file out, or re-enable the
  named config — are the operator's. The guard acts **once per path and never re-applies**, so
  an operator who overrides it is not undone by the next pass.
  **The signal is free and it is the head pointer.** Every recorded transition writes
  `system/history/head/{tracked-path}`, an ordinary tree mutation, so a prefix watch is exactly
  one event per transition for the price of a map increment — no polling, no scan, and it goes
  quiet by itself when recording stops. **The depth is derived LAZILY**, once per path and only
  after that path has taken 10% of the budget in this process: a cold path costs a map entry and
  never a query, and O(files) dispatched queries at every launch would be a tax every peer pays
  forever to answer a question about a handful of pathological paths. Known limit, invisible
  from the code: a path deep from an earlier run and barely written in this one is never
  measured, so *"no limits tripped"* means "none in this process's view".
  **The exclusion is surgical because the KERNEL's rule makes it so** — `EXTENSION-HISTORY` §6.2
  orders configs by literal-segment count and `configCache.find` returns nil when the most
  specific match is disabled, so a disabled exact-path config outranks the folder's `…/*` and
  stops one file while its neighbours keep recording. That is a reading of a sibling repo, so
  per D19 it is a hypothesis until run: `shellboot/history_budget_e2e_test.go` runs it, **with a
  control arm** that does the same workload unguarded and asserts the chain keeps growing —
  without which the test passes against a build where recording never worked.
  **What it does NOT bound is the aggregate** (N files × budget), which is proportional to the
  data rather than to time. Off with a negative `Config.HistoryPathBudget`, which is the only
  way to re-measure the growth.
- **`ReconcileOnStart` MEANT TWO QUESTIONS AND ANSWERED ONE — `Config.LongRunning` is the other.**
  The flag means *"I have durable declarations to re-establish"*; the catch-up supervisor needs
  *"am I going to be around to take another pass"*. They coincide for the default configurations
  and diverge for in-memory ones, so `--ephemeral` was the one configuration where a burst lost
  files **permanently** — no next launch to recover in — and the one without the loop. The two
  are **or'd, not merged**: making the loop unconditional would put a supervisor behind the
  several hundred peers the suites build through `Bootstrap` and change the load profile of a
  tree that already has load-dependent failures. **The recording guard hangs off neither**, and
  the distinction is worth keeping: a catch-up pass is work a peer schedules, and unbounded
  recording is a consequence of a mount existing that accrues at whatever rate something else is
  writing.
- **Delivery saturation, the catch-up supervisor and the recording guard now reach a PIXEL** —
  the *Sharing Status* panel's third section, plus **Catch up now**. Until 2026-09-07 all three
  were reachable from `entity-shell` and from nothing in the GUI, on the failure an operator is
  most likely to meet and least able to diagnose; `ReconcileOutcome.Delivery` in particular was
  computed on every reading and dropped by an undeclared bridge field (AP49) one step short of
  the screen. **`StatusCatchUp` is a separate export from `StatusReconcile` on purpose**: a
  catch-up does not dial, mount, delete or write policy, so it is safe from a button where a
  reconcile is not — and it is still captioned as a **read**, because only a pass turns
  "declared" into "verified". The discipline every line in that section follows is that
  **measured-zero and not-measured must not render the same**: "nothing dropped" and "nothing
  counted drops" are the same words and opposite facts, and the second is the state in which the
  failure is silently in progress.
- **A SUBSCRIPTION IS A FUTURE TENSE — `sync` now BACKFILLS, and before it did the share
  transferred every file except the ones in the folder** (AP65). `Sync` subscribed on
  `created`/`updated` only, so a folder that already had files in it delivered **nothing**: no
  file in it ever changed again. The operator gesture the product is named after produced an empty
  folder, no error on either side, and a healthy-looking `syncs` row. **It survived because it was
  documented** — `USAGE-SHARE-A-FOLDER.md` listed it under known limitations, the verb printed the
  same sentence, and `sync_e2e_test.go` writes its file *after* the sync **on purpose**, so the
  suite encoded the defect as a premise. `shellcmd/sync_backfill.go` closes it by synthesizing the
  notification the engine would have delivered and dispatching it at the same
  `workbench/blob-resolve:receive` handler via `Executor.ExecuteWithIncluded` — **do not add a
  second materialization path**; mount lookup, the F9 already-current short-circuit, the blob
  closure pull and `local/files:write` are shared by construction. Subscribe **then** backfill, so
  a write during catch-up is carried by the subscription. Gate:
  `shellboot/sync_backfill_e2e_test.go` **plus its control arm**, which runs the same scenario
  with `SkipBackfill` and asserts the folder stays empty — without that arm the positive test
  could be satisfied by anything else replaying history.
  **A first transfer needs NO dial from the publisher.** The backfill runs on authority the
  receiver holds (`share` grants it the listing and the closure), so `accept`'s old line — *"until
  they dial you this folder stays empty"* — was telling operators their files had not arrived
  while the files were on disk. The publisher's dial is for **future change notifications** only.
- **`resync` and `forget` exist for TESTABILITY, and that is a product requirement not a
  convenience.** `resync <peer> <root>` re-runs the catch-up without touching the subscription;
  run it twice and the second pass reports everything **already current**, which is the only
  positive confirmation this flow offers — otherwise "no errors" and "nothing happened" render
  identically. `forget <peer>` / `forget --all` drops syncs, offers, authorization and the
  connection. It exists because everything the flow establishes is deliberately durable, and the
  sum of that is a flow that **cannot be re-tested**: a second run is indistinguishable from a
  stale grant, and that failure presents as a *success nobody can trust*. It **deletes no files
  and unmounts nothing** — received bytes are the operator's — and it does not touch identity.
  Run it on **both** machines; a peer cannot reach into another peer's tree. GUI: **Pull now** and
  **Forget peer** per received folder, **Forget all peers** in *This peer*.
- **`accept` TAKES A DIRECTORY, and a received folder therefore has TWO root names.**
  `accept <peer> <root> [<directory>] [-anyway]` creates the directory, mounts it, authorizes,
  subscribes and backfills in one action (`prepareReceivingMount` in `shellcmd/share_op.go`); the
  GUI asks on the offer row, pre-filled with a fresh `~/entity-shared/{root}`. It **refuses a
  non-empty directory** — their writes overwrite yours and their deletes remove yours — as a typed
  `NonEmptyDirectory` so a panel can offer the override instead of printing prose. **The trap is
  the two names:** the subscription and the sync binding are keyed on the SENDER's root, the mount
  is named after the directory the operator picked, and before this they had to be identical with
  nothing saying so — pick a sensible local name and you got a relationship that established
  cleanly and delivered nothing. `FolderData.LocalRoot` records ours; **read it through
  `ReceivingRoot()`, never `Root` directly**, because `Root` is right in the symmetric case and
  silently wrong in exactly the case the field exists for, which survives every test whose two
  peers happen to agree on a name.
- **`mount` bridges a local directory; `sync` attaches to a REMOTE peer's mount** (M2,
  2026-09-02). `shellcmd/sync_op.go` holds `ShellWorkspace.Sync`/`Unsync`/`Syncs`; the verbs are
  `sync <peer> <root> [-as <local-root>]`, `unsync`, `syncs`. The receiving chain is
  *subscribe to their `local/files/{root}/*` with `include_payload` → `workbench/blob-resolve`
  → pull the blob closure cross-peer → dispatch `local/files:write` locally*, and the durable
  half is `app/workbench/syncs/{peerID}.{root}` (`workbench/sync_binding.go`), restored by
  `shellboot`. **`sync` REFUSES without a local mount to receive into** — a sync writes into a
  mount and does not create one, because a relationship that establishes cleanly and then 404s on
  every delivery is the failure this repo shipped twice before it became a check.
  **The finding that made M2 small: `BlobResolveHandler` had twelve test files and no
  registration outside them.** `shellboot` wired ingest and chain-errors and not this, and
  `subscription` has no create verb, so the entire cross-peer pipeline was built, tested, and
  reachable from nothing a user could run. That is **D23 at the HANDLER layer, where
  `make reachability` cannot see it** — the sweep asks whether a *model* has a surface, and a
  handler is not a model. When you add a handler, the question the sweep will not ask for you is
  *what registers this in a shipped binary, and what verb causes it to be used*. The gate is
  `shellboot/sync_e2e_test.go`, which builds both peers through the real `shellboot.Bootstrap`
  rather than assembling its own handler list — an earlier draft did the latter and would have
  stayed green with the registration deleted.
- **THE SYNC LEG SAYS OUT LOUD THAT IT HAS NO ROLLBACK WITNESS** (`A-33`, ruled 2026-09-12).
  `FolderStatus.RollbackWitness` is `not_supported` for every folder with an incoming leg, with
  one sentence written once (`FolderStatus.RollbackWitnessNote`) and rendered by the shell's
  `status` and by the *Sharing Status* panel's delivery section. The ruling has two MUSTs: **MUST
  NOT synthesize a floor from a quantity minted by neither the writer nor the content** — which is
  why `modified_at` is not it, the filesystem being a third party — and **MUST report the leg's
  witness as `not_supported` while MUST NOT presenting it as rollback-protected.** We met the
  second half by saying nothing, and *saying nothing* is how a reader concludes a leg is fine: the
  static leg next door DOES refuse a rollback, so one defended leg and one silent leg reads as two
  defended legs. **Carrying a witness is the subscription tier's, not ours — do not build a floor
  here.** The quantity, when it exists, is a per-`(sender, subject)` counter from the sender's own
  durable state: a genuine revert is a new write (counter advances, bytes go backwards → follow
  it), a replay is the same write twice (counter stale → refuse).
  **`BY-12` is MEASURED** (`shellboot/delivery_entry_authorization_probe_test.go`): a peer with no
  policy row gets **403 `capability_denied`** at `workbench/blob-resolve:receive`; a peer with one
  gets **404 `no_mount_for_uri`**, i.e. past capability and answered on the merits. So the missing
  floor is reachable by an **authorized** sender and by accidental out-of-order delivery, and not
  by a stranger. The second arm is the anti-vacuity one and it is not optional — without it the
  probe is satisfied by a receiver that refuses everything. It is also the only cross-peer test in
  this repo with **no `OpenAccess` anywhere**, which is the whole experiment (AP63).

## ⭐ The mount byte road: `local/files:read` then `local/files:get-request` (2026-11-22)

**A mounted file's bytes are read through the folder, and only through it** —
`DOMAIN-LOCAL-FILES` v1.6 DRAFT 4 §3.2, a security ruling. The folder grant IS the byte grant,
because the `local/files` handler is the only component holding both the bytes and the
path → grant relation.

**Two hops, and the first one is not optional:**

1. **`local/files:read`** at the file's path on the sender → the file entity, with the **blob
   entity always in `Included`** (CONTENT §4.3) and the chunks too when the file is ≤ 64 KiB.
2. **`local/files:get-request {blob_hash, hashes}`** at the same path → the chunks, in
   `system/content/content-response` shape (`{found, missing}` + `Included`), same frame budget,
   so it drains like a closure fetch.

⚠ **Hop 1 cannot be skipped.** `get-request` admits only chunks the named blob commits to, so a
caller must hold the chunk list first — and the blob is reachable by hash **nowhere**, because
§3.2 item 4 forbids binding a mounted chunk in a content namespace. `tree:get mode=entity`
answers the FILE entity, which names the blob without listing its chunks. Asking the folder is
the design.

**Grants:** `SyncSenderGrants` grants `read` **and** `get-request` on the folder's file prefix
(§3.2 item 5); the handler's own outbound scope needs a second `local/files` entry with
`Peers: ["*"]` — see `CAPABILITIES-AND-GRANTS.md`. Client: `workbench/mount_byte_road.go`.
Measured: `make test-shellboot` 25 FAIL → 4, 405 s against 1115 s (the suite had been spending
its time in 30-second delivery timeouts).

⛔ **The road was built at core-go `f1b94788` on 2026-11-07, in a commit citing our own
`ROUTING-2026-11-06-c`, and nothing here called it for two weeks.** Two reasons, both worth
knowing: landed `DOMAIN-LOCAL-FILES` v1.5 still says *"the remote peer does not need grants on
the `local/files` handler for sync"* (§3.2 item 5 withdraws it at the fold, so the spec a reader
reads points the wrong way), and this tree had recorded *unimplemented at the sibling* as a
property of the design rather than as a dated observation (AP132).

⚠ **`content:get` excluding mounted bytes is the intended state, not a gap**, and a per-mount
content namespace is **rejected by name** (one fact, two authorities). The fix tried and reverted
on 2026-11-20 — ingesting a mount's bytes into `system/content` — was right to revert, and §3.2
item 4 is why.

⚠ **Every fixture in this tree is under 64 KiB, so hop 2 is invisible to the suite unless you
make it visible.** `shellboot/mount_byte_road_largefile_test.go` is the 3 MiB arm plus the
one-operation-short negative half; `policy_probe_test.go` passed for weeks with no `get-request`
in its hand-copied grant set. See D30.

## The two-container harness already holds the fixture two open items said they needed — 2026-12-18

> ⛔ **SUPERSEDED IN ITS CONCLUSION, 2026-12-20 — read the section below this one before acting on
> this one.** The harness and the "fixture first" point stand. The *diagnosis* does not: the first
> change after a restart is **not** lost and `resync` is **not** what recovers it. It arrives in
> **53 s**, by itself, and the 30-second assertion window below could not see it. The sentence
> *"the first change after the restart never arrived inside 30 s; `resync` then recovered it"* is
> this document's own earlier error repeated — see
> *THE FIRST CHANGE AFTER A RESTART … IT IS A DELAY, NOT A LOSS, AND WE CALLED IT A LOSS FOR FIVE
> DAYS* above, which was already on the page when the section below was written.

`make twopeer-sync` was run twice at `dev` `e160cfc` against core-go `3a77f0b0`. **34 of 35, then
34 of 36** — and both runs failed in the same place: the **restart-resume phases** (9a *receiver
restarts, sender stays up*; 9b *sender restarts, receiver stays up*). The check count differs
between runs because the harness takes a different path when a phase fails, so **quote the phase,
not the ratio.**

What run 1 recorded, from peer-a's own status output:

```
! 1 file transfer(s) failed and were recorded — most recent: remote dispatch:
  connection_broken: … recv response: connection read: read frame length: EOF
! b: could not open our own connection to this peer — nothing we write to a shared
  folder will reach them —
    could not dial peer-b:9000 (… connect: connection refused);
    tcp://10.89.4.4:9000 (… connect: no route to host)
```

**Two addresses, two different failures**: the container DNS name refused (b was not listening
*yet*), and a **stale** recorded address with no route. The first change after the restart never
arrived inside 30 s; **`resync` then recovered it** (phase 11 green), which is exactly the shape of
a pass that does not re-establish on its own.

> ⭐ **The point is not the defect, it is that the fixture exists and is red.** `docs/STATUS.md`
> open items 1 (*the folder follower's timer run dials*) and 10 (*one path in the catch-up pass is
> reasoned and not measured*) both say **fixture first** and have been held unbuilt on that
> ground. **This harness is that fixture** — two network namespaces, persistent stores, a real
> restart, and a falsifiable *"the change after the restart arrived"* assertion — and it has a
> `PHASE=` selector, so the loop is minutes rather than a build-out.
>
> ⇒ **Do not start those items by writing a new rig.** Start with `PHASE=restart bash
> scripts/twopeer-sync.sh`, make the red deterministic, and only then decide whether the fix is in
> the follower's timer arm, the dial ladder's cost bound (`dialFailedThisProcess`), or the
> catch-up pass. **A stale address that answers "no route" and a live name that answers "refused"
> want different handling, and one `break` cannot tell them apart** — which is the same
> *we-did-this* vs *this-is-true* confusion recorded one section above.

⚠ **What a green here would and would not claim is in the script's own header, and it is honest:**
two namespaces and a real TCP hop, **not** two machines, the public internet, NAT, or mDNS. Do not
restate it looser.

## The restart red was the INSTRUMENT, twice over, and the real defect is one permutation — 2026-12-20

Measured at `dev` `b6bbd4e` against core-go `d3bd95fa` (EXTENSION-REVISION 4.0). `PHASE=restart`
run twice after the fixes below: **28 checks, 0 failed, 1 late**, and the late one reported
**53 s on both runs** — the same number twice, so this is deterministic, not a flake.

**The product's actual defect, stated as narrowly as the measurement supports:**

| permutation | first change after the restart |
|---|---|
| **9a — the RECEIVER restarts**, sender stays up | **arrives in 53 s**, carried by the catch-up supervisor. Not live |
| 9b — the SENDER restarts, receiver stays up | arrives **live** |
| 9 / 10 — **both** restart | arrives **live, 0 s** |

⭐ **That asymmetry answers the question `FIRST-CHANGE-AFTER-RESTART-IS-LOST-2026-09-03.md` §4
left open — *is it the send side or the receive side* — for the first time, and the answer is
neither of the two things anyone wrote down.** It is the receive side, it is **one** permutation
of three, and it is a **delay bounded by the catch-up floor**, not a loss. A peer that restarts
while its counterpart stays up does not re-arm live delivery *into* itself; the sender's watcher
survives its own restart fine, and so does the case where both go down together.

### Instrument defect 1 — a 30-second window on a 60-second mechanism

`wait_for_file` waited **30 s** (60 × 0.5 s). The catch-up supervisor's floor is
`DefaultCatchUpInterval` = **60 s** (`shellcmd/catchup.go:95`), and `settledCeiling` for a folder
this small is that same 60 s base. **So the assertion expired before the mechanism's first
opportunity, every run, whatever the product did.** A catch-up-delivered change could not have
passed it.

> **This is the second time this exact mistake produced a confident write-up of the wrong
> defect**, and the first time is recorded *on this page*, above: a 90-second window, a loss that
> was a latency, six documents repeating it, five days. The 2026-12-18 harness then asserted on
> **30 s** — tighter than the window already known to be too short — and two sessions read its red
> as *"only `resync` recovers it"*. ⇒ **Before trusting any timing assertion here, divide its
> window by the period of the slowest mechanism that can satisfy it.** If the quotient is under 1,
> the assertion measures the harness.

The fix is three outcomes, not two: `wait_for_file_timed` reports **live / late / never** against
`LIVE_WINDOW_S=30` and a `CATCHUP_BUDGET_S=180` *derived from the band* (60 s ceiling × 3) rather
than picked, and it always prints the arrival time, because *1 s*, *53 s* and *never* are three
different findings. **`late` is its own bucket and still fails the run** — it is not a tolerance,
it is a distinction. Same rule browser-rust asked us for at the dial (`WB-18b-3`: keep the
connection's failure apart from the command's); it applies to our own instruments first.

### Instrument defect 2 — `grep -c … || echo 0` yields `"0\n0"`, in FIVE harnesses

`grep -c` **prints `0` and also exits 1** when it matches nothing, so the `|| echo 0` fallback
appends a *second* line. `[ "0\n0" -gt 0 ]` is not a false comparison, it is an `integer expected`
**syntax error**: the `&&` never fires, the poll loop runs out, and `say` reports
*"command timed out"* for a command the peer ran correctly.

**Where it bit is the whole point.** `start_peer` **truncates** `/data/out.log`, so a
freshly-restarted peer legitimately has zero prompts — making the first `say` after *every
restart* the one that took this path. The harness manufactured a failure in the exact phase we
were using it to hunt a product bug. It cost one of the two reds in the 2026-12-20 run
(`[peer-a] command timed out: mounts`), which vanished when this was fixed.

Copied into **five**: `twopeer-sync.sh`, `conflict-semantics.sh`, `folder-sync-ws.sh`,
`threepeer-sync.sh`, `soak.sh`. All fixed with `| tail -1`.
**Enforcement point: `make textual`** now fails on `grep -c … || echo 0` in any tracked `*.sh`,
comment lines excluded so the scripts may still explain it. Falsifier arm was run — the gate
catches a planted instance. *Prose in a script is not an enforcement point.*

### And a documented selector that did not exist

The header advertised `PHASE=restart` from the day the harness was written; **only `prerestart`
was ever implemented**, so anyone typing the documented invocation got a silent full run. The
2026-12-18 section above recommends that exact command. It exists now, an unknown `PHASE` is a
hard error rather than a silent full run, and it is validated **before** the containers start so a
typo costs a second instead of two minutes.

> **The reusable shape across all three: every one of them made the product look worse than it is,
> and none of them could fail loudly.** A short window, a helper that errors into a timeout, and a
> selector that silently ignores you are the same failure — *an instrument that answers a question
> other than the one you asked, in the grammar of an answer.*

---

## 2026-12-21 — the merge verdict that reversed twice, and the check that would have stopped it

**Before concluding "the spec says X, so the kernel (or our test) is wrong" on the revision
surface: verify that the section the code cites EXISTS in the folded text.** If it does not, the
honest verdict is *undecidable*, and the gap is the finding.

This cost a published false statement. `docs/STATUS.md` carried *"the kernel is right; rebuild them
against three-way; do not file a defect"* for about four hours, and a packet told `entity-core-go`
their kernel *"does exactly what the spec mandates."* Both were withdrawn the same day
(`ROUTING-2026-12-21-d`).

**Why both readings looked right.** The five red `workbench` merge fixtures assert that a
`keep-both` collision binds the other side beside the path.

- *Reading 1 (wrong):* `EXTENSION-REVISION` 4.2 §3.6 makes the sync-merge default `three-way` with
  `preserve-on-conflict`, and §2.3 rejects `keep-both` at config-write time. ⇒ the fixtures test a
  replaced design.
- *Why it is wrong:* **this product never relies on the default.** `workbench/files_pull.go:288`
  passes `strategy` and `deletion_resolution` as **per-call** values on every pull — which 4.2 §5
  explicitly permits — and `filesplane.DefaultMergeRule()` is **`keep-both`**. The fixture
  `Fatalf`s unless the applied rule *is* `keep-both`; it passes that guard. So `keep-both` was
  asked for, and 4.2 §2.2 (*"every other edit in the frontier is bound beside `p`"*) owes a copy
  that `keep_both_paths=[]` says was not bound.
- *Why reading 2 cannot be closed either:* `ext/revision/perfile_*.go` cites **DRAFT 1–DRAFT 11**
  and **§16.1, §18.1–§18.3, §19.1/§19.4/§19.5**; core-go's packets cite *"per-file Am. 14 §23.2,
  §23.5"*. **4.2 has twelve top-level sections and contains none of §16, §18, §19, §23**, and
  arch's `proposals/` is empty.

**The lead, if it comes back as the kernel's:** core-go's own keep-both coverage
(`perfile_d4_rows_test.go`) drives the strategy through a **`.merge-rule` record**, not a per-call
strategy — so *"record works, call does not"* would leave their suite green with our road
uncovered.

> **This SHOULD become a check and is not one yet:** extract every `§N.M` and `DRAFT N` citation
> from a sibling's source, resolve each against the folded spec's heading list, and report the
> ones that resolve to nothing. It would have answered in seconds what cost a reversal and two
> retraction packets. Until it exists, do it by hand — `grep -oE "^#+ " the spec` for the section
> list is the whole of it.

**Two things that are NOT in doubt and must not be re-litigated:**

- **No edit is lost.** The conflict record at `.conflicts/{p}` carries a `FrontierWrite` per side
  with each one's `entity` hash. What is missing is a *kept copy at a sibling path*, and
  separately our folder view's ability to *display* the record — the second is ours regardless.
- **Our per-call rule road is correct and spans the cohort.** Per-call values arrived in REVISION
  3.17 H-7 and rust's *default* 3.21 build parses `three-way-fallthrough`, so the road works
  against a 3.21 peer and a 4.x peer alike. `TestNothingHereWritesAMergeRule` guards us off the
  forbidden `merge-config` road. **Do not "simplify" the pull by writing a rule record.**

- ⛔ **THE PER-CALL ROAD CANNOT PRODUCE A KEPT COPY, and this is the most expensive thing this
  seat has misread** (settled 2026-12-22, after one verdict flipped twice in a day and a wrong
  finding sat published for four hours). `EXTENSION-REVISION` 4.2 §5.1 decides an open frontier in
  **three** places, each reading only what its party may decide from:
  1. **the sync merge** — *"the rule record in the state (§2.3a), else the default"*, and **never
     the call**. The default is `three-way` + `preserve-on-conflict`, whose row leaves a `content`
     collision as *"an open conflict"*, with nothing beside it.
  2. **a merge a person asks for** (per-call values) — *"Any other per-call value outranks the rule
     record's at the paths left open, and decides only where the rule with that value in it decides
     **without a record**. Elsewhere the conflict stays open."*
  3. **a peer's own resolution** — only where the sync merge left a path open.
  ⇒ `keep-both` at a collision on a field `keep_both_fields` names is *"the display, with the
  copies beside"* — **an open conflict WITH a record** — so a per-call `keep-both` decides nothing
  there and the sync merge's answer stands. §2.2's kept copies are bound by **a sync merge reading
  a `keep-both` `.merge-rule` record in the versioned tree**.
  ⭐ **We bind no `.merge-rule`, ever** (`TestNothingHereWritesAMergeRule`, and `PullFilesFolder`
  carries the folder's rule as per-call values on every pull). **So no folder in this product can
  receive a kept copy, whatever rule a person sets on it** — and FILES §6's `FILES-KEEP-BOTH`
  (*"each has the file and its kept copy … no conflict entity on either"*) is **unsatisfiable on
  this road**: three of its four claims are measurably false here. Asked of arch as `A-22a-1`
  (`ROUTING-2026-12-22-a`): does FILES mean a host honouring `merge` to **materialize** it as a
  `.merge-rule`? Until that is answered, do not "fix" it by writing one — it is a wire-visible
  change to what our folders publish.
  ⚠ **What §6 was really claiming still holds, and this is the distinction to keep:** neither
  side's change is discarded. The record at `.conflicts/{p}` names **every** write in the frontier
  by hash, on every peer holding the version. **The unshown side is *reachable*, not *bound*.**
  Our original report searched the bindings, found one side absent, and called it data loss — so
  **"gone" must mean unreachable, never unbound**, and any fixture asserting no-loss has to check
  both places. `revision.FrontierConflictFromEntity` + `.Names(ent)` are the exported road to it;
  a frontier member carries an **entity** hash, so resolve it through the file record before
  comparing against anything a `folderBindings`-style helper reports (a **content** hash).
- **§2.2's display is decided by CONTENT, and head order decides nothing** — measured, 8 fixtures,
  2026-12-22. The entity shown at `p` is *"the smallest content hash, in the floor format,
  compared as unsigned bytes. It reads entities, never a version hash, so every peer shows one
  entity."* Amendment 1 `A-D6-5`'s *"one coin flip"* on two version heads named
  `normalizeMergeSides` in `ext/revision/merge.go`; **that function went with the whole 3.21 merge
  path at core-go `bbb34b6d` when 4.0 landed**, and 4.x is go's only build. There is no winner to
  flip: one side is shown, the other stays in the frontier.
  ⚠ **"content hash" has two readings in this corpus and the wrong one is the plausible one.** An
  entity has a `content_hash`; a file record has a field literally named `content` naming its
  blob. §2.2 means the **entity's**. Reading it as the field made our assertion disagree with the
  kernel on **6 of 8** fixtures and we nearly routed that as a kernel defect — assert it over the
  record's own `frontier`, where the members carry entity hashes, and the ambiguity cannot arise.
  ⭐ Keep measuring head order **beside** the assertion and reporting it: it agreed 4 of 8, which
  is the falsification of `A-D6-5`'s mechanism. A later run that happens to agree 8/8 must not be
  readable as the old rule returning.
- **⛔ A `FILES-RULE-OUTRANKS-CONFIG` control arm cannot be built on this road, and the fixture
  that claimed to be one was not.** The arm *"without the per-call rule the config bites"* needs
  the peer's `*.md` → `manual` config to decide a merge. §5.1 cascades to a peer's own resolution
  **only where the sync merge left the path open**, and that fixture's collision changes
  *different fields*, so the field merge resolves it in the sync merge and neither a per-call
  value nor a config reaches it. Rebuilding it as a `content` collision does not help: every
  built-in a config can name leaves such a conflict open (`three-way`/`manual` by definition,
  `source-wins`/`target-wins` because *"a going-in has no caller-chosen side"*, `lww` for want of
  a basis, `keep-both` as the display-plus-copies). **The only config that visibly closes a
  content collision is `handler`.** The arm now asserts what is true and says in its own log that
  it does not prove the sibling claim — which is *unfalsified*, not confirmed. **This is the shape
  to watch for generally: a control arm that cannot fail is indistinguishable from coverage.**
