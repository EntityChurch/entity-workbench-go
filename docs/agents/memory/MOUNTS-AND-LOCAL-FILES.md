# Mounts & local files

The two layers of a mount, what persists where, watcher liveness, history recording, and the tree-to-disk direction we do not run.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- ⛔⭐ **A KERNEL ERROR CODE WE PATTERN-MATCH WAS RENAMED, AND THAT BREAK COMPILES — 2026-12-09.**
  `local/files`' 404 went `no_root_mapping` → **`root_mapping_not_found`** (`DOMAIN-LOCAL-FILES`
  Appendix A, v1.4; **no alias**, and the old spelling is withdrawn). `workbench/files_folder_disk.go`
  reads that code to make a **run-level** decision — *is this folder mounted* — so
  `codeNoRootMapping` kept comparing equal to nothing: `NotMounted` stayed false and an unmounted
  folder went back to emitting **one identical refusal per file**, each naming a full tree path,
  with the person's actual question answered nowhere. That is precisely the defect the run-level
  stop was built to prevent, restored silently.
  **Caught by `TestMirrorOnAnUnmountedFolderSaysSoOnceAndNotPerFile`, because it asserts the CODE
  and not only the behaviour.** A test checking *"one refusal, not three"* would have gone green —
  the folder fails for *some* reason either way.
  - ⭐ **The reusable part: matching on a code rather than a message is still right, and it
    converts an upstream rename from a compile error into a behaviour change.** Prose gets
    reworded and must never be matched; a code is normative and therefore *looks* safe. It is
    safe to *read* and unsafe to *assume stable*.
  - ⛔ **Do not assert the production constant against itself.** The gate now spells
    `"root_mapping_not_found"` literally. `res.Files[0].Code != codeNoRootMapping` would pass
    however the kernel is spelled, which is a gate switched off while reading as switched on.
  - ✅ **Audited 2026-12-10, so the scope is known and small:** `grep` for `CodeOf(err) ==`,
    `.Code ==` and `const …Code… = "…"` across every module shows **exactly one** production site
    in this tree that matches a kernel code string, and it is this one. (`unattributed_release` in
    `shellcmd/app_op.go` is **ours**, not the kernel's — checked against core-go.) The codes in
    `workbench/mount_byte_road.go` are ones we *emit*. ⇒ If a second such site is ever added,
    it belongs in this entry.

- ⭐⭐ **THE FOLDER → DISK DIRECTION IS BUILT AND MEASURED — 2026-11-28 — AND THE ROOT MAPPING'S
  PREFIX FORM DECIDES WHETHER IT WORKS AT ALL.** Increment 3's second half (*"a folder's own verbs
  reaching the disk"*, named end to end and not built since 11-25) is `workbench.MirrorFolderToDisk`
  + verb `folder mirror <id>`: for every `app/files/file` under the folder's prefix whose closure is
  held, **one dispatched `local/files:write` on the file's own tree path**, blob and chunks supplied
  in `included`. `measured` in `workbench/files_folder_disk_test.go`: the bytes reach the host file,
  a second run does not move the record (**no echo** — `L-2` holding), and **the same mount still
  carries disk → folder**, so one root mapping is both edges.
  ⛔ **The condition, and it is the finding: a root mapping is reachable from one dispatch road and
  not the other, and nothing in the record says which form it is in.** `findRootMapping`
  (`../entity-core-go/ext/localfiles/config.go`) is `strings.HasPrefix(treePath, root.Prefix)`
  against the prefix **as `AddRoot` stored it, verbatim**, while a **handler sub-dispatch**
  (`hctx.Execute`, the delivery road) passes the resource through untouched — relative target,
  relative prefix — and a **top-level dispatch** (`Executor.Execute*`, this road) has its target
  canonicalized by the dispatcher, so only a **peer-qualified** prefix matches. `Prefix:
  files/{id}/` answers **`404 no_root_mapping` naming a path plainly under it**; `Prefix:
  /{peer}/files/{id}/` lands. ⚠ **Our own `mount` verb registers RELATIVE prefixes**
  (`local/files/{root}/`, `shellcmd/mount_op.go`) — correct for the ingest and delivery roads it was
  built for, unreachable from this one. That is why the mirror is a verb and **not yet a step in
  `folder follow`**: the standing trigger would 404 on every run for every mount the verb created.
  Routed to arch (cc core-go) as *canonicalize both sides*; **held** rather than asked of core-go,
  under their pre-release window. AP58's family in a new shape.
  ⭐ **And the part that is not about us:** core-go measured that a pulled folder does **not** reach
  disk at go, through the kernel's **reverse write** — writer is the follow capability (no
  `system/content`), and the follower holds no blob at merge time. **Neither applies on our road**,
  because nothing here starts the reverse-write loop: we write as **ourselves**, *after* the byte
  leg. ⇒ **The trigger is the completion of the byte leg, not a tree event.** core-go found nothing
  that re-fires a reverse write when bytes alone arrive later; at the application tier that re-fire
  is not owed by the kernel, because the arrival of bytes is an event the host owns. Routed as the
  generalizable half.

