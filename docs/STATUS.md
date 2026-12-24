# entity-workbench-go — status

_Updated: 2026-12-22 · **this release: 0.12.0** (breaking; readiness recorded 2026-12-21, cut-from refreshed 2026-12-22) · previous release: 0.11.0 (2026-12-04) · working branch: `dev` (ahead of `master`, which is the normal state)_

> **This file is bounded, and the bound is the point.** It answers four questions and nothing
> else: *what is this · what does it measure at today · what is open · what is it waiting on.*
> **Target ≤ 400 lines.** Over that, something comes out — it does not get appended to.
>
> On 2026-12-07 this file was **12,068 lines / 855 KB** and its own first page had to tell a
> reader where to start; its 181 dated entries are now in `docs/archive/status-log/`, verbatim
> and indexed, and its undated lower half had been false for four months. **A session's account
> of itself goes in `docs/status/HANDOFF-*`, a durable finding in `docs/agents/memory/`, what a
> counterpart owes us in `docs/status/TRACKER-*.md`. Three of the four used to end up here too.
> That is what made it unreadable.**

## What this is

The Go **reference application** on the Entity Core Protocol — an opinionated worked example of
an entity-native application, **not** a conformance implementation and not a mandate. A leaf in
the stack: it depends on the `entity-core-go` kernel (`core` + `ext`) and nothing depends on it.

It ships **`entity-shell`** (the primary CLI and the leading edge of feature work), an
**Avalonia/.NET desktop frontend** driven through a Go c-shared bridge, a frozen **`console`**
(tview) renderer kept as a renderer-neutrality enforcer, the **`programs/`** entity-native
programs track, and a small publishing corridor (`entity-publish` / `entity-vcs` /
`entity-fetch`). The in-tree **`entitysdk/`** is the de facto reference Go SDK, stewarded here
until it spins out.

**Maturity: 0.12.0.** It tracks `entity-core-go` release for release and breaks when the kernel
breaks. What a caller must do at each version is `CHANGELOG.md`; the public surface this is
measured against is named in `AGENTS.md`.

## Release 0.12.0 — readiness, 2026-12-21 (meta RC-21-1)

**This tree is 0.12.0.** It builds against `entity-core-go` 0.12.0 and **does not interoperate
with peers at 0.11.0 or earlier** — the kernel's `system/revision` changed the shape of a conflict
record and a merge rule, so a shared folder, a `follow` and a `pull` all stop working across the
boundary. Upgrade both machines together. What a caller must do is `CHANGELOG.md` under
`[0.12.0]`; this block records the decisions behind it, worked against
`GUIDE-RELEASE-PREP.md` §9.

