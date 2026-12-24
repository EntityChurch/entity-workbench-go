# Cross-repo routing

Delivery versus intention, the counterpart trackers, packet form, marking which sentences are measured, and pricing work against the substrate rather than our own tree.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- ⛔⭐ **WE SENT A CORRECTION AGAINST A DOCUMENT THAT DOES NOT EXIST, AND THE FINDING INSIDE IT WAS
  RIGHT — 2026-12-09/10.** Our `-09-a` to arch said
  *"`EXPLORATION-STAGE-0-FLOOR-AND-GENOME-BOOTSTRAP.md` §4 gate 1's tentative answer is superseded
  by your own §4.8"*. Arch could not find the file in their tree, ours, meta's, papers',
  entity-apps' or the core repo, nor the legacy archive, and opened **B-504** asking us for the
  path. **There is no such document.** A search of all 25 repos for `STAGE-0`,
  `GENOME-BOOTSTRAP`, *"genome bootstrap"* and `EXPLORATION-*STAGE-0*` finds only our own derived
  references — and no exploration in arch's tree contains the string *"gate 1"*.
  **Where it came from:** an internal coordination repository's own workstream planning notes
  name the filename, the gate numbering, and *"workbench validated gates 1 and 3"*. A session read
  that planning line, inferred the document was arch's because the content is architectural, and
  cited it as though it had been opened.
  - ⭐ **The lesson is not "cite carefully" — it is that the FINDING and the CITATION were
    independent, and the citation was pure cost.** *"COMPUTE 3.41 §4.8 gives a tree-read
    expression no authority and an empty scope, so mutual reference is scope-mediated and
    build-order independence went with the tree read"* is true on §4.8 and our own
    `TestMutualRecursion_TreeMediatedIsRefused` alone. **The packet would have been more useful
    with the citation simply absent.** Instead it sent two seats searching, and had arch accepted
    it and gone looking for a §4 to edit, it would have cost them a session too.
  - ⛔ **A bare filename is not a citation.** `AGENTS-STANDARD` says pin to
    `(symbol, path, commit)` and *prove a negative before you claim it*; we did neither, and we
    asserted what the absent document's §4 **concluded**. ⇒ **Before attributing a position to
    another seat's document, open it.** If you cannot, attribute the position to the text you
    actually read — including *"meta's `WORKSTREAMS.md` says …"*, which is both true and
    checkable.
  - ⚠ **Withdraw the citation, keep the finding, and say which you are doing.** Our `-10-c`
    retracts `A-09a-1` as a citation while restating the substance, so arch closes B-504 as *not
    theirs* rather than hunting a file forever.

- ⛔⭐ **A watermark is a DATE and a packet is a FILE, and the gap between those two sentences has
  now cost three near-misses in two days — so it is a script, not a rule.** `AGENTS-STANDARD`
  states it (*"`on or after`, and enumerate that day's files one by one"*), and it was missed anyway
  by three consecutive sessions that each believed they had scanned. 2026-11-27: arch's outbox held
  **seven** more than our line recorded. 2026-11-28: `entity-browser-rust` held **four** for our
  **one** — two of them addressed to us, **and one of those withdrew the run spec the other had
  sent us**, so trusting the date would have spent a session building a chain its author had
  retracted; the same pass found arch **five** behind and `entity-core-go` **two**. ⇒
  **`tools/outbox-scan.py`, run at session start.** It reads each tracker's watermark, globs **both**
  outbox homes in the counterpart's tree, lists every packet dated **on or after** it and flags the
  ones naming us. It exits non-zero only for the states that *read as clean and are not*: an
  unparseable watermark, an unreachable tree, a counterpart with neither outbox home. ⭐ **It paid on
  its first run**, surfacing a packet that had landed mid-session reporting two defects at our seat
  — one we would not have looked for again. ⚠ **It cannot say what you have READ**, only what
  exists; reconciling against the tracker is still the session's job. *The reason a prose rule kept
  failing is that it asks you to remember to be suspicious at exactly the moment everything looks
  finished.*
