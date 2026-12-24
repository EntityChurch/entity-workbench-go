# entity-workbench-go — status

_Updated: 2026-12-10 · **this release: 0.11.0** (breaking; prepared 2026-12-04) · previous release: 0.10.0 (2026-09-20) · working branch: `dev` (ahead of `master`, which is the normal state)_

> **This file is bounded, and the bound is the point.** It answers four questions and nothing
> else: *what is this · what does it measure at today · what is open · what is it waiting on.*
> **Target ≤ 400 lines.** Over that, something comes out — it does not get appended to.
>
> On 2026-12-07 this file was **12,068 lines / 855 KB**, and its own first page had to tell a
> reader where to start. Its 181 dated engineering entries are now in
> `docs/archive/status-log/`, verbatim, with an index; its undated lower half had been false for
> four months, and the preface of the snapshot beside them lists each false claim. **A session's
> account of itself goes in `docs/status/HANDOFF-*`, a durable finding goes in
> `docs/agents/memory/`, and what a counterpart owes us goes in `docs/status/TRACKER-*.md`.
> Three of the four used to end up here as well. That is what made it unreadable.**

## What this is

The Go **reference application** on the Entity Core Protocol — an opinionated worked example of
an entity-native application, **not** a conformance implementation and not a mandate. It is a
leaf in the stack: it depends on the `entity-core-go` kernel (`core` + `ext`) and nothing
depends on it.

It ships **`entity-shell`** (the primary CLI and the leading edge of feature work), an
**Avalonia/.NET desktop frontend** driven through a Go c-shared bridge, a frozen **`console`**
(tview) renderer kept as a renderer-neutrality enforcer, the **`programs/`** entity-native
programs track, and a small publishing corridor (`entity-publish` / `entity-vcs` /
`entity-fetch`). The in-tree **`entitysdk/`** is the de facto reference Go SDK, stewarded here
until it spins out.

**Maturity: 0.11.0.** It tracks `entity-core-go` release for release and breaks when the kernel
breaks. What a caller must do at each version is `CHANGELOG.md`; the public surface this is
measured against is named in `AGENTS.md`.

## Release 0.11.0 (prepared 2026-12-04)

**This tree is 0.11.0.** It builds against `entity-core-go` 0.11.0, and like that release it
**does not interoperate with peers at 0.10.0 or earlier** — upgrade both machines together.
What changed, and what a caller must do, is in `CHANGELOG.md` under `[0.11.0]`; this block
records the decisions behind it.

| step | decision | |
|---|---|---|
| public surface | the shipped binaries' verbs, flags, exit codes and `-json` output; the exported Go API of `entitysdk`; the tree and on-disk shapes this product writes for something else to read. Everything else is internal. Stated in `AGENTS.md` and the README | **drafted, not decided** — unchanged from 0.10.0 |
| breaking? | **yes**, on all three questions: four `entitysdk` methods re-signatured and one type's fields replaced; `unshare`, `revision sync` and connection behaviour changed; the wire (the kernel's protocol break) and a mounted file's record type changed. No verb, flag or `-json` field removed | **drafted, not decided** |
| number | **0.11.0** — a minor bump, because it breaks; it continues to track `entity-core-go`, as the README says | **drafted, not decided** |
| withdrawn | one directory, the superseded cross-implementation test fixture `fetch/testdata/crossimpl-rust-federation/`, replaced by `crossimpl-rust-registry-federation/`; recorded in `.release-removals` | decided — a deliberate removal |
| tag | **yes, `v0.11.0`**, created by the maintainers at the cut. No published file names it | decided |

## What the tree measures at

**Measured 2026-12-10 against the `entity-core-go` development tip (not the 0.11.0 release — the
kernel moves daily), as one tree state, not inferred from a previous run.**

