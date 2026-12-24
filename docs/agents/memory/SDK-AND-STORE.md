# SDK & store

Addressing, path qualification, what routes remotely versus locally, derived indexes that need rebuilding at open, and the SDK shape rules.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- ⛔⭐ **`Subscription.Close` used to declare an `error`, discard the unsubscribe's, and always
  return `nil` — so every caller got the same answer whether the granter refused or the
  subscription really ended.** This is `entitysdk`'s **public** surface, so it was a disarmed
  instrument for anybody building on the SDK, not only for us: `workbench.FolderFollow.Stop`
  propagates it and `shellcmd`'s `folder unfollow` renders it as *"the subscription could not be
  cancelled at `<alias>`"* — **a note that could never fire.** ⭐ **Three surfaces, not one:** the
  same dead channel is `sync`'s `SubscriptionCloseErr` warning (`shellcmd/sync_op.go`, rendered by
  `cmd_sync.go` and `avalonia/bridge/`) and `unmount`'s (`mount_op.go`). **All three put it in a
  reporting field and carry on, so none becomes fatal now that it can arrive** — checked caller by
  caller, and no test pinned the old behaviour. It hid a grant naming `cancel` where
  the kernel dispatches `unsubscribe` (see `CAPABILITIES-AND-GRANTS.md`), for as long as the grant
  existed, at every seat. **Fixed 2026-11-28:** the error is captured and returned **after
  unconditional local teardown**, so ⇒ **a non-nil return from `Close` means *the remote still
  thinks it is subscribed*, never *this handle is still live*.** Callers that ignore it are not
  wrong — they are choosing the local half, which is what every shutdown path wants. ⚠ **The
  general shape:** `_, _ =` on a dispatch inside a teardown function is where a refusal goes to
  die, because teardown is the one leg no convergence test exercises.
- ⛔ **`types.ContentGetRequestData` is the kernel's type for `system/content:get` (EXTENSION-CONTENT
  §6.2) and is NOT the params of a handler's `get-request` (§4.2).** The two are different
  operations: §6.2 takes `{hashes}`, §4.2 takes **`{blob_hash, hashes}`**. We used the system type
  for `app/files:get-request` and a conformant counterpart refused it `400 invalid_params`. ⚠ **The
  kernel is not at fault** — its type is right for its own operation; reaching for a nearby type
  whose fields overlap is the error. Ours is now `filesplane.GetRequestData`
  (`workbench/filesplane/getrequest.go`), tag **`app/files/get-request`**. ⭐ **The tag is
  unspecified by §4.2 and the spec's asymmetry is the evidence:** the schema block names only
  `output_type: "system/content/content-response"` and the prose says *"the response reuses"* — it
  says nothing of the kind about the input, in the one place where saying it would have been
  natural. Routed as `W-28c-1`. **Our holder stays tolerant of the tag and of an absent
  `blob_hash`** — strict on the field the spec states, liberal on the name it does not — and that
  tolerance is deliberate, documented at the function, and must not be tightened without a spec
  sentence to cite.

- **⛔⭐ A FOLDER'S VERSION HISTORY IS HELD BY NOTHING — 1 OF 21 VERSIONS, MEASURED, AND BOTH
  POSSIBLE ANSWERS ARE BAD.** `perfreview/folder_scale_test.go`
  `TestFolderScale_HistoryRetention`, 2026-11-25: a folder with 21 commits reports
  **1 held, 20 not held** under `store.Held(cs, li, h)`.
  **Why:** only the head is bound at a path (`ext/revision/commit.go:125`,
  `bind(hctx, headPath(ph), …)`), and `ext/revision` calls `store.Retain` **nowhere** — proved
  exhaustively, not assumed: `ext/capability`, `ext/compute`, `ext/continuation`, `ext/handlers`,
  `ext/identity` and `ext/subscription` all retain; revision does not.
  **Why that is load-bearing:** `core/store/held.go` defines held as *bound at a path, or retained
  as an effect a specification declares*, **names *"a version a history extension retains"* as one
  of those**, and then says content held for no declared reason *"may be collected at the
  implementation's choice, and nothing reads it."* But `log`, `diff`, `find-ancestor`, `fetch`,
  `fetch-entities` and **every merge's ancestry walk** read exactly that content.
  ⇒ **Nothing collects it, so it grows forever; and nothing holds it, so an implementation that
  did collect would be conformant and would destroy the ancestry a merge needs.** Routed as
  `W-25c-1`, asking which seat rules it rather than asking for a fix.
  ⚠ **The instrument is the reusable part:** `store.Held` answers *may this be collected* directly,
  so *"does the substrate keep this?"* is a measurement and not a reading of two source files.
  **Ask it of anything we rely on surviving** — this is the same lever that found
  `HistoryConfigData.MaxDepth` prunes nothing, and it comes back negative often enough to be worth
  running.