- ⚠ **An ask id keyed to `<date>-<letter>` collides across repos the same way a packet id does, and
  the rule does not currently say so.** On 2026-11-28 `entity-browser-rust` minted `W-28b-1`/`-2`/
  `-3` as asks **to us** while we minted `W-28b-1` as an ask **to arch** — both repos produced a
  `-28-b` in the same hours. Neither is wrong and **neither is renumbered** (ids are stable). ⇒
  **Cite an ask by the tracker it lives in, or by the full packet stem.** The packet-id rule
  (*"`<date>-<letter>` is unique to one repository on one day, which is not unique"*) generalizes to
  ask ids, and the only cheap fix is the citation habit, not a numbering scheme.
- **The outbox scan answers *what have they sent me?*, which is NOT *what are they building?* — and
  for a counterpart you share a gate with, the second question is the one that matters.** The
  watermark protocol (`AGENTS-STANDARD`) is keyed to `docs/outbox/`, and it works: on 2026-11-27
  `entity-browser-rust`'s outbox held one packet all day and we read it, correctly, twice. **In the
  same day they landed a design document and seven build slices that moved the shape of the
  increment we share with them** — their headless peer went from *not running the folder loop* to
  *keeping a folder across a `SIGKILL`, with the window closed* — and **none of it was in a packet,
  nor should it have been.** No seat routes a packet per slice. Our picture of them came from their
  own checkpoint, written hours before the slices landed and superseded by them, and it put a false
  row on our tracker (*"`B-200` ①–③ are not built"* — fixed the previous day) that was **our stated
  reason for not raising the joint run.** ⇒ **For a counterpart you share a gate or an increment
  with, scan their `docs/plans/` and `docs/status/` as well as their outbox, and record the tip you
  scanned at.** The tell that you need this is structural, not behavioural: *the two of you are named
  in the same gate.* **A checkpoint is a snapshot and ages like one** — prefer their backlog row or
  their code, which is what we measured to find the error. `AUDIT-2026-11-27-b`.
- **An artifact that exists only in your working tree does not exist.** Commit and push before the
  session that produced it ends, and cite the hash. We once had a specification revision folded
  upstream — and implemented elsewhere — on the strength of a document that was in no commit in any
  repo, so the provenance chain for a normative change terminated in one machine's working
  directory. We had written that exact rule *outward* hours earlier and could not see it pointed at
  ourselves.
- **Delivery is a fact; addressing something is an intention.** Before carrying a *"waiting on
  them"* row forward, establish the other side actually has it. Search for the **subject**, not the
  filename — people cite your commits and your claims, never your file paths, so a filename miss
  means nothing. One row here sat blocked for 24 days on a document that had never arrived.
  **And ARCHIVING is not delivering** — the corollary, earned 2026-09-09. We fixed a publisher
  defect, wrote the result packet, filed it in `reviews/archive/` as done, and never sent it; three
  weeks later arch's board still carried a **⛔ blocker against us for the defect it reports as
  fixed**, source-read at a commit that predates the fix by hours. Archive on **delivery plus
  reply**, never on our own side of the work being finished.
  **THIS RULE HAS A RECEIVING DIRECTION AND WE HAD ONLY EVER POINTED IT OUTWARD** (AP102,
  2026-09-13). Every instance above is a packet of *ours* that never reached *them*. On 2026-09-12
  `entity-browser-rust` routed us three, and the next day **none of the three was in this tree** —
  measured, `grep -rl` over all of `docs/` for the three stems, zero hits — including the one
  carrying a joint fixture **built, routed, and waiting on the seat that had accepted the producer
  role.** The symptom was work not happening, on our side, with every gate green; nothing was
  broken, because a missing packet is a *discovery you have not made yet*, which is the one
  category a green tree cannot report on. **Reconcile against the counterpart's TRACKER on a
  schedule you keep, not when you happen to be writing to them.** The tell is their
  *last reconciled* line being newer than yours — theirs read our tip that morning, ours was three
  days stale — and the structural cost is that *a party that reads more often than it is read
  becomes the only one who knows the state.*
  ⛔ **AND THE BACKLOG THIS RULE PRODUCES HAS ITS OWN COST, WHICH LANDS ON SOMEBODY ELSE** (2026-09-17,
  and it is the third direction). Every instance above is about a packet not arriving. The one this
  file had never written down is what happens when the whole backlog arrives **at once**: fourteen
  rows on `TRACKER-entity-core-go.md` sat at delivery *"not established"* for weeks — several filed
  in August — and were reconciled to that seat in a **single 22-row tranche immediately before a
  release cut**. They worked all of it, and worked it well; that is not the point. **We chose the
  moment, and we chose it by not choosing it for two months.** A tranche is not a neutral way to
  deliver a backlog — it is a scheduling decision imposed on a seat that had no say in it, at the
  one time of the cycle when their cost of interruption is highest.
  Two rules. **A row worth filing is worth routing the week it is filed** — the batch is the defect,
  not the rows, and a row routed on the day it is found is a cheap question while fifteen routed
  together are an audit. **And a counterpart in a release freeze gets NOTHING that does not block
  you now** — check their `STATUS.md` for release mode before opening a packet, hold what can wait,
  and say in the row that it is *held under their freeze*, which is a recorded decision rather than
  a thing you forgot. `TRACKER-entity-core-go.md` row 23 is the worked example: measured, falsifier
  ready, deliberately unsent.
