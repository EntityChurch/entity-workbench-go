# Docs & publication

CANONICAL-DOCS.toml as a published artifact and a keep-list, and where project state actually lives.

> Memory, per `AGENTS.md`. Every entry below was paid for by a defect that shipped or
> a measurement that contradicted what we believed. Find by symptom; the mechanism is
> stated before the fix, and `file:line` references point at the code, not at prose.

---

- **`CANONICAL-DOCS.toml` is a published artifact, not configuration** (AP42). It is the whole
  interface to the release pipeline — we declare, it publishes ([ADR-0031]) — and its `blurb` is the prose a
  public reader gets **instead of** the document. Two rules, both earned on 2026-08-24: **(1) a
  blurb describes, it does not count** — every numeric range in it had gone false (D1–D23 for
  D1–D24, AP1–AP27 for AP1–AP40, "six-boundary" for seven, P0–P6 for P0–P7) plus a `github =`
  org that does not exist, because a `.toml` gets read as config and skipped by review; **(2)
  declaring a doc is part of adding it** — `AGENTS.md` is public and told the reader to open
  `DOCTRINE-CRASH-FORENSICS.md`, which was undeclared, so the instruction shipped broken. If a
  diff changes a count a blurb restates, or adds a doc a published doc cites, the manifest is
  part of that diff. **(3) An omission in a keep-list is an act of DELETION** — undeclared means
  dropped, so a root doc that is already on public `master` and missing from this file gets
  *withdrawn* at the next release. That was live on 2026-08-24 for seven files including
  `SECURITY.md`. Review the manifest against **what is currently published**, not just against
  the tree — the two move independently, so the answer changes without this repo changing.
  Compare a filtered export of `dev` against the published remote (**never a local `master`** —
  it drifts from what is actually published and answers this question wrong). The procedure and
  the local tool paths belong in your git-ignored `AGENTS.local.md` / `.agents/`, not here.

  **(4) Declaring a doc changes what "internal" means about it.** `AGENTS.md` is written for us
  and is *published*, and internal infrastructure names are exactly what an internal-audience
  document is made of — several had to be rewritten out of this file on the day it was declared,
  **and more had to come out on 2026-08-25**, which is the part worth learning from. What
  survived the first pass was everything that read as *engineering*: another team's incident
  history, their process, packet identifiers, who miscounted what. It was all true and all
  useless to the reader it was being shipped to. **A machine-local or internal path belongs in
  the git-ignored `AGENTS.local.md` / `.agents/`** ([ADR-0020]), never here. Assume you
  **cannot** self-check this category in one pass — the second reading is the one that finds it,
  and the test is not "is this true" but "is this the reader's business."

  Note rule (5) below already said this and was written to be applied to `docs/STATUS.md`. It
  binds every declared file, this one included. **A rule stated in a document does not exempt
  that document.**

  **(5) The rolling log is about this project.** `docs/STATUS.md` publishes; it carries our tree
  state, our defects, our decisions. Coordination with other teams — their processes, their
  tooling, their internal state — is **theirs**, and goes in `docs/status/` or a `reviews/`
  packet, neither of which publishes. "It explains why we changed a file" is not an exception;
  say what we changed and why it is right for this repo.
- **Don't synthesize project state from `git log` or top-down code reading** — use the
  framework + latest status snapshot + the newest `docs/status/HANDOFF-*`. **There is no
  roadmap doc and there has never been one** — this file named a
  `REPOSITORY-WORKSPACE-ROADMAP.md` and `PHASE-*-PLAN.md` for months and neither exists, which
  sent every new session looking for a file to orient from. "What's next" lives in the newest
  handoff's recommended-order section and in `STATUS.md`'s "Waiting on"; one direction doc per
  topic covers the rest. Corrected 2026-08-20, by audit.

## ⛔ 189 of 193 commit citations on our PUBLISHED surface are unreachable to the reader they are for (measured 2026-11-17)

Found by running the check `AGENTS.md` tells you to run *"after adding any commit citation to a
canonical doc"* — which is how this was noticed at all, rather than by anything failing.

```
python3 ../entity-system-arch-tools/spec-tool/cli.py pins --root .
→ 55 declared doc(s), 55 scanned, 193 short-SHA citation(s) considered
  — 189 unreachable by a reader of `master`.
```

**[ADR-0012] Am. 1** says a commit SHA in a canonical doc MUST be reachable from `master` or a
release tag, because published commits are authored fresh at the release boundary ([ADR-0027]) — so
a `dev` SHA in a published file **resolves to nothing for the reader it is addressed to.** Nearly
every citation we have is in that state, across `docs/architecture/` and `docs/agents/memory/`,
both of which are declared `publishes = true`.

⚠ **Re-measured 2026-11-28: it is now 221 of 225, and `docs/STATUS.md` alone carries 137** (133
unreachable, 4 resolving in no repo searched). The entry's number was right when written; the
direction of travel is the point — the corpus grows every session that records a finding against a
`dev` tip, which is every session. ⇒ **Nothing here is a new finding, and this line exists so the
next reader does not spend a measurement establishing that the count moved.** The disposition below
is still the operator's and is still unmade.

