# Direction — files and folders: two planes with similar names, and we built one of them

**Status:** direction + measurement. Exploratory on purpose — §7 says what is established, what is a
lean, and what is open. Nothing here is settled, and the composition table in §4 is the thing to
argue with.

> **Updated 2026-11-06: the spike ran. Read §9 before §3 or §4.** The split survived and **two of
> its premises did not** — §3 named the wrong weld, and §9.3 inverts the risk it was built on. §4's
> table is three of six now, not two. The title still says we built one plane; we have since built
> a minimal version of the other, and the sentence that is now the honest summary is *we built the
> bridge, and the hub is one folder deep.*

> **INTERNAL — declared `[[living]] internal = true`, and deliberately not canonical.** It argues
> from packet identifiers, another seat's incident history and our own ask numbers, which is the
> category `docs/agents/memory/DOCS-AND-PUBLICATION.md` rule (4) says had to be rewritten out of
> every declared file. The test there is not *is this true* but *is this the reader's business.*
> **It moves to `[[doc]]` when the design settles and it is rewritten for a stranger** — which is
> also the point at which §4's table should have stopped changing.

**The question that produced it:** *have we designed our own file/folder abstraction, or is it wound
up with `DOMAIN-LOCAL-FILES` and the bridge to native filesystems?*

**The answer, measured:** it is wound up, completely. Every folder this product can express begins
with an `os.Stat` on a host directory. And the more useful half of the answer is that **the
abstraction we were missing is already specified** — arch drew the line explicitly, in a sentence
written as a warning, and we are on the wrong side of it.

---

## 1. The line arch already drew

`GUIDE-PEER-CONCERNS-AND-NAMESPACES` §4.2a names two user-content domains and then says this,
verbatim:

> ⚠ **`local/` is not this.** That is the host-disk mount reached through its own handler — *the
> machine's* files. These are entities the peer is the authority for. **Two different things with a
> similar-sounding name.**

So there are two planes, and the ecosystem's vocabulary already separates them:

| plane | path | what it is | authority |
|---|---|---|---|
| **the person's files** | `files/` (`storage/{identity}/files/` on a shared peer) | a person's own content — documents, saves, working files. Outlives any application; a second host opens the same ones | **the peer** |
| **staging** | `imports/{stamp}/` | a subgraph that arrived from elsewhere, kept separable from *I made this* until the person places it | the peer |
| **the machine's files** | `local/files/{root}/` | a host filesystem subtree, reached through the local-files handler | **the disk** |