- **⛔ ADAPTING TO AN UNFOLDED DRAFT LEAVES A BREAK THAT COMPILES.** On 2026-11-12 at 06:07 we
  adopted ROLE DRAFT 2, which had dropped `context` and `role` from `RoleDelegateRequestData` and
  read them out of the assignment path instead. **Arch declined the draft and core-go reverted it at
  10:23 the same day** — their revert *"-A and ROLE DRAFT 2 come out; the core is 0.8.3.33"*, of
  which it says *"neither was folded"*. ⚠ Cited by content and not by their SHA: an internal
  commit resolves to nothing for a reader of published history ([ADR-0012] Am. 1). The kernel's
  struct got its fields back; **our literal without them went on compiling**, and every
  `RoleClient.Delegate` call was refused `400 invalid_delegate_request: context is required` for a
  week. ⭐ **The only red in the tree was an arm pointing at the WRONG RULE** (a test pinning
  DRAFT 2's RD-SELF, *the host mints nothing for itself*), while the actual break had no arm at
  all — `entitysdk` had no `Delegate` test. ⇒ **when you build against a draft, the arm that
  matters is the one that exercises the op, not the one that restates the draft's new rule**; and
  when a draft is withdrawn, grep your tree for *what you removed*, because the compiler cannot see
  a field you stopped sending. Gate: `TestRoleClient_Delegate`, which quotes the kernel's refusal
  string in its own failure message. The landed-vs-draft state of RD-SELF is pinned separately by
  `TestRoleClient_AssignToTheHostItself`, which says what it means if it ever flips back.
- **⭐ `Store.Put`'s `(hash, error)` CANNOT CARRY THE WHOLE ANSWER, AND READING THE OTHER HALF IS
  WHAT CLOSED `A-G2`.** core-go split `Set`'s error channel at our request: the error is the commit
  side only, and a post-commit delivery loss (`ErrEventBufferFull`, `ErrShuttingDown`) rides
  `CascadeResult.EventDeliveryErr`. We adopted the split, deleted the sentinel-forgiving predicate
  it replaced — and **read the new channel nowhere**, so for one commit a lost tree event was *more*
  invisible here than before the fix. `PutWithOutcome` / `RemoveWithOutcome` now return a
  `WriteOutcome` (lost event · halted consumers · skipped), `Put` keeps its two-value answer so no
  caller changes, and a lost event logs at **info** level — a write nobody was told about is what an
  operator is reading the log to find. Mechanism: a type assertion to `store.ContextualWriter`;
  plain `Set` IS `SetWithContext(path, h, nil)` with the result dropped, so this is the same write.
  ⚠ **One case has a nil error and no binding** — the cascade-depth refusal returns
  `BindingCommitted: false` with `err == nil` — and it is returned as an error here. Unreachable
  from L0 today (the depth check needs a non-nil mutation context); a guard, not a fix. Arms:
  `entitysdk/store_outcome_test.go`.

- **⛔ AP58's FIFTH SHAPE: A VALUE YOU SENT *THROUGH A HANDLER* COMES BACK PEER-QUALIFIED, AND THE
  RULE WE HAD DOES NOT COVER IT.** `tree_path.go`'s rule says *any path that came OUT of the store*
  — a `LocationEntry.Path`, a `ChangeEvent.Path` — goes through `TreeRelative` first. **A field
  inside an entity is neither.** `system/revision:config` with `action: "set"` canonicalizes its
  `prefix` into the peer's namespace, so writing `files/{id}/` and reading the config back gives
  `/{peer}/files/{id}/`. Our first `FilesFolderVersionsEnabled` compared those directly and
  **reported versions OFF for a folder that had just had them switched ON** — a confident false,
  no error, and a surface would have told a person their deletes were not propagating while they
  were. **Rule: normalize anything that round-tripped through a handler, not only what a listing
  handed back.** The kernel does document it, in a validator
  (`entity-core-go/cmd/internal/validate/revision_kept_version.go:311`) rather than on the op —
  asked for as `C-2` in the core-go packet of 2026-11-11.


- **A tolerant fallback that turns malformed input into a well-formed entity is a bug, not
  leniency** (AP33). `put`'s `// Not valid JSON — treat as literal string` wrote an entity
  that decodes nowhere, and the failure surfaced an hour later in a consumer as *the
  consumer's* bug. Be liberal about input that was never trying to be structured; refuse
  input that plainly was. Note also that the shell's `SplitArgs` strips quotes as **shell**
  quoting — JSON payloads must be single-quoted (`put P T '{"a":1}'`), which the usage doc's
  examples show and which is easy to miss.
- **A `.list` artifact is a `system/tree/listing` ENTITY, not text** (`ENTITY-SYSTEM-REFERENCE`
  §168). `entity-browser-rust` emits newline text; `fetch.parseListing` reads both and
  guards on printability, because feeding a CBOR body to a newline splitter yields fragments
  that then "disagree" with the signed key set — a false alarm about the other side's honesty.
- **Read the source before asserting** path shape / addressing / namespace claims (see
  AGENTS-STANDARD). The whole tree is peer-id-namespaced, so **"peer-id keyed" is almost
  never a valid distinguishing claim** — if you reach for it to explain why something
  matters, you're probably about to mislead. Cite `file:line` in test comments and doc
  explanations.
- The project measures everything against the **27 disciplines (D1–D27)**, ten review
  questions, and anti-pattern catalog (AP1–AP117) in `docs/architecture/DISCIPLINE-CHARTER.md`.
- **A COPY OF A LIVE SQLITE STORE IS NOT THE STORE, AND THE MISSING WRITES READ AS ZERO ROWS**
  (AP76). File-backed `SqliteStore` opens **WAL** (`core/store/sqlite.go`, `buildSqliteDSN`
  defaults `JournalMode` to `"WAL"`), so everything since the last checkpoint is in the `-wal`
  sidecar. `podman cp /data/store.db` then `sqlite3` on the copy therefore answers a question
  about a store that does not exist — **measured at the same instant on the same store: 0 rows
  naming the file from the main file alone, 2 with `-wal` alongside.** That is how *"the
  receiving peer binds no file entity"* was reported as the blocker ahead of M3, with four
  further conclusions built on it, when the receiver binds correctly in every configuration.
  Copy the sidecars, read the file in place, or ask the running peer. Two generalisations,
  both worth more than the recipe: **silence from a new instrument is a claim about the
  instrument first** — before an absence becomes a finding, point the same instrument at a
  case you know is populated (the publisher's own binding was right there and would have
  failed identically) — and **when you have just finished proving that every surface lies, the
  replacement you reach for needs its own control arm**, because the reasoning that retired
  the surfaces is exactly what makes the new instrument feel beyond question.
- **A model with no shipped surface is not shipped** (D23). Landing a renderer-neutral model
  is half a feature; the other half is a verb, panel, or menu entry a user can reach, in the
  same session. Three times now — the name arc, the handler browser, `PeerLiveness` — every
  layer was green and no edge connected them, and two of the three were found by audit
  because no test crosses "can a user reach this". **`make reachability`** is the sweep.
  **And a READ-ONLY surface over a READ-WRITE model is the same violation, one the sweep cannot
  see** (AP57): it asks whether a model has *a* surface, and one `Render` export satisfies it
  completely. The Local Files panel shipped able to list mounts and unable to make one, with
  everything green. **The tell is a panel with no verb in it** — a bridge area whose exports are
  all `Open`/`Render`/`RegisterWake`/`Close` while the model behind it has operations. When you
  find one, extract the operation so the verb and the panel share it (`shellcmd/mount_op.go` is
  the worked example) rather than reimplementing it in the renderer.
- **`Store.List` RETURNS PEER-QUALIFIED PATHS — never `TrimPrefix` one with a relative prefix**
  (AP58). The prefix you pass in is canonicalized by `NamespacedIndex`; the entries come back
  carrying the `/{peer-id}/` they are stored under. `strings.TrimPrefix(e.Path, "system/config/...")`
  therefore trims **nothing**, and the `== ""` / `Contains(root, "/")` / map-key test after it gets
  a confidently wrong answer. This shipped: the Local Files panel filtered out every row and
  rendered *"no filesystem mounts on this peer"* for a peer that had one, and `mounts` printed the
  qualified path as the root NAME. Use **`workbench.TreeRelative` / `RelativeUnder`**, which are
  idempotent and safe on a path you built yourself, so applying them is never wrong.
  **The reason no test caught it is the part to carry:** `NewStore(memory, memory)` has no
  `NamespacedIndex`, so the cheap scaffolding returns bare relative paths and the arithmetic works
  — every model test in `workbench/` used it, and namespacing only appears on a `CreatePeer`
  store, which is what every real peer has. **A fixture that omits a wrapper the production object
  always has cannot fail on anything the wrapper changes.** Peer-backed assertions live in
  `workbench/tree_path_test.go`; put new ones there rather than beside the model, because the store
  being real is the whole point.
- **NEVER CALL INTO THE STORE WHILE HOLDING A MODEL'S LOCK** (AP60). `Store.OnPrefixChange`'s
  cancel waits for its delivery goroutine to exit, and that goroutine is inside your event handler
  taking your mutex — so a `Close` holding the lock across the cancel deadlocks, silently. No
  panic, no race report: `make test-each` **sat on the workbench suite for sixteen minutes**. The
  attach side is the same hazard and is louder only by luck, because `OnPrefixChange` delivers its
  seed *synchronously on the caller's goroutine* when the store has no watch hub. Grab the cancel
  funcs under the lock, release, then call them. And when you gate a race, **loop it and run a
  control arm** — the first version of that gate passed against the deadlocking code, because one
  close under churn does not reliably catch the deliverer mid-contention.
- **A DERIVED RUNTIME INDEX over a persistent store must be rebuilt at open, and nothing in the
  read path will tell you it wasn't** (D26, AP62). `subscription.Engine.Load` rebuilds the
  engine's `pathIndex` from `system/subscription/{id}` entities; its doc comment says it "must be
  called after SetLocationIndex and before StartDelivery", core-go's own daemon calls it, and
  `entitysdk.assembleAppPeer` made both neighbouring calls and not that one. So **every
  subscription a peer ever made was in its tree and dead after a restart** — and since every
  mount here is driven by a subscription, a restarted peer resumed its watcher, listed the mount
  as healthy, and never produced another document. That is the same end state
  `workbench/mount_binding.go` fixes, by a second route that fix could not close, and the
  mount-binding work was in this code and missed it. **This is AP39 one extension over** — same
  shape as the query index, worse in kind, because a subscription is not a read path: it is what
  makes a write *cause* something. Two rules. **Grep the dependency for a `Load`/`Rebuild`/
  `Restore` you are not calling** before scoping a build — both instances were adopt, not build.
  **And gate it across a process boundary, asserting on the DERIVED structure**: the tree keeps
  its copy either way, so a test that re-reads the entity passes against the broken build
  (`entitysdk/subscription_restart_test.go`).
- **"identity" vs "keypair" — keep these distinct** (the word is overloaded across the
  codebase; full discussion `DEPLOYMENT-DIRECTION.md §3`):
  - **keypair** — the bare Ed25519 keypair (what `crypto.LoadIdentity/SaveIdentity`
    load/save — upstream misnomer; don't propagate it).
  - **identity bundle** — the on-disk directory shape
    (`entitysdk/identity_bundle.go::IdentityBundle`).
  - **identity entity** — the V7 hash-addressed public-key entity (`peer.Identity()`).
  - **identity extension** — the attestation + quorum + identity stack (`ext/identity/`).
- **`shell.WD` is stored canonical `/{peerID}/...`, never `/@alias/...`.** The alias form is
  display-only (`shellpanel.Prompt()` applies `AliasFor` at render). Store-side surfaces
  (`Store.List`, `NamespacedIndex.canonicalize`) **panic** on a leading `@alias`. When
  seeding WD in a renderer/test, use `shellcmd.Path("/" + peerID + "/")`.
- **Path syntax migration owed:** `alias:path` ships today, but `@alias` is the pinned
  peer-id substitution sigil (`:` is reserved for `<handler-path>:<op>`), so prefer `@alias`
  in new user-facing docs/examples to avoid re-churn when the migration lands.
- **SDK shape:** `entitysdk.AppPeer` **is** a peer (always has a tree + full handler set +
  dispatcher + pool); `entitysdk.Client` is **not** (bare TCP wrapper, deferred). The
  keypair you operate under picks the surface; never open a fresh client connection to a
  peer your AppPeer already pooled under the same identity. Don't add `PeerSurface` /
  `*From` variants — URIs (`entity://{peer-id}/...`) encode the target.
- **Build the typed SDK clients against `core/types`** via `entitysdk/extdispatch.go`'s
  `extDispatch` — do **not** consume core-go's `ext/{identity,role}/sdk` proto-SDK (Go-only,
  no SDK error mapping; would puncture `*entitysdk.Error` predicates). **Layer-2 algorithm
  contract:** any operation whose bytes land in the tree (chunking params, slug/path
  canonicalization, CBOR canonical encoding, subscription pattern matching, …) must be
  byte-identical across impls — extract named constants + reference vectors. Layer-1
  ergonomics may vary freely.
- **`AppPeer.Get`/`List`/`Has` ROUTE BY PEER-ID, so a peer-qualified path on THOSE
  helpers is a remote read** (AP11). `List("/{them}/…")` dispatches to *that peer* and
  returns *their* tree, not our cached mirror of it. To assert on a mirror — or on anything
  we hold in another peer's namespace — read `AppPeer.Store()` (L0) instead. A test that
  gets this wrong is green whether or not the mirror was ever written.
  ⛔ **AND THE ENTRY'S OWN WORST INSTANCE WAS IN THIS TREE THE WHOLE TIME, FOUND 2026-09-17.**
  `entitysdk/tree_follow_deep_test.go` asks whether a follower materializes a 50-leaf subtree and
  read the mirror with `bob.List("/{aliceID}/deep/sub-N/")` — so it dispatched to **alice**, counted
  **alice's** tree, and reported `bob materialized 50/50` within **0.2 s of alice's own commit**, on
  every run since the day it was written. It also logged *"G3 RESOLVED"*, so a vacuous measurement
  became a recorded conclusion another session could cite.
  **Measured, and it is what makes this more than a style note: it passes identically with the
  cross-peer credential scoped to an operation that does not exist.** Pointed at bob's own index it
  reports **0/50** and a `403`, which is the blocker three other tests were already showing — so the
  vacuous test was hiding the third instance of a live defect, and the one it hid was the one whose
  subject is *"does cross-peer continuation work at all"*.
  ⭐ **The tell is cheap and is the part to carry: an assertion about B's state that NAMES A's
  namespace is a remote read unless you went out of your way to make it local.** A rule written
  down is not a rule applied — this entry has existed since August, in as many words, and the
  instance survived every reading of it. When you next open this bullet, **grep the suite you are
  in** (`\.List\("/%s/`, `\.Get\("/%s/`) rather than only nodding at the rule; that grep is what
  finds these, and it takes a minute. **It was run across the tree on 2026-09-17 and the corpus is
  otherwise clean** — two other hits, both correct: one reads a peer's *own* namespace (dispatch to
  self is a local read), and `publish/feed_live_test.go:359` is a *deliberate* remote read whose
  comment says so, because the arm's whole point is that the signature is reachable live and not in
  the committed set. **A rule with two legitimate-looking exceptions is why the grep has to be read,
  not just run.**
  ⭐ **RE-SCOPED 2026-09-17, and the old wording was a fact about these three helpers stated
  as a fact about the protocol.** It read *"a dispatched read of a peer-qualified path is a
  REMOTE read"*, full stop, and we then generalised from it — in a routed packet — to *"a
  peer-qualified path is ambiguous in both directions and the corpus has no way to say
  which."* **That is false, and arch argued it down with `ENTITY-CORE-PROTOCOL` §1.4, whose
  cross-peer worked example is exactly the operation we said no road expressed.** The
  handler URI names **who you ask**; the resource target names **what you ask about**; they
  are two separate fields of one EXECUTE. An inbound EXECUTE is never re-routed (§6.5
  canonicalizes before handler resolution), so a request arriving at B is answered out of
  B's own view definitionally, and *"B goes and asks A"* is a **locally-originated outbound
  sub-dispatch**, which §1.4 distinguishes by name. **Two operations, not one ambiguous
  path.** So: AP11 is true of our own sub-dispatch and of these three helpers, and false as
  a general rule. Use `AppPeer.GetObtainedEntity` / `PutObtainedEntity` to say the other
  thing. **Had we carried the framing we routed, this tier would have grown a road
  qualifier, a second signature locator and a second trust argument to route around an
  addressing model that was working** — which is the cost of an over-general catalogue
  entry, and the reason the scope of one is worth as much care as its claim.