- **⭐⭐ THE RECORD TYPE SPLIT IN TWO, AND A MOUNTED FOLDER NOW READS AS A FOLDER — 2026-11-25,
  core-go `508eb345`.** `DOMAIN-LOCAL-FILES` v1.6 DRAFT 4 §11a **L-1**: every path under a mapped
  prefix **binds `app/files/file`**, and **`local/files/file` is now the shape of a read or write
  RESULT only** and is never bound. **L-2**: bytes a bound record already names are not a write.
  ⇒ **The question to ask at every call site is *am I reading a BINDING or a RESPONSE?*** — and
  until L-1 landed those were the same type, so no existing call site had ever had to answer it.
  **The enforcement point is `workbench.BoundFileRecord` plus
  `TestOnlyDocumentedSitesUseTheV15FileDecoder`**, which enumerates the exempt files and fails on
  a new one; **the catalogue of sites is deliberately NOT in this entry**, because a check that
  counts them cannot go stale and a list here would.
  ⚠ **What a mount can do now that it could not on 11-24:** a mount at a `files/` folder's own
  prefix binds `app/files/file`, **the folder's own reader decodes it**, and the byte leg counts
  the file as one whose bytes are already on this device. `TestAMountAtAFoldersPrefixIsReadableAsAFolder`
  holds all three. **Increment 3's remaining half is the OTHER direction** — a folder's own verbs
  reaching the disk — and it is named end to end and not built.
  ⛔ **And the fear we published about this merge was wrong, which is worth more than the fix.** We
  routed that the merge would remove *"the only working sync we ship, with nothing in its place"*
  and asked for it to be held until increment 3. It landed first, on the operator's direction, and
  **it made the mount road strictly more readable, not less.** ⇒ *An ordering risk argued from
  what a change removes is worth re-measuring the day it lands, because the argument was built
  before the thing existed.*

- **⭐ A MOUNT AT A `files/` FOLDER'S OWN PREFIX WORKS, AND WE HAD IT FILED AS BLOCKED ON A KERNEL
  SURFACE IT DOES NOT NEED — MEASURED 2026-11-25.** F-7's mount attachment is *a
  `DOMAIN-LOCAL-FILES` root mapping with the folder's prefix as its tree prefix*, and
  `localfiles.AddRoot` with `Prefix: files/{id}/` is **accepted**: no overlap complaint, no
  `local/files/` restriction, and `StartWatching`'s initial scan indexes the directory into the
  folder's prefix. ⛔ **What fails is one line later: the bridge binds `local/files/file`**, the
  folder's reader refuses the type (F-8, correctly), and **a folder backed by a disk lists
  nothing.** So the blocker is `PROPOSAL-APP-CONVENTION-FILES` §5.1's type tag plus
  `DOMAIN-LOCAL-FILES` `L-1` — core-go's own next step — and nothing else.
  `workbench/files_folder_mount_spike_test.go` is the measurement, and it is written to **FAIL the
  day the type tag lands**, which is the signal to build the disk binding. Routed as `-25-b`.
  ⚠ **There is no exported reconcile on the handler** — `StartWatching` is the only road, and its
  *initial scan* is what binds what is already on disk, which is why the mount verb subscribes
  before calling it.