§4.2a carries two **MUST**s on the first of these: a person's own content **is addressed under
`files/`**, not under an application namespace (*"a person's save file living under one application's
id is what this rule exists to stop"*), and an imported subgraph **lands under `imports/`**, never
directly in `files/`.

`PROPOSAL-APP-CONVENTION-APPLICATION` §1 already treats the first plane as a first-class noun —
***the person's files*: what the person keeps, in the entity system, under their own files root* —
and every app-facing request in §6 is defined against it. A mount slot is *"a standing grant over
one folder of **the person's files**"*. `files` is *"hand a file to the person"*. R8 is *"the
person's files are not part of the app"*.

**None of that is about a disk.** The disk is one way a person's files might also exist somewhere
else.

## 2. What we built — measured, not recalled

| claim | evidence |
|---|---|
| We author **no** `files/` and **no** `imports/` | `grep -rnE '"files/\|"imports/' --include=*.go` over this tree returns **zero** non-test hits |
| What we do author | `local/files/…` (the bridge) and `docs/…` (whatever prefix the operator typed) |
| A folder cannot exist without a host directory | `ShellWorkspace.Mount` opens with `os.Stat(absDir)` → `IsDir()` → `sanitizeRootName(filepath.Base(absDir))` (`shellcmd/mount_op.go:227`) |
| The target prefix has **no default and no refusal** | `mount <dir> <prefix>` takes it positionally (`shellcmd/cmd_local_files.go`); nothing steers toward `files/` or refuses an application namespace |
| A folder is not an entity in the layer a person reads | `ExplorerEntry.IsDir`: *"A folder is not an entity — it is inferred from the paths beneath it"* (`workbench/file_explorer_model.go:75`) |
| Our folder object requires both a path and a mount root | `FolderData.Path` — *"the local filesystem directory. Always ours, in both directions"*; `FolderData.Root` — *"the local-files mount root this folder is bound to"* (`workbench/desired_state.go:276`) |

So `docs/` is where a person's content lands on this host, for no reason other than that it is what
our recipes type. Under §4.2a's first MUST that is simply the wrong address, and nothing in the tree
can notice.

⚠ **One thing we do have, and it is the seed.** `MarkdownViewModel.Save()`
(`workbench/markdown_view_model.go:157`) chunks a draft through FastCDC, puts the blob in the
content store, and binds a `doc/markdown-file` at a **tree** path — and the disk is optional: *"When
a mount is bound at this path, the write is round-tripped to disk."* That is a write to the person's
files with the bridge demoted to a consequence. It is one view model, with no create-new, no folder,
and no namespace of its own.

## 3. Why the weld is structural rather than incidental

`FolderData` was built for good reasons and its header is still right: before it, *"the durable
state behind 'this peer and I share this folder' was FIVE artefacts written by five verbs and
restored by four different startup paths — and none of them was the relationship."* It carries the
intended seam, too: `Kind` *"selects the adapter that decides what an arriving change MEANS —
'files' today… the seam that lets the second kind reuse it."*

**But `Path` and `Root` sit above that seam and are not optional.** So `Kind` cannot vary
independently of a host directory, and the seam `SHARING-DIRECTION.md` §4 sketched cannot be proven
the way that document itself set out: *"build the files kind through the seam, prove the seam by
writing the second kind, then claim it."* There is no second kind, because every kind needs a disk.

## 4. The three nouns, separated — and the test of whether this is right

The decomposition this points at is that we have one object doing three jobs:

- **Folder** — a named set of named bytes at a tree prefix, with an identity, a label and a listing.
  No materialization. This is the hub, and it is `files/`.
- **Mount** — a binding of a folder to a host directory. Optional; zero, one or many. This is
  `DOMAIN-LOCAL-FILES`' entire job.
- **Share** — a binding of a folder to a peer, with direction and conflict policy. Optional.

The reason to believe the split is right is not that it is tidier. It is that **it makes
configurations expressible that are obviously meaningful and that we cannot say today**:

| configuration | what it means to a person | today |
|---|---|---|
| folder, no mount, no share | notes I keep in the system; no disk anywhere | ✅ **built 2026-11-06** — §9 |
| folder + one mount | *"sync this directory"* — today's `mount` | ✅ built |
| folder + one mount + one share | today's shared folder | ✅ built |
| folder + one share, **no mount** | two of my peers hold a folder neither materializes — the personal-cloud case | ⛔ inexpressible |
| folder + **two** mounts | one folder materialized at two places on one host | ⛔ root name is derived from the basename, so two dirs are two folders |
| folder granted to an app via a mount slot | app addresses `{slot}:/rel`, knows no path (§6.2) | ⛔ nothing in this tree grants a slot |

**Three of six as of 2026-11-06; it was two when this table was written.** Row one was the one the
spike in §9 built, and it was built the cheap way — a folder type with no `Path` and no `Root`
rather than by loosening the existing one. **The three that remain are all downstream of the SAME
change**, which §9 argues is now better specified than it was: the share record has to reference a
folder by id instead of carrying the host directory itself.

The four originally-missing rows are not exotic — the fourth is the product thesis in
`FILE-REPLICATION-LANDSCAPE.md`, and the sixth is the whole app-facing surface we built a reader
for.

⭐ **The reduction worth noticing:** under this split, `DOMAIN-LOCAL-FILES` gets *smaller* rather
than being replaced. It stops being the file model and becomes what its own placement note says it
is — a bridge extension that *"reaches out of the entity system onto a foreign technology."* The
nouns stay; they just stop living in the bridge.

## 5. The vocabulary is already portable — and this is a build, not a read

`entity-browser-rust` reported (their `ROUTING-2026-11-04-e`, cc us) that `extensions/local-files`
in `entity-core-rust` carries a **crate-level** `#![cfg(not(target_arch = "wasm32"))]`, so on wasm
even `FileData` / `DirectoryData` / `DirectoryEntryData` vanish along with the disk I/O — and that
the consequence is **five parallel file models** in a browser host, one of which they describe as
*"a second permission system."* Their own source calls their offers prefix *"the browser's answer to
the native peer's `local/files` share"* and *"what gives a hash a filename."* They were explicit
that their claim was *"a read of the imports, not a build."*

**It is a build in Go.** `ext/localfiles/types.go` is the only file in that package with no
filesystem import at all — its four are `core/ecf`, `core/entity`, `core/hash`, `cbor/v2`, and none
of those imports `os`, `io/fs`, `path/filepath` or `syscall` directly. Copied alone into a module
with only those dependencies, it compiles for:

- `linux/amd64` ✅
- `js/wasm` ✅ — the browser target
- `wasip1/wasm` ✅

That is the complete `local/files` vocabulary — eight types (`FileData`, `DirectoryData`,
`DirectoryEntryData`, `DeletedData`, `RootConfigData`, `WatcherConfigData`, `WriteRequestData`,
`WatchRequestData`) and its eight `local/files/*` type tags — with no disk under it, on three
targets. Every other file in the package imports `os`, `path/filepath` or `fsnotify`.

**So two independently-written implementations measured the same seam in two languages.** That
agreement is about *where the vocabulary separates from the materialization*, and it was reached
from opposite directions — a host with no disk, and a host that is nothing but disk.

**Re-derive it in four commands** (nothing is written to the sibling; `GOWORK=off` is required
because this tree has a `go.work` that will not resolve a stray module):

```bash
mkdir -p .agents/vocab-probe && cd .agents/vocab-probe
cp ../../../entity-core-go/ext/localfiles/types.go . && sed -i 's/^package localfiles/package vocabprobe/' types.go
printf 'module vocabprobe\n\ngo 1.25.0\n\nrequire (\n\tgithub.com/fxamacker/cbor/v2 v2.9.0\n\tgo.entitychurch.org/entity-core-go/core v0.8.0\n)\n\nreplace go.entitychurch.org/entity-core-go/core => ../../../entity-core-go/core\n' > go.mod
export GOWORK=off && go mod tidy && go build ./... && GOOS=js GOARCH=wasm go build ./... && GOOS=wasip1 GOARCH=wasm go build ./...
```

⚠ **`.agents/` is git-ignored, so this is a measurement and not a check.** It becomes a check when
there is a folder vocabulary of *ours* to assert it against — at which point the assertion is
"our folder types compile with no filesystem under them", and it belongs in that package's tests.

> ✅ **Discharged 2026-11-06 (§9).** `workbench/filesplane` is that vocabulary, and
> `TestVocabularyNeedsNoFilesystem` is that check: it parses the package's own non-test imports and
> fails on `os`, `io/fs`, `path/filepath`, `syscall`, `os/exec` and `net`. It is a **parse, not a
> cross-compile**, on purpose — a cross-compile proves more but only runs when somebody remembers
> the command, whereas this fails in `make test-workbench` on the commit that adds the import. The
> cross-compile was also run and passes on all three targets (`linux/amd64`, `js/wasm`,
> `wasip1/wasm`) and stays worth running at a release boundary. Note `path` is permitted and
> `path/filepath` is not: tree paths are forward-slashed, and a host separator reaching a wire path
> is the defect that distinction exists to prevent.

## 6. Where we think the ruling went the other way, and why it is worth re-opening

Arch's `ROUTING-2026-11-03-c` §2 ruled:

> **The file record is `DOMAIN-LOCAL-FILES`' own**, not a new one. Both app-tier seats concluded this
> independently in the last week. An app sees a *projection* of `local/files/file` +
> `directory/entry`, with `version` = the content hash, never a path.

**We think the ruling is right about the record and the projection, and that the citation behind it
does not support what it is carrying.** Per [ADR-0012], two seats agreeing is *cohort-consistent,
not independent convergence* — and here there is a specific reason the agreement is weak evidence:
**`DOMAIN-LOCAL-FILES` is the only file vocabulary in the ecosystem.** Both app-tier seats
concluded *"use the local-files record"* because it is the only record there is. That is the absence
of an alternative, not convergence on a design.

The measured agreement in §5 is the one that was reached independently, and it points one step
further than the ruling goes: the record can be the file model **and** not live in the bridge.

Four concrete items, each checkable:

1. **The `files/` plane has no implementation anywhere.** §4.2a's own note says *"(Derived; no
   implementation runs this today.)"* about the shared-peer nesting; our measurement in §2 extends
   that to the whole domain at this seat. Two **MUST**s with zero implementations and no conformance
   vector is a rule that cannot fail.