- **There are exactly three counterpart seats, and each has ONE tracker at a PREDICTABLE PATH:
  `docs/status/TRACKER-<counterpart-repo>.md`** — `TRACKER-entity-core-go.md` (upstream substrate:
  a defect in an implementation of something already decided), `TRACKER-entity-system-architecture.md`
  (the specs: anything whose answer is a sentence in a document),
  `TRACKER-entity-browser-rust.md` (the peer application tier: shared shapes and interop, where
  neither side can rule anything). The path and the four sections — *Open — asks · Corrections we
  owe them · Filed, nothing owed back to us · Closed* — are the **ecosystem-wide** convention from
  arch's `SEAT-CLEANUP-INSTRUCTIONS-2026-09-09`, adopted 2026-09-09; ours started in
  `reviews/` and moved. **Other seats reconcile against the tracker, not against the directory**,
  so a packet that is not on one does not exist: the `localfiles.Handler.Load` packet was written,
  was missing from the index, and read as unwritten from two directions at once — including from
  arch, who had opened a row offering to carry it for us.
  Four rules carry the weight. **Stable ids, never renumbered** (a closed ask keeps its id).
  **An ask is ONE SENTENCE naming what must be decided**, not a summary — the packet carries the
  detail. **"Filed, nothing owed back to us" is a real section and most documents belong in it**;
  counting a for-information review as an open ask is how one seat's private notes were read as a
  44-item inbox when the true number was eleven. **Say what state delivery is in** — *filed* ≠
  *routed* ≠ *answered*, default *not established*.
  ⭐ **EACH TRACKER CARRIES A WATERMARK, AND IT IS A DIFFERENT CLAIM FROM "RECONCILED"** (adopted
  2026-09-17): `_Last read <counterpart>'s outbox through <date>, at <branch> @ <sha>._` Fetch,
  list their `docs/outbox/` for a filename dated after the line, read the header, act or ignore,
  then move the line and record the tip you scanned at. **Reconciling happens when you happen to
  be writing to them; the watermark is a claim about a PERIOD, and only the second one has an
  answer to *"what have I not seen?"*** Measured on its first run: it found
  `entity-browser-rust`'s `ROUTING-2026-09-17-c-…-OUR-HALF-OF-FEED-12-IS-CUT-…`, addressed to us,
  in no form in this tree, **one day after our own tracker said nothing inbound was missing —
  which was true when written.**
  Two rules keep it from becoming a control that lies. **Go by the date in the FILENAME, never
  file mtime**, and say whether you fetched: an unpulled checkout lists nothing new and is
  indistinguishable from a clean scan, after which the watermark advances *past* packets nobody
  saw — a permanent miss, not a late one. (From this tree another repo's git is read-only, so
  *scanned at the tip on disk* is the honest wording and it is weaker than *at their published
  tip*.) **And if you cannot reach a counterpart's tree, write that down** — *could not look* is
  not *nothing to see*, and an omitted row reads as clean.
  ⭐ **Scan the DIRECTORY BY DATE; do not grep for our own name.** Arch's
  `ROUTING-2026-09-17-c-…` has a `To:` naming only `entity-browser-rust` while its **filename**
  names both seats — so a recipient-by-header grep misses it and a recipient-by-filename grep
  finds it. Either grep is defeated by how the sender happened to spell you, and `cc:` is
  invisible to both.
  **The split that is easy to get wrong is core-go vs arch**, and the error runs one way: filing
  an implementation bug about behaviour a spec already decided. Grep
  `../entity-system-architecture/docs/proposals/` — **including `implemented/`** — before deciding
  a gate is a defect.