- **⚠ A COUNT OF THINGS YOU REFUSED IS NOT A COUNT OF THINGS YOU HAVE — 2026-11-25.** The mount
  spike's folder holds one foreign record and no files, and the new byte leg's one-line summary
  said *"all 1 file(s) were already on this device"*: `Summary` divided by the **total** entry
  count instead of by records of this convention. ⛔ **That is exactly the claim F-14 forbids,
  written by the session that was being careful about F-14** — the refusal was correct and still
  incremented the denominator. `FolderBytes.RealFiles` is the fix and the arm is in the
  configuration that produced it. ⇒ **any F-8 refusal that stays in a total turns a correct
  refusal into an incorrect claim.**


- **A mount has TWO layers and a single count reads the one that cannot fail** (AP59). The
  watcher writes `local/files/{root}/{rel}` for every admitted file; the ingest chain lifts each
  into a `doc/*` at the target prefix. The mount row's `FileCount` read the *source* layer, so a
  directory of 400 photographs and one README displayed "401 entities in tree" with exactly one
  openable document. Report **both sides of a lossy stage** — `FileExplorerModel` carries
  `TotalFiles` / `Ingested` / `NotIngested` — and make a per-item absence carry its **reason**,
  never a blank column.
  **What a file becomes is `workbench/doc_types.go`**, an extension→type registry:
  `doc/markdown-file` (unchanged and byte-identical to what it always was — see
  `doc_file_data.go` for why markdown keeps its own struct), plus `doc/text-file`,
  `doc/code-file`, `doc/image-file`, and `doc/binary-file` as the honest fallthrough. There is no
  "unhandled" outcome any more. Classification is by **name only, never by content**: reading a
  4 GB video's first chunk to learn what its extension already said is a cost with no answer at
  the end of it. `ValidateMountTarget` must be passed `DocEntityTypes()` — the whole set — or a
  remount conflicts with its own predecessor's output.
- **The workbench half of a mount is persisted at `app/workbench/mounts/{root}`**
  (`workbench/mount_binding.go`) and restored by `shellboot` at startup. The kernel persists the
  RootConfig and rehydrates the watcher; the **source→target mapping the ingest handler routes on**
  is ours, and until this landed it existed only in `NotificationIngestHandler`'s memory. After a
  restart the watcher came back, wrote its file entities, and every delivery answered
  `404 no_mount_for_uri` — a mount that listed as healthy and had silently stopped producing
  documents. `Mount` writes it, `Unmount` removes it (or the unmount undoes itself at the next
  launch), and every failure path in between unwinds it.
- ⛔ **A GATE THAT ASSERTS AN ABSENCE CANNOT TELL THE BLOCKER FROM YOUR OWN FAILURE TO ADOPT THE
  FIX** (2026-09-17, on core-go row 3 — watcher liveness). This file already carries the rule that
  *a blocked-state gate that keeps passing after the blocker lifts is the one failure it must not
  have*, earned on the row-22 tripwire. **That tripwire worked**: it pinned a `403`, so when the
  blocker lifted the `403` stopped arriving and the test went red on the same day, exactly as
  designed. This one did not, and the difference is the whole entry.
  `TestLocalFilesModel_DoesNotClaimWatcherLiveness` asserted `WatcherObservable == false`, with a
  message explaining that watcher state *"is a `watch` response and is never written to a tree
  path"*. core-go made it a tree fact — `Handler.persistWatcherState` at
  `system/config/local/files/watch/{root}`, on **every** start/stop/error path, which is the
  better half of what we asked for. The field stayed `false`, because nothing taught the model to
  read the record. **So the gate went on passing, and it was passing on OUR inaction.**
  ⭐ **The discriminator: pin a fact the OTHER side controls, never a field YOU control.** A
  refusal, a status code, a missing key — those stop happening when somebody fixes them. A
  boolean you set to `false` yourself is invariant under the fix, so the gate keeps reporting
  *"still blocked"* forever and reads, to the next session, as evidence that it is. Three
  documents inherited the false sentence from the test's own message, including a published one.
  **When you must pin a field you own, assert the UPSTREAM CONDITION beside it** — here, *the tree
  carries no watch record for this root* — because that arm fails the day the record appears.
  Fixed: the model reads it, and the replacement gate's load-bearing arm is the one asserting a
  row **does** report a status when the tree carries one (mutation-checked both ways).
  Two things the adoption cost that are worth knowing. **`cmdMounts` was counting entities in the
  config namespace**, so the new watch records made a peer with two mounts report *"mounted roots:
  4"* while listing two — the per-row loop already filtered nested paths, so the count and the list
  disagreed with each other, which reads as a tree problem rather than a counting one. It goes
  through `LocalFilesModel` now; **two surfaces answering one question had two copies of the
  namespace filter and only one of them learned**, which is this file's own *DRY the integration,
  not the renderer* rule arriving late. And **there are THREE states, not two**: absent record is
  where a mount whose watcher never started lands, and it is not `stopped` — collapsing them sends
  an operator to the wrong machine, so `WatcherStatus` is empty exactly when `WatcherObservable` is
  false and no renderer may default it.
  ⚠ `ext/localfiles` exports `RootConfigDataFromEntity` and **no** `WatcherConfigDataFromEntity`
  beside it (the type was only ever an operation response), so the decode is ours — their idiom
  verbatim, named as a small ask rather than worked around in silence.