> ⛔ **On 2026-12-10 this project did not compile on arrival, and the kernel it depends on moved
> again while the work was in progress.** Four separate facilities it uses were withdrawn or
> renamed upstream. None of it was caused by a change here, and all four are closed.
>
> | what moved upstream | how it reached us |
> |---|---|
> | the mode that let a background pass decline to open a connection — removed from the protocol, then **rebuilt one tier lower** the next day | the build failed; the rebuild arrived in a packet |
> | a size constant retired by the content specification | the build failed |
> | a 404 code renamed by the local-files specification, with no alias kept | ⛔ **nothing failed.** It compiled, and one behaviour quietly reverted |
> | the filter that made one read incremental — withdrawn | the build failed, and a packet had already warned us |
>
> **All four are closed, and the table above this box was measured after they were** — eleven
> suites green in one run, on the kernel as it stands this evening rather than as it stood this
> morning, because it moved twice in between. ⚠ **The machine was busy with other projects' builds
> throughout that run.** Some failures here depend on load, so a green under load is worth more
> than a green on an idle machine — and a failure under load would have needed repeating before
> anyone believed it.
>
> ⭐ **The third row is the one worth a reader's attention.** This project reads that code to answer
> *is this folder connected to a place on disk*, so the comparison stopped matching and a folder
> with no such place went back to reporting one complaint per file instead of one about the folder.
> A single test caught it, because that test checks the code and not merely that something was
> refused. **The two that broke the build were cheap; the one that compiled was not.**
>
> ⚠ **And the previous day's entry, kept because the shape recurs:** the table was 11 of 11 on
> 12-08 and was not on 12-09, also for a reason outside this repository.
> The compute specification gained a rule that code a program reads as data
> runs with no authority; the kernel implemented it; and the recursion toolkit in this project's
> SDK found its own functions by reading them back out of a peer's tree. Three tests went red with
> nothing here having changed. The toolkit now builds recursion by giving a function itself as an
> argument, which needs no stored copy, and **that is a break in a published interface this
> project ships** — the changelog's `[Unreleased]` section carries it in full.

| | |
|---|---|
| `make test-each` | **11 of 11 suites green** — `shellboot 466s · shellcmd 374s · sdk 231s · programs 158s · publish 149s · workbench 45s · shell 6s · bridge 5s · inspect 4s · shellpanel 2s · fetch 2s`. **One tree state, one kernel, run after every fix of this date and after nothing else was touched.** An earlier sweep the same day was discarded rather than quoted, because source the later suites compile was edited while it ran |
| shipped binaries | **all five build** — `entity-shell`, `entity-console`, `entity-publish`, `entity-vcs`, `entity-fetch` |
| desktop frontend | **231 of 231** headless tests (`make gui-test`), built with no layer cache |
| the kernel's 0.11.0 API moves | **cost this tree no changes** — every move its changelog names had already been absorbed |

**Clean-clone test, 2026-12-04:** a fresh clone of `dev` beside a fresh clone of
`entity-core-go` at its 0.11.0 release, with empty Go module and build caches: `make doctor`,
`make build`, `make demo` and `make lint` pass, and `make test-each` is green 11 of 11. The
desktop frontend built from that clone passes 231 of 231.

> **Two cautions on reading that green, both earned.**
> **A green sweep is a measurement with a timestamp and a kernel, not a property of this
> repository.** The sibling kernel moves daily and has moved to a *breaking* cut under us **four
> times** without warning. The third was 2026-12-09 — a green sweep on one day and three red
> tests on the next, with no change here in between. **The fourth was 2026-12-10 and it did not
> compile at all**: a facility this project had asked for, and built on two days earlier, was
> withdrawn from the specification and deleted from the kernel, and the removal's own reasoning
> was *"nothing uses this"* — true of the kernel's tree and false of ours. Re-measure at the hour
> you need the claim; do not quote this table.
> **And a green run does not prove a load-dependent race absent.** The watcher race this seat
> routed was fixed in the kernel, and our suites were green on both sides of the fix — the
> evidence is the kernel's own gate test, which fails on the old watcher. Our green proved
> nothing about it either time.

## Known limitations we ship with

- **A folder kept in two-way sync grows its store far faster than its files.** Measured: two
  peers, one folder of about a thousand small files, both sides editing — each store reached
  1.45 GB for 169 kB of file content after 257 rounds, each round slower than the last. The
  growth is in the tree index written when one side's changes are merged into the other's, not
  in the files or their version history. Nothing in 0.11.0 reclaims it. **Do not leave a busy
  two-way folder running unattended on a small disk.**
- **`-storage sqlite` without `-identity`** writes each run under a fresh identity, so nothing
  appears to persist. Use both together.
- **The first change to a shared folder after a peer restarts** arrives on the next catch-up
  pass rather than immediately; no upper bound is promised. **Pull now** forces it.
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