2. **`A-55`'s glossary was ruled into a document that does not exist.** DRAFT 3 §12 records our three
   distinctions as leans and says *"the glossary lands in the app-facing files document, not
   LOCAL-FILES."* There is no app-facing files document: nothing in `specs/applications/` or
   `guides/` is one. The four nouns — *file · folder · sync folder · shared folder* — have a ruled
   home and no address.
3. **The vocabulary's placement contradicts the spec's own §1.2.** *"Filesystem as external state.
   **The entity tree is the source of truth** for protocol operations. The filesystem is external
   state that the handler translates."* That sentence argues the nouns are the system's and the disk
   is the foreign part — which is the opposite of filing the nouns under a bridge extension.
4. **`retain_content` does not exist to set.** DRAFT 3 §2.2 makes copying conditional on it, default
   `false`, with a MUST for a root under a version history. `RootConfigData` has six fields and
   `grep -rn 'retain_content\|RetainContent' ext/localfiles/` in `entity-core-go` returns **zero**.
   We are conformant by accident, and the fold flips a default under every root we mount.

## 7. What this does not claim

- **The three-noun split is a candidate, not a discipline.** It is derived from one built kind and
  one measurement, which is exactly the position `SHARING-DIRECTION.md` §4 warned about: *"an
  interface generalized from one instance is a guess."* It gets ratified by building the second
  configuration from §4's table, not by this document.
