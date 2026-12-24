# entity-workbench-go — status

_Updated: 2026-12-08 · **this release: 0.11.0** (breaking; prepared 2026-12-04) · previous release: 0.10.0 (2026-09-20) · working branch: `dev` (ahead of `master`, which is the normal state)_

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

**Measured 2026-12-09 against the `entity-core-go` development tip (not the 0.11.0 release — the
kernel moves daily), as one tree state, not inferred from a previous run.**

> ⛔ **This table was 11 of 11 yesterday and it was not that this morning, for a reason outside
> this repository.** The compute specification gained a rule that code a program reads as data
> runs with no authority; the kernel implemented it; and the recursion toolkit in this project's
> SDK found its own functions by reading them back out of a peer's tree. Three tests went red with
> nothing here having changed. The toolkit now builds recursion by giving a function itself as an
> argument, which needs no stored copy, and **that is a break in a published interface this
> project ships** — the changelog's `[Unreleased]` section carries it in full.

| | |
|---|---|
| `make test-each` | **11 of 11 suites green** — `shellboot 466s · shellcmd 375s · sdk 287s → re-run ok 237s after the fix · programs 204s · publish 144s · workbench 44s · shell 9s · bridge 5s · inspect 4s · shellpanel 2s · fetch 2s`. The sweep of this date found `sdk` red, named the three tests, and the row above is after the fix |
| shipped binaries | **all five build** — `entity-shell`, `entity-console`, `entity-publish`, `entity-vcs`, `entity-fetch` |
| desktop frontend | **231 of 231** headless tests (`make gui-test`), built with no layer cache |
| the kernel's 0.11.0 API moves | **cost this tree no changes** — every move its changelog names had already been absorbed |

**Clean-clone test, 2026-12-04:** a fresh clone of `dev` beside a fresh clone of
`entity-core-go` at its 0.11.0 release, with empty Go module and build caches: `make doctor`,
`make build`, `make demo` and `make lint` pass, and `make test-each` is green 11 of 11. The
desktop frontend built from that clone passes 231 of 231.

> **Two cautions on reading that green, both earned.**
> **A green sweep is a measurement with a timestamp and a kernel, not a property of this
> repository.** The sibling kernel moves daily and has moved to a *breaking* cut under us **three
> times** without warning — the third was 2026-12-09, and it is the one recorded above: a green
> sweep on one day and three red tests on the next, with no change here in between. Re-measure at
> the hour you need the claim; do not quote this table.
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
- **A mechanism is unexplained, not closed.** One red run showed a peer's handler still being
  reached after `Close`. The drain that would prevent it was already in place and verifiably
  ordered correctly when that run went red, so the kernel's explanation does not cover it. One
  witness, no stack, not reproduced — recorded rather than filed as a defect.

## What is open

**Ordered. Everything here is ours; nothing in this section is blocked on anybody else.**

1. **Three documentation corrections accepted in August 2026 and never executed — 102 days.**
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
2. **A review we owe upstream of the repository-versioning convention, now at its fifth draft.**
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
3. **The soak's disk floor has never been witnessed.** The only instrument here we know to be
   unproven. Needs an idle host, and now has the disk for one.
4. **No process cap on the test containers.** Accepted at `--pids-limit=4096`, not yet applied:
   it needs one `make test-each` run to confirm the cap does not fail a *healthy* run of eleven
   suites that run their packages in parallel. A cap that converts a runaway into a failed run
   is worth nothing if it converts a good run into one too.
5. **The folder share is not yet written as a share record.** Cheap here, and deliberately
   partial: write the record, do **not** design the discovery half, which depends on a
   convention that is not settled upstream.
6. **One path in the catch-up pass is reasoned and not measured.** The requirement it belongs to
   is closed — a pass started by a clock now reads only over a connection already open, part way
   through a pass as well as before one, and three tests hold it, one of them proven by running
   it with the restriction switched off. What is not measured is **resuming a pass that stopped
   half way through a folder larger than a single pass covers**: it must pick up at the last file
   it finished, and taking the wrong resume point would skip files silently and permanently.
   The code takes the right one; no test drives it, because the fixture needs a connection
   dropped at a precise moment this harness cannot yet express. Named here rather than left to be
   discovered.
7. **Entity ids are truncated to 12–14 characters** on every surface except `info`, so a user
   cannot copy a full id out of the product. Rowed since 2026-10-02.
8. **One name for a directory of files, agreed by a second implementation before anything rests
   on it.** A convention settled on 2026-12-08 gives one model for a file wherever it appears — a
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
   and a case counts as agreed only when two of them match independently. Thirteen of its claims
   compute and hold on our side and are waiting on a second implementation's results.
   **That wait now has no date, and the distinction it turns on is worth stating plainly: those
   thirteen are not "probably right".** The tool that reconciles two sides can mark nothing agreed
   from one file, deliberately — a program that produced both sides would be one instrument
   measuring itself. So *agreed* is a state this fixture set cannot reach for any case until a
   second implementation runs it, and the implementation we asked has it queued behind a large
   refactor with no date. We have asked for one, or for a no. What makes a late answer survivable
   is in the next paragraph: the half that waits on a storage change is **not** the half a second
   implementation would settle today.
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
   **What is still open is the half that waits on a storage change elsewhere.** A file's stored
   form is about to gain a field, which moves every file's identity exactly once; the fixture set
   is meant to be computed in the new form so nothing in it is computed twice, and that form has
   not landed yet. So the twenty-four fixtures that pin an identity are deliberately unanswered
   and say why. The useful discovery is that the convention's *rules* do not wait for it: a rule
   like *marking a file executable changes the name* compares two cases that move together, so it
   can be settled now, without either implementation agreeing on a single identity first.
   **One constraint on the fixture set is now measured rather than assumed:** no case in it may be
   produced by scanning a whole peer. A publication that commits to everything a peer holds also
   commits to the peer's own start-up records, and those are stamped with the clock — so the same
   inputs give a different answer on every run. Pinning the content, the keys and the publication
   time is not enough, because none of them pins the peer. A name for a set of files is a plain
   function of those files and needs no peer at all, so the fixture set itself is unaffected; what
   this rules out is cutting any of its values the convenient way.
9. **This project's files do not yet carry an executable bit or a symbolic link.** Under the same
   convention a file records whether it may run, and a link records its target without following
   it — so a developer's folder of code keeps its programs runnable across devices. Neither is
   carried today, and one of the two blockers is below this project: the sync write into a mounted
   folder replaces the file and then sets a fixed mode, which would clear the bit on a write that
   changed nothing. Raised where it belongs. The second is a genuine conflict rather than a bug —
   the mounted-folder road refuses symbolic links deliberately, as containment — and which way
   that goes is not this project's decision.
10. **A `doctor` warning for a fat `.soak-runs/`.** A 12 GB soak directory sat inside the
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