- **HISTORY RECORDING IS OPT-IN PER PATH, AND NOTHING IN THE MOUNT/SYNC/SHARE PATH TURNS IT
  ON** — which is the whole distance between where M3 is and where it needs to be. The
  recorder tracks a path only when a `system/history/config` entity matches it
  (`ext/history/config.go`, `configCache.find`); with no config a query returns **empty and no
  error**, which reads exactly like "the tree kept nothing". `DOMAIN-LOCAL-FILES` §1.1a — our
  own WB-25 closure — rules that a concurrent same-path write is last-arrival-wins at the FS
  surface with **both writes recorded at distinct chain positions**, and *the substrate already
  delivers that in full the moment recording is enabled.* Measured
  (`shellboot/concurrent_edit_baseline_test.go`), receiver's chain after a concurrent edit:
  `[0] updated local/files:write` (the delivery, which won on disk) · `[1] updated
  local/files:watch` (the receiver's own edit, **preserved and byte-recoverable**) ·
  `[2] created local/files:write` (the seed). **The `handler`/`operation` on a transition is
  the provenance discriminator conflict detection needs** — a local edit arrives through the
  WATCHER, a delivered one through `blob_resolve`'s dispatch. So M3 is **not** "build a merge
  engine": the tree-side guarantee is already met and had simply never been switched on.
  **BUT THAT READING IS TRUE AT THE INSTANT OF DELIVERY AND ERASED SHORTLY AFTERWARDS, AND THE
  PARAGRAPH ABOVE USED TO SAY OTHERWISE.** Every delivered file acquires a `local/files:watch`
  transition a moment later: the receiver's own watcher ingests the file `blob_resolve` just
  wrote to disk, and a file entity carries `modified_at`, which the watcher reads from the
  filesystem rather than from the write — same bytes, different entity, real transition. So the
  HEAD says `watch` for **every** file in a received folder, and the obvious detector built on
  it flagged all of them. The baseline test's `trans[0].Operation == "write"` assertion passes
  because it reads within a second of the delivery; it is a measurement taken at one moment,
  read as a property. **The question that survives is *who last changed the BYTES***:
  `workbench.localEditAwaitsDelivery` walks the run of consecutive transitions carrying the
  current content hash and reads the OLDEST member's operation, because an mtime-only echo
  lengthens the run and cannot change its oldest member. Known limit, unchanged: a local caller
  dispatching `local/files:write` directly records as a delivery — which is why `resolve -keep
  mine` writes through the **filesystem**. The generalisation is the part to carry: **a fact
  established by reading a mutable structure once is a fact about that instant**, and the tell
  is a test that reads immediately after the event it is about. **`shellcmd/folder_history.go` switches
  it on**, as a derived output of the reconciler — a folder that `Receives()` and is mounted
  gets a config for its mount prefix. `Receives()` and **not** `IsLocal()`, and here the two
  genuinely differ: `share` declares the OWNER's folder `both`, so either side of a shared
  folder can be overwritten and both record, while keying on `IsLocal()` would leave the owner
  — whose files these actually are — as the one side with no chain. A **send-only** folder
  gets none, because one writer means an entity per save forever answering no question. What
  is left of M3 after 2026-09-07 is `EXTENSION-REVISION`, and nothing else in this list. This is
  D20 aimed at the kernel one more time: **grep `../entity-core-go` for the mechanism before
  pricing the build.**
- **Nothing in this repo starts the tree→disk direction of a `local/files` mount** (M1 finding,
  2026-09-01). `localfiles.Handler.StartReverseWrite` has **one** non-test caller in either tree
  and it is the kernel's own `cmd/entity-peer`. Our peers replicate through the subscription chain
  into `local/files:write` instead, so a mount here is watcher-ingest plus dispatched writes — not
  the kernel's reverse-write loop. Do not read the kernel's *"bidirectional"* as a statement about
  us; it was, in a doc of ours, for a day. **A capability that exists in a dependency is not a
  capability of your product until something in your tree calls it** — D23 aimed one layer out,
  and the D23 sweep does not look for it because there is no unreached model of *ours* to find.
  ✅ **The reverse-write loop's five-second clock is GONE, fixed by core-go 2026-09-17** (tracker
  row 2), and this bullet described it as a live defect until then. `reverseTracker` is removed
  **entirely**: the content check is the sole echo authority, which is exactly what our packet
  argued — *the check the clock was standing in for already existed, and `markWritten` sat
  downstream of it, so the clock could only arm when it was harmful.* They verified against our own
  F9 self-loop repro (bounded at 4 entities against ~2200 unfixed).
  `workbench/localfiles_reverse_window_test.go` is **no longer a reproducer**: its three
  defect-asserting tests fired on the fix and were **replaced with the property** (a genuine second
  update lands; it lands promptly; a delete inside a burst lands), with the content-identity arm
  re-cast as their anti-vacuity control — *"a second write lands"* is satisfied just as well by a
  build with the echo guard deleted, which is a peer in a write loop with itself. Read the file
  header; it keeps the whole history and the reason the tripwires were replaced rather than deleted.