- **`R17` is not a defect and we checked before saying so.** Workspace being outside the entity
  system has a stated reason — *"an app's scratch storage is bulk and private by nature; the person
  must be able to tell what follows them to another device and what does not"* — and that reason
  holds. Workspace is deliberately **not** the hub.
- **Nothing here says `DOMAIN-LOCAL-FILES` is wrong.** It says the vocabulary is in the wrong
  family, and the evidence for that is a compile and another seat's five models.
- **We have not measured what a `files/` implementation costs.** The seed in §2 suggests the write
  path is short; the listing, the folder entity, the grant scoping and the app-slot plumbing are
  unpriced.
- **Open, genuinely:** does a folder need its own entity, or is a prefix plus a label enough? (Our
  explorer infers folders from paths and it works; `local/files` has `DirectoryData` and we never
  read it.) Can one folder carry two mounts without the root name becoming meaningless? Is `imports/`
  ours to implement before anything consumes it? And does the `version`-is-a-content-hash projection
  survive a folder with no materialization to hash?

## 8. Sequence

Ordered so the cheapest thing that could falsify the split comes first.

1. **Route §6 to arch** — the four items, with the compile and the `grep` behind them. Cheap, and
   three of the four are about documents rather than code.
2. **Build one `files/` folder with no disk, end to end.** The narrowest version: a folder entity
   under `files/`, a listing, and `MarkdownViewModel.Save()`'s write path pointed at it. If this is
   hard, the split is wrong and we find out for the price of a spike.
3. **Make `Path` and `Root` optional below `Kind`**, so a `FolderData` can name a folder that has no
   mount. This is the change that turns §4's table from two rows to four.
4. **Grant a mount slot from a `files/` folder** — the app-facing half, and the first thing that
   proves the hub is a hub rather than a second name for `local/files`.
5. **Then** price `imports/`, the two-mount question, and conflict propagation.

Steps 2 and 3 are the ones that produce evidence. Step 1 is what stops us building against a
glossary that three seats are each inventing separately.

---

## 9. The spike ran — 2026-11-06. The split survived and two of its premises did not.

Step 1 (route §6) and step 2 (build one `files/` folder with no disk) are done. **Step 3 is not**,
and §9.4 explains why not doing it was the right call rather than an omission.

Code: `workbench/filesplane/` (the vocabulary) + `workbench/files_folder.go` (the model glue) +
`workbench/files_folder_test.go`. Twelve tests, `make test-workbench` green.

### 9.1 What it proves

A folder of the person's files now exists with **no host directory anywhere**: a folder entity at
`files/{id}`, a listing, inferred nested folders, navigation, and a real
`MarkdownViewModel.EnterEdit → UpdateContent → Save()` round trip into it.
`TestFilesFolder_ExistsWithNoDiskAnywhere` asserts the negative directly — creating a folder
writes **zero** entities under `system/config/local/files/` and **zero** under `local/files/`.

⭐ **§2's prediction about the write half was right and understated.** `Save()` needed no change at
all: it already chunks through FastCDC and binds at a *tree* path, so pointing it at a `files/`
path was a zero-line change. The write half was not "nearly free"; it was free.

### 9.2 ⚠ The split is right, and it was wrong about WHERE the weld is

§3 said the weld was `Path`/`Root` sitting above `Kind`. That is true of the *relationship record*
but it is not what made the product disk-bound. The measured answer:

- **The explorer's enumeration was ALREADY disk-free.** `SetRoot` reads a mount config for one
  reason — to **learn a prefix** — and everything after that is `Store.List(prefix)` plus a string
  trim. `SetTargetPrefix` already took a prefix directly with no mount at all. `SetFolder` is the
  same machinery with the prefix derived from a folder id, and it reuses the seed, the
  subscription, the folder-row inference and the navigation **unchanged**.
- **The weld was one layer in, in the ROW DECODE.** `fileEntryLocked` and `sizeOfLocked` called
  `localfiles.FileDataFromEntity` on every listed path, so the listing only ever understood one
  plane's record.

⇒ **The seam that needed building was not a folder abstraction. It was a per-plane row adapter**,
and it is now `rowAdapter` with two implementations. `FolderData.Kind`'s comment has promised *"the
seam that lets the second kind reuse it"* for months; this is its **second instance**, so the seam
is now exercised rather than asserted — which is the thing §7 said ratifies a candidate.

### 9.3 ⛔ The correction that matters most, because it inverts a risk

The spike's reasoning was that a `doc/*` entity would **fail** the local-files decode and render as
size 0, and a test was written to pin that failure. **It failed on first run.**

`localfiles.FileDataFromEntity` never checks `ent.Type` — it calls `ecf.Decode` and returns
whatever fits — and `local/files/file` shares `path`, `size` and `content` with our
`doc/markdown-file`. So the document decoded into a `FileData` **cleanly, reporting the correct
size**.

