# `crossimpl-rust-registry-federation` — provenance

**Another implementation's bytes. Do not regenerate, edit, or reformat them.**

> ## ⏳ CUT 2026-11-04 · **EVERY BINDING IN HERE EXPIRES 2027-10-02**
>
> Not arithmetic on the cut date: `issued_at` is pinned upstream at
> `1790899200000` (**2026-10-02**) with a 365-day TTL, so the expiry is a
> property of the bytes and does not move when we copy them. After
> **2027-10-02** the four `shellcmd` browse tests, `workbench`'s browse and
> registry-differential tests and `fetch`'s registry tests go red at `binding
> freshness` — **because the date changed, not because anything broke.**

## What it is

A copy of `entity-browser-rust`'s **committed** cross-impl vectors corpus,
`tests/fixtures/registry-federation`, taken on **2026-11-04** at their `dev` @
`22fc4a64`; the corpus itself was last written by their `dbbc0f3e`. It is a full
local federation as their browser emits one: four content domains, each
published under its own key, plus a registry binding one name to each. A
consumer starts holding exactly one string — the registry's peer-id — and
reaches and checks everything else.

**It is byte-identical to that directory**, bundle included, and that is the
point rather than tidiness:

```sh
diff -r ../entity-browser-rust/tests/fixtures/registry-federation \
        fetch/testdata/crossimpl-rust-registry-federation
```

A clean diff is the whole provenance claim. The previous fixture could not make
it — see below — and this file lives *beside* the corpus rather than inside it
so that the command above stays clean.

## Why this replaced `crossimpl-rust-federation/`

The fixture it supersedes was a copy of their `dist-federation/`, which **is
gitignored on their side**, so *no commit in any repo contained those bytes*.
Its own README said as much and named the consequence: the revision it cited
*"names the tree they were cut beside rather than one that holds them."* Two
things followed, and both bit:

- **Drift in it was undetectable.** There was nothing to diff against. The same
  shape cost this ecosystem once before, when a compute corpus drifted 330 →
  343 files with nobody the wiser.
- **It expired on 2026-09-20** and stayed red for six weeks. Its bindings
  carried the 30-day operational default, which is the right posture for a live
  name binding and the wrong one for a fixture.

Upstream fixed both ends, crediting this repo's `B-15` for the second: the
corpus is committed (bytes pinned, still regenerable with `make
federation-vectors`), and its TTL is 365 days because **a corpus whose job is
provenance is diffed, not dialled** — freshness rides a release cut, which is an
event somebody is present for, rather than a timer nobody is.

## Re-cutting

In `entity-browser-rust`:

```sh
make federation-vectors          # regenerates tests/fixtures/registry-federation
```

Then copy that directory over this one and update the three facts at the top of
this file: the cut date, the expiry, and the upstream commit. `ISSUED_AT_MS` is
pinned in their `Makefile` beside `FED_VECTORS_ISSUED_AT`, because `issued_at`
rides every binding body and therefore decides every binding hash and the whole
trie shape — unpinned, two emissions of identical content produce two different
corpora and nothing can be diffed.

## What did and did not change in the re-cut

**Unchanged, so no expectation moved:** the registry peer-id and all four
`name → peer-id` bindings, which is the whole hop-1 resolution path.

| name | peer-id |
|---|---|
| `entitychurch.org` | `2KGTrr4LxfFJjUBUD74XJZoze74TrQFpXqWA19qeskz9sS` |
| `protocol.entitychurch.org` | `2KAdu6wwTNAoQiqXmN93vbjHxk3QosG7hxhXGZtN8wZF31` |
| `docs.entitychurch.org` | `2KFRBJ9feEPCZZiNaCEKsCAVkGkp1htWZk9a8jz5n5D2sS` |
| `lab.entitychurch.org` | `2KEb7HgmoCRF1VpNeCYusiubnn94ke4uK1hUxBcQ1PTtNA` |
| registry (**the pin**) | `2KBLkCxvkgobuauPA6zPfKarpuRRnnWHL98n8Gv1GNmybr` |

**Changed:** the page content and signed roots of the four domains, and the
corpus now carries the wasm/js/html bundle the old copy dropped. Nothing we
assert on moved with it — the browse tests assert on what an operator is *told*
about a page (address, authority, scope of each verdict), not on the prose of
the page — and all four suites were green on the new bytes without an
expectation edit.