- **AN ALREADY-ABSOLUTE PATH PASSES THROUGH UNCHANGED, AND RE-QUALIFYING ONE IS THE COHORT'S
  MOST-RECURRING CROSS-IMPL BUG** (`ENTITY-CORE-PROTOCOL` §1.4, which says so in as many
  words and names `/{local}//{other}/…` as the signature; there is a
  `universal_address_space` conformance category for it). It bit here twice in one
  afternoon, in **two functions and one class**: `fetch.Consumer.SignatureEntityOver`
  derived §2.2's invariant pointer under `c.src.PeerID()` — *the peer being read from* —
  and both `Source.Leaf` implementations prepended the serving peer to whatever they were
  handed. Fixed by naming the **signer** (a required parameter, never defaulting to the
  source: the default is right on a direct read and wrong on the only case where the
  distinction exists) and passing the absolute path through in both Sources.
  ⚠ **Neither failure looked like a path bug.** On dispatch, `AppPeer.Get` routed the
  foreign path to **the author**, a peer the reader of a mirror has never spoken to, so the
  answer was *"unreachable"* — the mirror reading as incomplete while holding exactly the
  right bytes. On HTTP, `types.BuildTreeLeafURL` does a `TrimLeft(treePath, "/")`, so the
  path lost its leading slash and was appended to a base already ending in the serving peer:
  a syntactically perfect URL, under two peer-ids, for an object nobody publishes. **A 404
  from that reads as a withholding origin** — an accusation against the publisher, caused by
  the reader. Gates: `fetch/absolute_leaf_path_test.go` (with the peer-relative control arm,
  because the fix must not change what every existing path means) and
  `publish/feed_gather_signer_test.go`.