⇒ **The pre-seam listing would have LOOKED CORRECT on the new plane while reading one record type
as another**, surviving on accidental field alignment between two unrelated records. That is
strictly worse than a visible zero, because nothing signals it until either side renames a field.
And it generalizes past this one function: **none of `ext/localfiles`' five `*FromEntity` helpers
checks the type** (`grep -c 'e.Type\|ent.Type'` → 0). `RootConfigDataFromEntity` is the sharp one,
because a zero-valued `RootConfigData` has `Prefix: ""` — **not an error, but the prefix that
matches the whole tree.** Our own `SetRoot` had exactly that hole; it is now checked and pinned by
`TestSetRootRefusesAForeignEntityAtAMountConfigPath`. Routed as
`ROUTING-2026-11-06-e-entity-core-go-all-five-local-files-decode-helpers-ignore-the-entity-type-and-our-document-record-decodes-into-filedata-cleanly`,
as a **question** about whose job the check is, not as a conformance claim.

**The method note is the reusable part:** the finding exists only because the plan's expectation was
written down as an executable assertion instead of a comment. A test written to confirm a belief is
how the belief gets corrected — `METHODOLOGY` A1's *trace a value before you theorize*, one layer
out.

### 9.4 Why step 3 was NOT done, and what it should be instead

Step 3 said *"make `Path` and `Root` optional below `Kind`"* in `workbench.FolderData`. The spike
deliberately did not, and introduced `filesplane.FolderData` — a folder with an id, a label and a
timestamp, and no path — alongside it.

⚠ **That leaves two folder types in the tree, which is exactly the duplication §3 praised
`FolderData` for ending.** Stating it plainly rather than leaving it to be discovered. The reason
it is still the right first move:

- `workbench.FolderData`'s header is about **the relationship** — *"the durable state behind 'this
  peer and I share this folder'"*. Under the three-noun split that record is a **share**, not a
  folder, and it is currently a share with a mount welded into it.
- Loosening its two fields to optional would have produced one type that is *sometimes* a folder
  and *sometimes* a folder-plus-mount-plus-share, discriminated by which fields are empty. That is
  the shape that makes every reader handle every case.

⇒ **The restated step 3, which is now better specified than when it was a guess:** `FolderData`
keeps being the share record and stops carrying the host directory — it references a **folder id**,
and the mount becomes its own record binding a folder id to a directory. That single change is what
rows four, five and six of §4's table are all waiting on. **Until it happens, the two types are a
known cost and not a design.**

### 9.5 Still not claimed

- **The three-noun split is still not a discipline.** One configuration was built, not three. §7's
  bar — *"it gets ratified by building the second configuration from §4's table"* — is met for row
  one only. The `Kind` seam, separately, now has its second instance and that part IS earned.
- **`filesplane.FolderType` (`doc/files-folder`) is ours, proposed, and unruled.** Arch specified
  the plane's addresses and its two MUSTs, not a folder entity; §7's question *"does a folder need
  its own entity, or is a prefix plus a label enough?"* is answered **"we built one"** and not
  **"it was required"** — a listing works from the prefix alone, and the entity earns its place by
  carrying the label and by making *"no such folder"* distinguishable from *"a folder with no
  files"*. It sits in our own `doc/*` namespace so it cannot be mistaken for ruled surface.
- **`imports/` is still unimplemented.** It is now at least *named* (`filesplane.ImportsPrefix`)
  with a comment saying nothing writes it, so the gap is visible instead of absent.
- **There is still no create-new verb.** `MarkdownViewModel.EnterEdit` refuses a path whose entity
  is absent, so the model can edit and save a file but cannot bring one into being. The spike's
  test helper stands in for the missing verb and says so.
- **Nothing is shared or mounted from a `files/` folder yet**, and no app slot is granted from one.
  Rows four and six remain exactly as open as they were.
- ⚠ **`FILE-REPLICATION-LANDSCAPE.md` is still not reconciled with this document.** §5 of the
  2026-11-06 handoff flagged it; the spike did not touch it. Its §6 M0…M4 sequence is still good;
  its implicit assumption that a folder *is* a mount is now contradicted by running code rather
  than by an argument.

---

## 10. The main line — 2026-11-25

**This section exists because the work kept losing to the inbox.** Ten sessions went into the
*edges* of folder sync — who may read a folder's bytes, how a delivery is authorized, whether a
delete is admissible, a deliver token's signature that was stored and never bound. Every one of
those was real, several were defects of ours, and each arrived as a packet from another seat. What
none of them moved is the thing the product is for: **a folder that stays the same on two of a
person's devices, by itself.** There is no roadmap doc here by design, so *what's next* lived in
the newest handoff — and a handoff loses to a packet every time.

So the spine is written down, in order, and a session that picks up something else says here why.

### 10.1 Where the two roads actually stand

