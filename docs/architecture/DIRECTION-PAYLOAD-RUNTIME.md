# Direction — running application payloads, and why this product currently does not

This workbench **distributes** entity applications and **does not execute** them. It reads a
publisher's catalogue, holds a release, verifies the publisher's signature over it, resolves the
payload bytes through the content namespace the catalogue declares, and serves all of that onward.
It never runs the payload.

That is a deliberate posture rather than an unfinished feature, and this document explains it, says
what adding an execution runtime would actually cost, and sets out the shape such a build would
take if it is ever done. It exists because the question *"shouldn't it just run the app?"* is the
obvious one to ask, and the answer has consequences that are easy to spend a month discovering.

## 1. The split that makes this coherent

The application convention separates two things that intuitively feel like one:

- **Exchange** — listing, holding, verifying, attributing and serving a release.
- **Execution** — running the payload.

A host that cannot run a payload kind is still a **full participant in distributing it**. That is
not a concession in the convention's margins; it is a requirement, stated as a prohibition: a host
**must not** reject a release for being of a kind it cannot run. The release is well formed, the
host holds it, shows it, and passes it on.

So three outcomes have to stay distinct, and a host that collapses the middle one into the first is
non-conformant:

| outcome | meaning |
|---|---|
| **malformed** | the bytes are not a release |
| **held, not run** | a well-formed release this host will not execute |
| **run** | neither of the above |

This product implements all three and sits permanently in the middle one. The operator surface says
so in those words rather than reporting an error, because an error there reads as *"this release is
broken"* — which is the exact inversion the prohibition exists to prevent.

## 2. What the product does today

The whole exchange path is reachable from the shell:

```
app list <publisher>                   what a publisher lists in its catalogue
app show <publisher> <id>              one app: release, attribution, run posture
app payload <publisher> <id> [-out F]  resolve the payload through the declared namespace
app audit                              has this peer become a distributor of someone else's app?
```

Three properties of that surface are load-bearing and are worth stating because they constrain any
runtime added later:

**Attribution is three states, not two.** *Verified*, *no signature reachable*, and *a signature is
present and does not stand for these bytes* are three different facts. The second is a statement
about this reader's reach, not about the publisher's conduct; the third means the bytes and the
signature disagree and nothing should be adopted. They are carried as a typed state rather than a
boolean, and the verified value is only constructible when the check passed — so a surface cannot
present a release as attributed without holding the evidence it came from.

**A resolved payload says it did not run.** The moment the bytes are in hand is the moment a person
assumes something executed, so that is where the posture is stated.

**The product audits itself for becoming a silent distributor.** The convention forbids a host
listing or binding another publisher's app under its *own* application namespace as a side effect
of fetching, caching, previewing or adopting it. That is a refusal implemented by not writing code,
which is indistinguishable from a refusal nobody considered — right up until the commit that adds a
convenience write. `app audit` is what makes it checkable, and it is careful to treat a publisher's
own publication as correct rather than crying wolf on the expected case.

## 3. What a `web-document` runtime would cost

The payload kinds the convention names are `web-document`, `compute-program` and `entity-peer`.
Only the first needs something this repo does not have, and it needs a great deal of it.

**The engine is the smallest part of the problem.** Embedding a browser engine in a desktop
application is well-trodden; what is not well-trodden is embedding one such that an untrusted
third-party document cannot reach anything it was not granted. The convention's `requires`
vocabulary (`eval`, `wasm`, `worker`) describes **capabilities of the runner**, and it **fails
closed**: a host must not run a release carrying a requirement it does not understand or will not
meet, and must not provide a capability the release did not ask for. That inverts the usual
unknown-value rule — elsewhere in the protocol an unknown field is preserved and ignored; here an
unknown requirement is *more* restrictive, not less. A runtime that cannot enforce that distinction
is not a conformant runtime, it is just a browser.

Concretely, the work is:

1. **An isolation boundary that holds.** No ambient network, no filesystem, no clipboard, no
   navigation out, and no capability the release did not list. This is the whole job and the engine
   choice barely affects it.