⚠ **Re-measured 2026-12-03, at the release boundary: 224 of 228, across 18 declared documents, with
`docs/STATUS.md` alone carrying 140.** Run as the pre-cut check this entry's last line asks for.
**`--gate` exits 1**; reader mode still exits 0. The five next-largest after `STATUS.md` are
`DISCIPLINE-CHARTER` 33, `MODEL-AVALONIA-RUNTIME` 14, `TESTING-AND-SWEEPS` 14,
`DIAGNOSTIC-DIRECTION` 4, `GUIDE-AVALONIA-PANEL-PATTERNS` 3. ⇒ **Still not a new finding, still not
a regression, and deliberately NOT ruled before the cut** — option 1 is a release-surface act and
the operator is the cut gate. **Named to arch in
`ROUTING-2026-12-03-a-entity-system-architecture-ALL-FOUR-OF-OUR-ASKS-ARE-ANSWERED-NOTHING-IS-OWED-BEFORE-THE-CUT-AND-THE-SWEEP-IS-RE-MEASURED-GREEN-AT-THE-0-11-0-KERNEL`
§5**, so that a seat reading our silence does not read it as a clean gate — which is the one thing
this condition is good at looking like.

**What this is and is not.** It is not a gate failure: `pins` exits 0 in reader mode and nothing
runs it with `--gate`. It is not new, either — the two newest additions to
`docs/agents/memory/SDK-AND-STORE.md` are 1 of the 189, and the pattern predates them by months.
**It is a published-surface defect of a kind no diff shows you**, because adding a SHA to a living
doc looks exactly like adding a SHA to an internal one.

**Why it is not simply scrubbed, and why that is a decision rather than a backlog item.** The SHAs
are load-bearing *internally* — they are what lets the next session re-derive a finding against the
substrate it was measured on, which is the whole job of a memory topic. The two honest dispositions
are in tension and the choice is the operator's:

1. **Re-declare the memory tree `[[living]] internal = true`** — the disposition `AGENTS-STANDARD`
   names for *"memory that carries finding ids, sibling paths and gate names"*. ⚠ But these files
   are **already public**, and a keep-list omission *"is an act of deletion against anything already
   public"* — so this is a release-surface act, not a tidy-up.
2. **Keep publishing and cite by content** — a release tag, a content digest, or the symbol + file
   with no SHA. Editorial work across 55 documents, and it costs the re-derivation the SHA buys.

⇒ **Until that is ruled: when you add a citation to a declared doc, add the measurement date and the
symbol/path beside the SHA**, so the sentence still means something to a reader who cannot resolve
it. And **run `pins` before a release cut** — not because it gates, but because nobody else will.

### ⭐ 140 of the 224 were resolved without rewriting a single citation, and the lever was not the pins (2026-12-07)

**Measured: `224 of 228` → `84 of 85`.** `docs/STATUS.md`, which carried 140 of them on its own,
now reports **no findings**. Nothing was scrubbed, re-cited or re-worded.

**What actually happened is that the file stopped publishing the part that had the SHAs in it.**
`docs/STATUS.md` had grown to 12,068 lines / 855 KB, of which 10,096 lines were 181 dated
engineering entries — session records, each one measuring a finding against a `dev` tip of ours
or of a sibling. Those entries were moved verbatim to `docs/archive/status-log/`, declared
`[[area]] kind = "archive", publishes = false`, and the file that is left is 180 lines.

**The lesson is the one thing worth carrying out of this, and it is not about SHAs.** Both
dispositions above treat the citations as the defect — scrub them, or re-declare the tree they
live in. Neither asks the prior question:

> **Was that content ever addressed to the reader it was publishing to?**

It was not. A reader outside this ecosystem has no use for 181 session logs, and the SHAs were
only the *visible* symptom of that — the measurable one, because a tool existed to count them.
**The unmeasurable half was worse:** the same file's undated lower half asserted
`Maturity: v0.8.0 research preview` and pointed at an August handoff as *"the current tip"* on
the day 0.11.0 was prepared, and no instrument anywhere reported that, because nothing counts a
sentence that has quietly gone false. ⇒ **When a declared document trips a publication check in
volume, ask whether the whole section belongs on the published surface before you edit any of
its citations.** The 84 that remain are in `docs/architecture/` and `docs/agents/memory/`, which
*are* addressed to a reader and where disposition 1 or 2 still applies and is still the
operator's.

**Rule (5) above is what should have caught this and did not**, which is worth being plain
about: it is stated in this very topic, it was *written to be applied to `docs/STATUS.md`*, and
the file went on accumulating coordination bookkeeping for four months anyway. A rule with no
enforcement point does not count — and `pins` was the accidental enforcement point, firing on a
proxy. **The enforcement point now is the size bound declared in `docs/STATUS.md`'s own header
and in `AGENTS.md`:** at 180 lines against a 400-line budget, the next session that tries to
append a session log to it has to notice.