| | the **live** road (mount + delivery) | the **pull** road (F-11) |
|---|---|---|
| automatic | **yes** — subscription on the counterpart's `local/files/{root}/*` | **no** — a person types `folder pull` |
| on disk | **yes** — bytes land in a local mount | **no** — a `files/` folder has no directory anywhere |
| bytes | **yes** | **yes, since 2026-11-25** — `FetchFolderBytes`, A5-1's road |
| deletes | live only; a peer offline for the delete never learns of it, and `resync` reinstates it | **yes**, as a deletion marker, with catch-up |
| 3+ peers | **no ordering authority** — a late old version overwrites a newer one | merge, with a reported conflict |
| two writers | last arrival wins, silently | keep-both, named sidecar |
| the spec | **forbidden for a folder** (F-11 `[MUST NOT]`, `files_pull.go`'s header) | the ruled road |

⇒ **What ships is the forbidden road; what is correct is not yet a product.** Neither half of that
sentence was written down anywhere before this section, and both halves are measured.

### 10.2 The three increments, in dependency order

1. **The byte leg.** ✅ **Built 2026-11-25** — `workbench/files_byte_fetch.go`, reachable as
   `folder pull` and `folder fetch`, measured on two real peers under the scoped grant set. The
   grant set moved to A5-1's road in the same change.
2. **The standing pull.** ✅ **Built 2026-11-25** — `workbench/folder_follow.go`, reachable as
   `folder follow` / `folder unfollow` / `folder follows`, resumed automatically on `connect`.
   Alice commits, Bob's folder converges and his bytes arrive, with nobody typing anything; and a
   **delete travels** on the same road, which is the live mirror road's permanent hole.
   ⛔ **It is a watcher, not a pure continuation chain, and §10.4 is why** — the short version is
   that a continuation cannot iterate, so a chain converges records and never fetches a byte.
3. **The disk binding** — a `files/` folder backed by a host directory. ⏸ **NOT STARTED, and the
   blocker is now measured rather than reasoned** — see §10.5. One sentence: **the mount works and
   the record type does not.** `workbench/files_folder_mount_spike_test.go` is the measurement and
   it is written to **fail the day core-go lands it**, which is the signal to build.
   §9.4's restated step 3 (`FolderData` stops carrying the host directory) is the cleanup that
   follows, not a prerequisite.

**The arch question that does NOT block any of these.** Core-go asked arch whether a folder shared
across 3+ peers has one identity any member can pull from, or whether the star is the intended
model, and recommended neither host write more two-peer code until it is ruled. ⚠ **We disagree
with the second half, and say so rather than stalling:** the ruling decides how a group *addresses*
a shared folder. A mesh is N standing pulls whichever way it goes, and increments 1–3 are each
needed in every topology. Waiting is another ten sessions of edges.

### 10.3 What increment 2 needs that is not ours

- **`SubscriptionEngine.Stop` in our close path.** core-go fixed the shutdown race (the engine now
  waits for its delivery workers before the store closes) and the caller-side half is ours: we must
  call `Stop` before closing, and re-run the two suites that were failing on it. Small, and it is
  the first thing a standing subscription will trip over.
- ~~**`SubscriptionEngine.Stop` in our close path.**~~ ✅ **Done 2026-11-25**
  (`entitysdk/app.go`): `Close` cancelled the engine and never waited, so `peer.Close` shut the
  store under a delivery still in flight. Bounded at 5s and the timeout is **reported**, not
  swallowed. ⚠ **The gate for it is vacuous and says so** — deleting the call leaves both tests
  green, because the engine exposes no *are your shards running* observable from the caller's
  side. The real gate is core-go's, in their tree.
- **A ruling on a continuation step whose own call is refused.** core-go found that go never calls
  a step's error handler when the step's own call is refused, so a refusal is recorded nowhere; the
  spec counts *has an error handler* as *handled*. Their first fix broke go's network reconnect
  loop and was reverted. **Interim, which is enough for increment 2:** leave the error handler
  **off** the steps we want diagnosed, and take the error marker. This affects *diagnosing* a
  failed standing pull, not the happy path, so it is not a reason to hold the increment.

### 10.4 Why the standing pull is a watcher and not a continuation chain

The spec's shape — and core-go's recommendation — is *a continuation installed on the peer runs a
revision pull when the head changes.* This repo can build exactly that: `revision follow` does,
declaratively, and `GUIDE-CONTINUATIONS-WORKBENCH.md` §3.2 records that both forms compose. **We
built a watcher instead, and the reason is F-14.**

**A pull converges the folder's records. The bytes are a separate, per-file, ITERATIVE leg** — and
a continuation cannot iterate on the caller side. That is not our reading: it is the stated reason
`pull` exists as one dispatched operation at all, in the kernel's own handler (*"folding the trie
walk into one op is what makes the operation chain-expressible; continuation transforms cannot
iterate on the caller side"*). ⇒ **a pure-continuation standing pull converges records and never
brings a byte**, which is precisely the hole that made `folder pull` useless to a person until
2026-11-25. Building it headless would be rebuilding it.

A second reason, smaller and also real: F-13 requires the **agreed** merge rule on every pull,
which means reading the counterpart's folder record and comparing *at pull time*. A continuation's
params are fixed at install, so a chain pins the rule as it was that day and goes on applying it
after either side changes theirs.

⚠ **What we give up, stated rather than discovered later:** the follower runs in our process. A
peer with no workbench loaded follows nothing, and between a crash and the restart nothing
converges. The declaration is durable and `connect` resumes it, so the window is bounded by how
long the app is down — but it is a window, and `folder follows` reports **declared** and
**running** as two columns so nobody reads the first as the second. **A records-only continuation
chain would survive that and is a legitimate thing to add beside this**, as a second road for the
records rather than a replacement. It is not built.

⇒ **For `entity-browser-rust`, who asked what to build against:** the shape is subscribe-to-head →
pull → **per-file byte leg**, and the third element is the one a chain cannot express. A host whose
standing sync is a continuation chain alone will converge listings and show a folder full of files
with no content.

### 10.5 The increment-3 spike — measured 2026-11-25, and it is one record type

Run before building anything, per §8's own rule that the cheapest falsifier goes first.
`workbench/files_folder_mount_spike_test.go` mounts a host directory with **the folder's own
prefix as the mount's tree prefix** (F-7's mount attachment, as written) and asserts what lands.