- **The disk-state record exists now, and this is where it is bound** (2026-11-04, arch's
  `DOMAIN-LOCAL-FILES` DRAFT 3 §8 / `A-51`, which pins the shape from the first implementation to
  build it — us). `workbench/pending_writes.go`, at
  **`app/workbench/localfiles/pending/{root}/{key}`**, keyed on the **tree path alone** because a
  pending write is *current state* and a path has exactly one (the opposite of `ConflictKey`, which
  keys on path + both hashes because a conflict record is *history*). Deliberately **not** under
  `local/files/` — that prefix is what a share grants on, and a record of our disk failures must
  not be readable or writable by a sync counterpart.
  **The field that does the work is `disk_state`** (`absent` / `present`, plus `disk_blob` when
  known): it is what tells *the write never landed* from *the person deleted the old file while the
  new one waited*, which are identical from the disk alone and want opposite answers — hold versus
  conflict-and-keep-both. The bound is **per root** and a full record **stops reconciliation for
  that root rather than evicting**, because a dropped pending write reads to the sweep as *no
  pending write*, which is the deletion the record exists to prevent.
  ⚠ **Two discharges, and the second is easy to miss**: a later successful write, and a **delete of
  the path** — a pending write whose file the sender has since deleted names a version that exists
  nowhere and no later delivery will arrive, so without it the path is held out of reconciliation
  for good. A guard that cannot drain is a slower version of the bug. `mount pending <root>` is the
  surface; `mount sweep` reports held and conflicted paths rather than skipping them silently.
- ⛔ **A refused write leaves NO binding in our path, and that is why arch's derivation of the
  sweep hazard does not compose here** (measured 2026-11-04). `local/files:write` writes the disk
  **first** and binds the tree second (`ext/localfiles/operations.go` `handleWrite`:
  `streamReassembleToFile` → `TreeSet`), and our materialization is a dispatched write rather than
  the kernel's reverse-write loop (bullet above) — so a refusal produces nothing for a sweep to
  misread. **What IS reachable here is one step along:** a refused *update* leaves the OLD binding
  and the OLD file, and then the person deletes that file. Keep the two apart when reading any
  cross-impl rule about refused writes: the rule is right, its stated precondition is somebody
  else's topology, and ours needs the extra step. Both arms are pinned —
  `shellboot/pending_write_refusal_e2e_test.go` for the reachable one.