- ⛔⭐ **THE OUTBOX SCAN IS A SESSION-**START** OBLIGATION, AND `cc:` DOES NOT MEAN *SKIP* — 2026-11-25,
  and the first half is the sixth instance in six sessions.** Our `TRACKER-entity-core-go.md` line
  recorded 11-25 as `-a`…`-f`; by the next session the same day held **`-a`…`-q` — eleven more, three
  addressed to us.** The arch tracker was wrong the same way (11-24 recorded as three files, `-a`…`-e`
  present, and `-24-e` addressed to us and unread). **Every remedy this file already carries was
  working** — *on or after*, *to the highest letter present*, *re-enumerate the watermark's own day*,
  *re-enumerate before you write the handoff*. ⇒ **The gap was never the wording, it was the
  POSITION: the scan kept running near the end of a session, and a counterpart in an endgame
  publishes after it.** The form that survives: **re-enumerate the watermark's own day as the first
  act of the session, before reading a single packet** — the day you last scanned is the day most
  likely to have grown — and scan again before the handoff. Two scans, not one.
  ⭐ **And the half that is new: `AGENTS-STANDARD` says `cc:` means *you are not on the hook*, which
  is true of OBLIGATIONS and false of CONSEQUENCES.** The packet that changed our roadmap that day
  was `To: entity-system-architecture`, `cc:` us: core-go's proposal to move the byte leg — one of
  the four elements of keeping a folder current — **out of our process entirely**, asking us only
  *tell us if this would not work for you*. Nothing was owed and everything was at stake.
  ⇒ **Read every `cc:` packet whose SUBJECT is something you build, and never rank the reading list
  by the `To:` line.** A seat's `To:` tells you who must answer; it tells you nothing about who is
  affected.

- ⛔⭐ **THE PACKET THAT CHANGED OUR ROADMAP NAMED US IN NO FIELD AT ALL — 2026-11-26, and it is
  the third instance and the end of the `cc:` rule's usefulness as a reading filter.** The entry
  above says *read every `cc:` packet whose subject is something you build*. That was already too
  narrow. `entity-core-go`'s `ROUTING-2026-11-26-a-entity-system-architecture-file-sync-the-redraw-does-not-hold-justify-eight-points-or-take-go-s-counter-design`
  is `To:` arch, `cc:` **nobody** — and it is the packet that withdrew the design we had reviewed
  that morning and left **our own loop as the specification** (FILES Amendment 10). In the same
  window arch published seven packets, three to us, **two of which it then withdrew itself**: the
  follow moved DATA-EXCHANGE → `system/replica` → *the hosts' existing loop is the rule*, inside
  one day. ⇒ **Rank the reading list by SUBJECT and nothing else.** For a live cross-seat design,
  read every packet at every seat touching it, whatever the header says — the `To:` line tells you
  who must answer and is silent about who is affected, and `cc:` is silent about both.
  ⚠ **And the second half, which is about timing rather than addressing: a design under active
  negotiation can be withdrawn twice between two of our sessions.** Had we built against `-25-v`
  (the morning's ruling) or `-26-c` (the afternoon's), we would have implemented two superseded
  designs in one day; the replica proposal was in arch's `proposals/superseded/` before we read
  it. ⇒ **Before building to a packet's ruling, re-scan the ruling seat for anything newer that
  cites it** — the session-start scan establishes what arrived, and this is a second, narrower
  question: *is the thing I am about to build still the current answer?* Checking which
  `proposals/` subdirectory a draft sits in answers it in one command.