| finding | measured |
|---|---|
| **1. The mapping is accepted** | `AddRoot` with `Prefix: files/{id}/` is **not refused** — no overlap complaint, no `local/files/` restriction. `StartWatching`'s initial scan indexes the directory into the folder's prefix. ⇒ **F-7's mount attachment is expressible against today's kernel**, and the disk binding is *not* blocked at the mount |
| **2. The record is the wrong type** | the bridge binds **`local/files/file`** at `files/{id}/{rel}`, where the convention says `app/files/file` |
| **3. So the folder refuses its own file** | `filesplane.FileDataFromEntity` rejects it (F-8's type check, working correctly), and the byte leg reports it as `not_a_file` |
| **4. ⭐ And the spike found a defect in the byte leg** | `FolderBytes.Summary` divided by `len(Files)`, so a folder holding **one foreign record and no files** reported *"all 1 file(s) were already on this device"* — the exact claim F-14 forbids. Fixed (`RealFiles`), with the arm in the configuration that produced it |

⇒ **Increment 3's blocker is ONE record type and nothing else.** It is `PROPOSAL-APP-CONVENTION-FILES`
§5.1 (*"the bridge binds `app/files/file` records at a mount's paths … `local/files/file` retires
as a bound record"*) plus `DOMAIN-LOCAL-FILES` `L-1` (a record carries no disk observation), and it
is **core-go's own stated next step** rather than a new ask. Routed as `-25-b`.

**What we are deliberately NOT building while it is open.** A `folder mount` verb could ship today
— the mapping works — and the folder would list nothing, because its own reader refuses every
record the bridge binds. **A surface that reports success and shows an empty folder is worse than
no surface**, and D23 is about a model being *reachable*, not about a verb existing. The other
tempting half, translating `local/files/file` on read through the existing `rowAdapter`, is worse
still: those records would then travel on a `pull` carrying the disk's mtime and a guessed media
type (F-2's MUST NOT), be undecodable at the other host, and the whole translation becomes dead
code the day §5.1 lands.

---

## 11. The model is agreed with core-go — 2026-11-25, same day, measured

**Both seats built a standing follow on 2026-11-25, from the same review, neither knowing the
other had.** That is worth recording as a coordination fact before the technical one, because the
duplication was not a disagreement: ours is `workbench/folder_follow.go` (a watcher in our
process), theirs is `ext/revision/follow` (a standing continuation in the peer). The question
*which one is right* has an answer, and it is **both, for different legs.**

### 11.1 The three elements, now agreed in writing by both seats

| element | whose | why it cannot be the other's |
|---|---|---|
| **records leg** — head advance → `pull` | **core-go's `ext/revision/follow`** | it is a standing continuation *inside the peer*, so it needs no process of ours and survives a restart. Ours cannot do that |
| **byte leg** — per file, by hash, iterative | **ours** (`FetchFolderBytes`) | a continuation step dispatches one operation and **cannot iterate on the caller side** — the kernel's own `pull` handler states this as the reason `pull` exists as one op |
| **disk write** — bytes → a mounted directory | **ours**, on their L-1 | the merge is the follow capability's write and that capability reads nothing from `system/content`, so the mount's reverse write correctly refuses the merged file |

⭐ **core-go's `-25-e` §3 concedes the shape in their own words — *"Your packet is right that it is
two thirds of it"* — and states plainly that go has not built a byte leg and that the handler which
serves a folder's bytes is ours, not the kernel's.** So the three-element model we routed to
`entity-browser-rust` in `-25-a` is not our reading of their design; it is now the design.

### 11.2 Measured, not reasoned: their follow on our stack

`workbench/folder_follow_corego_spike_test.go`, two real peers:

| question | measured |
|---|---|
| does `follow.Start` work on our peer stack? | **yes** — through `AppPeer.RawPeer()`, no change to our handler wiring |
| under what grant set? | **the one we already ship** — `FolderFollowerGrants` unchanged. Their packet asks what is missing for our host; **nothing is**, for the records leg |
| does a commit converge with nothing of ours running? | **yes** — Bob holds the new record with no watcher, no timer, no verb |
| does the folder then have its bytes? | ⛔ **no — 2 of 2 files had to be fetched by our byte leg.** The three-element finding, confirmed on *their* implementation with real blobs |
| is their follow durable? | **yes** — a `system/continuation` bound at `system/inbox/revision-follow/{name}` |
| does adopting theirs retire our declaration record? | **no** — after their `Start`, our `app/workbench/folder-follows/` prefix holds **0** records. Nothing in the tree says which peer or folder a follow follows, so a surface still has nothing to list |

⚠ **Their own `TestMesh_…ByStandingFollowsAlone` writes a synthetic `app/files/test-bytes` entity
as the file's content and says so in a comment** (*"the bytes are not this test's subject"*). So
their five-peer convergence is a records claim, correctly scoped — and **a host that matches their
reference exactly gets records convergence and empty files.** That is the sentence browser-rust
needs, and it is why `-25-a` went to them before they built it.

### 11.3 What this changes in our plan

1. **Adopt `ext/revision/follow` for the records leg.** It buys the one property §10.4 said we were
   giving up — *a peer with no workbench loaded follows nothing* — and §10.4's argument against a
   pure continuation chain **stands unchanged**, because it was always an argument about the *byte*
   leg, not the records leg. The two are compatible; the error was treating the choice as exclusive.
2. **Keep our byte leg, and give it its own trigger.** Once the records converge headlessly, the
   bytes need a trigger that is *not* the remote's head: **our own head moving**, from whatever
   cause — a headless pull, a local edit, a third peer. One trigger covers all of them, and it is
   the piece that makes the pair complete rather than two halves.
3. **Keep the declaration record** (`app/workbench/folder-follows/`) and keep the run accounting.
   A headless follow reports to nobody; `FolderFollowRun` is what lets a surface say *has it run at
   all*, and their package has no equivalent. ⇒ **our `FolderFollow` becomes a thin supervisor over
   their follow** rather than its own subscription.
4. **F-13 rule agreement stays ours and stays at pull time.** Their `Spec` fixes the rule at
   install, so a rule change means Stop + Start — which is the supervisor's job, and the race-free
   form is still F-13's Q9 and still arch's.

### 11.4 ⛔ The shipped mirror road has a termination date now, and it is visible

Core-go built L-1/L-2 on branch **`localfiles-l1-l2`**, merging into their `dev` **after their
release tag**. On that branch the bridge binds **`app/files/file`** at a mount's paths and
**`local/files/file` is a read/write result that is never bound** — read directly from the branch,
not inferred.

**Our live mirror road reads bound `local/files/file` records** (`workbench/files_folder.go`
`localFilesRows`, `workbench/ingest_transform.go`, `workbench/file_explorer_model.go`). So the day
that branch merges, the mirror road stops.

⭐ **We have already seen it happen, by accident, and it cost a sweep to learn:** on 2026-11-25
core-go had that branch's changes in their working tree while our `make test-each` ran, and because
our `replace` directives resolve to their **working directory** rather than to a ref, our sweep
measured the post-merge world — **23 `shellboot` failures, every one a share/mount/delivery test,
with backfill reporting `Scanned:1 Materialized:0 Skipped:1`.** Nothing of ours had changed.

⇒ **That is not a reason to argue with L-1; L-1 is right and it is what unblocks increment 3.** It
is a reason to say out loud what the sequence now is:

| | what happens | what it costs us |
|---|---|---|
| **today** | mirror road ships and works; pull road is correct and incomplete | — |
| **core-go's tag** | frozen check set; L-1/L-2 held on the branch | nothing |
| **L-1/L-2 merges** | `local/files/file` stops being bound | **the mirror road stops.** 23 `shellboot` tests are its gate and they go red together |
| **increment 3** | folder mounted at its own prefix, `app/files/file` records, byte leg writes the disk | the replacement, and it is the road the convention requires |

**So increment 3 is no longer the nice-to-have at the end of the list. It is the thing that has to
exist before L-1 merges**, or the product loses its only working sync with nothing in its place.
That re-orders §10.2: the disk binding is not third because it matters least, it was third because
it was blocked — and it is not blocked any more.