- **THERE ARE TWO PLANES AND THEIR NAMES ARE NEARLY THE SAME.** `files/` is *the person's own
  files*, with the **peer** as authority — content that outlives any application and needs no disk.
  `local/files/{root}/` is *the machine's files*, a host subtree reached through the local-files
  handler, with the **disk** as authority. `GUIDE-PEER-CONCERNS-AND-NAMESPACES` §4.2a writes the
  distinction as a warning for a reason, and it carries a **MUST** that a person's content is
  addressed under `files/` and not under an application namespace. Our vocabulary for the first is
  `workbench/filesplane` (no filesystem imports, guarded — see below); the bridge to the second
  stays `ext/localfiles`. **`mount <dir> <prefix>` takes its prefix positionally with no default
  and no refusal**, which is how a person's content lands in `docs/` — still true, still the MUST's
  exact case.
  ⚠ **There are deliberately TWO folder types right now, and that is a recorded cost rather than a
  design:** `workbench.FolderData` is the *share* record with a mount welded into it (its `Path`
  and `Root` are mandatory), and `filesplane.FolderData` is the folder itself (no path, no mount).
  Collapsing them is a real piece of work — the share record has to reference a folder id instead
  of carrying the host directory — and until it happens, **do not add a third reader that has to
  know which type it is holding.** The reasoning behind the split, and what it does and does not
  claim, is in the files-and-folders direction note, which is an internal working document.
- **A prefix-driven listing is not disk-bound; a RECORD-driven row is** (measured 2026-11-06, the
  `files/` spike). The belief was that the file explorer needed a mount. It did not: `SetRoot` reads
  a mount config for exactly one reason — **to learn a prefix** — and everything after is
  `Store.List(prefix)` plus a string trim, which is why `SetFolder` reuses the seed, the
  subscription, the inferred folder rows and the navigation **unchanged**. What *was* welded was one
  layer in: `fileEntryLocked` / `sizeOfLocked` decoded every listed path as `localfiles.FileData`.
  ⇒ **When reusing a listing for a new plane, the question is never the enumeration — it is what
  the row decode believes the entity is.** That is now `rowAdapter` (`workbench/files_folder.go`)
  with one implementation per plane, and it is `FolderData.Kind`'s long-promised seam finally
  getting its second instance.
- ⛔ **NONE OF `ext/localfiles`' FIVE `*FromEntity` HELPERS CHECKS `ent.Type`** — they call
  `ecf.Decode` and return whatever fits. Re-derive with
  `grep -c 'e.Type\|ent.Type' ext/localfiles/types.go` in the kernel checkout, which answered **0**
  when this was written. That code is a dependency and read-only from here, so this stays prose
  rather than becoming a check, and **it applies to every new call site we add.**
  **The consequence is not a failure, which is what makes it dangerous:** our `doc/markdown-file`
  shares `path` + `size` + `content` with `local/files/file`, so a document decodes into a
  `FileData` **cleanly and reports the CORRECT size**. A listing reading one record type as another
  looks right and keeps looking right until either side renames a field.
  ⭐ **`RootConfigDataFromEntity` is the sharp one, because of a default:** a zero-valued
  `RootConfigData` has `Prefix: ""`, and an empty prefix is not an error — **it is the prefix that
  matches the whole tree.** Our `SetRoot` had that hole and now checks the type first
  (`TestSetRootRefusesAForeignEntityAtAMountConfigPath`); the row adapters check theirs
  (`TestRowAdaptersDoNotCrossDecode`). **Check `ent.Type` yourself before any `*FromEntity` call in
  that package.** Whether the helper or the caller owns that check is a question we have put to the
  kernel's maintainers and which was unanswered when this was written.

---