- ⛔⭐ **`../meta-tools/inbox` LISTS `To:` AND NOT `cc:`, SO THE TOOL THAT REPLACED THE SCAN
  RE-CREATES THE EXACT FAILURE THE TWO ENTRIES ABOVE RECORD — 2026-12-07, fourth instance.**
  Mid-session, writing our review of browser-rust's exchange model, `inbox` said **"Nothing new"**.
  It was right about its own question and wrong about ours: arch had published
  `ROUTING-2026-12-07-j-entity-browser-rust-THE-MODEL-REVIEWED-MODE-IS-INTENT-TIMES-AUTHORITY-…`
  hours earlier — `To:` browser-rust, `cc:` us — **ruling on the very document we were reviewing**,
  landing FILES Amendment 13, and citing three of our files by name at our own tip as the built
  instance of the rule. It was found by reading **arch's git log**, not by any inbox view.
  Had we sent without it we would have presented as new findings two things arch had already ruled,
  and credited to us. ⇒ **`inbox` answers *what am I on the hook for*, which is not *what has been
  decided about my subject*.** The remedies: **`inbox --all` is the enumeration** (it reported `18
  you are only cc'd on` on the same run, as a count with no listing), and for any live cross-seat
  design, **read the ruling seat's `git log --oneline --since` for the subject by name before
  answering a review request.** Arch's commit subjects state the rulings in full; one command
  surfaced all of it. ⚠ **The prose rule for this was already written twice in this file and was
  being followed** — what defeated it is that a tool reporting *"Nothing new"* reads as a completed
  check, and a completed check is the one thing that stops a session looking further. *A default
  view is a filter, and a filter that answers in the grammar of "all clear" is worse than no tool.*
  ⛔⭐ **AND IT HAPPENED AGAIN THE NEXT DAY, IN THE SESSION THAT HAD JUST WRITTEN THIS ENTRY —
  2026-12-08, fifth instance.** We ran `inbox` at session start as the entry above instructs, built
  a feature, and drafted a packet asking core-go a question **arch had already answered an hour
  earlier**: `ROUTING-2026-12-08-c-entity-browser-rust-YOU-ARE-RIGHT-19-4-IS-STEP-0-…-AND-K-82-HAS-A-HOME`,
  `To:` browser-rust, `cc:` us, ruling `K-82`'s home and declaring it **a kernel obligation at all
  three cores**. Caught only because an unrelated `--all` run — done to *write the complaint about
  this* — put the stem on screen. ⇒ **The habit is not an invocation, it is an ordering: before
  replying to any seat, list the RULING seat's outbox by date, not just the recipient's.** Three
  times now the packet that changed our reply was addressed to somebody else. ⭐ *A rule you wrote
  down yesterday and a default you are reading today are not the same mechanism, and when they
  disagree the default wins.* Routed as `MS-08c-1`, asking that unrecorded cc'd packets appear in
  the default inbox view — the classification already exists (`--all` marks them `new … (cc)`);
  only the default view declines to show it, so it is a presentation change, not new logic.