- **Two directions of transport profile — keep them straight.** `AppPeer.Connect` registers a
  profile for the peer we **dialed** (the address-book direction, core-go's `RegisterRemote*`).
  `AppPeer.AdvertiseTransport` publishes one for **us**, under our own peer-id — §6.5.1a D1
  self-publication, wired into `shellboot`'s listener bind. Path segment is the peer
  **identity-hash hex**, not the Base58 id (`core/types/crypto.go` pins hex for non-root path
  positions); the Base58 form is the profile's `peer_id` field. **Never advertise a wildcard or
  port-0 address** — a durable profile nobody can dial is worse than none, and the SDK refuses it.
- **Liveness comes from the tree, not the pool.** `AppPeer.ConnectedPeers()` is a connection-pool
  snapshot; the lifecycle signal is `system/peer/status`, read via `Store.PeerLivenessOf` /
  `PeerLivenessAll` / `OnPeerLivenessChange` and rendered through `workbench.PeerLivenessModel`.
  The pool cannot express `suspect`, cannot say *why*, and diverges whenever a connection is
  evicted without a demotion. **The status entity is transition-written, not a heartbeat** —
  `LastSeen` is a snapshot taken at the transition, so ageing rows off it invents a contract the
  protocol does not offer (§5.4.1). Absence means "no transition ever recorded", never
  "disconnected". `system/network`'s §2.7 `maintained_peers` is **not** the maintained set (it
  enumerates every status entity); `session_id` is the discriminator, and
  `NetworkClient.MaintainedPeers()` is the filter.
- **Subscribe by prefix; never scan-and-filter.** Consumer refresh uses `Store.Watch`/
  `OnSelectionChange` (or `OnPrefixChange`) — listing the whole tree and filtering in-proc
  is a structural anti-pattern (O(store size) per render). Don't build a workspace-level
  polling dispatcher over the SDK; the SDK is the dispatcher.
- **App handler integration:** the app registers a handler at `workspace/app`; targeted
  refresh flows subscription engine → inbox → app handler → Go channel → UI (not
  "refresh-all on every tree event").
- **Spec discipline:** workbench-application logic (workbench-owned handlers /
  `app/workbench/`, `archives/` namespaces) extends freely; **spec-adjacent** behavior
  (anything `system/*` or a documented domain handler) needs a spec read + cross-impl
  coordination first. To check whether an op is spec'd, read the `EXTENSION-*.md` section
  outline + manifest YAML (`pull: {input_type: ...}`) — grep with impl-style patterns misses
  unquoted YAML declarations.
- **A `RULED` proposal is buildable. Build it.**
  `AGENTS-STANDARD`'s *"implement against the landed spec, not in-flight proposals"* targets
  **unruled** proposals — a shape nobody has decided yet. A proposal stamped `RULED` in its
  header **is** a decision, and implementing ahead of the editorial fold is normal practice
  here: it is one of the ways a spec gets validated before it hardens, and what the build
  surfaces goes back to the authoring repo as feedback.
  **Do not treat "the fold has not landed" as a blocker** — that reading cost us a
  self-inflicted stop on `PROPOSAL-DISCOVERY-RENDEZVOUS-BACKEND`, whose whole normative
  content (one enum value + a composition subsection) was already determined.
  What the implementer owes instead: **name the source in the commit** — "built against
  `PROPOSAL-X` at arch `<sha>`, not against landed `EXTENSION-Y`" — so the coupling is
  greppable when the fold lands and the diff is re-derivable if a token's spelling moves.
  *(Not the same as AP20: that one is about inventing a constant whose referent exists in no
  document. A ruling is a referent.)*
- **A RULE DESCRIBED AS "GATED" IS GATED OVER SOMEBODY'S CORPUS, AND OURS WAS NOT IT** (AP110,
  `A-44`, fixed 2026-09-16 — volunteered against ourselves). `STYLE-NAMING-CONVENTIONS` §3 makes an
  entity-type path segment **kebab** and §7 marks it *gated (high precision): snake = violation*.
  The gate reads `specs/` and `guides/`. **Entity type names are string literals in source**, so
  the rule was unenforced everywhere it is actually written, in every implementation at once — 15
  in `entity-browser-rust`'s `app/state/*`, **1 in ours**, and neither seat could see its own.
  Nobody re-asks whether the thing being scanned is the thing they are writing.
  Ours was `app/state/peer_roster_entry` (`shellboot/peer_roster.go`), wrong twice: snake, and in
  the namespace `GUIDE-ENTITY-WORKBENCH-APP` §4.1.1 makes **cross-impl portable canonical**
  (*"consumers MUST follow the canonical schema"*) — minted there to match ONE other
  implementation, which runs §4.1.1's ladder backwards (app-owned first; promote *when a type
  proves convergeable*). **The file's own comment said both things outright**, and had been read
  for months. It is `app/entity-workbench/peer-roster-entry` now, beside
  `entity-browser-rust`'s `app/entity-browser/peer-roster-entry`, which is where the ladder can
  actually run forward from.
  **No migration code and that is checked, not assumed**: `ListRosterEntries` lists a path prefix
  and decodes, so it never consults the type, and `RestoreFromRoster` → `Create` →
  `WriteRosterEntry` rewrites every entry on the first launch after the change. The app-id in the
  type is a **literal**, not `PeerManager.appID` — §4.1.1's disambiguation keeps the type-name
  namespace separate from the instance-path one, the schema is shellboot's single contract, and
  deriving it from the path would give two frontends two names for one shape.
  Gate: `shellboot/naming_convention_test.go`, in `test-each` rather than in a lint nobody runs.
  Two things it had to get right. **A source-walking gate has two ways to pass while measuring
  nothing** — wrong tree, or a detector that flags nothing — so it asserts a floor on literals
  scanned (474 at writing) *and* runs its detector over a synthetic violation. And **the one
  character that makes the naming split legible on sight is what makes the scan precise: a slash
  means the namespace axis**, so a `cbor:"peer_id"` tag cannot match and will never be "waived".
  It excludes its own source, named, because its fixture must contain a violation.
