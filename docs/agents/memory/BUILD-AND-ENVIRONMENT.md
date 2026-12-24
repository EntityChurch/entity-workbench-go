# Build & environment

Toolchain pins, the sibling-checkout requirement, what each entry-point target does, and the build-output traps that make you measure the wrong binary.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- **⛔⭐ WE BUILD AGAINST THE SIBLING'S WORKING DIRECTORY, NOT AGAINST A REF — SO A COUNTERPART'S
  UNCOMMITTED WORK IS OUR KERNEL, AND ITS FAILURES ARRIVE LOOKING EXACTLY LIKE OURS.**
  Measured 2026-11-25, twice in one session, and it is the most expensive hour of the day.
  Every `go.mod` and `go.work` here `replace`s to `../../entity-core-go/{core,ext}` — **a path, so
  whatever branch they have checked out, and whatever they have half-saved, is what we compile.**

  | what we ran | what we got | what caused it |
  |---|---|---|
  | `make test-each`, 09:30 | **nine suites FAILED in ≤1 s** | `ext/localfiles/record.go` **untracked in their tree**, calling `cache.Lookup` with one more arg than `statcache.go` then declared. Compiled again by 09:37 |
  | `make test-each`, 09:41 | **23 `shellboot` failures**, all share/mount/delivery, backfill `Scanned:1 Materialized:0 Skipped:1` | their `localfiles-l1-l2` branch in the tree: L-1 stops binding `local/files/file`, and our mirror road reads exactly those records |
  | `make test-shellboot`, 10:20, their `dev` | **1 failure in 435.9 s** | ours (`W-25c-4`) |

  ⇒ **22 of 23 were somebody else's uncommitted work, and the 0 s / ≤1 s row is the only tell.**
  The `0s` signature already in this file as *the podman collider* has a second cause, and from
  inside the sweep the two are indistinguishable.
  **The reflex: before believing a red sweep, run `git -C ../entity-core-go status --short` and
  `rev-parse --short HEAD`.** A dirty sibling tree or a moved tip explains more of our reds this
  month than our own commits do.
  ⚠ **And "they are working on a branch" is NOT isolation from here.** A branch changes which
  commit their working tree is on; it does not stop our build reading it mid-save. Routed as
  `W-25c-2`.

- **⭐ TO MEASURE AGAINST A SIBLING'S BRANCH, ARCHIVE IT — NEVER CHECK IT OUT IN THEIR TREE.**
  Their git is read-only from here (`AGENTS-STANDARD`), and a checkout would also silently
  re-point every other seat on this box. The whole recipe, used 2026-11-25 to answer core-go's
  `G-25e-1`:

  ```sh
  git -C ../entity-core-go archive localfiles-l1-l2 | tar -x -C /tmp/corego-l1l2   # read-only
  cp go.work /tmp/go.work.bak
  go work edit -replace=go.entitychurch.org/entity-core-go/core=/tmp/corego-l1l2/core \
               -replace=go.entitychurch.org/entity-core-go/ext=/tmp/corego-l1l2/ext
  # ... measure ...
  cp /tmp/go.work.bak go.work && git status --short     # verify, do not assume
  ```

  ⚠ **It must be `go work edit`, not `go mod edit`:** a `replace` in one module's `go.mod` while a
  `go.work` is present answers *conflicting replacements for …* and resolves nothing. And the
  archive carries the sibling's own `ext/go.mod → ../core` relative replace, so the temp copy is
  self-consistent with no further edits.
  **Restore and then CHECK with `git status`** — a measurement that leaves a replace behind turns
  every later run in the session into a measurement of the wrong kernel.

- **⚠ `entity-shell` DEFAULTS TO AN IN-PROCESS STORE, so a one-shot invocation persists nothing —
  and that reads exactly like a persistence defect.** Measured 2026-11-21 while smoke-driving the
  folder verbs: `folder new` reports a created folder with its id and record path, the next
  invocation's `folder ls` says *"no folders in your files yet"*, and `find $HOME` shows **no file
  at all**. Nothing is wrong. `shellboot.Config.StorageKind` is the in-process default and
  `sqlite` is the persistent one, and **sqlite requires an identity** (a persistent store needs a
  persistent peer-id), so the drive you want is:
  `entity-shell identity create <name>` then
  `entity-shell -storage=sqlite -identity=<name> <verb>`. ⇒ **Before reading a cross-invocation
  state loss as a bug, check which store you are on.** The honest half: the success message says
  *created* without saying *where it will still be in a second*, and a person running the shipped
  binary for the first time meets this before they meet anything else.