- ⛔ **A COUNTERPART'S UNMERGED WORK TURNING OUR SUITE RED IS A FACT ABOUT SCHEDULING, NEVER BY
  ITSELF A VERDICT ON WHOSE DEFECT IT IS — 2026-11-25.** We routed *"22 of the 23 `shellboot` reds
  were somebody else's uncommitted work, and from inside the sweep there is nothing to distinguish
  them from ours."* **They were ours**: four readers of ours gating on the v1.5 file-record type,
  meeting a record type core-go had correctly landed on a branch. Their branch was the messenger.
  ⇒ **Read ONE failure before attributing a count** — the discriminator was a single line in the log
  (`Scanned:1 Materialized:0 Skipped:1`), and no amount of reasoning about whose tree moved would
  have produced it.
  ⭐ **The inversion is the expensive part.** That run was the working-directory coupling doing us a
  *favour* — a full day's warning of a real incompatibility, while their branch was still unmerged
  and their notice unwritten — and we published the early warning as the problem. The coupling is
  still a hazard (a half-saved edit of theirs is still indistinguishable from a break of ours), but
  **"their work reached my build before they merged" and "their work is noise" are different
  claims, and only the first one was measured.**

- **IN A PACKET, MARK WHICH SENTENCES ARE MEASURED — an unmeasured claim in the grammar of a
  measured one is the failure mode of this whole channel** (2026-09-09, three instances in one
  day, all in documents whose subject *was* measurement). We routed a naming collision found by
  measurement — file, symbol, type tag, all real — and in the same paragraph ranked alternatives
  on the claim that one *"collides with nothing in either tree"*, **which we did not check and
  which is false**: it is `EXTENSION-TREE`'s own `get` return type (`entity? | listing`), 292
  occurrences in one sibling and 70 in ours. Hours earlier we wrote *"what we need first: a
  WebSocket listener"* into a tracker about a listener **this repo has shipped, wired and gated**
  since before the row was written. The reader cannot tell the two voices apart, and neither can
  the next session.
  Two rules. **The party that MOVES a claim owns re-checking it, however short the move** — arch
  moved ours one document and it failed there; that is the check that caught it, and it is the one
  to run on anything inherited. **And a negative claim about your OWN tree needs the same evidence
  as one about a sibling** — *"we don't have X"* feels like recall and is a search, which is why
  D20's sixth payout was scored against ourselves rather than against the kernel.
- **A new outbound packet is `docs/outbox/ROUTING-<date>-<letter>-<recipient>-<slug>.md`**, opening
  with an addressee block whose fields are each **on their own line** — `**To:**` naming
  **repositories** (never a person or a nickname; a brace list is fine), `**From:**`, `**cc:**`,
  `**Re:**` (the full stem of what it answers) and `**Tip:**` (`dev` @ sha). `To:`, `From:` and
  `Tip:` are required: **a packet whose claim cannot be re-derived is an opinion.** `cc:` means
  *you are not on the hook*: if it needs acting on, it goes in `To:`. Never reuse a letter within
  a day. **Our addressable name is `entity-workbench-go`** — this repo's directory name, and
  nothing else.
  **Acknowledged packets move to `docs/archive/outbox/`** — on delivery **plus reply**, never on
  our own side of the work being finished. Neither directory is ever declared in
  `CANONICAL-DOCS.toml`; publishing the routing corpus is the expensive mistake.
  ⚠ **This entry used to end *"the packets already in `docs/architecture/reviews/` stay exactly
  where they are — do not move or rename history"*, and that was SUPERSEDED on 2026-09-17.** The
  rule was right about its own subject — do not re-file to flush a backlog, do not churn — and it
  did not anticipate the failure that actually cost us: **a recipient could not find a packet
  addressed to them**, because packets sat mixed into several hundred status files under names
  they would not have guessed. All 79 live packets and 14 archived ones are one corpus now, moved
  with `git mv`. **The packet BODIES were not edited** — only the pointers *into* them — because a
  dated packet is a record of what was true when it was sent. *A rule against churn is not a rule
  against reorganising once, for a reason the rule did not consider.*
  **Cite a packet by its FULL stem.** `ROUTING-2026-09-06-b` names a day and a letter, which is
  unique to one repo on one day and therefore not unique — three such ids in this ecosystem
  already reach three different packets each. A packet is cited far more often than it is opened,
  so a citation the reader cannot resolve is the failure that matters.
- **When you read another repo, its git is read-only.** `git status` first, stage specific paths,
  never `git add -A` outside your own working directory.

*(Sibling repositories named in this file sit beside this one under a shared parent. A `../` path
is relative to the repo root; the `../../` form is relative to a Go module directory.)*