0. ⛔ **The folder follower's timer run dials, and the file says twice that it does not.**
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
1. ⛔ **A shipped verb named `follow` is built on a road the specification says carries no
   delete, and nothing here tests it.** `entity-shell revision follow`
   (`shellcmd/cmd_revision_follow.go`) and `entitysdk.Reconcile` (`entitysdk/reconcile.go`) both
   ride the `revision:fetch-diff → tree:merge` chain, each citing REVISION §4.4.19 as its
   authority. Arch's REVISION 3.18 draft (R-2) reclassifies that chain as a **content transport,
   not a follow**: `tree:merge` is additive, so a path the publisher deleted stays bound at the
   follower. The draft's own code column reads *"none; text and glossary only"* — **it is not
   none here**, and we said so in `docs/outbox/ROUTING-2026-12-10-h-entity-system-architecture-…`.
   ⚠ **Unproven and deliberately so.** A grep for delete / unbind / removal across both files
   returns nothing on this road, which establishes that the question is untested, not that the
   bug is real. **Fixture first** — publisher deletes a path, follower runs `revision follow`,
   assert the path is unbound — and the same fixture is `REV-DELETE-TRAVELS`'s control arm, so it
   is owed to the conformance set either way. Same shape as item 0: documented, believed,
   never measured.
2. ⛔ **`entitysdk`'s blob share derives a grant that can never match, and the test written to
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
3. **Two unaccounted widenings in the mirror road's grant set.** `workbench.SyncSenderGrants`
   (`access_policy.go:208`) grants `system/subscription` with `operations: ["*"]`, where the files
   road names `subscribe`, `unsubscribe` and says why. Worse, the comment eight lines above it
   calls the offer-prefix wildcard *"the one wildcard left in this set"* — **false, and a grant set
   is only as trustworthy as the audit that wrote its exceptions.** Narrow the operations, fix the
   comment, and add the negative arm.
4. **Three documentation corrections accepted in August 2026 and never executed — 102 days.**
   (a) `docs/architecture/DOCTRINE-CRASH-FORENSICS.md` uses a **reserved** filename and must
   become `WORKFLOW-CRASH-FORENSICS.md`, references with it. (b) `AGENTS.md`'s *"the rest are
   still owed"* is wrong — the three procedures it calls owed exist, complete, in the shared
   `METHODOLOGY.md` §7; crash forensics here is a **workflow**, opened under the Audit procedure.
   (c) This repository's own disciplines must renumber off the universal `D12`. **(c) has roughly
   doubled in cost while it sat** — the range was `D12–D24`, we kept minting against the wrong
   base, and it is now `D12–D30 → D13–D31` across a 2,135-line charter and its anti-pattern
   citations. **The two checks that govern this are warnings in a tool no `make` target here
   runs**, so they have been clean-by-absence the whole time. That is the reusable part: a check
   nobody runs is indistinguishable from a check that passes.