- **A persistent store does not make the query index persistent** (AP39). core-go ships only
  in-memory query indexes, fed solely by the `"query"` sync hook — i.e. by *this process's*
  writes. `entitysdk`'s `assembleAppPeer` now calls `query.IndexMaintainer.Rebuild` at startup,
  which is the kernel's own answer (*"use for recovery or startup with persisted stores"*) and
  which we simply never called. Before it, `-storage sqlite` gave you a tree that survived a
  restart and an index that did not, so **`find` / `grep` / `compute aggregate` were blind to
  everything written before the process started** while `ls` listed it happily. If you add
  another derived index, the question to answer at the same change is *what rebuilds it on
  open* — and the gate has to cross a process boundary
  (`entitysdk/query_index_restart_test.go`), because in-process it is green either way.
  **This is a correctness fix, not the shape fix** — the rebuild is O(store), measured at
  ~8.7 µs/entity (`query_index_rebuild_bench_test.go`), so it is a startup tax that grows with
  the store forever. The shape fix is backlog row **PR-1**: a SQLite-backed query index in the
  store's own database, which `SqliteStore.DB()` exists to allow ("*so co-located extensions can
  create their own tables in the same database*"). Do not let "it's fixed" close PR-1.
- **A persistence test that reads back through one path certifies that path, not persistence**
  (AP39, and the reason it shipped). `TestStorage_Sqlite_LargeCorpusSurvivesRestart` is a strong
  restart test — 500 entities, hash byte-equality, revision log, `List` cardinality — and it
  reads the reopened peer **only** through `Get`/`List`, which the persistent location index
  serves. The volatile query path had no restart coverage at all. When a store serves more than
  one read path, enumerate them and restart-cover **each**: in-process they answer identically,
  and they diverge only on reopen.
- **`put` stores JSON numbers as floats, so any reader of a numeric field needs the float case**
  (AP40). `json.Unmarshal` into an `interface{}` makes every JSON number a `float64` and CBOR
  core-deterministic encoding keeps it one. `compute aggregate` accepted only integer kinds and
  therefore skipped **every** entity created the documented way, reporting "3 entities scanned,
  3 skipped" while its own unit tests — which build Go ints directly — stayed green. Refuse a
  non-integral value rather than truncating it (AP33). When a fixture has to prove a cross-verb
  type contract, encode it through the *writing* verb's path, not by hand.
- ⭐ **When an upstream contract grows a field, ask what that field makes somebody ELSE responsible
  for — a mechanical port compiles and can still be a regression.** The kernel's discovery
  extension changed a backend's `Scan` to return *observations* (a candidate plus a stable key and
  a TTL) instead of bare candidates. The type-level port is twenty minutes. But our rendezvous
  backend deliberately emitted each observed deposit **exactly once**, because a candidate record
  embeds the time it was seen, so re-emitting per poll minted a fresh entity per poll and a consumer
  showed one peer N times. The new contract moves that dedup upstream — the substrate keys the
  candidate by `Observation.Key`, binds it at a stable path, and compares sightings in a way that
  **ignores the timestamp**, so a re-sighting costs nothing and writes nothing.
  ⇒ **Emit-once then becomes the bug.** A keyed observation ages out when it stops being
  re-observed (`now - last_seen > grace`, grace defaulting to 2×TTL), so a backend still doing its
  old job would have let a counterpart who is **still standing in the rendezvous bucket** disappear
  from the list, on a timer, with nothing failing anywhere. The workaround for the old hazard had
  become the cause of a new one.
  ⇒ Two things to carry: **report the RECORD's TTL, not your poll cadence** (the grace window is
  derived from it, and at 2× a 5s poll a single tolerated poll failure reaps a live peer); and
  **an unkeyed observation is a different contract, not a lazier one** — it means *kept until an
  explicit unbind, with no departure handling*, which is right for a one-shot backend like a
  scanned code and wrong for anything with a real departure signal.
  ⚠ **Postscript 2026-11-11, and it is the half the port got wrong.** All of the above is right
  about *how* the keyed contract works, and the session that wrote it checked the kernel's code and
  not the kernel's **spec**. `EXTENSION-DISCOVERY` §3.0.1 gained a **rule 5** that names
  `rendezvous` as its first instance: a backend with a *carrier-native departure signal* reaps on
  absence **immediately, with no local grace window**, and *"no second grace window is applied on
  top of the carrier's."* Reporting the record's TTL is exactly that second window. ⇒ *"Report the
  RECORD's TTL, not your poll cadence"* is the right rule for a rule-2 backend and the **wrong**
  rule for a rule-5 one, and the kernel's `Observation` cannot currently express rule 5 at all
  (every TTL value maps to a positive grace; the only route to zero also discards the stable key).
  Carried as a known non-compliance at `RendezvousDepositTTL` and routed. **The lesson is D28:**
  read what a fold ADDED, not only what it carried of yours.
  ✅ **Resolved 2026-11-12.** core-go added `discovery.Observation.CarrierNativeDeparture bool` —
  the first of the two shapes we offered — and we set it. With it the candidate keeps its stable
  key **and** its rule-3 refresh, gets no local grace window, and the age reaper never touches it;
  `TTL` is ignored but still reported, because it is a true fact about the deposit. Rule 5 is
  satisfied here for the first time and the pin's `derivedAt` says so.
  ⛔ **The thing to know before setting that flag anywhere: it makes the reap callback the ONLY
  road to removal.** A backend that sets it and fails to reap holds every peer it ever saw,
  forever, with nothing failing — and a gate asserting only *the flag is set* passes in exactly
  that state. `TestRendezvous_DepartureIsCarrierNative` therefore drives a real departure too.
  ⚠ **And `AnnounceStop` is NOT a departure.** It cancels our re-offer loop and nothing more: the
  deposit stays in the node's bucket until its own §4.5 TTL, so a scan straight afterwards
  correctly still sees the peer and correctly keeps the candidate. *Having stopped announcing* and
  *having left the carrier* are a minute apart, and conflating them makes a test report a reaping
  bug that is not there — which is what it did on the first run. Drive departure at
  `reapDeparted`, the one place that produces the signal.