- ⭐ **WHERE AN OBJECT'S OWN RECORD BINDS DECIDES WHETHER THE OBJECT SURVIVES BEING COPIED — and
  "beside the prefix" versus "inside it" is one character of difference and a silent data loss.**
  Our `files/` plane bound a folder's record at `files/{id}`, one level above the folder's content
  prefix `files/{id}/`. Every local surface worked: the folder existed, listed, and showed the
  label a person typed.
  ⇒ **It is replication that breaks, and nothing local can see it.** A folder is kept current by
  `pull` **on its prefix**, and every attachment (a share, a history, an app slot) is bound to that
  prefix too — so a record *above* the prefix is outside everything that travels. The folder would
  have arrived on the person's second device with every file and **no label**, leaving the
  receiving host to show a raw opaque id for a folder the person had named. The convention puts the
  record at `{prefix}/.folder` for exactly this reason and says so: *"the record is inside the
  prefix, so it travels with the folder … a relabel on one device reaches the others."*
  ⚠ **The question to ask of any `{thing}` plus `{thing}/` pair is: *is the record inside what a
  copy carries?*** It generalizes past folders — the same shape is available anywhere a prefix is
  the unit of transfer and its descriptor is addressed as a sibling.
  ⛔ **And moving the record inward introduces the mirror-image bug, which is the part to plan
  for.** While the record sat outside the prefix, every listing excluded it **by arithmetic**.
  Inside, it has to be excluded **on purpose**, in *every* place that maintains a presence set —
  ours had three (the bind-time seed from `Store.List`, the change subscription, and the second
  layer's subscription), and fixing only the seed leaves a listing that is correct **until the
  first write**, which is the worst available failure window. The tell is a phantom first file
  named `.folder` in every folder, size 0. One predicate (`isNotAFileLocked`), consulted by all
  three, rather than three copies of a string comparison.
- **A derived id and an opaque id are different objects wearing one word, and only one of them can
  be an attachment key.** This repo has both and they are not interchangeable:
  `workbench.FolderID(owner, root)` is derived from a mount root NAME and its own doc comment
  admits *"renaming the owner's root renames the folder"* — fine for what it is, a *shared-folder
  relationship* key. A `files/` folder id is the opposite by rule: opaque, minted at creation,
  ≥128 bits of randomness, **never derived from the label**, and **never changing**, because every
  attachment keys on the prefix and a person renaming a folder must not re-key their own history.
  ⚠ **The hole is a function that accepts an id from its caller.** Ours did, so a caller could
  hand in anything — including a label-derived string, which is the one thing the rule forbids.
  Split the entry points instead: **mint** for a folder of the person's own (takes a label, never
  an id), and **bind** for an id that already exists elsewhere (one that arrived by `pull`, or a
  restore). A single function taking an optional id is the same hole with a nicer signature.
- ⛔ **AP58 again (fourth instance, 2026-11-11), and the new half is WHY the fix did not reach the
  new code: the consolidated helper was in a package the new one cannot import.**
  `workbench/filesplane` is a leaf — `workbench` imports it, so it cannot import `workbench` — so
  `RelativeUnder` was structurally out of reach and the package wrote its own
  `strings.HasPrefix(p, "files/")` against values that arrive **peer-qualified**
  (`/{peer_id}/files/{id}/…`). Three helpers had it, and `ListFilesFolders` reported **zero folders
  on a peer that had them**, with every test green for AP58's own catalogued reason: unit tests
  pass relative literals, and the workbench harness drives the un-namespaced scaffolding store. It
  surfaced only when a shell verb became the first caller to run it against a real peer.
  ⇒ **Two things to do, neither of which is "remember AP58".** When a package cannot reach the
  consolidated helper, **port its test arms, not just its logic** — one line per helper, the
  `/{peer_id}/…` spelling beside the relative one, which is the only thing that separates them.
  And **state in the doc comment which spellings a path-taking helper accepts**, because *"a tree
  path"* names two shapes and nothing in the type system distinguishes them.
  ⚠ **And the first repair was worse than the bug**: de-qualifying by dropping one leading segment
  unconditionally turned `local/files/notes/a.md` into `files/notes/a.md`, so **the machine's files
  resolved to a folder of the person's own** — the single confusion the package exists to prevent.
  Key the drop on the path being **absolute**: `Store.List` returns `/{peer_id}/…` with a leading
  slash and a source literal has none, so the slash is the discriminator and
  `/{peer_id}/local/files/…` stays refused. The package's own two-planes tests caught it
  immediately, which is the argument for having written them.