Task start: open the matching doctrine. Every
feature/audit ends by feeding its lessons back into the disciplines — the ratchet (*a feature
must make us stronger, not weaker*).

**Doctrines — one exists now.** `docs/architecture/DOCTRINE-CRASH-FORENSICS.md` is this
repo's first, earned on the 2026-08-21 hunt: the procedure for a crash that leaves no managed
dump, in the order that actually converges (reach before forensics; first signal before any
dump; `si_code` before `si_addr`). Open it at the *start* of any crash investigation — its
whole point is that the intuitive order wastes days.
The rest are still owed: for Feature / Audit / Foundation work, run the procedures as
`METHODOLOGY.md` §7 states them and codify the substrate-native steps here when a run surfaces
one — name the recurring cycle first, then let each step own one lever of it.

- **A "no change needed" claim about another layer or repo is a hypothesis until the
  operation has been run end to end** (D19, AP10). Reading the code path establishes what
  that path does, not what the operation does — the two claims we routed on the strength of
  a correct source reading both missed a layer underneath (a lock released before a send; a
  capability pre-check). Route the measurement, not the argument.
- **Price work against the substrate, not against our own tree** (D20). An absence in
  `entitysdk/` is evidence about `entitysdk/`, not about the system. Before estimating
  anything that names a spec obligation or protocol surface, **grep `../entity-core-go` for
  it by name** — twice on 2026-08-18 the kernel already had what we were about to plan
  (`tree.CollectNodeClosure` for the §6.5.3 closure; `core/peer` + `ext/network` for two of
  the four connectivity pieces). The error always over-estimates, so it never surfaces as a
  surprise — only as work that quietly did not happen. Every "we need to build X" line
  carries the search that established the absence.
- **Not the conformance team.** When a cross-impl wire bug surfaces during perf/feature
  work, capture `file:line` + reproducer and route it (Python encoder → Python team, spec
  ambiguity → arch, conformance test-gap → core-go) — don't extend the probe into a
  validation harness. That's core-go's `validate-peer`.
- ⛔ **A fixed defect's narrative, written at the site of its repair, reads to a stranger as
  present tense — and a counterpart will cite it back at us as a measurement.** It happened on
  2026-11-11: architecture's map told two seats that *"a delete never travels"* on our
  folder-share road, sourced to *"our own code comment already said so."* The comment
  (`shellcmd/sync_op.go:226-240`) recounts that `deleted` was missing from the subscription's
  event list and that the handler's unlink branch was therefore unreachable; **line 243 is the
  fix** (`Events: []string{"created", "updated", "deleted"}`). The quoted sentence was the
  `scripts/twopeer-sync.sh` result from *before* the repair, preserved on purpose as the
  finding's record. ⇒ Three consequences, and the third is the one that costs:
  **(a)** this tree's comment style — keep the defect so nobody reintroduces it — is right and
  is not what changes; **(b)** what changes is the **tense and the order**: state the behaviour
  as it is now *first*, then the history, so the first sentence a stranger reads is true;
  **(c)** ⚠ **when a counterpart quotes our source, re-measure before agreeing.** We nearly
  adopted their reading of our own code. `AGENTS.md`'s rule *"when a tool or a teammate tells
  you what landed in your tree, measure it in your tree before repeating the number"* applies
  to **behaviour** and not only to counts.
- ⛔⭐ **A SIBLING'S ADVERSARIAL REVIEW OF ITS OWN CODE IS A QUESTION ABOUT OURS, AND IT IS THE
  CHEAPEST REVIEW WE GET — 2026-11-26 (AP139).** `entity-browser-rust` routed **five defects in
  their own sync loop** rather than accept arch writing its shape into the specification
  (*"two hosts running one shape is a convention, not proof"*). We read it as a status report on
  their tree and answered **"not ours"** on their ③ — *every run re-reads every held byte* — on
  the strength of **our own function's comment**, which claims it decides from the store's
  *presence* of each hash directly above a loop calling `cs.Get(c)`. `Get` returns the entity;
  `Has` exists; the defect was ours, identically, and only observable on a disk-backed store.
  ⇒ **Two rules.** **(a)** When a sibling self-reports a defect, walk our own road for each item
  and answer **from the code**, before replying — the reciprocal findings are worth more than the
  acknowledgement. **(b)** The rule above (*when a counterpart tells you what landed in your
  tree, measure it*) has this direction too, and here the misleading witness was **our own
  prose**: a comment is documentation of intent, never evidence of behaviour, and a negative claim
  about our tree is a search over code.