5. **A review we owe upstream of the repository-versioning convention, now at its fifth draft.**
   The oldest outstanding obligation this seat has. **It was draft 1 when we queued it, then 2,
   now 5, and we have reviewed none of them** — the document is being revised faster than we
   read it, which is the failure, not the drafting. Two of its open questions are ours to answer
   if `vcs/` already answers them: whether a commit record keyed by a storage-format-relative
   version hash can be found by a fork on another format, and how a bundle of a subset of a
   version's paths is named. **As of 2026-12-08 this is no longer a reading task.** The same
   document is now what this project has been asked to build a first slice of — hold one
   repository version, named the way the convention names it — and the two are one act: building
   it answers both open questions from a measurement instead of from prose, which is the only
   version of the review that will not be stale again before it is read.
   ⭐ **The measurement slice is DONE, 2026-12-10, and it answered the upstream question with a
   number.** `publish/repo_static_probe_test.go` publishes a repository as static objects with
   nothing serving them and walks it from the origin root alone; both constraints held (the
   reader shares no publisher code — it is a content store over the origin's `content/` route, so
   the kernel's own CHAMP walkers do the descent — and no per-directory index was invented). The
   table is in `docs/outbox/ROUTING-2026-12-10-f-…`. **The headline: across 256× more files a
   point read goes 2 → 4 fetches, and listing the SAME 16-file directory goes 1 → 601 fetches and
   1 KB → 298 KB.** Request count equals distinct-object count in every row, so a cache saves
   nothing and the number is a property of the structure rather than of our client. Listing a
   directory costs the whole version; the publisher's precomputed `.list` is 1 fetch at every size
   but can only answer for the *head*, never "list this directory at tag v0.1.0".
   ⚠ **A near miss worth keeping:** the first table, on a 9-file repository, reported listing at
   **1 fetch** and looked like good news. A CHAMP node fans out 32 ways, so that whole trie was
   one node and the row measured the fixture. The probe now prints the warning under its own
   table, because the number was about to be quoted on its own.
   **What is left here:** read between two versions (`TrieDiff` exists, and a browser moves
   between commits, which nothing has measured), and P1-4's multi-prefix publish — a repository
   needs two disjoint subtrees published and `publish.Opts` takes one prefix, so every byte figure
   we report today is an upper bound until that is fixed. Four findings a second publisher will
   hit are in the packet's §4. **The review this item started as is answered by the build**, which
   was the point of merging the two.
6. **The soak's disk floor has never been witnessed.** The only instrument here we know to be
   unproven. Needs an idle host, and now has the disk for one.
7. **No process cap on the test containers.** Accepted at `--pids-limit=4096`, not yet applied:
   it needs one `make test-each` run to confirm the cap does not fail a *healthy* run of eleven
   suites that run their packages in parallel. A cap that converts a runaway into a failed run
   is worth nothing if it converts a good run into one too.
8. **The folder share is not yet written as a share record.** Cheap here, and deliberately
   partial: write the record, do **not** design the discovery half, which depends on a
   convention that is not settled upstream.
9. **One path in the catch-up pass is reasoned and not measured.** A pass started by a clock
   reads only over a connection already open, before the pass and at each step of it, and three
   tests hold it, one of them proven by running it with the restriction switched off. **Who
   guarantees it changed twice on 2026-12-10**: a specification requirement for two days, then
   this product's own choice for a few hours, and now the kernel's again as go's SDK-tier option —
   so it is enforced *under* the dispatcher, reaches a sub-dispatch at any depth, and has no
   check-then-dial race. Measured by disabling our own half and watching the gate stay green with
   its falsifier arm still clean. ⚠ That run also showed `errors.Is` against the sentinel is
   **false** for a remote refusal (it arrives as a response-shaped 503), which inverted what the
   classifier's own comment claimed; it now has a gate. What is not measured is **resuming a pass that stopped
   half way through a folder larger than a single pass covers**: it must pick up at the last file
   it finished, and taking the wrong resume point would skip files silently and permanently.
   The code takes the right one; no test drives it, because the fixture needs a connection
   dropped at a precise moment this harness cannot yet express. Named here rather than left to be
   discovered.
10. **Entity ids are truncated to 12–14 characters** on every surface except `info`, so a user
   cannot copy a full id out of the product. Rowed since 2026-10-02.
11. **One name for a directory of files, agreed by a second implementation before anything rests
   on it — ✅ the agreement is DONE; what is left is four more cases and the records that rest on
   it.** A convention settled on 2026-12-08 gives one model for a file wherever it appears — a
   person's folder, a repository's version, a build's input and output, an application's payload —
   and derives one name for any set of them. **Four separate agreement checks in the build work
   now reduce to that one name**: two implementations naming one directory, two builders naming
   one output, two runners naming one result, a folder and the repository it holds being the same
   files. **It is also the one part that cannot be corrected later** — a rebuilt reader costs a
   release, a changed name invalidates every record that cited it. So the work here is sequenced
   deliberately: the naming function first, on its own, with a fixture set published in a form
   another language's implementation can consume; then the records that rest on it. Two findings
   have been raised against the convention first, both from this tree's own code: a file's
   chunking is inside its name and nothing checks that two writers chose the same chunking, and
   the check that was meant to prove the naming works across storage formats cannot be run by any
   implementation in a single process.
   **The naming function and the fixture set are now built here** — the function computes a name
   from a set of files and nothing else, refuses the malformed sets the convention says to refuse,
   and refuses outright rather than guessing when it cannot compute a name two parties would
   agree on. The fixture set is published as a plain document any language can read, and it
   carries no answers: each implementation computes every case from the case's description alone,
   and a case counts as agreed only when two of them match independently.
   **✅ This is DONE as of 2026-12-10, and it is the one item on this list that closed rather than
   moved.** All **37** of its claims — the 13 rules and the 24 identity values — are agreed by two
   implementations that share no source: this project's, and a second team's written in a
   different language directly from the specifications. **First run, no correction to either
   side, nothing left pending.** Four of the 24 are confirmed a third way, against the kernel
   cohort's own published values for the same inputs.
   The thing it had been waiting on was a change to a file's stored form, which has now landed;
   every identity moved exactly once, as designed, so nothing in the set was computed twice.
   **What the wait bought is worth recording: a set of values that never needs recomputing**, in
   the one part of this design that cannot be corrected later.
   ⚠ **What this does and does not establish.** 37 cases agreed is two implementations agreeing on
   the cases the set *contains*. The second team has since proposed four more, each found because
   a deliberate corruption of their own code stayed undetected by ours — which is the evidence
   that it does not yet contain enough of them. Those four are accepted and not yet built.
   ⭐ **And they found a real defect in our comparison tool while doing this**, which is the better
   half of having a second implementation: a side whose computation *errored* was read as a side
   that had merely not run yet, so a crashed run finished by reporting that everything comparable
   agreed. Fixed, with both halves of the distinction measured — a side still waiting is still
   not a failure, because waiting is a state this set is designed to sit in.
   **One of the two findings above is half closed.** The check that was meant to prove the naming
   works across storage formats could not be run by any implementation in a single process,
   because the tool that builds the index a name is computed over always built it in the format
   the running process happens to use. That tool now takes the format, so the name is computed in
   the one the convention pins it to whatever the process's own is — including, usefully, inside
   the parts of the index the build creates along the way rather than only the ones it writes
   directly. What is **not** fixed is the leaves: a peer whose own storage format differs still
   cannot name a non-empty set of files, because each file's identity, and the identities of its
   pieces, are its own and converting them needs the bytes rather than a re-encode. It refuses and
   says that, rather than answering in the wrong format.
   **The half that waited on a storage change elsewhere is now closed** — see the top of this
   item. A file's stored form gained its field, every identity moved once, and the twenty-four
   fixtures that pin an identity are answered and agreed. The discovery that survived the wait and
   is worth keeping: the convention's *rules* never needed it. A rule like *marking a file
   executable changes the name* compares two cases that move together, so it was settleable — and
   was settled — before either implementation agreed on a single identity.
   **One constraint on the fixture set is now measured rather than assumed:** no case in it may be
   produced by scanning a whole peer. A publication that commits to everything a peer holds also
   commits to the peer's own start-up records, and those are stamped with the clock — so the same
   inputs give a different answer on every run. Pinning the content, the keys and the publication
   time is not enough, because none of them pins the peer. A name for a set of files is a plain
   function of those files and needs no peer at all, so the fixture set itself is unaffected; what
   this rules out is cutting any of its values the convenient way.
12. **This project's files do not yet carry an executable bit or a symbolic link.** Under the same
   convention a file records whether it may run, and a link records its target without following
   it — so a developer's folder of code keeps its programs runnable across devices. Neither is
   carried today, and one of the two blockers is below this project: the sync write into a mounted
   folder replaces the file and then sets a fixed mode, which would clear the bit on a write that
   changed nothing. Raised where it belongs. The second is a genuine conflict rather than a bug —
   the mounted-folder road refuses symbolic links deliberately, as containment — and which way
   that goes is not this project's decision.
13. **A `doctor` warning for a fat `.soak-runs/`.** A 12 GB soak directory sat inside the
   Avalonia build context and every image build was unpacking it, which is most of why a GUI
   build took thirty minutes. **`.soak-runs/` is correctly gitignored and `git status` was clean
   the entire time** — a clean working tree says nothing about what the build context contains.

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
> **This list is not where delivery is tracked.** Who has read what, in either direction, is
> recorded per counterpart in `docs/status/TRACKER-*.md`, which does not publish. This file
> carries only the part a reader of *this* project needs: what is undecided elsewhere, and what
> it costs here meanwhile.

- **Nothing in this list blocks the release, and nothing in it blocks a user.** Every row has an
  answer that works in this product today; what is open is whether that answer is the one the
  specification will settle on.
- **The content-store reachability and reclamation contract.** Undecided upstream, and the
  two-way-sync growth under *Known limitations* is the symptom a user actually meets. Unreferenced
  index nodes have been confirmed collectable, so the contract is the remaining question, not the
  mechanism.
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
