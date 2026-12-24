# Testing & sweeps

How to get a true reading of the tree's state, which suites lie to you and why, the podman collider, the load-dependent failures, and the harness gates that reach real input.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- ⛔⭐ **RUN THE MUTATION CHECK — a gate for a silent failure is itself the most likely thing to be
  silently broken, and on 2026-11-28 the gate we wrote for one was.** `entity-browser-rust` found
  `FolderFollowerGrants` granting `system/subscription` × `subscribe, **cancel**` where the
  extension dispatches `subscribe` / **`unsubscribe`** (`cancel` is the *input type*'s name). We
  fixed the word and wrote a behavioural gate — a real follower holding only that grant must be
  able to **stop** its watch — and **it passed with the defect restored.** The cause was one layer
  below: `entitysdk`'s `Subscription.Close` declared an `error`, **discarded the unsubscribe's, and
  always returned `nil`**, so `FolderFollow.Stop` could not report a refused cancel and
  `cmdFolderUnfollow`'s *"the subscription could not be cancelled at `<alias>`"* note **could never
  fire**. ⇒ our `folder unfollow` had never cancelled a subscription at a granter, at any seat,
  and every surface said it was fine. ⭐ **The instrument was disarmed one layer below the thing it
  was pointed at**, which is why writing the gate was not enough and restoring the defect was.
  `workbench/files_follower_grant_ops_test.go` now goes green with `unsubscribe` and red with
  `cancel`, carrying the `403`. **Same family as AP145 and as the tripwire that could not fire
  (11-27 (a)): the question is never *did I write a check* but *have I watched it fail*.**
- ⛔⭐ **A shape both ends of a road agree on is a shape neither end checks, and no convergence test
  can find it.** We sent `system/content/get-request` — the kernel's type for `system/content:get`,
  EXTENSION-CONTENT §6.2 — as the params of `app/files:get-request`, which is §4.2's *handler*
  operation taking `{blob_hash, hashes}`. **Every gate stayed green for as long as the defect
  existed**, for three independent reasons: our own holder derives its admission set from the bound
  record and never reads the params' type, so the field was unused and the tag unchecked; every
  test asserted that *the bytes arrived*, which they did; and both halves of the road are one code
  base. It was found the first time a second implementation asked us
  (`400 invalid_params: expected app/files/get-request, got system/content/get-request`). ⇒ **For
  any shape another implementation reads, assert on WHAT YOU PUT ON THE WIRE, not on the outcome.**
  `workbench/files_get_request_params_test.go` wraps the real holder in a recorder and checks the
  params' type tag and that `blob_hash` is the record's `content`. Compare `B-14`'s derive-to-meet
  measurement, which is the same discipline: check the comparand against the *other* seat's value,
  never against your own.
- ⚠ **Do not edit the tree while a sweep runs — the container bind-mounts it live, so the result is
  not a measurement of any single tree state.** Done accidentally on 2026-11-28: `make test-each`
  was started and then three test files were added under it, so whichever package compiled after
  the edit saw a different tree from the ones before. **It is not the podman collider** (that is a
  second `:Z` mount revoking the first, and its tell is a suite failing in 0s) — this one produces
  a plausible, quotable, meaningless table. ⇒ **Freeze the tree, then sweep, and quote only the run
  that started after the last edit.**
- ⛔⭐ **`W-25c-4` WAS OURS, AND THE FOUR ENTRIES BELOW ARE SUPERSEDED — SOLVED 2026-11-27 BY THE
  CAPTURE THEY ASKED FOR.** Read this one; the rest are kept because the way they were wrong is the
  lesson.
  **`entitysdk/app.go` built core-go's `ext/discovery/mdns` backend into a LOCAL VARIABLE,
  registered it, and dropped the reference — so nothing ever called its `Close`.** The watcher
  starts at **registration** (`SetObserveCallback` starts it when the observe hook is non-nil), so
  **every peer with a `ListenAddr` leaked one**, and it is not a passive leak: each browse cycle runs
  `discovery.Handler.observe` → `writeLocked` → `PeerBinder.Bind` → `NamespacedIndex.Set` →
  `NotifyingLocationIndex.Set` → **`SqliteLocationIndex.Set`** → `database/sql` Exec. ⇒ **A closed
  peer's watcher keeps opening and closing connections against its own database file**, and the next
  `Bootstrap` of that path reads `PRAGMA user_version` into a teardown and gets `SQLITE_BUSY`.
  **The capture, in the 2026-11-27 sweep:** **62 live `runWatcher` goroutines out of 85**, six
  descriptors on `store.db`/`-wal`/`-shm` held by **our own** process, and one goroutine inside
  sqlite's `_unixShmUnmap` / `_robust_close` reached from `SqliteLocationIndex.Set` — the defect
  caught mid-write rather than inferred.
  **Fixed:** the backend is retained on `AppPeer` and closed at the top of `AppPeer.Close()`, before
  `peer.Close()`, with the rendezvous backend. **Gated:** `entitysdk/mdns_watcher_lifecycle_test.go`,
  witnessed. Routed as `-27-c`.
  ⚠ **Three lessons, and the first two are about how long we looked in the wrong place.**
  **(a) We filed it against the KERNEL for two sessions and core-go built a fix for it** (*shutdown
  waits for every store writer before the store closes*). Neither their fix nor ours could work,
  because **the writer belonged to a backend the SDK constructs and the peer never sees** — it is
  invisible to any wait the peer performs. *Before filing a lifecycle defect upstream, enumerate the
  goroutines YOUR OWN layer starts and never stops.*
  **(b) ⛔ The 2026-11-25 capture was read as ruling out the goroutine hypothesis, and it was silent
  about it.** It found nothing holding the file and the `-wal`/`-shm` already gone; the entry below
  carries the correct caveat — *"nothing holds it now does not establish what held it then"* — and we
  read past our own sentence. **A negative capture of ONE firing is not a negative about the
  defect.**
  **(c) The instrument was right and the patience was the cost.** The capture harness was built on
  11-25 because *"an instruction to capture something at the moment of failure is worth nothing
  unless the harness captures it"*. It fired twice: once uninformatively, once conclusively. ⇒ A
  capture that comes back empty is not a failed instrument, and deleting it after the first empty
  result would have cost the answer.

- **⭐⛔ `W-25c-4` IS A CLOSE-ORDERING RACE, NOT A GOROUTINE HOLDING THE FILE — MEASURED 2026-11-25
  BY THE CAPTURE, ON ITS FIRST REAL FIRING.** At the refusal, within milliseconds:
  **`lsof` reports no process holding the `db`, and the `/proc/self/fd` scan reports none of ours
  either; the `-wal` and `-shm` are already ABSENT.** A WAL-mode connection has both files while it
  is open, so the previous connection had checkpointed and cleaned up — the close was *complete* by
  the time we looked, yet the `PRAGMA user_version` read a moment earlier got `SQLITE_BUSY`.
  ⇒ **This contradicts the hypothesis both seats were working from.** We and core-go had both been
  reasoning about *a goroutine that cannot be stopped cleanly* (their clock ticker and file
  watcher), and the fix at both ends was **ordering**: their writers before our store close.
  **A goroutine still running would still hold the file a millisecond later. This one does not.**
  One reading consistent with everything: `Close` returns before sqlite has finished releasing, so
  a fast `Bootstrap` meets the tail of the previous close. **Untested — do not repeat it as the
  mechanism.**
  ⚠ *Nothing holds it now* does not establish *what held it then*, and the entry says so on
  purpose. The instrument is `shellboot/store_holders_capture_test.go`, it runs on every sweep, and
  it is exercised by its own row so its first real firing is never its first execution.

- **🔧 BOTH HALVES OF `W-25c-4` ARE NOW BUILT, AND IT IS STILL NOT FIXED — 2026-11-25.** core-go
  built the kernel half (`9ce1095d`, `298c636b`: *shutdown waits for every store writer before the
  store closes*), and we built ours: **`entitysdk/app.go` closes the sqlite handle through
  `peer.WithFinalCloseFunc`, not `peer.WithCloseFunc`.** The distinction is the whole bug —
  an ordinary close func runs *while* the async-dispatch pool still has in-flight jobs and while
  later close funcs are still stopping goroutines, so the file closes under its own writers.
  ⛔ **Do not read either half as a fix claim, and do not read a green run as evidence.** The
  failure is intermittent (fail, fail, pass, across three core-go tips) and **nobody has a
  reproducer**, so a passing sweep is exactly what it did before. **The `lsof` capture is still
  ours and still owed**, and it is a `t.Cleanup` on that test running `lsof` against its own temp
  dir on failure — not another sentence asking a future session to be quick.
  ⚠ **And the test failed again on 2026-11-25 for an unrelated reason**, which is the trap: it read
  *"the migrated peer still cannot receive a file"*, which was the `app/files/file` decode cascade,
  **not `database is locked`**. ⇒ *This test now has two distinct failure modes and only one of them
  is W-25c-4. Read the message before counting it as a recurrence.*

- **⛔ IT RECURRED THE SAME DAY, AND THAT RETIRES THE WORD "FLAKE" FOR IT — 2026-11-25, second
  instance.** `make test-shellboot` against core-go `dev` @ `0d17d577`: **one failure in 435.9 s,
  and it is the same test** — `TestHandlerGrantMigration_RestartMigratesTheInstalledGrant`,
  `bootstrap 2 … database is locked (5) (SQLITE_BUSY)` reading `PRAGMA user_version`. Two
  instances, two different core-go tips, one test, one mechanism. ⇒ **this is now a standing
  defect with a named cause, not a retry candidate**, and it is `W-25c-4` to core-go: the clock
  ticker and the file watcher cannot be stopped cleanly, with the same flaw as the
  subscription-engine shutdown we already fixed.
  ⚠ **And the very next run PASSED — `shellboot` green in 437 s in the 10:15 full sweep, at a third
  core-go tip (`a28cbce4`). So it is RECURRING AND INTERMITTENT, which are not the same claim as
  recurring.** Say both or the entry reads as *it reproduces now*, and the next session wastes a
  run discovering that it does not. Three data points: fail, fail, pass. **What that rules out is
  "it was a one-off"; what it does not give us is a reproducer**, so the ticket stays
  evidence-for-the-pair and the `lsof` capture is still the thing worth building.
  ⚠ **And the one thing the previous entry asked for was NOT captured, so say so:** the entry says
  *capture which goroutine still has the file open (`lsof` on the temp dir at the moment of
  failure)*, and this run was a background sweep that was long finished by the time it was read.
  **An instruction to capture something at the moment of failure is worth nothing unless the
  harness captures it** — the next step is a `t.Cleanup` on that test that runs `lsof` on its own
  temp dir when it fails, not another sentence telling a future session to be quick.

- **⚠ `shellboot` FAILED ONCE WITH `database is locked` AT A SECOND BOOTSTRAP, AFTER A `Close` THAT
  RETURNED `nil` — DID NOT REPRODUCE, AND IT HAS A NAMED MECHANISM — 2026-11-25.**
  `TestHandlerGrantMigration_RestartMigratesTheInstalledGrant`, in the full `-race` suite:
  `close 1` succeeded, and `Bootstrap` of the same `store.db` then answered
  `503 storage_version_read_failed … database is locked (5) (SQLITE_BUSY)`. **Passes alone
  `-count=3`; the full suite re-run at the same commit is green, 437s.** So it is not deterministic
  and it is **not** bisected — bisecting a failure that does not reproduce measures noise.
  ⛔ **But it is not filed as *a flake*, because the symptom has a mechanism somebody has already
  named:** a store handle outliving a `Close` that reported success. core-go's 2026-11-24 review
  says **two more parts of their kernel cannot be stopped cleanly — the clock ticker and the file
  watcher — with the same flaw as the subscription-engine shutdown** we had just fixed
  (`entitysdk/app.go` now calls `Engine.Stop`, which waits). A goroutine still holding the sqlite
  file after `Close` returns is exactly what that produces. ⇒ **if this recurs, it is evidence for
  that pair rather than a retry candidate**, and the thing to capture is which goroutine still has
  the file open (`lsof` on the temp dir at the moment of failure), not another run.


- **⛔⭐ EDITING THE TREE WHILE A SWEEP RUNS VOIDS THE SWEEP, AND THE TABLE IT PRINTS LOOKS
  EXACTLY AS AUTHORITATIVE AS A GOOD ONE.** `make test-each` **bind-mounts the live working
  directory**, and each suite compiles when its turn comes — so a sweep started at one tree reports
  on as many trees as you edited while it ran. 2026-11-23: `sdk PASS 261s` was measured **before**
  the session's `entitysdk` edits, `shellcmd FAIL` **after** the `shellcmd` ones, and the table says
  nothing about which. ⇒ **A sweep is a measurement of a tree, so the tree must hold still.** Start
  it when you are done, or treat the result as void and re-run — and **say which you did**, because
  *"ten of eleven green"* over a moving tree is not a claim anybody can check.
- **⛔ `TempDir RemoveAll cleanup: directory not empty` IS A FAILING SUITE WITH NO FAILING
  ASSERTION, AND IT IS A LOAD SYMPTOM.** 2026-11-23, `TestStage4_CaseF_ConcurrentSameFile`: the
  suite went red, every assertion in the test passed, and the only red line was `testing.go:1369`
  reporting that Go's own `t.TempDir` cleanup could not remove the directory. **A watcher was still
  writing into it**, which happens when the machine is loaded enough that shutdown and cleanup
  interleave. It passed in isolation on the next run, including the diagnostic it exists to surface.
  ⚠ **Do not read the test's own `t.Logf` output as the cause** — this one logs a `DIVERGED
  (finding)` line **by design**, as a diagnostic that does not fail, so the log reads like a product
  defect and the actual failure is four lines further down in the harness. ⇒ **When a suite is red,
  grep for `--- FAIL` and then read what is UNDER it**: `RemoveAll cleanup`, a timeout, or a panic
  in a goroutine are the harness failing, not the product.
  ⭐ **2026-12-10: `TestBootstrap_ANameDisclosingConfigDoesNotStopTheBoot` (shellboot) joined the
  set, so this is a SHAPE and not one test's quirk.** Same signature exactly — suite red, every
  assertion passed, the only error line `testing.go:1369 … directory not empty`, and a long,
  alarming `warning: the stored resolver-config discloses names …` printed above it that the test
  emits **on purpose** (it is the condition under test). Both red suites in that sweep were this,
  both passed alone, and the delta from the green sweep 40 minutes earlier touched neither path.
  ⇒ Two different suites now produce "red with no failing assertion, preceded by a deliberate
  diagnostic that reads like the cause". Expect a third; check the error line first.
  ⭐ **Where it reproduces, measured rather than guessed — and the first two answers were both
  wrong:** it fails in a **full-suite** run (twice) and **passes alone, natively AND inside the
  sweep's own container.** So it is neither self-inflicted load (the first guess, from one isolated
  native pass) nor podman (the second, from two container failures). ⇒ **`FAILS IN SUITE, PASSES
  ALONE` is its own category** and it is worth checking before either of the usual two.
  **The mechanism, traced:** `t.TempDir()` is registered before `t.Cleanup(ap.Close)` so `Close`
  does run first (cleanups are LIFO) — but `AppPeer.Close` **cancels** the subscription engine's
  context rather than waiting on it, `workbench.BlobResolveHandler` has no quiesce, and the
  localfiles watcher carries a **2000 ms debounce**. An in-flight cross-peer materialization then
  re-creates a file in the directory `RemoveAll` has already walked. It only bites when the
  materialization actually fires, which is scheduling-dependent — which is why the suite, not the
  environment, is the variable. ⇒ **`Close()` does not hand back a quiescent peer**, and that is
  the real finding under the flake.
- **⛔ ELEVEN SUITES REPORTING `FAIL 0s` IS NOT ALWAYS THE PODMAN COLLIDER — READ ONE LOG BEFORE
  YOU BLAME THE ENVIRONMENT.** 2026-11-21 opened with exactly the documented tell (every suite red
  in 0–3 s) and **no second `:Z` mount existed**; `.test-logs/sdk.log` said
  `not enough arguments in call to bo.subEngine.Load`. ⇒ **a sibling-kernel signature change
  presents identically to the collider at the summary level and differently in the first log.**
  The discriminator is one `cat`: the collider leaves a *missing* or permission-denied log, a
  compile break leaves a log with Go errors in it. ⚠ And the same day showed the other half: **the
  sibling moved TWICE while one session ran** (core-go `6d917cd4` → `1448fac8` in 25 minutes,
  three commits of it breaking or renaming what we call), so a sweep that began green-compiling can
  stop mid-run. **Record the sibling tip beside your own when you record a sweep** — *green at X*
  is a fact about X **over** a named `entity-core-go`, and on a day like this one it is a fact with
  a 25-minute shelf life.
- **⭐ A FAILURE THAT PRINTS A STATUS AND NOT THE KERNEL'S SENTENCE COSTS A DAY, AND THE SENTENCE
  WAS IN HAND.** Two of the three long-standing `entitysdk` reds reported `subscribe: status=500`
  and `delivery wraps unexpected type: system/protocol/error` — both had the
  `system/protocol/error` entity, carrying the code and the message that name the cause, and threw
  it away. Rendering them (`entitysdk/refusal_text_test.go`, `refusalOf` / `refusalOfEntity`)
  turned a day-old *"probably a stale rig, unverified"* into `500: subscribe: no caller capability
  in the request context` on the first run, and `version_not_found: base version not found` on the
  second — **both fixed the same hour.** ⇒ **assert on a status, render the refusal.** This is the
  standing complaint in this file (*a convergence test that cannot say why the hop refused sends
  every session back to reading kernel source*) with a helper to end it.
- **⛔ BEFORE YOU WIDEN A SWEEP: MAKE IT FAIL FIRST, AND CHECK THAT ITS POSITIVE CANNOT BE PRODUCED
  BY A COMMENT.** `make reachability`'s noun arm asked *"is this `workbench/` noun reached from a
  second non-test file"* by grepping each file whole, so a `[WriteFilesFile]` in **another file's
  doc comment** satisfied it. With all three new `files/`-plane calls renamed out of `shellcmd/`,
  the target still printed **`ok` at the same subject count** — the gate reporting a model as
  shipped on the strength of prose describing it. The same minute showed the companion half: the
  arm's verb vocabulary was `Create|List|Load|Save|Remove`, so four newly-added models were
  outside its corpus entirely and nothing had ever looked at them. ⚠ **Its own FLOOR did not
  protect it**: a floor proves the corpus is non-empty, never that it is the right corpus, and the
  subjects it counted were real. Full entry and the rule: **AP123** in the discipline charter. The
  mutation check is the enforcement and **is not automated** — rename a `workbench.<Verb><Noun>`
  call out of `shellcmd/`, confirm the target reports that noun and exits 1, and put the result in
  the commit.


- **`make test-each` is the target to reach for when you want to know the state of the
  tree.** It runs every suite **to completion** regardless of failures, prints a pass/fail
  table with per-suite timings, leaves logs in `.test-logs/`, and exits non-zero if any
  failed. ~12 min.
- **⛔ A PANICKING TEST MAKES EVEN `test-each`'s FAILURE LIST A LOWER BOUND — *per suite*, which is
  the one gap the target does not close.** `test-each` runs every **suite** to completion, so it is
  immune to the `make test` problem; it is **not** immune to a panic *inside* one suite. A panic
  takes down the whole test binary, so every test in that package that had not yet run **never
  runs and is never reported**. Measured 2026-11-12: a sweep listed **4** sdk failures with a
  `panic: index out of range` among them; the four were fixed, the sweep re-run, and a **fifth**
  test in the same package failed for the identical cause — it had simply been downstream of the
  panic. ⚠ **The tell is a `panic:` anywhere in `.test-logs/<suite>.log`**, and the correct response
  is *fix the panic, then disbelieve that suite's list until it has been re-run* — not *fix the four
  named tests*. ⇒ **When a sweep names a cause, grep the tree for the cause rather than fixing the
  named tests one at a time.** `grep -rn '\.Assign('` found all seven call sites in a second and
  would have found the fifth before the re-run. And prefer a checked length over
  `result.Slice[0]` even in a test: the index panic reported as a crash in our SDK, hid four later
  tests, and said nothing about the kernel having started answering differently.
- `make test` — full sweep (`-race -count=1`); `entitysdk`/`shellcmd` slowest; pin tests
  live in `entitysdk`.
- **AP15 is about fail-fast REPORTING, not about `make`** — the same defect lives inside any
  test that loops. `TestAxis1Equivalence_Differential` swept 300 cases and `t.Fatalf`'d on the
  first divergence, so the tree reported **one** for three days when there were **three**. The
  tell is `Fatalf`/`break`/`return` inside a range over cases, corpora or fixtures: **the count
  it yields is a lower bound.** Collect, then report. And if you waive a known failure, waive a
  *signature* and pin the instance set, so a fourth instance is not silently absorbed and the
  waiver fails when the defect goes away.
- **A probe that does not reproduce the failing shape refutes nothing** (AP43). The same three
  divergences had a correct diagnosis, which we then retracted on two probes that ran cleanly
  and were about the wrong position — an out-of-range index in a *consumed* position, where both
  engines were already correct, when the defect lived only at a *closure-result* position. The
  cause went back to "unknown" in a published CHANGELOG for a day. **Before a refutation retires
  an explanation, show the probe reaches the mechanism**: name the position/branch the hypothesis
  predicts will fail, and demonstrate a failing run before the fix rather than only a passing one
  after. *"I measured it and the explanation is dead"* is a far more expensive claim than
  *"nobody has measured this"*, and it travels faster because it sounds more rigorous.
- **When two implementations disagree on GENERATED input, the generated input is the evidence** —
  reach for this first, not after a round of hypotheses. Regenerate at the fixed seed, dump the
  IR of each diverging case, then **evaluate every subnode on both engines, children first, and
  print the deepest disagreement.** One throwaway test file converted three days of "cause
  unknown" into a named position in a spec, in one run. The scaffolding is deliberately not kept
  in the tree; it is twenty minutes to rewrite and it is wrong to maintain a debugger as a test.
- **`make test` STOPS at the first failing package, and `-k` does not cross the container**
  (`test` = `IN_CONTAINER make test-native`, so `make -k test` still aborts at the first
  sub-target). **Never quote a failure count taken from a red `make test` run** — it is a
  lower bound covering one package. This is **AP15** — we routed "shell and shellboot are
  green" to another repo when they had 26 failures between them, and reported `entitysdk` as
  5 when it was 171. `make test-each` exists precisely so the correct thing is also the easy
  thing; it replaces the hand-typed `for t in sdk inspect …; do make test-$t; done` loop this
  file used to make you remember.
- ## ✅ FIXED AT THE ROOT, 2026-11-28 — the `:Z` collider was OURS, and it is gone
  **For three months this file's loudest rule was *nothing else may run a podman target while a
  sweep is running*. That rule was a description of our own bug, written from the losing end.**
  `IN_CONTAINER` bind-mounted `$(PARENT)` — **the whole shared workspace, all 25 repos** — with
  the `:Z` suffix, which relabels a directory *private to one container* and **revokes every
  other container's access to it**, including containers that have been running for days. So
  every containerized target here claimed all 25 repos and knocked over whatever else was
  building. It killed a neighbour's Apalache run, which is what finally got it diagnosed
  (by meta-systems, 2026-11-28).
  - **The fix is organizational, and that is the part worth keeping:** mount what the build
    *reads*, not the directory that happens to contain it. `IN_CONTAINER` now mounts this
    checkout plus `../entity-core-go` (**`ro`** — the sibling's read-only-from-here rule is now
    enforced by the environment instead of remembered), and adds `--security-opt label=disable`,
    which is also why **nobody else's `:Z` can revoke us any more either.** The twelve avalonia
    mounts and `gui-drive.sh` moved `:Z` → `:z` (shared); they only ever mounted our own
    directories, so the SELinux backstop stays on there.
  - ⚠ **The machine-wide switch (`label = false` in `containers.conf`) is deliberately NOT
    set.** It drops the backstop for every container on the box to fix a problem that lived in
    two of our Makefiles.
  - ⭐ **`scripts/twopeer-gui.sh` had already worked all of this out and written it in its
    header** — shared vs private label, the revocation, even a pointer at this rule — while the
    Makefiles it was warning about kept doing it. **A finding recorded next to one call site is
    not a fix**, which is this file's own standing rule (*an entry that could become a check
    should become one*) failing in the one place nobody checked.
  - **`make doctor` now carries both halves as checks**: one asserts our own recipe has not
    regrown a `:Z` or a parent mount, the other looks **outward** for any container mounting the
    shared parent wholesale. The old check filtered on *our own toolchain image* — so it printed
    `ok  no other container holds a :Z mount on this tree` while nine foreign containers were up
    and about to lose their mounts to us. **It was built on the assumption that we were the
    victim**, and that assumption is why it could not see the thing it was for.
- **What survives of the old rule, for a different reason.** Running two heavy podman targets at
  once is still a bad idea, but the reason is now **load**, not SELinux: several failures here
  are load-dependent (next bullet), so a concurrent sweep buys you reds you then have to chase.
  Prefer serial. **The old tells are no longer symptoms of this cause** — a suite that "failed"
  in **0s** or a missing `.test-logs/<suite>.log` now means something else, and on 2026-09-07 a
  session mis-read that presentation (9 of 10 suites `FAIL 0s`, no logs) as a catastrophic
  regression. Historical presentation, for recognition only: `.test-logs/<suite>.log: Permission
  denied` while the log itself said `ok`. (Measured 2026-08-21, fixed 2026-11-28.)
- **Some failures are load-dependent** — `TestE2E_Bidirectional_BurstWrites_NoFS` fails under
  full-suite load and passes when run alone, so a targeted re-run is **not** evidence a
  `test-each` failure was spurious. Check `docs/STATUS.md`'s green line before
  attributing a red suite to your own diff.
  **`TestStage3_F9_SelfLoop_SinglePeer` is the second one** (added 2026-09-11), and it is the
  instructive one because *the failing arm is a real assertion about a real invariant*: it reports
  `Δentities=11 Δbindings=1 … RUNAWAY LOOP. F9 has regressed`, which reads as a serious regression
  rather than as a flake, and its own message sends you to two named source lines that are fine.
  ⚠ **Confirmed again 2026-11-19 with a new trigger worth knowing: a podman sweep you KILLED is
  still load.** It failed in a targeted `-run 'TestLocalFiles|TestMount|TestStage'` batch started
  seconds after `TaskStop` on a `test-each`, then passed twice on the identical command once the
  containers were actually gone. **`podman` returning the prompt is not the machine being idle** —
  wait for the container to exit before you measure anything.
  **`TestM3Baseline_ConcurrentEditLeavesBothWritesOnTheChain` is the third** (added 2026-09-15), and
  it is the one whose failure text is most likely to send you to a specification. It reports
  *"the receiver's chain has 2 transitions; §1.1a requires both writes to be recorded at DISTINCT
  chain positions"* — a named normative clause, apparently violated. What is measured: it failed in
  one `test-each` and **passed in a second full-suite run at the same commit**, `-count=6` alone is
  6/6, and the whole `shellboot` suite alone is green. Two full-suite runs at one commit disagreeing
  is this tree's documented discriminator, so treat it as load-dependent **and note that the
  mechanism is NOT established** — what we know is the disagreement, not the cause. The likely
  shape is already written down two bullets from here: *a fact established by reading a mutable
  structure once is a fact about that instant*, and this test reads the chain immediately after the
  delivery it is about, so a delivery still in flight reads as a missing chain position. **Do not
  quote it as a §1.1a finding without a second full-suite run.**
  **`-count=12` reproduces it on a clean tree**, which is the check that settles it in a minute —
  and note that *passing alone* did not, because one run of a 1-in-12 flake is not a measurement.
  **The procedure that actually converged: loop the suspect test with `-count=N` at your HEAD AND
  at `HEAD~1`, and compare the failure SIGNATURE, not the pass/fail.** A single full-suite run at
  each is one observation each way and settles nothing; two full-suite runs at the same commit
  disagreed with each other here. **So a red count taken from one run is a lower bound even when
  the suite completed** — that is AP15 with no `Fatalf` in sight, and both numbers in a scorecard
  row got quoted as facts before a second run contradicted them.
- ⏳ **ONE FIXTURE IN THIS TREE EXPIRES ON A WALL CLOCK, and it went off on 2026-09-20.**
  `fetch/testdata/crossimpl-rust-federation/` is another implementation's frozen emission whose
  bindings carry a real **30-day TTL**; it was cut on **2026-08-21**, so from 2026-09-20 the four
  `shellcmd` browse tests (`TestShellOpenPrintsThePageAndTheChain`, `…WhereReportsTheAuthority`,
  `…SitesIsTheSignedKeySet`, `…BackCrossesPublishers`) fail at `binding freshness` **and will keep
  failing until somebody re-cuts the fixture** — it does not heal, and re-running proves nothing.
  So **the sweep baseline is 8 failures in 2 suites, not 4**: the documented 4 (three `entitysdk`
  continuation reds plus `shellcmd`'s `TestInstallRevisionMirrorChain_…`, tracked as core-go row
  23) *plus* these four. Check the date before you attribute any of the four to your diff.
  **The guard is already the right shape** — `requireFixtureUnexpired` (`shellcmd/cmd_browse_test.go`)
  turns the rot into a message naming the fix, and the expiry check itself is measured on a clock
  it controls in `fetch`'s `TestFedExpiredBindingIsRefused`, so nothing here is untested. What is
  missing is **a source of re-cuts**: their `dist-federation/` is a gitignored build artifact, so
  no commit anywhere contains these bytes and the repair needs the counterpart to emit one.
  Routed 2026-09-20. **The general shape worth carrying: a fixture with a TTL is a test that
  passes today and fails on a date nobody wrote down** — and the one who finds it first is
  usually a stranger who just cloned the release.
  ✅ **Resolved 2026-11-04 — this entry is kept for its lesson, not as a current state.** The
  fixture was replaced by `fetch/testdata/crossimpl-rust-registry-federation/`, a byte-identical
  copy of the other implementation's now-*committed* corpus, with a 365-day TTL; **it expires
  2027-10-02**, and its provenance file beside it says so in its first lines. The four browse
  tests are green on it, and the old directory is gone from the tree. Before you attribute a
  `binding freshness` red to your diff, check that date.
- **`test-publish` and `test-fetch` are the CDN corridor's two ends**, and both joined
  `test-native` on 2026-08-19. Before that `fetch` had no target and `publish` was outside the
  sweep, which is how the two halves drifted four ways apart with every suite green (AP21/D22).
- **`make crossimpl-go` is the LIVE cross-impl consume leg** (`scripts/crossimpl-go.sh`) — it
  stands `entity-core-go`'s federation publisher up in its own container on a podman bridge
  (their script, unmodified) and drives our verifying consumer at it from a second container on
  that bridge: manifest → signature → CHAMP trie walk → leaves. **Deliberately outside
  `test-native`** — it needs podman and a buildable sibling checkout, and a sweep target that
  can go red for a neighbour's reasons teaches people to ignore the sweep. First green
  2026-08-20. What a green run claims (and, more importantly, what it does not) is in the
  script header; do not restate it looser anywhere else.
- **`make consume-live` drives the naming chain at the LIVE public federation**
  (`scripts/consume-live.sh`) — enumerate a registry by walking its signed root, resolve every
  name through §6a.4 in full, follow one through to verified page bytes on a second domain
  under a different key. **Outside `test-native`** for `crossimpl-go`'s reason, one step
  stronger: it reaches the public internet. The registry pin is the one fact supplied out of
  band and is **not** read from the origin — that is the whole point of a pin. What a green run
  claims (and does not) is in the script header; do not restate it looser. First green
  2026-08-30, and it is the only gate in this repo that can see AP44's shape at all.
- **`make -C avalonia smoke-xvfb-click` is the real-input gate under the X11 platform**, and
  `make -C avalonia crash-hunt` is its unattended form (sweeps seeds, stops at the first
  crash, prints the replay command). Most drivers in this repo call the model method
  *under* the control — `SiteViewPanel.NavigateForTests`, `HandlerBrowserModel`, the window
  driver — so **none of them can execute input dispatch, hit-testing, focus transfer, or any
  handler that runs before a panel's own code.** That blind spot hid a fatal crash for a
  month across four "negative" repro attempts (STATUS, 2026-08-21). Clicks are seeded and
  every coordinate is logged, so a crashing run replays: `CLICK_SEED=n`.
  **It does real DRAGS as of 2026-09-01** (`DRAG_PCT`, default 40, half of them near-vertical
  because that is the scrollbar-thumb shape). Before that it pressed and released at one point,
  so pointer capture, a motion stream to a captured element, and a scrollbar thumb were all
  outside its reach — and the 2026-09-01 SIGSEGV happened on the render thread during a
  scrollbar drag, i.e. in the one region neither this harness nor the headless drag tests
  covered. `DRAG_PCT=0` is the control arm.
- **`make gui-drive` presses a NAMED button in the real app and reads the window back** — the
  rung between the click fuzz (real input, random coordinates, no assertions) and the headless
  suite (assertions, no X11, no render thread). `scripts/gui-drive.sh` runs the shipped binary
  under Xvfb + openbox and drives it over a socket; `avalonia/frontend/UiDriver.cs` is the
  automation server, enabled only by `WB_UI_DRIVER` and announced on stderr when it is.
  **There is no Selenium for this stack and it is measured, not assumed**: Avalonia 11.2.3's X11
  backend ships no AT-SPI bridge (`strings Avalonia.X11.dll | grep -ci atspi` = 0), so the
  accessibility tree `dogtail`/`pyatspi` would drive does not exist; Appium and FlaUI are
  Windows-only. **The driver RESOLVES and READS; it does not synthesise input** — it turns
  *"the Share button"* into a screen rectangle and **xdotool** does the pressing, through the same
  X server the fuzz uses, because a fabricated pointer event skips the dispatch/hit-test/capture
  layers where the 2026-08-21 SIGSEGV landed. A missing xdotool is an **error**, never a fallback
  to invoking the handler. Address controls by `AutomationProperties.AutomationId` (real
  accessibility metadata, not a test channel); text selectors work without them, so adoption is
  incremental. **An ambiguous selector is refused rather than resolved to the first match** —
  `Button:Share` matches both "Share a folder…" and "Share", and guessing would make a scenario's
  meaning depend on visual-tree order. Two rules the spike earned the hard way: a subtree-text
  read must **skip what is not effectively visible**, or a prose assertion passes on text nobody
  can see (it did, on a section the Sync panel hides until an offer arrives); and a failed
  redirection on `exec` is **fatal** to a non-interactive shell, so `if exec 3<>/dev/tcp/…` cannot
  be retried in a loop — probe in a subshell, and believe the port only when a `ping` comes back,
  because rootless podman accepts a connection on a published port before anything is listening.
  **What a green run does NOT claim: two peers, a network, permissions, a restart, or anything
  about sharing.** That is `scripts/twopeer-gui.sh`, which is owed and does not exist.
- **`make twopeer-gui` is the SHARING GATE FOR THE BINARY THE OPERATOR OPENS** — `twopeer-sync`
  aimed at the GUI. Two real Avalonia apps, two containers, one real TCP network, real grants (no
  `--open-access`; a wildcard deletes the permission stage while everything downstream stays green,
  AP63). The address is **typed** into the Connections panel, the share and the accept are **real
  clicks**, and every file assertion is on **bytes on disk on the receiving side**. 74 checks.
  Three rules it earned: **pin the layout** (`WB_LAYOUT` takes a *path* to a layout file) so the
  panels under test are not below the fold — a scrolled-out control still has layout and still
  reports a screen coordinate, so an unguarded driver clicks the chrome at that pixel and says
  `ok`; **scope a waiver to the instance** — phase 11 restarts BOTH peers, which is the case
  documented to *work*, so the first-change waiver belongs only to phase 12's asymmetric restart,
  and `known_ok` shouts if it ever starts passing; and **say when the thing under test died** —
  a peer that SIGSEGVs mid-run otherwise presents as a dozen unrelated panel bugs.
  **`type` REPORTS WHAT THE CONTROL HOLDS, NOT WHAT XDOTOOL SENT** (D25, third instance —
  added 2026-09-08). It used to return `{"typed": "<what we sent>"}`, which is a receipt for
  keystrokes leaving the driver: on 2026-09-08 a run typed a receiving directory into an offer
  card, reported success, and the app accepted into its pre-filled default — **9 of 74 failed**,
  every one a file missing from a path nobody had ever accepted into, and the transcript could
  not distinguish *"the app ignored the operator"* from *"the input never arrived"*. The driver
  now reads the control back and returns `text`/`mismatch`; the scenario asserts it **before
  pressing Accept**, so the failure is named where it happens. A mismatch is **advisory in the
  driver and asserted by the caller** — a control may legitimately transform its input, and a
  driver refusing on that blocks scenarios that work. **The re-run was 74 · 0 · 1 known-open,
  and nothing was changed that affects whether keystrokes land** — so treat this shape of red as
  the harness first, and know the intermittency is still there.
- **For anything above the platform, the headless suite can drive real input too, and it is
  much cheaper** (added 2026-08-21). `Avalonia.Headless`'s `MouseDown` / `MouseUp` /
  `KeyPressQwerty` run the genuine route — hit test, capture, class **and** instance handlers —
  in ordinary xunit. `ProgramPanelInputTests` is the worked example: it clicks the on-screen
  d-pad at its hit-tested coordinates and asserts on **program state** (the cursor's cell index
  read out of the rendered display list), and it found two shipped defects in its first run.
  Reach for xvfb when the suspect is *below* Avalonia (Boundary D/G); reach for headless first
  otherwise.
- **`Show()` is not a layout pass, and a headless test that skips one cannot see container
  teardown** (AP46's transferable half). `BrowserPanelTests` mounted a `Window`, called `Show()`,
  populated a list and cleared it — and never realized a container, so the crash path was
  *unreachable* from the suite while it reported 74/74. If a test's assertion depends on
  virtualization, recycling, or anything a panel does when items go away, call `UpdateLayout()`
  between the populate and the clear (`BrowserPanel.Settle` now does this for every browser test).
  Generalise: **constructing the world is not running it** — cf. AP36, where writing an input port
  and calling `tickOnce()` yourself could not see the queue.
- **No suite in this repo may reach the public internet.** The Avalonia headless container has
  egress, and on 2026-08-31 a start-up registry pin turned six BrowserPanel tests red against
  the **live** registry's peer-id where the frozen fixture's was expected. A suite whose result
  depends on a remote host is not measuring this tree, and it fails for someone else's reasons —
  the same argument that keeps `crossimpl-go` and `consume-live` out of `test-native`. The
  browser's start-up pin is suppressed assembly-wide in `BridgeFixture`; the policy itself is
  covered in `workbench/browse_config_test.go`, where it lives. Note the trap that makes this
  easy to get wrong: **`WB_NO_AUTOPIN` and friends do not work from a test.** Go captures its
  environment once at process start, so a C# `Environment.SetEnvironmentVariable` never reaches
  `os.Getenv` in the bridge — env vars are for launching the app, and in-process control needs an
  in-process flag (`BrowserPanel.AutoPinOnOpen`).
- **A derived UI property is not a completion signal** (AP32). A headless test that settles on
  "the button re-enabled" returns in the window between the bridge call returning and the
  goroutine entering the operation, and then asserts against an empty view — green, measuring
  nothing. Wait on the bridge handle's monotonic `ops` counter instead.
- **A PANEL TEST ASSERTS INSIDE ITS OWN ROW, because the fixture peer is SHARED and other tests
  write real state to it** (AP70). Every headless panel test runs against
  `BridgeFixture.DefaultPeer` — one peer for the whole assembly — and `SharePanelAcceptDirectoryTests`
  accepts a folder into a temp directory on it. So any panel that reads real declarations renders
  rows your test did not create, and an assertion phrased over *the panel* is really phrased over
  everything every other test in the assembly has ever done to that peer. It bit both ways in one
  run: a negative assertion failed on somebody else's row (which reads as a product defect and is
  not), and a positive one passed on somebody else's row while its own seed could not express the
  case the test was named after. Use `RowTextsFor` / `FindButtonInRow`, and **when a seed helper
  cannot express the distinction the test name claims, fix the helper** — otherwise the test is
  decoration. The tell: only the NEGATIVE assertion can catch this, because contamination only
  ever adds matching rows.
- **Perf measurement:** `modernc.org/sqlite` under `-race` is ~17× slower — perf benches
  must override the default flags (`GOTEST_FLAGS="-count=1"`); never trust SQL bench numbers
  taken with `-race`. To reconcile store/index count discrepancies, `SqliteStore.DB()` lets
  you `SELECT` the `entities` table directly.
- ⛔ **2026-11-06: THE COUNT HELD AT 5 AND ONE OF THE FIVE WAS REPLACED.** This is the entry to
  read before trusting any sweep number, because it is the failure mode a count cannot show you.
  `entitysdk` still reports **5**, but only **four** name `missing_deliver_token`; the fifth is
  `TestTreeFollow_DeepTreeConvergence`, naming **`snapshot_not_found`** (`G3 NOT closed by
  tree:extract+tree:merge: only 0/50 leaves materialized`). It is **deterministic — 2/2 with
  `-count=2` alone**, so it is not one of the load-dependent set below, and it is **not** the
  disclosed continuation blocker. Candidate cause is the kernel's 2026-11-05 merge-ordering change
  — *"one merge's identity arrivals are judged once, after its last binding"*, which introduced a
  `WriteScope` around `tree:merge`'s bind loop — because it touched `core/tree/operations.go`, the
  only file raising `snapshot_not_found`, at the merge arm. **Not bisected** (that tree is
  read-only from here); routed as `ROUTING-2026-11-06-d-entity-core-go-…`, where the SHA is cited,
  since routing packets are internal. ⇒ **"Same number as last time, all known" is not a
  reading — enumerate the test NAMES and their error CODES, every time.** We would have carried the
  wrong sentence into a handoff if this file had not already said *before quoting a count, note
  which of these you are looking at.*
  **And the same sweep is why a stale counterpart watermark matters even when nothing is addressed
  to you:** core-go's sat five weeks behind, their outbox never named us once in 145 packets, and
  the substrate still moved underneath. A clean outbox scan answers *what am I owed*, not *what
  moved under me.*
- ⭐ **`TestStage4_CaseF_ConcurrentSameFile` is the SIXTH (2026-11-11), and it is the one whose
  failure output points at the wrong line entirely.** The discriminator was applied: it failed one
  `test-each` and the next full sweep at **the same commit** was `all 11 suites green`, `EXIT=0`.
  ⛔ **What the log shows first is not what failed.** It prints
  `DIVERGED (finding): peers ended with different content … each kept OWN content. See
  FEEDBACK-STAGE-4-CONCURRENT-SAMEFILE.md` — which reads as a two-peer convergence regression with
  a routed feedback document behind it, and sends you to arch. **It is a `t.Logf`.** That test
  deliberately reports convergence-or-divergence as a *finding, not a failure*
  (`cmd_stage4_case_f_concurrent_test.go`, the comment says so), so it cannot fail the run.
  The only error in the block is four lines further down and belongs to the framework:
  `testing.go:1369: TempDir RemoveAll cleanup: unlinkat /tmp/TestStage4_…: directory not empty` —
  a **teardown race**, where a watcher goroutine writes into the temp directory after the body
  ends and before `t.TempDir`'s cleanup runs. Nothing about conflicts, nothing about the protocol.
  ⇒ **Read to the end of a failing test's block and find the line that is an ERROR rather than a
  log.** `grep -A25 'FAIL: <name>'` and then look for `testing.go:` or a `t.Error`/`t.Fatal`
  frame; a diagnostic `t.Logf` above it will be more specific, more alarming and irrelevant. This
  is the third entry in this file about a failure message that sends you to the wrong place, and
  the first where the misleading text is one the test author wrote on purpose and correctly.
- ⛔ **The seventh load-dependent red (2026-11-11, third session) is ANONYMOUS, and that is the
  finding.** `make test-shellcmd` went red at `b35fd6e` — a commit whose only `shellcmd` change was
  a comment — and a second full run of the same suite at the same commit was **green (347s)**, which
  is this tree's discriminator. So the verdict is load-dependent. **Which test failed is unknown and
  unrecoverable**, because the run was launched as `make test-shellcmd 2>&1 | tail -5` in the
  background: the exit status and the three `FAIL` lines survived and **every `--- FAIL` line, every
  assertion message and the whole log did not.** The one part of a test run you are guaranteed to
  need is the part a `tail` discards.
  ⇒ **Never pipe a test run through `head`/`tail` when you are not watching it.** Redirect the whole
  thing to a file and tail the FILE (`make test-shellcmd > /tmp/run.log 2>&1`, then grep it). `make
  test-each` already does this for you — `.test-logs/<suite>.log` per suite — which is a further
  reason to prefer it over a bare per-package run for anything you intend to quote. ⚠ And note what
  the loss costs beyond this entry: a red whose test is unnamed cannot be compared against the six
  known load-dependent ones, so it can neither join one of them nor be ruled out as a seventh
  distinct failure. **This entry is a placeholder for a measurement, not a measurement.**

- **`shellboot`'s two 2026-11-06 failures are the fourth and fifth load-dependent ones.**
  `TestRelationship_SurvivesRestart_WithNoOperatorAction` and
  `TestBootstrap_ANameDisclosingConfigDoesNotStopTheBoot` failed inside `test-each` and the whole
  suite alone is **green (401s)**, with the two `3/3` alone. ⚠ **The first one's failure text is a
  `-race` report inside core-go** (`core/protocol/asyncpool.go`: `Stop` at `:138` writing while
  `Submit`→`start` at `:74-75` reads, under `Peer.Close()`), which reads far more alarming than a
  flake — *and the file has not changed since core-go's initial public release*, so the race is
  latent and load-exposed rather than new. The second is a `TempDir RemoveAll … directory not
  empty` cleanup error. **Neither is a regression and neither is a reason to doubt a diff**: check
  the suite alone before attributing either.
- **The baseline moved on 2026-11-04 and one whole CLASS of it is gone: 5 failures in 1 suite
  (`entitysdk`), all the disclosed cross-peer continuation blocker** (`missing_deliver_token`).
  It had been 9 in 2 suites, of which **four were an expired cross-implementation fixture** —
  red since 2026-09-20 for a date rather than a defect. Before quoting a count, note which of
  these you are looking at: a continuation failure names `missing_deliver_token` in its
  lost-error marker, and a fixture failure names `binding freshness` / `past issued_at + ttl` and
  tells you how to re-cut in its own message.
- ⛔ **A frozen fixture with a TTL is a test that passes today and fails on a date nobody wrote
  down** (AP120's corollary, and `B-15` coming back to us from the other side). Two rules, both
  cheap: **write the EXPIRY where a person scanning the tree sees it**, not the cut date — the
  other is arithmetic nobody does — and **cut from bytes that are COMMITTED somewhere.** Our old
  federation fixture was a copy of the other implementation's *gitignored* `dist-federation/`, so
  no commit in any repo held those bytes: drift in it was undetectable and the only provenance it
  could claim was *"the tree it was cut beside."* The replacement is byte-identical to their
  committed vectors corpus, so `diff -r` IS the provenance claim —
  `fetch/testdata/crossimpl-rust-registry-federation-PROVENANCE.md` carries the command, the
  expiry (**2027-10-02**) and the upstream commit.
- ⭐ **A self-retiring test whose exit condition depends on data the test itself owns can never
  retire** (AP120). `TestKernelCannotDecodeARustBinding` pinned a divergence, said in its own
  words what would retire it, and measured a frozen fixture carrying the obsolete form — so it
  passed for sixteen weeks after the divergence was ruled and fixed, **with the agreement
  assertions it displaced switched off the whole time.** When you write a tripwire for somebody
  else's defect, ask what moves when they fix it: a refusal they emit moves (AP116), a fixture you
  froze does not. And when a tripwire fires, read its message — this one came with its own
  retirement instructions and they were correct.
- ⭐ **WRITE THE PLAN'S EXPECTATION AS AN ASSERTION, NOT AS A COMMENT — IT IS HOW THE PLAN GETS
  CORRECTED** (2026-11-06, the `files/` spike). The design note said a `doc/*` entity would fail
  the local-files decode and render as size 0, and that sentence was about to be committed as a
  justifying comment beside the new code. Written instead as `TestRowAdaptersDoNotCrossDecode`, it
  **failed on its first run**: the decode succeeds, because the helper never checks `ent.Type` and
  the two records share enough field tags to align. The belief was wrong, the risk was the opposite
  of what we had written down (a silently *correct-looking* wrong read, not a visible zero), and
  the comment would have shipped as documentation of a hazard that does not exist while the real
  one went unnamed.
  ⇒ **A spike's stated expectation is a test waiting to be typed.** The cost is one test; the
  return is that `METHODOLOGY` A1 (*trace a value before you theorize*) gets applied to your own
  design rationale and not just to a bug report. Keep the correction in the test's comment —
  `TestRowAdaptersDoNotCrossDecode` records that it failed first and why, so nobody re-derives the
  wrong hazard from the fixed code.
- ⛔ **An exit code can belong to the wrapper rather than to the tests. Read the names.** A suite
  run that is backgrounded, piped, or wrapped in anything reports *that* process's status, and a
  harness which successfully captured a failing run exits **0** for having succeeded at capturing
  it. This file's standing rule — never quote a failure count you did not read — has a sharper
  corollary: **never quote a PASS you did not read either.** It happened here on 2026-11-11: a
  backgrounded `make test-sdk` was read as green off `exit code 0` and reported as green, with
  `FAIL entity-workbench-go/entitysdk` four lines above it in the same output.
  ⇒ The only readings that mean anything are `--- FAIL:` lines, the per-package `ok` / `FAIL`
  table, and the suite table `make test-each` prints. `grep -cE '^--- FAIL'` is the number; an exit
  status is not.
- ⭐ **A tripwire's instructions will tell you to delete it. Invert it instead.** The honest gate for
  *a field we need does not exist upstream yet* asserts the **upstream condition** — the kernel's
  own struct — rather than a boolean we control, so it cannot confuse *they have not shipped it*
  with *we have not adopted it*. Such a test is written to go red on success, and its failure
  message carries the adoption steps, usually ending *"and delete this test."*
  **Deleting it is how an adoption silently un-adopts.** Invert it: make it assert that the
  adoption holds, and assert it **by reading the value back from the kernel after a real
  operation**, never from the literal in our own source — the source literal is the tempting
  assertion and it passes while the write drops the field on the floor. Worked instance:
  `TestWGO4_TheRetentionFlagDoesNotExistToSetYet` → `TestWGO4_EveryMountedRootDeclaresRetainContent`,
  which mounts a real directory and decodes the config the handler persisted.

## 2026-11-17: the sweep went red with no diff of ours — the KERNEL moved, and the previous green was against a different one

⛔ **`make test-sdk` is red at `cbe6446` with two failures, and `cbe6446` is the commit the previous
handoff recorded as *all 11 suites PASS*.** Nothing in this repo changed between those two
readings.

```
--- FAIL: TestTreeFollow_DeepTreeConvergence          (G3 NOT closed: 0/50 leaves materialized)
--- FAIL: TestTreeFollowSinceWiring_RevisionFetchDiff (bob's mirror did not converge)
```

**The discriminator, and run it in this order.** Before attributing a red to anything, **stash your
own working tree and re-run** — that is what separates *my edit broke it* from *the substrate
moved*, and it costs one command. Both reproduced identically with the session's edits stashed.

**Then establish WHICH kernel the green was taken against.** The handoff's green was at core-go
`e135b1bc`; the tip on disk was `c96f11d6`. ⇒ **a repo tip is only half of a measurement here** —
*green at `cbe6446`* is not a fact about `cbe6446`, it is a fact about `cbe6446` **over** a named
`entity-core-go`. **Record both SHAs when you record a sweep**, or the next session cannot tell a
regression from a substrate move.

**Narrowing it without touching their tree** (`git diff --stat` across their range is read-only and
free): `core/tree`, `core/store` and `ext/revision` are **untouched** across `e135b1bc..c96f11d6`;
what moved is `core/protocol/{outbound_authz,carried,carried_request,local_presenting,execute}.go`,
`core/peer/remote.go` and `ext/subscription/delivery.go` — the `-I` authority/presenting round.
Tree-follow dispatches `tree:extract` + `tree:merge` **at a remote peer**, so the candidate is what
an outbound dispatch now presents. **Not bisected** — their tree is read-only from here. Routed as
`A-G7` in `ROUTING-2026-11-17-b-entity-core-go-…`.

⚠ **Our own instrumentation gap, and it is the reason this is a report rather than a diagnosis:
both tests print the symptom (`0/50 leaves`) and no refusal code.** `TestTreeFollow_DeepTreeConvergence`
named `snapshot_not_found` in its 2026-11-06 incident and names nothing now. **Fix the harness
before the next attempt** — a convergence test that cannot say *why* the hop refused sends every
session back to reading kernel source.

⇒ and the standing line, earned again: **a clean outbox scan answers *what am I owed*, not *what
moved under me*.** 29 core-go packets across this window, not one naming us, and two suites went red.

## ⛔ Two fixture properties that delete a code path from this suite (2026-11-22)

- **≤ 64 KiB.** `local/files:read` includes a file's chunks inline at or below
  `types.MinChunkSize` (CONTENT §4.3). Every fixture file in this repo is a line of text, so the
  whole `get-request` leg of the mount byte road was unexercised while 21 suites went green on
  it. **Any delivery arm that matters needs a fixture above the threshold**
  (`shellboot/mount_byte_road_largefile_test.go`, 3 MiB).
- **`*.bin` (and `*.exe *.so *.o *.a *.class *.pyc`, `.git`, `node_modules`, `target`, `dist`,
  `build`, `vendor`, `.venv`, `__pycache__`).** `shellcmd.defaultMountExclude` is applied by
  **every** mount unless the caller passes `-exclude`. A fixture with one of those names is never
  ingested, so a sync arm over it measures nothing — and a NEGATIVE arm passes. Use `.dat` or
  `.txt`. Cost: one debugging round, caught only because the positive arm failed beside it.

⇒ **D30**, and the review question in the charter's §3: *what property of the fixture would make
this arm vacuous?*

## Keep the whole output of a suite you are about to read

`make test-shellcmd 2>&1 | tail -30` discards the `--- FAIL` list and keeps the final log lines,
which are kernel trace, so a 6-minute run produces no usable information and has to be repeated.
`make test-each` writes `.test-logs/<suite>.log` for exactly this reason — **prefer it**, or
`grep -E '^--- FAIL|^ok|^FAIL'` rather than `tail`.

⛔ **Repeated 2026-11-28, and the repeat has a cause worth naming: a BACKGROUND run's pipeline is
written minutes before anybody reads it.** A four-package run was launched with `| tail -25`, came
back `FAIL entity-workbench-go/shellcmd` — and the 25 lines kept were kernel trace, so **which test
failed is simply not recoverable** and the suite had to be re-run (it passed alone, 286 s). When the
command is in the foreground the cost of `tail` is obvious because you are watching it; when it is
backgrounded, the decision and the consequence are separated by the whole rest of the session. ⇒
**Redirect a background run to a FILE and grep the file** (`> /tmp/<suite>.log 2>&1`, then
`grep -E '^--- FAIL|^ok|^FAIL'`); never pipe one through `tail`. The output you did not keep is the
only evidence that run will ever produce.

## ⛔ A gate's witness must be the state it is waiting FOR — AP142, 2026-11-27

**`TestFilesGetResponseMirrorsKernelShape` was green on the day it existed to fail.** It guarded
`FilesGetResponseData`, a deliberate two-day mirror of the kernel's content-response carrying D-1's
`deferred` and D-5's `too_large` while no kernel had them, and its header said so: *"fails the day
the kernel grows the fields, which is the signal to delete this."* core-go landed them (K1 step 2)
and nothing rang. It compared our encoding with the kernel's using **only `found` and `missing`**,
and both new fields are `omitempty`.

**The expensive part is where the blind spot came from.** It is the *same fact* that made the mirror
safe to ship — the kernel's own doc says *"an empty one encodes byte-identically"* — so the safety
argument and the alarm's failure were one property, written a paragraph apart in the same file, by
the same session. Nobody was careless; the witness was chosen from the pre-condition.

⇒ **Write the witness in the post-condition's terms.** `TestKernelResponseCarriesTheTwoBudgetFields`
encodes with both fields **set**, asserts the keys are on the wire, and round-trips them through the
kernel's own decoder — so it fails if a kernel ever *drops* them too, which is the same silence in
the other direction.

⚠ **This is the second control of ours to report clean while switched off**; the first was
`CANONICAL-DOCS.toml`'s `kind` vocabulary silently ignoring an unknown value. **Two shapes, one
class: a check whose green is compatible with the thing it watches for.** A third instance makes it
a discipline. The question to ask of any new gate, beside D30's: *what would this print if the thing
it watches for had already happened?*

## ⛔ The FILES folder road had no harness at all until 2026-11-27 — and `twopeer-sync` is not it

**`make folder-sync-ws` is the integration gate for file sync. `make twopeer-sync` is not, and the
two are easy to confuse because both say *sync*.** twopeer-sync drives the **mount / share** road.
The `folder` verbs — `folder new / versions / write / share / follow / follows`, the records `pull`
plus the `app/files` byte leg that `APP-CONVENTION-FILES` Amendment 10 specifies — **had never been
driven by any harness.** Every gate for them was an in-process Go test in `workbench/`: two peers in
one heap on loopback.

Two things that costs, both measured the day the harness existed:

- **An in-process gate cannot reach `shellboot.BringUpListener`.** The ws `Addr()` defect — a
  ws-bound peer advertising and announcing nothing — lived exactly there, while every `workbench`
  ws test passed, because those call `ListenWebSocketReady` directly. **Same shape as the `-listen`
  flag that accepted an address and bound no socket:** wired everywhere except in the binary an
  operator runs. That is now three instances of that shape in this repo (`-listen`,
  `BlobResolveHandler`, `Engine.Load`) plus this one.
- **Transport coverage was a single point.** `twopeer-sync.sh` and `threepeer-sync.sh` both pass a
  bare `0.0.0.0:$PORT`, which `parseListenAddr` classifies as **tcp**, and every `ws://` test in the
  tree was unit-level — address parsing, profile shape, scheme routing. **No folder, no pull and no
  byte leg had ever crossed a WebSocket**, which is the only transport a browser peer can offer and
  therefore the only one FILES increment 1 can use.

⚠ **Before quoting either harness, check which road it drives.** A green `twopeer-sync` is not
evidence about `folder follow`, and neither is evidence about another implementation: both run two
`entity-workbench-go` peers.

## ⛔ Assert on what the subject HOLDS, not on how it describes its last run — AP145, 2026-11-27

**The folder harness passed a phase while the peer under test held nothing.** It waited for
`folder follows` to print *"every file is on this device"* — deliberately, because
`folderFollowRunLine`'s own header says it *"never reports a run as simply fine"*, which made the
sentence look like a safe witness. It printed, and `folder show` on that same peer seconds later
answered *"nothing is bound at `files/…/.folder` and its prefix is empty."*

The cause was a `remote_empty` run falling through to the default arm. **But the transferable part is
the witness, not the bug:** a rendered sentence is a *description*, and a description is produced by
the same code whose behaviour is under test. When the harness trusts it, **the surface's wording
becomes the gate's correctness condition** — so a future reword silently changes what the gate
asserts, in either direction.

⇒ **Poll for the artifact.** `wait_for_show` asks `folder show` for the filename; the fetch **count**
is in the run-line pattern so the arm cannot be satisfied by a run that fetched nothing. The
precedent was already in the tree — `twopeer-sync`'s header argues for comparing **bytes on disk**
rather than counting tree entries, *"a count passes while the operator's folder is empty"* — and the
folder harness, written months later, did not inherit it because the folder road has no disk.

⚠ **Third member of AP142's class** (*a check whose green is compatible with the thing it watches
for*), and the first outside unit tests. Filed as a shape of **D30** rather than a new discipline,
because D30 already says to name the property that would make an arm vacuous.

## Start a sweep after the last edit, not before the last third of the work

`make test-each` runs in podman over a **bind mount of the live tree**, so a suite that begins before
an edit compiles different code from one that begins after it. A sweep started to "use the time"
while work continues produces a table that is not about any one tree state, and the honest handling
is to re-run — which costs more than waiting would have. 2026-11-27: one full ~12-minute sweep
discarded unquoted for exactly this reason.

**This is the same coupling that bit us from a NEIGHBOUR's tree on 11-25** (`AP138`'s second half:
22 of 23 reds met core-go's uncommitted branch). Self-inflicted is the easier version — it has one
owner.

## ⭐ Gate a SIBLING's fix at your own seat — the `replace` directive makes their regression yours, with no commit of yours (2026-11-28)

Every `go.mod` here resolves `entity-core-go` through a `replace` to the sibling working tree. So a
kernel fix arrives in our build **the moment they commit it**, and so does its regression — in a
tree whose `git log` shows nothing. A packet saying *we fixed it* is their claim about their gate,
and their gate cannot assert anything about our road.

**2026-11-28, both halves in one day.** We routed `findRootMapping`'s prefix-form defect (a mount
registered relatively was unreachable from a top-level dispatch, `404 no_root_mapping` naming a path
plainly under it); core-go fixed it within hours, and their fix was **two-sided** —
`resolveFSPath` trimmed the prefix the same way, so an *absolutely* registered mount was broken from
the reverse-write road, which is the half this seat never saw. We added
`TestARelativeRootPrefixIsReachableFromADispatchedWrite` rather than updating a comment, and it is
green. ⇒ **When a sibling fixes something you routed, the adoption is a gate on YOUR road, not a
status edit.** Cheap test, and it is the only thing that converts *they said so* into *we measured
it* — the standard `[ADR-0012]` applies to our own claims too.

## ⚠ An adopted fix INVERTS the gate that pinned the degradation — rewrite it, keep its history, do not delete it (2026-11-28)

`TestBringUpListener_WebSocketEphemeralDoesNotPublishAPortItCannotRead` existed to pin *honesty, not
success*: a ws listener's ephemeral port could not be read back (core-go's `Peer.Addr()` covers the
TCP listener only), so the requirement was to publish **no** profile and say why, rather than
advertise `ws://host:0/ws` to a counterpart mid-run. `W-27f-1` was routed, core-go built
`Peer.WebSocketAddrs`, and adopting it made that arm fail **on exactly the two lines that encoded
the degradation** — `PortUnknown` true, and a summary saying *cannot read back*.

- **That red is the gate working.** It is the signal that the condition it was written for is gone,
  and the cheapest confirmation that the adoption actually reached the consumers.
- **Rename and invert it in place** (`…EphemeralPublishesThePortTheKernelChose`), and keep the
  history in the header: the next reader needs to know the assertion once pointed the other way, or
  the inversion looks like someone weakening a test.
- ⚠ **Do not delete the degraded path** — `ListenAddrForDiscovery`'s empty return still governs the
  window before a bind completes. What changed is which road reaches it.

## ⛔⭐ A COUNT THRESHOLD IS NOT A LOOP DETECTOR — judge the shape, and the series was already being sampled (2026-11-28)

`TestStage3_F9_SelfLoop_SinglePeer` samples entity growth every 500 ms for 5 s after one user write,
and then threw the series away: the verdict read the **last value** against `finalEntities <= 10`.
Under load (this suite running concurrently with `shellboot`) the plateau came in at **11**, and at
**12** on the commit before — so the gate printed *"RUNAWAY LOOP. F9 has regressed"* about samples
that were **flat from 2 s to 4.5 s**.

- **Bisected across the session boundary, identical both sides**, which is the only reason it was not
  attributed to that session's diff: the threshold is load-sensitive, the suppression is not. ⇒ never
  label a red pre-existing without this, and never label one *yours* without it either.
- ⭐ **A runaway loop is defined by growth that does not stop.** The unsuppressed version of this
  produced ~2,200 entities in the same window **and was still climbing**. The rule is now *still
  climbing at the end of the window* (last sample minus the one 1.5 s earlier) **or** a ceiling 50×
  above the healthy plateau — and the plateau is still reported when it drifts, because 4 → 12 is
  worth seeing even though it is not a loop.
- **The general form:** when a check already samples a series, a threshold on one point of it is
  strictly weaker than the shape, and it fails in the direction that wastes a session. Same lesson
  the folder throughput probe landed on the same day from the other end — *the quarters are the
  instrument, not the average.*

## ⚠ A gate that names two fix sites may witness only one — and this one does (2026-11-28)

Both F9 tests name their two fix sites in the passing output: the kernel's
`reverseTracker.markWritten` and `workbench/blob_resolve.go`'s `already_current` short-circuit.
**Disarm the workbench half (`if false &&`) and both tests stay green with the plateau unmoved** —
the kernel suppresses the loop on its own in this topology, so a regression in our half is
unwitnessed and the comfort the output gives about site 2 is unearned. AP142's class. **The missing
arm is a topology where the kernel's suppression cannot apply, not a tighter threshold on this one**
— and the cheap check that found it is the one worth repeating: *disarm each named fix site in turn
and see whether the gate notices.*

## ⭐ Split a cross-impl corpus's pins by what a coming cutover can MOVE — the relational half does not wait (2026-12-08)

Built for `APP-CONVENTION-FILE-BUNDLE`'s name
(`entitysdk/filebundle/internal/corpus/`), and the reasoning generalizes to any fixture set facing
a format change.

**The situation.** A corpus has to be computed in `EXTENSION-CONTENT` v3.9's blob shape, which
moves **every blob hash once**, and arch's instruction is that it computes in that shape from the
start so nothing it pins is computed twice. The shape has not landed. The obvious conclusion — the
whole corpus is blocked — **is wrong, and acting on it would have idled the work for weeks.**

**The split that unblocks it:**

| pin | what it is | moved by the cutover? |
|---|---|---|
| **absolute** | a hash — a blob's, or a name computed over hashes | **yes** |
| **relational** | *case A and case B have the same name* / *different names* | ⭐ **no** |
| **refusal** | the `(path, rule)` pairs a malformed input is refused with | **no** |

**Why relational pins survive.** The cutover moves both sides of an equality the same way. More
strongly here: each relation's two cases differ by a *flag*, a *path*, a *redundant entry* or a
*deletion marker* — never by a blob — so **the boolean is invariant under which hash fills a label,
and two implementations can compute relations on their own placeholders with no agreement about
hash values at all.**

> **And the relations were where the rules lived.** Every claim the convention marks *"authored;
> not yet exercised"* about its naming rules is a relation: a redundant entry does not change a
> name, deletion history does not, an executable flag does, normalization is forbidden. **The
> absolute values are the part that waits; the rules are not.** 13 claims went from blocked to
> ready-for-a-counterpart by reclassifying them.

**The generalization worth keeping:** *before declaring a fixture set blocked on a format change,
ask which of its claims the change can actually move.* A claim about a relationship between two
fixtures usually survives a change that moves both.

**Three more rules this corpus earned, each now a check rather than prose:**

- ⛔ **A shared manifest must carry NO computed value, and that is a gate** — scan the serialized
  manifest for hash-shaped strings and answer-key field names
  (`TestTheManifestCarriesNoComputedValue`, falsified by leaking one in). A second stack handed an
  expected hash stops being an independent oracle and becomes a stack debugging until it matches:
  **cohort consistency wearing convergence's clothes.** It is destroyed by one helpful-looking
  field in a diff, which is why it is a test and not a convention.
- ⛔ **Reconcile must take TWO results files, and must catch *agreed and wrong*.** Two
  implementations matching on a value the rules forbid is not agreement — and it is not
  hypothetical: it is the shape of `BR-08i-1`, where two mirrored bugs made six corridor gates
  pass across two stacks. Provide no verb that computes and reconciles in one step.
- ⛔ **A language's standard PRNG is not a specification.** *"Random bytes from a named seed"*
  gives Go, Rust and Python three different streams from one integer seed — three corpora, and a
  mismatch that reads as a chunker disagreement. State a construction instead:
  `SHA256(seed_utf8 || u64le(i/32))[i mod 32]`, which every stack already has, and test it for
  **prefix stability** so two stacks generating in different block sizes agree.

**And one honest-reporting shape:** the pending pins say *why*, and the test asserting they are
pending is written to **fail when the shape lands** — the failure is the signal to compute. A
pending entry with no stated reason reads as an oversight and gets filled in by somebody.

---

## `make test-each` reports the truth; a pipe can throw it away (2026-12-09)

⛔ **Never pipe a sweep through `tail`/`grep` without `set -o pipefail`.** `make test-each 2>&1 |
tail -40` reports the exit status of `tail`, which is **0**, and the agent harness recorded
*"completed (exit code 0)"* for a run whose own last two lines were `make: *** Error 1` /
`Error 2`. The sweep was honest — `sdk FAIL` was printed in its table, the Makefile propagated
non-zero, and `.test-logs/sdk.log` held the three failures. The *measurement* was lossy.

This matters more than a shell footnote because of what the surrounding habit is: this file's
whole point is *"read before quoting any failure count,"* and the counts here are usually read
from a pipeline. A pipeline that cannot go red is the same class of instrument as the oracle that
reported a broken publish arm clean (`BR-08i-1`): it answers, it answers cheaply, and it cannot
say no. **Either `set -o pipefail`, or read `.test-logs/` and the printed table rather than the
exit code** — and prefer the table, since it names *which* suite.