- ⭐ **A refusal code names a subject, and when it names the wrong one it costs days — budget for
  that when reading any kernel refusal, including a plausible-looking one.** Two instances, one
  week, both in the kernel and both found by reading its source rather than by believing its text:
  `capability_denied: no signature found for capability X` arrived while we were signing correctly
  and merely not binding (the real subject was the *index*, not the signature), and
  `400 missing_deliver_token` arrives when a `deliver_to.uri` is **peer-relative** — spec-legal per
  V7 §1.4, refused because the kernel runs the field through a parser that requires the `entity://`
  scheme. Nothing was missing; a path was not parsed.
  ✅ **The `deliver_to` half is FIXED at go, 2026-11-12** (`qualifyDeliveryURI`): the URI is
  qualified before it is parsed — `entity://` unchanged, an absolute `/{peer_id}/rest` as written,
  a peer-relative path into this peer's namespace — with the not-another-peer guard running on the
  **result**. The `entity://` prefixes three continuation tests carried as a workaround are no
  longer needed; one of the three now exercises the relative form end to end, the other two stay
  qualified so a regression in either spelling says which. ⚠ **The code `missing_deliver_token` is
  unchanged**, so the amplifier below still applies: one code still names eight causes.
  ⭐ **The tripwire that caught the fix is worth copying, not the fix.** It pinned the **cause**
  (`missing scheme prefix`), not merely the failure, so when go fixed it the refusal became *"no
  handler serves …"* and the test said *the refusal is gone but no longer for the reason this
  pins — re-derive*. Its own note said *delete this test*; we **inverted** it instead, because a
  gate deleted on a green-to-red transition leaves the behaviour you just asked for with nothing
  watching it.
  ⇒ **The amplifier, and the thing to know before you start:** a continuation chain's failure
  marker (`system/runtime/chain-errors/lost/…`) records the **code and not the message**. For
  `missing_deliver_token` there are eight distinct producers, and every one of them lands as a
  marker identical but for `target_uri` — and the stderr line drops the message too. So a chain
  failure cannot be diagnosed from the tree or the log; you read the kernel's source and reason
  backwards about which branch could have fired. **Do that first rather than last**, and go
  straight to the refusal's construction site instead of trying to make the error say more.

## What core-go's store can and cannot SAY — read this before trusting a `bool` (2026-11-17)

Measured at `entity-core-go` `dev` @ `c96f11d6` for architecture's store-contract round. **These
are facts about a tree that is read-only from here, which is why they are prose and not checks**;
the half that *is* ours became **D29** and its gate instead.

- ⛔ **`ContentStore` has NO error channel on reads at all** — `Get(h) (entity.Entity, bool)`,
  `Has(h) bool`, `Remove(h) bool`, `Len() int`. `LocationIndex` has one only on `Set`,
  `CompareAndSwap` and `CompareAndRemove`. ⇒ **at eleven sites in `core/store/sqlite.go` a storage
  error becomes an absence**, including: content `Get`/`Has`/`Remove`/`Len`/`Retains`/`RetainsUnder`,
  index `Get`/`Has`/`Remove`/`LenPrefix`/`BindsHash`. Architecture had filed exactly one of them.
- ⛔ **`List` is the one that matters most and nobody had filed it:** a query error returns `nil`
  (an empty listing) and a per-row `Scan` or `hash.FromBytes` error does `continue`, so **a partial
  listing is indistinguishable from a complete one** — on the surface hydration, enumeration,
  `tree:list` and every folder sync walk. **Never read a count off `List` as evidence of a set.**
- ⛔ **`tree:delete` answers `404 not_found` for a storage failure.** `SqliteLocationIndex.Remove`
  turns an `Exec` error into `(zero,false)`, `RemoveWithContext` carries no error, and
  `core/tree/handler.go:551` renders `!ok` as *"path not bound"* — while the binding is still bound
  and readable. In a sync context *already gone* is what a peer records as **converged**.
- ⛔ **`store.Held(cs, li, h)` is a `bool`**, and both halves (`BindsHash`, `Retains`) return
  `err == nil`, so a transient SQL error answers **not held**. Today the only consumer is `keep`'s
  gate, so it is a spurious refusal — **the day core-go gains a collector it is a deletion.** This
  is AP119's shape inside the kernel's own store.
- ⚠ **`LocationIndex.Set`'s one error channel carries both sides of the commit.** A storage failure
  means nothing landed; `store.ErrEventBufferFull` and `store.ErrShuttingDown` are raised **after**
  the binding commits, with hooks already run. `core/tree/handler.go` maps all three to
  `500 handler_error`, so **a committed, visible write can be answered as a refusal.**
  `SetWithContext` can tell them apart (`CascadeResult.BindingCommitted`); the bare interface `Set`
  cannot, and the bare `Set` is what every non-handler caller uses.
  ⇒ **`entitysdk/store.go::bindingCommitted` is a COPY of the kernel's sentinel set living in our
  tree, and it goes stale the day core-go adds a third.** Filed as `A-G2`; re-derive it whenever
  `core/store/notifying.go` moves.
- ⛔ **No `storage_error` on core's own write path.** The code is used correctly in nine extensions,
  but `core/tree/handler.go:567` wraps a content `Put` failure in **`ecerrors.ErrNotFound`** and a
  handler error reaches the wire as `500 handler_error`. **`507 storage_full` has no referent in
  core-go outside `core/types/relay.go`'s own table.**
- ⭐ **core-go has NEVER had a persistence consumer, and that is not a gap.** `cmd/entity-peer/main.go`
  registers **thirteen Phase 1 tree hooks and no position 0**; `WithNamedContentHook` exists with
  **zero non-test callers**. The store *is* SQLite, or *is* memory — the archive's **selection**
  model, conformant, and the thing `SYSTEM-COMPOSITION` §6.7's text does not describe. ⇒ **every
  §6.7 MUST about hydration and the memory-to-persistence window is UNREACHABLE for a go peer**,
  not merely satisfied. Do not implement against §6.7.4.1 here and do not read a conformance row
  written from it as applying to us.
- ✅ **One positive result, measured, so nobody re-opens it:** core-go's file-backed store runs a
  serialized write pool and a separate `mode=ro` WAL **read** pool, and its own `Remove`/CAS paths
  re-read through the *write* pool with a comment warning of a stale read-pool snapshot.
  §4.1's *"the caller can immediately read the settled state"* **holds**: 500 write-then-read pairs
  through the read pool, index and content, `-count=3`, zero misses
  (`entitysdk/store_read_your_writes_test.go`).

## What a synced folder actually costs on disk — the trie, not the versions (2026-11-30)