- ⚠⭐ **A COUNTERPART'S RETRACTION IS AS TIME-CRITICAL AS THEIR FINDING, AND IT ARRIVES IN THE SHAPE
  OF ROUTINE TRAFFIC — 2026-11-27.** `entity-browser-rust`'s `-26-c` is titled *a correction; nothing
  to decide*, and what it retracts is a claim they had sent us **as measured**: *"today the desktop
  keeps folders only while its window is open"*, which their `-26-a` §4 had rested on an explicit
  *measured, not assumed*. It was read from code and never run. We had built nothing on it — luck,
  not process, because our own tracker had recorded that day as holding two packets when it held
  five, and the retraction was one of the three we had not read.
  ⇒ **Two consequences.** **(a)** A packet whose own header says nothing is owed can still be the
  most urgent thing in the scan, so **the subject ranking already in this file applies to
  corrections too** — *nothing to decide* describes the sender's obligation, never the reader's
  exposure. **(b)** ⭐ The useful half is what it says about them and therefore about us: they caught
  their own *read from code, never run* **before anybody cited it back at them.** That is the same
  error this file's AP139 entry records us making with a comment, and the cheap defence is the same
  one — when you write *measured* in a packet, name the run.

- **Our source is a published surface to every other seat, whether or not it is declared.**
  Counterparts read our `.go` files to derive what this implementation does — three of the four
  claims in architecture's 2026-11-11 read of this tree came from source comments and package
  docs, not from our status docs or packets. So a package doc that says *"declared, NOT
  implemented"* is doing cross-repo work, and a stale one misinforms a seat that has no other
  way to check. **When a gap closes, the package doc that declared it is part of the fix.**

- ⭐ **A counterpart's OUTBOX answers what they have told you; their TIP answers what they have
  done — and on a joint increment the second question is the urgent one.** 2026-11-28: the item at
  the top of our own recommended order was *watch for browser-rust's re-run of
  `crossimpl-wb-folder-dial-in`, because our fix is a hypothesis about their run until they run it.*
  Their outbox held nothing new addressed to us. **Their tip held the answer**: a commit that
  afternoon makes the gate require both spellings — the short alias and the full peer-id — and
  records it green at the tip which carried our fix, along with three more things that touch us
  (the manual versions step removed from the
  chain gate and replaced by an assertion that *our* verb turned them on; A12-1/A12-2 gated; a soak
  phase added). **No packet announced any of it**, and none was owed: a seat mid-increment commits
  far more often than it routes.
  ⇒ **When something of yours is pending a counterpart's measurement, read their tip for that
  subject by name — do not wait for a packet.** `git log --oneline --since` plus a grep for your own
  gate's name costs one command, and it is the difference between *our fix works* and *our fix is
  believed to work*. ⚠ It does **not** replace the outbox scan: the scan answers *what am I owed*,
  which their commits never state.

- **A finding you held out of a counterpart's release window can be fixed before you send it, and
  *withdrawn* must not be allowed to read as *forgotten*.** Our `findRootMapping` prefix-form
  finding was deliberately held (their freeze; it did not block us; they were `cc` on the arch
  packet that carried it). The operator then lifted the hold at arch's side and core-go fixed it the
  same day — **so the right act was to close the row as landed, not to send the ask.** The tracker
  says *it landed, not that we changed our minds*, because the two are indistinguishable from the
  other side a month later. ⇒ **And there is one thing to send instead of the ask**: the fix
  **measured at our seat**, which their own gate cannot claim.