- **Go pinned to 1.25.1** (forced by core-go's `ext/go.mod` `go 1.25.0`) — the Makefile
  pins it. Per AGENTS-STANDARD, never set `GOTOOLCHAIN=` inline.
- **Sibling `../entity-core-go/` is required.** Every `go.mod` uses `replace` directives
  resolving to `../../entity-core-go/core` and `../../entity-core-go/ext`; without the
  sibling, `go build` fails at module resolution. README documents the layout.

- **`make lint` is `go vet` only — it does not check formatting.** Nothing gates gofmt, so
  drift accumulates silently (60 files at the 2026-08-18 audit). Run `make fmt` as its own
  commit, never folded into a feature diff.
- **`make textual` refuses a raw C0 control byte in a tracked source** (AP51). Seventeen of them
  — NUL, SOH, STX typed *literally* into C# string literals as separators — made
  `BrowserPanel.cs` **binary to git**: `Bin 36537 -> 64640 bytes`, no diff, no blame, no merge,
  on the 1513-line centre of that session's work. Nothing about the program was wrong, so every
  test stayed green. **Do not reach for `grep` here**: GNU grep matches on NUL-terminated C
  strings, so a NUL cannot appear in a pattern and `grep -P '\x00'` reports a file clean that
  `od -c` shows it sitting in — a false negative shaped like a pass. The fix is always escapes
  (`"\u0000"`), never a `.gitattributes` binary marker, which keeps the bytes and discards the
  diff. The tell is a source file `file(1)` calls `data`.
- `make test ARGS="-run X -v"` — single test / forwarded flags (`ARGS=` is the only
  passthrough syntax `make` accepts).
- `make test-sdk` / `test-shell` / `test-shellcmd` / `test-workbench` — per-package suites.
- **`bin/` is build output, not the tree — rebuild before you measure behaviour with it.**
  On 2026-08-31 `bin/entity-shell` was six days stale and still carried the pre-AP44 refusal,
  so a live check "reproduced" a bug that had been fixed and was one sentence from being
  reported as a regression in a shipped surface. `bin/entity-fetch` *had* been rebuilt, which
  made it worse: two binaries from the same tree disagreed, which reads as a code difference
  between `fetch` and `shellcmd`. The tell is a refusal message you cannot `grep` in the
  source — if the string is not in the tree, you are running an old binary. `make build` first,
  every time, before attributing anything to source.
- **Every build/test target now refuses early if the sibling kernel is missing** (`preflight`,
  added 2026-08-24, AP41). `doctor` had that check from the day it was written and **nothing
  called it**, so cloning this repo on its own produced forty lines of module-resolution spew and
  no cause — measured by someone doing exactly that. The predicate lives once as
  `SIBLING_PRESENT` and is shared with `doctor`. **No suite in this repo can regress
  this**: a suite that runs at all is running in a tree where the sibling resolved, so if you
  touch it, test it the only way that works — `make preflight PARENT=/tmp/no-such-parent`.
- **Entry points, for when you need to actually run the thing:** `make doctor` (prerequisites
  + the sibling kernel — run this first on a strange machine), `make run` (build + REPL;
  `ARGS=` for one-shot), `make gui` / `gui-run` / `gui-build` / `gui-test` (root-level
  passthroughs to `avalonia/`), `make demo` (scripted CLI tour in a throwaway HOME — the
  fastest end-to-end validation that the shipped binary works).
- **`make gui` rebuilds the image; `make gui-run` does not.** Use `gui` after any Go or C#
  change, `gui-run` to launch what is already extracted. Both forward the app's own flags —
  `make gui-run ARGS="--new-identity second-peer"` (double-dash: the .NET frontend does
  not use Go's `flag` spelling). **With no flags the GUI is a PERSISTENT, REACHABLE peer** —
  same peer-id, on-disk SQLite, a listener on `0.0.0.0:9110`, an mDNS announcement — and that
  is the configuration to run; `--ephemeral` asks for the throwaway one. **This bullet said the
  opposite until 2026-09-08**, five months of sessions copied `--identity me` out of it, and
  `--identity` LOADS an existing identity and **fails** when there is none — so the example
  every doc inherited could not work on a first run. `--new-identity` is the creating form.
  `avalonia/README.md` is the full entry-path doc.
  **Both now launch through `run-with-dump.sh`, and the rebuild is the only difference left.**
  Until 2026-09-01 `gui-run` exec'd the bare binary, so whether a session had diagnostics
  depended on which target you happened to type and nothing recorded which. The app now prints
  `external diagnostics: minidump=… perfmap=…` at startup and writes it to the crash trail; **if
  that line says OFF, relaunch armed before analysing anything.**
- **⛔ ✅ `make gui-build` FAILED AT THE BRIDGE STEP WITH `no required module provides package …`
  BECAUSE THE AVALONIA BUILDER WAS THE ONE BUILD PATH HERE WITH NO TOOLCHAIN PIN** (found
  2026-11-23, **fixed the same day**, `toolchain.mk` + `avalonia/Containerfile`). The builder does
  `dnf install golang`, which is unversioned, and fedora:43's has floated **1.25.x → 1.26.11**
  while every other path pins (root `Makefile`: `golang:1.25-bookworm` + `GOTOOLCHAIN=local`, and
  `GOTOOLCHAIN ?= go1.25.1` for native work). **This tree does not compile under go 1.26.**
  ⭐ **The differential, measured both ways:** same tree, same workspace mode — go **1.25.0**
  builds the bridge, go **1.26.11** does not, and `GOTOOLCHAIN=go1.25.1` *inside fedora:43* builds
  it. The pin is now forwarded from `toolchain.mk` to all three `podman build` calls, and the
  `ARG GO_TOOLCHAIN` has **no default**, so a direct `podman build` refuses with the cause named.
  ⭐ **Why the error reads like a broken module graph when it is a toolchain:** under `GOWORK=off`
  go 1.26 says the real thing in one line — `updates to go.mod needed; to update it: go mod tidy`.
  **Workspace mode is what turns that into a dozen per-import `no required module provides
  package` lines naming core-go's files**, which point at the kernel and at `go get`. ⚠ **Do not
  run the `go get` it suggests** — it resolves *latest* (x/crypto v0.54.0, x/sys v0.47.0, newer
  than anything this tree declares). `go mod tidy` records what MVS already selected; `go get`
  goes shopping.
  ⚠ **The 2026-11-22 reading of this was wrong in both directions and cost three sessions**: it
  ruled the Go version OUT and blamed podman's cache mounts. **The mounts were never the variable
  — the no-mounts control arm fails too.** It only looked different because its `go build` was
  piped to `head`, so it died of SIGPIPE at exit **141** instead of 1. And the 350 MB in
  `/var/tmp/buildah-cache-1000/` is **not corrupt**: those are complete, correct extractions of
  the very modules the error names, downloaded by go while resolving candidates for the `go get`
  it was about to print. ⇒ **AP135.**
- **⚠ 17 of this repo's 19 workspace modules have an untidy `go.mod`** (measured 2026-11-23;
  only `entity-serve-cors` and — now — `entitysdk` are clean). It is invisible under the pinned
  1.25.x and fatal under 1.26. `entitysdk`'s was the sharp kind and is fixed: `registry_issue.go`
  **imports `golang.org/x/text/unicode/norm` with no require for `golang.org/x/text` at all**, so
  the module the ecosystem treats as the reference Go SDK could not resolve from outside this
  workspace. **The sweep that finds it is one line per module:**
  `cd <m> && GOWORK=off go mod tidy -diff` — empty output is tidy. A tree-wide tidy is unwritten
  work and the gate that would hold it is owed.
- **Run logs live in `avalonia/run-logs/`, NOT in `dist-native/`** (AP54). `extract` does
  `rm -rf dist-native`, and every build target runs `extract`, so a log written there is deleted
  by the next build — which is what happened to the 2026-09-01 crash's stderr, and it had
  `WB_PANEL_LOG=1`, meaning the complete breadcrumb stream up to the fault was on disk and gone
  before anyone looked. `DOCTRINE-CRASH-FORENSICS` §1 already said *"write artifacts outside
  `dist-native/`"*; we had written that about smoke artifacts and put the run log inside anyway.
  Logs are timestamped, never overwritten: the interesting run is rarely the most recent one.
- `make go ARGS="..."` — escape hatch; `ARGS` carries the subcommand (`vet ./...`,
  `mod tidy`, `env`, …).
- **Avalonia builds go through podman, always** — `cd avalonia && make build && make
  extract`, then `make host-run`. The host has no .NET and never needs it; never `dnf
  install dotnet`. Bridge-only smoke check: `cd avalonia/bridge && CGO_ENABLED=1 go build
  -buildmode=c-shared -o /tmp/libbridge-test.so .`.

## ⛔ The podman collider had TWO WEDGED CONTAINERS standing for six days, and no instrument named them — 2026-11-27

`AGENTS.md` carries the rule *nothing else may run a podman target while a sweep is running*, and it
is written as a rule about **what you do**. The instance that cost us is the one it does not cover:

- `podman ps` on 2026-11-27 found **two abandoned `golang:1.25-bookworm` containers** running
  `make test-each-native`, created **2026-11-21** and **2026-11-25**, both `Up` for days. Each held
  the `:Z` bind mount on this tree.
- Both were **wedged, not working**: `podman top` showed PID 1 (`make`) and **no `go test` child**
  at all. One needed `SIGKILL` after refusing `SIGTERM`.
- ⇒ **Every sweep between 11-21 and 11-27 ran with at least one competing `:Z` mount present**,
  including the all-green tables those sessions published. A session that keeps its own hands off
  podman still collides with a container nobody noticed is still up, and *"I started no second
  container"* is not the same claim as *"no second container is mounted."*

**The fix is an instrument, which is the point.** `make doctor` now has a **competing mounts** row:
it lists any other container built from `$(TOOLCHAIN_IMAGE)`, states the mechanism and the tell (a
suite that "failed" in **0s**, or a missing `.test-logs/<suite>.log`), and prints the `podman stop`
to run. ⇒ **Run `make doctor` before a sweep you intend to quote**, not only on a strange machine.

> ## ✅ SUPERSEDED 2026-11-28 — and the instrument above was pointed the wrong way
>
> **The collider was ours.** `IN_CONTAINER` mounted `$(PARENT)` — all 25 repos in the shared
> workspace — with `:Z`, so every containerized target here relabeled the entire workspace private
> to itself and revoked every other container on the machine. Narrowed to this checkout plus
> `../entity-core-go` (`ro`), with `--security-opt label=disable`; twelve avalonia mounts and
> `gui-drive.sh` went `:Z` → `:z`. Full account in
> `docs/agents/memory/TESTING-AND-SWEEPS.md` (the FIXED-AT-THE-ROOT entry).
>
> ⭐ **The lesson is about the instrument, not the mount.** The `competing mounts` row described
> above filtered on **`$(TOOLCHAIN_IMAGE)` — our own image.** It could therefore only ever find
> *another workbench build*, which encoded the belief that **we were the victim of someone else's
> `:Z`.** On 2026-11-28 it printed `ok  no other container holds a :Z mount on this tree` with
> **nine** foreign containers up, moments before a `make build` of ours would have revoked all of
> them. ⇒ **An instrument built from the wrong causal story reports clean and is switched off**,
> and the two wedged containers above are the same lesson's first half: the row was right that
> something was unmeasured, and wrong about who was doing it. It now checks our own recipe for a
> regrown `:Z`/parent mount, and looks **outward** for anyone mounting the shared parent wholesale.
>
> ⚠ The paragraph below still stands in full — wedged leftovers are unaffected by any of this.

⚠ **Nothing of ours cleans these up on exit.** `podman run --rm` removes a container that *exits*;
a `make` wedged on a dead child never does. If a sweep of yours is interrupted — a cancelled
command, a closed session — **check `podman ps` afterwards**, because the leftover is silent and
outlives the session that made it.

## ⛔ Soak output lives INSIDE the repo, and the repo is the container build context — 12 GB broke `gui-test` on disk, 2026-12-03

**`make gui-test` failed with `no space left on device`, having run zero tests.** The error names
the file, which is the whole diagnosis:

```
writing blob: ... unpacking failed (error: exit status 1; output:
  write /src/entity-workbench-go/.soak-runs/overnight/b/store.db: no space left on device)
```

**The avalonia build's `COPY entity-workbench-go /src/entity-workbench-go` copies the working
directory, and the soak harness writes into `.soak-runs/` inside it.** The 11-30 overnight run had
left **12 GB** there — two peer stores at 5.6 and 5.7 GB, which is the W-30a accumulation finding
sitting on disk as substrate. ⇒ **Every avalonia image build was unpacking 12 GB it has no use for**,
which is also why that build took ~30 minutes instead of its usual few.

- **`.soak-runs/` is correctly `.gitignore`d** (`.gitignore:69`), so nothing was ever committed and
  `git status` was clean throughout. ⛔ **A clean `git status` says nothing about the build context**,
  and that is the transferable half: the two are different questions and only one of them is checked.
- **The final image is multi-stage and was only 985 MB** — so the waste is invisible in
  `podman images` and shows up only as build time, build-context unpack, and disk.
- **The fix applied:** removed `.soak-runs/overnight/{a,b}`, kept the 16 KB
  `overnight-harvest/` (`rounds.tsv`, `samples.tsv`, `store-breakdown.txt`) — **the harvest is the
  finding; the stores are the substrate it was read from**, and `-30-a` had already been routed and
  answered by both arch and core-go. `gui-test` then passed **231 of 231**.
- ⚠ **Not the only contributor, and the other one is NOT ours to clear.** `podman system df` reported
  **135.2 GB of images, 128.8 GB (95%) reclaimable across 843 images** on a 930 GB disk at 96%.
  **Do not prune it** — those layers are shared with two dozen sibling repos' builds, and the
  standing lesson one section up is that we once revoked every container on this machine by treating
  shared state as ours. The operator clears that or nobody does. `[operator, 2026-12-03]` ruled:
  delete ours, leave podman's.

> **The check this owes, and it is not written yet.** `make doctor` should fail — or at least warn —
> when `.soak-runs/` exceeds a GB or so, because the failure it prevents surfaces as a disk error
> inside an unrelated target, half an hour into a build, naming a path nobody was thinking about.
> **Better still, the soak should write outside the repo**, which removes the class rather than
> reporting it. Both are post-release.

## A build break is a window, not a defect — 2026-12-18

**This tree did not compile against the sibling kernel for eight days** (2026-12-11 → 12-18), on
one changed signature: `ext/identity` `Startup` gained `self crypto.PeerID`. The fix was one
argument. **That is not what it cost.**

Two further breaking changes landed behind it, and because nothing here could build, nothing here
could run to see either:

| what landed | what it did, unobserved |
|---|---|
| **L-10** — `local/files` configures no root until the embedder declares the peer's own state (`SetOwnState`) | every `AddRoot` refused → **121 failing tests across three suites, one cause** |
| **FILES Am. 14** — a mounted path binds `app/file-bundle/file`, not `app/files/file` | every delivered file decoded as *not a file record* and was **skipped silently** (`skipped: true, reason: not_a_file_entity`) → 27 two-peer e2e tests each waiting 30 s for a file that was never coming |

And a third thing, which only a build could have found: **`mount` was dead at the shipped binary.**
`StartWatching` needs the peer named, and the only call that named it was `StartReverseWrite` — a
loop this repo deliberately does not run. `entity-shell mount <dir> <prefix>` answered *"start
watcher: local-files: the local peer is not named yet"*. `mount` is what `share`, `accept`, `sync`
and `catchup` all stand on.

> ⭐ **The lesson is about accounting, not about Go.** A build break reads as one item on a list —
> *"tree does not compile"* — and it is priced like one. It is actually **a window in which every
> later upstream change accumulates in silence**, and the longer it is open the less the eventual
> green tells you. Three of the four things found on 12-18 were invisible on 12-17 for exactly one
> reason: the compiler stopped before the tests did.
>
> ⇒ **So the first measurement after a build break is not `make test`, it is `make test-each`** —
> the per-suite table, because the failures will not be in one package, and a `make test` that
> stops at the first failing package will report the smallest of them.

**Corollary, measured twice now:** a sibling's changed exported signature reaches us as a build
failure, which is the *cheap* way for it to arrive. The expensive ones compile. On 12-10 a renamed
404 code compiled and quietly reverted a behaviour; on 12-18 Am. 14's record type compiled and
turned every delivery into a silent skip. **`IsBoundFileType` / `BoundFileRecord`
(`workbench/bound_file_record.go`) is the one door for that question, and the reason it exists is
that this has now happened twice** (L-1, then Am. 14). Three test rows had pinned a literal tag and
went red each time saying the receiver bound the *new* one — they assert through the predicate now.
**A row that must be edited whenever the thing it does not test changes is testing the wrong thing.**