**The first real run of `scripts/soak.sh` (`A-28h-5`'s accumulation smoke test). Stopped by hand at
round 257 of 40,000 because the host volume hit 99% in fifteen minutes.** Routed as
`ROUTING-2026-11-30-a-entity-core-go-entity-system-architecture-THE-ACCUMULATION-IS-THE-TRIE-ON-THE-MERGE-ROAD-NOT-VERSION-HISTORY-1-01-GB-OF-SNAPSHOT-NODES-FOR-169-KB-OF-FILES`.
Data at `.soak-runs/overnight-harvest/` (git-ignored).

- ⛔⭐ **`system/tree/snapshot/node` is where a synced folder's disk goes, and it is not close.**
  Peer `a` at round 213: **870,581 snapshot nodes, 1,014,378,107 bytes**, against **1,072 files whose
  blob + chunk + record bytes total 169,241** — ≈**5,990× the bytes of the data they index**. Store
  4.4 MB → **1.45 GB per peer**. RSS 34 MB → 263 MB.
- ⛔⭐ **Version records are 0.03% of it, so DO NOT go to arch with a retention/prune proposal for
  revision history and call it the fix.** `system/revision/entry` was **3,074 entities / 293,945
  bytes.** We were one session from routing exactly that; the numbers are what stopped it. The
  operator's framing (*revision is more than most people want; latest-file plus a few rollbacks
  would do*) is still a good design question — it is just not where the bytes are.
- ⭐ **The discriminator, and run it before theorising about any of this.** One peer, no listener, no
  second process, no sync, commands piped in so the REPL exits on EOF — count
  `system/tree/snapshot/node` after N writes into one folder:
  **versions ON ⇒ 28/57/125/310 nodes at N=25/50/100/200 (≈1.5 per write); versions OFF ⇒ 0 at every
  N; versions ON with two peers in mutual sync ⇒ ≈410 per write.** ⇒ **the cost is on the MERGE/APPLY
  road, not the write road and not the version road**, and `system/tree` is only entered at all when
  a prefix is tracked.
- ⛔ **`ext/revision/auto_version.go`'s `filteredRoot` is the innocent suspect — check it off, do not
  re-discover it.** It reads like a per-write full rebuild but short-circuits O(1) when no
  `exclude`/`exclude_types` is configured ("the filtered trie IS the tracked root"). Not the source.
- **Two roads into the HAMT and they do not cost the same.** `core/tree/trie_incremental.go`
  `TriePut`/`TrieRemove` is path-copy, **`Cost: O(depth) per call`** by its own header, and
  `core/tree/root_tracker.go` uses it. `core/tree/trie.go:30` **`BuildTrie` is N sequential
  `TriePut`s from an empty root**, each re-storing every node on its path — so one rebuild stores
  ~N·depth node entities, most of them intermediate roots the next put immediately supersedes and
  nothing retires. Rebuild call sites sit on the revision merge/apply road
  (`ext/revision/merge.go:284`, `apply.go:96`, `snapshot.go:66`, `deletion_markers.go:59,199`).
  **Which one dominates is NOT established** — bisected to a road, not a line; it is core-go's tree.
- ⭐ **Convergence creep is real, it is not the instrument, and it is the same finding as the store
  growth.** Mean seconds per round, both directions: **0.26 → 5.71 over 257 rounds, monotone.**
  `entity-browser-rust` saw 1.0 → 2.3 over 20 rounds (`A-28h-5`) and could not explain it; this is
  the same shape at 13× the rounds, a different impl, a different transport. **If applying a commit
  costs work proportional to folder size, the store grows superlinearly AND each round slows — one
  cause, two symptoms.** Their *"mostly version history"* attribution does not survive our numbers.
- ⛔ **`count` cannot see the version chain, and our own packet claimed it could.** `count / -type
  system/revision/entry` returns **0** with thousands in the store: content-addressed, no `locations`
  path; the revision prefix holds `config` and `head` only. Every version figure above came from
  `sqlite3` against our own store file — **our artifact, not a product surface.** So **two** of the
  soak's five numbers have no surface (version chain *and* goroutines), not one; `-28-g` §3 said four
  of five were readable and that correction is owed to arch (it understated the gap, in our favour).
- ⛔⭐ **The instrument lesson, and it is a gate lesson not a number lesson.** The header's "~60 kB
  per round per peer" was taken over 8 rounds of a shape whose per-round cost **grows with folder
  size** — real figure ~6 MB/round/peer by round 200, a 100× understatement. That estimate had
  **disarmed the disk floor**: it ran every `BLOCK` rounds, so at `BLOCK=500` it checked at 500 and
  not again until 1000, and the run consumes more than the whole volume in between — it would have
  read *12 GB free, floor 4 GB, carry on* and filled the disk, same class of harm as the `:Z` mount.
  Now every round, unconditionally, **before** the round's writes. **A floor sampled on the block
  cadence is a floor whose own test subject outruns it**, and `df` is one stat call that never had a
  reason to be coupled to sampling.
- ⚠ **Measure a growth rate over a span where the rate is allowed to change.** Both errors above —
  the 100× estimate and browser-rust's attribution — come from extrapolating a superlinear shape
  from its flattest segment.

## Naming a set of files — what is inside a name, and what we cannot test (2026-12-08)

Context: `APP-CONVENTION-FILE-BUNDLE` (the file-bundle convention, DRAFT 9, arch `aebb5e3`) makes a
person's folder, a repository version, a build's input/output and an app payload one model, and
derives one **bundle name** for any set of them. Read it before touching naming, dedup or `vcs/`.

- ⭐ **A file's chunk parameters are inside any name computed over it, and almost nothing says so.**
  A bundle entry's `content` is a `system/content/blob` hash, and a blob's hash depends on
  `chunk_size` and `chunking` — so two writers who chose different chunk sizes for identical bytes
  produce **different names for the same directory**. The kernel already states the premise in a
  place nobody looks: `ext/localfiles/statcache.go`, `Lookup`'s comment, keys the racy-clean cache on
  `chunk_size` *"because different chunk_size would produce a different blob hash on the same
  content"* (`EXTENSION-CONTENT` Am. 3 §5.5). **And reading the bound blob's own `chunk_size` is
  right for comparison and fatal for naming:** `workbench/files_file.go` does so deliberately, because
  a `chunk_size` is a value the *sender* chose, and a `chunk_size` of `0` from another impl is a
  measured event here. **Whenever you meet a hash derived over files, ask what chunking it assumed.**
  - ⭐ **RULED the same day (arch `-08-j`, answering our `A-08d-1`; browser-rust hit it too as `H6`).**
    A new **`W6`**: a `file`'s `content` is the canonical blob. **Naming and holding REFUSE** a bundle
    that fails it, naming the path; **raising and materializing report and proceed** — the bytes are
    right, only the name is at stake. **The chunking `MUST` binds whoever WRITES a `file` entry, at
    the write**, including a write into a kept folder, which is how *"a kept folder produces nothing"*
    stops contradicting it. **The repair is a write** and is deterministic, so two devices repairing
    one path converge (`T20`, `T21`). **`storeVerified` is endorsed by name:** keep what you receive
    as received — holding a writer's records is not naming them.
  - ⛔ **Derive-to-meet was weighed and REJECTED for the chunking** (it is still the rule for the hash
    *format*). A name over a canonical chunking the holder does not hold commits to chunks nobody
    holds: the held prefix would not be rooted at the name, the closure could not be fetched from
    anyone, and two stored states would answer to one name.
  - ⛔ **`chunking: 1` is FastCDC, not fixed-size** (`EXTENSION-CONTENT` §3.6; `0` is fixed). A
    boundary set of `1 MiB` / `1 MiB + 1` is a **fixed-size** chunker's and says almost nothing — we
    proposed exactly that and browser-rust corrected it. With a 1 MiB target, `min_size` is 256 KiB
    and `max_size` 2 MiB. Where two chunkers actually part: `0`, `256 KiB`, `256 KiB + 1`; random at
    `1 MiB ± 1` (the mask normalization boundary); **all-zero at `2 MiB`, `2 MiB + 1`, `5 MiB`**,
    where no content cut exists so every cut is forced at `max_size`; and ~10 MiB random, where a
    gear-table divergence shows and nowhere smaller.
  - ⚠ **A cutover is coming that changes every blob hash once:** `EXTENSION-CONTENT` v3.9 adds `sizes`
    to the blob, and one chunker (FastCDC 1 MiB) binds every producer of every blob. They travel
    together. **Compute any name in that shape from the start** or pin every fixture twice. An empty
    file is `chunks: []` / `sizes: []` — §1.3's *"a single chunk"* was the one sentence that disagreed
    with §3.2, §3.6.3 and §3.3, and it is fixed.