- ⚠ **`make reachability` could not see an entire plane, and said "every model has a surface".**
  The sweep walked `workbench/*_model.go`; the `files/` plane lives in `workbench/files_folder.go`,
  so `CreateFilesFolder`, `ListFilesFolders` and `LoadFilesFolder` had **no verb and no panel**
  while the gate printed clean (AP110 — a gate scoped to one corpus reads as a gate on the rule,
  and a clean scan of the wrong corpus is byte-identical to a clean one). It now has a NOUN-level
  arm, a floor against walking an absent corpus, and `Mirror` excluded **by name with its route
  written down** (two internal hops, which a shell gate cannot follow) rather than the predicate
  being loosened. Mutation-checked both ways against the `folder` verb: removing the verb makes it
  fire, restoring it makes it pass.
- ⛔ **A rig that discards the kernel's own explanation MANUFACTURES kernel defects — three in one
  session (2026-12-22), each one edit away from being routed to core-go as a regression.** All
  three rigs here drive `ext/localfiles` directly rather than through a peer, and all three
  reported a product-shaped failure whose real cause was the rig:
  - `ReverseWindow_WatcherIngestIsNotSuppressed` — `StartWatching` refused with *"root not
    mounted: LOCAL-FILES' grant does not cover its prefix"*. Since core -C Am. 8 §14 the watcher's
    ingest is the handler's **own code**, judged against the grant at
    `handler.GrantPath("local/files")`; a real peer installs it at boot from the manifest
    (`core/peer` `createHandlerGrants`) and a bare `localfiles.NewHandler` installs nothing.
  - The permission probe's **anti-vacuity arm** — after `chmod 0755` the retried `watch` answered
    **200**, the record said **`active`**, and nothing ingested. That reads exactly like the
    original finding (a green `active` row over a blind watcher) returning through the refusal
    path. It was the same missing grant: the watcher was **fully live** — it saw the events, ran
    `initialScan`, and attempted both binds — and every bind was `own_code_write_denied`.
  - `ReverseWrite_DeleteWithinBurstLands` — *"the tree no longer binds it and the file is STILL ON
    DISK"*, i.e. core-go tracker row 2 regressing. The rig emitted the delete with a **zero
    `PreviousHash`**; `reverseDelete` hands `previous` to `diskHoldsDeleted`, which refuses to
    remove a file whose bytes are not the ones that were deleted (Am. 7 §18.3). A zero hash
    matches nothing, so the kernel declined it as a **conflict — correctly**.
  ⇒ **The cause under all three is one line: both rigs passed `nil` as the handler's logger.**
  Every way the handler declines is reported by `h.logf` and **by nothing else**, so the rigs
  measured *"the file is not there"* with the reason discarded — and `os.Stat` cannot tell a
  correct refusal from the defect the test was written to catch. Giving the reverse rig a logger
  turned two "regressions" into one log line each.
  ⭐ **So: a rig that drives a handler directly owes two things, and they are cheap.** Install the
  own-code grant **from the handler's own `Manifest().InternalScope`** — never a hand-copied
  scope, which is a second copy of a security decision that drifts silently, and which would make
  every test pass against a peer that refuses the same write in production (`bindOwnCodeGrant`,
  `workbench/localfiles_permission_probe_test.go`). And **capture the logger and print it in the
  failure message**, not just at the end of a green run.
  ⚠ **The sharpest part is that this file already carried the finding, pointed the other way**:
  that a refused reverse write is silent in every shipped binary because `Handler.logf` is a no-op
  with a nil logger and **no shipped binary sets one**. We had the finding and still built three
  instruments with the same hole. **A known silent channel is a hazard for whoever instruments it
  next, including the seat that found it.**
  ⚠ And note what the discriminator had to be: *"the pre-existing file did not arrive"* has two
  very different causes — a live watcher whose `initialScan` was skipped, versus a dead one — so
  the arm now **writes a new file after the retry** to tell them apart. A negative result with two
  possible mechanisms is not a measurement until an arm separates them.
