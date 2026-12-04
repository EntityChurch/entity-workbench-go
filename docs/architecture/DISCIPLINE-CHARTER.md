# Discipline charter — entity-workbench-go

Canonical. Living doc — edit in place as understanding evolves.
This is **the** rule set for the workbench-go project.

The charter has three jobs:

1. Name the rules we hold ourselves to (the D-disciplines).
2. Give us a checklist to run on every diff (the review questions).
3. Pin the bug classes we've already paid for so we don't pay again
   (the anti-pattern catalog).

Anything you propose in this repo is measured against this charter.
If a proposal violates a discipline, the proposal changes — or the
discipline does, with an explicit edit here and a reason.

---

## 1. What we're standing on

The workbench-go project is the **substrate-supporting application**
for the entity-system on the Go side. We ship:

- `entitysdk/` — the ergonomic SDK layer (will eventually move out).
- `workbench/` — **renderer-neutral models** (`wb.LogFilterModel`,
  `wb.TreeBrowserModel`, `wb.MarkdownFilesModel`, etc.). Every
  panel-shaped surface across every renderer is backed by one
  of these.
- `shellcmd/` — verb dispatch + cross-renderer integration.
- `shellboot/` — boot wiring shared by all renderers.
- `entity-shell` — the primary CLI (per `SHELL-DIRECTION.md`).
- `entity-console` — the Bubble-Tea TUI.
- `entity-avalonia` — the Phase-I Avalonia/.NET desktop renderer.

**The two-renderer fact.** Both `entity-console` and `entity-avalonia`
are presentation layers over the same `workbench/` models. A
`wb.TreeBrowserModel` instance backs `console/tree_view.go` AND
`avalonia/frontend/Panels/TreeViewPanel.cs`. Features land in
`workbench/`; renderers do nothing but present. **This is the
load-bearing structural invariant of the project** — formalized as
D18.

**Maintenance posture (the asymmetry we accept).**

| Renderer | Posture | Why |
|----------|---------|-----|
| `entity-avalonia` | **Actively developed** (Phase I). New panels, new patterns, new framework discoveries land here. The `GUIDE-AVALONIA-PANEL-PATTERNS.md` recipes + `MODEL-AVALONIA-RUNTIME.md` are Avalonia-specific. | The desktop renderer is where the architectural surface (multi-peer, rich rendering, real UI threading) is being exercised; that's where the bugs surface and the disciplines get earned. |
| `entity-console` | **Passively maintained.** Inherits every `wb.*Model` change at compile time via Go's type system. No active feature development. Tview's primitives (`TextView` scrollback, `TreeView` widget) don't share Avalonia's failure modes — no per-block paint recursion, no compositor batch pipeline, no GC-handle race. No parallel patterns guide owed. | The TUI's value is the SSH / headless / single-peer use case. Keeping it green via `make build` is cheap; rewriting it for every model contract change is expensive and pointless when nothing has earned the work. |
| `entity-shell` | **Primary CLI** (per `SHELL-DIRECTION.md`). Verb dispatch only — not a renderer in the panel sense, but a shellcmd consumer. | Verbs are the shared substrate that BOTH `entity-console` (interactively) and `entity-avalonia` (via bridge) drive through. Features land here when they have a verb shape. |

**The gate that holds D18 honest.** `make build` from the repo root
must keep all three binaries (`entity-shell`, `entity-console`,
`entity-publish` + friends) compiling. A model contract change that
breaks `entity-console` is a discipline signal — either the model
broke its contract (fix the model) or the renderer's adaptation has
drifted (fix the renderer in the same commit). Running just
`make test-workbench` is necessary but not sufficient; the
two-renderer **compile gate** is the cheapest D18 enforcement we
have today.

Stacked layer view (deepest at bottom, ours at top):

```
L8  entity-core-go              (peer, store, protocol — upstream)
L7  entity-workbench-go         (entitysdk, shellcmd, shellboot — ours)
L6  Go c-shared bridge          (cgo + JSON envelopes — ours)
L5  C# bridge surface           (DllImport, delegates, GCHandle)
L4  App + panels (C#)           (MainWindow, PeerView, MarkdownView)
L3  Avalonia.Controls           (UserControl, Inlines, ScrollViewer)
L2  Avalonia.Skia / X11         (real paint pipeline)
L1  libSkiaSharp + HarfBuzz     (native rendering)
L0  X11 (or Wayland) / Xvfb     (display server)
```

L4-L7 we wrote. L5-L6 is our contract — implicit, becoming explicit.
L0-L3 we discover by crashing. This charter is the discipline that
turns "discover by crashing" into "discover by reading and modeling."

The companion runtime model (`MODEL-AVALONIA-RUNTIME.md`) is where
L0-L3's actual behavior gets documented forensically.

---

## 2. The 28 disciplines

D1-D11 are inherited verbatim from the entity-OS discipline charter
(originating in godot-entity-core-rust, ratified by egui-entity-core-rust).
They are stack-agnostic; they govern how we use the substrate.

D12-D24 are native to our stack (Avalonia + .NET + cgo + Go + the
two-renderer architecture). They are **earned** by shipped bugs and
explicit feedback episodes. Each cites the commit or pin that proved
we needed it.

### Inherited from the entity-OS layer (D1-D11)

| #   | Rule | How to apply |
|-----|------|--------------|
| D1  | Use the kernel; don't reinvent extensions | Reactivity → subscription. Audit → history. Lookup → query. Long ops → continuation. If we built our own dispatcher, our own watch loop, our own cache layer — we did it wrong. |
| D2  | L1 dispatch is the default; L0 is the back door | App writes go through `shellcmd` verbs (validated). Raw `tree:put` / direct `Store` access is exceptional, named, and gated. |
| D3  | Capability-typed dispatch (surface present) | Verbs declare `required_capability`. Contexts carry held-cap sets. Fail closed. Permissive default OK today; the surface must exist. |
| D4  | Bounded interfaces; one channel does one thing | Action dispatch dispatches actions. Selection sinks carry selection. Panel hosts host panels. No god channels. No "events" enum that grows forever. |
| D5  | Declarative composition; boot dependencies declared | Every renderer's boot path lists its dependencies (peer manager, bridge, panel registry, shell pump). Missing dep fails at boot, not at first use. |
| D6  | Per-host namespaces formalized | Per-window namespace resolves panel mounts, action targets, selection sinks. Cross-window via explicit handle, not global lookup. |
| D7  | Kernel keeps working when apps misbehave | **Symmetric state.** Every push has a paired pop. Every subscribe has a paired unsubscribe. Every open has a paired close. A panel crash must never crash the host. |
| D8  | Trust the spec; surface drift, don't normalize it | Spec is read *against* code, not *as* code. File questions to `docs/outbox/`; don't paper over with workarounds. (See `feedback_verify_protocol_claims`, `feedback_check_spec_before_extending`.) |
| D9  | Memory & store accounting | **Runtime:** every add has a paired remove identified at the same change OR an explicit exemption. **Persistence:** every entity write has a writer / reader-at-boot / GC story OR exemption. |
| D10 | Real-session coverage | Cross-boot + headed + real-store paths for load-bearing changes. Headless green is necessary, not sufficient. Eight crash-hunt commits proved this on the Avalonia side. |
| D11 | Inventory-boundary declaration (meta) | At audit open: name what's in scope **and what's not.** Findings that surface outside the boundary extend the boundary for the next audit. |

### Native to our stack — earned by shipped bugs (D12-D17, D19-D24) and feedback episodes (D18)

**D12 — Cross-language lifetime accounting.**
*Source:* the cgo + GCHandle FFI discipline.
*Why:* every C# delegate handed across the cgo boundary lives on the
.NET GC heap; Go holds it as a raw function pointer. If the .NET GC
collects it while Go still has the pointer, the next call SIGSEGVs.
Conversely, every Go panic that crosses cgo without a recover aborts
the host process. **The two heaps don't know about each other.**
*How:* every delegate handed to Go is `GCHandle.Alloc`-pinned for the
lifetime of the Go-side use. Every cgo export that touches the store
defers `recoverToErrorEnvelope`. Goroutine cleanup joins via a
`wakeDoneCh` before the C# side releases the GCHandle.
*Enforcement:* grep `GetFunctionPointerForDelegate` in C# — each must
be paired with a `GCHandle.Alloc` in the same scope or registered to
a long-lived `Bridge.handles` list. Grep `//export ` in Go — each
must defer `recoverToErrorEnvelope`.
*Grounded by:* commits `958b3fe`, `f95c0c6` (AP2, AP3).

**D13 — UI-thread / dispatcher integrity.**
*Source:* the Avalonia dispatcher contract.
*Why:* Avalonia has one UI thread; all visual-tree mutation and all
input dispatch run on it. Any operation that scales with input size
(parse, attach, layout, network) **must** yield the dispatcher at
frame cadence. A blocked UI thread is indistinguishable from a hung
app. A panic during paint takes the whole window down with no
managed dump.
*How:* operations >5 ms emit in batches; between batches the
dispatcher is `Post`-ed at `Background` priority so input/scroll/paint
interleave. Render work is cancellation-aware (a new render
cancels the in-flight one). No `Wait()` / `Result` on Task in any
panel code path that runs on the UI thread.
*Enforcement:* grep `.Result\|.Wait(\|GetAwaiter().GetResult()` in
`avalonia/frontend/` — each must be justified or removed. New render
pipelines lift the `MarkdownViewPanel.SwapBody` shape: chunked emit
+ cancellation token + adaptive batch sizing.
*Grounded by:* commits `7d92934`, `8b3963e`, and the still-open
PHASE-I-RELIABILITY-PLAN follow-on #4 (AP8, AP9).

**D14 — Cross-language IPC discipline (JSON envelope contract).**
*Source:* our own bridge surface (`avalonia/bridge/`).
*Why:* every cgo call uses a JSON envelope with ok/error binary
outcome. Any drift between Go-side and C#-side schema produces
silent-fail / mis-decode bugs that are agonizing to diagnose. Panics
in Go must be transformed into error envelopes at the cgo seam, not
propagated as host process aborts.
*How:* the envelope shape is fixed (`{ok|error|result|handle}`).
Every cgo export validates its input shape, returns an error envelope
on failure, never propagates Go panics. C# decoders fail loudly on
unexpected shape (not silently). The envelope schema is documented in
`MODEL-AVALONIA-RUNTIME.md §6` (Boundary C).
*Enforcement:* the Go side has `recoverToErrorEnvelope`; the C# side
has a single `Bridge.Decode` chokepoint. The schema must be checked
into the model doc before being widened.

**D15 — Bounded payloads.**
*Source:* Avalonia visual-tree and Skia paint-recursion limits.
*Why:* no visual-tree node may have unbounded children. A single
`SelectableTextBlock` with 2880 inlines blew Skia's paint recursion
(commit `7d92934`). Any unbounded `ObservableCollection` will,
sooner or later, do the same. `ItemsControl` without virtualization
is a future crash waiting for production data.
*How:* every panel that renders a list has either:
(a) virtualization (`ItemsControl` with `VirtualizingStackPanel`),
(b) a hard per-block cap (e.g., `MaxInlinesPerBlock = 500`),
(c) a top-N + paginate, or
(d) server-side `HasMore` truncation with a user-visible cap.
Pick one explicitly; no implicit unboundedness.
*Enforcement:* every new panel review answers question 6 (below).
*Grounded by:* commit `7d92934` (AP8); pending fixes in
PHASE-I-RELIABILITY-PLAN follow-ons #5-#9.

**D16 — Test-depth honesty.**
*Source:* the headless / Xvfb / real-display tier split.
*Why:* the headless harness (no Skia, no X11) catches one bug class.
The Xvfb harness (real Skia + X11 + paint pipeline) catches a
different one. Stress mode (cycled renders) catches a third. Calling
"all tests green" without naming the tier is the AP4 / AP5 / AP6
pattern: green-in-the-cheap-tier blinded us for three of the eight
crash-hunt commits.
*How:* the four-tier taxonomy is documented in
`TESTING-STRATEGY.md`. Every CI gate names the tier. Every claim of
"this is fixed" names the tier the fix was verified against. Headless
green is never the standard for a render-pipeline change.
*Enforcement:* the term "passes" in any commit message must be
qualified by the tier (e.g., "passes headless + xvfb-smoke"; bare
"passes" is a smell).
*Grounded by:* commits `6c09f09`, `f25e7cb`, `1467985` (AP4, AP5, AP6).

**D17 — Persistence honesty (wipe-and-rebuild).**
*Source:* `DEPLOYMENT-DIRECTION.md §1` — wipe-and-rebuild is the
operational posture; identity bundles are the one thing that survives.
*Why:* anything written to the local store is presumed disposable.
Identity bundles are the one exception; they go through the
identity-bundle backup path. If a future feature stores
non-reproducible state outside that path, it gets lost on wipe and
the user finds out by losing their work.
*How:* for every store touched, document: what survives wipe / what
gets re-derived / where backup lives / cold-return story. Sensitive
material is either never-at-rest or encrypted-at-rest (per the
`reference_delete_is_not_erase` memory pin).
*Enforcement:* PRs adding new persistent state name the
wipe-and-rebuild story in the description. Audit pass on every
phase close.

**D18 — Renderer-agnostic substrate.**
*Source:* the two-renderer architecture (`avalonia/` + `console/` over
shared `workbench/` models) is the project's load-bearing structural
invariant. Earned via `feedback_no_renderer_duplication`
("shared shell↔workspace integration lives in `shellcmd`; renderers
wire references") and `feedback_no_forced_renderer_parity`
("constraint is clean-core discipline; canvas demoted-not-deleted")
plus `project_avalonia_frontend_guidelines` ("renderer-neutral models
in `workbench/`").
*Why:* model semantics belong to the substrate, presentation
concerns belong to the renderer. Features that drift into a
renderer become invisible to the other and unportable. Conversely,
presentation choices that drift into the model force every renderer
to inherit a constraint that may not apply to it (a TUI doesn't
have a visual tree to pressure; a desktop renderer does). The
boundary keeps both honest.
*How:*
- **Model semantics** (filtering, ordering, paging contracts,
  subscription wiring, capability checks, content meaning) live in
  `workbench/*Model.go`. Every renderer instantiates the same model.
- **Presentation concerns** (row caps to bound a visual tree,
  framework-specific debouncing, recycle/diff strategies, the chosen
  P1–P6 pattern for a given list) live in the renderer. They
  may differ per renderer without violating the discipline.
- **Verbs** (anything a user might type) live in `shellcmd/`. A
  renderer **never** owns a verb; it dispatches through `shellcmd`.
- **Feature work goes into `workbench/` or `shellcmd/`.** A new
  panel kind opens with `wb.{Feature}Model` first; the renderer
  surface comes second. If a renderer-side change has no companion
  edit somewhere under `workbench/`, `shellcmd/`, or `shellboot/`,
  it is by definition not a feature — it is presentation work or
  a pattern application.
*Enforcement:*
- Every renderer file in `console/*.go` and
  `avalonia/frontend/Panels/*.cs` must consume a `wb.*Model` (Go
  side) or its bridge surface (Avalonia side). No renderer-owned
  state model.
- `make build` (Go side) + `make test-workbench` are the
  cross-renderer gates: a model change must keep BOTH the
  Bubble-Tea TUI and the Avalonia bridge compiling. If a model
  change breaks `entity-console` build, the model change is wrong
  (or the renderer's contract changed and both sides need an edit
  in the same commit).
- Cross-pattern table in `GUIDE-AVALONIA-PANEL-PATTERNS.md §9` is
  renderer-specific by design — the TUI's analog (terminal
  scrollback handles its own caps; tview rendering owns its own
  primitives) does not need an equivalent table.
*Grounded by:* the entire two-renderer codebase. Specific anchors:
`workbench/log_model.go` consumed by `console/log_viewer.go` and
`avalonia/frontend/Panels/LogViewerPanel.cs` via
`Bridge.LogOpen`/`LogRender`. Same model, two presentations.

**D19 — A layer needs no change only once the operation has run.**
*Source:* two findings a session apart, same shape. (1) `b3848c1` — we
told `entity-browser-rust` the Go arm supported foreign-namespace
subscription "by construction," reasoning correctly from `parsePattern`;
the gate test that turned the reading into a measurement failed on its
first run and surfaced a `send on closed channel` in the watch hub, one
layer below the code we had read. (2) `REVIEW-SHARE-AND-CONNECTIVITY-
ALIGNMENT-2026-08-17` W3 / §8.2 — we told core-go that landing a mirror
at `/{them}/…` needed nothing from them because `applyPrefix` is plain
concatenation. It is, and the merge still 403s: `tree:merge` pre-checks
put authorization per target path, and a self-issued `Resources: ["*"]`
is peer-local under §PR-8. Both readings were correct about the function
they read and wrong about the operation.
*Why:* reading a code path establishes what that path does. It does not
establish what the operation does, because an operation crosses layers
the reader did not open — a capability pre-check, a lock released
before a send, a lifecycle the callee owns. The failure mode is
specific and it is not sloppiness: the more precisely a claim is
argued from source, the more confidently it gets routed to another
seat, and the more expensive it is when the layer underneath disagrees.
*How:*
- A claim that a layer, an impl, or a sibling repo **needs no change**
  is not established until the operation has been **executed end to
  end** against real peers. Until then it is a hypothesis and is
  labelled one in the packet.
- The measurement is the deliverable, not the argument. "Supported by
  construction" belongs in a doc comment, never in a routed claim.
- When the measurement contradicts the reading, correct **at the point
  of the claim** in the original packet, and say which half was right —
  the reading usually was.
*Enforcement:* every routed "no change needed" row carries a test name
or is marked unmeasured. `entitysdk/foreign_namespace_subscription_test.go`,
`entitysdk/mirror_test.go::TestMirror_ForeignNamespaceMergeNeedsItsOwnCapability`,
and `shellcmd/cmd_revision_mirror_test.go` are the three that exist
because of this rule.

**D20 — Price the work against the substrate, not against our own code.**
*Source:* two estimates a session apart, same class, different shape.
(1) `HANDOFF-2026-08-18` §2 priced the conformant publisher exit as "its
own arc" because *our* closure walker is shallow and the spec requires
the trie closure. Both halves true; the conclusion wrong, because
`tree.CollectNodeClosure` in `entity-core-go` already implemented the
obligation **and cited the same amendment in its doc comment**. The
estimate measured our code instead of the requirement, and the arc
collapsed to one session. (2) The connectivity scoping — ours and
`entity-browser-rust`'s independently — listed four app-tier pieces as
missing. Two of the four (`system/peer/status` liveness, the
`maintain-peer` / reconnect graph) were already implemented in the
kernel, in `core/peer` and `ext/network`, needing registration and a
consumer rather than authoring. A third (WebSocket transport) was
already working and needed only to be *advertised*.
*Why:* we sit on a kernel we did not write and do not read daily. An
absence in our tree is evidence about our tree and nothing else, yet it
reads as evidence about the system — which is how a one-session task
gets deferred as an arc, and how a "we need to build X" scoping survives
into a plan when X exists one directory over. The failure is
directional: it always over-estimates, so it never announces itself as a
surprise, only as work that quietly did not happen.
*How:*
- Before estimating anything that names a spec obligation or a protocol
  surface, **grep the substrate for it by name** — the primitive, the
  amendment number, the entity type. `../entity-core-go` first, then the
  spec.
- A scoping row that says "we don't have X" states **where it looked**.
  "Absent in `entitysdk/`" and "absent in the cohort" are different
  claims and only one of them justifies building X.
- When the substrate already has it, the work is registration, wiring
  and a consumer — plan *that*, and say so in the packet, because the
  sibling seat that scoped it for us is carrying the same wrong estimate.
*Amendment 1 (2026-09-07) — the SPEC is substrate too, and we had never
searched it.* The catch-up supervisor was designed here from first
principles over three days. `EXTENSION-SUBSCRIPTION` §5.5 already ends
*"For guaranteed consistency, subscribers SHOULD periodically reconcile
via GET on subscribed paths"*, and §6.3 property (ii) already MUSTs the
outcome for mirrors. Four prior instances of this rule all pointed at
`../entity-core-go`; the *"then the spec"* in the first bullet had never
once been the step that found anything, because a code grep either hits
or misses and a spec search needs a **concept** rather than a symbol —
"what does the spec say happens when a notification is lost" is not a
`grep`. So the bullet is now explicit: **when the thing you are about to
build is a RELIABILITY or RECOVERY property of somebody else's
mechanism, read that mechanism's spec section before designing, because
that is exactly the class the specification is most likely to have
already ruled on and least likely to expose as a greppable name.** Worth
the two minutes even when the answer is no: here it *was* yes, and
reading it also produced the finding worth routing — §5.5's primary
mechanism (`previous_hash` chain check) is structurally blind to a
write-once workload, which nobody would notice without a workload that
is write-once.
*Enforcement:* every "we need to build X" line in a handoff, plan, or
routed packet carries the search that established the absence (a
`file:line` miss, or a named grep), and where X is a recovery or
reliability behaviour, **the spec section consulted, by number**. The
three that exist because of this rule: `publish/signed_root.go`'s note on
`CollectNodeClosure`, `entitysdk/peer_status.go`'s division-of-labour
note (core/peer owns the imperative half), and `entitysdk/network.go`'s
(the handler owns the reactive half). The fourth, from Amendment 1:
`shellcmd/catchup.go` cites §5.5.

**D21 — Every packet that names this repo is inbound. The `To:` line is
not the filter.**
*Source:* AP12 promoted — two misses, a day apart, in different shapes.
(1) `ROUTING-2026-08-17-l` §2 was addressed to us by name, sat unopened,
and we shipped three commits past a live conformance finding against
`publish/publish.go`. The enforcement we wrote for it said *"session
start reads the sibling repo for packets **addressed to us**"* — and
that sentence is precisely what let the second one through. (2)
`ROUTING-2026-08-18-l` was **cc'd** to us with the note *"§1 changes the
default dispatch table"*. It re-keyed `EXTENSION-REGISTRY` §4.1 step 2
from remoteness to name transmission — a MUST we enforce as a refusal in
`ValidateResolverConfig`. We did not open it, and our guard went on
rejecting a config the spec permits until arch told us twice, in two
later packets, in different words.
*Why:* a routing header describes who **owes work**, not who is
**affected**. The seat that has to change code is on the `To:` line; the
seat whose landed behavior just became wrong is very often on the `cc`.
Those are different questions and only one of them is answered by the
header. A cc is also the cheaper miss to make — nothing is owed, so
nothing chases it.
*How:*
- Session start greps the sibling `../entity-system-architecture` for
  **every** document naming this repo, not the ones whose header names
  us: `grep -ril 'workbench-go' ../entity-system-architecture/docs/status/`.
  Read anything newer than the last one STATUS acknowledges.
- STATUS records the **last packet letter read**, so the gap is a
  subtraction rather than a judgement.
- A packet that says it changes a table, a default, or a MUST is read
  the same session regardless of header. Those three words are the
  trigger.
*Enforcement:* `AGENTS.md`'s session-start line names the grep and the
letter-tracking; `docs/STATUS.md` §"Latest arch packet read"
carries the letter. If a packet naming us is found unread again, the
next step is a checked-in script, not a third prose rule.

**D22 — A contract between two components is only tested by a test that
crosses it. Per-side tests are evidence about each side.**
*Source:* AP17 plus AP21 — two shapes, two weeks apart, one lesson.
(1) `DispatchLocalExecute` claimed to be *"the in-process equivalent of
wire EXECUTE"*; both sides had tests, the equivalence test asserted
**return values**, and the resource stopped reaching the handler with
every assertion still green (323 failures in our tree, zero in the
kernel's). (2) Our own CDN corridor: `publish` had a test asserting the
layout it emits, `fetch` had a test asserting the URLs it builds, and
they were **four different layouts** — no `tree/` segment vs one,
`sharded-2-4` vs `sharded-2-flat`, wire hex vs digest-only hex,
Amendment 6 pointer vs raw hash. Both suites green the whole time, and
it took another implementation asking us to consume *them* to discover
it about *ourselves*.
*Why:* a per-side test asserts the side's own idea of the contract, so
two sides can each be self-consistent and jointly wrong — and nothing in
either suite can say so, because the contract exists in neither file. The
failure is silent by construction: green on both ends is exactly what a
broken join looks like. It is D19's *"route the measurement, not the
argument"* turned inward — reading (or testing) one half establishes that
half, not the operation.
*How:*
- Every emitter/consumer pair, every in-process/wire equivalence claim,
  and every cross-repo artifact gets **one test that runs the whole
  path** over the real artifact — real HTTP, real emitted directory, no
  fakes on either side.
- The gate asserts what the **far side sees**, not what the near side
  produced: the callee's context, the consumer's decoded entity, the
  bytes off the wire.
- Cross-impl: point it at the **other implementation's** bytes, frozen
  in `testdata/` with provenance. A corridor verified only by its own
  language's other half is cohort-consistent, not convergent
  (ADR-0012).
*Enforcement:* `publish/consume_test.go::TestPublishThenFetch_TheTwoHalvesOfOurOwnCorridor`
(our publisher → our consumer, over `httptest`) and
`fetch/crossimpl_test.go::TestConsumeBrowserRustSite` (their emission,
frozen at `fetch/testdata/crossimpl-rust-site/`). Both are in
`make test-native` — which is half the discipline: `fetch` had **no test
target at all** and `publish` was outside the sweep, so the corridor
could not have been caught by running everything. A boundary gate that
is not in the default sweep is not a gate.

---

**D23 — A model with no shipped surface is not shipped. Reachability is
part of the feature, and only a sweep can tell you it is missing.**
*Source:* three instances of one shape, found by audit rather than by
test. (1) The **name arc** — `ResolveName` / `BindLocalName` / the
resolver-config validator / the v1.13 adoption were all green in
`entitysdk`, and `shellboot` never set `Extensions.Registry`, so **no
shipped binary carried the handler a verb would dispatch to**.
(2) The **handler browser** — `wb.HandlerBrowserModel` was complete and
renderer-neutral; only tview drove it, so the primary renderer had no
path to it. (3) **`PeerLiveness`** (2026-08-20) — the model was tested,
the bridge exported it, and **no C# file referenced the export**, while
`PeerConnectionsPanel` went on rendering `ConnectionsOpen`: the
connection-pool snapshot that cannot express `suspect`, cannot say why a
peer went away, and disagrees with the tree whenever a connection is
evicted without a demotion. The GUI showed a strictly weaker and
occasionally wrong answer with the correct one one unused export away.
*Why:* every layer's own tests pass, because each layer is correct. The
defect lives in the **absence of an edge** between two correct layers,
and no test that starts inside one of them can see an edge that was
never drawn. It is D22's failure mode with the join not merely untested
but missing — and unlike a broken join it produces no symptom at all,
just a capability that quietly does not exist. Worse, in case (3) the
weaker surface it left in place *looked* like the feature working.
*How:*
- Landing a renderer-neutral model is **half** a feature. The other half
  is a user-reachable path, in the same session, or the model ships
  disabled with the gap named in `STATUS.md`.
- Run the two sweeps below at every audit, not at every diff — they are
  cheap and they are the only instrument that sees this.
- When a new surface **supersedes** an old one, wire it and relabel the
  old one in the same diff. Two answers to one question, one of them
  unlabelled, is how the weaker one stays authoritative.
- A test that mounts the panel and asserts the handle/envelope is what
  crosses "can a user reach this" — cheaper than the audit that found
  all three of these.
*Enforcement:* **`make reachability`** runs both sweeps and exits
non-zero on the first orphan. They are also written out here so the
instrument survives the target:

```bash
# 1. bridge exports no C# consumes
for e in $(grep -h '^//export ' avalonia/bridge/*.go | awk '{print $2}' | sort -u); do
  grep -rq "\b$e\b" avalonia/frontend/ avalonia/tests/ || echo "$e"; done
# 2. workbench models with no renderer or verb driving them.
#    Underscores are stripped from BOTH sides: the model file is
#    peer_liveness_model.go and the consumer is PeerLivenessPanel /
#    LivenessRender, so a naive snake_case grep reports every model as
#    missing — a sweep that cries wolf gets ignored, which is the same
#    failure one level up.
for f in workbench/*_model.go; do
  m=$(basename "$f" _model.go)
  cat avalonia/frontend/Panels/*.cs console/*.go shellcmd/*.go 2>/dev/null \
    | tr -d '_' | grep -qi "$(echo "$m" | tr -d '_')" || echo "$m"
done
```

Plus the panel-mount tier: `PeerConnectionsPanelTests` now asserts the
liveness handle is allocated and its envelope parses
(`Mount_Opens_Liveness_Handle_And_Renders_Counts`).

**D24 — A negative result is evidence only about the region the
instrument can reach. Name the region, or the result is worthless.**
*Source:* three instances, different shapes, the first two
self-reported as rigour. (1) The **four repro negatives** for the managed stack overflow
(2026-07-18 → 2026-08-20): headless collapse-to-zero, `WindowState`
cycling, the Xvfb window driver, and a 60-iteration verified-transition
sweep. All four were honestly run, honestly logged, and recorded as
narrowing the search. **They narrowed nothing** — every one of them
drove a *model method* and none could emit an X11 pointer event, and the
bug lived only in input dispatch. One real-input run
(`smoke-xvfb-click`) hit on the first seed. (2) **AP32**, the same error
inverted: four headless tests reported green while settling on a
property that was true before the work began, so the region they
measured was empty.
(3) **AP36 + AP37**, 2026-08-21 — the strongest instance, because
nobody was even claiming a negative. Interactive Life's controller was
inert from the day it shipped, through **two** independent defects, and
every suite on both sides of the seam was green: `programs`' four
life-edit tests write the input mask and then call `tickOnce()`
themselves, so the sampling window a real driver races cannot exist for
them; the Avalonia suite drove `StartForTests` and asserted on a status
label, so it never dispatched a pointer event. Each side's tests were
complete *about its own side*. **A two-language seam needs a test that
crosses it** — the one that did found both defects in a single run.
*Why:* an instrument that cannot reach the defect returns the same
answer as a fixed bug. Absence of evidence gets written down as evidence
of absence, and — worse — it *accumulates confidence*: four negatives
read as "we have looked hard", which is what let a month-old entry keep
steering work while the one instrument that could see the bug did not
exist. The failure is not the negative result; it is stating it without
its reach.
*How:*
- Every negative result records **what the instrument could not do**, in
  the same sentence as the result. "Headless survived 25 collapse
  cycles" is incomplete; "…and headless runs no X11 backend, so it
  cannot reach input dispatch" is the finding.
- Before adding a repro attempt, ask which boundary
  (`MODEL-AVALONIA-RUNTIME.md §6`) it touches. If it is the same one the
  last three touched, it is not a new rung.
- A gate that is green because it measured nothing is worse than a
  missing gate — prefer a completion signal the *producer* owns
  (a monotonic counter) over one the *consumer* derives (AP32).
*Enforcement:* `make -C avalonia smoke-xvfb-click` and `crash-hunt` are
the input-region instruments, named in `AGENTS.md` beside the suites;
`run-xvfb-smoke.sh` prints an explicit "this run is NOT evidence" line
when its own transition counter is zero (the pattern the window driver
already established). STATUS entries carrying a negative are reviewed
for a named region at audit. **The click fuzz gained real drags on
2026-09-01** — until then it could only press and release at one point,
so pointer capture, a motion stream to a captured element, and a
scrollbar thumb were all outside its reach, which is exactly where the
crash it was hunting turned out to live.

**D25 — A field that PRINTS is not a field that ANSWERS. Before a crash
artifact's number classifies anything, name what produced it and what it
is guaranteed to describe.**
*Source:* two instances, same failure, different fields — which is what
promotes this out of the catalog. (1) **AP34**, 2026-08-21: `si_addr`
and the register context were read off two coredumps and both were
diagnosed as null dereferences. CoreCLR **re-raises** a fault it cannot
classify, so those fields are guaranteed to describe the *handler*, not
the fault — `si_code 128` was sitting in the same dump saying so.
(2) **AP55**, 2026-09-01: a **frame count** from `coredumpctl info` was
read as a recursion depth. That printer truncates by design, so the
count is a lower bound and cannot support "unbounded"; the stack itself,
in the same core, gives a uniform 448-byte stride and a hard 45.
*Why:* these fields are not wrong, they are **out of scope**, and
nothing about them says so at the point of reading. They render in a
tidy table beside fields that *are* authoritative, so the artifact reads
as one coherent statement when it is several statements of different
strength. The failure is cheap to make and expensive to hold: the wrong
classification is *plausible*, so it propagates into a fix, a status
entry, a catalog row and a source comment before anything contradicts
it — and each copy makes the next session more confident. This is the
same economics as AP43 (*a wrong probe is worse than no probe*), moved
from probes to artifacts.
*How:*
- For each number quoted from a crash artifact, write the producer beside
  it. If it went through a re-raise, a truncating printer, a sampling
  profiler or a symbolizer with no symbols, it is a **hint**, not a
  datum, and it may not carry a classification on its own.
- Prefer a **derived measurement** to a printed count. "45 frames" is a
  printout; "45 frames × 448 bytes = 19.2 KB against a ≥1 MB stack" is a
  measurement, and only the second one classifies.
- When an artifact cannot answer the question, say so and **name the
  instrument that can** — do not answer anyway at lower confidence. For
  a managed fault site that instrument is createdump's own minidump or a
  live gdb catch of the *first* signal, never the systemd core.
*Enforcement:* `make -C avalonia crash-stack` (`crash-stack-report.py`)
runs inside `make crash` and prints the geometry with its verdict; it
labels the recorded `rip` as "usually the re-raise site, not the fault
site", refuses to rank non-code stack words as return addresses, and
states in its own output when it is scanning without a live stack
pointer and therefore cannot distinguish live frames from stale bytes.

**D26 — A persistent store does not make a DERIVED RUNTIME INDEX
persistent. For every index built over the tree, name what rebuilds it at
open, and gate it across a process boundary.**
*Source:* two instances, same failure, different extension — which is
what promotes this out of the catalog. (1) **AP39**, 2026-08-23: the
three query indexes are in-memory and fed only by this process's writes,
so `-storage sqlite` gave a tree that survived a restart and an index
that did not; `find` / `grep` / `compute aggregate` were blind to
everything written before the process started while `ls` listed it
happily. (2) **AP62**, 2026-09-02: the **subscription engine's**
`pathIndex` is the same shape, and worse in kind. `Engine.Load()` exists,
its doc comment states it "must be called after SetLocationIndex and
before StartDelivery", `entity-core-go`'s own daemon calls it, and
`entitysdk.assembleAppPeer` did all three neighbouring calls and not that
one — so every subscription a peer ever made was in its tree and none of
them were live after a restart.
*Why:* the failure is silent in both directions. The durable half is
intact, so every check that reads the tree passes; the derived half is
empty, so the behaviour that depends on it simply does not happen. For a
read index the symptom is a wrong answer, which is bad. For a
**subscription** index there is no answer at all, because a subscription
is not a read path — it is what makes a write *cause* something. Every
mount in this repo is driven by one, so the observable symptom was a
mount that listed as healthy, kept its watcher, and never produced
another document. That is the same end state
`workbench/mount_binding.go` was written to fix, reached by a second
independent route that fix could not close — and the mount-binding work
did not find it, because it was looking for a fact held in memory rather
than an index that failed to rebuild.
*How:*
- When you add anything derived from the tree — an index, a routing map,
  a cache, a registration — the question to answer **in the same change**
  is *what rebuilds this at open*. Not later; the answer is cheapest
  while the shape is in your head and it never gets written afterwards.
- **Grep the dependency for a `Load` / `Rebuild` / `Restore` you are not
  calling** before concluding you need to build one. Both instances were
  *adopt*, not build: the kernel shipped the answer and we had simply
  never called it. D20 priced against the substrate; this is D20 pointed
  at initialization specifically.
- **The gate has to cross a process boundary.** In-process both
  behaviours are identical, so a same-process test is green either way.
  Close and reopen, then assert on the **derived structure**, not on the
  tree — the tree keeps its copy regardless, so a test that re-reads it
  passes against the broken build.
*Enforcement:* `entitysdk/subscription_restart_test.go` (subscriptions)
and `entitysdk/query_index_restart_test.go` (query). Both open a
persistent store twice and assert on the index rather than the entity.
Backlog **PR-2** is the sweep this discipline generalizes: enumerate every
read path and every derived index a store serves, and restart-cover each.

---

**D30 — A FIXTURE'S PROPERTIES ARE PART OF THE CLAIM. NAME THE PROPERTY
THAT WOULD MAKE THE ARM VACUOUS, AND VARY IT.**
A test says what it asserts and *implies* what it covers, and the implied
half is carried by the fixture: its grants, its sizes, its names, its
counts. When a corpus is uniform in a property the code branches on, the
branch is deleted from the suite — **and the suite is green, which is the
evidence everybody reads.**

*Earned on three instances, in three unrelated mechanisms, none of which
shares a cause with another.*

**The wildcard — authorization deleted** (`-20-c`, 2026-11-21). Every
cross-peer folder measurement this repo had published was taken under
`OpenAccessGrants()`. The fixture's own comment said authorization was
out of scope, which was true when written and expired when the feature
shipped. Architecture ratified the rule at the check-set level in
`-21-s` §5 and recorded a **second instance from another seat** —
core-go's relay rig ran every row under `--open-access` — so the rule
is ours and the record says so.

**The size — a protocol leg deleted** (AP131, 2026-11-22). `local/files:read`
carries a file's chunks inline at ≤ 64 KiB, every fixture file here is a
line of text, and the byte road's second hop therefore **never dispatched
once** while 21 suites went green on it.

**The name — the subject deleted** (AP131, same hour). The arm written to
fix the size problem used `big.bin`; `*.bin` is in the product's own
default mount exclude list, so the file was never ingested, nothing was
ever fetched, and the **negative** arm passed with no relation to the
grant in its name.

*Why it is a discipline and not three notes:* the three mechanisms have
nothing in common — a capability wildcard, an inline-include threshold, a
filename glob — and the failure is identical in all three: **a green row
that measures the absence of an opportunity rather than the presence of a
boundary.** AP128 is the same family one level up (a control arm green
because the thing it controls for was broken), and the fact that it did
not prevent any of these three is the argument for stating the rule about
**fixtures** rather than about control arms.

*How:*
- **Write the vacuity sentence before the assertion.** *"This arm would
  pass for the wrong reason if ___"* — then make the fixture violate the
  blank. If you cannot complete the sentence, you do not yet know what
  the arm covers.
- **A negative arm is paired with a positive one over the same
  mechanism** (AP128), and the pair is what catches a vacuous fixture:
  today the positive arm's failure is the only reason the `.bin`
  exclusion was found.
- **Assert the REFUSAL, not the absence** (AP130/D27 applied to
  fixtures). *The file did not arrive* is satisfied by a dozen causes; `403
  capability_denied: local/files:get-request … insufficient capability for
  handler scope` is satisfied by one.
- **When a threshold appears in a spec section you are implementing, grep
  the corpus for a fixture on the other side of it.** The number in
  §4.3 was readable the whole time; nothing in this tree was ever above
  it.

*Enforcement:* `shellboot/mount_byte_road_largefile_test.go` — a 3 MiB
file under the shipped grant set, paired with a one-operation-short
negative arm that asserts the 403 text, with the fixture's name and size
both explained in the header. ⚠ **No gate can ask whether a corpus is
uniform in a property that matters**; the review question in §3 is where
this is enforced, and it is now one of them.


---

## 3. The ten review questions (run on every diff)

Short enough to run on every change. Six inherited, four substrate-native.
Question 7 carries three sub-questions and question 3 two; the count is of
questions, not of things to check.

1. **Which layer is this?** L8 / L7 / L6 / L5 / L4 / L3 / L2 / L1 / L0.
2. **What kernel service does this consume / reimplement?** If we
   reimplement, justify against D1.
3. **What's the capability surface?** Is the privileged op gated, is
   the held-cap set explicit, does it fail closed? (D3)
   **And: does this code's EFFECT depend on a field of the request?** A
   grant answers *may you call me* and never *what may you say*, so if
   the payload selects a path, a peer, a folder or a target, the handler
   is the only place that can check whether the caller may speak for it —
   and no capability check, delivery token or kernel refusal will catch
   it. Name the identity that supplied the field. (AP126)
   **And: does any sentence in this diff EXPLAIN why the surface cannot
   do what its name says?** A caveat that describes a missing lever is a
   defect report against the substrate, not a design boundary — so go and
   check whether the lever exists before shipping the sentence. Ours sat
   in the kernel we pin for months while a correctly-worded caveat
   explained its absence to every operator who ran `unshare`, and the
   better the wording, the longer it survived review. ⚠ **A test that
   pins the wording of a limitation will pass forever after the
   limitation is removed.** (AP133, AP134)
4. **Failure mode if the kernel misbehaves AND if this code misbehaves?**
   Symmetric (D7).
5. **What's the accounting?** Every delegate / handle / subscription /
   collection-add → paired drop. Every persisted entity → writer /
   reader-at-boot / GC story. (D9, D12)
6. **What's the bound?** For lists / collections / inline runs: cap,
   virtualization, paginate, or `HasMore`? (D15)
7. **Does the test cross the real loops?** Headless, xvfb-smoke,
   xvfb-stress — which tiers pass? Named explicitly. (D10, D16)
   **And for each NEGATIVE assertion: what else would produce it?** A
   control arm over a multi-step mechanism passes identically when the
   mechanism is broken, so pair it with a positive arm over the same
   mechanism or it is measuring existence rather than the property.
   (AP128)
   **And: what property of the FIXTURE would make this arm vacuous?**
   Complete the sentence *"this would pass for the wrong reason if ___"*
   and then make the fixture violate the blank. Three mechanisms have
   deleted themselves from this suite through a uniform fixture — a
   wildcard grant (authorization), a corpus entirely under 64 KiB (a
   protocol leg), a filename the product excludes by default (the
   subject) — and all three read as green. (D30, AP131)
8. **Can this block or crash the UI thread?** If so, does it kill the
   dispatcher? (D13)
9. **What persists, where, with what wipe-and-rebuild story?** (D17)
10. **Is this feature or presentation?** If feature, does it land in
    `workbench/` or `shellcmd/` so every renderer inherits it? If
    presentation, is the renderer-specific pattern (P1-P6, debounce
    cadence, cap value, recycle strategy) named and motivated? Does
    `make build` keep both `entity-console` and `entity-avalonia`
    compiling? (D18) **And: can a user reach it?** Name the shipped
    surface — verb, panel, or menu entry. "The model is done" is half a
    feature; if the other half is deferred, it is a row in `STATUS.md`,
    not an assumption. (D23)
    **And: does anything call the check you just wrote?** A diagnostic no
    target invokes reads as coverage and is none — name its caller in the
    same diff. (AP41)
    **And: is `CANONICAL-DOCS.toml` part of this diff?** It must be if the
    diff moved a D / AP / P / boundary count that a blurb restates, or added
    a document that a published document cites. The manifest is the published
    prose a reader gets *instead of* the document, not configuration. (AP42)

---

## 4. The anti-pattern catalog (AP1-AP150)

Each a real defect that shipped or a claim that was routed, diagnosed, and
is now pinned by a regression test.
**The discipline they ground exists so they don't recur.**

| AP  | Commit  | Pattern (the name we use for it) | Discipline |
|-----|---------|----------------------------------|------------|
| AP1 | `d742050` | Runtime diagnostic output silenced (`DOTNET_EnableDiagnostics=0` blocked managed crash dumps for four crashes before we noticed). | D13, D16 |
| AP2 | `958b3fe` | Wake-callback delegate GC'd while Go held the pointer; Go panic on bad path crashed the host. | D12 |
| AP3 | `f95c0c6` | The AP2 lifetime defect existed at every panel's wake-registration site, not just the one we found. Sweep when you find a pattern. | D11, D12 |
| AP4 | `6c09f09` | Tests stubbed the renderer; the real pipeline was never exercised. Headless-green meant nothing. | D10, D16 |
| AP5 | `f25e7cb` | Headless tests ran with `UseHeadlessDrawing=true` — Skia was skipped entirely. The "renderer" tests didn't test the renderer. | D10, D16 |
| AP6 | `1467985` | Synthetic test docs didn't match the docs users actually read. Real fixtures (`docs/architecture/*.md`) catch what lorem ipsum can't. | D10 |
| AP7 | `8b3963e` | Stack overflow left no managed dump, no useful stack trace, no log. Diagnostic blind spot. | D13 (observability surface) |
| AP8 | `7d92934` | One `SelectableTextBlock` with 2880 inlines blew Skia's paint recursion. Unbounded visual-tree children = future crash. | D15 |

**Pending — under investigation.** A structural panel-level mitigation has
landed (LoadPathDebounce raised from 150ms to 400ms, applying pattern P3).
Underlying Avalonia compositor pinning remains open and is tracked
in `MODEL-AVALONIA-RUNTIME.md §4 + §6 Boundary A`. The forensic
process — deep-dive published, hypothesis falsified by measurement,
revised, mitigation engineered + verified — is itself a recorded
example of the D8 (trust the spec, surface drift) discipline. **AP9
joins the catalog** to pin the falsification:

| AP9 | `PurgeFontCache` + forced-GC between renders | Tried as the deep-dive's predicted fix for the strike-cache LRU race; direct measurement showed cache at ~10% budget at crash, and the interventions made the crash strictly worse. The lesson: trust direct measurement over predicted models; if a fix candidate makes the symptom worse, the hypothesis is falsified, not the implementation. | D8 (trust the spec, surface drift), D13 |

**The share-arc pair (2026-08-18).** Both from §5.1 steps 3a/3 of
`docs/outbox/REVIEW-SHARE-AND-CONNECTIVITY-ALIGNMENT-2026-08-17`. Neither is a
crash; both are the same family as AP4/AP5 — *a check that looked done and
wasn't exercised.* AP10 is what earned **D19**; AP11 is what caught AP10's
fix being mis-measured.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP10 | `REVIEW-…-2026-08-17` §8.2 | **The layer under the layer you read.** `applyPrefix` was read correctly and the conclusion — "an absolute target needs no change anywhere" — was still wrong: `tree:merge` pre-checks put authorization on every target path, and a self-issued `Resources: ["*"]` is peer-local under §PR-8, so every `/{them}/…` merge 403s. Routed to core-go as "no change requested" before the operation had ever been run. | D19, D8 |
| AP11 | `entitysdk/mirror_test.go` | **A dispatched read of a peer-qualified path is a REMOTE read.** The mirror test's positive assertion used `AppPeer.List("/{them}/…")`, which routes to *that peer* — so it reported the publisher's own tree back to us, and stayed green with the target prefix reverted. Mirrors are asserted against `Store()` (L0), never `List`/`Get` (L1 dispatch). Found by mutation-checking the pin, not by review. | D2, D10 |

**AP12 — the inbound packet nobody opened (2026-08-18).** Catalog-level only: it has
bitten once, so per §5 it is **not** a discipline yet.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP12 | arch `ROUTING-2026-08-17-l` §2 | **Filing is not receiving.** A packet addressed to this repo by name carried a live conformance finding against `publish/publish.go`. We never opened it — no `docs/outbox/` row, no backlog entry, no status line — and shipped three commits of feature work past it. It surfaced a day later only because our own new reader (step 3a) contradicted our own publisher. The counterpart of arch's own **L13 — filing is not routing**, from the receiving end. | D8, D11 |

*Enforcement (the reason this is worth writing down at all):* session start reads the
sibling `entity-system-architecture` repo for packets addressed to us, and any found
gets a row in `docs/STATUS.md` or `docs/outbox/` **in that session,
before feature work starts.** Added to `AGENTS.md`. If it bites a second time in a
different shape, promote it.

> **PROMOTED to D21 (2026-08-18).** It bit a second time the same week, in the shape the
> enforcement sentence above left open: `ROUTING-2026-08-18-l` was **cc'd** rather than
> addressed to us, re-keyed the §4.1 step 2 MUST our validator enforces, and went unread
> while the validator went on refusing a legal config. *"Packets addressed to us"* was the
> filter that let it through, which is why the discipline is keyed on the repo name
> appearing anywhere in the document rather than on the header.

**AP13 / AP14 — the publisher-conformance pair (2026-08-18).** From the Exit-B build in
`publish/`. Both catalog-level; each has bitten once.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP13 | `HANDOFF-2026-08-18` §2 vs `publish/signed_root.go` | **Pricing an obligation off our own code's shape.** We deferred the release-critical exit for a day because "our closure walk is shallow and D3 requires the trie closure." True about `publish/`'s walker over bound entities; irrelevant to the obligation, because `tree.CollectNodeClosure` in core-go already implemented D3 exactly *and cites the same amendment in its doc comment*. The estimate measured our code instead of the requirement. **Before pricing a spec obligation, grep the substrate for it** — the sibling that owns the primitive usually already shipped it. | D18 (read canonical sources), D8 |
| AP14 | `publish/publish.go` filter refusal | **A filter is not a confidentiality control once you sign.** `Opts.IncludePath`/`IncludeType` looked like "publish less." Under a signed root they publish *more*: the §6.5.3 closure obligation uploads every leaf-bound hash the root commits to, filtered-out entities included, hash-addressed and fetchable. Withholding them instead shortens a consumer's enumeration **silently** (browser-rust measured 1 of 24 names hidden with no error). The emitter now refuses the combination. **When a new invariant makes an existing knob unsafe, remove the knob at the emitter — do not document around it.** | D3, D19 |

*Enforcement:* `publish/publish_test.go::TestPublish_FilterHooks` pins the refusal (and that
nothing is written before it), `TestPublish_SignedRootVerifiesFromTheEmittedFiles` pins the
closure completeness from the consumer's vantage point, and
`TestPublish_SeqAdvancesAcrossRuns` pins the §6.5.6 republish MUST that the upstream engine
does not hold on its own.

**AP15 / AP16 — the audit pair (2026-08-18).** Both earned by the audit session that followed
the publisher/connectivity work. Catalog-level; each has bitten once.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP15 | `HANDOFF-2026-08-18-b` §4 vs the audit's per-suite run | **A failure count read through a stopping build.** We reported the kernel block as *"all of `programs`, `shellcmd` (71), plus five in `entitysdk`"* and called `shell`/`shellboot` green. `make test` **stops at the first failing package**, so every number after the first was invisible: the real radius was **323 across 6 of 9 suites**, `entitysdk` alone was 171, and the two "green" suites had 26 failures between them. We then routed those numbers to another repo. **A blast-radius number from a fail-fast runner is a lower bound, not a measurement** — run each suite to completion (`make test-<pkg>`) before any count leaves the tree. | D9 (accounting), D17 |
| AP16 | `entitysdk/resolver_config.go` `catchall_not_last` | **A refusal outliving the sentence that justified it.** We enforced "the catch-all must be last" as a 400 because §4 (1.6) said the dispatch list was first-match-wins. Arch withdrew that sentence 78 minutes after we shipped; under 1.7 the list is a filter and later entries stay eligible, so our refusal **rejected a config the spec permits**. A refusal is the most expensive thing to get wrong — it is the one behavior an operator cannot work around. **When the spec sentence a refusal rests on moves, the refusal is the first thing to re-derive**, and a refusal should cite the sentence in its error text so the coupling is greppable. | D8 (surface spec drift), D3 |

*Enforcement:* AP15 — the STATUS §6 inventory is per-suite and any packet quoting a failure count
names the command that produced it. AP16 — `TestValidateResolverConfig_CatchAllPositionIsNotADefect`
pins the withdrawal by name, and every refusal in `ValidateResolverConfig` carries its spec citation
(`§4.1 step 2`) in the error string, so `grep -rn "§4" entitysdk/*.go` enumerates what a spec change
must be re-read against.

**AP17 — equivalence asserted on the result, never on the context (2026-08-18).** Earned in
core-go's tree, on our finding, and kept here because **we are the seat that exercises the path**.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP17 | core-go `0b9e261` → `7593618`, found from `entity-workbench-go` | **Two entry paths that claim equivalence, tested only on their return value.** `DispatchLocalExecute` is documented as *"the in-process equivalent of wire EXECUTE"*. `dispatch_equivalence_test.go` asserted the two paths returned equal **results**; `subdispatch_resource_dimension_test.go` drove both sub-dispatch directions from a hand-built parent context. Neither ever entered through the entry point, so when the resource stopped reaching the handler, **every result stayed equal and the handler-visible context was silently different** — 323 failures in our tree, zero in theirs. **When two paths claim equivalence, the test must assert what the callee SEES, not what the caller GETS.** The corollary for us: an app repo is the seat that walks the SDK path, so a kernel gap that only that path exercises is ours to find and route, never to work around. | D10, D19, D8 |

*Enforcement:* the kernel-level reproducer shape (drive the real entry point, record
`req.Context.*` inside the handler, assert on the recording) is the pattern for any future
in-process/wire equivalence claim we depend on. It landed in core-go as
`TestDispatchLocalExecute_CarriesResourceToHandler`; ours lives in the routing packet
`docs/archive/outbox/CORE-GO-LOCAL-DISPATCH-RESOURCE-2026-08-18.md` rather than in our suites, because a test
asserting kernel behavior belongs in the kernel's tree.

**AP18 / AP19 / AP20 — the v1.13 adoption trio (2026-08-18).** Earned on one session: re-cutting
the cross-impl fixture arch asked for, and adopting `EXTENSION-REGISTRY` 1.13. All three are
catalog-level; each has bitten once. **AP18 and AP20 are the same family as AP13/AP10** — a claim
about something outside our source, settled from inside it.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP18 | `publish/cmd/crossimpl-fixture/main.go` doc comment vs `diff -r` of two runs | **A claim about emitted bytes, verified by reading the code that emits them.** We told `entity-browser-rust` the fixture was *"byte-identical on your machine"* and wrote a doc comment naming `advertised_at` as the one unstable field, *"not part of the signed root's closure"*. We had read the source for fields that looked like clocks. `published_at` is a field **of the published-root entity**, so a fresh clock moved the root's content hash, the `system/signature/{root_hex}.bin` binding named after it, two content shards and `{out}/manifest` — everything a consumer's reader enters through. The check is one line of shell: **emit twice into different directories and diff.** A determinism claim is a claim about outputs and is only ever settled by comparing outputs. | D19, D9 |
| AP19 | `entitysdk/resolver_config_test.go::TestValidateResolverConfig_CatchAllMustBeLocal` (now replaced) | **A pin that passes under both the rule it claims and the rule that replaced it.** The test asserted §4.1 step 2's catch-all MUST by trying exactly one forbidden kind — `peer-issued`. When arch re-keyed the rule from *remoteness* to *name transmission* (1.8), `peer-issued` moved from forbidden to **permitted**, and the test kept passing because it never distinguished the property from the example. A green pin was our only evidence the guard was right, and it was compatible with the guard being exactly backwards. **A test whose assertion cannot tell the old rule from the new one is evidence for neither** — enumerate the property's whole domain (all four disclosing kinds, all four admitted ones), not one member of it. | D10, D8 |
| AP20 | `entitysdk/resolver_config.go` — the deleted `BackendKindPinned` and `backendKindDIDKey` | **The locally invented constant.** §4.1a's default list named `pinned` and `did-key`; core-go's `core/types` declares neither. To ship the table we defined both ourselves, each with a doc comment explaining why the spec's string had no referent — and filed the mismatch as an inert cohort observation. It was not inert: §4.2 makes a conformant peer **skip** an entry with an unknown `backend_kind`, so both rows were dead config in every peer that installed our default. **A constant you have to invent locally to satisfy a spec table is a defect in one of the two documents, never a naming gap to fill.** The doc comment explaining the absence is the tell; we wrote it twice. | D18, D8 |

*Enforcement:* AP18 — `publish/publish_test.go::TestPublish_IsByteStableWithAPinnedInstant` emits
twice and diffs the bytes on disk, and asserts `Opts.At` is load-bearing so a refactor that drops it
fails here rather than in another implementation's test run. AP19 —
`TestValidateResolverConfig_CatchAllMustNotTransmitTheName` enumerates all eight declared kinds
across both columns. AP20 — `TestCatchAllClassification_CoversTheDeclaredVocabulary` requires the
classification to be total and disjoint over `core/types`' eight `BackendKind*` constants and to
contain nothing the enum does not carry; a string we would have to invent cannot pass it.

**AP21 / AP22 — the cross-impl consume run (2026-08-19).** Earned answering
`entity-browser-rust`'s ask to consume their published tree. **AP21 is what promoted D22.**

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP21 | `fetch/fetch.go` before `c13dfe2`, against `publish/publish.go` | **A corridor whose two halves are each tested against their own idea of the layout.** `publish` asserted the directory it emits; `fetch` asserted the URLs it builds; nothing asserted they were the same layout, and they were not — four ways at once (`/{peer}/tree/{path}.bin` vs no `tree/` segment, `sharded-2-flat` vs `sharded-2-4`, digest-only hex vs the wire hex §6.5.3.1 MUSTs, a raw 33-byte leaf vs the Amendment 6 `system/hash` pointer). Both suites green. Our consumer could not fetch one byte from our own publisher, and we found out because **another implementation asked us to consume them**. Compounding it structurally: `fetch` had no `make` test target and `publish` was not in `test-native`, so "run everything" never ran either end. **Two green halves of one corridor is not a working corridor.** | D22, D10, D19 |
| AP22 | `fetch/fetch.go::decodeVerified`, and browser-rust's own audit F6 | **A guard that refuses everything unfamiliar.** `entity.Validate()` enforces the 3-key wire invariant, so it rejected **every conformant `CONTENT_GET` body** — those are the bare 2-key hashable form, and the absent `content_hash` read as a zero hash it then failed against. The same shape in their tree refused every publisher that was not their own emitter (their F6, reversed the same day), and the same shape in ours twice before (the withdrawn `catchall_not_last`, the remoteness keying). **A guard written to stop one bad input, expressed as a refusal of everything it does not recognize, is a bug waiting for the first legitimate stranger.** The repair is never to loosen it: replace the familiarity check with the *property* check — here, recompute the hash over (type, data) and require equality with what the tree bound, which is strictly stronger than what `Validate` was standing in for. | D22, D8 |

*Enforcement:* AP21 — the two corridor gates named under D22, both in `make test-native`, both
mutation-checked (drop the peer-rooted bridge and the cross-impl gate 404s at hop 0; revert the
layout join and our own gate fails at the first page). AP22 — the same gates are what a
too-strict guard now fails against, because they run over *another implementation's* bytes: a
refusal of the unfamiliar cannot survive a fixture that is, by construction, unfamiliar.

**AP23 / AP24 — the name-arc reachability run (2026-08-19).** Earned closing
EXTENSION-REGISTRY §11.2's owed CLI surface and the last console→Avalonia parity gap.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP23 | `entitysdk/registry_bootstrap_cost_test.go`, first version | **A measurement with no control arm.** The registry extension was opt-in, justified by a comment claiming the local-name handler re-mints its default-grant caps every bootstrap and grows the store linearly. That claim is what left `entity-shell` with no name resolution at all. Priced it properly per D20 — and the *first* probe reopened one SQLite database five times with a zero-value `PeerConfig`, which **generates a fresh keypair per call**, so it measured five different peers sharing a file, not five restarts. `Store.PathCount` is `LenPrefix("")`, a `COUNT(*)` over the whole index, so it read Δ370 paths per "reopen": a catastrophic leak, entirely manufactured. **The control is what caught it** — the arm *without* the extension was equally catastrophic, which is never the shape of a real per-component leak. With the keypair pinned, the registry's marginal per-restart cost is **zero on both counters** and its whole cost is +8 paths once. **Attributing growth to a component requires the arm without that component; a single-arm measurement can only ever confirm what you already believed.** | D9, D19, D20 |
| AP24 | `avalonia/tests/…/HandlerBrowserPanelTests.cs`, first version, vs `make smoke-xvfb-handlers` | **A test that asserts on the first item cannot see a bug that needs a second one.** The new handler-browser suite looped over discovered handlers "to find one with operations" and broke at the first match — index 0, which was already selected — so it **never changed the selection**. Five tests green. The X11 driver, which walks all 21, died silently after one iteration: clearing an `ObservableCollection` while its `ListBox` holds a selection makes Avalonia's `SelectionModel` re-read the stale index and throw from inside `SelectingItemsControl`, with no frame of this repo in the stack. The expensive gate found what the cheap one was structurally blind to; the repair is both — `Walking_Every_Handler_Survives_Selection_Churn` now runs the driver's exact loop and reproduces it in 11ms. **When a test iterates to find a subject, the loop is the test — an early break turns a sweep into a single-case assertion, silently.** | D10, D11, D15 |

*Enforcement:* AP23 — `TestRegistryExtension_AddsNoMarginalRestartCost` runs both arms in one
test and asserts the *differential*, never an absolute count, so it cannot be read without its
control and does not become a tripwire when core-go adds a handler. AP24 —
`Walking_Every_Handler_Survives_Selection_Churn` in the headless suite, plus
`make smoke-xvfb-handlers`, which logs the transition count it actually completed and says so
explicitly when that count is zero (the same self-check the minimize gate earned).

**AP25 — the resolver-config load-refusal (2026-08-19).** Earned by the D21 session-start
read finding two packets past our last-read letter, both addressed to core-go, both moving a
MUST we had shipped the day before.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP25 | `shellboot/bootstrap.go` + `entitysdk.EnsureResolverConfig` before `2d312f1`, against EXTENSION-REGISTRY 1.17 §4.1 | **An enforcement point that cannot observe the rule's subject.** EXTENSION-REGISTRY §11.1 said a violating `resolver-config` MUST be *"refused or normalized **at load**"*, so we refused at load, and `shellboot` turned that into a fatal — `entity-shell` would not start. Arch **withdrew the clause** the next day: §4.1 step 2 binds *a distribution shipping* a config and *a peer storing* one, and §6a.9.2's store-first rule puts an operator's deliberate edit and a distribution's seed **in one entity at one path**, so a loading resolver cannot tell which act produced the bytes. It therefore necessarily over-enforces, and the over-enforcement deleted the operator `MAY` granted in the same paragraph. The rule was never wrong; its *placement* was, and placement is the half no test on either side could discriminate. **Before implementing a rule, ask whether the point you are implementing it at can observe the thing the rule is about** — the tell is a check whose subject ("did a *distribution* ship this?", "was this *latched* or re-read?") names an actor or an act that the data at that point does not carry. When it cannot, the check will be right about the predicate and wrong about who it binds, and the failure lands as a refusal of something legal. | D8, D18, D21 |

*Enforcement:* three pins, all mutation-checked against the pre-fix code.
`TestResolverConfig_SurfacesAViolatingConfigAtLoadAndRunsAnyway` asserts all three halves of the
replacement MUST (surface / never normalize / never refuse to start) and is itself a **reversal**
of the pin that asserted the withdrawn behaviour — its doc comment carries the withdrawal so the
next reader does not restore it. `TestEnsureResolverConfig_AnUnreadableConfigIsStillFatal` fences
the direction a reversal like this overshoots in: only the *policy* condition is a diagnostic, and
a config the peer cannot read stays fatal. `TestBootstrap_ANameDisclosingConfigDoesNotStopTheBoot`
crosses the seam (D22) — two `Bootstrap`s over one SQLite file under one keypair — because the SDK
call was correct in isolation and the fatal lived in the caller.

**AP26 — the discovery-substrate listener gate (2026-08-19).** Earned building the second
DISCOVERY backend, which is the first time the substrate had more than one.

| AP  | Source | Pattern (the name we use for it) | Discipline |
|-----|--------|----------------------------------|------------|
| AP26 | `entitysdk/app.go`'s `if cfg.ListenAddr != ""` around `discovery.NewHandler()`, before `021e5c2` | **The first consumer's precondition became the substrate's.** The `system/discovery` substrate was wired only for peers with a `ListenAddr`. That is not a property of discovery; it is a property of **mDNS**, which announces a port and has nothing to say without one. When mDNS was the only backend the two were indistinguishable, so the gate was written in terms of the mechanism. The second backend inverted it exactly: a `rendezvous` peer stands at a mailbox **because it has no reachable listener**, so the gate excluded precisely the peers the backend exists to serve. Nothing was broken before, which is the trap — the constraint is invisible until a second consumer arrives, and by then it reads as load-bearing. **The tell is a substrate gate expressed in terms of a mechanism (a port, a socket, a file) rather than in terms of what the substrate does.** Ask what the *abstraction* needs, not what today's only implementation needs; when they differ, the implementation carries its own precondition and the substrate carries none. | D4, D5, D18 |
| AP27 | `docs/outbox/COMPUTE-HOLD-IMPACT-2026-08-20.md` §2, first version — corrected within the hour | **Our own stale record used as the substrate.** Asked what a parked upstream proposal cost us, we read the review packet that named the blocker (*"the generic panel cannot show program-specific status; the honest fix is a `text` HUD"*), priced the work from it, and routed the cost to arch. The HUD had shipped **ten days after that packet was written**, a month before we read it — `programs/authoring.go::buildStatusTextExpr`, whose own doc comment also answered the open question we were about to ask (*"no string or concat primitive, so the line is assembled by an indexed map over fixed positions"*). Both facts were one grep away. **D20 says price against the substrate rather than our own tree; this is the same error one level in — pricing against our own *documents* rather than our own *code*.** A dated packet is a snapshot of a moment, and the tree moves underneath it; the older the packet, the more confidently wrong it reads, because nothing about a well-written record signals that it has expired. The tell is a plan whose blocker is quoted from a document rather than demonstrated from a file. **Before reporting that something is blocked, grep for the thing you say does not exist** — the search that proves the absence is the same search that would have found it. | D19, D20, D8 |
| AP28 | `docs/outbox/PROPOSAL-GENERIC-HOST-POINTER-INPUT-DEVICE-2026-07-27.md` — authored 07-27, found undelivered 08-20 | **A packet we never sent, recorded as sent.** The proposal is addressed *"To: arch + entity-browser-rust"*, `STATUS.md` carried it for 24 days as *"stays blocked on arch, as before"*, and an exhaustive search of both sibling trees — by filename and by five distinctive phrases — returns **zero** hits; arch's board has no row for it. **Writing a packet and routing a packet are two actions, and only the first leaves evidence in our own tree**, which is the only tree we look at when we update our own status. This is **AP12's mirror image**: that one was a routed finding nobody opened, this one is an unopened finding nobody routed, and ours is the worse failure mode because the ledger reads *waiting on them* — it converts our own inaction into an entry on someone else's account and then stops asking. Deferral by decision (§ compute) is a state a counterpart can confirm; deferral by silence is indistinguishable from a lost packet, and the driver cannot tell them apart from inside. **The tell is a "waiting on X" row whose only citation is a path inside our own repo.** A `To:` line is an intention; delivery is a fact, and D21's outbound direction needs the same evidence its inbound direction already demands. | D19, D21, D8 |
| AP29 | `core/tree.CollectAllBindings` / `CollectNodeClosure`, and `entity-core-go`'s WS-A handoff §3.3 telling us to use the first one | **A best-effort helper reused across a trust boundary it was not written for.** The handoff's build list said to walk the published trie with `tree.CollectAllBindings(cs, rootHash, "")` — a three-line delegation, and the same walk their own consumer uses. Both helpers document the behaviour that makes that wrong here: *"Missing nodes are skipped — the walk is best-effort."* Over a **local** store that is correct, because the store is ours and a missing node is our bug. Over an **HTTP origin** it converts a withholding origin into a smaller site, silently — which is precisely the B4 defect (`entity-core-go` `dabd076`, a `0xC0C1C2…` literal root) the walk was added to catch, and which every per-leaf consumer in this cohort had already reported green against. **A helper whose error path is `continue` encodes a trust assumption about its backing store, and that assumption does not travel with the function.** Caught at design time by reading the helper before calling it (D18), not by a failing test — there is no test that fails, which is the point. The repair is to re-implement the traversal over the same kernel **types** (the Layer-2 contract that must not vary) while failing closed on the first unresolvable node. | D18, D20, D6 |
| AP30 | `fetch/consume.go::PointerFor`, first version, against EXTENSION-TREE §3.3's three-shape table | **A join that is correct for every publisher you have, and wrong by construction.** Reconstructing a committed key's absolute path is `absolute_prefix + relative_key`, and the field on the wire is the **configured** prefix, which §3.3 resolves through a three-row table. Our first version concatenated the field verbatim. That is right for `entity-browser-rust`'s peer-qualified `/{peer}/` **and** right for our own peer-relative `docs/` — for two different reasons, neither of them the rule. Both live publishers passed. The tell is a reconstruction written from the emissions in front of you rather than from the rule's own table, and the failure mode is what makes it expensive: **a mis-joined path is a 404, and at a consumer a 404 is indistinguishable from a withholding origin** — so the bug reports as the other side's defect. | D18, D8, D19 |

*Enforcement:* the D21 session-start sweep gains an **outbound arm**, recorded in `AGENTS.md` beside
the inbound one — before carrying a *"waiting on X"* row forward, grep the counterpart's board and
specs for the packet's **subject**. The filename is the wrong instrument and we measured that the
same session: twelve `docs/outbox/` packets appear by name in **no** sibling tree, and eleven had
plainly landed (AE-5 folded into `EXTENSION-COMPUTE` §11, `EXTENSION-DISCOVERY` naming this repo,
four `WORKSTREAMS` rows carrying our transport findings). Siblings cite our commits and claims, not
our paths. The pointer proposal is the one that failed on **subject** too — five distinctive
phrases, both trees, zero hits, no row on arch's board — which is what separates *undelivered* from
*delivered and quiet*. **A discipline whose gate fires on everything is theater in the other
direction**; the subject test fired once out of twelve.

| AP31 | `avalonia/bridge/browse.go::BrowseGo`, first version | **A C string read after the call that owns it returned.** The bridge's async exports return immediately and do the work on a goroutine — that is the whole P3′ shape. `BrowseGo` took the address as a `*C.char` and called `C.GoString` **inside** the goroutine. The buffer belongs to the .NET marshaller and is freed when the P/Invoke returns, so by then it is freed memory. **It does not crash.** It reads as the empty string, an empty address fails to parse, and the panel reports *"an address needs at least a name or a peer-id"* — a user error, in a panel the user typed an address into. Every layer is individually correct: the marshaller freed what it owned, cgo converted what it was given, the model refused what it was handed. **The rule: an async export must copy every C-owned argument into Go memory before the goroutine that uses it is launched** — the lifetime that matters belongs to the caller and ends at the return, and the synchronous exports beside it (`BrowsePin`, `VerifyConfigure`) are safe for a reason that does not transfer. Caught by a headless panel test asserting on the error text, not by a crash. | D14, D3 |
| AP32 | `avalonia/frontend/Panels/BrowserPanel.cs`, first test harness | **A completion signal that is a race in the direction that makes the test pass.** The headless tests settle an async operation by polling `Refresh()` until a control re-enables — `_goButton.IsEnabled = !view.Running`. But `Running` is set by the model when the *goroutine enters* the operation, and the bridge call returns before that: there is a window where the operation has been started, `Running` is still false, and the button is still enabled. Settle returned inside it, and every assertion downstream ran against an empty view — four tests green on nothing, one test failing for an unrelated reason, which is how it was found at all. **A derived UI property is not a completion signal.** The repair is a monotonic completed-op counter on the bridge handle, surfaced on the render envelope, which the harness waits to *increase*; it also lets the panel ignore a wake for an operation it has already drawn. | D10, D14 |

| AP33 | `shellcmd/cmd_tree.go::cmdPut`, and the two bugs in it | **A fallback that turns malformed input into a well-formed entity.** `put <path> <type> <json>` read `args[2]` alone — so any payload containing a space was truncated at the first one — and then, when the fragment failed to parse, silently stored it *as a literal string*: `// Not valid JSON — treat as literal string.` The put succeeded, printed a content hash, and wrote an entity nothing can decode. **The cost is paid a layer and an hour away**: the failure surfaces in a consumer as `cbor: cannot unmarshal UTF-8 text string into Go value of type SiteManifest`, which reads as the *consumer's* bug — the same displacement AP30 and the §6a.3a signature trap have. A tolerant fallback is right for input that was never trying to be structured and wrong for input that plainly was; the discriminator is one `HasPrefix("{")`. Found by seeding a site by hand to demo the browser, not by any test — every layer's tests passed, because each layer did exactly what it was told. | D8, D19 |
| AP34 | the 2026-08-21 crash hunt, and a month of reading the wrong signal | **Believing a signal that was re-raised.** CoreCLR's handler re-raises any fault it cannot classify, so what reaches the coredump carries `si_code 128` (SI_KERNEL), `si_addr 0`, and a register context belonging to the *handler*. Two desktop dumps were read as null dereferences on exactly that evidence; the real fault was `si_code 2` (SEGV_ACCERR) with `si_addr = rsp-8` and rip on a `call` — a guard-page hit, i.e. a stack overflow, and on the **alternate signal stack** rather than the managed one. That is also why the runtime never printed `Stack overflow.` and createdump never fired: by the time it faults there is no stack to report on. Three further forensic channels were dead ends that each *looked* like a finding — the DAC rejects a systemd ELF core (`0x80004002`), the shipped `dotnet-dump` cannot run on the host at all (framework-dependent beside a self-contained publish), and `make crash` only ever decoded Go symbols for a crash with zero Go frames. **Read `si_code` before `si_addr`; catch the FIRST signal live before trusting any dump.** | D13, D19 |
| AP35 | four "negative" repro attempts, 2026-07-18 → 2026-08-20 | **A harness that drives the model under the control cannot find a bug in the control.** Every driver here called the method the click would have called — `NavigateForTests`, `HandlerBrowserModel`, the window driver — which is a deliberate and good design for testing models, and by construction executes no input dispatch, no hit-testing, no focus transfer, and nothing that runs before a panel's own handler. A fatal crash lived in exactly that gap for a month while four separate repro attempts came back negative and were honestly recorded as narrowing the search. **They narrowed nothing**: the search space they covered never contained the bug. A negative result is only evidence about the region the instrument can reach — so name the region. The instrument that was missing is real input (`make -C avalonia smoke-xvfb-click`), and it hit on the first seed. | D10, D23 |

| AP36 | `programs/host.go::Input`, from the generic host's first day until 2026-08-21 | **A periodic sampler used as an event sink.** A driver wrote the held-key mask straight to the input port; the tick read that port and only that port, at its own rate. Both halves are individually correct and the composition drops input: at interactive Life's 6 Hz the window is **166.7 ms**, a mouse click is ~25 ms, and a press that is superseded by its own release before the next tick **was never observed by anything**. Measured on a clocked host: **1 of 6 d-pad clicks moved the cursor; 6 of 6 when the button was held past a tick** — and 25/166.7 ≈ 15% is exactly 1-in-6, so the arithmetic and the observation agree. Nothing was broken in the panel, the bridge, the keymap or the step. The tell is **a producer and a consumer on different clocks sharing one cell**; the repair is a queue with the contract stated — *every value offered is observed by exactly one tick, in order* — bounded, coalescing at the tail, and shape-agnostic so the host still never decodes a program's bytes. | D10, D24 |
| AP37 | `avalonia/frontend/Panels/ProgramPanel.cs::HookPressRelease`, shipped 2026-07-27, dead the whole time | **`btn.PointerPressed += …` on an Avalonia `Button` never runs.** `Button` marks `PointerPressed` and `PointerReleased` **handled** in its own class handler, and class handlers are added to the event route *ahead of* instance handlers on the same element — so a plain `+=` subscription is silently discarded. The on-screen controller therefore never set the bit on press and never cleared it on release: a click was byte-for-byte indistinguishable from no click. **It shipped in a session that verified the controller pixel-for-pixel** (`smoke-xvfb-program`), which is the point — the buttons *rendered* perfectly, and rendering was the only thing measured. `AddHandler(…, Tunnel \| Bubble, handledEventsToo: true)` is the form that works; the duplicate write it can produce is free because the same value twice is one value. Note this defect is invisible from Go and AP36 is invisible from C#: **two independent breaks in one seam, each hidden from one side's tests, both found by the first test that crossed it.** | D10, D18, D24 |

| AP38 | `programs/life_edit.go`'s regen soup, shipped 2026-07-27, reported by an operator 2026-08-22 | **"Different" asserted where "independent" was meant.** Interactive Life's Regen button hashed `(gen, i)` to a new board — and the hash was **linear in both** under a power-of-two modulus. Only bits 16..18 of an LCG step are read, and bit *k* of that step depends on bits 0..*k* of its input, so the three bits read depend on nothing but `(gen·C + i) mod 2^19`: changing the generation is *arithmetically indistinguishable* from changing the cell index by a constant. The board was a 256-cell window into one fixed pattern and Regen only slid the window. Measured: consecutive regens matched the previous board at **0.980 under a cyclic shift of 9 cells** (gap 1), **0.965 @ 18** (gap 2), **1.000 @ 2** (gap 60) — and the operator's report was, verbatim, *"it just moves it one or two over."* The board is 16 wide; 9 cells is half a row. **The test that should have caught it was green and had an explicit anti-vacuity clause** — `if lifeCellsEqual(before, after) { t.Fatal("regen did nothing") }` — which is exactly the too-weak property: a translation is never equal, so the assertion passes on every one of these boards. The second tell was free and unread: a translation preserves the live-cell count, so population across regens had **σ = 0.76** where an independent draw at 3/8 density gives **σ = 7.75** — every board it ever produced had 96 cells alive. **A generator needs one nonlinear round**; the repair squares the mixed value (so the counter's contribution depends on the index it is mixed with) and folds the square's high bits down (squaring mod 2^k leaves the low bits weak). Cross-check the rule against AP20 and D19's family: the code was *correct as written and correctly reviewed* — the defect is in the property the test named. | D10, D24 |

| AP39 | `entitysdk/app.go`'s query wiring, from the SDK's first persistent store until 2026-08-23 | **A derived index written only by a live hook is empty against a persistent store.** core-go's three query indexes are in-memory by construction (`MemoryTypeIndex`/`MemoryReverseHashIndex`/`MemoryPathLinkIndex`) and are populated *solely* by the `"query"` sync hook — so they hold exactly what this process wrote. Paired with `-storage sqlite` and no backfill, the tree survives a restart and the index does not, and **`find`, `grep` and `compute aggregate` all go quiet at once** against a store `ls` is printing one line earlier. The asymmetry is the whole harm: had both halves been empty, the user reads "empty store" and is right; with one full and one empty they read *"the entity is gone"* when the truth is *"nothing asked the tree."* **And restart coverage existed — good coverage, which is the sharp part.** `TestStorage_Sqlite_LargeCorpusSurvivesRestart` ingests 500 entities, closes, reopens, and checks per-path content-hash byte-equality, the revision log, `List(prefix)` cardinality and content survival. It missed this completely because **every read it performs on the reopened peer goes through `Get` and `List` — the persistent location index — and not one goes through `system/query`.** The string "query" occurs in that file only in a comment about SQL query plans. So the generalization is not "we lacked a restart test", it is: **a persistence test that reads back through one path certifies that path, not persistence.** Enumerate the read paths a store serves and restart-cover each; a durable path and a volatile path answering the same question look identical in-process and diverge only on reopen. The tell is a **durable substrate wired to a volatile derivative with no startup path between them**: when a store is persistent, ask what else must be rebuilt to match it. Second instance of the D20 dividend in six days — the kernel already shipped `IndexMaintainer.Rebuild(li)`, whose own doc comment reads *"use for recovery or startup with persisted stores"*, and the entire defect was that nobody called it. **And the reference peer was already calling it**: `cmd/entity-peer/main.go` runs `queryMaintainer.Rebuild(p.LocationIndex())` unconditionally, with our exact rationale in its comment (*"harmless on memory backends where the tree is empty at start anyway"*) and a citation to `DESIGN-SQLITE-PERSISTENCE.md §4.3`. So this was never a shared gap to route upstream — it was **our wiring diverging from the reference wiring at a step nobody diffed.** Checking that before writing a packet is the D19 half of the lesson: the "core-go has this bug too" packet would have been wrong, and only reading their call site established it. When we re-implement a kernel assembly the kernel also performs, the omission is ours by default. | D10, D19, D20 |
| AP40 | `shellcmd`'s `put` ↔ `compute aggregate` seam, shipped with the verb, found 2026-08-23 | **Two verbs at opposite ends of one gesture disagreed about what a number is, and both suites stayed green.** `put` decodes with `json.Unmarshal` into an `interface{}`, so every JSON number arrives as `float64`, and CBOR core-deterministic encoding does not fold an integral float back to an integer. `extractNumericSize` accepted only the integer kinds. Net effect on the verb's own documented usage — `put files/a app/file '{"size":100}'` then `compute aggregate files` — was **"3 entities scanned, 3 skipped"**: the verb built to *"demonstrate compute usefully aggregates over real workbench entities"* could not read one written by the shell it ships in. Neither side was wrong alone and neither side's tests could see it: the extractor's cases construct Go ints directly, and `put`'s cases assert on the stored hash. **A type contract asserted on both sides of a seam and exercised on neither is untested** — the fixture that would have caught it is the one that starts where the user starts. Cross-check against AP33: the repair **refuses** a non-integral size rather than truncating it, because a silently-wrong byte total is the tolerant-fallback failure one layer up. | D10, D23 |
| AP41 | `Makefile`'s `doctor` ↔ `build` gap, from the day `doctor` was written (`13c51ad`, "give the repo a front door") until 2026-08-24 | **A check nothing calls.** `make doctor` verified the sibling `entity-core-go` checkout — the one condition no target in this repo can survive without — and **no target ever invoked it.** A person who skipped the README got forty lines of module-resolution spew naming a Go module path, and nothing naming the cause or the fix. This is **D23 in a second domain**: we already hold that *a model with no shipped surface is not shipped*, and the same law binds diagnostics — **an instrument nothing calls is indistinguishable from an instrument you do not have**, and it is worse than absence because its existence reads as coverage. Two properties make the class invisible to every test we own. First, **the failure is a property of the checkout, not of the code**: no suite can observe it, because a suite that runs at all is running in a tree where the sibling resolved. Second, **everyone who could notice is disqualified by having noticed already** — every developer, every CI job and every sweep runs in a tree with siblings, so six weeks of green sign-offs could not have surfaced it and were never going to. It took an outsider cloning the published mirror alone (arch, `ROUTING-2026-08-23-d`), and even *their* first isolation run reported EXIT 0 because the scratch directory still had a copy of the sibling beside it. The tell is a **precondition documented in prose and verified by an opt-in target**: prose is not a gate and an opt-in check is not a gate. The repair is one prerequisite edge and one predicate shared with `doctor`, so the reporting path and the refusing path cannot drift. Generalize before the next one: when a target *requires* a condition some target *checks*, wire them — and when writing a check, name the thing that will call it in the same diff. | D19, D23 |
| AP42 | `CANONICAL-DOCS.toml`, drifting from ~2026-07 to 2026-08-24 | **A manifest is published prose, and it goes false silently.** Our keep-list carried per-document blurbs advertising *"The 23 disciplines (D1–D23) … (AP1–AP27)"*, a *"six-boundary map"* and recipes *"P0–P6"*, while the documents they describe had reached **D1–D24, AP1–AP40, seven boundaries (A–G) and P0–P7**. The same file declared `github = ".../entity-systems/entity-workbench-go"` — an organisation that does not exist; every remote and the README's own link say `EntityChurch`. Nothing caught any of it, and nothing could: a `.toml` is read as configuration, so it is exempted by reflex from the review a document gets, and **its blurb is rendered to the public reader *instead of* the document**, which means a stale count is not a stale comment — it is a false published claim, and the one reader who could contradict it is the one who cannot see the source. The tell is a **declaration that restates a fact it does not own**: any count, version, URL or summary living somewhere other than its source will go false at a diff that never opens the file it lives in. Two repairs, and prefer the first — *don't restate* (describe the catalog, don't count it), and where a count genuinely helps, treat the manifest as a target of the same close-out that updates the doc. Corollary from the same pass: **a keep-list that drops a document cited by a published one ships a broken link** (`AGENTS.md` is public and instructs the reader to open `DOCTRINE-CRASH-FORENSICS.md`, which was undeclared) — so declaring a doc is part of adding it, not a later act of curation. | D9, D19, D23 |

| AP43 | `entitysdk/axis1`'s error semantics — drifted 2026-08-21, diagnosed 2026-08-23, **un**-diagnosed 2026-08-24, fixed 2026-08-25 | **A refutation that does not reproduce the failing shape.** Our 300-case differential sweep diverged on three cases and we named the cause correctly the day we found it: Axis-1 had not adopted `EXTENSION-COMPUTE` v3.26's contained-error semantics, with the six core-go commits cited. A later session, correctly noting that nobody had *measured* it, ran two probes — index a 2-element array at 4, then at -3, bare and `Construct`-wrapped — got **byte-identical `index_out_of_range` from both engines**, and declared the explanation *"ruled out."* The probes were sound and irrelevant: **a bare index is a CONSUMED position, where both engines were already correct.** The divergence exists only at a *closure-result* position inside a collection primitive (`map`'s output element), which neither probe went near. All three cases were one shape — `length(map(arr, λe. e + <oob index>))` — where the reference contains four error values and answers 4. The asymmetry that makes this a catalog entry rather than a slip: *"nobody measured this"* is cheap and usually true, while *"I measured it and the explanation is dead"* is very expensive — it retires a correct diagnosis, replaces it with `cause unknown`, and **that phrase propagates faster than the original because it sounds more rigorous.** Ours reached a published CHANGELOG, a backlog row, an outbound release packet and every seat in the release inside a day, and it converted a scheduled piece of work into an unschedulable one. The tell is a **probe whose result is compatible with the hypothesis being true**: if the mechanism you are testing would not have fired under your probe, a clean run is evidence about the probe. Repair, in order: state which position/path/branch the hypothesis predicts will fail; show the probe *reaches* it (a failing run before the fix, not just a passing one after); only then let the refutation stand. Cross-check against AP38 — same family, different direction: there the *assertion* was too weak to fail, here the *probe* was. And the instrument that ended it in one run is the one to reach for first next time: regenerate the seed, dump the IR, **evaluate every subnode on both engines children-first, and print the deepest disagreement.** | D19, D24 |
| AP44 | `fetch`/`workbench`/`shellcmd`'s layout discovery — four sites, from the day each was written until 2026-08-30 | **A refusal that enforces an invariant no spec sentence states.** All four of our consumer surfaces read the well-known `{origin}/transport-profile`'s `peer_id` as *the* peer that origin serves, and refused when an operator's pin named a different one — *"origin X advertises peer A; you pinned B — refusing rather than choosing between them."* **NETWORK §6.5.3 makes that object a cold-start entry point (Mode A2), not an exclusivity claim**, and nothing in the corpus says an origin hosts one peer. The live public federation co-hosts two: `entitychurchregistry.org` features its **site** peer in the well-known object while the **registry** peer — the entire reason the domain exists — sits beside it under its own peer-rooted prefix. So the refusal made the cohort's only public registry unreachable from `entity-fetch`, from `entity-shell`'s `registry`/`browse`/`open`, from `workbench.BrowseModel` (and therefore the Avalonia **Browser** panel) and from `workbench.ConsumeModel` (the **Publisher Verify** panel) — every naming surface we ship, at once. Two properties made the class invisible. First, **every fixture in this tree serves one peer per origin** — `crossimpl-rust-site`, the publish fixtures, `registry_roundtrip_test.go` — so this was not under-coverage but a mis-shaped fixture: *a fixture that models one instance of a plural relationship cannot fail on the plural case, and its greenness is not evidence about it.* Second, **a false refusal reads as rigor and produces no wrong answer to catch** — it produces no answer, which at a consumer is indistinguishable from a broken origin, so the failure is always attributed outward. Note all four sites phrased it as a security property in their own words, independently, and none was ever questioned. The tell is a **refusal whose message asserts a fact about the world**: *"advertises"*, *"is"*, *"would not be the same publisher's"* — grep your refusals for claims and ask which sentence makes each one exclusive. The repair is the durable half and it is a split, not a relaxation: **a derivation is safe exactly when someone ELSE's key checks it.** The consumer paths now re-base the origin's layout onto the pin (`fetch.Layout.RebaseTo`, whole path segments only), because the very next fetch is that peer's own signed root and a wrong substitution fails closed at the signature. The **issuing** path (`registry issue`) still refuses, because there the derived reach would go into a binding *we* sign, our signature would be the only thing asserting it, and nothing downstream could catch a bad one. Gates: `fetch/rebase_test.go` and `make consume-live`. | D10, D12, D19, D23 |
| AP45 | `workbench/browse_model.go`'s `SiteDefaulted` doc comment, written ~2026-08-21 and believed until 2026-08-30 | **A dismissal recorded as a doc comment is invisible to review forever.** Our browser had no way to know which of a publisher's sites is its front door, so it opened the first in byte order and *confessed* — a `SiteDefaulted` flag plus a careful comment: *"there is **no landing-site field anywhere in the tree** to consult: `entity-browser-rust` carries theirs in an `entity-deployment.json` beside the emission, which is deployment configuration and not something a signature covers."* Every clause of that is true. The conclusion drawn from it — *so there is nothing to read* — was not, and **the comment names the exact file that holds the answer.** `{origin}/entity-deployment.json` carries `home_site` AND `name_registry_pin`, which are precisely the two facts we were telling operators to supply out of band. We were opening `billslab-entity-system` on a domain that declares `billslab-main`, and requiring a hand-typed peer-id to reach a registry whose peer-id the origin publishes in a well-known JSON object. The operator found both in minutes by using the GUI. What makes this a catalog entry rather than a miss: **an unexamined gap gets re-examined, and a gap with a written rationale does not.** A `TODO` invites work; a paragraph explaining *why the limitation is correct* closes the question, and it closes it for every future reader including its author. It also launders a scope decision into a fact about the world — *"not something a signature covers"* is true and irrelevant, because the thing was never going to be signed and did not need to be. The tell is a **comment that justifies an absence by citing a source it does not then read**: if the prose names a file, an endpoint or a field, the diff should either consume it or say what was tried. Repair: treat *"there is no way to know X"* in your own tree as a claim requiring the same evidence as a claim about a sibling repo (D19/D20) — and prefer a flag that says *"unknown"* over a paragraph that says *"unknowable"*. Cross-check AP44, found the same week: there we enforced an invariant nobody stated, here we recorded a limitation nobody had. Both are the codebase deciding the world is smaller than it is; the difference is that this one wrote the evidence down first. | D12, D19, D23 |

| AP46 | Every row template in `avalonia/frontend/` — all nineteen sites, each from the day it was written until 2026-08-31 | **A framework that types a parameter non-nullable and passes null makes the type system an accomplice, not a defence.** Avalonia's `FuncDataTemplate<T>` declares its builder as `Func<T, INameScope, Control?>` — `T`, not `T?` — and then calls it with **null** while tearing down a recycled container: clearing an `ObservableCollection` that a virtualizing panel has realized runs `Clear → RecycleElementOnItemRemoved → ClearContainerForItemOverride → ClearValue → TemplateBinding.PublishValue → ContentPresenter.ContentChanged → FuncDataTemplate.Build(null) → your lambda`. Every row builder in this frontend dereferenced its parameter on the first line, was warning-clean under `<Nullable>enable</Nullable>`, and was a null dereference. `BrowserPanel.Refresh`'s `_names.Clear()` hit it on the first real navigation; because `CrashDiagnostics.InstallDispatcher` deliberately declined to set `e.Handled`, the symptom was not an exception but **SIGABRT and an 872 MB core dump**, three times in one session, in front of the operator. The panel's `Refresh` also aborts mid-method, so the page never renders — *"it crashed"* and *"it doesn't load"* were one defect. Two properties made the class invisible. First, **the hazard is a property of the framework call, not of the row builder**, so no amount of reading the nineteen builders could reveal it and no reviewer was ever going to. Second — the transferable half — **`Show()` is not a layout pass**: the existing `BrowserPanelTests` mounted a `Window`, called `Show()`, populated the list and cleared it, and never realized a container, so the teardown path was not merely under-tested but *unreachable* from the suite. 74/74 green, against a fault that fires on the operator's first click. The tell is a **fixture that constructs the world but never makes it run** — mounting without laying out, wiring without dispatching, enqueuing without ticking (cf. AP36, same shape at the input port). Repair, and note it is deliberately not nineteen null checks: **one guarded factory at the framework boundary** (`Panels/Rows.cs::Rows.Of<T>` — null row renders nothing, a throwing builder renders a red row naming its `[CallerFilePath]` site), plus a **bounded** containment policy at the dispatcher so a cosmetic row fault cannot take a session (the old *"record, then let it take its course"* comment was right about state corruption and wrong as a blanket rule; the budget preserves its concern). Cross-check AP44: there a fixture modelled one instance of a plural relationship; here a fixture modelled a control that is never laid out. Both are green suites measuring a world the user does not live in. | D10, D19, D23 |

| AP47 | `workbench/site_model.go::normalizeInSitePage` + `MarkdownRenderer`'s link emission — from the day each was written until 2026-08-31 | **A parity claim in a comment is not a gate, and a "future concern" is a shipped defect with a note on it.** Two halves of one user-visible failure: *every link on every page of the live federation was dead.* (1) `ClassifyTarget`'s doc said *"Mirrors egui-rust `location.rs::classify_link`"* and the in-site half did not — the reference resolves an href against the **current page's directory** and strips a trailing `.md`/`.markdown` from the final slug; ours stripped leading `./ / ../` in a loop, ignored the current page, and kept the extension. So billslab.com's front page link `[Support Bill's Lab](support.md)` asked for the key `support.md`, which the signed root does not commit, and the walk correctly answered `page missing`. This is **Layer-2 algorithm contract** — a slug addresses bytes in a content-addressed tree, so a divergence is not a rendering difference, it is two implementations fetching different keys — and there was no differential test, only the sentence claiming there was no need for one. (2) Even a correct slug could not have been reached: links rendered as a styled `Span`, and an Avalonia `Inline` is not an `InputElement`, so the markup was **unclickable by construction** under a comment reading *"Click-to-open is a future concern."* Both halves are the same error in different materials: **a claim about behaviour, recorded in prose, standing where a test should be.** The tells are specific and greppable — *"mirrors"*, *"same as"*, *"matches <other impl>"* with no vector shared between them; and *"future concern"* / *"not yet wired"* on a surface a user can already see and click. Repair: the reference's **own unit-test vectors, lifted verbatim** (`site_link_crossimpl_test.go`) with an explicit instruction that a failure is routed, not locally corrected; and click tests that dispatch **real pointer input at hit-tested coordinates** rather than invoking the handler, because the defect was that input could not reach the element — a handler-invoking test passes against the broken `Span`. That second test earned its keep immediately: it caught a double-fire in the fix itself (`Tunnel \| Bubble` registered on one element runs the handler on both passes, i.e. two navigations and two history entries per click). Cross-check AP45: there a comment closed a question by explaining why a gap was correct; here a comment closed one by asserting a property nothing checked. | D10, D12, D19, D23 |
| AP48 | `fetch/consume.go::Consumer` — from the day the consumer was written until 2026-08-31 | **A freshness rule that is right about the mutable entry point, applied to the immutable body underneath it.** `Consumer` carried the sentence *"every verification starts from the manifest, because a cached root is a freshness claim nobody made"*, and it is correct — about the manifest, which is the one object at a stable URL whose bytes change under you. **Everything below it is content-addressed**: `{content}/00/8d/008deffb…` is a URL whose path *is* the SHA-256 of the body it returns, and `decodeVerified` recomputes and refuses a mismatch before the bytes leave the package. Holding that body under its own hash is not a freshness claim, it is the identity the substrate is built on. So is a `WalkResult`: a CHAMP trie rooted at H has exactly one key set for all time, because every edge in it is a content hash. Measured against the live federation: opening `billslab.com` cost **7.3 s / 61 requests**, clicking a link in it **6.2 s / 60**, and Back **5.9 s / 60** — 51 of every 60 being the *same* CHAMP nodes, fetched serially at ~90 ms each. The publisher's own transport profile declares `freshness: "static-immutable+signed-pointer"`, a field we parse into `Layout.Freshness` and never read. **The reference implementation had written the answer down**: `entity-browser-rust`'s `SignedSession` doc comment says *"5 fetches for the first page, 2 for the next"* against our 61 and 60. And the sting is that the "paranoid" shape was **strictly weaker**: the same comment names the `seq` floor, which a client rebuilt per navigation cannot enforce at all, so an origin could serve `seq 5` for one page and `seq 3` for the next — a correctly-signed replay, page by page — and nothing noticed. The tell is a **cache refusal justified by a property of a different object in the chain**; ask which object is mutable and re-scope the rule to it. Repair: `fetch/cache.go` (blobs by hash, walks by root hash, byte-bounded), one `Consumer` per publisher for the session, a real seq floor, a concurrent walk, and a connection pool sized to it. After: **2.4 s / 61, 0.36 s / 4, 0.23 s / 3.** | D6, D7, D20 |
| AP49 | `avalonia/frontend/Panels/BrowserPanel.cs::Refresh` + the `View` DTO — from the day the panel was written until 2026-08-31 | **A field that crosses a boundary and is never read is indistinguishable from a field that is never sent — and an unconditional redraw is a correctness surface, not a performance one.** Two defects in one method, both reported by the operator as feel rather than as bugs. (1) The operator's report was that the panel never showed the registry pin at all. `BrowseModel` computes `RegistryPinFromOrigin` (AP45's trust-on-first-use flag) and `RegistryRebasedFrom` (AP44's third provenance state) precisely so a surface can report them; the bridge marshals the whole view, so both were on the wire. `BrowserPanel.View` **did not declare either property**, and `System.Text.Json` discards an undeclared member in total silence — no warning, no exception, no diagnostic. `entity-shell` met the obligation in full; the GUI, the surface an operator actually uses, met none of it, and every test stayed green because none looked at a value that had quietly become `false`. The registry identity *was* rendered — below an expanded seven-field pin form, i.e. below the fold of a 300px column. (2) *"The way it randomly moves the screen around, I haven't figured out the logic."* There was none: `Refresh` unconditionally `Clear()`ed and rebuilt the name list, the site list, the trust rail and the whole page body on every wake, and `MarkNavigating` blanked the rail for the duration of a navigation. Three columns re-laid out per click, the middle one losing its scroll offset because its content had been replaced. The rail-clearing was a **right rule applied one step too early**: the page does not become fresh when a navigation *starts*, so clearing the chain there deleted a true statement and left a page with no provenance beside it. Repair: remembered signatures so an unchanged list is untouched, a dimmed-and-labelled rail instead of an emptied one, per-address scroll memory, and the DTO's missing fields — with the provenance sentence pulled out as a **pure function** so AP45's obligation has a gate that costs one call instead of a fixture that does not exist. | D10, D19, D23 |
| AP50 | `workbench/site_paths.go` + `MarkdownRenderer.EmitLink` — from the day each was written until 2026-08-31 | **Two thirds of a live site was unreachable because we had implemented the convention's nouns and not its pictures.** A site is `manifest` + `pages/` + **`assets/`**, and we had no path helper, no resolver branch, no renderer and no classifier case for the third. On `billslab.com`'s methodology site that is **665 of 966 committed keys** — the entire figure corpus. Two independent reasons it was invisible. (1) **The wire form is not markdown.** The canonical grammar is a directive, `::embed[caption]{ref=assets/figures/x.png}`; `![alt](src)` is the lightweight form and is lowered *up* into it at ingest. Markdig has no idea what a directive is, so thirteen figures per gallery page parsed as literal text and rendered as their own source. The operator went looking for image links and reported finding none — correctly, because there were none. (2) **Markdig models an image as a `LinkInline` with `IsImage=true`**, so had the grammar matched, every figure would have fallen through the link emitter and become a clickable link to a page named `assets/figures/x.png` that no site commits — 665 dead links instead of 665 figures. The transferable tell: **when a convention is implemented from the paths one has happened to see, the missing branch is silent by construction** — nothing 404s, nothing errors, the content simply renders as prose. Repair: `AssetsPrefix`/`AssetPath`, `ParseEmbeds`, an optional `AssetResolver` seam, a lazy asset export on the bridge, and `Image` in an `InlineUIContainer`. The load-bearing piece is `AssetNameFromRef`, which is a **security gate, not a path helper**: it refuses `https://…`, `//…`, `/…`, `data:` and any `..` segment, so a hostile page body cannot make the renderer fetch a tracking URL — lifted with the reference's own vectors, because a resolver that is *more* permissive than the reference accepts bodies the reference renders differently. | D10, D12, D23 |

| AP51 | `avalonia/frontend/Panels/BrowserPanel.cs` — caught in the working tree, 2026-08-31, never committed | **A file can be unreviewable without being wrong, and the grep that would catch it cannot see the byte it is looking for.** Seventeen raw C0 control bytes — NUL, SOH, STX — were typed *literally* into C# string and char literals as the separators for the list signatures that gate a redraw. Every one is semantically correct and the compiler is happy. But **git calls any file with a NUL in its first 8000 bytes binary**, so the 1513-line centrepiece of a session's work rendered in `git diff --stat` as `Bin 36537 -> 64640 bytes`: no diff, no blame, no merge resolution, and a review that saw a size change instead of 643 added lines. The defect is invisible in every editor, survives `gofmt`/`dotnet format`, and passes every test — because nothing about the *program* is wrong. **The transferable half is the guard.** The obvious check is `grep -P '[\x00-\x1f]'`, and it is structurally incapable: GNU grep matches on NUL-terminated C strings, so a NUL can never appear in a pattern. Run it against a file `od -c` proves contains `\0` and it reports the file clean and exits 1 — **a false negative shaped exactly like a pass**, which is strictly worse than no check, because it certifies the one thing it cannot see. (`grep -I` classifies rather than matches and does see it.) The rule: when a sweep's subject is a byte, a delimiter, or an encoding property, ask whether the tool's own input representation can *hold* the thing being searched for before trusting a clean run. It recurred within the same session — documenting it put two live control bytes into `docs/STATUS.md`, a **published** file, because the escape text was interpreted on the way in. Fix is always escapes (`"\u0000"`), never a `.gitattributes` binary marker: the marker keeps the bytes and throws away the diff, which is the cost rather than the cause. | D10, D24 |

| AP52 | `entitysdk/workspace_state.go::legacySelectionFields` + `SaveWindowContent` — from the day each was written until 2026-09-01, found by **entity-browser-rust** reading our tree | **We widened a spec's retired-field list by local judgement, and a conformance channel became a false accuser.** `GUIDE-ENTITY-WORKBENCH-APP` §5.4 rule 3 names exactly three retired Selection fields — `source_window`, `source_panel`, `content_type` — and requires a WARN when one is read, because *"silent tolerance hides non-conformant emitters that should be fixed"*. Our list had **four**. The fourth was `paths`, which the same section's schema block declares live and optional: *"the wider selection set when the user has shift-clicked / ctrl-clicked ... multi-select-aware renderers populate"*. So every conformant multi-select emitter that used the field got told it **is NON-CONFORMANT**, by name, on the one channel the ecosystem has for finding emitters that actually are. **A false accusation on a conformance channel is worse than silence, because silence is ignored and an accusation is acted on** — the cost lands on a *correct* implementation, and it is invisible to us because we are the accuser, never the accused. This is AP44's shape (a false refusal reads as rigor) moved from our own refusals to our judgements about other peers. The unit test **pinned it**: it looped over all four field names asserting each produced a WARN, so the wrong behaviour was the assertion, and green meant conformant to a rule nobody wrote. Paired defect in the same file, same root: §4.2's slot table makes `app/state/window` **MUST carry a `content_type` field**, and `SaveWindowContent` wrote `content-type` with a hyphen — satisfying the MUST in spirit and failing it in fact, since a reader looking for the field the spec names finds nothing. The tell for both: **an implementation does not get to retire a field the schema still declares, or rename one the schema spells** — when a list or a key mirrors a normative document, diffing it against that document is the review, and "it looked like the others" is how the fourth entry and the hyphen both got in. | D12, D19, D24 |

| AP53 | `MarkdownRenderer.EmitInline` / `AppendText` — from the day each was written until 2026-09-01 | **An unbounded recursion over untrusted input is a crash our diagnostics cannot see, cannot catch, and cannot log.** Both inline walkers recursed once per nesting level of a *remote page body* with no depth bound. A stack overflow on .NET is **uncatchable by construction** — the runtime fails fast at the guard page rather than raising anything, so there is no exception, no `Dispatcher.UnhandledException`, no `TaskScheduler` channel, and **no crash log**, because there is no stack left to run a handler on. It surfaces as a bare SIGSEGV, which reads as a native memory fault and sends the investigation to Boundary D/G. AP46's containment does not help: that catches *exceptions* at the UI fault boundary, and this raises none. **RETRACTED, 2026-09-01, same day, by measurement — and the retraction is now the more valuable half; see AP55.** This entry was opened on the reading that a coredump whose faulting thread carries N consecutive frames returning to ONE address *is* a runaway recursion: 45 identical frames, systemd truncates a backtrace, therefore the real depth was larger, therefore stack overflow. Every clause true except the last. Scanning the stack instead of counting the printed frames gives a **uniform 448-byte stride, exactly 45 of them, 19.2 KB, in a thread whose frame chain reached 24 KB below its thread descriptor** — an ordinary recursive walk over a UI tree, in a thread with at least a megabyte of stack. The faulting thread was also a **background** thread carrying `libSkiaSharp` frames, and both inline walkers run only on the UI thread, so it is doubly not this. `MaxInlineDepth` **stays as hardening and fixes no observed crash**; the AP is kept because the defect class is real on its own terms (a remote page body chooses its own nesting depth), not because it explained anything. The transferable rule: **every recursive descent over a structure we did not author needs a depth bound at the point it is written** — the input's shape is the attacker's choice, and this is `AssetNameFromRef`'s hazard class reached through document structure instead of a URL. | D6, D10, D24 |

| AP54 | `avalonia/Makefile::up` (the `run.log` path) + `CrashDiagnostics`'s breadcrumb ring + `host-run` — from the day each was written until 2026-09-01 | **A diagnostic that has never been watched producing output on the path it exists for is not a diagnostic, and it audits as one.** Three instances, found together. (1) **The build deleted the evidence.** `up` tees the run's stderr — which, with `WB_PANEL_LOG=1`, is the complete breadcrumb stream up to the fault — to `dist-native/run.log`, and `extract` does `rm -rf` on `dist-native`, and **every build target runs `extract`**. So the log is destroyed by the next build, and for the 2026-09-01 crash it was. This doctrine's own §1 says *"write artifacts outside `dist-native/` or copy them immediately"*; we wrote that rule about smoke artifacts while the most important log in the repo sat in the named directory. (2) **The forensic guarantee described a code path that did not exist.** The breadcrumb ring reached disk only from `WriteFatal`, the *managed* fault handler — the exact path a hard SIGSEGV does not take — while the class comment promised "the breadcrumb ring on disk up to the last flushed line". Nothing flushed it. Measured: the crash log's last breadcrumb is timestamped **seventeen hours** before the fault. (3) **Arming depended on which target the operator typed, and nothing recorded which.** `run-with-dump.sh` was copied into place by `make up` alone; `make host-run` (`make gui-run` at the root, called "the documented fast loop" in our own `AGENTS.md`) exec'd the bare binary. **This is AP41 (*an instrument nothing calls*) in its third domain, and the nastier variant, because AP41's check passes**: something *does* call the script, the grep succeeds, the script is real and correct. The question that catches this one is not "is it called?" but **"is it on the path the operator takes, and has anyone watched it produce output there?"** **A caution recorded at the same time, because the first draft of this row got it wrong:** it asserted that *every* operator crash was captured with createdump disabled — plausible from (3), and false. The crashed process's environment is inside the coredump and says `DOTNET_DbgEnableMiniDump=1`; **createdump was on and did not fire**, as it also did not on 2026-08-21. That is D25 recurring inside the entry that ratifies D25, caught only because the claim was measured before it was committed. Repair: run logs move to `avalonia/run-logs/` (timestamped, outside the `rm -rf`), breadcrumbs write through to `~/.entity/crash/*.trail` as recorded, both launch targets share the wrapper, the wrapper adds `DOTNET_PerfMapEnabled` (genuinely absent, and without it a JIT frame can only be identified by hand-disassembly), and every artifact states **which instruments were armed** — because a missing minidump reads identically whether createdump was off or ran and found nothing. **Still open: createdump is enabled and produces nothing for this fault class, and why has never been tested.** | D19, D23, D24, D25 |

| AP55 | the 2026-09-01 SIGSEGV triage — the wrong classification stood for hours and reached `STATUS.md`, the charter and a source comment | **We classified a crash from a printout that is documented to truncate, when the refuting measurement was inside the same artifact.** `coredumpctl info` showed 45 consecutive frames returning to one address and stopped. The inference — *systemd truncates, so the real depth is larger, so this is an unbounded recursion, so it is a stack overflow* — is three steps, each individually reasonable, resting entirely on a **count produced by a pretty-printer with a frame limit**. Scanning the stack gives the answer in one pass: uniform 448-byte stride, exactly 45 frames, 19.2 KB, a chain reaching 24 KB below the thread descriptor in a thread with ≥1 MB of stack. **Not an overflow — an ordinary recursive walk.** Everything downstream inherited the error: a depth bound shipped as a fix, an AP entry was opened calling the frame count "the whole lesson", and a source comment recorded the crash as explained. Note the *shape*, because it is what makes this expensive: this is **AP15 one layer down** — a fail-fast test runner's failure count is a lower bound, and so is a truncating backtrace's frame count — and it is the second instance of the AP34 failure (reading `si_addr` from a re-raised signal), which is why D25 is ratified rather than catalogued. The general tell: **a field that PRINTS is not a field that ANSWERS.** Before a crash artifact's number classifies anything, say what produced the number and what it is guaranteed to describe. | D25, D24, D19 |

| AP56 | `docs/STATUS.md` §0H + `FILE-REPLICATION-LANDSCAPE.md` §5 + the matching row in our upstream-ask index, 2026-09-01 — a **published** description of a sibling's defect, wrong for a day, corrected by the M1 reproducer | **A sentence that names its own missing evidence still asserts the claim, and a reader cannot tell it apart from the measured sentences beside it.** We described `ext/localfiles`' reverse-write window as dropping a *filesystem* event, concluding that an operator's own edit inside the window is "discarded as an echo — **silent data loss, no error**". `isRecentlyWritten` is consulted in exactly one place, which handles **tree** events; the watcher's ingest path never consults the tracker at all, so the operator's edit is ingested normally (measured: 2.0 s, real inotify, clock armed). The claim came from reading one function correctly and generalising it to an operation nobody ran — **D19/AP43 pointed at our own tree instead of a sibling's**, which is the variant that gets no scrutiny because there is no other team to disagree. Three properties made it durable and are the transferable part. **(1) The same bullet said *"not routed yet — it needs a reproducer, because per AP43 a probe that does not reach the mechanism refutes nothing."*** Naming the missing evidence read as rigor and changed nothing: the assertion was still there, in the indicative, and it propagated into two more documents and a published one. **(2) The error flattered us** — we described a defect *milder* than the real one (a lost operator edit is at least visible to the operator, who still has the file open; a tree update that never reaches disk is visible to nobody on either side), so nothing about it felt like an overclaim to review against. **(3) It sat in a list beside measured findings** with no typographic or grammatical difference, so its evidentiary status was invisible at the point of reading. The rule: **where a conclusion has not been run, write what is unknown, not what is probably true** — and if a claim about another team's code is worth publishing before it is measured, it is worth marking as unmeasured *in the sentence*, not in a caveat further down. Prefer a flag that says *unverified* over prose that says *needs verifying*, which is AP45's lesson in the tense one step earlier. | D19, D24, D25 |

| AP57 | `LocalFilesPanel` + `avalonia/bridge/local_files.go`, from M0 (2026-09-01) until the same day | **A READ-ONLY surface over a READ-WRITE model is a D23 violation the reachability sweep cannot see.** M0 landed the Local Files panel and not the verbs it was specified with, so the shipped GUI could list filesystem mounts and could not make one — the entire mount pipeline (validate target, mint the scoped chain capability, register the source→target mapping, persist the RootConfig, subscribe, start the watcher) lived inside `cmdMount` and was reachable only by typing a sentence at a Shell panel. **`make reachability` passed throughout and was correct to**: it asks whether a model has *a* surface, not whether the surface can do what the model does, and one `Render` export satisfies it completely. So this is D23's shape with the model **half**-surfaced, and it is strictly harder to see than the unsurfaced case the sweep was built for — there is a panel, it works, it is in the picker, and nothing is missing until you try to do the thing. The tell to grep for is **a panel with no verb in it**: a bridge area whose exports are all `Open`/`Render`/`RegisterWake`/`Close` while the model behind it has operations. Fix: extract the operation to a renderer-neutral function both callers share (`shellcmd/mount_op.go`), per the standing *DRY the integration, not the renderer* rule — the same extraction makes the verb and the panel incapable of drifting. Two notes carried from doing it. **A formatted error is not a surface contract**: the target-conflict refusal was a multi-line string, fine for a terminal and useless to a panel that wants to list what is in the way and offer to proceed, so it became a typed error whose `Error()` renders the original text — the terminal did not change and the GUI gained the structure. And **a verb must report what it did NOT do**: unmount cannot stop the watcher (the kernel exposes `StartWatching` and no `StopWatching`), so every surface says so rather than implying a clean teardown, which is AP45 attached to an action instead of to a field. **Bound on the follow-up sweep, stated rather than implied:** the other bridge areas were scanned by export list only, not audited. That scan found no second instance — discovery looked like one and is not, because a nearby peer's row prefills the connect field, which is a complete edge — but an export-list scan is a weaker instrument than the audit this deserves, and the known `Local Site` gap (no export listing the local peer's own sites) is adjacent to this class. | D23, D19, D24 |

| AP58 | `LocalFilesModel.Render` (`workbench/local_files_model.go`) and `cmdMounts` (`shellcmd/cmd_local_files.go`), from the day each was written until 2026-09-01 | **A path the store HANDED BACK is not a path you can do prefix arithmetic on, and the cheap test fixture is exactly the one that cannot see it.** `Store.List(prefix)` accepts a tree-relative prefix and returns **peer-qualified** paths: the prefix goes through `NamespacedIndex.canonicalize` on the way in, the entries come back out of the inner index carrying the `/{peer-id}/` they are stored under. So `strings.TrimPrefix(e.Path, "system/config/local/files/")` trims nothing, and every downstream test on the result — `== ""`, `strings.Contains(root, "/")`, a map key, a re-derived child path — silently gets the wrong answer. **Live in shipped code**: the Local Files panel filtered every row out on the `Contains` check and rendered *"no filesystem mounts on this peer"* for a peer that had just mounted one. The mount had succeeded, written its config and started its watcher; the only surface built to show it reported it absent. `mounts` had the same defect one shade milder — it printed the qualified path as the root NAME, which is not a name `unmount` accepts. **Why every test missed it is the transferable half.** The scaffolding store (`NewStore(NewMemoryContentStore(), NewMemoryLocationIndex())`) has no `NamespacedIndex`, so `List` returns bare relative paths and the arithmetic works; every model test in the package used it, and the namespacing only appears on a store from `CreatePeer` — which is what every real peer has and what no unit test had. That is **AP4's shape at the fixture layer**: the pipeline under test was not the pipeline that runs. The general rule: **a fixture that omits a wrapper the production object always has cannot fail on anything the wrapper changes**, and here the wrapper changes the *return-value shape* of the most-used read in the codebase. Enumerate what production wraps around a collaborator before deciding a memory double is equivalent. | D19, D24, D11 |
| AP59 | the mount row's `FileCount` (`workbench/local_files_model.go`), M0 (2026-09-01) until the same day | **A health number measured at the layer that cannot fail is worse than no number, because it reads as reassurance.** A mount writes into two places: `local/files/{root}/` (the SOURCE layer, one record per admitted file, written by the kernel's watcher) and the target prefix (the DOCUMENT layer, one `doc/*` per file the ingest chain lifted). The panel's one count read the source layer. So a mount of 400 photographs and one README displayed **"401 entities in tree"** while holding exactly one document anyone could open — because the ingest handler classified by a single `isMarkdownPath` predicate and returned `type_not_handled` for everything else, writing nothing and telling no surface. **A number that goes up is the most reassuring thing a panel can show, and this one measured the step that has no failure mode.** Two rules. **(1) When a pipeline has a lossy stage, the count must be reported on BOTH sides of it**, separately — `FileExplorerOutput` now carries `TotalFiles`, `Ingested` and `NotIngested`, and the third is the one that answers *"why can't I open anything"*. **(2) A per-item absence must carry its REASON, not merely be absent**: every explorer row without a document says why (not ingested / excluded by this mount's filters / unknown, no target prefix bound), because a blank column is indistinguishable from a healthy one. Note that the underlying defect had been *documented* in a source comment that named the fix — *"the long-term direction is a per-extension type registry"* — for as long as it existed, which is AP45's dismissal-in-a-doc-comment shape: nothing surfaced the consequence to anyone who could have prioritised it. | D23, D24, D19, D6 |

| AP60 | `FileExplorerModel.Close` / `SetRoot` (`workbench/file_explorer_model.go`), 2026-09-01, caught before commit — by a sweep that hung | **Cancelling a subscription while holding the lock its own callback takes is a deadlock, and it presents as a SLOW TEST rather than a failing one.** `Store.OnPrefixChange`'s cancel closes the watch and then *waits* for its delivery goroutine to exit; that goroutine is in the model's event handler taking `m.mu`. A `Close` that holds `m.mu` across the cancel is the two of them waiting on each other, and Go mutexes are not reentrant. There is no panic, no race report, no message: `make test-each` sat on the `workbench` suite for **sixteen minutes** and would have eventually reported a 30-minute timeout naming no test and no reason. The same hazard exists on the attach side and is louder only by luck — `OnPrefixChange` delivers its seed **synchronously on the caller's goroutine** when the store has no watch hub, so subscribing under the lock deadlocks immediately in unit-test scaffolding. The rule this model states in one line: **never call into the store while holding the model's lock.** **The second-order finding is the more expensive one.** The first regression test written for this *passed against the deadlocking version* — one close under churn, because the deliverer has to be blocked on the mutex at the instant the closer takes it, and one attempt does not reliably hit that window. It was two minutes from being committed as a gate that proved nothing, having been "verified" by a green run on the fixed code. **A race gate needs a control arm and REPETITION**: forty open/close cycles against a continuously-written store deadlocks the broken version in seconds. AP43's rule, restated for concurrency — *a probe that does not reach the mechanism refutes nothing*, and for a race, one shot usually does not reach it. | D19, D24, D10 |

*Enforcement (AP60):* `workbench/file_explorer_model_test.go::TestExplorer_CloseDoesNotDeadlockUnderDelivery`
— forty open/close cycles against a store being written continuously, each bounded at two seconds
so a deadlock reports in a sentence instead of stalling the sweep. **Verified against the broken
version**: restoring the cancel-under-lock shape makes it hang in `onTargetEvent` waiting on the
mutex, which is the whole reason the looped form replaced the single-shot one.
`TestExplorer_WakeSurvivesAMountSwitch` guards the fix's own hazard — the first correction cleared
the renderer's callback on every re-bind, which would have left a panel live-updating for exactly
one mount and silently static for every one chosen afterwards.

| AP61 | `FileExplorerPanel.OnRowSelected` (`avalonia/frontend/Panels/FileExplorerPanel.cs`), shipped 2026-09-01 in the same commit as the panel, found by the operator the next morning | **An end-to-end test that drives data to the last viewmodel and never SELECTS a row has not tested the panel — and a fixture value the production writer never emits cannot fail on a unit mismatch.** The field carried Unix **milliseconds** (every producer writes `info.ModTime().UnixMilli()` — `ext/localfiles/watcher.go`, `ext/localfiles/operations.go` ×2, our own `mount_sweep.go`), was *documented* as "a Unix second", and the renderer called `DateTimeOffset.FromUnixTimeSeconds`, which throws for any date past year 9999 — i.e. for every real mtime. So **every file row an operator clicked threw**, the preview pane never updated (the throw is upstream of `LoadPreview`), and the **ninth** click ended the process, because `MaxContainedUiFaults` is 8. **Two independent reasons the suite could not see it, and both generalise.** (1) `A_Mounted_Directory_Of_Mixed_Kinds_Becomes_Browsable_Files` is a genuinely strong real-session test — real directory, real watcher, real ingest, real bridge — and it asserted on **row viewmodels**, stopping one method call short of the code that renders a row. Crossing seven layers to the data and never triggering the display is a gap that reads as thorough coverage. (2) The envelope test hard-coded `"modifiedAt": 1700000000` — a plausible-looking **seconds** value that no producer in either tree emits — so it asserted the decode and could never catch the unit. This is AP58's shape at the level of a *value* rather than a *wrapper*: **a fixture that is not what production produces cannot fail on the difference.** Two rules. **Put the unit in the field name when it crosses a boundary** (`ModifiedAtMillis`), because a doc comment is invisible from the other side of cgo and JSON. **And a data value must not be able to end the process**: an mtime is a number a *filesystem* chose, so the render path guards the range and prints `mtime out of range (n)` rather than throwing — the unit bug was the cause, the missing guard is why it was fatal instead of ugly. | D23, D10, D19, D24 |

| AP62 | `entitysdk/app.go`'s subscription wiring, from the day it was written until 2026-09-02 — found while scoping M2, not by any suite | **Nothing in this repo called `subscription.Engine.Load`, so every subscription a peer made was in its tree and dead after a restart.** The engine's `pathIndex` is a derived runtime cache over `system/subscription/{id}` entities. `Load()` rebuilds it; its own doc comment says it "must be called after SetLocationIndex and before StartDelivery" and gives the reason ("subscriptions are classified as PERSISTENT extension state"); `entity-core-go`'s `cmd/entity-peer` calls it. `assembleAppPeer` called `SetLocationIndex`, then set `Deliver`, then `StartDelivery` — the two calls on either side of the gap, and not the one in it. **This is AP39's shape one extension over and worse in kind**: a volatile *read* index answers wrongly, which is bad; a volatile *subscription* index means the write causes nothing at all, silently. Every mount here is driven by a subscription, so the shipped symptom was a restarted peer whose watcher resumed, whose `mounts` listed it healthy, and which never produced another document — **the exact end state `workbench/mount_binding.go` had just been written to fix, reached by a second route that fix could not close.** Two things worth carrying beyond the fix. **(1) The mount-binding work was in this code and missed it**, because it was hunting a fact held in one process's memory, and this is a fact held in the tree that nothing reads back — a different failure wearing the same symptom, and finding one is not evidence about the other. **(2) The measurement had to cross a process boundary AND assert on the derived structure.** The first draft of the gate asserted the subscription entity was in the reopened tree; it was, always, in both builds. Only `SubscriberCountForPrefix` on the reopened engine separates them — and the test states its own premise in pass 1 (a non-zero count immediately after subscribing) so a spelling error in the pattern reports as a broken test rather than as a broken engine, which is what it did on the first run. | D26, D20, D10, D19 |

| AP63 | the whole cross-peer surface, from the first Stage-3 test until 2026-09-02 — every sync this repo has ever run ran under a wildcard | **Twenty-four cross-peer tests establish that the transport works and none of them tested permission, because all twenty-four run under `peer.OpenAccessGrants()`.** A wildcard authorizes everything, so a green cross-peer suite says the bytes move and says nothing about the stage an operator actually performs. The kernel's per-peer mechanism — the V7 v7.62 §8 handshake policy table at `system/capability/policy/{peer}`, unioned into the grant set by `AssembleInboundGrants` — had **zero uses in this repo**; what we had instead was `shellboot.Config.OpenAccess`, whose own doc says development-only. Turning the wildcard off surfaced four facts in one afternoon, none of them guessable and each one a wasted day if met on real hardware. **(1) A sync is MUTUAL authorization.** The receiver dispatches into the publisher to subscribe and fetch; the publisher's subscription engine dispatches the notification back into the receiver's `blob-resolve`. Grant one direction and the subscription is ACCEPTED and no file ever arrives — indistinguishable from a working share until someone opens the folder. Every prior test hid this because the receiver was always wildcard, *including the one written specifically to close the capability-delegation gap*, which scopes the sender and leaves the receiver open on purpose. **(2) The grant is assembled at HANDSHAKE**, so a policy written on a live connection is inert until the connection is re-established. **(3) The peer that DISPATCHES is the peer that must reconnect** — a reconnect by the grantER refreshes nothing the grantEE dispatches over, because the grantee uses its own pooled outbound connection. **(4) Over a dial-by-address, authorization is ONE-DIRECTIONAL by design**: `Connection.sendReciprocalGrant` is gated on `EstablishedViaRendezvousKey()`, and the kernel says why — *"a dial-by-address is asymmetric — one party requested service"*. So a working two-way sync needs BOTH peers to dial, each after the other's policy exists, and the final dial is a step neither verb can perform for the other. The generalisation: **a permissive test fixture does not weaken a test, it deletes a stage of the product from the suite** — and the deleted stage is invisible, because everything downstream of it passes. When a fixture disables a mechanism wholesale (a wildcard grant, a disabled verifier, a bypassed check), that mechanism has no coverage at all, and the count of tests over it is zero however many tests run through it. | D26, D10, D19, D23 |

| AP64 | `avalonia/frontend/Panels/*` — every panel but one, from the multi-panel stack landing until 2026-09-02 | **An opt-in sizing contract that only one implementer opted into, so the layout was correct and the app was unusable.** `PanelStack` sizes its Grid to `max(viewport, sum-of-slot-minimums)` and a slot's minimum is whatever its panel declares through `IPanelPreferredHeight`. The interface's own doc said *"implement it only when the default slot height genuinely does not work — most panels are text or lists, they reflow"*, which is false of every panel in this app: the cheapest one has ~320px of fixed chrome and `PeerConnectionsPanel` has ~540px. `ProgramPanel` was the sole implementer, so three ordinary panels summed to 608px against a ~900px viewport, the Grid was pinned to the viewport, each row got ~297px, and content below the fold was **clipped with nothing to scroll** — while the stack's scrollbar rendered permanently (`Visible` + `AllowAutoHide=false`) and inert. The operator's report was *"the GUI doesn't scroll, so I have to close every panel and have only one"*, which is the exact and only workaround. Three things to carry. **A default that is wrong for every caller is not a default, it is a bug with a docstring** — and prose telling implementers to skip a contract is how it stays unimplemented. **A test that pins a proxy for an invariant fails when the invariant is fixed**: `Slot_Rows_Have_MinHeight_And_MaxHeight_Pinned` asserted `MinHeight == SlotMinHeight` to protect a zero-collapse SIGSEGV mitigation whose real requirement is `0 < MinHeight <= SlotMaxHeight`, so the two tests guarding the crash class went red on the fix and read momentarily like a regression. **And nothing in the suite could see any of this**, because every layout test mounted one panel or asserted on row definitions rather than on whether a scroll viewer's extent exceeded its viewport — the one measurement that distinguishes a scrollbar from a picture of a scrollbar. | D23, D20 |

| AP65 | `shellcmd/sync_op.go`, from M2 landing until 2026-09-02 — reported by the operator, not by any suite | **A subscription is a FUTURE TENSE, so a folder share transferred every file except the ones that were in the folder.** `Sync` subscribed with `Events{"created","updated"}` and nothing else. Files already present when the sync was established never changed again, so they were never delivered — and the gesture the product is named after (pick a directory, share it with a peer) produced an empty folder, no error on either side, and a `syncs` row reporting the relationship as healthy. **The reason it survived is that it was documented.** `USAGE-SHARE-A-FOLDER.md` listed "history replay" under what-this-does-not-cover, the `sync` verb printed the same sentence to the operator, and `sync_e2e_test.go` writes its file *after* the sync with a comment explaining that the subscription does not replay history — so the suite encoded the defect as a premise and could never fail on it. Every artifact was accurate about the implementation and every one described a product that does not do the thing it is named after. Two things to carry. **A known-limitations entry is not a substitute for a feature**, and it converts a defect into a decision in the reader's mind. **And when a relationship is established over a change feed, ask what happens to the state that already exists** — the answer is nothing, always, and the surface will report success. The fix must reuse the live path rather than parallel it: synthesize the notification the engine would have sent and dispatch it at the same handler (`Executor.ExecuteWithIncluded` presents the entity exactly as a delivery does), so catch-up and steady state cannot drift. Subscribe BEFORE backfilling, so a write during the catch-up is carried by the subscription; the overlap is harmless if the handler is idempotent on content hash. | D23, D19, D10 |
| AP66 | `avalonia/frontend/CrashDiagnostics.cs`, predicted in its own header 2026-09-01, crashed 2026-09-02 | **A per-thread mitigation installed on one thread, described accurately as insufficient, and left that way — the crash then landed on exactly the uncovered thread.** `sigaltstack` is per-thread; `Install()` runs on the UI thread; the render thread kept the PAL's stock 16 KB, a size already measured insufficient for this process's handler chain (6/8 seeds crashed at 16 KB, 0/8 at 1 MB). The header said so and concluded *"Nothing in this file fixes that"*. On 2026-09-02 a SIGSEGV on the render thread overflowed that stack and the process died with no minidump, no crash log, and a truncated breadcrumb trail. **The kernel had already named it** — `signal: entity-avalonia[3746566] overflowed sigaltstack`, one `journalctl` line — which also retired, as a measurement, the hypothesis §0J had recorded as untested ("createdump produces nothing for this fault class because there is no stack left to run it on"). Three things. **A property that is per-thread must be enumerated per thread**; "we install it at startup" is a statement about one thread. **When no tidy hook exists, take the untidy one that provably runs in the right place** — Avalonia 11.2 exposes no public render-thread callback (`IRenderTimer.Tick` is internal, `Compositor` callbacks run on the UI thread, `AvaloniaLocator.Current` is gone), but an `ICustomDrawOperation` is executed by the compositor during the render pass, i.e. in the same call stack the crash was taken in. **And read the system journal before theorising about a signal**: it is free, it is already written, and it answers questions no in-process instrument can. | D25, D19, D10 |

| AP67 | `shell/app.go` + `shellboot/peer_manager.go`, found 2026-09-03 while pricing the share redesign | **A configuration field that nothing reads is a feature that does not exist, and a help string is not an implementation.** `entity-shell -listen ADDR` was documented as *"TCP listener for inbound peer connections"*, is step 1 of `USAGE-SHARE-A-FOLDER.md`, was plumbed through `shell.Config` → `shellboot.Config` → `entitysdk.PeerConfig` → `peer.WithListenAddr` — and **bound no socket at all**, because core-go reads `listenAddr` in exactly one place (`Peer.Listen`) and nothing on the shell's startup path called it. Only `PeerManager.Create` did, and `entity-shell` does not use the manager. So half of every two-machine flow was impossible from the CLI, for months, while **every e2e suite passed** — each one stands its own listener up with a local helper (`bringUpListener`) instead of going through the frontend's own startup. Two rules. **When you add a config field, grep the dependency for what READS it and name the call site in the doc comment**; a field that is only ever written is indistinguishable from one that works. **And a fixture that reimplements a step of the product's startup deletes that step from the suite** — the same shape as AP63's wildcard and AP58's un-namespaced store: the test constructs the world differently from the way the product does, so it cannot fail on the difference. | D23, D19, D26 |
| AP68 | `shellcmd/share_op.go`, found 2026-09-03 by writing the reconciler | **One record, two writers, different intents — so the second silently revokes the first.** `system/capability/policy/{peer}` is ONE row per peer. `Share` writes `SyncSenderGrants` to it; `Accept` writes `SyncReceiverGrants` to the same path; `SaveAccessPolicy` replaces rather than merges — **correctly, by its own documented contract**, which reasons explicitly from "one caller, one statement of intent". With two callers that reasoning is false, and a peer you both share a folder TO and accept one FROM ends up authorized in one direction only: two-way sharing between one pair of machines, which is the first thing anyone with a laptop and a desktop asks for. Invisible because `shellboot/sync_twoway_e2e_test.go` — written specifically for two-way — bootstraps with `OpenAccess: true` and says so in its own header, and under a wildcard the policy row is never consulted (**AP63 one instance on from the one that named AP63**). The fix is not a merge; it is that **a shared row must have exactly one writer, which computes it as a function of all the declarations that contribute to it** — `shellcmd/reconcile.go`'s `desiredGrantsByPeer`. When you find a record written from two places, the question is not "how do we combine these writes" but "what is the single thing this row is derived from". | D26, D19 |

| AP69 | the whole declared-state layer (`workbench/desired_state.go` + `shellcmd/reconcile.go`), from S2 landing 2026-09-03 until S4 the same day — `make reachability` green throughout | **The D23 sweep only asks about `workbench/*_model.go`, so a layer that lives anywhere else can be complete, correct and unreachable from every frontend while the sweep says everything has a surface.** S2 landed two declared records and an idempotent control loop; `grep '^//export ' avalonia/bridge/*.go` for devices, folders, declarations or the reconciler returned **nothing**. The sweep passed and was right to: the reconciler is `shellcmd`'s and it has a verb (`status`), so the question of whether the *GUI* could reach it was never put. Worse than merely absent — the GUI **runs** a reconcile pass at every startup (`shellboot.reconcileAtStartup`) and reports its Actions and Problems to **stderr**, which for a desktop app is a file under `avalonia/run-logs/` that nobody has a reason to open. So an operator whose accepted folder had lost its mount was told so, correctly and in detail, somewhere they would never look, while every panel on screen looked fine. **This is the second instance in a different shape**: the first was `BlobResolveHandler`, built and tested with twelve test files and no registration outside them, i.e. D23 at the HANDLER layer. Same blind spot, one layer over. The question the sweep will not ask for you, and which belongs in the scoping of any non-model layer: **which shipped binary reaches this, and by pressing what.** Two corollaries earned building the answer. **A read and a pass are different operations and the reading must say which one made it** — `Reconcile` dials, `StatusSnapshot` does not, and `Reconciled` is carried in the outcome rather than remembered by the caller, because a surface that recalls which function it called in order to caption its table will eventually caption it wrong in the confident direction. And **outbound authority is exactly knowable while inbound is not**: our policy row is ours, their capability table is unreadable from here, so inbound renders as an observation of what has actually arrived and never as a health dot — which would be wrong in exactly the case that matters, they revoked us and we have not tried since. | D23, D19, D24 |

| AP70 | `avalonia/tests/.../SharingStatusPanelTests.cs`, written and caught 2026-09-03 in the same session — by the suite, on the first run | **A shared test fixture accumulates other tests' REAL state, so an assertion over a whole surface can be satisfied by a row this test did not create.** Every panel test in this assembly runs against `BridgeFixture.DefaultPeer`, one peer for the whole run — and `SharePanelAcceptDirectoryTests` *accepts a folder into a temp directory* on it. So `SharingStatusPanel`, which reads the declarations on construction, legitimately renders a real received folder beside whatever a test seeded. Both directions of that bit at once. The **negative** assertion (*"a folder with no mount must not print a confident 0"*) failed on the real row, which looked like a defect in the panel and was not. The **positive** one was worse and silent: `A_Received_Folder_Names_Both_Roots_When_They_Differ` seeded both roots blank — the seed helper did not take them — so it could not exercise the clause it is named after, while the string it *did* assert on (`"received from"`) was being produced by the contaminating row anyway. **It would have passed with the feature deleted.** Two rules. **Scope a seeded assertion to the seeded row**, not to the panel: find the row, assert inside it. And **when a seed helper cannot express the distinction the test is named after, that is the defect** — the helper takes the parameters, or the test is decoration. Note what did the catching: the negative assertion. A suite of positive assertions over a shared surface has no way to notice any of this, because contamination only ever *adds* matching rows. | D24, D19 |

| AP71 | `shellcmd/cmd_share.go`'s post-share instructions, from S3 landing 2026-09-03 until the same day — found by RUNNING the flow, not by reading it | **A verb's printed guidance is a surface, it goes stale exactly like a doc, and no test reads it.** S3 taught `accept` to take a directory and create the mount itself, deleting the receiver's separate `mount` step and the unwritten rule that the receiving directory had to be named after the sender's folder. The `share` verb went on printing the pre-S3 instructions — *"they now run: `mount <a-local-dir> archives/{root}/` / `accept {peer} {root}`"* — to the operator on the machine that had to act on them. So the shipped binary was **instructing an operator to reintroduce the coupling the release had just removed**, and an `accept` with no directory silently falls back to a mount named after the sender's folder, which is precisely the defect. Everything was green: the panel gates, the e2e tests, the operator doc (which was corrected in the same session the program was not). Two rules. **When you delete a step, grep the PROGRAM's output for it**, not only `docs/` — printed guidance is what operators actually follow, and it is the one surface with no reader in the test suite. And **the way to find this class is to run the flow end to end and read what it says**, which is what an operator does and what no assertion does; this was found in the first thirty seconds of doing that, having survived a full green sweep. | D23, D19, D24 |

| AP72 | `workbench/desired_state.go` + `shellcmd/declare.go`, shipped from S2 (2026-09-03) until S6 (2026-09-04) — found by an operator using it, not by any test | **Two peers each held a correct record about the same shared thing, and the records had no field in common.** `share` wrote `app/workbench/folders/{root}`; `accept` wrote `app/workbench/folders/{owner}.{their-root}`. Different ids, different roots, different paths, no shared name, **nothing joining them** — so "this folder" was not an object either side could name, and every downstream surface had to re-infer the relationship by guessing. The operator's words were *"bilateral transfer to different locations, but they don't have the same understanding"*, which is an exact description of the records rather than the UI complaint it sounds like. It presented as five separate confusions (sources and destinations not lining up, bidirectional not working, two rows for one folder) that were one defect. **Nothing could catch it**: both records were written correctly, both round-tripped, both rendered, and every test asserted within ONE peer's tree — a cross-peer identity claim is not expressible in a single-peer assertion, so the entire class was invisible however many tests ran. The fix is that the id is DERIVED from facts both sides already hold (`FolderID(owner, root)`), so it cannot be typed twice and cannot drift; minting one and copying it over the wire would have been a cross-impl coordination for no benefit. Two rules. **When a record describes a relationship, ask what string BOTH parties hold** — if the answer is none, there is no shared object, only two private opinions. And **gate it with a two-peer test that asserts the id is shared AND that the old form is gone**, because the positive assertion alone is satisfied by a build that writes both. | D19, D24, D26 |
| AP73 | `avalonia/bridge/share.go` + `status.go` + three panels, from the sharing feature's first commit until 2026-09-04 — reported by an operator as *"why am I the one clicking refresh"* | **A feature that never adopted the platform's reactive mechanism grows manual controls instead, and the manual control then reads as a design choice rather than as the missing subscription it is.** Measured: **12 of 15 panels held a tree subscription; the 3 that did not were the 3 sharing panels**, and they were the only ones with Refresh buttons. `share.go` had nine exports and no `RegisterWake`; `status.go` had four and none. `SharePanel`'s only wake was one it *borrowed from the peer-connections model* for its discovery list — so the single thing that updated itself on that panel was the one thing not about sharing. **We did not lack the mechanism**: seven models in `workbench/` already used `OnPrefixChange`, and everything behind these panels is ordinary watchable tree state. Each button was locally reasonable at the moment it was added; the sum was a feature the operator had to hand-crank while the rest of the app was live. Two rules. **A Refresh button on data that lives in the tree is a bug report about a missing subscription** — before adding one, name the prefix and say why it cannot be watched. And **when a capability is near-universal in a codebase, measure the exceptions as a set rather than per-site**: three panels each missing a subscription looks like three small omissions, and the count is what shows it is one feature that never adopted it. | D19, D24 |

| AP74 | `avalonia/frontend/CrashDiagnostics.cs` + `AltStackProbe.cs`, from the 2026-08-21 mitigation until 2026-09-06 — found by reading two coredumps the previous session had already read and classified as "not a stack overflow" | **A mitigation installed PER-THREAD covers exactly the threads somebody enumerated, and the uncovered ones are invisible in every green run.** The alt-stack fix landed on 2026-08-21 for the UI thread, was extended to the render thread on 2026-09-02 when the render thread crashed, and on 2026-09-06 the process died twice on a *third* thread — one that is neither, and that no managed hook can reach, because `sigaltstack` must be called ON the thread it covers. Measured in each core: **16 threads still on the PAL's stock 16 KiB**, 3 of them having already taken a signal. Every gate was green and two of them (`run-xvfb-smoke.sh`'s exit-3, the startup `altstack:` lines) asserted *truthfully* that the two enumerated threads were covered — which is the trap: **the check's subject was the mitigation, not the process.** The file's own header had even written the gap down (*"Other managed threads are still uncovered"*) and left it as prose, which is D27's shape exactly. Two rules. **When a fix is per-instance, the gate must measure the POPULATION, not the instances you fixed** — here that is one probe thread asking the kernel what it actually got, which is why `ProbeAltStackCoverage` starts a thread rather than counting installs. And **when you cannot enumerate the population, stop enumerating**: interposing `sigaltstack(2)` itself (`altstack-preload.c`, LD_PRELOAD) covers every thread at the moment the runtime creates it, with no list to keep current. | D24, D25, D27 |
| AP75 | this session's own forensics, 2026-09-06 — caught before it became a finding, but only just | **`info proc mappings` on a coredump reads the `NT_FILE` note, which by construction lists only FILE-BACKED mappings — so every stack, heap and guard page in the process is absent from it, and the tool reports them as "not present in core".** Asked which mapping the faulting `rsp` was in, gdb answered with a confident *nearest below / nearest above* pair of DLL mappings, which reads exactly like "this address was never mapped" — a wild pointer. It was nothing of the kind: the address was in a 4 KiB `PROT_NONE` guard page that the core records perfectly well, in its `PT_LOAD` program headers. **The authoritative record of what memory a core contains is its PT_LOAD table** (`p_vaddr`/`p_memsz` for what was mapped, `p_filesz` for what was dumped), and reading it turned "rsp points at nothing" into "rsp is 800 bytes into the guard page below a 12 KiB alt stack" — the whole diagnosis, from the same file, in one query. This is **AP55/D25 in the forensic layer**: a field that prints is not a field that answers, and the previous session's *"not a stack overflow"* was taken with an instrument that could not see a stack. Note also `p_filesz == 0` means "mapped, contents not dumped" and not "absent" — executable file-backed pages are always 0 there, which is normal and says nothing. | D25, D24 |
| AP76 | the 2026-09-06 M2b "blocker" — *"the receiving peer binds no file entity"* — reported as the thing standing between us and M3, and refuted the next morning | **A copy of a live SQLite store is not the store, and the writes it is missing are reported as ZERO ROWS rather than as an error.** File-backed `SqliteStore` opens **WAL** (`core/store/sqlite.go`, `buildSqliteDSN` defaults `JournalMode` to `"WAL"`), so every write since the last checkpoint lives in the `-wal` sidecar. The measurement was `podman cp /data/store.db` followed by `sqlite3` on the copy; the sidecar did not come along. Measured on the same store at the same instant: **0 rows naming the file against the copied main file, 2 against main+WAL.** The asymmetry that made it convincing is exactly what WAL predicts — the *publisher's* binding was older and checkpointed, the *receiver's* was seconds old and still in the log — so the artifact presented as a clean structural finding about one side of the pipeline. Four downstream conclusions were built on it in one session (F9 is dead code; `resync`'s already-current never fires; `Mode: both` and first-change-after-restart both explained by it), and a milestone was inserted ahead of the one that mattered. **The instrument was adopted *because* the surfaces had been lying** — the session had correctly established that `info`, `mounts`, `subscription ls` and `inspect errors` each gave a wrong answer that day, and reached for "read the store directly" as the trustworthy floor. It was the right instinct and the wrong floor. Three rules. **A store read out from under a running process needs the sidecars or a checkpoint** — copy `-wal` and `-shm`, or read the file in place, or ask the process. **Silence from a new instrument is a claim about the instrument first**: an empty result and a broken reader are the same bytes, so before an absence becomes a finding, run the instrument against a case you KNOW is populated — the publisher's own binding was right there and would have failed the same way. And **when you distrust every surface, the replacement needs its own control arm**, because the reasoning that retires the surfaces is exactly the reasoning that makes the replacement feel unimpeachable. | D19, D25, D24 |
| AP77 | the 2026-09-07 load characterisation — the first time anything in this repo moved more than ten files through a share | **Every cross-peer test in this tree moved between 1 and 10 files, so the entire burst regime was not under-tested, it was UNREACHABLE from the suite** — no fixture was within two orders of magnitude of the bound. At 2000 files the shipped product delivers **676 and stops forever**: the sending peer's subscription delivery shards saturate and drop (`ext/subscription/engine.go`, `OnTreeChange` — a deliberate, counted, deadlock-avoiding `default:` branch), and because the drop happens BEFORE the wire there is no failed delivery to retry, no chain error, and no counter on the receiving side that moves. Both peers report healthy; `syncs` lists the relationship as live; the operator's folder is two thirds full and stays that way. Measured: `sender dropped=2327, receiver dropped=0`. Two compounding halves. **The suite could not see it** — a scale-invariant fixture set cannot fail on a bound, and every one of the twenty-odd sync tests was scale-invariant in the same direction. **And the diagnosis was pre-paid and unclaimed**: the kernel maintains `DroppedDeliveries()` and `DeliveryQueueDepth()` *precisely* so an operator can see saturation, and both had **zero readers in this repo** — not in shipped code, not in a test — so even a hand investigation would have started blind. That is D20 aimed at the kernel for the fourth time (`tree.CollectNodeClosure`, `maintain-peer`, `subscription.Engine.Load`, now this). Three rules. **When a feature has a RATE or VOLUME dimension, one fixture at the comfortable order of magnitude is not coverage — pick a size that crosses the mechanism's bound, and if you do not know the bound, that is the measurement to run first.** **Before building a diagnosis, grep the dependency for the counter it already keeps for you.** And **a load test's positive arm is worthless without evidence the load actually stressed anything** — `TestCatchUp_HealsASilentlyStalledShare` runs its control arm FIRST and *skips* rather than passing when the burst failed to saturate on that machine, because "1500 of 1500 arrived" is equally true of a working supervisor and a burst that never needed one. | D19, D20, D24 |

| AP78 | `entitysdk/config.go`'s `DefaultDeliveryQueueSize = 4096` and `docs/.../SYNC-LIMITS`'s *"~90 files/s"*, both landed 2026-08-20 / 2026-09-07 and both refuted 2026-09-07 by sweeping the axis instead of reasoning about it | **A capacity sized in the wrong UNIT, and a rate that was a fixed cost divided by a count — two numbers that survived review because each carried its own plausible derivation.** (1) The delivery ring was set to 4096 slots against a written rationale: core-go's own *"sized for 1000+-file mount bursts"* plus 4× margin. **That counted FILES; the queue counts NOTIFICATIONS**, and one mounted file emits the watcher's file entity, the ingest chain's document and the blob bindings. Measured by bracketing a two-axis sweep (`TestLoad_QueueDepthSweep`): real demand is **6.5–8.2 slots per file**, so a documented four-fold margin was short by most of an order of magnitude, and the failure mode is silent data loss. (2) *"Live delivery runs ~90 files/s"* came from a 200-file run; 2000 files take 3.0 s and 10,000 take 5.9 s, whose two-point fit is **2.3 s fixed + 0.36 ms/file** — and 2.3 s is essentially the whole 200-file run. The published rate was an operation's setup cost divided by its file count, and it was **7× pessimistic in the direction that flattered a design decision we had already made**, becoming the stated reason (*"catch-up is 20× faster"*) for a choice whose real justification is that §5.5 delivery is best-effort. Three rules. **Name the unit of a capacity in the same breath as the number** — "4096 slots" and "1000 files" are not comparable and nothing in the type system says so. **A single-point rate measurement cannot separate fixed cost from marginal cost**: take two sizes an order of magnitude apart and fit, or report a wall time for an operation and do not call it a rate. And **a derivation is not evidence** — both numbers had a paragraph of reasoning attached, which is exactly what stopped anyone re-measuring them; when a number decides a design, sweep the axis. | D19, D24, D25 |
| AP79 | `shellboot/frontend_catchup_test.go`, written and caught in the same session, 2026-09-07 — after 2 of 3 full-suite runs failed and 3 of 3 isolated runs passed | **An assertion on the STARTING value of something designed to change is a race dressed as a configuration check, and it fails under load in the shape of a memory regression.** The new test asserted `CatchUpInterval() == DefaultCatchUpInterval` immediately after `PeerManager.Create`. But the supervisor's first pass runs **immediately** and a completed pass re-derives the interval — so the assertion was really *"has this goroutine been scheduled yet"*, which under full-suite load it usually has. It surfaced in the same runs as an unrelated change that raised per-peer memory 2.4×, and reads exactly like that change causing flakiness: pass in isolation, fail under load, two different tests failing on different runs. **It was nearly attributed to the memory change on that pattern alone**, which would have retired a correct fix on a false measurement. Two rules. **Before asserting on a value, ask what else writes it and when** — an adaptive quantity has no stable initial value observable from outside, and the ramp's start is gated where it lives, as a pure function, without a clock. And **a new test failing beside a new change is not evidence the change caused it**: run the control arm (this one was 3 clean baseline runs and 3 raised runs, which located the fault in the test rather than the change) before believing the correlation, because "my change broke the suite" is the conclusion that arrives first and the one nobody argues with. | D19, D24 |
| AP80 | six published claims found false across four declared documents in one audit, 2026-09-08 — `USAGE-SHARE-A-FOLDER.md`'s *"concurrent edits: not handled, that is milestone M3"* and *"a GUI surface: these are shell verbs"*, and `FILE-REPLICATION-LANDSCAPE.md`'s refuted provenance claim plus its M3 plan still reading as the shipped design | **A feature ships in code, in the one guide the shipping session had open, and in a PLAN that now describes the past — and the plan is what a stranger reads to find out what the product does.** Each was written by a session that shipped the thing correctly, and `avalonia/README-SHARING.md` and `SHARING-DIRECTION.md` were still telling a reader *"a concurrent edit still loses a write silently"* the day after the feature that stopped it — those last two were found only by running the rule this row states, which is the closest thing to evidence a fresh anti-pattern gets. The conflict feature landed 2026-09-07 with `SYNC-LIMITS` §5 rewritten in full, while the operator guide one directory away still said the case was unhandled and named no verb for it; the *"provenance discriminator exists on every transition at zero cost"* claim was retracted the same day in the rolling log, in `AGENTS.md` and in the test that measured it, and left standing in the landscape doc's own M3 section — the section a reader opens to find out what M3 **is**. **Nothing in the tree can fail on this**: `make textual` reads bytes, the pin checker reads citations, and no gate has ever read a sentence. It is AP71 (*a verb's printed guidance is a surface with no reader in the suite*) one layer out, and worse, because for a public reader a stale document is the only artifact there is. Two rules. **When a feature ships, grep the PUBLISHED set for the sentence that used to be true** — search the claim, not the filename, and start from the declared list in `CANONICAL-DOCS.toml` rather than from the files you happened to edit. And **a supersession recorded only in the status log has not been recorded**, because nobody arrives at a topic through the status log: the withdrawn 2026-09-06 conflict-semantics finding was correctly retired in `STATUS.md` on the day and still led its own review packet, unbannered, until this audit. | D19, D24, D27 |
| AP81 | *"the first change after a restart is lost… not a delay, the change is gone, and only `resync` recovers it"* — written 2026-09-03, quoted forward into six documents including two published ones and a packet to another team, refuted 2026-09-08 by waiting longer | **A TEST WINDOW SHORTER THAN THE RECOVERY MECHANISM'S PERIOD TURNS A LATENCY INTO A LOSS — and every document downstream is then confidently about the wrong defect, at the wrong severity, routed to the wrong people.** Every harness in this tree waits **90 seconds** for a file and then declares it absent. The catch-up supervisor takes a pass immediately at startup and **doubles** its interval after each pass that recovers nothing (`nextCatchUpInterval`), so from a restart its passes fall at roughly t=0, t≈120 s, t≈360 s: the 90-second window expires between the first two **by construction**, and no run could ever have seen the recovery. Measured by simply continuing to wait (`twopeer-gui` PHASE 13): the file lands at **~107 s, with no `resync` and no operator action.** Three compounding parts. **The characterisation predated its own refutation's mechanism** — it was written four days before the supervisor existed and nothing re-measured it, so a true-at-the-time claim became a false one with no diff to notice; cf. AP80. **The window was never derived from anything** — 90 s was a plausible-feeling constant, and a constant chosen against no mechanism is wrong for whichever mechanism it later has to see (cf. AP79's "derive a threshold from the value it is a fraction of"). **And the error direction flattered the report**: "your sync tool silently loses data" reads as rigorous and gets escalated, while "your sync tool takes two minutes" invites a shrug — so nobody re-ran it. Two rules. **Before concluding a thing never arrives, name the slowest mechanism that could deliver it and wait longer than its period** — if you cannot name one, that absence is the finding. And **measure a recovery latency with `note`, never `ok`**: nothing promises a bound here, and a measurement dressed as a check turns an undesigned behaviour into a passing requirement. | D19, D24, D25 |
| AP82 | `CandidateData.PeerID` read by three consumers in `shellcmd`, none of which could ever match, found 2026-09-09 by asking why discovery had not corrected a stale address | **A JOIN ON A FIELD THAT IS NEVER POPULATED DOES NOTHING, FOREVER, AND LOOKS LIKE A STRICTER CHECK.** Per EXTENSION-DISCOVERY §2.1 an mDNS candidate's `peer_id` is null until IDENTIFY; core-go's `candidateFromServiceEntry` never sets it, and the only writer of the populated form — `discovery.Handler.PromoteSuccessor` — has **zero callers in either tree**. The claimed peer-id lives in the `peer_id_hint` TXT key alone. So `if cand.PeerID != peerID { continue }` was not a guard, it was `continue`: the reconciler's address refresh, `dialableAddressFor` and the `peers` verb were all inert for every peer on every pass since they were written, and **the `peers` verb had never listed a single discovered peer under a heading promising discovery.** It survived because a FOURTH consumer — the Nearby panel — read the TXT hint and worked, so discovery looked healthy from the only surface anyone checked, and because an existing SDK test says the right thing about the field in a comment while no consumer obeyed it. The operator-visible cost was 45 minutes of `connection refused` at a port the peer had moved off, while that peer announced its real address on the LAN throughout. **Three rules.** *When two pieces of code read the same announcement, check they read the same KEY* — a populated channel beside an empty one is invisible from either side alone. *A join that yields nothing must be distinguishable from a join that matched nothing*, which is why the fix is one named function (`entitysdk.CandidatePeerID`) rather than three corrected comparisons. And *a fixture that populates a field production never populates cannot fail on this* — AP58's shape at the level of a value, so the gate seeds the substrate's own shape and carries an anti-vacuity arm asserting the field is still empty. | D19, D20, D23 |
| AP83 | `entitysdk/site.go`'s header claim *"we hold to byte-equivalence with [entity-browser-rust's] `to_entity` output"* — written when the types landed, never run, found 2026-09-09 while scoping the `APP-CONVENTION-SEMANTIC-CONTENT-SITE` §9 joint gate | **A CROSS-IMPL CLAIM RECORDED IN A DOC COMMENT IS INVISIBLE TO REVIEW FOREVER, AND A DETERMINISM TEST IS NOT THE GATE FOR IT.** The nearest test to the claim, `TestSiteManifest_DeterministicEncoding`, encodes the same value **twice and compares** — self-consistency, which is green for any encoder that is merely stable and stays green with the other implementation deleted from the universe. The two files that *do* carry their vectors verbatim cover link classification and asset refs, so the one shape §9 turns into a **ratification gate** was the one shape nothing measured, while a header sentence made it read as settled. This is AP45's *"a dismissal recorded as a doc comment is invisible to review forever"* with the sign flipped: a **confident** comment closes the question just as permanently as a resigned one. **The tell is a test whose NAME states a cross-impl property and whose BODY names only our own types.** Two rules beyond the fix. *A decode-and-re-encode round trip against the counterpart's real bytes is its own anti-vacuity arm* — `ecf.Decode` into a Go struct silently drops undeclared fields (AP49's shape), so a dropped field cannot survive the re-encode and returns as a byte difference, loudly. And *before designing a joint rig with another seat, ask what the frozen fixture you already hold answers alone*: the question the counterpart had scoped as needing a live two-peer run — *"can two independent publishers produce a byte-identical root at all?"* — was answerable offline from bytes both seats had held since August, and two of its three links came back green in an afternoon. That is **D20 pointed sideways**, at a counterpart's artifacts rather than down at the kernel. | D19, D20, D24 |
| AP84 | an operator's real two-machine session, 2026-09-10: the peer had been refusing connections all morning, the reconciler said so correctly at startup, and the operator concluded the app was silently eating their files | **A DIAGNOSIS WHOSE VISIBILITY DEPENDS ON WHICH PANELS THE OPERATOR HAPPENS TO HAVE OPEN IS NOT A SURFACE.** The reconciler's sentence — *"could not open our own connection to this peer — nothing we write to a shared folder will reach them"* — went to **stderr**, i.e. to `avalonia/run-logs/` — where it sat, intact and unread, for the whole session. (This row first claimed that directory is deleted by `extract`; it is **not**, and AP54 is the entry that moved logs there *so they would survive*. The embellishment was invented, it made the finding sound worse, and it was wrong — the log's survival is what makes "nobody looks" the actual finding.) The saved layout held `tree-view` and `peer-connections`; the *Sharing Status* panel, where the previous day's work had put every one of these warnings, was closed. **And three surfaces actively reassured, all reading the same wrong thing**: `Workspace.Conns` is the ADDRESS BOOK, not a connection, and nothing removes an entry when the far peer goes away — so the peer status line read *"1 remote"*, the Nearby row read *"Connected"*, and `PeerSummary.connections` is literally `len(Shell.Conns)-1`. Each was wrong in precisely the case it was being consulted for. This is **D23/AP73 aimed at the APPLICATION rather than at a model**, and `make reachability` is structurally blind to it: it asks whether a model has *a* surface, and the reconciler has both a verb and a panel. Two rules. *When you name a fact the operator must act on, say where it renders with NO panel open.* And *a status field derived from an address book must never be worded as reachability* — the fix renamed all three to "known", because the honest word costs nothing and the flattering one cost a morning. | D19, D23, D25 |

| AP85 | the kernel's E1 outbound-dispatch gate landed 2026-09-10 and every file transfer in the product stopped — `make twopeer-sync` 35 checks / **18 failed**, no byte crossing in either direction, with `OpenAccess: true` as well as without | **AN ABSENT CAPABILITY DIMENSION IS NOT "UNRESTRICTED" — IT IS A DEFAULT, AND THE DEFAULT HERE IS "THIS PEER ONLY".** §5.2 Dimension 4 defaults an absent `peers` scope to `{include:[local_peer_id]}` and **still checks it**, so `blob-resolve`'s manifest — which had never declared one, correctly, because until E1 nothing consulted a handler's internal scope on an outbound dispatch — became a handler that could only fetch from itself. The reasoning that hides this is reading a struct: four fields, three populated, one `nil`, and `nil` reads as *"not narrowed"* when it means *"narrowed to the smallest thing"*. **`peer.OpenAccessGrants()` has the same hole**, which is the part worth carrying: the cohort's development wildcard sets `Handlers`/`Operations`/`Resources` to `*` and leaves `Peers` absent, so a fixture named *open access* silently stopped covering a dimension — AP63's shape (a wildcard fixture deletes a stage of the product from the suite) arriving from the OTHER direction, where the wildcard is not ours and stops being a wildcard underneath us. Two rules. **When a gate is added to a dimension, grep your declared scopes for the field that dimension reads and ask what its ABSENCE now means** — not what it used to mean. And **when a suite goes red all at once with an authorization code, suspect the authority model changed before you suspect your own diff**: the shape of this failure is *everything*, which is exactly the shape that does not look like a code change. | D19, D20, D24 |
| AP86 | the manifest fix above was green across the entire tree and would have reached **no machine an operator runs** | **A HANDLER GRANT IS INSTALL-ONCE, AND EVERY TEST IN THIS REPO RUNS ON A STORE THAT ALWAYS MINTS FRESH.** `createHandlerGrants` skips any pattern already bound — deliberate, correct, Class I, and its own comment says *"a change reaches NEW peers only; re-shaping those is a migration, not a code fix."* What no comment can say is that a memory store has nothing at the grant path, so **every cross-peer test in this tree mints the declared scope at construction and cannot observe the installed one at all.** The gap is not in the code and not in the suite; it is between them and the installed base, and the only instrument that crosses it is a restart on a persistent store. Generalises past capabilities: **any state the kernel writes ONCE at construction is invisible to a suite whose fixtures are all constructed.** The tell is a fix whose gate never opens a store twice. Three rules, all of which the enforcement below runs: gate it **across a process boundary** (AP39's rule, second payout); make the migration **idempotent by CONTENT** rather than by a version marker, because the mint embeds a `CreatedAt` and an unconditional re-mint moves the grant's content hash every launch — a capability whose root moves each start is worse than the bug; and **pair it with a control arm that installs the OLD shape and asserts the failure**, without which the migration test passes against a build where the changed field does nothing, which was the state of the world the day before. | D19, D24, D26 |
| AP87 | after the handler grant was migrated, `resync` materialized the folder and **live delivery still 403'd** — read, at first, as the subscription having been torn down by its earlier refusals | **A BACKFILL AND A DELIVERY RUN THE SAME HANDLER UNDER TWO DIFFERENT AMBIENT GRANTS, SO FIXING ONE LEAVES THE OTHER BROKEN AND THE SYMPTOM NAMES NEITHER.** A catch-up pass originates locally and runs under the peer's own installed handler grant; a subscription delivery runs under the subscription's `dispatch_capability` — the chain cap `Sync` mints — and E1 makes *that* the gate on the delivered execution's outbound fetch. One code path, two authorities, and the presentation is *"pull works, push does not"*, which reads as a transport or subscription fault and sends you to the wrong half of the system. Two rules. **When a handler can be entered from more than one origin, enumerate the origins and name the ambient authority of each** — the count is small and nobody ever writes it down. And **when two paths through the same code disagree, the difference is upstream of the code**: we spent three probes inside the handler (re-subscribe, unsync+re-subscribe, chain-cap widening) before asking what was different about the *caller*, and the discriminating measurement — resync succeeds, live fails, same file, same second — was available from the first run. | D19, D24 |

| AP88 | the delivery-failure banner told an operator **"20 file transfer(s) failed … the content was not there when we asked"** on its first day in front of a human — about 20 markers with no content in them | **A FIXTURE THAT *ADDS* WHAT PRODUCTION LACKS IS AS BLIND AS ONE THAT OMITS WHAT PRODUCTION HAS, AND IT IS HARDER TO SEE BECAUSE THE INVENTED VALUE MAKES THE CODE LOOK MORE CAREFUL.** The noise filter matched `"/system/network"`, leading slash, because the test beside it seeded `entity://{peer}/system/network` and the peer-qualified form was assumed to be the only one. The kernel writes the **bare** handler path — `failed_uri=system/network`, verbatim in the run log, and neither writer (`ext/continuation/advance.go`, `ext/subscription/chain_error_lost.go`) qualifies it. So the filter matched nothing, every reconnect marker was counted as a failed transfer, and a surface built *that same day* to end a morning of being told nothing spent its first day confidently saying something false instead. This is **AP58 inverted**: AP58's fixture omitted the `NamespacedIndex` production always has; this one added qualification production never has. Both make the arithmetic work in the test and nowhere else. Three rules. **When a predicate matches a value another repo writes, the test carries a byte-exact string from a real run, cited to the log line** — not a string of our own construction, however reasonable. **Widening a matcher to fix a miss must not trade a false alarm for a silent one**: the near-miss arm (`system/networking-does-not-exist` must still be counted) is what stops `Contains` being the fix. And **a diagnostic surface's explanatory clause is a claim** — *"the content was not there"* was appended by matching a code, on a marker whose URI said no content was involved; if a sentence explains a cause, something must have established the cause. | D19, D25 |
| AP89 | the operator repeatedly clicked a Nearby row for a peer they could not reach, because it was the control that looked like it should reconnect; it is a label | **A ROW THAT RENDERS STATE AND OFFERS NO VERB IS AP57 AT ROW GRANULARITY, AND IT BITES HARDEST IN THE FAILURE STATE.** A discovered peer already in the address book renders as `known` with no control — correct labelling, hard-won (`known` is an address-book fact; `Connected` would assert reachability nothing checked). But the panel then offers nothing to *do*, and the state in which an operator stares at that row is exactly the one where they want an action: we know this peer and cannot reach them. The action exists in a different panel. **A surface may decline to assert a fact it cannot check; it may not also swallow the verb.** When a row's state is a problem, the row carries the remedy or names where it lives. | D23 |

| AP90 | `workbench.SyncSenderGrants`, from the day per-peer policy replaced the development wildcard (2026-09-02) until 2026-09-10 — found by an operator asking what `system/content:get` could reach | **A GRANT MINIMIZED ALONG ONE AXIS READS AS A MINIMIZED GRANT.** Three of the four entries a sharing peer writes into `system/capability/policy/{peer}` carried `Resources: ["*"]`, so the gesture *"share this folder"* authorized the receiving peer to read **the entire tree and every mounted file on the machine**. Measured (`shellboot/share_scope_probe_test.go`): share one folder, read a file from an unshared one, 126 bytes back **including the `content` hash** — which is exactly what `system/content:get` needs next. Share one folder, enumerate everything, fetch anything. **The doc comment is the whole lesson.** It said the set "is not invented — it is the minimum established by `cmd_stage3_cap_delegation_test.go`", and that is TRUE OF THE HANDLER LIST and false of everything else: that test's negative arm drops `system/content:get` *entirely*. Dropping a whole handler proves the handler is necessary and says nothing about whether its resources are minimal. The sentence was written about the rows and got read as being about the cells — by us, repeatedly, for eight days. **And `APP-CONVENTION-SHARE` §2.2 already ruled it** — *"`target` is what the grant's `resources` scope covers"* — so this was not merely a leak, it was non-conformance with the convention that governs the feature, sitting under a comment claiming measurement. Three rules. **A grant has four dimensions and "minimal" is a claim about all four** — say which ones you measured. **When a capability is narrowed, the probe asserts the NEGATIVE across the wire** (a peer-qualified read dispatches, AP11; reading our own mirror passes whatever the grants say) **with an anti-vacuity arm proving the authorized path still works** — without it the negative passes against a peer that authorized nothing. And **a security boundary that the spec states and nothing enforces will drift**: nothing in any suite compared our share record's `target` against the grant's `resources`, so they disagreed for months at full green. | D19, D24, D10 |

*Enforcement (AP90):* `shellboot/share_scope_probe_test.go` — two folders,
one shared, negative read over the wire, positive arm first. The second arm
RECORDS a known deviation rather than asserting either side of it. **The first
version of this entry claimed `system/content:get` "cannot be scoped in any
implementation" — that was wrong and is corrected here, because a wrong
security claim in a charter is worse than the bug it describes.**
`EXTENSION-CONTENT` §6.4.2 binds each hash into the tree at
`{namespace}/{hex(H)}` and §6.4.1 makes namespace-scoped topology a **MUST for
multi-party deployments**, where get "consults the tree binding and serves only
when the hash is bound under the requested namespace". We run the flat
single-trust-domain mode the same section says MUST NOT be the default and
calls "out-of-spec and security-defective" when multi-party. It is not fixable
here alone: core-go implements the ingest binding and **not** the get consult.
**And for MOUNTED FILE BYTES it is not ours at any layer** — measured
2026-09-10, one operator question later: `ext/localfiles/watcher.go:327-345`
runs FastCDC and `contentStore.Put`s the blob and every chunk **without
dispatching `system/content:ingest`**, so `bindHashTreePresence` is unreachable
for file bytes whatever an application does, and `DOMAIN-LOCAL-FILES` §3.1 pins
that handler's own grant to the bare namespace. The party holding the
path→grant relation is the party doing the chunking, so the namespace is
`local/files`'s to derive from the mount root. Asked as A-20 / kernel row 20.
Until both land the tree grant is the operative boundary — a fact about this
build, not a law of architecture. `workbench.SharedScope`
carries the pair the grant needs — **this peer's `LocalRoot` and the OWNER's
`FolderID`** — because deriving either from the other was the first version
and it named an id nobody holds on any folder received and republished under
`both`. Both reverse-leg tests caught it; a symmetric-names fixture would not
have.

| AP91 | `docs/status/TRACKER-entity-system-architecture.md` row A-15, 2026-09-10 — the retraction of AP90's *"cannot be scoped in any implementation"* reached five documents on the day it was found and missed the sixth by a day | **A RETRACTION THAT MISSES THE TRACKER ROW HAS NOT BEEN MADE, BECAUSE THE TRACKER IS THE COPY A COUNTERPART READS.** The false claim was corrected in the source, the charter, `AGENTS.md`, the design review and the outbound packet — a conscientious sweep — and survived as the **premise of an open ask** pointed at the specification seat, who would have answered a question built on it. This is AP80 (*grep the published docs for the sentence that used to be true*) arriving in the one file whose whole job is to tell another seat what we are waiting on, and it evades AP80's own habit for a structural reason: **a tracker row reads as an index entry rather than as prose making an assertion**, so a sweep of "documents" does not feel like it includes it. The ecosystem convention already says why it matters — *other seats reconcile against the tracker, not against the directory* — which cuts both ways: it is where a missing packet becomes invisible **and** where a withdrawn claim stays alive. **The rule: when you retract a claim, fix the TRACKER ROW FIRST, then the prose.** The row is the shortest, most-read, most-quoted copy, and the one with a reader who will act on it. | D19, D24 |

| AP92 | `workbench.AssetNameFromRef` and `ClassifyTarget` — from the day each was written until 2026-09-11 | **A PREDICATE DOCUMENTED AS A SECURITY GATE HAS A FALSE-NEGATIVE SET NOBODY WILL EVER AUDIT.** `APP-CONVENTION-REFERENCE` §3.4 names four spellings a reference may be written in. Our asset-ref predicate admitted **one** and refused `entity+ref://` (caught by a `://` test), root-absolute-within-the-site (caught by a leading-`/` test) and `site:` (never reached) — three forms the convention says MUST resolve, including the one §3.4 **SHOULDs** for application-generated links. Every refusal was individually defensible and the function's own header called it *"a SECURITY GATE, not a path helper"*, so the question *what legitimate input does this reject* was closed before it was asked. **This is AP44 crossed with AP45 and it is worse than either.** AP44's tell is a refusal whose *message* asserts a fact about the world, which is greppable; AP45's is a dismissal recorded as a doc comment, which is invisible. Here the doc comment does not dismiss a gap — it **grants the function a purpose that makes its over-reach read as thoroughness**, so a reviewer who notices a legitimate string being refused reads it as the gate working. At the **link** position the same gap was not a refusal but a wrong answer: `entity+ref://` matched no arm, fell through to the relative resolver, and came out as the in-site page slug `entity+ref:/PEER/sites/…` — §3.4's own named failure (*"a tolerant re-anchoring scan produces a well-formed wrong location and cannot report that it did"*), reported to the operator as *page missing*, i.e. as the publisher's fault, for a link written in the form the spec **requires** a conformant producer to emit. **So the more conformant the publisher, the more reliably we mis-resolved them.** Three rules. **Split the predicate rather than relaxing it**: one function answers *can this system resolve this*, a second answers *does this leave the system*, and the second is **derived from** the first — two predicates maintained side by side are two chances to disagree about one string, and the disagreement is invisible because each is individually defensible. **The refusals need their own gate, phrased as a negative**, because *"stop refusing three legal forms"* has an implementation that refuses nothing and it passes every other test in the tree. And **when the over-reaching predicate is cross-implementation contract, the fix goes AROUND it, never through it** — widening `AssetNameFromRef` would have converted a fixed bug into a silent divergence in a function whose output selects bytes in a content-addressed tree; a test now asserts it still refuses all three forms on its own, so a future session cannot satisfy the new gate the wrong way. Corollary the repair nearly got wrong: a colon is only a scheme when it precedes any `/` and follows an `ALPHA` start, or a published figure named `a:b.png` stops rendering — **the fix for over-refusal invents its own unless it carries a control arm.** | D10, D12, D19, D23 |
| AP93 | `shellcmd.walkRemoteFiles` — from the day backfill was written until 2026-09-11 | **A BOUND WITH NO MEMORY BOUNDS THE SUBJECT, NOT THE OPERATION — AND IT REPORTS ITSELF HONESTLY WHILE DOING IT.** The backfill walk stopped at 20,000 remote entries, for a real reason (an unbounded walk driven by a remote response is a denial of service with our own CPU) and with honest reporting (`Truncated` is a field, it is rendered, and the summary said so). What nobody asked is what the NEXT pass does. The traversal is deterministic and restarted from the base prefix, so every pass returned the **identical** prefix: measured at 25,000 entities against the cap, **0 new paths on the second pass, 5,000 files unreachable** for as long as they did not change again. Every gate green, the limit disclosed in the UI, and the folder permanently incomplete. **The tell is a cap on a repeated operation with no cursor beside it** — and the giveaway phrasing is a disclosure written in the present tense (*"this is a prefix of the folder"*) where the honest sentence needs a future one (*"the next pass resumes after X"*). Three things the repair earned. **The order the bound is taken in becomes load-bearing the moment a cursor exists**: leaves under a directory `d` all begin with `d + "/"`, so a directory must sort under *that* key and not its bare name, or `a/x.txt` is emitted before `a.txt` while `a.txt < a/x.txt` — one transposed pair is a file the cursor skips forever, and it is invisible in any fixture whose names do not collide at a separator. **A resumed pass must prune by subtree or it is cheap in results and not in round trips**, and an off-by-one in that prune drops a whole subtree while reporting a clean, complete, shorter folder — so the gate asserts the property over EVERY position rather than one case. **And the loop that drives it has to learn the same distinction**: the catch-up supervisor backed off on *"recovered nothing"*, which the first segment of an oversized folder legitimately reports, so without a separate `Incomplete` signal the fix would have delivered progress on every pass and an hour between passes — the defect rebuilt on top of its own repair. | D19, D22, D24 |
| AP94 | `workbench.FolderData.Conflict` — from the day the conflict policy shipped until 2026-09-11 | **A SUBJECT SHARED BETWEEN TWO PARTIES, WITH EACH PARTY READING ITS OWN COPY OF THE RULE THAT GOVERNS IT.** A shared folder is ONE object across two peers (S6) and its reconciliation rule — what happens when their change lands on your edit — was stored per peer, carried by no wire field, and read locally by whichever side the collision happened on. So A could declare `record` while B declared `keep-both`, for one folder, and the two would diverge with **nothing on either machine able to notice**: each side's surfaces are correct about its own declaration, and neither can see the other's. **We found it by arguing for the rule that forbids it** — the ask we routed for a third authority value came back with *a `shared` subject MUST name its reconciliation rule*, and the first thing that `MUST` indicted was us. **The tell is a per-peer field whose EFFECT is joint**: ask whether two peers holding different values would produce an observable disagreement, and if the answer is no, the field is in the wrong place. Three rules from the repair. **The party is derivable or the rule is not obtainable** — `FolderID(owner, root)` already designated an owner on every peer, so nothing had to be invented and no wire change was needed; had it not, this would have been a cross-impl coordination rather than a local fix. **Hearsay gets its own prefix and its own type, never a field on the declaration** — the observation of the owner's rule is kept apart from what this operator declared, because a field merged in means two different things depending on which side of the folder you read it from, which is the confusion that once put another peer's acceptance decision inside our own record. **And a verb that writes a field nothing reads must REFUSE** — the receiving side's policy is no longer consulted, so accepting the write would hand an operator a success line, a caveat describing what will happen, and no behaviour; refusing and naming the machine to run it on is the only honest answer. Corollary on the refusal the ruling requires: *refuse to reconcile rather than guess* is scoped to RESOLVING a collision, not to delivering — a hold that stopped the folder would be a worse failure than the divergence, and the two are indistinguishable to an operator in the moment, so the release is gated as carefully as the hold. **And a SAFETY OUTCOME MUST NOT CONSUME A SAFETY BUDGET** — the first version accounted a held delivery against the conflict-storm burst limiter, reasoning that an unknown rule should not bypass storm accounting; that is backwards, because a hold writes nothing and overwrites nothing and is already the safest branch the function has, so spending budget on it does not make the check stricter, it makes the DIAGNOSIS worse: an unreachable peer fills the window and the operator is told *"conflict storm"*, a fault on their own machine that clears by itself, when the cause is another machine they have to go and switch on. **A counter documented as "things this process acted on" is the tell** — if the branch acts on nothing, it does not belong in the count or in the window. | D19, D22, D23, D24 |
| AP95 | `fetch.Source` — from the day it was extracted (2026-09-11) until 2026-09-12, one day | **A SEAM WITH ONE IMPLEMENTATION IS A HYPOTHESIS, AND FRAMING WILL BE SITTING ABOVE IT WEARING A CHECK'S CLOTHES.** The byte-source seam shipped with one implementation, an explicit note that its transport-neutrality was *"untested until a second one exists"*, and a gate (the whole existing suite, unedited) that verified the refactor changed nothing. All of that was right and none of it could see the defect: **three of the four primitives returned `raw []byte`**, and a dispatched read hands back an already-decoded entity, so the second implementation would have had to **re-encode an entity purely so the layer above could decode it again** — manufacturing bytes in order to check them. The cause is that `ecf.Decode` LOOKED like part of the trust stack because it sat above the seam, and it sat above the seam only because HTTP was the only thing below it. **The tell is a primitive typed in the units of the one transport you have** (`[]byte` for an HTTP body), and the question that finds it is *what is the natural unit on a transport we have not written yet*. The sharpest case is the third primitive, because moving it moved a **conformance check**: EXTENSION-NETWORK Amendment 6 makes an HTTP tree leaf a bound hash *pointer* and not the dereferenced entity, while a dispatched `system/tree:get` returning the entity is the protocol behaving CORRECTLY — so the check belonged to the transport that carries the obligation, and leaving it above would have made a conformant peer fail a conformance test. **A check that fires on conformant behaviour on another transport is not a stricter check, it is AP44's false refusal** with a specification citation attached. Rule: **when you extract a seam, write the second implementation before you believe the first**, or say out loud that the interface is provisional — and the mechanical check on whether verification and framing are actually separated is that the verification file imports no encoding package at all. | D12, D19, D22 |
| AP96 | `entitysdk.sitesSubpath` vs `workbench.SitesSubpath` — from the SITE v0.5 erratum until 2026-09-12, about four months | **A ROUND TRIP THROUGH YOUR OWN CONSTANT IS NOT A CHECK ON THE CONSTANT, AND TWO PACKAGES EACH DOING ONE AGREE WITH THEMSELVES FOREVER.** The SDK — the surface an application developer reaches for, and what the site-seeding binary calls — wrote sites at `content/sites/`, the placement `APP-CONVENTION-SEMANTIC-CONTENT-SITE` v0.5 §2 **drops by name** as a layer violation; both resolvers in `workbench`, the sibling implementation and the live corpus were on `sites/`. So a site authored through our own SDK was unreadable by every surface in this program that renders a site, **with every suite green**. Two structural reasons and both generalise. **Each half's tests composed the expected path from its own constant**, so the pair was self-consistent and the constant was never the thing under test. **And the only end-to-end exercise of the reader is another implementation's frozen fixture**, which uses the correct path — so it proved the READER right while saying nothing whatever about the writer; a cross-impl fixture measures the half of a corridor that faces it. The tell is **two exported constants naming one convention**, in packages with a dependency edge between them. Worse than the bug: the divergence had already been *observed* and written into a test comment as a note about how to scope a future joint comparison — AP45's shape, a paragraph explaining a difference closing the question permanently where a `TODO` would have invited the work. **The repair is one definition at the lower layer with the upper one an alias**, plus a gate that asserts BOTH against spelled-out literals — composing the expectation from the now-shared constant could not fail on the segment however wrong the segment was, which is exactly the vacuity being removed. And per AP71, the seeding tool's PRINTED operator instructions named the old prefix too. | D12, D19, D23 |
| AP97 | `publish.mintSignedRoot`'s `trieRoot.IsZero()` arm — from the day it was written until 2026-09-12 | **A GUARD WHOSE PREDICATE CANNOT BE TRUE READS AS A HANDLED CASE.** The publisher refuses to sign a root over a prefix with no bindings, in a named arm, with a clear message — and the arm **has never fired and cannot**: `tree.BuildTrieForPrefix` over an empty prefix returns the hash of the canonical *empty* CHAMP node, which is a perfectly good non-zero hash (measured: the same digest under two different identities, since it is content-addressed and a peer-id never enters a trie key). So a mistyped `-prefix` emitted a **well-formed, correctly-signed, entirely empty origin** — and an empty root answers *absent* to every key with a valid signature over it, which is indistinguishable from a large site nobody asked the right question of. That indistinguishability is the reason `fetch.ErrEmptyEnumeration` exists on the consuming side; the publisher is the one party that can tell the two apart for free, because it knows it bound nothing. **The tell is a guard whose condition is derived from a dependency's return value rather than from a fact the caller holds** — here the binding count was already computed, in the same function's caller, and printed. Found in the OUTPUT of a failing run of an unrelated gate (`— 0 paths`, then `signed root: seq=1`), not by its assertions, which is the usual way this class surfaces. Two rules: **guard on the fact, not on a proxy for it**, and **a guard needs a control arm asserting the condition it claims to catch is reachable** — this one had no test at all, and any test written against it would have had to construct a zero hash the substrate does not produce. | D19, D22, D24 |
| AP98 | `fetch.Registry.OriginFor` — from the day the transport step was written until 2026-09-12 | **A FIELD THE SPECIFICATION MAKES A SELECTION KEY, READ BY NOTHING, DISCARDS A DECLARED PREFERENCE IN SILENCE — AND THE SYMPTOM IS ATTRIBUTED TO THE PARTY WHO DECLARED IT.** A transport profile carries `priority` (EXTENSION-NETWORK §6.5.1a D1, Amendment 8 Q1 — lower preferred, default 100, landed text, gated 3-way green across Go/Rust/Py), and EXTENSION-REGISTRY §4.1.1 points a binding's `transports` at that rule **by name**. We read the field in no place at all: the resolver walked the binding's array and took the first entry that decoded as `http-poll`. So a publisher who marked a preferred origin `0` and a slow mirror `100` got whichever the registry happened to list first, with a correct page at the end of it and **nothing anywhere indicating a preference had been dropped** — and the reader-on-the-slow-mirror symptom reads as the *publisher's* misconfiguration. Two tells, both cheap. **A wire field your code never names is either dead or a rule you have not implemented**, and the two are indistinguishable from inside the code — `grep` the struct's fields against your own source before assuming the first. **And a rule you are about to design is a rule to search for first**: this is D20's dividend aimed at the SPEC for the second time (after `EXTENSION-SUBSCRIPTION` §5.5's reconciliation SHOULD), and the reason it keeps not happening is that a *missing* rule and an *unread* rule feel identical while you are writing the replacement. Implementing it properly then surfaced that D1's second key — `profile-id`, *the final path segment* of the profile's tree path — **is carried by neither mechanism that moves profiles between parties** (a registry binding carries content hashes; a `system/peer/transport-set` carries members inline and separately declares array order insignificant), so for equal-priority profiles the rule is unsatisfiable rather than under-specified. Routed as arch A-35 rather than patched: **a locally-invented tie-break is deterministic per implementation and different per implementation, which is the exact failure the ordering rule exists to prevent, wearing the appearance of having followed it.** Invisible until a publisher advertises two equal-priority routes of one family — the mirror case — and every fixture in this cohort serves one route per publisher, which is AP44's *plural relationship modelled at one instance* one layer over. | D12, D19, D20 |
| AP99 | `shellcmd/reconcile.go::desiredGrantsByPeer` — from the moment a `default` policy row became writable, 2026-09-12 | **A CATCH-ALL AUTHORIZATION ROW IS SHADOWED BY EVERY SPECIFIC ONE, SO "PUBLIC" REACHES EVERYBODY EXCEPT THE PEOPLE YOU NAMED.** The V7 §8 policy table resolves `hex(identityHash)` → Base58 peer-id → `default` and **RETURNS AT THE FIRST MATCH** (`core/protocol/connect.go::readHandshakePolicyGrants`); it is not a union. So writing a `default` row to publish a site publicly made it readable by every peer on earth **except the ones this operator had shared a folder with** — the only peers they had to test with. Measured: `403 capability_denied` at `system/peer/published-root`, from a peer that had just been granted a folder. **The generalisation is the part to carry: a fallback rule is not a floor.** Any mechanism with a "default" arm behaves this way, and the failure is always shaped the same — adding a specific entry silently *removes* the general one, so the feature works for the population you cannot observe and fails for the one in front of you, which reads as the feature being broken rather than as authorization being correct. The fix is to derive the general grant INTO every specific row, and the discipline is to ask, of any catch-all: *who is excluded by being known to us?* Note what was deliberately NOT done — an arbitrary hand-written `default` row is left alone, because redefining somebody else's catch-all as "everyone" is widening their grant on their behalf. Gate: `shellboot/public_site_scope_probe_test.go`'s shared-folder arm, verified by removing the union and watching it 403. | D19, D23 |
| AP100 | `fetch.Consumer` — from the day the `seq` floor was written until 2026-09-13 | **A CHECK WHOSE MEMORY LIVES ON THE OBJECT THAT PERFORMS IT IS SILENTLY HALVED BY A SECOND PERFORMER.** The §3-RES.4 monotonicity floor — *this session has accepted seq N from this publisher, so refuse a correctly-signed N−1* — was a field on `Consumer`. That is the same thing as a per-publisher floor for exactly as long as a publisher is reachable one way, and W3's chooser made two roads to one publisher deliberate: a live `PeerSource` and a static `HTTPSource` are two Sources, hence two Consumers, hence two floors. **The split points the wrong way in the only case that matters.** A reader that verified seq=7 live and then falls back to a static origin gets a FRESH floor on the fallback consumer and accepts a replayed seq=3 without a word — and the fallback is precisely the road a chooser reaches for when the preferred one fails, while a third party serving a stale root is precisely what the static mode exists to confess. Nothing fails; the refusal simply does not happen. **The tell is a memory field beside the code that consults it**, on a type a caller may reasonably hold more than one of. The rule the field encodes says what it should be keyed by, and here §3-RES.4 says *per peer* in the sentence the field's own doc comment quoted — so ask, of any accumulated check: *what is this a statement ABOUT, and is that what it is keyed by?* Note the hazard had been NAMED and routed around rather than fixed: `BrowseModel.consumerFor` carried *"two consumers for one peer would each hold their own seq floor, which is how a floor stops being one"* and keyed defensively against a narrower version of it (a re-based layout vs. a discovered one), which is AP45's shape — a paragraph explaining why a limitation is correct closes the question permanently. Now `fetch.SeqFloor`, keyed by peer-id in `BrowseModel.floorFor`. Gates: `fetch/cache_test.go`'s `TestConsumer_SeqFloorIsPerPublisherNotPerRoad` for the mechanism, **with the control arm that proves an unshared pair still takes the rollback**, and `workbench/browse_road_test.go`'s `TestOneFloorPerPublisherAcrossBothRoads` for the wiring — a correct `SeqFloor` reached by two keys is the defect wearing the fix, and only the second test can see that. | D19, D26 |
| AP101 | `entitysdk.ShareRecordData.Audience` — from the day the type was written until 2026-09-13 | **A CDDL BLOCK THAT SPELLS `type:` DECLARES A WHOLE ENTITY, AND A CONVENTION DISTINGUISHES THAT FROM A BARE INLINE MAP ONE BLOCK APART.** `APP-CONVENTION-SHARE` §2.2 declares `audience: [* audience-entry]` and §2.3 declares `audience-entry = { type: "app/share/audience-entry", data: { grantee, ? via, added_at } }` — each element is a two-key entity map. We emitted the bare `data` map, so every `app/share/record` this product ever authored was non-conformant on the one field a cross-peer consumer reads to learn who a share is for. **The document decides it outright and the contrast is adjacent:** the same file's `share-target` arms are `{ tag: "blob", hash }` — bare inline maps with *no* `type` key — so the convention does distinguish an inline structure from an inlined entity, in neighbouring declarations, and we read the second like the first. **The tell is a CDDL production with a `type:` key, used as a field's element type.** Why nothing caught it is the transferable half and it is AP96's shape one layer down: the nearest gate (`workbench/share_publication_crossimpl_test.go`) builds its bodies **by hand** from the CDDL and from the other implementation's field spellings, which catches a rename on our side — and **our hand-built audience and our decoder were wrong in the same direction**, so the two agreed with each other indefinitely and the round trip was green throughout. *A test population you generated cannot contain the shape you are missing.* Found within the hour of vendoring the other seat's own emission, which we had filed an ask for (`B-7`) **naming exactly this asymmetry**, and which found it on the first run. Corrected locally rather than routed — the distinction from AP92/`A-24`, where the text genuinely does not decide and neither seat moves, is that here it does. Migration: conformant shape written, legacy bare-data shape **read-only** and gone at the next save, because the old bytes are on real machines; an element in neither shape is an error rather than a zero-valued entry, since a silent zero puts a member nobody named into an audience. | D12, D19, D22 |
| AP102 | `docs/status/TRACKER-entity-browser-rust.md` — 2026-09-12 to 2026-09-13, one day, and the duration is not the point | **THE DELIVERY RULE HAS A RECEIVING DIRECTION AND WE HAD ONLY EVER APPLIED IT TO OURSELVES AS SENDER.** *"Delivery is a fact; addressing something is an intention"* is a standing rule here, logged three separate times — and **every instance was a packet of OURS that never reached THEM**. Three of theirs, routed 2026-09-12, were in no file in this tree the next day (measured: `grep -rl` over all of `docs/` for the three stems plus both fixture directory names, zero hits), and one of them carried a joint fixture that had been **built, routed and left waiting on the seat that had accepted the producer role** — so the visible symptom of the gap was work not happening, on our side, with both boards green. The asymmetry was legible in the two headers and nobody read them side by side: they had reconciled against our tip that morning, ours had not moved in three days. **The tell is a counterpart tracker whose "last reconciled" line is older than yours by more than a cycle** — and the rule that fixes it is cheap: **reconcile against the counterpart's own tracker on a schedule you keep, not when you happen to be writing to them.** The failure mode it prevents is structural rather than clerical: *a party that reads more often than it is read becomes the only one who knows the state*, which neither side chose and which makes every one of their status claims about us more current than ours. Note the ordinary-looking reason it went unseen — nothing was broken, no gate went red, and the missing packets were *discoveries we had not made yet*, which is the one category a green tree cannot report on. | D12, D22 |
| AP103 | `publish/a36_peer_root_probe_test.go` — 2026-09-15, arch's `A-36` ruling | **A RULING THAT ANSWERS THE OBJECTION AS FILED CAN STILL MISS THE DEFECT, BECAUSE THE FILING SEAT CHOSE WHICH OBJECTION TO RAISE.** We filed *"a feed's detached signature is in no prefix a publish can commit to"* and argued it on the **grant** — because the grant is where AP90 and AP99 bit us, and because the grant was the half the adjudicating seat could check from its own tree. The ruling refuted that argument correctly (the containing prefix is the peer's own namespace, not the universal tree — **we were wrong and the correction stands**) and prescribed publishing over the peer root. Built and measured: it **works**, and it moves the committed key set from **4 to 386** and the static emit from **7 entities to 400 across 379 paths**, putting an operator's folder path, another peer's LAN address and an unshared document's body into the directory an operator uploads. **The obligation is about the STATIC road and the static road has no grant** — there the disclosure control is the published prefix, i.e. the one thing the fix moves. Nobody checked that half, on either side, because the filing framed the question. **The rule: when a convention's obligation is met differently on two roads, name the road in the ask — and when you file, say which half of the system you argued from and which half you did not check.** Corollary found in the same ruling: its rejection of a third candidate rested on *"a reader can already compute where the signature is"*, true of the **path** and irrelevant on a trie-addressed corridor, where a key outside the committed prefix is unfetchable however exactly its name is computed. | D12, D19, D20 |
| AP104 | `entitysdk/embed_fallback_test.go` — 2026-09-15, `C-6` | **A READ SIDE MORE PERMISSIVE THAN THE WRITE SIDE LEAVES THE WRITE-SIDE CHECK UNTESTED AGAINST THE ONLY INPUTS IT EXISTS TO CATCH.** `EmbedData.Validate` enforced `APP-CONVENTION-EMBED` §3's mandatory `fallback` and **`EmbedNodeFromEntity` never called it** — so the rule held against embeds this tree authored and against nobody else's, which is exactly backwards: our own emitter is the one producer we can fix by other means. Every gate was green because every fixture was ours. **Second half, which nobody had filed:** the feed reader's non-inline branch renders `fallback` and nothing else, so a missing one produced **a blank row carrying no problem** — indistinguishable from an author who posted nothing. **And the absent-vs-empty split cannot be recovered after decoding**: Go has one zero value for a string and CBOR has two encodings, so a fixture built from the struct can only ever produce the EMPTY case and the MISSING case stays untestable while looking covered — the gate encodes its inputs by hand for that reason. The tell is a `Validate` method with no caller on the decode path. | D10, D19 |
| AP105 | `/tmp` probe against `core/ecf`, 2026-09-15, reviewing arch's transport-set proposal | **A CANONICAL ENCODING'S KEY ORDER IS NOT A SPECIFIED SORT ORDER, AND ITERATING THE MAP IS THE OBVIOUS IMPLEMENTATION.** `EXTENSION-NETWORK` §6.5.1a D1 orders transport profiles by `(priority asc, profile-id lex)`. A CBOR map under RFC 8949 §4.2.1 sorts on the bytewise order of the **encoded** key, and a text string's head byte carries its length — so canonical order is **length-first**, then lexicographic. Measured: ids `cdn`, `primary`, `a-mirror` encode in that order where D1's lex is `a-mirror`, `cdn`, `primary`. **At equal priority the two rules pick different winners**, nothing fails, and the resulting choice is deterministic-per-implementation and different-per-implementation — which is precisely the failure D1 exists to prevent, wearing the look of having followed it. Measured in the same probe: **a pair-array carriage is not deterministic at all** (same logical set, two insertion orders, different bytes) while the map is, so the map is still the right encoding — the fix is a clause, not a different shape. **The rule: wherever a spec states a sort order over something that is also a map key, the encoding's own order is a silent wrong answer; assert the sort, never inherit it.** | D12, D20 |
| AP106 | `workbench/feed_read.go` + `publish/feed_corridor_test.go` — 2026-09-15, cutting the joint corridor fixture | ⭐ **A CONFORMANCE FALLBACK BUILT TO SURVIVE A HOSTILE PUBLISHER WILL EQUALLY SURVIVE YOUR OWN BROKEN PRIMARY PATH, AND HIDE IT COMPLETELY.** `ReadFeed` reconstructed §3.3a's committed keys as `prefix + key` verbatim; the universal tree is spelled `"/"` and every other prefix is not, so a peer-root publish yielded `/app/feed/index` where §4.2 pins `app/feed/index`, and **every index lookup missed**. The reader then did exactly what `FEED-R13` requires — fell back to §4.3 rule 6's enumeration — and returned **the same 34 entries, with no error and no caller-visible signal**. Measured: **0 of 34 by index and 34 by fallback**, against 34 and 0 on the narrow cut. The entry count, the attribution count and every field a caller reads were all correct, so no assertion phrased over the ANSWER could fail; `FeedEntryRead.Listed` records which path answered and had existed, unasserted, the whole time. **Rule: when a spec gives you two legal ways to get an answer, assert WHICH ONE produced it.** Two further teeth: `fetch.AbsolutePath` already resolved all three prefix shapes and carried a doc comment recording this same lesson from the consumer's own build — the defect is a **reimplementation of a helper that already existed**, which is D20 pointed at our own package; and the fallback was not even answer-identical, since §4.5's newest-first ordering lives on an index page, so the *set* matched and the *order* did not. Unreachable until the corridor fixture existed, because every feed this tree had ever read was published over `app/feed/` — **a fixture that models one value of a parameter cannot fail on the others** (AP44, AP58, again). | D10, D20 |
| AP107 | `workbench/browse_cache_test.go` + `publish/road_cache_test.go` — 2026-09-15, sweeping AP106's shape across the tree | ⭐ **AN AGGREGATE COUNTER ON A SHARED INSTRUMENT CANNOT WITNESS ANY SINGLE USER OF IT — SO "THE CACHE IS WORKING" WAS SATISFIED BY THE ONE USER THAT STILL WAS.** AP48's cache had a gate for the mechanism (`TestCache_ProvedBytesAreNotRefetched`: five reads of one hash cost one fetch) and **none for the wiring**. Measured by mutation: removing the shared cache from `BrowseModel.consumerFor` — `NewConsumerWithCache(layout, client, m.cache)` → `NewConsumer(layout, client)` — left the **`workbench` and `publish` suites entirely green**, so a reader that verified a page live and fell back to the static road would re-fetch every byte it had just proved, with nothing to catch it. That is AP100's finding one field over: the chooser makes two consumers per publisher deliberate, the cache is handed to both for exactly that reason, and only the `seq` floor got a wiring gate. **The transferable half is how the FIRST version of the gate failed.** It asserted on `CacheStats.Hits` / `Misses` — the cache's own aggregate accounting — and passed under the mutation, because `BrowseModel` shares one cache between the registry reader and every site reader: registry traffic alone kept the counters moving while every site read went uncached. *A counter summed over N users goes on moving while N−1 of them are dead.* The fix is to assert on an entry that is **discriminated per user** — here the walk, one per publisher, which is also the entry the cache's own doc comment calls "the one whose absence costs 51 round-trips": `Walks >= 2` after reading two publishers, and a walk **hit** on the re-visit. Both move under the mutation; neither can be satisfied by the registry. Corollary worth keeping: a second mutation (disabling the consumer memo, leaving the cache shared) **correctly does not fire**, because the property survives it — a gate that fired there would be pinning the implementation rather than the property. | D10, D19, D26 |
| AP108 | `publish/feed_road_wiring_test.go` + `shellboot/feed_timeline_test.go` — 2026-09-15, pointing another seat's honest note at ourselves | ⭐ **A TEST THAT CONSTRUCTS THE READER'S TRANSPORT CANNOT FAIL ON THE TRANSPORT THE PRODUCT CHOOSES — SO EVERY READER GATE WAS GREEN WHILE THE ROAD A USER TAKES WAS BROKEN.** AP107's shape one corridor over, and the sharper instance because here the *reader* was gated exhaustively. `BrowseModel.ReadFeedOf` is the only entry point any feed surface has (`timeline` reaches it through `bareBrowserOf`; the GUI through the bridge), and it wraps the road chooser, the per-publisher consumer memo, the shared `seq` floor and `canReachLive`. **Measured by mutation:** changing one token so `ReadFeedOf` asks for the static road left `TestFeedReader_*` (index, resume, `FEED-R1`, `FEED-R4`, **and rule 6's fallback driven end to end**), both corridor ① cuts, and `TestFeedLive_*`/`TestFeedPost_*` **entirely green**. Cause: each builds its own `fetch.Consumer` (`NewPeerConsumer`, `corridorCut`) and calls `ReadFeed` with it. Counted the other way — the cleaner evidence — ⚠ **corrected 2026-09-16, the first phrasing overstated it and the true version is sharper.** One test DID name it (`FeedPanelTests.cs:134`, `Bridge.FeedTimelineRead`) and **could not reach `ReadFeedOf` at all**: it passes `Subject == ""` against `BridgeFixture.DefaultPeer`, which no test ever follows with, so `FeedTimeline`'s target loop runs **zero** times and the call under test is never made — it asserts three JSON key names. It stays green under the mutation, measured. So the accurate claim is **no GO test drove `FeedTimeline` or the verb, and the one test that named it was structurally incapable of exercising it** — which is a better instance of the rule than an absence: *a test can NAME the thing it does not exercise*, and a grep for coverage finds it and stops looking. **Rule: gate the CHOOSER separately from the thing it chooses for**, and drive the shipped entry point rather than the mechanism behind it. Two teeth worth keeping. AP106 says *assert which path answered*; this says **where** — a conformance fallback rescues a broken road exactly as it rescues a broken lookup, so `Via`/`Listed` must be asserted on the road gate and not only on the reader gate. And the discriminating measurement fell out of the same harness: with the index unbound and re-minted, the **live** rule-6 enumeration returns the identical entry set (5/5, `Listed` false throughout) — a number the peer implementation could not produce, because its live source implements no enumeration and therefore cannot tell *cannot enumerate* from *wired to the wrong road*. | D10, D19, D23 |
| AP109 | `publish/content_set.go` + `publish/a38_curated_content_set_test.go` + `shellboot/feed_publish_curated_test.go` — 2026-09-16, on arch's `A-38` ruling (D) | ⭐ **A BOUND AND A CONTENT SET ARE DIFFERENT THINGS, AND WE COLLAPSED THEM BECAUSE THE OBVIOUS LIBRARY CALL TOOK ONLY THE BOUND.** `EXTENSION-TREE` §3.3a says three separate times that a published `prefix` *bounds* a publication and is **not** a completeness claim — a publisher *"MAY declare `/{peer_id}/` and publish a small subset"* — and a completeness `[MUST]` that would have made the other reading true landed in v4.1 and was **withdrawn in full**. We filed `A-38` offering three answers and **all three assumed the reading the section denies**, because `tree.BuildTrieForPrefix` takes a prefix and scans while `tree.BuildTrie(cs, bindings)` takes an explicit list and is unused by the reference publish path and `root_tracker` alike. ⇒ measured, the ruled fix costs **9 committed keys against the 399 the peer root bounds** (71 vs 438 on the 34-entry corridor cut) where deriving the set from the bound cost **386**. **Rule: when a defect is *"we used the obvious helper"*, the finding is about the helper — say so outward** (arch routed it to `entity-core-go` as an API finding in the same round). Three teeth. **A guard against over-disclosure belongs on the MECHANISM that over-discloses, not on its proxy** — `disclosureAcrossSystem` is about SCANNING, so a curated set needs no `-whole-peer`, or the ruled fix is reachable only through the flag meaning *publish my private tree* (AP97's shape: guard on the fact, not a proxy for it). ⚠ **An artifact that does not record how it was derived forces the producer to remember, or every re-derivation is about a different act** — a curated root and a scanned root over one prefix are two hashes, so a staleness check re-deriving the wrong way reports *"your root is behind"* on a root that is exactly current, **permanently**; absent-means-scan is a fact (the mode did not exist before) and not a default. And **gate the unchanged case against the function you stopped calling** — re-deriving the expectation through the new code compares it to itself and passes for any pair of consistent-but-wrong keys (AP96). | D19, D20, D23 |
| AP110 | `shellboot/naming_convention_test.go` + `shellboot/peer_roster.go` — 2026-09-16, on `A-44`, volunteered against ourselves | ⭐ **A GATE SCOPED TO ONE CORPUS READS, TO EVERYBODY DOWNSTREAM, AS A GATE ON THE RULE.** `STYLE-NAMING-CONVENTIONS` §3 makes entity-type path segments kebab and §7 marks the rule **gated (high precision): snake = violation**. The gate reads `specs/` and `guides/` — the specification corpus — and an implementation's entity type names are **string literals in source**, which it cannot see and was never meant to. So a rule everybody cites as mechanically enforced was unenforced everywhere it is actually WRITTEN, in every implementation at once: measured, **15 violations in `entity-browser-rust`'s `app/state/*` and 1 in ours**, and neither seat could see its own. Nobody re-asks whether the thing being scanned is the thing they are writing. **Rule: when you adopt a rule described as gated, find the gate and read what it walks** — and if your artifacts are outside it, the gate you are relying on is somebody else's. Ours was `app/state/peer_roster_entry`, wrong twice over: snake against the gated rule, and minted into the namespace `GUIDE-ENTITY-WORKBENCH-APP` §4.1.1 makes **cross-impl portable canonical** (*"consumers MUST follow the canonical schema"*) in order to match ONE other implementation — which runs §4.1.1's promotion ladder backwards, since it prescribes app-owned first and promotion *when a type proves convergeable*. The file's own comment said both things outright and had been read for months. Two teeth. **A source-walking gate has two ways to pass while measuring nothing** — it can walk the wrong tree and find no files, and its detector can be broken so it flags nothing — and neither is distinguishable from a clean result, so it asserts a FLOOR on literals scanned and runs its detector over a synthetic violation. And **a lint whose fixture must contain the defect cannot read its own source**: the exclusion is named and its cost stated, rather than the fixture being assembled by concatenation so the literal never appears. | D19, D23, D27 |
| AP111 | `workbench/site_format.go` + `workbench/site_type_agreement_test.go` + `fetch/dx_byte_preservation_test.go` — 2026-09-16, found while measuring `SYSTEM-DATA-EXCHANGE` §2.1 | ⭐ **TWO COPIES OF ONE WIRE TYPE, AND THE CROSS-IMPL GATE DRIVES THE ONE THE PRODUCT DOES NOT USE.** `workbench` and `entitysdk` each declare `SiteManifest`/`SitePage`/a nav node. `workbench.SiteManifest.Nav` was tagged `cbor:"nav"` where SITE §4 declares `? nav` and calls title-only conformant — so an ordinary one-page site decoded and re-encoded through this package **gained `nav: []`**: measured, **25 B → 30 B, `ecf-sha256:42e061e3…` → `78650fa3…`**, a moved content hash on an entity carrying no unknown field at all. A detached signature binds at a pointer derived from that hash, so once the address moves the entity is unattributable. `entity-browser-rust` measured the identical defect in their own tree **the same morning** (their `25020d8f`, 25 B → 30 B, `nav:[]` added) — two implementations, one mistake, independently, which is what makes it a catalog entry rather than a bug. **The reason nothing caught it is the transferable half**: `fetch/site_entity_crossimpl_test.go` proves our site bytes match another implementation's and drives the **entitysdk** copy, while every resolver in `workbench` drives **this** one — *a cross-impl fixture measures the half of the corridor that faces it* (AP96 at the struct instead of the path constant). **Rule: when one wire shape has two declarations, hold them together with a gate that asserts BOTH against spelled-out literal bytes** — comparing the copies to each other passes when both are wrong, and re-deriving either expectation through its own constant is AP96's original failure. ⚠ **And the doc comment three lines above the defect claimed `omitempty` was used on optional fields**, which is the sentence the next reader checks the behaviour against; it is corrected in place with the error kept visible (AP80's shape at the source level). ⛔ Collapsing the two declarations to one is owed and deliberately deferred — it reaches every resolver, the console renderer and the bridge, and riding it on a one-tag fix would make the regression gate arrive in the same diff as the thing it is meant to outlive. | D19, D20 |
| AP112 | `workbench/feed_gather.go` + `entitysdk/tree_ops.go::PutObtainedEntity` + `publish/feed_gather_reach_test.go` — 2026-09-16, building `SYSTEM-DATA-EXCHANGE`'s gathering loop | ⭐ **A PEER-QUALIFIED PATH MEANS TWO THINGS AND THE CORPUS CANNOT SAY WHICH — AND REPUBLICATION IS THE FIRST OPERATION THAT NEEDS THE SECOND ON BOTH SIDES.** `/{A}/x` means *"ask A for x"* and *"my own copy of A's x"*. `AP11` has covered the read half since August (*a dispatched read of a peer-qualified path is a REMOTE read*); what the exchange tier adds is that the **other** reading becomes load-bearing, because §2.2 anchors authorship at `/{signer_peer_id}/system/signature/{hex}` and a gatherer must therefore bind foreign bytes under **their author's** namespace in **its own** tree. Measured, write side: `PutEntity("/{author}/app/feed/entries/{hex}", …)` resolved to `entity://{author}/system/tree` and asked **the author** to accept a write, who refused with `403 capability_denied` — **and that sentence is indistinguishable from *"that publisher revoked us"* when the author is not involved at all**, which is the expensive part: a local act failing with a remote accusation. Fixed as `PutObtainedEntity` (handler pinned local, peer-qualified path travels as the resource, capability a parameter because V7 §1.4 layer 1 grants the authority and §PR-8 stops the owner self-cap from *expressing* it). Measured, read side, same afternoon from the other end: `DX-C1`'s third hop run with three peers gives **0 of 3 mirrored entries attributable** against a control of **3 of 3 read directly from the author** — every reader resolves §2.2's pointer relative to the peer it is READING FROM, and the serving peer **holds** the signature at the correct key. **Rule: when an operation needs *my copy of their namespace*, neither the path nor the error message can carry that intent — say it in the operation's NAME, and check which machine your refusal accuses.** ⚠ Ruled out and recorded so the next reader does not reach for it: the serving peer's root commits to **0 keys under the author's namespace**, correctly, because a detached signature is read outside the committed set by design — so *"carry it in the root"* is `A-38`(D) pushed one level past where moving a prefix can go. Read half routed (`A-45`/`A-46`) rather than patched: it changes the verification path, and a second way to locate a signature is a second trust argument. | D19, D20, D23 |
| AP113 | `workbench/feed_gather_test.go` + `publish/feed_gather_live_test.go::undeclaredFieldEntry` — 2026-09-16, found by mutation-testing our own new gate | ⭐ **THE VACUOUS-FIXTURE FAILURE HAPPENED INSIDE THE GATE WRITTEN TO HONOUR THE RULE AGAINST IT.** `SYSTEM-DATA-EXCHANGE` §2.1.1 makes it normative — *a check exercising §2.1 **MUST** use input the implementation's own encoder would not emit* — and `DX-C2a` is a **separate conformance row** rather than a note inside `DX-C2` precisely because the check *"has a documented history of passing while measuring nothing"*. We wrote the pure gate correctly, with a fixture carrying a field this build does not declare **and an explicit arm asserting that normalizing it moves the hash**. Then we wrote the end-to-end gate against the same loop and seeded it from the product's own authoring path — so every entry in it was produced by our encoder, decode-and-re-encode is lossless over exactly those bytes, and **a gatherer mutated to decode each entry through its local type and bind the re-encoding back passed the entire live suite.** The defect is invisible to review because the live harness looks *more* real than the pure one: it has two peers, a network, a signed root and a verifying consumer, and it is the weaker measurement of the property that matters. **Rule: the fixture obligation attaches to the PROPERTY, not to the test tier — if a wiring gate re-asserts a byte-fidelity claim, it needs the hostile input too, and the cheapest way to keep it honest is to assert the premise at the point of planting** (`undeclaredFieldEntry` fails if its own entry round-trips unchanged). Generalises past this rule: **a self-generated corpus cannot contain the shape you are missing** (AP83's and AP101's shape at the level of a test tier), and the tell is a realistic-looking harness whose inputs all came out of the code under test. | D19, D27 |

*Enforcement (AP110):* `shellboot/naming_convention_test.go`, two arms that
cannot see each other's failure. `TestEntityTypeLiteralsAreKebabCase` walks
every `.go` and `.cs` source in the checkout for string literals that are
entity-namespace paths — first segment in an explicit allowlist, no `%`, no
`.`, no uppercase, so format strings, import paths and prose are out — splits
on `/` and `:` (a handler op is on the kebab axis too) and **collects every
violation before reporting** (AP15: a loop that bails on the first hit yields a
lower bound, and this number gets quoted at another seat). It is precise because
of the same one character that makes the whole naming split legible on sight:
**a slash means you are on the namespace axis**, so a `cbor:"peer_id"` tag —
correctly snake — cannot match. `TestNamingGateCanFire` runs the detector over a
synthetic source carrying two violations and one correct field key, and asserts
it flags exactly the two. Mutation-checked in both directions: reverting the
constant to `app/state/peer_roster_entry` fires the sweep on exactly that line,
and the floor fires if the walk loses the tree.


| AP114 | `AGENTS.md`'s AP11 entry + `ROUTING-2026-09-16-c` §1.2, re-scoped 2026-09-17 on arch's `ROUTING-2026-09-17-a` §1 | ⭐ **AN OVER-GENERAL CATALOG ENTRY BECOMES A ROUTED FALSE CLAIM, AND THE SCOPE OF A RULE NEEDS THE SAME CARE AS ITS CONTENT.** `AP11` read *"a dispatched read of a peer-qualified path is a REMOTE read"*, full stop. It is a true fact about **three SDK helpers** (`AppPeer.Get`/`List`/`Has` route by peer segment) written as a fact about the **protocol**. Nothing was wrong while it was only being applied — it is correct for every call site it was written from. The cost arrived when we **generalised from our own catalog**: we routed *"a peer-qualified path is ambiguous in both directions and the corpus has no way to say which is meant"*, offered a road qualifier and a second signature locator to fix it, and named the placement question as possibly `EXTENSION-NETWORK`'s. **`ENTITY-CORE-PROTOCOL` §1.4 expresses the distinction in the message we were already sending** — the handler URI names WHO YOU ASK, the resource target names WHAT YOU ASK ABOUT, two fields of one EXECUTE — and its cross-peer worked example *is* the operation we said no road carried, in both directions. An inbound EXECUTE is never re-routed (§6.5 canonicalizes before handler resolution), so *"B goes and asks A"* is a locally-originated **outbound sub-dispatch** §1.4 distinguishes by name: **two operations, not one ambiguous path.** Had the framing been adopted this tier would have grown **three mechanisms to route around an addressing model that was working.** **Rule: a catalog entry states the scope it was earned at — the function, the layer, the API — and a generalisation of one is a NEW claim needing its own evidence, especially before it is routed.** The tell is an entry with no noun in it: *"a peer-qualified path"* names no layer, where *"`AppPeer.Get` routes by peer-id"* cannot be over-applied because it says what it is about. ⚠ Note the finding UNDER the bad framing was real and arch called the packet good — **a correct measurement carried by a wrong generalisation is the dangerous combination**, because the measurement vouches for the framing. | D19, D12 |
| AP115 | `workbench/feed_body.go` + `workbench/feed_body_test.go` — 2026-09-17, arch's `ROUTING-2026-09-17-a` §4 | ⭐ **IMPLEMENTING ONLY THE LAST RUNG OF A DEGRADATION LADDER IS CONFORMANT, IS WRONG, AND NO VALIDITY ASSERTION CAN SEE IT.** `APP-CONVENTION-EMBED` §6 is a three-step ladder ending in the authored `fallback`; `APP-CONVENTION-FEED` §2.3 makes an entry's body an Embed node. Our reader took the inline bytes into a text field whatever the media type said and rendered `fallback` for every other arm — so a markdown post showed its source and an image post showed its alt text. **Showing a fallback is exactly what §6 says to do**; the defect is doing it when a higher rung was available, which means the output is always well-formed, nothing errors, and *every gate phrased as "is this valid" passes*. It was also an **alignment** defect: the sibling app seat had implemented the rung, so one product rendered markdown and the other rendered alt text over the same bytes, **invisible from both sides** because each is internally consistent and neither reads the other's output. **Rule: gate a ladder on WHICH RUNG, never on whether the output is valid — and carry the rung to the surface, because the two rungs are the same type and the same string and a short alt text reads as a short post.** Three states and not two: *rendered* / *fallback* / *nothing left to degrade to*, the last being a producer's mandatory-field violation that must render the fault rather than a blank row (AP49's neighbour, and `C-6`'s finding). ⚠ Second half, a security one: §6 step 2 bounds the fallback at depth 1 — embed directives **DISABLED**, shown as visible text, *not re-expanded and not silently stripped* (S-8) — and the natural implementation shares the lowering line with the markdown rung, which would let the author of an unrenderable entry make every reader that **degraded** fetch an asset of their choosing. *The degradation path, taken by readers that can do less, must not acquire the wider reach.* | D19, D23 |
| AP116 | `workbench/local_files_model.go` + `local_files_model_test.go`, from 2026-09-01 until 2026-09-17 — core-go tracker row 3 | ⛔ **A GATE THAT ASSERTS AN ABSENCE CANNOT DISTINGUISH THE BLOCKER FROM YOUR OWN FAILURE TO ADOPT THE FIX.** This charter already carries *a blocked-state gate that keeps passing after the blocker lifts is the one failure it must not have*, earned on the row-22 tripwire — **and that tripwire worked**: it pinned a `403`, the `403` stopped arriving when the blocker lifted, the test went red the same day. This one did not, and the difference is the finding. `TestLocalFilesModel_DoesNotClaimWatcherLiveness` asserted `WatcherObservable == false` and explained, in its own failure message, that watcher state *"is a `watch` response and is never written to a tree path"*. core-go then persisted it to `system/config/local/files/watch/{root}` on every start/stop/error path. **The field stayed `false`, because nothing taught the model to read the record — so the gate went on passing, and it was passing on our own inaction.** The false sentence propagated from the test's message into a model doc comment, a cgo bridge header, a C# test comment and a published `CHANGELOG` limitation. ⭐ **The discriminator: pin a fact the OTHER side controls, never a field YOU control.** A refusal, a status code, a missing key — those stop happening when somebody fixes them, so the gate's own failure is the notification. A boolean you set yourself is invariant under the fix, reports *"still blocked"* forever, and reads to the next session as evidence that it is. Where a field you own must be pinned, **assert the upstream CONDITION beside it** (*the tree carries no watch record for this root*), which is the arm that fails the day the record appears. Secondary, and the reason the adoption was not merely cosmetic: the new records landed **inside** the mount config namespace, so `cmdMounts` — which counted raw entries while its per-row loop correctly skipped nested paths — reported *"mounted roots: 4"* for two mounts, a count disagreeing with the list beside it. Two surfaces answering one question held two copies of one namespace filter and only one learned; the verb goes through the model now. | D19, D23, D24, D27 |
| AP117 | `shellcmd/reconcile.go::dialedThisProcess` + `entitysdk/connected_peers.go`, from 2026-09-03 until 2026-09-17 — core-go tracker row 13 | ⭐ **A REMEMBERED ACT STANDING IN FOR A CURRENT FACT DIVERGES IN THE DIRECTION THAT REASSURES, SO A WORKAROUND FOR A FALSE-CONFIDENCE BUG REPRODUCED IT ONE LAYER IN.** `DeviceStatus.OutboundRoute` exists for one reason: a dial-by-address authorizes the DIALER only, so an inbound-only session is a peer that can reach us while we cannot dispatch to them, and reporting that as `Connected` is what cost an operator 45 minutes against three agreeing surfaces. Direction was genuinely unavailable — `Connections()` concatenated both directions untagged, `IsConnected` conflates the pool with the §6.11 reentry map — so the field was sourced from a process-scoped set of peers we remembered dialling. **"We dialled this peer" and "we hold a connection to this peer" are different claims, and they diverge exactly at a mid-session drop: the remembered act stays true for the life of the process, so the field whose entire job is to stop a surface asserting a route it does not have went on asserting one.** The tell is **a set named after something we DID, standing in for something that IS** — and note the workaround was correct on the day it shipped and became wrong only through an event nobody tested (a drop, not a restart). Second cost, invisible until the display was honest: the same memory suppressed re-dialling, so the loop could observe the route was gone and decline to act on it. Fixed by adopting `Connection.IsOutbound()` / `Direction()` — `entitysdk.PeerInfo.Direction` had been **declared and deliberately empty since the day it was written**, which is the adoption point a routed ask is supposed to leave behind. What survives is `dialFailedThisProcess`, scoped as a **cost bound** (do not re-walk a ten-second ladder for a switched-off peer) and not as a fact about the relationship. | D19, D23, D24, D25 |
| AP118 | `entitysdk/register_handler.go:173` + `subscription_bridge_test.go` / `register_handler_test.go`, from the day registration was written until 2026-10-01 — the substrate landing `0.8.3.13` | ⛔ **AN ASSERTION THAT A THING IS ABSENT SURVIVES THE DAY THE ABSENCE BECOMES FATAL, AND THIS IS AP116'S DISCRIMINATOR IN A SECOND SHAPE.** `RegisterHandler` wrote the handler grant **only** when `InternalScope` was non-empty, and two tests pinned that: *"grant entity should NOT be written when InternalScope is nil."* Correct, cited to a proposal §5.6, and correct for as long as a handler's grant was consulted only on its way **out**. `0.8.3.13` made §6.8's presence check a **dispatch gate** — absent or invalid is `403 permission_denied`, with no fall-back to the caller's capability — so overnight the shape those tests defended stopped meaning *"a handler that cannot call out"* and started meaning **"a handler nothing can call."** Both tests went on passing, because *the grant was still absent*: a negative assertion is invariant under the change that makes the negative lethal. Measured cost: **17 of 25 sweep failures across two suites**, presenting as four unrelated products — subscriptions accepting and never delivering (the bridge registers with a nil scope), `shell tail` and `inspect watch` reporting *"no events within 2s"*, compute drop-down returning `compute/error`, and multi-step chains stalling. ⭐ **What makes it AP116 and not a new rule: AP116 said pin a fact the OTHER side controls, never a field YOU control.** A grant *we* choose not to write is the purest case of that, and the negative form is what hid it — had either test asserted the positive (*the grant exists and carries §6.8's empty `grants` array, the ceiling of nothing*), the same diff that broke the product would have broken the gate. **The second instance is in a different shape and that is the point: AP116's was a boolean we set, this one is an entity we declined to write, and the fix is identical — state what MUST be there, never what must not.** ⚠ And the one that was still hiding when this was found: `mintHandlerGrant` **stored** the grant's signature without **binding** it, so every grant we did write would fail §6.8's signature resolution — invisible because validation is skipped when the dispatcher has no local identity wired, which is every bare-fixture test context in this repo. The correct shape was already in the tree, in `handler_grant_remint.go`, with the reason in a comment. **A second writer of a shape that one site gets right is where the rule goes to die.** | D24, D19, D10 |
| AP119 | `workbench/mount_sweep.go`, from the day sweep shipped until 2026-11-04 — found while implementing arch's `DOMAIN-LOCAL-FILES` DRAFT 3 §8, by tracing the value instead of the rule | ⛔ **THE ONE ERROR A RECONCILIATION SWALLOWED WAS THE ONE THAT MEANS *THERE WAS NO EVIDENCE*, AND SWALLOWING IT TURNED A SAFETY TOOL INTO A DELETE-THE-FOLDER TOOL.** `SweepMount` unbinds a tree path whose file is absent from disk, and its doc comment said it *"uses the actual filesystem as authority — only removes tree entries whose path is provably absent from disk."* It then tolerated `fs.ErrNotExist` on the root walk (`walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist)`), so a root whose **directory** was absent — an unplugged drive, an unmounted share, a folder somebody renamed — produced an **empty disk set**, every path under it was "provably absent", and the whole folder was unbound in one pass with `err == nil`. In a shared folder an unbind propagates, so our disk problem deleted somebody else's file. Measured before the fix: three bindings in, three removals out, success reported. ⭐ **The rule: a destructive reconciliation needs POSITIVE evidence of the condition it acts on, and absence of evidence is not evidence.** The discriminator is that the missing-root error and the empty-directory result are the same value to a caller who only counts files — so the view has to be *obtained* (stat the root, carry every walk error out) rather than inferred from its contents. ⚠ And the tell that generalises past filesystems: **the swallowed case was the only one with an explicit exemption, and the exemption had a plausible reason** (a root that was never created yet). A deliberate `!errors.Is(err, X)` in a destructive path is where this lives; the question to ask of one is *"does X mean the thing I am about to act on, or does X mean I could not look?"* — the same `could not look is not nothing to see` distinction this charter already earned twice at the reporting layer (watcher absent/stopped/error, the three attribution states) and had never applied to an actor. | D24, D25, D19 |
| AP120 | `workbench/registry_differential_test.go::TestKernelCannotDecodeARustBinding` + `fetch/testdata/crossimpl-rust-federation/`, 2026-08-21 → 2026-11-04 (sixteen weeks) | ⭐ **A SELF-RETIRING TEST WHOSE EXIT CONDITION DEPENDS ON DATA THE TEST ITSELF OWNS CAN NEVER RETIRE.** The test pinned a real cross-implementation divergence and was written to retire itself, correctly and explicitly: *"If core-go starts resolving these bindings, the packet is answered: delete this test, restore full agreement assertions."* The divergence was then ruled (`EXTENSION-REGISTRY` §246, 2026-08-21, our reading) and the other implementation's emitter was fixed within days. **The test could not notice, because the bytes it measured were a FROZEN FIXTURE carrying the old form forever.** So it passed for sixteen weeks as a monument to a defect that no longer existed, and — the part that actually cost something — the **full agreement assertions it had displaced stayed switched off the whole time**, which were the only place in this tree where two independently-written resolvers were required to agree on bytes neither authored. The vacuity was *written in the test's own comment* by a later session and still could not fire. ⭐ **Rule: an exit condition must be checkable against something that MOVES.** A fixture with an upstream (a committed corpus, a release tag) moves; a frozen copy does not, and a copy of a *gitignored build artifact* cannot even be diffed to find out. Corollary earned the same day: **a frozen fixture with a TTL is a test that passes today and fails on a date nobody wrote down** — write the EXPIRY where a person scanning the tree sees it, not the cut date (the other is arithmetic somebody has to do, and nobody does it). | D19, D24, D27 |
| AP121 | `entitysdk/application.go::Requests.Validate` + `CatalogData.Validate`, from the exchange plane's first commit until 2026-11-04 — found implementing `APP-CONVENTION-APPLICATION` DRAFT 4 §6 | ⛔ **ENFORCING AN ENTRY-LEVEL CONVENTION RULE AT DECODE CONVERTS *HOLD AND SHOW* INTO *REJECT*, IN THE ONE SEAT WHOSE WHOLE CONTRIBUTION IS HOLDING WHAT IT CANNOT RUN.** §6's three sentences say nothing under `requests` refuses a release — an unknown key *"is never a reason to refuse the release"*, a request a host cannot read *"is not provided, never narrowed"*, and *"the unit dropped is the single entry"*. Our reader had four `400 invalid_release` checks there (mount mode, slot name, path-shaped `suggest`, missing media), so a well-formed release declaring one mount with an unreadable `mode` was rejected as **malformed** — `R4`'s own prohibition, performed by the host that exists to demonstrate `APP-4`. The same session found the sibling shape: our duplicate-`id` refusal was correct as a rule and **per-catalog**, so one bad row took down every other app a publisher listed. ⭐ **What makes this attractive rather than careless, and therefore worth a catalog row: the checks were REAL rules, a decoder is where shape checks normally go, and putting them there is what inverted the outcome.** Rule: **before enforcing a convention's rule, read what the convention says the UNIT of refusal is** — release, entry, or field — and if it is smaller than the artifact you are decoding, the check belongs in a reporting function (`Drops()` / `Provided()` / `UsableEntries()`) and not in `Validate`. Second tooth, because the intuitive repair is worse than the bug: **a mode you cannot read is never narrowed to one you can** — downgrading an unknown `mode` to `read` grants what the person was never asked for. | D24, D19, D10 |

| AP122 | `entitysdk/rendezvous.go` header + `RendezvousDepositTTL`, from the R-10 fold (arch `1302003`, 2026-08-20) until 2026-11-11 — twelve weeks, found by re-reading the spec to check somebody else's contract change rather than by anything failing | ⛔ **A FOLD WE ASKED FOR WAS CLOSED ON THE HALF THAT CARRIED OUR FINDINGS, AND THE HALF IT ADDED CONTAINED A RULE NAMING OUR OWN BACKEND.** The tracker row — *"Folded 2026-08-20. `EXTENSION-DISCOVERY` 1.0 → 1.1 carries all four of our build findings"* — was **true and verified**: §5.5.2 ruled against our `identity_hint` objection with a better reason than ours, §5.5.3 ruled for us in our words. The same commit added **§3.0.1 rule 5**: *"a candidate absent from the carrier's current observation is reaped immediately, with no local grace window … **No second grace window is applied on top of the carrier's**"*, with **`rendezvous` (§5.5) named as its first instance**. We report `TTL: 60s` ⇒ the substrate derives 120s of local grace ⇒ that is exactly the forbidden second window. Three things made it invisible at once, and the third is the one worth the row: the file's own re-derivation trigger (*"grep it when the fold lands"*) **could not fire from the tracker that knew the fold had landed**, so the code asserted *"no §5.5"* for twelve weeks while a document in the same tree said otherwise; a landed fold breaks no build; and the constant carried **prose arguing for the violation** (*"the grace window is only the backstop for a browse session that stopped observing"*) — a defensible engineering opinion sitting where a contradicted MUST should have been, which is D27 pointed at a spec. ⭐ **Rule: when a fold lands, diff the document BOTH ways** — what it carries of yours, and what it added that you never asked about — and **record the added half even when you cannot act on it.** Second tooth, earned the same hour: rule 5 is **not expressible** at the kernel (`discovery.Observation` = `{Key, TTL, Candidate}`, and `graceFor` maps every input to a positive window; the only route to zero also discards the stable key), so the honest disposition is the non-compliance written at the violating constant with the upstream ask beside it — **not the least-bad number chosen quietly.** | D28, D27, D19 |

| AP124 | `docs/outbox/ROUTING-2026-11-11-e-…` §2 (ask A-68) + `entitysdk/poc_delete_propagation_test.go`'s July header — 2026-11-12, found when architecture declined our ask and the kernel fixed the thing we had described as a rule | ⛔ **WE MEASURED ONE IMPLEMENTATION'S DEFECT AND ROUTED IT UPSTREAM AS THE SPECIFICATION'S MISSING SENTENCE.** Every observation was accurate: a delete committed by hand did not reach the other peer, the version's trie merely lacked the path, absence is not deletion, and the pull reported `fast_forward` either way. We measured it both ways, kept both arms, and offered the conclusion — *F-11's delete travels only through F-7's versions attachment* — as a sentence the convention was missing. **`EXTENSION-REVISION` §6.1 Amendment 2 already required the marker from auto-version *or an explicit `commit`*.** The kernel was skipping it; arch declined the framing (*"a kernel defect, not a spec gap"*), filed it, and it was fixed in a day. ⚠ **The same misreading had been sitting in this tree since July**, in a POC whose own note had promoted it from an observation to a *"designed disposition"* — so the second instance was not a new mistake but an old one we had been citing as evidence. ⭐ **Rule: MEASURING IS NOT READING.** A measurement says what an implementation does; only the spec says whether it should. **When a measurement implies a rule, quote the sentence it implies and verify that sentence exists** — and if the corpus contradicts you, you have found a defect in an implementation, not a hole in the spec. Second tooth: the arm we kept as a mutation check, asserting the behaviour we believed with *"if this changes, re-derive against F-11"* attached, **went red on the first run against the fixed kernel and printed its own next step.** A wrong conclusion became a one-run correction. Keep the falsifier, and write the re-derivation instruction into it. | D12, D19, D27 |
| AP125 | `entitysdk/store.go::Store.Put` + `entitysdk/workspace_state.go` (×6) + `entitysdk/register_handler.go` (×3) + `entitysdk/identity_bootstrap.go` (×3) — from each site's first commit until 2026-11-17, found answering architecture's store-contract review rather than by anything failing | ⛔⭐ **THE ERROR CHANNEL EXISTED, AND THE ONE CALL SITE WITH A PERSON AT THE END OF IT THREW THE VALUE AWAY — SO THE SHELL SAID `markdown saved` FOR A DOCUMENT THAT NEVER BOUND.** `Store.Put` checked `content.Put` and then called `s.locationIndex.Set(path, h)` as a bare statement, returning `(h, nil)`. **core-go's `Set` returns an error** — unlike `entity-core-rust`'s, which returns `()` and is the defect *they* filed against themselves the same week — so this was not a missing channel, it was a discarded value. Measured both layers before claiming either: `Store.Put` returns `(ecf-sha256:2581895593f9a187…, nil)` under a failing bind, and `MarkdownViewModel.Save()` returns `nil`, one line from `console/markdown_view.go:153`'s `markdown saved: %s`. The body *is* in the content store; the document is not at its path; the next read shows the previous version. **Six more sites discarded `Put`'s own error on top** (`workspace_state.go`: a person's layout, selection, active screen, aliases and settings — two layers of silence), and **six more existed that a hand grep did not find** and the gate did: `register_handler.go`'s three binds sit inside a **compensator sequence where every `cs.Put` is checked with a rollback and the three `li.Set`s that can actually fail are not**, and `identity_bootstrap.go`'s three mean a peer can come up believing its own identity, quorum and signatures are bound when none of them are. ⭐ **Three things make this a row rather than a sloppy-call-site sweep.** (1) **We already held the rule, twice** — AP33 (a decode is not an absence) and AP119 (*could not look is not nothing to see*, destructive) — and **both times we fixed the call site and left the signature alone**, which is the whole reason there was a third domain to find. That promoted **D29**. (2) **The distinguishing question is not *is the error handled* but *can this function say no at all*** — `Store.Get` has the same defect and **cannot** be fixed here, because core-go's `ContentStore.Get` is `(entity.Entity, bool)`; wrapping it locally would put the kernel's state above the store, which is the exact shape (`applied-but-not-saved`) another seat spent a week deleting. The honest disposition is the route-upstream plus a named workaround with an expiry, not a local repair. (3) ⚠ **The fix needed the contract to tell us which error was which.** core-go's `Set` returns `ErrEventBufferFull`/`ErrShuttingDown` **after** the binding commits, on the same channel as a storage failure, so a blanket refusal would have answered *not written* for a write every reader can see — the one shape the ecosystem's store contract forbids. **The dividing line is the commit** (arch `ANALYSIS-2026-11-17-c` §2), and `bindingCommitted()` names the sentinels with the staleness risk written at it. *A workaround that copies another tree's sentinel set says so at the copy.* | D29, D19, D24 |
| AP123 | `Makefile::reachability` (the D23 noun arm) — 2026-11-11, found by mutation-checking a gate we had just widened, not by anything failing | ⛔ **A GATE WHOSE POSITIVE CAN BE PRODUCED BY A SENTENCE IS A GATE ON DOCUMENTATION.** The noun arm's one-hop fallback asks *“is this workbench noun reached from a SECOND non-test file”* and grepped each file whole — so a `[WriteFilesFile]` in **another file's doc comment** satisfied it. Measured, in the direction that matters: with all three of the new `files/`-plane calls renamed out of `shellcmd/`, `make reachability` printed **`ok` at the same subject count**, because two doc references stood in for the surface that had just been removed — i.e. the gate reported a model as shipped on the strength of prose describing it. The companion half, found in the same minute: the arm's verb vocabulary was `Create|List|Load|Save|Remove`, so `WriteFilesFile`, `DeleteFilesFile`, `EnableFilesFolderVersions` and `PullFilesFolder` were **outside the corpus entirely** — 32 subjects, clean, and nothing had looked at the four newest models in the tree (AP110's tooth, in the same gate, one release after it was written there). ⭐ **Rule: a reachability or consumption gate must match on CODE, and a mutation that removes the surface must turn it red before you believe a clean run.** Strip whole-line comments, and widen the verb set when a model arrives with a new verb — a vocabulary is a corpus. Second tooth: this gate's own header already warned that *“a clean scan of the wrong corpus is byte-identical to a clean one”* and carried a FLOOR against measuring nothing, and **neither protected it**: the floor counts subjects, and the subjects it counted were real. A floor proves the corpus is non-empty, never that it is the right corpus. | D23, D19, D27 |
| AP126 | `workbench/blob_resolve.go::Handle` + its mount map, and `workbench/notification_ingest.go::Handle` — from the handler's first commit until 2026-11-19, found while discharging an unrelated tracker row (`A-D6-4`) rather than by anything failing | ⛔⭐ **A GRANT ANSWERS *MAY YOU CALL ME*. IT NEVER ANSWERS *WHAT MAY YOU SAY* — AND THE HANDLER THAT ROUTES ON ITS PAYLOAD IS THE ONLY PLACE THAT CAN TELL THE DIFFERENCE.** The file-delivery handler read the **source peer-id and the path out of the notification**, which the *delivering* peer composes, and matched its mount map on the **prefix alone**. Every peer whose folder this one has accepted holds exactly one grant, `workbench/blob-resolve:receive`, and that grant was enough to name **another peer's folder prefix** and have its own bytes written into that folder's directory, or a deletion applied to a file in it. ⚠ **The capability layer was correct throughout** — it authorized the call, which is all a capability is for — so nothing in the grant set, the delivery token or the kernel's checks could have caught this, and no test did: every arm delivered from the peer whose folder it was. ⭐ **Two halves close it and NEITHER IS SUFFICIENT ALONE**, which is the part that generalizes: putting the peer in the routing key stops a sender claiming *another's* id, and requiring the notification's source to BE the delivering peer stops a sender claiming *its own* id against someone else's prefix. A fix that felt complete after one half would have left a working exploit. The exception is named rather than implied (`hctx.Author == hctx.LocalPeerID`, the backfill's own synthesized notification) and an **empty** author is refused rather than read as local. ⭐ **And the value was in hand the whole time**: `SyncBindingData.RemotePeerID` is persisted and `RestoreSyncBindings` was dropping it one line later — the defect was not missing information, it was discarded information, which is AP125's shape in the authorization domain rather than the storage one. Sibling site found by looking for the shape rather than the symptom: `notification_ingest.go` routes the same way and is only unreachable because nothing we write grants it (`OpenAccessGrants` and a `default` policy row both would), so it is refused for a *stated* reason now instead of an accidental one. | D29, D19, D24 |
| AP127 | `entitysdk/role.go::Delegate` — 2026-11-12 06:07 to 2026-11-19, seven days, found while investigating a DIFFERENT red that was pointing at the wrong rule | ⛔ **ADAPTING TO AN UNFOLDED DRAFT LEAVES A BREAK THAT COMPILES.** We adopted ROLE DRAFT 2, under which `RoleDelegateRequestData` had dropped `context` and `role` (the handler read them from the assignment path instead), and removed both fields from our request. **Architecture declined the draft and `entity-core-go` reverted it at 10:23 the same morning** — their revert *"-A and ROLE DRAFT 2 come out; the core is 0.8.3.33"*, of which it says *"neither was folded"*. The kernel's struct got its fields back; **our struct literal without them went on compiling**, and every `Delegate` call was refused `400 invalid_delegate_request: context is required` for a week. ⭐ **The only red in the tree was an arm asserting the draft's new RULE** (`…MintsNothing`, RD-SELF) — so the sweep pointed at a *test to re-point* and not at the *op that was broken*, and `entitysdk` had no `Delegate` arm at all. ⇒ **when you build against a draft, the arm that matters exercises the OPERATION, not the draft's new rule; and when a draft is withdrawn, grep for what you REMOVED** — a compiler cannot see a field you stopped sending. Second tooth: the fix is three lines and the diagnosis took reading the kernel's handler, because `400 context is required` reads as a caller error in the *caller's* data rather than as a protocol shape that moved underneath us. | D28, D19 |
| AP128 | `shellboot/flow_e2e_test.go::TestFlow_ShareAloneDeliversNothing` — written as a control arm, green from then until 2026-11-19 for the wrong reason, found when the mechanism it was controlling for started working | ⛔ **A CONTROL ARM CAN PASS BECAUSE THE THING IT CONTROLS FOR IS BROKEN, AND THAT IS INDISTINGUISHABLE FROM PASSING CORRECTLY.** The arm asserted *a sync without `accept` delivers nothing*, and its premise was that `accept` supplies a receiver-side half. It was green because **cross-peer delivery was broken for as long as the code existed** (`docs/STATUS.md` §73). When delivery was fixed the arm went red, and the ruling was that **its premise had been wrong, not the new behaviour**: a subscriber's own `Sync` mints a delivery token whose grantee is the publisher on the subscriber's own handler, and `EXTENSION-SUBSCRIPTION` §1.2 makes that the receiver-side authorization by construction. ⭐ **The reusable test is not *is this test green* but *could this test be green for a reason other than the one it names*** — a negative arm over a multi-step mechanism must be paired with a positive arm over the same mechanism, or it is measuring the mechanism's existence rather than the property. The replacement pair does that: the control is now *a share nobody acted on* (and asserts the offer IS visible, so it cannot pass on a share that never happened), beside `TestFlow_SyncWithoutAcceptStillDelivers`, which pins the new truth with the receiver policy row asserted **absent** so it cannot be measuring `accept` by another name. ⚠ **And the ruling kept the grant**: `accept`'s policy row is the operator-visible standing authorization that `access` lists, which a delivery token in the capability tree is not — *redundant for the mechanism* is not *redundant for the person*. | D19, D23, D27 |
| AP129 | `shellcmd/cmd_revision_follow.go::installFollowChain` — from the chain's first commit until 2026-11-21, plus two `entitysdk` tests red for a day, all three found in one session while fixing what looked like three unrelated bugs | ⛔⭐ **A GRANT FOR AN OPERATION IS NOT A GRANT OF WHAT THAT OPERATION READS — AND WHEN THE READ IS IN ANOTHER EXTENSION'S FRAME, THE REFUSAL NAMES NEITHER.** Every REVISION operation that takes a version, snapshot or base admits it through `principalMayGet`, which is a **`system/tree` `get`** (`../entity-core-go/ext/revision/admit.go`), and `newPathReader` applies the same check **per leaf** to decide what is served. So a cross-peer capability naming `{system/revision: fetch-diff}` — the obvious grant, the one the operation's own name asks for — passes `check_caller_path` and then fails the admission of everything it names. `installFollowChain` minted exactly that, on `*`, and `revision follow` answered **404 `base_not_found` on every advance of a followed prefix**, forwarded by the chain's `tree:merge` as a 400 into a `chain-error-lost` marker nobody watches. ⚠ **The second failure mode is a 200 and the refusal recommends it**: `base_not_found`'s message says *"caller may retry with base unset (full closure)"*, and with the base unset the same short grant answers **200 with the envelope's `included` emptied leaf by leaf** — a follower mirrors nothing and every surface reports healthy. ⭐ **Three sites, one sentence, and all three read as their own bug**: the shipped follow chain, `TestTreeFollowSinceWiring_RevisionFetchDiff`, `TestContinuationMergeMode_MultiFieldFlatAssembly`. The generalisation is AP126's, one layer out: *the capability layer was correct throughout* — what was wrong was a belief about which handler's grant a composed operation consumes. ⇒ **When you write a grant for an operation, read the handler's admission path and list every frame it checks in, then grant each.** And a grant set written against a kernel that did not yet check reads as correct forever: ours was correct the day it was written. | D19, D24, D29 |
| AP130 | every assertion in this tree that printed a status or an entity TYPE and discarded the `system/protocol/error` beside it — two in `entitysdk`, each costing about a day, 2026-11-21 | ⛔ **A STATUS IS NOT A DIAGNOSIS, AND THE KERNEL ALREADY WROTE ONE.** `subscribe: status=500` and `delivery wraps unexpected type: system/protocol/error` were the entire output of two reds; both had the error entity **in hand**, carrying the code and the sentence naming the cause. One of them carried into a handoff as *"probably a stale rig — unverified, and that claim needs checking before it is believed"*; rendering the refusal answered it in one run (`500: subscribe: no caller capability in the request context`) and the other in the next (`version_not_found: base version not found`). **Both were fixed the same hour the message was readable.** ⇒ **Assert on the status; REPORT the refusal.** The cost is a four-line helper, and the thing it buys is that a failing run is the finding rather than the start of an investigation into kernel source. ⚠ Note which way the error pointed: in both cases the refusal named a cause **in our own call**, so the day lost was spent suspecting the substrate. | D19, D27 |

| AP131 | `shellboot/mount_byte_road_largefile_test.go` as first written, plus every delivery fixture in this tree since the first one — found 2026-11-22, within an hour, in two different shapes | ⛔⭐ **A FIXTURE'S PROPERTIES ARE UNSTATED CLAIMS ABOUT WHAT THE SUITE COVERS, AND BOTH OF TODAY'S WERE FALSE.** (1) **Size.** `local/files:read` carries a file's chunks inline when it is ≤ 64 KiB (`EXTENSION-CONTENT` §4.3), and every fixture file in this repository is a line of text — so when the mount byte road landed, **21 red suites went green with hop 2 (`get-request`) never dispatching once.** The tell was in the green: `policy_probe_test.go` hand-copies the sender grant set, its own header says a drift from the product *is* the finding, and it passed with no `get-request` in it. *A grant never exercised and a grant not needed look identical from a test table.* (2) **Name.** The arm written to fix (1) used `big.bin`; `*.bin` is in `shellcmd.defaultMountExclude`, which every mount applies by default and correctly. So the sender's watcher never bound the file, nothing was ever fetched, and **the NEGATIVE arm passed for a reason with no connection to the grant it named.** It was the positive arm failing that exposed it — a negative arm alone would have read as a boundary holding, forever. ⭐ **Same family as the wildcard rule** (`-20-c`, ratified at the check-set level by architecture in `-21-s` §5 with a second instance from core-go's relay rig): a wildcard grant deletes the authorization stage, a uniform size deletes a protocol leg, an excluded name deletes the subject. **Three shapes, one sentence, no overlap in mechanism** — which is what promoted **D30**. ⇒ **Name the property of your fixture that would make the arm vacuous, and vary it.** | D30, D19, D23 |
| AP132 | `fetch/consume.go::leafAt`'s doc comment (2026-09 → 2026-11-22) and `shellboot/share_scope_probe_test.go`'s header (2026-11-03 → 2026-11-22) — two files, same shape, found in the same session as each other | ⛔⭐ **A JUDGEMENT ABOUT ANOTHER TREE IS A DATED OBSERVATION, AND BOTH OF THESE WERE FILED AS PROPERTIES OF OURS.** (1) `leafAt` resolved a tree leaf in **two hops** — path → hash, then hash → body — and its comment argued the choice explicitly and well: *"[Consumer.Blob] is the only door into the content store … Two leaves are resolved per navigation, so the cost is two dispatches; the alternative costs a trust argument."* The stake was right and **the price was a fact about core-go**: once they implemented `EXTENSION-CONTENT` §6.4.1's namespace consult, the by-hash hop for a signature at V7 §3.5's `system/signature/{hex}` — not a content namespace, therefore bound nowhere — stopped costing a round trip and started costing **the whole road**, 26 `publish` failures deep, with the entity sitting in the first response every time. (2) The share-scope probe's header said `local/files:get-request` was a road *"which core-go does not implement either"*, so *"both roads are blocked"* — **written nine days AFTER they shipped it** (`f1b94788`), in a commit citing our own packet as what asked for it. Nothing here called it for two weeks. ⇒ **A trade-off's cheap side and a sibling's gap are both dated. Write the date and the tree, or write the test that fails when it changes** — and when a trade-off's price is *"only a round trip"*, the thing to re-check on a substrate move is the trade-off, not just the code. ⭐ Both were corrected **in place rather than deleted**, because in each case what the paragraph got wrong is the useful part. | D28, D12, D19 |
| AP133 | `entitysdk`'s extension wiring — **from this SDK's first commit until 2026-11-23**, found in one run by the first test that dispatched the operation | ⛔⭐ **AN UNREGISTERED HANDLER IS INDISTINGUISHABLE FROM A WORKING ONE, AND THREE CORRECT MECHANISMS KEPT IT THAT WAY FOR THE LIFETIME OF THE SDK.** `ext/capability` was never wired, so `system/capability`'s `request` / `delegate` / `revoke` / `configure` answered **`404 no handler for path`** on every peer this repo has ever built — including every shipped binary. The consequence was a failed **MUST**: `APP-CONVENTION-SHARE` §3.1 makes a complete withdrawal *the policy write **plus** a revoke*, and step 2 had nowhere to dispatch, so `unshare` ended nobody's access. ⭐ **Why nothing complained, and each reason is correct behaviour:** (1) **the connect-time grant filter DROPS a policy entry naming a handler the peer does not register** — specified, and right — so an unregistered handler does not even produce a rejected grant, and no grant of ours ever named it; (2) **the half of the capability surface we used daily needed no handler** — we write `system/capability/policy/{peer}` as a tree write, so the policy road never went near it; (3) **the missing operation had no test, because the feature that needed it was the one not built** — the gap and the gap's gate arrive together. ⇒ **A capability surface that is never dispatched to is indistinguishable from one that works, right up to the first caller who needs it.** We were a tier *below* the advertised-but-unregistered state arch's ruling named: **unadvertised and unregistered produces no complaint at all.** ⚠ Note where the authority was the whole time — `core/capability/issued.go` and the `revoke` handler are both in the kernel we pin, and core-go's own reference peer has wired it since that ruling. **We were not blocked on anybody; we had not dialled the number.** | D23, D19, D29 |
| AP134 | `shellcmd/share_op.go::UnshareOutcome.Caveat` as a CONSTANT (2026-09 → 2026-11-23), printed verbatim by the shell, the console and the Avalonia share panel | ⛔⭐ **AN HONEST SENTENCE ABOUT A MECHANISM IS THE MOST DURABLE POSSIBLE COVER FOR A MISSING ONE.** The caveat read: *"the grant is removed from the policy table, so the NEXT handshake will not carry it; a connection that already holds it keeps it until it is re-established."* **Every clause is true**, it was carried as a typed field precisely so no renderer could paraphrase it away, and it describes the exact behaviour of the code beneath it. It is also a **bound nobody holds**: a token with no `expires_at` is never forced to end, so *"until it is re-established"* means *until the member chooses*, which is never. The proposal that closed it is blunt about what the sentence was doing — *"leaving a lever that exists unpulled is the defect. A sentence explaining it does not fix it."* ⭐ **The shape generalises past this verb**: a surface reports the step it CAN perform, and a well-written caveat about the step it cannot makes the gap look like a considered design boundary. The more carefully the caveat is worded, the longer it survives review — ours survived a GUI panel, a bridge DTO, a C# test fixture that **asserted its first six words**, and three sessions of a tracker row saying the build was *"not started, not blocked."* ⇒ **When a caveat explains why a surface cannot do what its name says, read it as a defect report against the substrate and go and check whether the lever exists.** Ours was in the kernel we pin (AP133). The fixture is the tell: a test that pins the wording of a limitation is a test that will pass forever after the limitation is removed. | D19, D23, D27 |
| AP135 | the 2026-11-22 `make gui-build` diagnosis, carried for three sessions in `AGENTS.md`'s memory and in a handoff's sequenced backlog; overturned 2026-11-23 in `76badce` | ⛔⭐ **A DIFFERENTIAL ONLY RULES SOMETHING OUT IF THE CONTROL ARM WAS CONFIRMED GREEN, AND THIS ONE'S WAS NEVER CHECKED.** The repro read *"four lines pass; add the two cache mounts to that same RUN and it fails"*, and concluded **the cache mounts are the only remaining difference**. Re-run with the artifact asserted, **the no-mounts arm fails too** — so the mounts were never the variable. What made the two arms *look* different is the instrument: the `go build` was piped to `head`, so the control arm died of **SIGPIPE at exit 141** rather than 1, and a different exit code with truncated output reads as a different outcome. The real cause — fedora's unpinned `golang` floating to 1.26.11 — was **written down in the same note and explicitly ruled out**, on a 1.26 trial that was never in workspace mode. ⭐ **The cost compounds in a direction worth naming:** the false conclusion did not merely fail to fix it, it **redirected every listed next step at podman** (`sharing=locked`, `id=`, "has buildah moved on this host"), and it manufactured a second false finding on the way — the 350 MB in `/var/tmp/buildah-cache-1000/` was read as a corrupt cache, when those are complete, correct extractions of exactly the modules the error names, downloaded by go while resolving candidates for the `go get` it was about to suggest. ⇒ **"A differs from B" is not "B is fine." A control arm asserts its ARTIFACT exists — `ls` the `.so`, test the exit code — never that the output merely differed.** And never pipe the command under test into `head` when the exit status is the measurement. | D24, D27 |
| AP136 | `avalonia/Containerfile`'s `dnf install golang`, from the file's first commit until `76badce` (2026-11-23) | ⛔ **A PIN THAT EVERY BUILD PATH BUT ONE HONOURS IS NOT A PIN, AND THE ONE THAT DOESN'T IS WHERE THE DRIFT LANDS.** This repo states its Go version in three places and enforced it in two: the root `Makefile` runs the pinned `golang:1.25-bookworm` with `GOTOOLCHAIN=local`, native work gets `GOTOOLCHAIN ?= go1.25.1` — and the avalonia builder installed an **unversioned distro package**, which floated 1.25.x → **1.26.11** and stopped compiling the tree. ⭐ **The tell was recorded and dismissed in the same sentence**: the memory note read *"fedora:43's `golang` has floated to 1.26.11 while this repo pins 1.25.1"* and then listed the Go version among the things **ruled out**. An observed drift of a value you call pinned is a finding, not a parenthesis. ⇒ **Enforce a pin at every build path or it is documentation.** The fix is `toolchain.mk` as the single committed source plus an `ARG` with **no default** — a default would be a second copy that drifts silently, where an absent one refuses with the cause named. Corollary worth keeping: **honouring the pin is also the better supply chain**, because GOTOOLCHAIN fetches through GOPROXY and verifies against the Go checksum database, and `dnf install golang` trusts today's mirror and records nothing about what it got. | D19, D27 |
| AP137 | `fetch/testdata/crossimpl-rust-federation`'s deletion, `d0a1604` (2026-11-06) on a 2026-11-04 finding; the thirteen reds it caused were first seen 2026-11-23 and fixed in `6eeef6f` | ⛔⭐ **"ZERO REFERENCES" WAS MEASURED IN ONE LANGUAGE OF A POLYGLOT TREE, AND THE DELETION IT AUTHORISED BROKE THIRTEEN TESTS IN THE OTHER.** The handoff states it plainly — *"the old 197-file directory is still in the tree with **zero references** — every consumer points at `crossimpl-rust-registry-federation` now"* — and it was true of every **Go** consumer and false of **three C# ones**, each carrying its own private `FixtureRoot()` naming the old path. ⭐ **Two independent failures of visibility had to coincide, and that is the part to learn:** the sweep could not see the C# consumers, and `make gui-build` broke across the same window, so the suite that would have screamed **compiled nowhere for seventeen days**. A green tree and an unrunnable suite are the same colour. ⚠ The repo-level rule already existed and names this exactly — AGENTS-STANDARD's *"prove a negative before you claim it … run an exhaustive named search"* — so what failed was scoping the search to the language the deleter was thinking in. ⇒ **A reference sweep in this tree is Go AND C# AND the shell scripts AND the Makefiles, or it is not a sweep.** Grep by the string, not by `--include`. Second lesson, same row: the three copies of that helper are why one rename became three stale paths, and the file they belonged in (`FixtureOrigin`) already carried the extraction rationale in its own header. | D24, D16 |
| AP138 | `shellcmd`'s `TestInstallRevisionMirrorChain_DeliversIntoPublisherNamespace`, red from the day it was written until 2026-11-25 (`G-25b-2`), and carried for weeks on `TRACKER-entity-core-go.md` row 23 as the fourth member of a suspected kernel defect | ⛔⭐ **A RED ADOPTED INTO A COHORT'S SHARED EXPLANATION STOPS BEING INVESTIGATED, AND THE COHORT'S STORY ONLY HAS TO BE PLAUSIBLE — NOT TRUE OF THIS ONE.** Three `entitysdk` reds shared a measured mechanism (`ext/continuation` declaring neither `InternalScope` nor `MaxScope`, so a continuation's remote target is denied whatever the operation). This test — a continuation chain delivering nothing — was grouped with them as *consistent, not established*, and the honesty of that hedge is exactly what let it sit: it was filed as **upstream, held under a release freeze**, so no session owned it. **It was ours, and the cause was two missing lines in the fixture:** the test installed the mirror chain and never bootstrapped it, which no caller does. The chain injects `base=$notification.previous_hash`, so each delta is a **diff** that omits leaves unchanged in that window while its snapshot trie still **binds** them; under a caller capability the merge admits such a leaf only when it is already bound at the target (A-67 DRAFT 3 §1), and the bootstrap is what binds it. Measured, two arms differing **only** in the bootstrap: **0 entries + a 403 on the unchanged leaf, versus 2 entries + 0 markers.** ⭐ **The tell, and it is what makes this cheap to catch next time: an empty mirror is the SAME OBSERVATION whether a capability was denied or a bootstrap never ran** — so the cohort's story could never have been discriminating evidence, however well it was measured elsewhere. This is AP78's *a derivation is not evidence* in the shape of a **diagnosis** rather than a number, and AP55's *three individually reasonable steps* with the steps supplied by somebody else's finding. **The rule: before adopting a cohort explanation for your red, run the one-variable falsifier in YOUR OWN setup** — vary one thing you control, keep everything else identical, and make the two arms permanent so they cannot drift back into agreement. It cost twenty minutes once the evidence existed. ⚠ **And the second lesson is about who pays for an observability gap.** This was undiagnosable until core-go's `on_error` build made the refusal carry a **message** — for weeks the row's entire output was *"0 entries, and NO chain-error marker was bound"*, because a continuation step that sets `OnError` recorded nothing when its own forward dispatch was refused. A 403 carrying only a status and a code would still have left us stuck. ⇒ *When a red is blocked on a missing instrument, say which FIELD is missing, not that logging is poor* — the specific ask is what gets built, and the gap that hides your bug is as likely to be hiding your own fixture's as a sibling's. | D25, D24, D19, D10 |
| AP139 | `workbench/mount_byte_road.go`'s `localBlobClosure`, from the day it was written until `c467b51` (2026-11-26); found by reading `entity-browser-rust`'s review of **their own** loop (their `-26-a` ③) | ⛔⭐ **A COMMENT THAT STATES A PROPERTY IS NOT EVIDENCE THAT THE CODE BELOW IT HAS THAT PROPERTY — AND WE QUOTED OUR OWN COMMENT TO A COUNTERPART AS A MEASUREMENT.** `entity-browser-rust` routed five defects in their own sync loop rather than accept arch writing its shape into `APP-CONVENTION-FILES` A10-1 (*"two hosts running one shape is a convention, not proof"*). Their ③ was *every run re-reads every held byte*. We wrote **"not ours"** into `TRACKER-entity-browser-rust.md` on the strength of our function's header, which says it *"reports whether the blob AND every chunk it commits to are already in the local store"* — directly above a loop calling **`cs.Get(c)`** per chunk. `Get` **returns the entity**; `store.ContentStore` has **`Has`**. So our sweep read every held byte of every kept file, which is their ③ exactly and is what A10-1's presence SHOULD forbids (*"decided from the store's presence of each hash, never by reading bytes it holds"*). ⚠ **Why no gate could see it:** `MemoryContentStore.Get` and `.Has` are indistinguishable in cost, and every unit arm uses the memory store — the defect is **only** observable on a disk-backed one, i.e. only in the configuration a person runs. ⇒ Two rules. **(a)** A negative claim about our own tree is a **search over the code**, never a read of the prose beside it — this is D20's sixth payout pointed at a comment instead of at an absence. **(b)** ⭐ **A counterpart's adversarial review of THEIR OWN code is a question about OURS, and it is the cheapest review we get** — we already carried *when a counterpart tells you what landed in your tree, measure it in your tree*, and the direction we had not written is that their self-criticism is the same instrument aimed elsewhere. Read every defect a sibling self-reports against our own road before answering, and answer from the code. | D20, D12, D24 |
| AP140 | avoided rather than paid for, 2026-11-26: the obvious implementation of arch's `A-26f-3` (*"`share` issues `FolderFollowerGrants`"*), read against `shellcmd/reconcile.go` before being written | ⚠⭐ **AN UPSTREAM ASK PHRASED AS A ONE-LINE SUBSTITUTION CAN BE UNIMPLEMENTABLE AS WRITTEN, AND THE SECOND ROAD'S ID SPACE IS WHERE TO LOOK.** Two independent reasons, both measured, neither visible from the ask: **(i)** `FolderData`'s id is `FolderID(owner, root)` = `SyncBindingKey(…)`, derived from a **disk root** — the mirror road's space — while a FILES folder id is F-1's **opaque** segment. Substituting the grant builder in our derivation emits `files/{mirror-road-id}/*`: a well-formed, correctly-scoped grant over a prefix **nothing is bound at**, which serves nothing, refuses nothing, and reports success at every layer. **(ii)** A peer's access-policy row here is **DERIVED and never authored** — `desiredGrantsByPeer` recomputes it whole and the reconciler writes it on a timer, on connect and at boot — so writing the grants at the verb has them **erased within one pass**. That second half is **AP68 in a new shape**, and AP68 was paid for on the mirror road when the second of two share verbs revoked the first. ⇒ **Two rules. (a)** When an upstream ask names one of our functions, open the **call site** before the function: *who computes this, and does anything recompute it?* **(b)** Build the additive half, route the product change as an explicit ask (`W-26b-5`), and **do not infer a retirement** — *"retires it from the share path"* in a packet is not authority to delete a road people use. The guard that makes (ii) permanent is `TestFilesShareAndMirrorShareCoexistInOneRow`, which asserts one peer's single row carries both roads. | D24, D19, D16 |
| AP141 | `workbench/files_byte_fetch.go`'s per-file bound, 2026-11-27, in the first cut of the code that added it; caught the same hour by `TestFetchFolderBytes_AHashTheHolderCannotServeIsNotAFault` — an arm written months earlier for an unrelated rule | ⚠ **A CONTEXT CREATED TO BOUND SOMETHING MUST BE READ BEFORE IT IS CANCELLED, AND `defer`-SHAPED HABIT PUTS THE READ ON THE WRONG SIDE.** The bound was `fileCtx, cancel := context.WithTimeout(ctx, perFile)`, the call, `cancel()`, and then `case fileCtx.Err() != nil:` to decide *did my deadline fire*. After `cancel()` that error is `context.Canceled` **for every file, timed out or not**, so the branch matched always: a holder's honest `missing` answer, a `403`, a `404` and a real timeout all came back as *we gave up on this file*. ⭐ **Three statuses collapsed into one and the collapse was invisible in the success path**, which is why the arm that caught it was testing something else entirely — A5-1 item 2's *a hash the holder cannot serve is not a fault*. ⇒ **Capture the predicate into a variable at the point the call returns** (`fileDeadlineHit := fileCtx.Err() != nil`), then cancel. More generally: a cancel is a **write** to the thing you are about to interrogate, and the ordinary `defer cancel()` idiom hides that by putting the write after every read — which is correct exactly until you want one of the reads to be about the context itself. | D24, D29 |
| AP142 | `workbench/files_byte_handler_budget_test.go`'s `TestFilesGetResponseMirrorsKernelShape`, written 2026-11-26 as the deletion signal for a deliberate two-day mirror type, green on the day it was supposed to fail | ⛔⭐ **A TRIPWIRE MUST BE DRIVEN BY THE STATE IT IS WAITING FOR, NOT THE STATE IT IS WAITING TO LEAVE.** `FilesGetResponseData` mirrored the kernel's content-response with D-1's `deferred` and D-5's `too_large` while no kernel had them, and was documented as *"deleted the day core-go lands the fields"*, with this test as the alarm. core-go landed them (K1 step 2); **the test stayed green**, because it compared the two types' encodings with only `found` and `missing` set — and both new fields are `omitempty`. **The kernel's own doc states the property that defeated it** (*"an empty one encodes byte-identically"*), which is the same property that made the mirror safe to ship: the safety argument and the alarm's blind spot were one fact, and nobody noticed because they were written a paragraph apart. The obsolete mirror was found by reading core-go's `types/content.go`, not by the instrument built to find it. ⇒ **Write the alarm's witness in the post-condition's own terms** — ours now encodes with both fields **set** and round-trips them (`TestKernelResponseCarriesTheTwoBudgetFields`), so it also fails if a kernel ever drops them. ⚠ **Second instance of a control of ours reading clean while switched off**, the first being `CANONICAL-DOCS.toml`'s `kind` vocabulary silently ignoring an unknown value. Two shapes, one class: *a check whose green is compatible with the thing it watches for.* A third instance promotes this to a discipline about where a gate's witness comes from. | D24, D10, D9 |
| AP150 | `workbench/files_folder_disk.go`'s `MirrorFolderToDisk`, from the prototype's first commit (2026-11-28) until the same day; found by typing the verb the way a person would reach it first — before mounting anything | ⛔ **A CONDITION ABOUT THE WHOLE RUN, REPORTED ONCE PER ITEM, STATES THE SYMPTOM N TIMES AND THE CAUSE NEVER.** `folder mirror` on an unmounted folder dispatched one `local/files:write` per file, got `404 no_root_mapping` for each, and rendered *"0 of 3 file(s) written to disk, 3 REFUSED"* over three identical refusals each naming a full tree path. Every line was true and every line was the same line. At 200 files it is 200 of them, and the person's actual question — ***is this folder mounted?*** — is answered nowhere on the screen, by a verb whose whole purpose is to need a mount. ⇒ **Two rules.** **(a)** ⭐ **A root mapping covers a PREFIX, so the first refusal is the answer for every file in the folder: stop, and say it once.** The general form is *when a per-item loop's refusal is a property of the loop's subject rather than of the item, the loop is the wrong reporting granularity* — and the tell is cheap to look for, because the refusals are **identical**. **(b)** ⚠ **The loop could not have asked the question even if it had wanted to**: the per-file result carried a human `Reason` and no machine `Code`, and *"is this refusal about the folder?"* cannot be asked of prose. D29's shape, one level out — the channel existed for the person and not for the caller. Fixed with `FolderDiskWrite.Code` off `entitysdk.CodeOf` (dispatch-error road) and the error body (4xx road), a run-level `NotMounted`, and one kept refusal **with its full kernel reason** — a cause summarized away cannot be routed. The verb now names the remedy (`mount`) rather than the kernel's code. Gate: `TestMirrorOnAnUnmountedFolderSaysSoOnceAndNotPerFile`, whose pre-fix behaviour (three identical 404s) is recorded in its header. ⚠ **Not a rendering bug**: the same verb's trailing prose was still pointing the person at a prefix-form mismatch core-go had fixed hours earlier, so the one sentence that tried to explain the cause named a cause that no longer existed. | D29, D27 |
| AP148 | `shellcmd/cmd_folder.go`'s `cmdFolderUnshare`, from the day the verb was written until 2026-11-28; found while building a gate for somebody else's question | ⛔⭐ **A WITHDRAWAL THAT REMOVES THE DECLARATION AND NOTHING ELSE REVOKES NOTHING, AND EVERY SENTENCE IT PRINTS IS TRUE.** `folder unshare` removed the files-plane share record and then called **`ApplyDeclaredPolicy`** — the *share* path's helper, which deliberately does **not** remove a policy row (*"withdrawing access is an operator's decision to make (`unshare`, via WithdrawDeclaredPolicy), and a verb that half-failed must not take it as a side effect"*). So when the unshared folder was the last thing declared for that peer, `declaredGrantsFor` returned the empty set, the empty set is the one input that helper treats as *change nothing*, **the row survived with every folder grant in it**, and **no token was ever revoked**: both halves of `APP-CONVENTION-SHARE` §3.1 Am. 1's two-step MUST were missing on the newer of the two roads while the LOCAL-FILES mirror (`Unshare`) had done them correctly since the rule landed. ⇒ **Three rules.** **(a)** ⭐ **A helper whose doc comment names the OTHER caller's verb is a helper you are probably calling wrongly** — the right function's name was inside the sentence explaining why the one we called would not do what we needed, and no reviewer reads a helper's rationale while scanning a call. **(b)** *Declaration* and *authority* are two artifacts and a verb that touches one must say which: every line this verb printed was about the declaration, which really had gone, so no surface was lying and no gate was red. **(c)** ⚠ **It was found by a fixture that would not cooperate** — a test written to answer `BW-28d-1` could not get a revoke to land, and the diagnostic (print the policy row) is what named it. A measurement whose SETUP keeps failing is evidence about the product, not an obstacle to the measurement. Gate: `shellcmd/cmd_folder_revoked_watch_test.go`, whose own precondition arm fails if a withdrawal stops revoking. | D29, D30, D23 |
| AP149 | `shellcmd/cmd_folder.go`'s peer resolution, from the day the folder verbs were written until 2026-11-28; found by `entity-browser-rust` running the one topology our harnesses never ran (`BW-28d-2`) | ⛔⭐ **EVERY GREEN CROSS-IMPLEMENTATION RUN HAD BOTH SIDES DIALLING, AND THAT IS THE ONE CONFIGURATION IN WHICH THIS DEFECT IS INVISIBLE.** All six folder verbs resolved a peer through `sh.Conns[alias]`, which only `connect` (or a remembered dial address) writes — so **a peer that dialed US had no name any verb would accept**, `peer ls` listed nothing, and `folder share <id> <their-id>` and `folder follow` both answered *not connected* for the short alias and for the full peer-id alike. There was no argument that worked. **A browser cannot listen**, so this was not a rough edge: it was the entire product for one class of member, and it blocked a joint increment at its first step. ⇒ **Two rules.** **(a)** ⭐ **A fixture's symmetry is a claim, and it is usually unstated** — `scripts/folder-sync-ws.sh` has both peers `connect` (phase 2) because that is the convenient way to build a fixture, and every gate behind it inherited the assumption that reach is mutual. **When two seats share a road, enumerate the ASYMMETRIC topologies: who can listen, who can dial, who can be dialled back.** **(b)** The SDK had already written the finding down and nobody read it as a defect: `entitysdk.ConnectedPeers`'s own doc comment says *"an inbound-only session is a peer that can reach us while we cannot dispatch to them — the state in which sharing is half-broken, and the most likely one"* (AP63's asymmetry). ⚠ **A hazard documented at the layer that reports it is not a hazard handled at the layer that acts on it** — same shape as a package doc describing a gap that a caller then re-derives. Gate: `shellcmd/cmd_folder_dial_in_test.go`, witnessed red against the pre-fix resolver with the counterpart's own error text. | D23, D30, D7 |
| AP146 | `workbench/files_follower_grant_ops_test.go`'s first draft, 2026-11-28 — written to gate `W-28b-2` and passing with the defect restored | ⛔⭐ **A GATE FOR A SILENT FAILURE IS ITSELF THE MOST LIKELY THING TO BE SILENTLY BROKEN, AND THE DISARMING SITS A LAYER BELOW WHAT THE GATE WATCHES.** `entity-browser-rust` found `FolderFollowerGrants` granting `system/subscription` × `subscribe, **cancel**` where the extension dispatches `subscribe` / **`unsubscribe`** (`cancel` is the name of `unsubscribe`'s *input type*). We fixed the word and wrote a **behavioural** gate — a real follower holding only that grant must be able to *stop* its watch — deliberately preferring it to asserting the string `unsubscribe`, which would only re-encode the guess one layer up. ⛔ **It passed both ways.** Cause: `entitysdk`'s `Subscription.Close` declared an `error`, **discarded the unsubscribe's dispatch result, and always returned `nil`** — so `FolderFollow.Stop` could not report a refused cancel and `cmdFolderUnfollow`'s *"the subscription could not be cancelled at `<alias>`"* note **could never fire**. ⇒ `folder unfollow` had never cancelled a subscription at a granter, at any seat, and every surface said it was fine. ⇒ **Restoring the defect is not optional diligence; it is the only thing that distinguishes a gate from a comment.** Third member of AP142's class with AP145, and the one that locates the failure *outside* the gate: here the subject was right, the assertion was right, and the **reporting channel between them** was `_, _ =`. ⚠ **General tell:** a discarded dispatch result inside a teardown function, because teardown is the one leg no convergence suite exercises. | D30, D29 |
| AP147 | `workbench/files_byte_fetch.go`'s `get-request` params, from the day the byte leg was written until 2026-11-28; found by the first folder held between two implementations | ⛔⭐ **A SHAPE BOTH ENDS OF A ROAD AGREE ON IS A SHAPE NEITHER END CHECKS, AND NO CONVERGENCE TEST CAN FIND IT.** We sent `types.ContentGetRequestData{Hashes}` — the kernel's type for `system/content:get`, EXTENSION-CONTENT **§6.2** — as the params of `app/files:get-request`, which is **§4.2**'s *handler* operation taking **`{blob_hash, hashes}`** (FILES A5-1). A counterpart's holder answered `400 invalid_params`, twice, and the folder's records crossed both ways while its bytes crossed one way. **Three independent reasons nothing here saw it:** our own holder derives its admission set from the bound record and never reads the params' type, so the field was unused and the tag unchecked; every gate asserted *the bytes arrived*, which they did; and **both halves of the road are one code base**, so agreement is not evidence. ⚠ **The kernel is not at fault** — its type is correct for its own operation; the error is reaching for a nearby type whose fields overlap. ⇒ **For any shape another implementation reads, assert on WHAT YOU PUT ON THE WIRE, not on the outcome** — `workbench/files_get_request_params_test.go` wraps the real holder in a recorder and checks the params' type tag and that `blob_hash` is the record's `content`. Same discipline as the `B-14` derive-to-meet measurement: check the comparand against the **other** seat's value, never against your own. | D12, D30 |
| AP145 | `scripts/folder-sync-ws.sh` on its own first run, 2026-11-27 (the harness and the defects it found landed in the same session). ⚠ **AP144 is deliberately left unallocated** — it is reserved for the design-tree-scan candidate recorded in `docs/agents/memory/CROSS-REPO-ROUTING.md`, which is still awaiting a second shape | ⛔⭐ **A HARNESS THAT ASSERTS ON THE PRODUCT'S DESCRIPTION OF ITS STATE PASSES WHILE THE PRODUCT HOLDS NOTHING.** The new folder harness waited for `folder follows` to print *"every file is on this device"* — the product's own converged-with-bytes sentence, chosen precisely because `folderFollowRunLine`'s header says it *"never reports a run as simply fine."* It printed. **Seconds later, on that same peer, `folder show` answered *"nothing is bound at `files/…/.folder` and its prefix is empty."*** Cause: the harness had forgotten `folder versions on`, so every run returned `remote_empty` with 0 fetched and **fell through to the default arm**, which renders the reassuring sentence. ⇒ **Two defects in one observation, and they are different kinds.** (a) *Ours in the product:* `remote_empty` is not convergence, and `folder share` separately promised a counterpart could *"keep it current by watching its head"* for a folder with no head — and `cmdFolderShare` **already refused the sibling case** (a share over a folder that is not here) with the reason spelled out: *a well-formed grant over a prefix nothing is bound at; the counterpart's pull answers empty; nothing on either side reports a problem.* **The rule was already held and one of its two instances was uncovered**, which is what makes this earned rather than speculative. (b) *Ours in the harness:* the witness was the subject's self-report. **`workbench.FilesFolderPull.Summary()` had always said it correctly** (*"has no versions of this folder yet — nothing to converge"*) — the knowledge existed one layer down and the rendering discarded it, so even reading our own model would not have warned the harness. ⇒ **Ask an integration subject what it HAS, not how it describes what it did.** Replacement: `wait_for_show` polls `folder show` for the filename, and the fetch **count** is in the run-line pattern so the arm is non-vacuous whatever the wording becomes. Same argument `twopeer-sync` already makes for comparing disks rather than counting tree entries — **and that precedent is why this is a shape of D30 rather than a new discipline.** ⚠ Third member of AP142's class (*a check whose green is compatible with the thing it watches for*), and the one that moves it out of unit tests: here the green came from trusting a sentence a person also reads, so **the surface's wording became the gate's correctness condition.** | D30, D23, D29 |
| AP143 | `entitysdk/app.go`'s mDNS discovery backend, from the day discovery was wired until 2026-11-27; filed upstream as `W-25c-4` for two sessions, and `entity-core-go` built a fix for it | ⛔⭐ **WE FILED A LIFECYCLE DEFECT AGAINST THE KERNEL, THEY BUILT THE FIX, AND THE LEAKED GOROUTINE WAS ONE OUR OWN LAYER STARTED AND NEVER STOPPED.** `assembleAppPeer` constructed core-go's `ext/discovery/mdns` backend into a **local variable**, registered it, and dropped the reference. `discovery.Backend` carries no `Close` in the interface and `discovery.Handler` has none at all, so the concrete `mdns.Backend.Close` — which cancels the watcher and joins it, correctly — was unreachable the moment the constructor returned. The watcher starts at **registration**, so **every peer with a `ListenAddr` leaked one**, and it writes: each browse cycle runs `observe` → `PeerBinder.Bind` → `SqliteLocationIndex.Set` → `database/sql` Exec, so **a closed peer kept opening and closing connections against its own database.** Symptom: `shellboot`'s grant-migration test failing intermittently at the *second* `Bootstrap` of one path with `503 … database is locked (SQLITE_BUSY)` — measured four times across three core-go tips before the cause was known. ⇒ **Three rules. (a)** Before filing a *"your goroutine will not stop"* defect upstream, **enumerate what your own layer starts and never stops** — ours was a one-line reference drop, theirs was a correct `Close` nobody could call, and we spent two sessions plus a counterpart's build on the wrong one. **(b)** A value that starts a goroutine must be **retained wherever its paired stop lives**, which here is the `AppPeer` struct: the rendezvous backend was already held *"for exactly this reason"*, and the mDNS one was not — same file, same hazard, one of them documented. **(c)** ⚠ **A negative capture of ONE firing is not a negative about the defect**: the 2026-11-25 capture found nothing holding the file and was read as ruling the goroutine hypothesis out, while carrying the caveat (*"nothing holds it now does not establish what held it then"*) that says it could not. ⛔ **And it is the SECOND ask we closed against `entity-core-go` with *it was ours*** — `W-25c-3` (2026-11-25) was our row reading a new record with the old decoder, filed as a regression of theirs. Two instances, one counterpart, one direction: **a red that appears when a kernel moves is evidence about timing, not about ownership**, and the cheap discriminator in both cases was one line of our own output. Gate: `entitysdk/mdns_watcher_lifecycle_test.go`, which fails rather than skips if registration stops starting the watcher. | D7, D9, D20, D24 |

*Enforcement (AP131):* `shellboot/mount_byte_road_largefile_test.go` — a 3 MiB
multi-chunk file under the SHIPPED grant set, paired with a negative arm that drops
one operation from one entry and **asserts the 403 text** rather than the file's
absence. The fixture is named `.dat` and the header says why. ⚠ **No gate can ask
whether a corpus is uniform in a property that matters** — what is checkable is the
pairing: a negative arm over a multi-step mechanism needs a positive arm over the
same mechanism (AP128's rule) *and* a stated vacuity property. The review question
is in §4.

*Enforcement (AP133):* `entitysdk/wired_handlers_test.go` — two arms, and the
split matters. `TestDefaultPeerRegistersEveryHandlerItPromises` compares the
registry against a **hand-written list** of what a default peer wires, because a
list derived from the registry passes for any registry including an empty one: the
list is the claim, and adding a line to it is the deliberate act that says *this is
now promised.* `TestCapabilityOperationsAreDispatchable` dispatches and asserts only
that the answer is **not `no handler for path`** — a 400 or a 503 is a pass, because
those are the handler deciding. ⚠ **A gate that asserted a specific status would
have to be rewritten whenever the handler's own rules changed**, and would then be
the kind of test people delete.

*Enforcement (AP134):* `shellcmd/share_op.go` — the caveat is now
`Notice.UserFacingClaim()` and nothing else, so the sentence is computed from what
both operations actually did; `entitysdk/share_test.go` pins which sentence each
state permits, with the removed road's two cases kept as the control that they stay
removed. ⭐ **The transferable half is not gateable and is a review question**: §3
of the review list now asks whether any caveat in the diff explains away a missing
lever.

*Enforcement (AP132):* none, and that is the finding — a comment cannot be gated.
What is checkable is the shape it hides: `workbench/blob_resolve_outbound_scope_test.go`
fails if the byte road's declared authority narrows, and `publish`'s suite fails if a
minted root's closure is not made addressable. ⇒ **When a comment argues a trade-off
whose cheaper side is somebody else's behaviour, land the arm that fails when they
change it.**

*Enforcement (AP126):* `workbench/blob_resolve_routing_test.go` — three arms.
`TestBlobResolveMountsAreKeyedOnTheSourcePeer` asserts that a prefix routes for the
peer it was registered for **and for nobody else**;
`TestBlobResolveWildcardMountRoutesAnySource` states what the escape hatch costs, so
the gate is guarding something written down; and
`TestNoProductionCodeRegistersAWildcardMount` scans every non-test `.go` file in the
repo (329 at writing) for `RegisterMountAnyPeer(` or `RegisterMount("",`, exempting
only the declaring file. ⭐ **The unsafe form is NAMED so that a gate can grep for
it** — an empty-peer argument would have been the same hole with nothing to search
for, which is the half of AP110's lesson that applies to an API rather than to a
corpus.

*Enforcement (AP127):* `entitysdk/role_test.go::TestRoleClient_Delegate` — the arm
that did not exist, which fails with the kernel's own refusal string quoted and the
reverting commit named. Paired with `TestRoleClient_AssignToTheHostItself`, which
pins the **landed** rule and says in its failure message what it means if the
declined draft's rule ever returns. ⚠ **Neither is a gate against adopting a draft**;
what they enforce is that the tree tells you *which* of the two states the kernel is
in, rather than pointing at a rule nobody has checked.

*Enforcement (AP128):* the pairing itself — `TestFlow_ShareAloneDeliversNothing`
(negative, with the offer's visibility asserted) beside
`TestFlow_SyncWithoutAcceptStillDelivers` (positive, with the receiver policy row
asserted absent). ⚠ **Not automatable**: no gate can ask whether a green arm is green
for the reason it names. What is checkable is the pairing, and the review question it
earns is in §4 — *for each negative assertion, what else would produce it?*

*Enforcement (AP129):* `entitysdk/revision_fetch_diff_grant_test.go` — a negative
arm that pins **both** shapes (404 with a base, 200-with-an-empty-closure without
one) beside a positive arm under `{revision, tree}`, so a kernel change to either is
visible here rather than in a mirror that quietly stops mirroring. The production
sets are `shellcmd.followChainGrants` and `workbench.FolderPullSenderGrants`, and the
pull road's is measured entry by entry with one negative arm each
(`workbench/files_pull_grants_twopeer_test.go`). ⚠ **No gate can ask whether a grant
set covers an admission path it has never exercised** — what is checkable is that
every grant set in production has a scoped-grant arm, and that is now true of both
roads.

*Enforcement (AP130):* `entitysdk/refusal_text_test.go` (`refusalOf`) and
`refusal_text_ext_test.go` (`refusalOfEntity`), used at the two sites that discarded
a refusal. ⚠ **Not a gate** — nothing can grep for an assertion that *could* have
rendered an error it did not hold. The review question is in §4: *when this assertion
fails, does its message name the cause or the symptom?*

*Enforcement (AP122):* `entitysdk/spec_version_pin_test.go` — the pin table
carries the version each re-derivation was performed at and fails when the
sibling spec's own `**Version**:` header moves past it, with
`TestSpecVersionPins_DetectorFires` as the mutation arm and a named skip (never
a silent pass) when the architecture sibling is not checked out. The
non-compliance itself is written at `RendezvousDepositTTL` and rowed as core-go
`2026-11-11-b3`, so the ask is findable from the code and from the tracker.

*Enforcement (AP123):* `Makefile::reachability` itself — whole-line comments are stripped (`sed -E 's,^[[:space:]]*(//|\*).*,,'`) before the fallback match, and the verb vocabulary covers `Create|List|Load|Save|Remove|Write|Delete|Enable|Pull`. ⚠ **The mutation check is the enforcement and it is not automated**, because a sweep cannot delete its own surfaces: rename a `workbench.<Verb><Noun>` call out of `shellcmd/` and the target must report that noun and exit 1. Run it when you touch this arm, and record the result — a widened gate that has never been made to fail is a wider clean scan.

*Enforcement (AP124):* **the routing habit, not a gate** — a packet proposing
spec text MUST quote the sentence it believes is missing and record that the
corpus was searched for it. The two live instances are the arch tracker's A-68
row (which records the ask as *declined, and we were wrong*, rather than
quietly closing it) and the inverted
`entitysdk/poc_delete_propagation_test.go`, whose doc comment now carries the
whole arc so the next reader meets the correction before the mechanism. ⚠ There
is deliberately **no automated check**: a gate cannot tell a measurement
reported as a measurement from one reported as a rule. What *is* mechanical is
the other half of the entry — keep the falsifier, with its re-derivation
instructions attached, so a behaviour change arrives as a named red.

*Enforcement (AP119):* `workbench/mount_sweep_safety_test.go` — the absent-root
and unreadable-root arms assert **nothing was unbound and the refusal names the
directory**, and `TestSweepMount_AnEmptyButPresentRootStillSweeps` is the
anti-vacuity arm that fails if the fix bought its safety by refusing the
legitimate case. The pending-write arms cover arch's §8 hold/conflict/rebind
split, and `shellboot/pending_write_refusal_e2e_test.go` drives the producing
half against a real `0500` directory through the shipped verbs, because a guard
nothing populates reads as working forever.

*Enforcement (AP120):* `workbench/registry_differential_test.go::TestBothResolversAgreeOnEveryRustName`
— the assertion the retired test displaced, now live: both resolvers, same
clock, same peer-id for all four names, with the DISAGREEMENT stated as its own
assertion rather than as two expectations that happen to hold. The fixture's
upstream and expiry are pinned in
`fetch/testdata/crossimpl-rust-registry-federation-PROVENANCE.md`, whose
provenance claim is a `diff -r` command a reader can run.

*Enforcement (AP121):* `entitysdk/application_test.go::TestRequests_AnUnreadableRequestDropsOneEntryWhileAnUnknownRequirementRefusesTheRun`
— a table of five malformed entries, each asserting the release stays **valid**,
exactly one drop is reported, and the drop carries a reason; plus the
never-narrowed arm (the unreadable mount is absent from `Provided()`, not
present with `mode: "read"`). `TestCatalog_ShapeAndTheDuplicateIDIsDroppedPerID`
asserts the catalog with one duplicated id validates and that the *other*
publisher's row survives, which is the per-unit half.

*Enforcement (AP118):* `entitysdk/register_handler_test.go::TestRegisterHandlerWritesThreeTreePathsWithAnEmptyGrant`
asserts the grant **exists**, carries zero entries, and has its signature
bound at `types.LocalSignaturePath`; `subscription_bridge_test.go::TestSubscribeTreeConformance`
asserts the same three for the bridge inbox and that Close removes them. Both
are positive assertions over the paths a dispatch resolves, so the gate fails
on the same condition the product fails on.

*Enforcement (AP111):* `workbench/site_type_agreement_test.go`, five declared
shapes from the SITE CDDL plus the anti-vacuity arm. Each copy is asserted
against **literal reference bytes** built by hand from the convention, and
their agreement with *each other* is a third, separately-worded assertion, so
the failure names the right thing when the two disagree but one is still
right. Mutation-checked: reverting the tag fires **only** the title-only row,
with both messages, and leaves the other four green — which is what
establishes the gate discriminates rather than merely failing.
`TestSiteTypeCopies_TheGateCanFail` is the anti-vacuity arm and is not
optional: a gate made entirely of equalities over input it constructed itself
is one refactor from comparing a value to itself, so it drops an undeclared key
and requires the measurement to move (41 B → 25 B). The `§2.1` reading
of the same mechanism — a foreign entity decoded through a type we do not
fully declare — lives in `fetch/dx_byte_preservation_test.go` and is a
HAZARD probe, not a defect gate: this repo republishes nothing, so there is no
live `DX-R6`/`DX-R7` violation for it to catch, and the wiring gate that would
assert no durable write of a foreign entity goes through a decoded view is
**deliberately absent** because it would be vacuously true and counted
(AP107/AP108). It is owed by the first republish path.



*Enforcement (AP92):* `workbench/site_ref_test.go` — one vector per §3.4 form,
the hostile-ref arm asserting every original refusal still fires (each row
naming what it would otherwise permit), and
`TestAssetNameFromRef_StillRefusesTheThreeFormsOnItsOwn`, which is the arm that
keeps the cross-impl contract honest by failing if the widening was applied to
the shared function instead of around it. Wiring gate:
`workbench/remote_site_resolver_asset_test.go` — four spellings, one figure,
bytes out of a committed key set, plus the two refusals the resolver itself
owns. The four cross-impl gate files carrying the reference implementation's
vectors pass **unedited**, which is the evidence the change is additive; the
one-sided widening at the asset position is filed as an open ask rather than
left to be discovered.

*Enforcement (AP93):* `shellcmd/backfill_cursor_test.go` — the emission-order
arm (whose fixture contains the `a` / `a.txt` pair on purpose), the resume arm
asserting the tail property at EVERY position, and
`TestBackfillWalk_TwoPassesCoverAnOversizedFolder` with its anti-vacuity check
that the cap actually bit. The control arm is
`TestProbe_BoundedWalkMakesNoProgress`, deliberately left pointed at the
cursorless entry point so it keeps measuring 5,000 unreachable; plus the
`nextCatchUpInterval` row for a truncated pass that recovered nothing.

*Enforcement (AP95):* `publish/live_and_static_test.go` —
`TestLiveAndStatic_SameSiteSameBytesDifferentLocators` is the second
implementation, and it is the gate in the only sense that matters: the seam is
correct exactly when one published act is readable through both sources with
byte-identical bodies and an identical committed key set. The negative half is
structural rather than a test — `fetch/consume.go` imports no encoding package,
so a future primitive that leaks framing upward cannot compile without making
that visible in the import block.

*Enforcement (AP96):* `workbench/site_paths_agree_test.go` — asserts the writer
(`entitysdk`) and the reader (`workbench`) against **spelled-out literals** and
against each other, three assertions per path, at the only layer that imports
both. The literal arm catches a move away from the convention; the agreement arm
catches the two halves drifting apart again, which is the silent one.

*Enforcement (AP101):* `entitysdk/share_crossimpl_test.go` — the other seat's
five frozen bodies decoded field-by-field and re-encoded byte-for-byte, which
is the arm that was RED on arrival, plus
`TestAudienceElementsAreWholeEntities`, which pins the wire shape *without*
using our share types so it asserts on the bytes rather than on whatever the
struct currently does with them. The migration half is
`entitysdk/share_audience_migration_test.go`:
`TestALegacyAudienceStillReads` (the old bytes must not become undecodable),
`TestALegacyRecordIsRewrittenInTheConformantShape` (which fails if somebody
makes the writer symmetric with the reader and so migrates nothing), and
`TestAnUnrecognizableAudienceElementIsRefused`.

*Enforcement (AP102):* none in the tree, and the same note as AP91 applies —
nothing here can fail on prose. The procedural hook is the reconciliation line
at the top of each `docs/status/TRACKER-*.md`: it carries the counterpart
commit it was last read against, so the check is one `git log` in their tree
and it is the first thing a session touching that seat should run.

*Enforcement (AP97):* `publish/empty_prefix_test.go` —
`TestPublishRefusesAnEmptyPrefix` with an anti-vacuity arm (a non-empty prefix
still publishes), plus `TestEmptyPrefixTrieIsNotZero`, which is the **control
arm** and asserts the substrate fact the dead guard was wrong about: if an
empty prefix ever starts yielding a zero root, the original arm becomes live
and the refusal added here can be reconsidered.

*Enforcement (AP94):* `shellboot/conflict_e2e_test.go` —
`TestM3_KeepBothPolicyLeavesBothVersionsInTheFolder` sets the rule on the
OWNER and asserts the receiver obeys it after a real reconcile pass (so the
rule is measured crossing the peer boundary, not just being stored), with the
receiver's refusal asserted in the same test because that is where the old
model lived; and `TestM3_AConflictIsHeldUntilTheOwnersRuleIsRead`, which gates
the hold AND the release. Plus
`workbench/observed_state_test.go` for the absent-is-unknown /
empty-is-the-default distinction the whole mechanism turns on.

*Enforcement (AP107):* two gates, because neither can see the other's failure.
`workbench/browse_cache_test.go::TestBrowseRevisitRefetchesNoProvedByte` is the
**wiring** arm: `Back` re-runs the whole verification chain rather than
replaying a stored page, so a re-visit is the strongest available measurement —
every content hash on it has been proved once and none may be asked for again,
while the mutable pointer at the top of it MUST be. It asserts the model's one
cache holds a walk per publisher read, that the re-visit was served a cached
walk, that it took no new misses, and that **every** request it did make is a
published root or a signature over one — the last being what stops "no content
fetched" from being satisfied by a navigation that skipped the chain. The
page-is-correct assertion is deliberately last and labelled as the only one the
defect also passes. `publish/road_cache_test.go::TestBothRoadsToOnePublisherShareProvedBytes`
is the **mechanism** arm across the live/static seam: one published act read
down the live road and then the static one, requiring the second road to pay for
the freshness re-read and nothing else, **with the separate-caches control arm
asserting the measurement can move at all**. Its classifier takes the manifest
path from the layout rather than spelling it, because the static corridor serves
the root at `{out}/manifest` while the tree-path form is
`system/peer/published-root` — a hard-coded classifier reports the first as a
content re-fetch and indicts a publisher that is behaving correctly.

*Enforcement (AP108):* two gates, one per layer, and each drives the SHIPPED
entry point rather than the mechanism behind it.
`publish/feed_road_wiring_test.go` drives `BrowseModel.ReadFeedOf` — the call
`ShellWorkspace.FeedTimeline` and the Avalonia panel both make — and asserts the
road (`Freshness` must say the publisher answered for itself, sourced from the
Source rather than from the model's memory of what it built), then `Via` and
`Listed`, then **the enumeration control arm through the same model**: index head
and every page unbound, re-minted, identical hash set, `Listed` false on every
row. That arm carries two properties at once — it proves `Listed` can take its
other value on this road, and it proves the memoized consumer sees the NEW root
rather than the one it verified first. Plus two refusal arms, because on this
road *empty* is what both the correct refusal and a silent local read would
produce: a browser with no peer, and a subject nobody is in touch with.
`shellboot/feed_timeline_test.go` drives the `timeline` verb through
`shellcmd.Default().Dispatch`, so `bareBrowserOf` is exercised rather than
reimplemented, and asserts the discrimination reaches the **rendered** source
block — `FEED-R23` is met by a view that declares what produced it, and a
declaration computed and not printed meets nothing. Its other two arms are the
ones no layer below can hold: an unreachable publisher becomes a named exclusion
without emptying the view, and `Advanced` means a position MOVED rather than that
the flag was passed. **No `OpenAccess` anywhere** — the publisher runs
`publish -public` and that is checked to be load-bearing rather than decorative:
dropping it yields `403 capability_denied` at `system/peer/published-root` (AP63).

*Enforcement (AP91):* none available and it is worth saying so plainly —
**nothing in the tree can fail on prose** (AP80's own note), and a tracker row
is prose. The procedural hook is the retraction checklist in AGENTS.md's
publication rules: grep the claim, and start the sweep at
`docs/status/TRACKER-*.md` rather than ending there.

*Enforcement (AP88):* `shellcmd/delivery_failures_test.go` carries
`TheBareURIFormIsTheOneProductionEmits` — the observed marker, `TargetPeerID`
left **zero** because no kernel writer sets it (do not "fix" the fixture by
filling it in; that is what made the other one unable to fail) — plus
`ANearMissHandlerIsNotSwallowed` as the control arm. Verified by reverting the
predicate: 3 counted before, 0 after.

*Enforcement (AP85–AP87):* `workbench.BlobResolveInternalScope` is the one
definition of that handler's authority and is read by three places that
must not drift — the manifest, the chain capability `shellcmd.Sync` mints,
and the migration. `entitysdk.AppPeer.RemintHandlerGrant` is idempotent by
canonical encoding, binds the signature **before** the grant (dying between
the two leaves the old, valid grant plus an orphan signature; the other
order takes the handler down), and refuses an empty scope rather than
treating it as "no change wanted". `shellboot/handler_grant_migration_test.go`
carries both arms: `PreE1ScopeCannotFetch` installs the pre-E1 literal — a
deliberate retyped constant, because it must keep meaning *what used to be
installed* as the live scope moves — and asserts the refusal is a
capability refusal; `RestartMigratesTheInstalledGrant` uses sqlite, closes,
re-opens, and asserts on the INSTALLED scope plus an unchanged content hash
across a third boot. Reading the manifest back would pass against a build
that migrates nothing.

*Enforcement (AP84):* `PeerView`'s problem banner is docked, always
present, and fed by `StatusRender` — a READ that observes and never dials,
which is what makes hanging it off the declaration wake safe where a
reconcile pass on a wake would make a dialer out of an open window. It is
captioned *verified just now* vs *as of the last pass* from `Reconciled`
carried in the outcome, never from remembering which export was called.
`PeerProblemBannerTests` has three arms and the third is the load-bearing
one: the first two drive the renderer directly and would both stay green
if `problems` were renamed on the Go side, so one arm crosses the bridge
and asserts the field arrives (AP49 — a dropped field renders as
"everything is fine"). The negative arm matters too: a banner stuck
visible is ignored within a day.

*Enforcement (AP83):* `fetch/site_entity_crossimpl_test.go` decodes every
site entity in the frozen `entity-browser-rust` emission through our
`entitysdk` types and asserts the re-encode is byte-identical (3
`app/site-manifest`, 11 `app/site-page`), and rebuilds **their** published
CHAMP root from **their** binding set in a **fresh** content store.
`publish/site_root_scope_test.go` pins the invariant the joint gate is
posed on — the site root is independent of the publishing peer — because
without it `G-PIN-4` is impossible as specified and nothing in either tree
had said so. Both were checked against a deliberate break (perturb one
re-encoded byte, drop one binding) before being trusted. A failure in the
first file is **routed, not locally corrected**: correcting our side to
match theirs without settling which is right converts a cohort
disagreement into a silent divergence with our name on it.

*Enforcement (AP78):* `shellboot/queue_depth_load_test.go` (`make loadtest
ARGS="-run TestLoad_QueueDepthSweep"`) sweeps ring size × burst size and
prints the table; its baseline arm must saturate or the run **skips**
rather than reporting, so a sweep with no cliff in it cannot certify
anything. `shellboot.DefaultDeliveryQueueSize`'s doc comment carries the
measured slots-per-file bracket beside the number, so the unit is visible
at the site of the constant. The rate correction is recorded in
`SYNC-LIMITS-AND-FAILURE-MODES.md` §1 **in place, with the wrong figures
named**, rather than silently replaced — a corrected number that hides
what it corrected teaches nobody.

*Enforcement (AP82):* `entitysdk.CandidatePeerID` is the single reader,
and both `entitysdk/candidate_peerid_test.go` and
`shellcmd/discovery_address_test.go` carry an **anti-vacuity arm** that
asserts `CandidateData.PeerID` is still empty in a candidate built the way
the substrate builds one. Without that arm the whole gate passes the day
core-go starts populating the field, and a green suite then reads as
evidence that reading the field was fine all along. `shellcmd`'s fixture
seeds candidates in the substrate's own shape — claim in the TXT channel,
field empty — because a fixture that fills the field in cannot fail on
this bug at all.

*Enforcement (AP81):* `scripts/twopeer-gui.sh` PHASE 13 keeps waiting
after the waived check expires and REPORTS the convergence latency with
`note`, so the distinction between "late" and "lost" is re-measured on
every run rather than inherited from a document. It deliberately
asserts nothing: no bound is promised, the interval grows with idle
time to a ten-minute ceiling, and a threshold here would become a flaky
gate on a slower machine. The corrected characterisation is carried in
`SYNC-LIMITS-AND-FAILURE-MODES.md` §4 **with the wrong sentence named**,
and the review packet keeps its now-wrong filename under a correction
banner, because a retitled file loses the citations that point at it.

*Enforcement (AP80):* the close-out step is stated in `AGENTS.md`
beside AP71 — when a shipped change removes, adds or reverses an
operator step, grep the **declared** docs for the claim, not only the
program's output. There is no automated gate and inventing one would be
worse than the disease: a linter over prose either matches nothing or
fails on every paraphrase. What *is* mechanical is the starting point —
the declared list in `CANONICAL-DOCS.toml` is the exact set to search,
and it is short.

*Enforcement (AP79):* none automated; the rule is in the test's own
comment at the site of the assertion that was wrong, which is where the
next person writing one will be. The generalizable half — run a control
arm before attributing flakiness — is D19.

*Enforcement (AP77):* `shellboot/catchup_e2e_test.go` is the gate — a
1500-file burst with the supervisor off must stall and with it on must
complete, control arm first so the run cannot certify a burst that never
saturated. `shellboot/bigcopy_load_test.go` (`make loadtest`, outside the
sweep) is the characterisation that produced the numbers and reports
throughput, per-file store cost and stall behaviour rather than
asserting thresholds, because a cost measurement dressed as a threshold
becomes a flaky gate on somebody else's laptop. The saturation counter
itself is surfaced by `shellcmd/delivery_health.go` through `status`, so
the condition is visible without a test running at all.

*Enforcement (AP76):* `shellboot/receive_binds_e2e_test.go` asserts the
receiver's binding from the **live location index**, across four arms
(memory/sqlite × symmetric/asymmetric root names), and additionally that
the two peers' blob hashes are equal — so the property M3 needs is
gated, not just the existence of a row. It also asserts the `ls` verb
agrees with the index, because the containerised harness cannot read a
peer's store at all (the alpine image ships no `sqlite3`) and has to ask
the shell; that arm is what makes the script's assertion sound. The
absence this closes is the real one: **every sync test in the tree
asserted bytes on disk and none read the receiver's tree**, so the whole
tree-side half of the receive path had zero coverage and a claim that it
did not work was consistent with a fully green suite.

*Enforcement (AP74):* `avalonia/tests/.../AltStackCoverageTests.cs` starts
an ordinary thread and asserts the kernel gave it ≥ 1 MiB — the
population assertion, not an install count. Its
`Stock_Alt_Stack_Is_Still_Too_Small_On_This_Host` clause is the
anti-vacuity arm, asserting the hazard is still real so the file cannot
pass because the numbers moved. `run-xvfb-smoke.sh` exits 3 unless the
app's own probe reports `coverage=ALL-THREADS`, and the A/B control arm
(`WB_ALTSTACK_BYTES=0`, honoured by the interposer as well as by
`CrashDiagnostics`) restores the crashing configuration in full. The
interposer is A/B'd directly by a 40-line reproducer that builds the
PAL's exact stack shape and dies on it — see the doctrine's §3.

*Enforcement (AP75):* `DOCTRINE-CRASH-FORENSICS` §3 now says to read
`PT_LOAD` rather than `info proc mappings`, and gives the two
discriminators (`p_filesz == 0` is not absence; `PROT_NONE` immediately
below a small rw- region is an alt stack). There is no automated gate —
it is a procedure, and the enforcement point is the doctrine being
opened at the start of a crash investigation, which is what it exists
for.

*Enforcement (AP72):* `shellboot/folder_identity_e2e_test.go` — two real
peers, one folder, asserting that the shared id is present on **both**
and that the pre-S6 bare-root form is **gone**. The negative half is
load-bearing: the positive assertion alone is satisfied by a build that
writes both forms, which is what a careless migration produces — two
records describing one folder, agreeing right up until they diverge. The
migration's own idempotence is asserted separately, because it runs at
every bootstrap.

*Enforcement (AP73):* two, at different layers.
`workbench/declaration_watch_test.go` asserts that a **write produces a
wake** on each declaration prefix — asserting the watcher is non-nil
would pass against one that never fires — with the AP60 close-under-churn
arm looped 40×, since one close does not reliably catch the deliverer
mid-contention. And `SyncPanelTests.There_Is_No_Refresh_Button_Because_The_Panel_Subscribes_To_The_Tree`
asserts the **absence**, with a control arm proving the button sweep can
see that panel's buttons at all: without it the assertion passes against
a panel with no buttons and against a broken descendant walk, which is
the likelier false green.

*Enforcement (AP71):* none automated, and that is the finding rather than
an omission — a test that asserted on the instruction text would have been
written from the same stale understanding that produced it. The
enforcement is procedural and is now in `AGENTS.md`: **a change that
removes or adds an operator step is not done until the flow has been run
end to end and its own output read.** `avalonia/README-SHARING.md` is the
artifact that forces it, because it is written by transcription from a
real session rather than from the code.

*Enforcement (AP70):* the seeded rows are named with an `s4-` prefix and
every assertion goes through `RowTextsFor` / `FindButtonInRow`, which
resolve the one row and assert inside it. `SeedFolderForTests` now takes
`root` and `localRoot` as parameters, so the test named after their
difference can express one. No sweep catches the general class — the tell
to carry instead is that **a fixture shared across an assembly is
mutable**, and a panel that reads real state will render it, so any
assertion phrased over "the panel" is really phrased over "everything
every other test in this assembly has ever done to this peer".

*Enforcement (AP69):* `make reachability` still cannot see this class, and
saying so is the point of the entry — the sweep would have to learn about
layers that are not `workbench/*_model.go`, and that is not built. What
exists instead is a per-claim gate.
`SharingStatusPanelTests.The_Panel_Is_Registered_With_A_Category_And_A_Blurb`
pins the edge the sweep would have caught if it looked here; the two
corollaries have gates that were each verified red with the behaviour
removed. `shellcmd/status_test.go`'s
`TestStatusSnapshot_ReadsWithoutWritingPolicy` runs **the reconcile pass as
its control arm on the same fixture**, because the assertion "the snapshot
wrote no policy row" is satisfied completely by a function that does
nothing — the vacuous shape this area has already produced twice (AP43).
`Inbound_Authority_Is_Stated_As_Unknowable_Not_Drawn_As_A_State` is the
standing guard on the claim the panel may not make: **if it ever fails
because someone added an inbound status field, the fix is to delete the
field, not to update the test.**

**AP67, second instance (2026-09-04): `workbench.FolderData.Mode`.** Declared as
`send` / `receive` / `both`, written by both declare paths, and read by nothing that
branches on it — `grep` finds two writers and two readers, both of which put the value
in a status DTO for display. So the product has a vocabulary for share direction and no
implementation of one, which is how "share a folder with a peer" came to mean a
one-way publish while every surface implied otherwise. Found by an operator asking why
it was not bidirectional, not by a test: a field that is faithfully stored, faithfully
displayed and never consulted is invisible to every layer's assertions.
`SHARING-DIRECTION.md` §9.2 carries the consequence. **The tell is a field whose only
readers are serializers.**

*Closed 2026-09-04 by S6.* `shellcmd/reconcile.go` now branches on `Mode` — for the
policy union, for the outbound route, and for which peers a folder subscribes to — and
`ShellWorkspace.SetFolderMode` is the one operation that sets it, shared by the
`direction` verb and the Sync panel. The reconciler had been branching on `IsLocal()`,
i.e. on ORIGIN, everywhere it meant direction; origin is immutable and binary, which is
precisely why `both` was inexpressible and why a bidirectional share could only be two
unrelated one-way pipes. **The lesson that generalises past this field: a new field that
gains meaning must default to the OLD behaviour, not to the most permissive one.** The
first draft defaulted an absent `Mode` to `both` and was caught by
`TestReconcile_SaysNothingAboutDialingAPeerWeOnlyRECEIVEFrom` — which passes a record
with no `Mode` precisely because that is what every record already on disk looks like.
That default would have started publishing folders an operator had only ever *accepted*,
over a grant that already existed. The mistake is not symmetric: one direction quietly
sends someone else's files out, the other merely keeps doing what the record already
did, so `FolderData.EffectiveMode` derives the absent case from `Origin` and reproduces
the pre-S6 behaviour exactly.

*Enforcement (AP67):* `shell/listen_test.go` —
`TestShellListenIsActuallyDialable` stands a second peer up and **dials
the address the shell reports**, because every cheaper assertion passes
against the broken build: `Listener() != nil` passes against a bring-up
that binds nothing, and reading the configured address back passes
trivially, since the config was always right and was simply never acted
on. Both control arms were run — bring-up removed, and bring-up replaced
by a struct with a plausible address and no bind — and each fails at a
different assertion.

*Enforcement (AP68):* `shellcmd/reconcile_test.go` —
`TestReconcile_PolicyIsTheUnionOfBothDirections` seeds the row exactly as
`share`-then-`accept` leaves it, **guards the premise** (it fails loudly
if `SaveAccessPolicy` ever starts merging, rather than staying green
while measuring nothing), and asserts both halves survive.

**And the verbs themselves, which the first fix left writing their own
half.** For a day, `Share` and `Accept` still called `SaveAccessPolicy`
directly and the reconciler *healed* the clobber on its next pass — at the
following `status`, or the next launch. That is a real window, entered by
performing the product's two gestures in one session, and it is worth
naming as its own lesson: **a control loop that corrects a bad write is
not the same as removing the writer**, and the difference is invisible in
any test that runs the loop. `shellcmd.ApplyDeclaredPolicy` is now the one
writer; the verbs derive. Gated at the verbs by
`shellboot/share_union_e2e_test.go`, which drives the two shipped verbs
and reads the row they leave — asserting the reconciler's output instead
would have tested the healer, not the fix.
`shellcmd/declare_test.go` covers the edge the union creates: a failed
share must unwind its own grant **without** deleting the row, which now
also carries a folder accepted from the same peer. **Its first version
was vacuous** — it drove `Share` with an unmounted root, which is refused
before anything is declared, so the unwind never ran and the control arm
stayed green. That green control arm is the only thing that caught it.

**The loop also creates a defect of its own, and `unshare` had it.** A
verb that changes the substrate without changing the declaration is
undone by the next pass: `Unshare` removed the policy row, left the
folder record saying `offered`, and the next reconcile wrote the grant
straight back — so the withdrawal held until the operator restarted and
then silently reversed itself. **Once a reconciler exists, the
declaration is the only durable statement, and every verb that changes
what the operator wants must write one.** Its removal test was the second
half of the same bug: it dropped the row whenever the peer was in no
remaining OFFER, and offers describe only the outgoing direction, so
unsharing the last folder from a peer we also RECEIVE one from deleted
their delivery grant too. Gate:
`TestUnshare_IsNotResurrectedByTheNextReconcile`, which asserts *after
running the loop* — reading the row straight after `Unshare` passes
against the defect. Control arm run with the declaration write removed;
it fails at the premise guard, because without it the withdrawal is not
merely reversible, it is a no-op.
`TestReconcile_IsIdempotent` is the other half: the union is built from
map iteration, so an order-sensitive comparison reports a difference on
most passes, rewrites the row, and **reconnects every peer every time** —
a loop that generates outages while reporting that everything is settled.
Control verified by forcing the comparison to always report "different".

*Enforcement (AP65):* `shellboot/sync_backfill_e2e_test.go`, with the
`TestBackfill_ControlArm_WithoutItNothingArrives` arm — the control is
load-bearing, because without it the positive test could be satisfied by
any other mechanism that happened to replay history, which is exactly the
vacuity the sibling e2e test had.

*Enforcement (AP66):* `avalonia/run-xvfb-smoke.sh` fails (exit 3) when the
render thread's enlargement is absent from the run log. It is the only
harness that can check it — the headless suite has no render thread, and
there is no cross-thread query for another thread's alt stack, so the
install having run there is the only obtainable evidence. Control
verified: the same grep against the crashed build's own log finds
nothing.

*Enforcement (AP64):* `avalonia/tests/.../PanelStackScrollTests.cs`.
`Every_Registered_Panel_Declares_A_Height_Floor` walks `PanelRegistry.All()` and **collects**
every panel with no floor before failing (AP15 — a fail-fast loop yields a lower bound), so a
new panel that forgets is named the first time the suite runs rather than the first time an
operator opens a second panel. `Three_Panels_In_A_Normal_Window_Make_The_Stack_Scrollable`
asserts `Extent.Height > Viewport.Height` at a realistic window size, and
`One_Panel_..._Does_Not_Scroll` is its control arm — without it a stack that always overflows
would pass, which is its own defect.

*Enforcement (AP63):* `shellboot/flow_e2e_test.go` runs discover → share → permission →
mount → edit → sync → revoke across two peers with **no `OpenAccess` on either side**, so
every grant is one `share` or `accept` actually wrote. Its companion
`TestFlow_ShareAloneDeliversNothing` is the control arm and the more valuable of the two: it
pins that the sender's half alone yields an accepted subscription and an empty folder, so a
later "simplification" of `accept` into a plain sync fails there with the reason attached.
`shellboot/policy_probe_test.go` keeps the four measurements themselves, each with the arm
that establishes it.

*Enforcement (AP62):* `entitysdk/subscription_restart_test.go` — subscribe on a
SQLite-backed peer, close, reopen, assert the ENGINE reports the subscriber. Verified
failing before the fix. The pattern key is read back off the stored entity rather than
reconstructed, because the engine indexes on `sub.Pattern` verbatim and a hand-built key
tests this test's spelling instead of the engine's state.

*Enforcement (AP61):* `FileExplorerPanelMountTests.A_Mounted_Directory_Of_Mixed_Kinds_Becomes_Browsable_Files`
now **selects every row** after asserting on them, and asserts the detail line carries the current
year (so a seconds/milliseconds swap fails here rather than silently printing 1970) and that the
preview pane updated — the operator's *"the little side panel that said select a file didn't ever
update"* as an assertion. `FileExplorerMtimeTests` covers the formatter directly, including the
`long.MaxValue` arm for the guard. **Verified to fail before it was trusted**: restoring
`FromUnixTimeSeconds` fails all three with the operator's own exception, through the same
`SelectionChanged → OnRowSelected` route the production stack shows.
**Note the near-miss in the gate itself** — inserting the new test class immediately above
`FileExplorerPanelMountTests` silently stole its `[Collection(nameof(BridgeCollection))]`
attribute, so the first falsification run "failed" on missing fixture data and the row-selection
arm never executed. A control run that fails for the wrong reason is not a control run; read the
failure message, not the failure count.

*Enforcement (AP59):* `workbench/file_explorer_model_test.go::TestExplorer_SummarySeparatesIngestedFromTotal`
pins the three-number split, and `TestExplorer_StatusNamesTheReason` pins that a row without a
document carries its reason. The end-to-end gate is
`FileExplorerPanelMountTests.A_Mounted_Directory_Of_Mixed_Kinds_Becomes_Browsable_Files`, which
mounts a REAL directory of mixed kinds through the shipped bridge export and asserts each file
reaches its own `doc/*` type. **That test was verified to fail before it was trusted**: restoring
the markdown-only gate in `notification_ingest.go` makes it report
`blob.bin(binary,no-doc), notes.txt(text,no-doc), readme.md(markdown,doc)` and *"3 with no document
yet"* — the pre-registry behaviour, reproduced. Per AP43, a probe that does not reach the mechanism
refutes nothing, and the control arm is what establishes that it does.

*Enforcement (AP58):* `workbench/tree_path_test.go` — and the file exists as a **separate file on a
peer-backed store** rather than as assertions beside each model, because the store being real is
the whole point. `TestLocalFilesModel_SeesMountsOnAPeerBackedStore` is the regression gate, and it
asserts the premise out loud (`List` returned a path starting with `/`) so that if the store ever
stops namespacing, the test says the fix is now dead code instead of passing for a new reason. The
helpers themselves are `workbench.TreeRelative` / `RelativeUnder`, which consolidate the two
pre-existing private copies (`stripPeerIDPrefix`, `stripPeerIDPath`) that between them showed the
whole class had already bitten twice without being named.

⛔ **AP58 RECURRED on 2026-11-11, in a package that could not reach the fix — and that is the
tooth this note was missing.** `workbench/filesplane` is a leaf package (`workbench` imports it,
so it cannot import `workbench`), so `RelativeUnder` was **structurally unavailable** and the new
package wrote its own path arithmetic: `strings.HasPrefix(p, "files/")` on a value that arrives
peer-qualified. Three helpers had it (`FolderIDFromPath`, `IsFolderRecordPath`,
`RelativeToFolder`), and `ListFilesFolders` consequently reported **zero folders on a peer that
had them**. Every test passed, for AP58's own documented reason — the package's unit tests pass
relative literals, and the workbench test drives the un-namespaced scaffolding store. It surfaced
only when a shell verb ran the same function against a real peer, which was the first caller to do
so. ⇒ **"consolidate it into one helper" is not a sufficient fix when a lower layer cannot import
the helper.** Two rules: **when a new package cannot reach the consolidated helper, port its TEST
ARMS and not just its logic** — the arm is one line per helper (`/{peer_id}/…` beside the relative
spelling) and it is the only thing that distinguishes the two; and **a helper that takes a tree
path states which spellings it accepts in its doc comment**, because "a tree path" names two
shapes and the compiler cannot tell them apart. Also earned, in the first attempt at the fix:
**the de-qualification must be keyed on the path being ABSOLUTE**, not on dropping a leading
segment — dropping one unconditionally turned `local/files/notes/a.md` into `files/notes/a.md`, so
*the machine's files resolved to a folder of the person's own*, and the package's own two-planes
tests caught it on the spot.

*Enforcement (AP57):* `LocalFilesPanel`'s verbs are covered by `LocalFilesMutationEnvelopeTests`,
which pins every field of the three new replies — including `watcherStillRunning`, whose loss would
turn an honest warning into a clean-teardown claim, and `conflict`, whose loss would turn a
refusal-with-a-reason into a bare failure with an override button that never appears. The
extraction itself is enforced by there being one implementation: `cmdMount` calls
`ShellWorkspace.Mount`, so the shell suite covers the pipeline the panel uses. **No automated gate
catches the general class yet** — the reachability sweep would have to learn the difference between
a model's read surface and its write surface, and that is not built. Until it is, this entry is
the check, applied by hand when a panel lands.

*Enforcement (AP56):* `workbench/localfiles_reverse_window_test.go` — the six-arm reproducer that
produced the correction, and the standing guard on the corrected reading. Its
`WatcherIngestIsNotSuppressed` arm is the enforcement point specifically: it drives real inotify
with the clock armed and fails loudly if the ingest is ever actually suppressed, i.e. if §0H's
original claim turns out to be right after all. Every arm asserts current substrate behaviour and
names its own retirement in the failure message, so a fix upstream reads as "close the row and
delete the file" rather than as a regression. The routing half is the upstream ask itself, which
carries the retraction to the team that would otherwise have received the wrong description —
**a correction that does not reach the party who would have acted on the error is not a
correction.**

*Enforcement (AP54):* `avalonia/tests/.../CrashTrailTests.cs` — asserts a breadcrumb reaches disk
**with nothing going wrong at all** (the obvious test, provoking a fault, exercises `WriteFatal`, which was
never broken), reads the trail while the writer is still open so a default-buffered writer cannot pass, and
pins that the arming line naming `minidump=` / `perfmap=` is present. The launch-path half is enforced by
`host-run` and `up` sharing one wrapper — there is no second launch path left to drift.

*Enforcement (AP55):* **`make -C avalonia crash-stack`** over `avalonia/crash-stack-report.py`, run
automatically as part of `make crash`. It reports frame stride, uniformity, span and depth below the thread
descriptor, and prints the overflow / not-overflow verdict with the numbers behind it. Validated against the
2026-09-01 core: it reproduces the hand measurement and returns the *opposite* verdict to the one that was
published. It also detects and names the case where the recorded `rsp` is absent from the core — the
signature of a fault taken through CoreCLR's handler, which runs on an alternate signal stack systemd does
not dump, and which is why the recorded registers describe the handler rather than the fault.

*Enforcement (AP53):* `avalonia/tests/.../MarkdownDepthBoundTests.cs` — 2000-level nesting through the
inline walker, the text walker, and a table cell (a third entry point), plus `Ordinary_Nesting_Is_Not_Truncated`
so the bound cannot be met by truncating real prose. **There is deliberately no "the hazard is still real"
control**, unlike AP46's: a control asserting the unbounded version still dies would take the test host down
every run and could report nothing. That is a real gap in the guard and is stated rather than papered over.

*Enforcement (AP52):* `entitysdk/workspace_state_test.go` — `TestWorkspaceState_SelectionLegacyFieldsLogViolation` now populates `paths` alongside the three real
legacy fields and asserts the log names the three and **not** `paths`; the same test previously asserted
the opposite, which is why it is the guard rather than a new one. `TestWorkspaceState_WindowContentTypeMigratesFromLegacySpelling` covers the paired defect — the spec
spelling is written, the hyphen is dropped on save rather than left to disagree forever, and an unrelated
field in the same bundle survives the migration. Both were falsified before being trusted: re-adding
`paths` fails the first, writing the hyphen fails the second.

*Enforcement (AP51):* **`make textual`** over `scripts/no-control-bytes.py` — a byte scan, not a
grep, for the reason the entry gives. Validated in both directions the day it landed: it fails on the
reconstructed pre-fix `BrowserPanel.cs` naming all seventeen bytes at the offsets the original scan
reported, and passes the current tree. The anti-vacuity clause matters more here than usual — the
first version of this guard was a `grep -P` that passed the dirty file, so a guard for this class must
be shown failing on a real instance before its green run means anything.

*Enforcement (AP48):* `fetch/cache_test.go` — the win as a count
(`ProvedBytesAreNotRefetched`: five reads, one fetch) and the two ways a cache becomes a lie
(`NeverServesUnverifiedBytes`, `IncompleteWalkIsNotMemoized`), plus `SeqFloorRefusesARollback` for
the property the old shape did not have. `publish/consume_walk_test.go::TestConsumeWithholdingInteriorNode`
now walks the withholding origin on a **cold** consumer and says why in the code: re-using the
warm one tested the cache instead of the walk, and went green for the wrong reason the moment the
cache landed. Note what the cache does **not** weaken — a consumer that has already obtained and
proved a closure reports the full site from verified memory, which is the opposite of the defect.

*Enforcement (AP49):* `avalonia/tests/.../BrowserPanelChurnTests.cs` — `A_Redundant_Refresh_Rebuilds_Nothing`
(ten Refreshes, zero body rebuilds), `Navigating_Does_Not_Rebuild_The_Name_List`,
`The_Rail_Is_Never_Empty_Beside_A_Page`, and the clause that stops the correction being
over-applied: `A_Refused_Navigation_Still_Clears_The_Page`. The distinction is exact — a chain that
FAILED has no true pairing to preserve, a chain being re-checked does.
`BrowserPanelProvenanceTests.The_Render_Envelope_Does_Not_Drop_The_Provenance_Fields` deserializes a
literal envelope through the panel's own options and asserts the values arrive; it is the only
shape that catches a silently-discarded DTO member.

*Enforcement (AP50):* `workbench/site_asset_crossimpl_test.go` carries
`entity-browser-rust`'s `asset_name_from_ref` accept/reject vectors verbatim — **a failure there is
routed, not locally corrected** — with a separate case proving `..` is rejected in *every* segment
and a control proving a merely-dotted filename still resolves.
`avalonia/tests/.../MarkdownBlockCoverageTests.cs` asserts an image renders as an `Image` control
and *not* as a link (`Image_Without_An_Asset_Source_Degrades_To_Alt_Text` pins the negative), and
covers the two block types whose "unsupported" placeholder was itself the bug: a link-reference
definition group renders as **nothing**, an HTML block as its text. Measured live the same day:
13/13 figures on `gallery/biology-chain-1` resolved to real PNG bytes, and the three hostile refs
were refused.

*Enforcement (AP47):* `workbench/site_link_crossimpl_test.go` (the reference's vectors, plus the
live billslab.com link as its own named case) and
`avalonia/tests/.../MarkdownLinkClickTests.cs` (real `MouseDown`/`MouseUp` at hit-tested
coordinates, plus an anti-vacuity case asserting the handler does **not** fire on render).
Measured end to end against the live federation the same day: default pin → 5 names →
`billslab.com` → follow `support.md` → `billslab-main/support`, and
`site:billslab-entity-system` → *Entity System Research*.

*Enforcement (AP46):* `avalonia/tests/.../RowTemplateDisciplineTests.cs` — a source scan failing on
any raw `new FuncDataTemplate` outside `Rows.cs` (collecting **all** offenders, not the first —
AP15), an anti-vacuity floor asserting the sites still exist, and the pair that matters:
`Guard_Survives_Clear_Of_Realized_List` beside `Raw_FuncDataTemplate_Still_Crashes`, which drives
the identical sequence through the unguarded constructor and asserts the fault **does** occur.
Per AP43, a guard test alone would pass for reasons nobody established; the control is what shows
the probe reaches the mechanism, and if it ever goes green the hazard has moved upstream and this
row can be reconsidered. Verified by reverting `BrowserPanel` to the raw form: two
`BrowserPanelTests` cases go red — the same page-never-renders symptom the operator reported.
`BrowserPanel.Settle` now runs a layout pass between refreshes, which is what makes the existing
suite able to see this class at all.

*AP43's second half, and it inverts the first — **the gate existed and we were not running it.***
Repairing this **by position** rather than by symptom (CONSUMED short-circuits · CONTAINED becomes
a value · BOUNDARY reduces to code-only) turned up a defect the 300-case sweep cannot reach:
`filter` propagated a *minted* predicate error but ran a *value-form* one through `truthy()`,
whose default arm returns `true`, so an element whose predicate had **failed** was silently
**kept**. Looking for coverage of *that* is what surfaced the real finding. **arch's differential
compute corpus already contains purpose-built vectors for this entire class, and names them in the
vector IDs** — `cv8a-map-contains-minted-error`, `cv8c-filter-predicate-error-shortcircuit`,
`cv9a-map-depth-exceeded-contains`, `cv9c-map-valueform-budget-exhausted-shortcircuits`, and eight
`worked/value-error/*`. Re-run against the pre-fix engine it produces **five two-way divergences**.
It would have named this bug on day one. We did not run it: `TestAxis1Admission_*` is gated on an
env var and **skips by default**, so a green `make test-sdk` attested nothing, and no `make` target
invokes it. Worse, even when run, 12 of those vectors record *no answer* rather than a divergence,
because Axis-1's decoder routes a `compute/error` **leaf** to the Stage-1 fallback one node before
reaching the semantics under test. So the finding generalizes past compute: **an opt-in gate is not
a gate (AP41), and a deopt is not a pass — it is a silence that reads like one.** AE-6 says exactly
this and we had not internalized it. The three sweep cases only needed `map` to contain, and that
one-line patch passes every test we own; measured against the corpus it would still have been
wrong in four places.

*AP41, second instance — same day, and it is the sharper one.* The preflight was barely a day
old when a case it does not cover turned up: building this repo from a **git worktree**.
`IN_CONTAINER` hard-coded `-w /src/entity-systems/entity-workbench-go`, so the checkout had to
be **named** that — true for every developer alive, false for any worktree, and worktrees are
how automated tooling checks out a range of commits. Reproduced with one named `wbg-unit-042`
beside a real `entity-core-go`:
**`make preflight` → OK, `make build` → `No rule to make target 'build-native'`.** Two things to
take from it. First, podman **creates** a missing `-w` directory instead of refusing, so `make`
lands in an empty tree and reports a *missing target* — the error names the Makefile, and the
defect is the placement; a wrong-looking error that points at the wrong layer is worse than a
crash. Second, and this is why it belongs under AP41 rather than beside it: **the instrument
built for exactly this problem passed.** `preflight` asks "is the sibling present"; the sibling
was present. The check was correct, current, and called — and still silent, because *a check
answers the question it was asked, and the question can be the wrong one.* So the AP41 rule
extends: naming the caller is necessary and not sufficient; also name the **failure you believe
it prevents**, and then produce that failure and watch it fire. Repaired by removing the
constraint rather than documenting it — `REPO_DIR := $(notdir $(CURDIR))` — on the principle
that a constraint you have to remember is one you do not have.

*AP41, third instance, and the one we could not have found ourselves.* A publication check that
this repo cannot run flagged three internal infrastructure names in `AGENTS.md` — the file that
had just joined the published keep-list. **Our own scan of the same tree returned zero**: it was
complete for every rule we held, and the rule that mattered was not one we held. The AP41
phrasing needs no change to cover it, only the emphasis — *an instrument nothing **can** call*
is the same defect as one nothing does call, and it is worse, because the party that must fix
the finding is the one structurally unable to produce it. **The tell is a rule set that lives in
one place and a remedy that lives in another**; when a check's knowledge and a check's repair
are separated, the separation itself is the defect to name, and whoever holds the knowledge owes
either the rule or a schedule. The local half is ours and is actionable today: **declaring a
document changes what "internal" means about it.** `AGENTS.md` is written for an internal
audience, so internal paths are what it is *made of* — the manifest edit that publishes it is
not finished until the file has been re-read as a stranger.

*AP15, second instance — and this one is INSIDE a test, which is why it survived the first fix.*
`TestAxis1Equivalence_Differential` sweeps 300 generated cases across two engines and called
`t.Fatalf` on the first divergence. So for three days this repo's status log, its published
CHANGELOG and every report routed outward said **one** failing case. Removing the early exit
showed **three** — 9, 28 and 79 — all the same class, and cases 28 and 79 had never once been
evaluated because case 9 killed the run. Nothing was concealed and nobody was careless: the
number came from a runner that stops.

**AP15 already names this exactly** — *a blast-radius number from a fail-fast runner is a lower
bound* — and we had enforced it at the `make` layer (`test-each` exists precisely so the correct
thing is also the easy thing) while leaving the identical defect one level down, inside a test
that is itself a sweep. **The rule is about fail-fast reporting, not about `make`**, and that is
the correction: wherever a loop over N inputs reports on the first bad one, the count it yields
is a lower bound and must be labelled as one. The tell is `Fatalf`/`break`/`return` inside a
range over cases, corpora, fixtures or files.

The sharper form, for a *known* defect: **a gate that stops at the first instance of a known
problem cannot tell you how big the known problem is** — and a known problem whose extent is
unmeasured is one nobody can size, schedule or notice growing. The repair pattern that came with
it is in `axis1_equivalence_test.go`: collect all divergences, waive a *signature* rather than a
case number, pin the instance set so a fourth is not absorbed as "the known bug", and fail when
the set empties so the waiver reports its own obsolescence. All four branches were run and shown
firing before commit.

*Enforcement (AP41):* `Makefile`'s `preflight` target, a prerequisite of `build`, `test`,
`test-each`, `lint`, `gui`, `gui-build` and `shell-build` (so also `run`, `demo`, `shell`). The
predicate is `SIBLING_PRESENT`, defined once and used by both `preflight` and `doctor`. It is
two stat calls, host-side, so it refuses before podman is invoked, and it is a no-op inside the
container where the sibling is bind-mounted by construction. Verified in **both** directions
before commit — silent exit 0 with the sibling present, and the full clone-and-place message plus
exit 1 under `make preflight PARENT=/tmp/no-such-parent`. *(The negative case is the whole
point; a refusal never shown refusing is AP38's lesson in a Makefile.)*

*AP42, second instance, and the polarity is reversed — an omission, not a false claim.* The
manifest declared 22 documents and did **not** declare `AGENTS.md`, `AGENTS-STANDARD.md`,
`CHANGELOG.md`, `CLAUDE.md`, `CODE_OF_CONDUCT.md`, `CONTRIBUTING.md`, `SECURITY.md` or the
rolling status log — **seven of which were already published.** The manifest is a keep-list, so
undeclared is not "not yet published", it is **removed from what is published**: the next
release would have deleted `SECURITY.md`, the vulnerability-reporting address, from a public
repo. The omission also made the published tree fail its own agent-guidance conformance check,
for two files that exist here and were merely filtered out of it. **The generalization is the
one AP42 already names, with a harder edge: a keep-list omission is an act of deletion against
anything already public**, so the manifest must be reviewed against *what is currently
published*, not only against what the tree contains — the two move independently, so the answer
changes without this repo changing. Measured rather than taken on report, and re-measured after
the fix.

*Enforcement (AP42):* `python3 <arch-tools>/spec-tool/cli.py pins --root .` reads the manifest
and is already run at every release cut, which makes the manifest's **existence** checked; what
is not machine-checkable is whether a blurb still describes its document. So the enforcement is
placed where it can actually fire: the close-out review question in §3 now asks it directly —
**if this diff changed a D, AP, P or boundary count, or added a doc another published doc cites,
`CANONICAL-DOCS.toml` is part of the diff.** Naming it there rather than inventing a linter is
deliberate; a gate that parses English blurbs for arithmetic would be the theatre §5 warns about.

*Enforcement (AP39):* `entitysdk/query_index_restart_test.go` — writes through one peer, closes
it, reopens the same sqlite path and asserts the query handler still matches, with the
`Store().Get` check alongside so the test says *"index empty"* and not *"tree lost it."*
**Mutation-checked before commit**: with the `Rebuild` call disabled it reports 0 matches.
The startup cost the repair buys is itself measured, not assumed —
`query_index_rebuild_bench_test.go` puts the size-dependent component of peer-open at
**~8.7 µs/entity, linear** (15.7 ms @ 100 · 23.1 ms @ 1k · 102.5 ms @ 10k), i.e. ~9 s at a
million entities. That number is the standing argument for backlog row **PR-1** (a SQLite-backed
query index against the store's own `*sql.DB`, which `SqliteStore.DB()` exists to permit): the
rebuild is the correct fix for *correctness* and a deferral on *shape*, and the two should not be
allowed to blur.

*Enforcement (AP40):* `shellcmd/cmd_compute_size_test.go` encodes each case through `put`'s own
`json.Unmarshal` → `ecf.Encode` path rather than building values in Go, so the bytes under test
are the bytes `put` stores. It carries a premise-guard that logs if a put-written size ever stops
round-tripping as `float64` — the way this class of test goes vacuous is the encoder moving under
it, silently making every case pass for the wrong reason.

*Enforcement (AP38):* `programs/life_edit_test.go::TestLifeEdit_RegenIsNotATranslation`, with
`lifeBestCyclicMatch` as the instrument — best agreement over every cyclic shift, which is what
an elementwise comparison structurally cannot see. It gates in three places: two regens through
the **running host** (the way the button is actually pressed), an oracle sweep across generation
gaps 1…1000, and the population-σ check. Thresholds are calibrated, not guessed — over 2500 board
pairs the defective hash scored 0.953–0.992 and the fixed one 0.578–0.734, so the 0.85 cut has
margin on both sides; the gate was **run against the old hash and shown to fire on all seven
gaps** before it was committed. *(A regression test never shown red is decoration.)*

*Enforcement (AP36 + AP37):* `avalonia/tests/Workbench.Headless.Tests/ProgramPanelInputTests.cs`
is the crossing test — real `MouseDown`/`MouseUp` at the d-pad's hit-tested coordinates, through
Avalonia's own dispatch, asserting on **program state** (the cursor's cell index, read out of the
rendered display list) rather than on any UI property. Its diagnostic case reports each stage of
the route — hit test, tunnel, bubble, bubble-with-handled — *in the failure message*, so the next
break says which layer dropped the press. Go side: `programs/host_input_queue_test.go`, whose
`TestHostInput_SubTickClicksReachAClockedProgram` drives a **running clock** from outside, the
one thing `life_edit_test.go`'s `press` helper (write, then `tickOnce()` yourself) structurally
cannot do.

*Enforcement (AP34):* `make -C avalonia smoke-xvfb-click GDB=1` runs the app under gdb with
`handle SIGSEGV stop print nopass`, so the first fault is caught before the re-raise, and the
target prints `si_code`/`si_addr`/rip/the guard-page mapping. `make -C avalonia crash` now
prints the triage discriminators (GPU-module count, libbridge frame count, si_code) with the
SI_KERNEL caveat inline, and runs the managed half inside the builder image instead of
invoking a tool on the host that could never have worked.

*Enforcement (AP35):* `smoke-xvfb-click` and `crash-hunt` are the input-path gates, listed in
`AGENTS.md`'s build-and-test section beside the suites. Clicks are seeded and every coordinate
is logged to `clicks.log`, so a crashing run replays with `CLICK_SEED=n` rather than being
retold as a story about randomness.

*Enforcement (AP33):* `cmdPut` joins `args[2:]`, and refuses a payload that opens with `{` or
`[` and does not parse — with the fix in the message, because the shell's `SplitArgs` strips
quotes as *shell* quoting and the honest instruction is "single-quote the whole payload".
`TestPutTakesTheWholePayloadNotTheFirstToken` and
`TestPutRefusesBrokenJSONRatherThanStoringAString` are the gates.

*Enforcement (AP31):* `BrowseGo` copies with `addr := C.GoString(cAddr)` above the
`browseNavigate` call and the reason is in the body, not a commit message. The behavioural
gate is `BrowserPanelTests.Open_By_Name_Renders_A_Page_With_The_Whole_Chain`, which asserts
the error line is **empty** — a panel that silently navigated nowhere fails it.

*Enforcement (AP32):* `BrowseRender`'s envelope carries `ops`, and `BrowserPanel.Settle`
takes the pre-call value and waits for it to pass. The counter is on the **bridge**, not the
panel, because the panel is the layer that cannot see when the goroutine started.

*Enforcement (AP29):* the walk lives in `fetch/consume.go::Consumer.Walk` with the reason in its
doc comment, and `publish`'s `TestConsumeWithholdingInteriorNode` withholds **one interior CHAMP
node** from an otherwise perfect emission and requires `ErrIncompleteWalk`. A best-effort walk
passes that test with fewer keys and no error, which is exactly how it would ship.

*Enforcement (AP30):* `fetch.AbsolutePrefix` implements §3.3's table as a table, and
`TestAbsolutePrefixResolvesAllThreeShapes` pins all three rows — including the universal case,
whose trim is a **no-op** and which must therefore *not* be peer-joined. The third shape is also
measured live: `entity-core-go`'s federation origin publishes `prefix: "system/"`, and
`make crossimpl-go` reconciles every committed key through it.

*Enforcement (AP26):* `TestRendezvous_SubstrateNeedsNoListener` stands up a peer with **no** `ListenAddr`,
asserts the substrate is present and a backend registers on it — and carries a **control arm**
(AP23) asserting that a peer asking for neither a listener nor discovery still has no substrate, so
the fix cannot be satisfied by making it unconditional. `Extensions.Discovery` is the explicit
door; its doc comment names the reason so the gate is not re-added as a tidy-up.

**Neither AP25 nor AP26 is promoted, and the count is the reason.** Each has bitten **once**. The
neighbouring instances are different failures: AP19 is a *test* that could not tell two rules
apart, AP22 is a guard keyed on familiarity rather than a property. If a second enforcement-point
error lands — a check placed where its subject is unobservable — it earns a discipline then.

**Evidence for D21, worth recording where D21 lives.** Both packets were addressed to
`entity-core-go`; neither named us in its `To:` line; §7 of the first says explicitly *"not yours
to chase."* The rule that says *a packet changing a table, a default, or a MUST is read the same
session regardless of who it is addressed to* is the only reason this was found before it reached
a user, and it was found on the session-start step rather than by feature work tripping over it.

---

**D27 — AN EXPLANATION THAT CLOSES A QUESTION IS A CLAIM WITH NO EXPIRY
DATE.** Prose explaining why something cannot, need not, or will not be
done removes it from review permanently. A `TODO` invites work; a
well-written rationale ends the discussion, and nothing in any process
re-opens it.

*Earned on three instances in three shapes.* AP45: a doc comment
recording that `entity-deployment.json` held nothing worth reading, which
stood while we opened the wrong front page on a domain that declares one.
AP66: `CrashDiagnostics.cs`'s header stating that the render thread was on
an insufficient alternate signal stack and *"nothing in this file fixes
that"* — accurate, unactioned, and the thread the next crash landed on.
AP65: `USAGE-SHARE-A-FOLDER.md`'s known-limitations bullet explaining that
existing files do not replay, which read as a decision rather than as the
core feature being absent, and was mirrored into the verb's output and
into a test's premise.

The rule: **when you write down why an absence is correct, you are
choosing that nobody will look again.** Prefer a flag that says *unknown*
over prose that says *unknowable* (AP45); prefer a failing test over a
paragraph; and when a limitation is genuinely accepted, state what would
change the answer and what it would cost, so a later reader can price it
instead of re-deriving the reasoning that dismissed it.

*Enforcement:* the periodic audit's process review greps this repo's own
canonical docs and header comments for the dismissal shapes — "nothing
here fixes", "not covered", "does not yet", "no way to know" — and each
hit is re-measured rather than re-read. Both defects found on 2026-09-02
were sitting in that grep, in-tree, accurate, and unexamined.

---

**D28 — AN ADOPTION CHECKED ONLY AGAINST WHAT YOU ASKED FOR IS HALF AN
ADOPTION, AND THE OTHER HALF IS WHERE THE NEW OBLIGATIONS ARE.** When a
proposal of yours folds into a spec, there are two diffs. The first is
*what it carries of your feedback* — gratifying, easy to check, and the
one a session actually checks. The second is *what the fold ADDED that
you never asked about*, and that is where the new MUSTs, defaults and
moved tables live. **Closing the row on the first reads identically to
closing it on both.**

*Earned on two instances in different shapes, both of them folds we had
asked for.*

**AP122, the R-10 `rendezvous` fold.** The tracker row said *"Folded
2026-08-20. `EXTENSION-DISCOVERY` 1.0 → 1.1 carries all four of our build
findings"* — **true, and verified at the time.** The same commit
(arch `1302003`) added **§3.0.1 rule 5**, a reap rule that *names
`rendezvous` as its first instance* and forbids a local grace window on
top of the carrier's. We have never satisfied it. For twelve weeks
`entitysdk/rendezvous.go` went on asserting *"the §6 fold has not landed
… no §5.5"* — **while the tracker in the same tree said it had** — so the
re-derivation trigger the file had correctly written for itself could not
fire from the one document that knew. Worse than inaction: the file
carried *prose arguing for the behaviour the new rule forbids*, which is
how a divergence survives a review (D27's shape, pointed at a spec).

**A-1, the `transports` reading.** The ruling we had asked for
(`EXTENSION-REGISTRY` §246) landed **before we filed the ask** and we did
not know. Arch's own framing is the sentence to keep: *"the pattern is
not that you should grep harder; a ruling that lands in a spec is
invisible to the seat that asked for it unless someone says so."* Same
lesson, opposite end: there, the fold arrived and nobody told us; here,
we were told and checked the half that flattered us.

The rule: **when a fold lands, diff the document both ways, and record
the added half even when you cannot act on it.** A rule you cannot
satisfy is written at the constant that violates it, with the reason and
the upstream ask — not dropped, and not argued against in prose.
`AGENTS.md`'s existing *"a spec change that moves a table, a default, or
a MUST is read the same session it is found"* covers the arrival; this
covers the absorption, which is the step that has now failed three times.

*Enforcement:* `entitysdk/spec_version_pin_test.go` — every spec this
repo has re-derived against pins the **version it was read at**, and the
gate fails when the sibling document's `**Version**:` header moves past
it, naming the old reading and refusing the bump-the-number fix. The
header moves, which is what makes it checkable (AP120). Paired with
`TestSpecVersionPins_DetectorFires`, because a pin that matches proves
nothing about a comparison that might not notice (AP110), and with a
**named skip** rather than a silent pass when the sibling tree is absent
(*could not look* is not *nothing to see*).

**D29 — A FUNCTION THAT CAN FAIL AND CANNOT SAY SO IS A DEFECT IN THE
SIGNATURE, AND THE SIGNATURE IS THE ONLY PLACE IT IS FIXED ONCE.**
*Could not look* is not *nothing to see*, and *did not land* is not
*landed*. We have held that rule for months and fixed it **at the call
site** every time — which is why one defect kept coming back wearing a
different domain. The rule binds the **type**: a read answers *held*,
*not held* or **error**; a write answers *kept* or **refused**; a liveness
query answers *held*, *not held* or **error**. **A `(T, bool)` return, or
a bare `bool`, cannot express any of the three**, and no amount of care at
the call sites repairs it — the next backend, the next caller and the next
session reintroduce it for free.

*Earned on three instances, in three substrates, escalating in
consequence — and confirmed by a fourth in the authorization domain
(2026-11-23), which is the first time the rule was applied BEFORE the
bug rather than after it.*

**The fourth — a policy entry, and the rule arrived first.**
`workbench.LoadAccessPolicy` answered `(AccessPolicy, bool)`, and over
that bool *absent*, *wrong type* and **bound-but-unresolvable** were one
answer. `APP-CONVENTION-SHARE` §3.1 Am. 2 says a sharer that cannot read
a member's entry **MUST NOT write it** — because `configure` replaces, so
a write over grants we cannot see removes them **without revoking them**,
and then reports the member's access ended. ⭐ **Nothing had failed yet:
the signature was changed because the rule said to, and the arm that
proves it seeds a dangling binding the product has no way to produce on
purpose.** That is what a ratified discipline is for; the three instances
above were each repaired after the fact.

**AP33 — a decode.** `present-but-undecodable` rendered as *not found*;
repaired by one `HasPrefix` at the site, and the comment recording the
rule still sits at `shellcmd/cmd_folder.go:144`.

**AP119 — a filesystem, and destructive.** `SweepMount` tolerated
`fs.ErrNotExist` on its root walk, so an unplugged drive produced an
empty disk set, every path under it was *"provably absent"*, and a whole
shared folder was unbound in one pass with `err == nil`. Three bindings
in, three removals out, success reported. Repaired at the site. The row's
own note says the distinction had been earned **twice at the reporting
layer** and *"had never applied to an actor"* — which is the moment the
signature should have changed and did not.

**AP125 — storage, and it reached a person.** `entitysdk.Store.Put`
discarded `LocationIndex.Set`'s error, so a bind failure returned
`(hash, nil)` and the console printed **`markdown saved`** for a document
that never bound. **core-go's `Set` returns an error** — unlike
`entity-core-rust`'s, which returns `()` — so the channel was there and
this tree threw it away, in **thirteen** places.

**The cohort says the same thing from two substrates, which is what makes
it a type rule rather than a style preference.** `entity-core-rust`'s
`LocationIndex::set -> ()` means no rust store can refuse a **bind**;
core-go's `Remove(path) (hash.Hash, bool)` means no go store can refuse an
**unbind**, and `tree:delete` answers **`404 not_found`** for a failed
`DELETE`. Neither is a careless call site. Both are signatures.

**The corollary that is the actual discipline**, because it is the part we
kept getting wrong: **a rule stated about an ANSWER is enforced at every
site that answers; a rule stated about a SIGNATURE is enforced once.**
When a review finds the third instance of one confusion, stop repairing
instances and go change the return type — and where the type belongs to
somebody else's tree, route it and say what you did in the meantime, with
the workaround's expiry named.

*Enforcement:* `entitysdk/fallible_write_discipline_test.go` —
`TestNoStoreWriteDiscardsItsErrorSilently` reads **code**, not prose
(AP123), and fails on a bare-statement call to any fallible store write
with no assignment, no `return`, no condition and no explicit `_ =`. The
explicit discard is allowed on purpose: it is a decision a reviewer can
see and argue with, which is the whole difference from silence. Three
properties were built in from the first run, each earned by a gate in this
catalog that lacked it: **exemptions are an explicit list with a written
reason**, never a narrowed corpus (a narrowed corpus goes blind to a
receiver nobody thought of and prints identically to a clean run);
there is an **anti-vacuity floor** on the pre-exemption match count; and it
was **mutation-checked both ways** before being believed. ⭐ **It earned
its keep on its first run** — a hand audit of the same tree had found
**seven** sites (`Store.Put`'s own discard plus six in `workspace_state.go`)
and the gate immediately found **six more**, including three binds inside
`register_handler.go`'s compensator sequence (where every `cs.Put` was
checked with a rollback and the three `li.Set`s that can actually fail
were not) and three in `identity_bootstrap.go`, where a silent bind
failure leaves a peer believing its own identity is bound.

## 5. Promotion criteria — when does something become a discipline?

Disciplines are **promoted on bug-evidence, not speculation.** The
rule is:

- A pattern that bit us once goes in the anti-pattern catalog (AP).
- A pattern that bit us twice, in different shapes, becomes a
  discipline (D).
- A discipline added on speculation ("we should probably...") has
  to either be earned within one release cycle or removed.

D12-D17 were earned by the eight crash-hunt commits. D18 was earned
by two explicit feedback episodes (different shapes, same lesson:
the boundary between substrate and presentation is structural, not
stylistic). **D19 was earned by AP10 plus the watch-hub crash of
`b3848c1`** — two arguments-from-source, a session apart, each correct
about the function it read and wrong about the operation; different
subsystems, same shape. **D20 was earned by AP13 plus the connectivity
scoping** — two estimates priced against our own tree instead of the
substrate. **D21 is AP12 promoted**: a packet addressed to us went
unopened, then a packet *cc'd* to us went unopened and took a landed
refusal down with it — same lesson, and the second shape is the one the
first fix's own wording excluded. **D22 was earned by AP17 plus AP21** —
a kernel equivalence claim tested on return values, and our own CDN
corridor tested one half at a time; different repos, different layers,
one shape: a contract asserted from each side separately is asserted by
nobody. **D23 was earned three times before it was written** — the name
arc (handler never registered in `shellboot`), the handler browser
(model complete, only tview drove it), and `PeerLiveness` (exported,
never referenced). Two of the three were found by audit rather than by
test, and the promotion criteria above call for ratification at two; the
third is the one that says the sweep belongs in the audit procedure
rather than in anybody's memory.

---

## 6. Enforcement surfaces

| Discipline | How enforcement happens today | What we owe |
|------------|-------------------------------|-------------|
| D1-D11     | Code review, this charter cited | (inherited from entity-OS) |
| D12        | `recoverToErrorEnvelope` defer on every cgo export; `GCHandle.Alloc` paired with every delegate handed across | grep checks in CI |
| D13        | Adaptive emit pattern in `MarkdownViewPanel`; PanelLog breadcrumbs | Pattern catalog (Step 3) |
| D14        | Single `Bridge.Decode` chokepoint; envelope schema | Schema doc in `MODEL-AVALONIA-RUNTIME.md §6` |
| D15        | Per-block split + chunked emit in MarkdownView | Cross-panel pattern application (PHASE-I-RELIABILITY-PLAN #5-#9) |
| D16        | Four-tier test taxonomy (planned) | `TESTING-STRATEGY.md` + CI gate naming the tier |
| D17        | `DEPLOYMENT-DIRECTION.md §1` already names wipe-and-rebuild | PR template prompt |
| D18        | `make build` + `make test-workbench` exercise both renderers' inheritance from `workbench/*Model`. Renderer files (`console/*.go`, `avalonia/frontend/Panels/*.cs`) review-gated against owning local state. | `make` target that explicitly runs the two-renderer build matrix and reports which renderer broke first; eventual lint that flags state owned by a renderer file. |
| D23        | **`make reachability`** — both sweeps, exits non-zero on the first orphan. Green at 2026-08-20 after the liveness wiring. Plus panel-mount tests asserting the handle + envelope for each bridge surface. | Join it to `check` once it has survived a few sessions without a false positive; today it is a target you run, not a gate that blocks. |

The CI / tooling enforcement (greps, gates) is downstream work — the
charter has to land first, then we wire enforcement to it.

---

## 7. What this charter does NOT do

- **Does not specify implementation.** The disciplines say what
  invariants hold; `GUIDE-AVALONIA-PANEL-PATTERNS.md` says how to
  achieve them; `MODEL-AVALONIA-RUNTIME.md` says what the platform
  actually does. Three docs, three jobs.
- **Does not freeze the rule set.** Disciplines are promoted on
  evidence (§5). When the platform changes (Avalonia 12, Wayland
  default, .NET 10), invariants change with it. Edit this file in
  place.
- **Does not absolve responsibility.** A passing review-question
  checklist doesn't make a bad design good. The questions are
  necessary, not sufficient.

---

## 8. Reading order

For a new contributor (or a future-self cold start):

1. **This file** — the rules.
2. `MODEL-AVALONIA-RUNTIME.md` — the platform we're standing on.
3. `GUIDE-AVALONIA-PANEL-PATTERNS.md` — the recipes.
4. `TESTING-STRATEGY.md` — what each test tier proves.
5. `LOGGING-CONVENTIONS.md` — how to leave a trail.

`AGENTS.md` at the repo root points here as the entry point for any new
Avalonia-side architectural work.

---

## 9. Pinning

When a discipline shifts, edit this file in place. The charter records
the rules.