- ⛔ **The kernel's home hash format is a PROCESS GLOBAL, so no single Go process can hold two.**
  *(Ruled on 2026-12-08: `T17` leaves the fold criterion for the first multi-format deployment, and
  `T9` is driven across two IMPLEMENTATIONS — two processes of one code base would be, in arch's
  words, "one oracle measuring itself.")*
  `core/entity/entity.go:32–45` — `var defaultHashAlgorithm` with `SetDefaultHashAlgorithm` /
  `DefaultHashAlgorithm`; `core/protocol/connect.go:208–214` advertises from the same global; and
  `core/peer/builder.go`'s **36** `With…` options name no hash, format or algorithm (nor does
  `entitysdk.PeerConfig`). **This bounds every multi-format test we will ever write**: a check needing
  two home formats *alive together* (the bundle convention's `T17`) is not expressible here at all,
  and one needing two home formats *agreeing* (`T9`) is drivable only across two processes or two
  implementations. Do not plan a cross-format test as a table-driven unit test; it is a cross-process
  harness or it does not exist.
- ⭐ **Every cross-stack agreement check in the build chain is the same function.** The spike's P1
  (*two implementations give one name for one directory*), P3 (*two runs name one output*), the
  bundle convention's five starred rows, and `SYSTEM-RUNNER` §10 `RN-5` (*one bundle name from an app
  runner and a host runner*) all compare a bundle name. It is implemented in neither Go nor Rust, arch
  marks its rules *"authored; not yet exercised"*, **and it is the only part of that design that
  cannot be corrected later** — a rebuilt reader costs a release, a changed name invalidates every
  record that cited it. Hence the order: the name function alone, then a fixture corpus two stacks
  compute independently, then the records. The corpus discipline matters as much as the corpus:
  **values computed by one impl and confirmed by the other are cohort consistency, not convergence**
  (`AGENTS-STANDARD.md`'s honesty section), so the manifest carries no hashes and a case is `agreed`
  only when two independent computations match.
  - ✅⭐ **IT REACHED THAT STATE ON 2026-12-10: 37 of 37 agreed, first run, no correction to
    either side.** `entity-apps` implemented the corpus in stdlib Python from the specs
    (`tools/builds/bundle.py`), read our Go **only for the result fields and `Reconcile`'s rules,
    never for a value**, and all 6 relations, 7 refusals and 24 absolute pins matched — the same
    with the arguments swapped. `EXTENSION-CONTENT` 3.9 folding is what unblocked the 24: the
    kernel's blob gained `sizes`, and our `BlobsAvailable()` had been refusing to compute in the
    pre-cutover shape since 12-08 so that nothing would be pinned twice. **That refusal was worth
    it** — the wait cost two days and bought values that never need recomputing.
    Four of the 24 are confirmed **three ways**: OC-1 and OC-5a/b/c are the same inputs as CONTENT
    §3.6.5's OC-2 and OC-5/a,b,c, and our values equal `entity-core-go`'s vector table
    (`cmd/internal/validate/content_chunker_oc.go`), which rust and py also agree with.
  - ⛔ **`BlobsAvailable()` is a ROUND TRIP, not a `return true`, and that is the entry worth
    keeping.** It builds the canonical blob through the kernel's own producer for empty *and*
    non-empty content and reads `sizes` back off the decoded entity. A capability check that
    cannot fail would report the shape present on the day the shape changes again — and a wrong
    absolute pin is the one error in this design that **cannot be corrected later**. Same family
    as every other instrument here that answered cheaply and could not say no.
  - ⛔⭐ **`failed` and `pending` are different claims and only one of them is clean.**
    `Reconcile` put both in `case ra.Status != Computed || rb.Status != Computed:` and **that arm
    set no failure**, in all three sections — so a side whose computation *errored* produced a run
    ending exactly like a complete one: *"all comparable claims agreed"*, **exit 0**. Our own
    `Status` comment said *"Failed means the computation errored, which is a finding"* six lines
    above the code that ignored it. Found by `entity-apps` (`WA-10b-1`) by perturbing their own
    side eleven ways and running **our** tool on the results — not by us.
    ⇒ **The fix is the DISTINCTION, not the refusal.** Refusing both would break the corpus's
    ability to *wait*, which is the state it is designed to sit in. Measured: agreed → 0, a
    `pending` side → 0, a `failed` relation → 1, a `failed` pin → 1 (named individually, never
    folded into a tally, because a crash on a pin is the uncorrectable one). Gated over both arms.
  - ⚠ **A pin's NOTATION needs its own gate.** An absolute value is the hex of the hash's own
    bytes — the format byte then the digest, **66 digits for SHA-256, not 64**. A side writing the
    bare digest would `MISMATCH` all 24 pins **while computing every hash identically**: a
    disagreement about notation that reads as one about content.
    `TestAnAbsoluteValueIsSpelledWithItsFormatByte`.
  - ⚠ **A bundle NAME may never be emitted on a placeholder label, though a RELATION may.** A
    relation's boolean is invariant under which hash fills a label; a name contains the blob
    hashes, so it is not. `restsOnAPlaceholder` is the guard, and it is the single line that would
    destroy the corpus's meaning if it were dropped.
  - ⚠ **Regenerating `corpus.json` moves its digest even for a prose-only edit**, and a
    counterpart who re-runs on any manifest change then pays for nothing. When it moves, say in
    the packet **which** changed — case list or discipline — and prove it by reconciling their
    *existing* file against the newly computed one. Done 12-10: `c98469e6…34b7a7` → `500b7f06…741113`,
    case counts identical, their values stood.
- ⚠ **`vcs/` is the convention's own §0 counter-example, by name.** DRAFT 9 §0 lists *"one
  version-control prototype — an implementation-specific type with the whole file inline, unchunked;
  follows symlinks; no mode."* That is `vcs/add.go`: type `vcs/blob`, `{"bytes": …}` from
  `os.ReadFile`. The citation is ours, it is accurate, and `WG-08g-1` is the ask to replace it.