| step | decision | |
|---|---|---|
| public surface | the shipped binaries' verbs, flags, exit codes and `-json` output; the exported Go API of `entitysdk`; the tree and on-disk shapes this product writes for something else to read. Everything else is internal. Stated in `AGENTS.md` and the README | **drafted, not decided** — unchanged from 0.10.0 |
| is a cut needed | **yes** — 62 files that are public today differ on `dev` (`git diff --diff-filter=MD origin/master dev`). Not a judgement call | decided — measured |
| breaking? | **yes**, two ways: the wire (the kernel's break, above) and `entitysdk.LowerRecurse` re-signatured. **Measured, not assumed:** exported `entitysdk` symbols went 797 → 875 and exactly one changed — every other difference is an addition; the registered command set is 67 names before and after, so no verb, flag or `-json` field was removed | **drafted, not decided** |
| number | **0.12.0** — a minor bump, because it breaks; it continues to track `entity-core-go`, as the README says. ⚠ 0.11.0 shipped on 2026-12-04 and is on `origin/master`; this file and the README both still called it *"this release"* until today | **drafted, not decided** |
| withdrawn | **nothing.** No public file is gone on `dev` (`--diff-filter=D` is empty). `.release-removals` is unchanged and still current from 0.11.0 | decided |
| tag | **yes, `v0.12.0`**, created by the maintainers at the cut | decided |
| commit to cut from | **refreshed 2026-12-22 to the current `dev` tip** (meta `RS-21s-2`: keep it current). It was *"the commit adding this block"*; since then only tests and status prose have changed — no production Go — so the refresh moves no claim in `CHANGELOG.md` | decided |
| in flight (RC-21-2) | **nothing. This seat asks the cut to wait for nothing.** The one open question we routed today (`A-22a-1`, FILES §6) is explicitly not a hold | decided |

**What §1 found that is not fixed.** Two, both recorded rather than repaired:

- **`v0.11.0` was never created.** `origin` carries one tag, `v0.8.0`. The previous version of
  this block asserted the tag existed *and* that no published file named it — while being itself
  a published file naming it. Whether 0.11.0 is tagged retroactively is the maintainers' call;
  this block no longer claims it.
- **91 of 92 short-SHA citations in declared docs do not resolve for a reader of public
  `master`** (`spec-tool pins`). 61 sit in three files — the discipline charter (33), the Avalonia
  runtime model (14), the testing memory (14) — where they are anti-pattern source-commit
  receipts. 0.11.0 published the same way; the check reports rather than refuses. **Recorded as a
  known state, not swept**, and core-go put the same question (123 SHAs) to the operator today.
- **The clone test (§1) last ran 2026-12-04 against the 0.11.0 kernel and passed; it has not been
  re-run against 0.12.0.** Stated plainly rather than implied green.

## What the tree measures at

**Measured 2026-12-21 against the `entity-core-go` development tip as it stood that day, which
carries their prepared 0.12.0 — as one tree state, not inferred from a previous run.** (The
kernel commit is deliberately not pinned here: this file publishes, and an internal SHA resolves
to nothing for a reader of public `master`.)

⭐ **Re-measured 2026-12-24 by one complete `make test-each` to completion, every suite — not a
targeted re-run and not carried over.** 13 → 8 → **0. All 11 suites green.**

| | |
|---|---|
| `make build` / `make lint` / `make fmt` | **all five binaries build**; `go vet` clean across eleven packages; gofmt clean |
| `make test-each` | ⭐ **11 of 11 green**, exit 0 — `sdk` 318s · `shellboot` 503s · `shellcmd` 431s · `programs` 201s · `publish` 162s · `workbench` 54s · `shell` 12s · `bridge` 4s · `inspect` 3s · `shellpanel` 3s · `fetch` 1s |
| `make crossimpl-go` | **green** — our Go consumer walked core-go's signed root across a real TCP hop into a separate namespace; 3 of 3 keys verified, an absent key reported absent |
| `make consume-live` | **green** — 5 names enumerated by walking the live registry's signed root, all 5 resolved, one followed through hop 2 to verified page bytes (12 CHAMP nodes, 89 keys) |
| `make twopeer-sync` | **28 checks, 0 failed, 1 late** at `PHASE=restart`, twice (2026-12-20) |

⛔ **A count repeated from a previous session is how eight hours of imagined work gets onto a
list.** This table once said eight failures were the missing size; exactly one was.

⛔ **And then this file did the same thing one layer up.** It said *"the remaining 8 failures are
TWO things, both ours"* — **it was three**, and because meta reads this file, that sentence scoped
their `MW-24c-1` ask to six assertions plus the size, which is seven. The eighth
(`TestE2E_Delete_ConcurrentEditDeletionWinsExplicit`) is **merge semantics and names no record type
in its own failure line**: it says *"didn't converge to unbound."* We bucketed it with the rename
because seven of eight agreed with the bucket. ⇒ **Seven-of-eight agreement is exactly the ratio
that stops anybody reading the eighth** — count failures by reading each message, never by the
bucket you just named.

> ✅ **SETTLED 2026-12-22, and the account has moved to
> `docs/agents/memory/FOLDER-SHARING-AND-SYNC.md`** — it is a finding now, not this week's news.
> **The kernel is right: a per-call `keep-both` owes no copy** (4.2 §5.1 — a sync merge reads the
> rule record in the state, never the call), confirmed by two seats and against the folded text.
>
> ⛔ **What stays here because it is a live product limit: the daylight was never the rule, it is
> the ROAD, and it is ours.** Our folder rule rides the **call** and we bind no `.merge-rule`, so
> **no folder in this product can ever receive a kept copy.** The bytes are not lost — the conflict
> record names every side — but our folder view has no road to the other one, and the folder reader
> cannot decode `.conflicts/{p}`. A published known limitation. Asked as `A-22a-1`; **asks the cut
> to wait for nothing.**

> ⛔ **A build break is not one item on a list; it is a window** — eight days (2026-12-11 → 12-18)
> not compiling against the kernel, on one changed signature, everything behind it unobserved.
> Account: `docs/agents/memory/BUILD-AND-ENVIRONMENT.md`.

✅ **CLOSED 2026-12-24.** What the 8 actually were, and what each took:

| what | n | resolution |
|---|---|---|
| `app/files/file` → `app/file-bundle/file` | **6** | **FILES Am. 14 was THREE production defects, not six strings.** For any *mounted* folder: `filesPlaneRows.Decode` dropped **every row** (bound in the tree, listed by the bridge, invisible in the folder); `FetchFolderBytes` answered *not a file* for **every file** in one; `folderFilePaths` counted Am. 14's `app/files/declaration` as a phantom non-file, **one per real file**. Fixed at the callers — `filesplane`'s decoder stays pinned to F-2 and is RIGHT to refuse a foreign tag (F-8: a bundle entry is a different *shape*, not a respelling) |
| `md.Size = 0, want 20971520` | 1 | **absorbed, not skipped.** An Am. 14 entry carries no size (§2), so ingest wrote `size: 0` into **every document ingested from a mount** — a 20 MiB file listed as 0 bytes. New `BlobTotalSize` reads the blob's declared size without reassembling a chunk |
| `deletion-wins didn't converge to unbound` | 1 | **not a record type and not a size** — see the box below. Green as a **tripwire**, asked of arch as `A-24b-1` |

⛔ **The one worth remembering: `localFilesRows.Decode`, sixty lines above the first of those in the
same file, already carried a long doc comment about having been fixed for the identical bug on the
sibling plane — pointing the other way.** A correction that lands as prose beside the uncorrected
copy does not generalize. ⇒ The gate that should have caught it watched the **old tag**, so it was
blind to readers gating on the tag that was correct yesterday. `TestNoReaderGatesOnTheFilesPlaneTagAlone`
is keyed on the **construct** — a tag comparison, any spelling — which is the only form that
survives a fourth type. It found three sites on its first run and its own staleness check caught
three exemptions I had guessed wrong.

> ⚠ **`deletion_resolution` is a setting this product accepts, stores, and cannot act on.** A
> `deletion-wins` merge-config is written, listed, and decodes on both peers — and is never
> consulted: `handleMerge` ends in `pfGoIn` unconditionally, and the per-file road limits a peer's
> own configuration to **what the sync merge left open** (4.2 §4.4.4, §9.3); a delete-vs-edit is not
> left open. The branch that did consult it survives only to fold a virtual base, with
> `inventsNothing`. **No bytes are lost and the peers converge** — what is dropped is the delete
> *intent*, `preserve-on-conflict`'s documented bias. This is `A-22a-1`'s sibling: two mechanisms,
> one shape — *a rule a person expressed does not reach the merge that needed it, and nothing says
> so.* Asked as `A-24b-1`; **asks the cut to wait for nothing.**
>
> ⚠ Most of that investigation was spent in the wrong half of the system, because *"config ignored"*
> and *"config never written"* look identical from the outcome. The test now asserts the config's
> presence and decodability **before** the scenario.

> ⛔ **A rig that discards the kernel's own explanation manufactures kernel defects** — three
> "kernel regressions" were our own rigs, passing a nil logger to the one call that explains every
> refusal. Account: `docs/agents/memory/MOUNTS-AND-LOCAL-FILES.md`.

> **Two cautions on reading any green here, both earned.**
> **A green sweep is a measurement with a timestamp and a kernel, not a property of this
> repository.** The sibling kernel moves daily and has moved to a *breaking* cut under us **five**
> times without warning. Re-measure at the hour you need the claim; do not quote this table.
> **And a green run does not prove a load-dependent race absent.** The watcher race this seat
> routed was fixed in the kernel and our suites were green on both sides of the fix — the evidence
> was the kernel's own gate test, which fails on the old watcher. Our green proved nothing either
> time.

**Clean-clone test, 2026-12-04:** a fresh clone of `dev` beside a fresh clone of
`entity-core-go` at its **0.11.0** release, empty module and build caches: `make doctor`, `build`,
`demo`, `lint` pass and `test-each` is green 11 of 11; the desktop frontend passes 231 of 231.
⚠ **Not re-run against 0.12.0**, and not what the table above ran against.

## Known limitations we ship with

- **A folder kept in two-way sync grows its store far faster than its files.** Measured: two
  peers, one folder of ~1,000 small files, both sides editing — each store reached 1.45 GB for
  169 kB of file content after 257 rounds, each round slower than the last. The growth is in the
  tree index written when one side's changes are merged into the other's, not in the files or
  their version history, and nothing reclaims it. **Do not leave a busy two-way folder running
  unattended on a small disk.**
- **`-storage sqlite` without `-identity`** writes each run under a fresh identity, so nothing appears to persist — use both together.
- **The first change to a shared folder after the RECEIVING peer restarts** arrives on the next
  catch-up pass, not immediately — **measured at 53 s, twice (2026-12-20)**. No upper bound is
  promised, the interval grows with idle time, and **Pull now** forces it.
  Narrower than this row used to claim: **only that one permutation is affected.** When the
  *sending* peer restarts, or when both restart together, the first change arrives live. It is a
  delay, not a loss — `resync` is not required, and two sessions reported otherwise because the
  harness asserted on a 30 s window against a mechanism whose floor is 60 s
  (`docs/agents/memory/FOLDER-SHARING-AND-SYNC.md`).
- **A folder whose other machine is switched off is not retried on a clock.** Catching up happens
  when something real has happened — this app starting, the other machine coming back — and not
  on a repeating cadence that would try to reach a sleeping laptop every minute. A folder in that
  state is reported as **not looked at**, which is neither a failure nor a problem. The trade is
  that if the moment the other machine returns is missed, the folder waits for the next launch.
  **Pull now** forces it at any time, and never waits for a clock.
  **One limit of this, narrowed on 2026-12-10 and stated rather than left implied:** a machine
  that is off *before* a pass starts is never contacted. A machine whose connection drops *during*
  a pass may be contacted once more as that pass finishes finding out — the layer that
  guaranteed otherwise was removed from the protocol on 2026-12-09, on the view that when a
  program opens a connection is its own business rather than the protocol's. The behaviour is
  unchanged for the case a user meets; what changed is how much of it this product can promise
  rather than intend.
- **A mechanism is unexplained, not closed.** One red run showed a peer's handler still being
  reached after `Close`. The drain that would prevent it was already in place and verifiably
  ordered correctly when that run went red, so the kernel's explanation does not cover it. One
  witness, no stack, not reproduced — recorded rather than filed as a defect.

## What is open

**Ordered. Everything here is ours; nothing in this section is blocked on anybody else.**

0. ✅ **CLOSED 2026-12-24 — FILES Amendment 14 is adopted**; the measurement is in the section
   above. The size comes from the blob (`BlobTotalSize`), the readers go through
   `BoundFileRecord` behind the narrow `IsFilesPlaneFileType` gate, and the three production roads
   this was costing — a mounted folder's rows, its bytes, and every ingested size — are fixed.
   ⚠ **`CHANGELOG.md` `[0.12.0]` still publishes the known limitation** *"a mounted file reports
   size zero"*, **and that sentence is now false.** Correcting it is the one piece of this item
   still owed, and it is a release-text edit, not code. Media type from the path's extension stays
   an open companion decision — inference happens at display time, never written into the record
   (F-2; `APP-CONVENTION-APPLICATION` §6.3).

1. ⛔ **The folder follower's timer run dials, and the file says twice that it does not.**
   Found by architecture on 2026-12-10 and traced here before answering: in
   `workbench/folder_follow.go`'s `loop()`, the `<-timer.C` arm runs `runOnce` **unconditionally**
   — not gated on the subscription succeeding — and `runOnce` issues two dispatches
   (`PullFilesFolder`, `FetchFolderBytes`) on a **plain context**. With no session the kernel
   opens one on a pool miss, so a declared follower dials a shut counterpart every interval,
   forever. The claim *"It does not dial"* sits at `FolderFollowTriggerTimer` and at
   `ensureSubscribed`; the second is about `SubscribeAt` and may be true, the first generalises it
   to a run that is three legs. **This is the `shellcmd/catchup.go` defect again, in a second
   file** — documented, believed, absent.
   ⚠ **Do not fix it with the one-line mark alone.** That change looks complete and cannot be
   trusted without a fixture: our A13 gate went green against three different mechanisms in three
   days, and its at-the-holder assertion turned out to be *silent* in its own fixture because the
   dial dies at address resolution. Needs the two-peer fixture with a real disconnect, a tick, and
   a falsifier arm proving an unmarked run from the same state differs — plus a decision on
   reporting, since a refusal must read as "we did not look" and `FolderFollowRun.Err` is
   specified as a reason rather than a flag. Answered to arch in
   `ROUTING-2026-12-10-g`; it is first because the next build item (below) would otherwise
   register a folder's status in one place while the pass underneath it still dials.
   ⭐ **The fixture this and item 10 waited on exists** (`PHASE=restart scripts/twopeer-sync.sh`,
   28 checks, 0 failed, 1 late, twice, 2026-12-20). What is left is narrow: **only the
   receiver-restarts permutation fails to re-arm live delivery.** Account and the two harness
   defects behind the earlier wrong diagnosis: `docs/agents/memory/FOLDER-SHARING-AND-SYNC.md`.
2. ⛔ **`revision follow` rides a chain that carries no delete — now a named migration,
   `WG-15d-1`: move it onto `pull`.** `shellcmd/cmd_revision_follow.go` and `entitysdk.Reconcile`
   both ride `revision:fetch-diff → tree:merge`, which is additive, so a path the publisher
   deleted stays bound at the follower. ✅ **Arch folded this on 2026-12-20**
   (`ROUTING-2026-12-20-h-…`): `GUIDE-REVISION-AUTO-VERSION` 2.2 no longer documents the recipe at
   all — following is `revision:fetch` in client mode going in as `merge`, with `pull` doing both
   (REVISION 4.2 §6.3). 4.0–4.2 make it more pressing, not less: the per-file merge records a
   conflict *inside* the version and a content mirror never sees one. Keep passing `remote_prefix`;
   we already do. The fixture is owed as `REV-DELETE-TRAVELS`'s control arm.
3. ⛔ **`entitysdk`'s blob share derives a grant that can never match, and the test written to
   stop over-granting locked in under-granting.** `ShareGrants(BlobTarget(h))`
   (`entitysdk/share.go:424`) sets `resources: ["system/content/<hash>"]`. core-go's
   `system/content:get` requires the resource to target the **namespace path**, the hash being a
   parameter (`ext/content/handler.go:180`, `:173`), and a bare resource pattern is an exact match
   with no bare-prefix self-match (`core/capability/check.go:989`). So the grant matches no
   request and every SDK-minted blob share refuses cross-peer. **Zero production call sites** —
   `shellcmd/share_op.go:42` uses the policy table instead — which is why nothing caught it; the
   second zero-call-site exported API found wrong in two days, after `publish.Opts.References`.
   `share_test.go:362` asserts the shape and never dispatches, and the file's own
   `ValidateShareGrants` comment warns that local tests collapse granter/grantee. **Read-measured,
   not executed: fixture first**, then the fix (namespace-path resource, or a documented refusal
   if a per-blob grant is not expressible). Reported in `ROUTING-2026-12-10-i-…` §2.
3a. **Publish one repository for `entity-browser-rust` to keep and build — `A-18m-4`, asked
   2026-12-18.** CLI plus static publication over go's REPOS; they keep it live and static and
   build it under `{H}`; each side reports what it read differently. **This is REPOS's own fold
   condition** (*two independent implementations exchange a repository*) and the operator's
   *"align on the repo stuff and validate it"*. Costed as marshalling, not a build-out: core-go's
   `ext/repos` + `ext/filebundle` is 4,498 non-test lines with a Host API already one-to-one with
   the verbs (`CreateFromDir`, `CommitDir`, `SyncDir`, `Catalog`, `Log`, `ListDir`, `Head`,
   `FetchVersion`, `FileBytes`, `Lift`), and we hold `entitysdk/filebundle` (1,653 lines) and
   `publish/` (1,913). **Not blocked on them** — their keeping half is theirs and their own row 5
   says their view work is unfinished, so the two proceed in parallel. Three things to build from,
   all from `-18-m`/`-18-o`: key every build path by **`{H}`** (hex hash of the *absolute*
   versioned prefix), `repository` is the **absolute path** of the record with **no `publisher`
   field**, and `{H}` is a **filing key, never an identity** — whether two repositories are one
   project is answered by their versions.
4. **Two unaccounted widenings in the mirror road's grant set.** `workbench.SyncSenderGrants`
   (`access_policy.go:208`) grants `system/subscription` with `operations: ["*"]`, where the files
   road names `subscribe`, `unsubscribe` and says why. Worse, the comment eight lines above it
   calls the offer-prefix wildcard *"the one wildcard left in this set"* — **false, and a grant set
   is only as trustworthy as the audit that wrote its exceptions.** Narrow the operations, fix the
   comment, and add the negative arm.
5. **Three documentation corrections accepted in August 2026 and never executed — 102 days.**
   (a) `docs/architecture/DOCTRINE-CRASH-FORENSICS.md` uses a **reserved** filename and must
   become `WORKFLOW-CRASH-FORENSICS.md`, references with it. (b) `AGENTS.md`'s *"the rest are
   still owed"* is wrong — the three procedures it calls owed exist, complete, in the shared
   `METHODOLOGY.md` §7; crash forensics here is a **workflow**, opened under the Audit procedure.
   (c) This repository's own disciplines must renumber off the universal `D12`. **(c) has roughly
   doubled in cost while it sat** — the range was `D12–D24`, we kept minting against the wrong
   base, and it is now `D12–D30 → D13–D31` across a 2,135-line charter and its anti-pattern
   citations. **The two checks that govern this are warnings in a tool no `make` target here
   runs**, so they have been clean-by-absence throughout — and that is the reusable part: **a
   check nobody runs is indistinguishable from a check that passes.**
6. **A review we owe upstream of the repository-versioning convention, now at its fifth draft** —
   the oldest outstanding obligation this seat has. **It was draft 1 when we queued it, then 2,
   now 5, and we have reviewed none** — the document is revised faster than we read it, which is
   the failure, not the drafting. Two of its open questions are ours to answer
   if `vcs/` already answers them: whether a commit record keyed by a storage-format-relative
   version hash can be found by a fork on another format, and how a bundle of a subset of a
   version's paths is named. **As of 2026-12-08 this is no longer a reading task.** The same
   document is now what this project has been asked to build a first slice of — hold one
   repository version, named the way the convention names it — and the two are one act: building
   it answers both open questions from a measurement instead of from prose, which is the only
   version of the review that will not be stale again before it is read.
   ⭐ **The measurement slice is DONE, 2026-12-10** (`publish/repo_static_probe_test.go`): across
   256× more files a point read goes **2 → 4 fetches**, and listing the SAME 16-file directory
   goes **1 → 601 fetches and 1 KB → 298 KB**. Request count equals distinct-object count in every
   row, so a cache saves nothing — the number is a property of the structure, not of our client.
   Table and the four findings a second publisher will hit: `docs/outbox/ROUTING-2026-12-10-f-…`
   §4. **What is left:** read between two versions (`TrieDiff` exists; nothing has measured it),
   and P1-4's multi-prefix publish — a repository needs two disjoint subtrees and `publish.Opts`
   takes one prefix, so every byte figure above is an upper bound until that is fixed.
7. **The soak's disk floor has never been witnessed** — the only instrument here we know to be
   unproven. Needs an idle host, and now has the disk for one.
8. **No process cap on the test containers.** Accepted at `--pids-limit=4096`, **not applied — it
   appears nowhere in the `Makefile`**, so a green `test-each` says nothing about it. Applying it
   needs one full run *with the cap on*: a cap that converts a runaway into a failed run is worth
   nothing if it converts a good run into one too.
9. **The folder share is not yet written as a share record.** Cheap here, and deliberately
   partial: write the record, do **not** design the discovery half, which depends on a
   convention that is not settled upstream.
10. **One path in the catch-up pass is reasoned and not measured.** A clock-started pass reads only
   over an already-open connection, at every step, and three tests hold it — one proven by running
   it with the restriction off. Enforcement is now the kernel's, under the dispatcher, so it
   reaches a sub-dispatch at any depth with no check-then-dial race. ⚠ That run also showed
   `errors.Is` against the sentinel is **false** for a remote refusal (it arrives as a
   response-shaped 503), inverting the classifier's own comment; it now has a gate. What is **not**
   measured is **resuming a pass that stopped half way through a folder larger than one pass**: it
   must pick up at the last file it finished, and a wrong resume point would skip files silently
   and permanently. The code takes the right one; no test drives it, because the fixture needs a
   connection dropped at a moment this harness cannot yet express.
11. **Entity ids are truncated to 12–14 characters** on every surface except `info`, so a user
   cannot copy a full id out of the product. Rowed since 2026-10-02.
12. **One name for a directory of files — ✅ the agreement is DONE (2026-12-10); four further
   cases are left.** All **37** claims (13 rules, 24 identity values) are agreed by two
   implementations sharing no source — ours, and a second team's written in another language from
   the specifications alone. First run, no correction to either side. **What is left is the four
   further cases that team proposed**, each found because a deliberate corruption of their own
   code went undetected by ours — the evidence the set does not yet hold enough cases. Accepted,
   not yet built. *Full account in `docs/agents/memory/SDK-AND-STORE.md`; do not restate it here.*
13. **This project's files do not yet carry an executable bit or a symbolic link.** Under the same
   convention a file records whether it may run, and a link records its target without following
   it — so a developer's folder of code keeps its programs runnable across devices. Neither is
   carried today. One of the two blockers is below this project — the sync write into a mounted
   folder replaces the file then sets a fixed mode, clearing the bit on a write that changed
   nothing; raised where it belongs. The second is a genuine conflict rather than a bug: the
   mounted-folder road refuses symbolic links deliberately, as containment, and which way that
   goes is not this project's decision.
14. **A `doctor` warning for a fat `.soak-runs/`.** A 12 GB soak directory inside the Avalonia
   build context was unpacked by every image build — most of why a GUI build took thirty minutes.
   It is correctly gitignored and `git status` was clean throughout: **a clean working tree says
   nothing about what the build context contains.**

### The compute / programs track

**Working, and sequenced rather than stalled.** Interactive Life runs and has been driven by an
operator. What is open on it: `programs/` routes around the `concat` primitive in four places
although the kernel implements it; Axis-1 implements none of the four v3.24 compute primitives
against a 350-vector corpus; and direct manipulation (clicking a cell rather than toggling an
interface) waits on a third input device that is not ours to specify. None of it blocks a cut.

## What we are waiting on

> **"Waiting on" means the content is undecided somewhere else.** A ruling that has not yet been
> folded into spec text is **not** on this list — we build against the ruling. Putting a
> decided-but-unfolded surface here is how a self-inflicted stop gets laundered into a
> dependency.
>
> **This list is not where delivery is tracked** — who has read what is per counterpart in
> `docs/status/TRACKER-*.md`, which does not publish. Here: only what is undecided elsewhere and
> what it costs here meanwhile.

- **Nothing in this list blocks the release or a user.** Every row has an answer that works in
  this product today; what is open is whether it is the one the specification settles on.
- **The content-store reachability and reclamation contract.** Undecided upstream; the
  two-way-sync growth under *Known limitations* is the symptom a user meets. Unreferenced index
  nodes are confirmed collectable, so the contract is the question, not the mechanism.
- **One recommended publishing prefix in the registry specification is unimplementable as
  written** — a binding's signature lives outside every prefix the recommendation names, so a
  registry that follows it enumerates correctly and resolves nothing. One added sentence fixes
  it. Costs us nothing: we publish at the wider prefix, say why in the corridor's documentation,
  and have a test that names the case.
- **One published artifact's format is read two ways by two implementations** — the specification
  names an entity, another implementation writes newline-delimited text. We read both, so it
  costs us nothing now, and it is worth knowing which reading is wrong before a third
  implementation picks one.
- **A second implementation's naming values for our 13 settleable corpus cases, dated 2026-12-17.**
  Promised by packet, computed from each case's manifest rather than from our published values, with
  the disagreements listed rather than a pass count. The 24 absolute pins are *not* in that date —
  they wait on `EXTENSION-CONTENT` v3.9 landing at a kernel. Nothing of ours is blocked meanwhile.
- **Direct manipulation in the programs track** waits on an input device this product does not
  get to specify.

## Where everything else lives

| question | file |
|---|---|
| how do I work here today | `AGENTS.md` (+ `AGENTS-STANDARD.md`) — read both, in full, first |
| what would I otherwise rediscover the hard way | `docs/agents/memory/`, through its `INDEX.md` |
| what are the invariants, and what has bitten us | `docs/architecture/DISCIPLINE-CHARTER.md` |
| what does the GUI runtime actually do | `docs/architecture/MODEL-AVALONIA-RUNTIME.md` |
| where were we that week | `docs/status/HANDOFF-*`, newest first |
| what do we owe each seat | `docs/status/TRACKER-<seat>.md` |
| has this bitten us before | `docs/archive/status-log/`, through its `INDEX.md` — 181 entries, searched not read |