2. **A capability bridge.** The app's declared requests have to be mediated against what the person
   actually granted, with the grant legible and revocable. The product already has the grant
   machinery; what it lacks is the boundary to apply it at.
3. **Honest refusal paths.** Every refusal has to be distinguishable from a crash and from a
   failure to reach something — the same discipline the attribution states and the filesystem
   refusal codes already follow in this tree.
4. **A second build, a second test matrix, and a second conformance claim.** See below; this is the
   part that is usually underestimated.

`compute-program` is a different and much cheaper proposition, because the compute host already
exists in this repo. Running an authored compute program as an application payload is mostly
plumbing between two things already built — and it exercises the whole exchange path end to end
without an engine. **If the goal is to prove the complete application flow, that is the cheap proof
and it should come first.**

## 4. The shape, if it is built

**It is a separate build, not a flag that changes the default.** One function declares which payload
kinds the build executes, and it is the only thing on the exchange path that would change:

```
host_runtime.go       (default)    → runs nothing
host_runtime_web.go   (web build)  → runs web-document
```

Every reader in the SDK already takes the runnable-kind set as a parameter; none of them has a
hardcoded posture to find and update. That was the point of threading it rather than baking it in,
and it means the exchange plane does not learn which build it is in.

**⚠ The consequence that has to be accepted explicitly, because it is not obvious and it is not
recoverable by testing harder:** *a host that refuses is required to demonstrate the
held-not-run outcome.* A build that runs everything **cannot perform that check at all** — not
because it fails it, but because the check needs a host that refuses. So a single build that
gained an engine would silently retire a conformance obligation this product currently discharges.

Therefore:

- the **default build keeps running nothing**, and stays the one the conformance claim is measured
  on for the held-not-run case;
- the **engine build is a separate, named target**, with its own matrix;
- any published conformance result **names which build it was measured on.**

A test in this repo asserts the default build's posture and fails loudly with that explanation if it
ever changes, so this paragraph cannot be quietly forgotten.

## 5. The recommendation

**Not yet, and `compute-program` first.**

The reasoning, in order:

1. The exchange plane is the part the ecosystem is short of, and this product is one of the two
   hosts that can exercise it. Execution is not the scarce thing.
2. The held-not-run posture is a conformance obligation this product discharges for the ecosystem
   and a runtime-by-default would retire it.
3. `compute-program` proves the complete flow — publish, exchange, verify, resolve, run — against a
   runtime that already exists here, at a fraction of the cost and with no isolation boundary to get
   right.
4. Publishing an application from this product is **not yet possible**: the SDK reads payloads and has
   no authoring path for one. It should be closed regardless of what is decided about an engine.

   > **Corrected 2026-11-06 — this item used to end *"that gap blocks the cheap proof"*, and it no
   > longer does.** The other host that implements the convention gained a writer, so the exchange
   > run can be performed with the roles swapped: they publish a release, catalog, payload and
   > signature; this product reads, verifies against the hash the catalog entry pinned, attributes,
   > holds and presents it; and a third peer then reads it *from here* and attributes it to the
   > original publisher. **None of that needs an authoring path on this side.** What still needs one
   > is the mirror — this product as publisher — and the honest limit is that one direction
   > establishes this reader against that writer and **not** the convention's own fold condition,
   > which is two independent hosts exchanging in both directions plus the third-peer leg.
   >
   > The generalisable half: *a gap on your own side blocks a joint proof only if the proof is
   > symmetric, and this one was assumed symmetric because we proposed it in the direction that
   > suited our blocker.* Reversing the roles was the other party's suggestion, not ours.
5. A `web-document` runtime should be started when there is a reason to run web apps *here* — a user
   need, not a proof. The proof is available more cheaply, and an isolation boundary built to
   satisfy a demo is the kind that holds until someone tests it.

None of that argues against an engine eventually. It argues that the order is: close the publishing
gap, prove the flow with compute, then decide about the engine on its own merits with the exchange
plane already load-bearing underneath it.
