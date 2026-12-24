# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project aims to follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

Nothing yet.

## [0.12.0] — 2026-12-21

**This release builds against `entity-core-go` 0.12.0 and does not interoperate with a peer at
0.11.0 or earlier**, including this project's own 0.11.0. As with the previous release that is
not a choice made here — the kernel's 0.12.0 changes wire answers that 0.11.0 gives, and
`system/revision` in particular is not compatible across the two: a conflict record and a merge
rule both changed shape. Every binary in this repository speaks whatever its kernel speaks, so a
shared folder, a `revision follow` and a `pull` all stop working between a 0.11.0 machine and a
0.12.0 one. **Upgrade both machines together.**

The version is a minor bump because the answer to *does it break anything?* is yes, two ways: the
wire (above), and the exported Go API of `entitysdk` (one function re-signatured). *Breaking* is
measured against the surface this project promises to keep — the shipped binaries' verbs, flags,
exit codes and `-json` output, the exported Go API of `entitysdk`, and the on-disk and in-tree
shapes we author for something else to read back. **No verb, flag or `-json` field was removed or
renamed**, and that was measured rather than assumed: the registered command set is 67 names
before and after, and of `entitysdk`'s exported symbols exactly one changed — every other
difference is an addition. The number continues to track `entity-core-go`, as the README says it
does.

### Changed in ways that can break an existing caller

- ⛔ **Breaking, `entitysdk`: `LowerRecurse` builds a recursive function a different way, and its
  old shape no longer runs on any conformant peer.** A recursive function used to call itself by
  reading its own stored copy back out of the peer's tree. The compute specification now says
  that **code a program reads as data runs with no authority at all** — so a function that found
  itself that way stopped resolving, base case included, the moment a peer implemented the rule.
  It builds the same recursion by giving the function itself as its first argument instead, which
  needs no stored copy and no agreed-upon location for one. *What to do:* the parameters changed,
  so a call site that was not updated **fails to compile rather than changing behaviour quietly**
  — which is deliberate, because the two shapes are no longer the same program. A body now
  receives a `recur` helper and calls `recur(args)` where it used to apply a looked-up reference,
  and the first invocation's arguments are passed in rather than wrapped around the result
  afterwards. The returned expression is complete and can be registered as it stands; the wrapper
  callers used to write by hand is gone, and it was the second place the old bug hid.
  **Mutual recursion** between two functions takes the same shape — each receives both — and
  loses one property with the old one: the two were previously independent, buildable and
  registerable in either order, and they now have to be built together.
  *Why this is not optional:* the rule it follows is a **MUST**, and it exists because whoever
  could write to the location a function read itself from could have their code run with the
  authority of whoever ran the program.
- ⛔ **`revision config put -merge-order` is accepted and has no effect.** The flag set the order
  a prefix's merge used to resolve a collision. The revision specification now makes a
  deterministic order a **MUST** and carries the choice nowhere, so the kernel no longer stores
  the field and no merge reads it. The flag still parses and still takes a value, which is the
  honest statement of where this release stands: it is **recorded here rather than removed**,
  because removing a flag is itself a break and the two should not land in one release.
  *What to do:* stop passing it — a script that passes it is not doing what it reads as doing.
  Which side of a collision keeps the path is decided by the folder's own `.merge-rule`, and by
  nothing a peer configures locally.

### Fixed

- **A folder kept on a connected disk shows its files again, and their sizes are right.** A folder
  attached to a directory on your machine had stopped listing anything in it. The files were there
  and were whole — they were stored, and another machine sharing the folder could see them — but
  this product's own view of that folder was empty, because the record a file is kept in changed
  shape and three places in this product were still looking for the old one. Nothing reported an
  error; the files were simply not counted as files. The same cause had three further effects, all
  now fixed: asking for a folder's content said there was nothing to fetch when the bytes were
  already on the disk in front of you; the folder's own internal bookkeeping was counted and
  reported as if it were one unreadable file per real file; and any file brought in from a
  connected disk was recorded with a size of zero, so a 20 MB file was listed as empty. If you
  have a folder in this state, no action is needed — the files were never altered, and this
  release reads them correctly.
- **A folder's background catch-up is far less likely to open a connection part way through a
  pass, and the limit of that is stated rather than implied.** A pass started by a clock was
  already refused a connection before it began; but a pass is many reads, and the layer
  underneath re-opened the link at the next one without being asked — so the machine that was
  switched off got contacted anyway, by a pass that reported it had not looked. Every read a pass
  makes is now checked first, so a machine that is already unreachable is not contacted at any
  step. A folder in that state is reported as **not looked at**, which is neither a failure nor a
  problem, and the next pass picks up where this one stopped rather than starting the folder
  again.
  *What is not promised:* if a connection drops in the middle of a pass, the read already in
  flight may still try to re-establish it. Preventing that required a facility in the layer
  underneath which has since been withdrawn — on the view, which this project agrees with, that
  when a program opens a connection is the program's own business and not something the protocol
  should dictate. So this is now this product's own policy, enforced at its own level, and it
  covers the case a person actually meets: a laptop that was already closed.
  *Asking for a folder now* still reaches a sleeping machine at any time; nothing about that
  changed, and nothing here delays it.

### Added

- **`entitysdk` gains four additions, all of them additive — no existing call changes behaviour.**
  `AppPeer.GetContext` and `AppPeer.ListContext` are `Get` and `List` carrying the caller's
  context, `Executor.ExecuteWithIncludedContext` does the same for a dispatch that hands entities
  to its handler, and `IsNoOpenConnection` reports the one refusal they were added for: a read
  restricted to a connection that is already open, which found none and so did nothing. *What to
  do:* nothing, unless you run a background pass that must not open connections — then make every
  read in it a context-carrying one, including any dispatch to a local handler that reads
  remotely on your behalf. A pass restricted at some of its reads is not restricted.
- **`entitysdk` gains `ContextNoDial`, `NoDialFrom` and `ErrNoOpenConnection`**, which mark a pass
  as *read only over a connection already open*, read that mark, and name the refusal it produces.
  ⛔ **One change is breaking for a caller who wrote against the previous week's release
  candidate:** `IsNoOpenConnection` used to recognise a refusal produced by the layer underneath
  this one. That layer no longer produces it — the facility was withdrawn — so the refusal is now
  this library's own, and the mark that triggers it is this library's own too. *What to do:* if
  you set the underlying mark directly, set `ContextNoDial` instead; if you only called
  `IsNoOpenConnection`, nothing changes. ⚠ **Read `nodial.go` before relying on it.** It states
  precisely what the restriction does and does not cover, and the part it cannot cover — a
  connection opened by a nested read, and the moment between a check and the read it guards — is
  the part that was previously covered and now is not.

### Known limitations

Every limitation listed under 0.11.0 still applies except the restart row, which is narrower than
it was: see `docs/STATUS.md`. Two are new, and both are this release's own surface rather than the
kernel's.

- **When two machines edit one file at the same time, this product shows you one of them and
  gives you no way to reach the other.** The protocol's default rule does not discard the losing
  edit — it records both sides in a conflict record beside the path, and the content of each is
  kept — but the folder view does not yet read that record, so from inside this product the other
  version is invisible. **Nothing is lost**, and a later release will show both sides and let you
  pick; until then, a folder where two people edit the same file concurrently will quietly look
  as though one of the edits never happened. If that matters to you, keep concurrent editing to
  different files.
- **A mounted file no longer reports a media type of its own.** The record a file is carried in no
  longer holds a size, a media type or a modification time — the specification removed them
  deliberately, on the ground that the path is the name. A file's **size** is now read from the
  stored content, so sizes are correct everywhere they are shown, including for files on a
  connected disk. A **media type** is worked out from the file's name when something needs one,
  and is deliberately never written into the file's record: two machines disagree about what an
  extension means, and a guess recorded on one of them would travel to the other as though it were
  a fact. The practical effect is that a file whose name carries no extension may be offered to
  you as plain bytes rather than as the kind of document it is.
- **A file's modification time is the writer's, not the disk's.** For a file that arrived from
  another machine, this product shows when the file's content was changed, if whoever changed it
  recorded that. It does not show when your own disk received it, and for a file written by an
  editor outside this product there may be no recorded time at all — such a file is shown without
  one rather than with a guess.

## [0.11.0] — 2026-12-04

The theme is **a person's own folders**: a folder that lives in the peer rather than on a disk,
kept the same between two machines, written to a disk only if you ask — and a first reader for
**published applications**, which this product holds, verifies and serves but never runs.

**This release builds against `entity-core-go` 0.11.0 and does not interoperate with a peer at
0.10.0 or earlier**, including this project's own 0.10.0. That is not a choice made here: the
protocol version `entity-core-go` 0.11.0 implements is a wire break with the one 0.10.0
implemented, and every binary in this repository speaks whatever its kernel speaks. Upgrade both
machines together.

The version is a minor bump because the answer to *does it break anything?* is yes, three ways:
the wire (above), the exported Go API of `entitysdk` (four methods re-signatured, one type's
fields replaced), and the shape of a record this product writes into a peer's tree. *Breaking* is
measured against the surface this project promises to keep — the shipped binaries' verbs, flags,
exit codes and `-json` output, the exported Go API of `entitysdk`, and the on-disk and in-tree
shapes we author for something else to read back. No verb, flag or `-json` field was removed or
renamed. The number continues to track `entity-core-go`, as the README says it does.

### Changed in ways that can break an existing caller

- **Every connection is an encrypted, authenticated session, and a peer at 0.10.0 cannot reach
  one at 0.11.0 or the reverse.** Sessions are switched on in the SDK's base options, so every
  binary and every `entitysdk` caller gets them by default. *What to do:* upgrade both ends
  together. A shared folder, a follow or a subscription between a 0.10.0 machine and a 0.11.0
  one stops working until both are upgraded.
- **A dial that knows which peer it expects should say so.** Under a session, a dial names the
  peer it expects to reach. `AppPeer.Connect(ctx, addr)` keeps its signature and now declares
  itself a discovery dial — it accepts whichever peer answers. *What to do:* where you know the
  peer, call the new `AppPeer.ConnectExpecting(ctx, addr, peerID)`, which refuses any other peer.
- **`entitysdk` methods whose signatures changed:**
  - `Store.Remove(path)` and `Scope.Remove(relPath)` return `(bool, error)`, not `bool`. A bare
    `false` used to mean both *nothing was bound there* and *the unbind could not be
    established*. *What to do:* handle the error; `(false, nil)` now means only the first.
  - `ContentClient.FetchBlobClosure(ctx, namespace, hash)` takes the content namespace the bytes
    are bound under. A peer now serves a hash only where it is bound, so a fetch has to say where.
    *What to do:* pass the namespace — `system/content` for a published site's closure.
  - `RevisionClient.FindAncestor(ctx, prefix, a, b)` and `AppPeer.Diff(prefix, base, target)`
    take the prefix whose history the versions belong to. A version a request does not carry is
    admitted only as part of a prefix the caller may read. *What to do:* pass that prefix.
- **`ShareWithdrawalNotice` reports a withdrawal that actually ends access.** Its
  `DeliveredCapabilityRevoked` and `RequestMintedOutstanding` fields are gone, replaced by
  `RootsCarryingWithdrawn`, `RootsRevoked`, `RevokesRefused`, `RecordsUnreadable` and a
  `Complete()` method; `UserFacingClaim()` returns different sentences. *What to do:* read
  `Complete()` for *did access end*, and the counts for why not.
- **`unshare` now ends a peer's access when it runs**, by revoking every capability issued to
  that peer that carried the withdrawn grant. In 0.10.0 it stopped new access only, and a peer
  that was already connected kept reading until it reconnected. If a revocation is refused, the
  verb says how many and does not claim the withdrawal is complete.
- **A file under a mount is recorded as an `app/files/file` entity**, following the kernel's
  local-files extension; `local/files/file` is now only the shape of a read or write result. A
  program that reads a mounted folder's records out of the tree by type must accept the new one.
- **`revision sync` asks the other peer to `pull`, as one operation**, instead of composing a
  fetch and a merge itself. The protocol forbids the composed form, and against a 0.11.0 peer it
  fails with `404 remote version not found`.
- **A handler registered through `entitysdk` with no declared scope gets a grant that authorizes
  nothing**, where before it got none and could not be called at all. See *Fixed*.

### Added

- **Your own folders — the `folder` verb.** A folder here belongs to the peer, not to a host
  directory: it needs no mount and works on a peer with no filesystem. Its id is minted once and
  never changes, so renaming it moves nothing that points at it.
  `folder new | ls | show | write | rm [--expect <hash>] | versions` manage one;
  `folder share | unshare | shares` and `folder follow | unfollow | follows` hold one between two
  machines; `folder pull` and `folder fetch` bring a copy up to date, records first and then
  each file's bytes; and `folder mirror` writes a folder's files to the disk of a mounted
  directory, in either direction. `--expect` removes a file only if it is still the version you
  read. A delete reaches the other machine only for a folder with versions on, and following a
  folder turns them on.
- **A folder's bytes are kept in a namespace of their own**, separate from the one published
  sites are served from, so publishing a site can never grant access to a folder's contents.
- **Sync over WebSocket.** `entity-shell -listen ws://…` brings up a WebSocket listener and
  announces it on the local network, and the folder verbs work over it — which is what lets a
  peer that can only dial out, such as one running in a browser, hold a folder with this one.
  A peer that dialed in can be named by its peer-id or short alias, and `peer ls` lists it.
- **Published applications — the `app` verb.** `app list <publisher>` reads what a publisher
  lists; `app show <publisher> <id>` shows one release, who it is attributed to, and whether
  this host would run it; `app payload <publisher> <id> [-out F]` resolves the payload through
  the content namespace the catalogue declares; `app audit` checks that this peer has not
  started listing someone else's app as its own. Attribution has three states — verified, no
  signature reachable, and a signature that does not match these bytes — and they are never
  collapsed into two. **This product runs no payload kind**: a release is held, shown and served,
  never executed, and says so. `docs/architecture/DIRECTION-PAYLOAD-RUNTIME.md` explains why.
- **`entitysdk` additions:** the application exchange types (`ReleaseData`, `CatalogData`,
  `AdoptionData`, `DatasetIndexData` and their parts) with `ReadApplicationCatalog`,
  `ReadApplicationRelease`, `AttributeRelease`, `ResolveApplicationPayload` and
  `SelfListedApplications`; capability management (`ListIssuedRoots`, `RevokeCapability`,
  `IsCapabilityRevoked`); `ConnectExpecting`, `ListenAddrForDiscovery`;
  `RevisionClient.PullOp` and `MergeConfig`; `ContentClient.IngestEntities` and `IngestBlob`;
  `Executor.ExecuteOnResourceContext`.

### Fixed

- **A handler registered through the SDK with no declared internal scope could not be
  dispatched to at all.** `entitysdk.RegisterHandler` wrote the handler's capability grant only
  when an `InternalScope` was declared. The protocol has since made that grant's presence a
  dispatch gate — a handler without one is refused, with no fall-back to the caller's authority —
  so a handler registered without a scope was installed dead: it resolved, it was in the dispatch
  index, and every call to it was denied.

  A grant is now always written, and a handler that declares no scope gets one that authorizes
  nothing (the empty grant set the specification defines for exactly this case). The SDK still
  never installs authority the caller did not ask for.

  This was visible without any custom handler in play, because several built-in paths register
  one internally. Subscriptions would be accepted and then deliver nothing; `entity-shell tail`
  and `entity-shell inspect watch` reported no events on paths that were in fact changing; a
  compute handler reached through a lowered expression returned an error instead of a result;
  and multi-step chains stopped partway. All of these were one cause.

- **A handler grant's signature is now bound where validation looks for it**, rather than only
  stored. A grant whose signature cannot be resolved is rejected exactly like a missing one, so
  on a peer with a persistent identity this affected grants that had been written successfully.


- **A mount could unbind every file under a folder whose directory had gone away** — an
  unplugged drive, an unmounted share, a renamed folder — and report success. In a shared
  folder that unbind travelled to the other machine and deleted its files too. A sweep now
  requires positive evidence that a file is gone: if the mount's root cannot be read, nothing is
  unbound and the sweep reports why.
- **Following another peer's prefix failed on every advance** with `404 base_not_found`, because
  the follow carried a grant for the revision operation and not for reading what it compares.
- **A share grant that named a handler in the wrong field authorized nothing**, so a share
  could be created and then deliver nothing.
- **Publishing from a running peer now makes the published bytes fetchable.** A live publish
  minted a signed root without binding its content where a reader asks for it, so a reader could
  verify the root and then fetch nothing.
- **A closed peer kept writing to its own database.** The local-network discovery watcher was
  never stopped when a peer closed, so it kept recording what it saw; this showed up as an
  intermittent `database is locked` on the next start of the same store.
- **`entitysdk/go.mod` now requires `golang.org/x/text`**, which the SDK imports. It built inside
  this repository only because the workspace supplied the module from elsewhere; a consumer
  outside the workspace could not resolve it.
- **The desktop app builds again.** Its container installed whatever Go the base image shipped,
  which moved to a version this tree does not build under; the Go toolchain is now pinned in
  one place, `toolchain.mk`, for every build path.
- **This repository's test containers no longer relabel the parent directory.** They mounted
  every sibling repository with a private SELinux label, which revoked any other container's
  access to it. They now mount this repository and `entity-core-go` only, with no relabel.
  The desktop build's cache mounts are named for this repository, so another project's build
  can no longer share or corrupt them.

### Known limitations

- **Both test failures 0.10.0 disclosed on a clean checkout are closed.** The cross-implementation
  federation fixture was replaced by a committed copy valid until 2027-10-02 (see
  `fetch/testdata/crossimpl-rust-registry-federation-PROVENANCE.md`), and the cross-peer
  continuation failures were tests addressing a delivery by a peer-relative path, which the
  protocol allows and the kernel refused; this product's own code always used the fully
  qualified form. The old fixture directory is withdrawn; `.release-removals` says where it
  went.
- **A folder kept in two-way sync grows its store far faster than its files.** In a measured run —
  two peers, one folder of about a thousand small files, both sides editing — each peer's store
  reached 1.45 GB for 169 kB of file content after 257 rounds, and each round of convergence
  took longer than the last. The growth is in the tree index written when one side's changes are
  merged into the other's, not in the files or their version history. Nothing in this release
  reclaims it. Do not leave a busy two-way folder running unattended on a small disk.
- **`-storage sqlite` without `-identity`** still writes each run under a fresh identity, so
  nothing appears to persist. Use both together.

## [0.10.0] — 2026-09-20

The largest span since the project started, and the theme is **two machines**: sharing a
folder, publishing a site or a feed, and reading somebody else's — each of them end to end,
with a surface a person can reach.

The version is a minor bump rather than a patch because three behaviours changed in ways an
existing caller can notice; the exported Go API itself is additive, with nothing removed,
renamed or re-signatured. *Breaking* is measured against the surface this project promises to
keep — the shipped binaries' verbs, flags, exit codes and `-json` output, the exported Go API of
`entitysdk`, and the on-disk and in-tree shapes we author for something else to read back. The
README states it in full; internal packages, console prose and panel layout are outside it.

### Changed in ways that can break an existing caller

- **Publishing with a path or type filter is now refused rather than honoured.** A signed
  root commits to the closure of everything it names, so a filtered publish would either
  upload the filtered-out bytes anyway — disclosing what the operator asked to withhold —
  or serve a root whose walk ends early, which a reader cannot tell from an origin
  withholding data. Narrowing what you publish is what the publish prefix is for.
- **A site authored through the SDK is stored one path segment shallower.** Sites live under
  the `sites/` prefix, which is where the site convention reserves them and where every
  reader in this ecosystem already looked; the SDK had been writing them one level deeper,
  under a namespace belonging to a different extension. A site written by 0.9.0's SDK is not
  found by 0.10's readers — and was not found by 0.9.0's own browser either, which is how
  the discrepancy surfaced.
- **A peer's delivery queue is sixteen times larger by default**, which costs roughly 20 MB
  of memory per peer and is what stops a burst of files being dropped before it reaches the
  network. One mounted file costs about eight queue slots, not one — the old default was
  sized as though it were one.

### Added

- **Figures.** A site's `assets/` subgraph is read, and the site convention's embed
  directive (`::embed[caption]{ref=assets/figures/x.png}`) renders as a picture in the
  desktop browser instead of as literal text. On the live federation that is 665
  committed figures on one site that were previously unreachable. Asset references are
  resolved only inside the site's own signed subgraph — an external URL, an absolute
  path, a `data:` URI or a `..` escape is refused, so a page body cannot make the
  renderer fetch something the publisher never committed.
- **Tables** render as tables, with links and figures inside cells still working.
- **HTML pages** — a page published as `format: html` is lowered to readable text with
  a note saying what was lost, instead of being parsed as markdown and drawn as its own
  source. Bodies are capped for display, with the full verified size still reported on
  the trust chain. `docs/architecture/HTML-PAGE-RENDERING.md` records why an embedded
  browser engine is not the answer today and what is.
- **A content cache** in the consume stack, keyed by content hash and by signed root
  hash. Bytes that have been fetched and proved once are not fetched again.
- **Share a folder with another machine.** The whole flow reaches both frontends:
  `share`, `offers`, `accept`, `direction`, `shares`, `unshare` in the shell, and a **Sync**
  panel in the desktop app that is two gestures — pick a folder and a peer and share it,
  or pick a directory on an arriving offer and accept it. Accepting takes the directory
  you choose, and refuses a non-empty one unless you say otherwise, because the sender's
  writes would overwrite what is already there. The two machines do **not** have to name
  the folder the same thing. A folder can be one-way in either direction or two-way, set
  per machine with `direction`, and both sides must declare two-way for the reverse leg
  to exist — the command says so, on the machine you are looking at, and names the
  command to run on the other one.
- **A file explorer.** Mount a local directory and browse what it produced: files with
  their kinds, a preview pane, and both numbers for a mount — how many files were
  admitted and how many became documents — so a directory of photographs and one README
  no longer reports as a single figure that hides the difference.
- **Publishing from the application.** A `publish` verb and a publish bar on the Local
  Site panel mint a signed root over a prefix and, optionally, emit the static directory
  for a host. `publish -public` also grants every peer the read a verifier needs;
  `-private` withdraws it. The prefix is sticky after the first publish, because after
  the first publish something is known and a constant default would quietly change what
  your peer commits to.
- **Reading a site live from the machine that published it.** When a publisher is
  reachable, the browser asks them directly instead of fetching a copy from a host. It is
  the same verification either way — the same recomputed hashes, the same signature, the
  same fail-closed walk — so what the live road buys is not fresher bytes but the removal
  of a third party who could serve an old signed root and say nothing. Every reading says
  which road answered and what that reading is worth.
- **A feed.** `post` writes an entry; `feed` shows yours; `follow`, `unfollow`, `follows`
  and `timeline` read other peers'; `ref` resolves a reference and reports which of four
  outcomes it got, including the difference between *the publisher withdrew this* and
  *this root never covered that part of their tree*. There is a Feed panel with the three
  actions kept apart by what they cost: listing who you follow contacts nobody, reading a
  timeline dials every publisher you follow, and catching up also moves your saved reading
  positions. Following requires nothing of the person followed and does not tell them.
  **Publishing your feed so that readers can tell who wrote each entry is a button**, in the
  same panel, beside a line that says whether anybody can currently read what you posted —
  and whether a reader fetching it as static files could attribute a single entry of it.
  That publish commits to your entries, the index, and the signature attributing each
  entry, and to nothing else: not your folders, not the machines you have paired with, not
  your documents.
- **Conflicts are noticed, listed and undoable.** When a delivered file lands on a version
  you had edited, the replaced version is recorded and `conflicts` lists it; `resolve`
  puts yours back. Previously nothing was destroyed and nothing said so, which is the same
  thing as a loss. The default converges on the sender's version and records what it
  replaced; a folder can instead be set to keep both, and **the folder owner's rule is the
  one that applies** on every machine.
- **A shared folder keeps its history.** Recording is switched on for folders that receive,
  so `history query` can show every version of a path and, for each, whether it was your
  edit or their delivery — which is the question worth asking on a shared folder.
- **Recovery from a burst.** A large copy into a shared folder used to deliver part of it
  and stop, silently, with both machines reporting healthy. A catch-up pass now re-derives
  what is missing by asking the sender what they hold; it runs on a timer that speeds up
  while it is finding things and backs off when it is not, and **Catch up now** is a button.
  The pass reports what it recovered — a number that should be zero and is worth watching.

### Changed

- **The documentation is reorganised, and the quickstart now works from a clean clone.**
  `README.md`'s first command was a placeholder rather than a real one and did not mention
  the sibling checkout the build cannot work without; both clone URLs are now there, and
  `make doctor` — which the quickstart tells you to run first — prints the command that
  fixes a missing sibling instead of only naming the problem. The version section stated
  one number where the tree has three (a working version, an unreleased changelog entry,
  and the newest tag) and now states the relationship between them. Found by cloning the
  repository into an empty directory and following it, which is the only way these surface.
- **What this codebase cost to learn is now published, as `docs/agents/memory/`.** Thirteen
  topic files and an index, covering the build, the test harness, the GUI toolkit, crash
  forensics, folder sync, capabilities, the SDK, publishing, the social conventions, and
  cross-repository work. Every entry leads with the symptom you would actually observe,
  states the mechanism before the fix, and points at code. They were previously a single
  279 KB `AGENTS.md`, which is nine times the size an agent context budget assumes and past
  the point where some tooling truncates a project document without saying so; the content
  moved unchanged.

- **The browser is roughly an order of magnitude faster to navigate.** Measured against
  the live federation: opening a page 7.3 s → 2.4 s, following a link 6.2 s → 0.36 s,
  going back 5.9 s → 0.23 s. The verification is unchanged; what changed is that a
  content-addressed body is no longer re-downloaded and re-hashed on every click, and
  that a trie walk runs concurrently rather than one node at a time.
- **The pinned registry is shown in the browser chrome**, with the two facts about it
  that were being computed and silently dropped before reaching the screen: whether the
  pin was nominated by the origin itself (trust-on-first-use) and whether the layout was
  re-based onto a co-hosted peer.
- **The page no longer resets while you read it.** Lists and the page body are rebuilt
  only when they change, scroll position is remembered per page, and the trust chain is
  dimmed during a navigation rather than blanked — the chain beside a page always
  describes that page.
- **The desktop app is the same peer every time you open it.** It now keeps its identity,
  its store and its listener by default, and announces itself on the local network. Before
  this it was a new peer on every launch, which silently invalidated every grant, mount and
  accepted share from the previous session — so debugging a two-machine share by relaunching
  destroyed the state being debugged. `--ephemeral` asks for the old throwaway behaviour.
- **Sharing panels update themselves.** The three that had Refresh buttons now watch the
  tree like every other panel. A Refresh button on data the tree can announce was a missing
  subscription wearing a control.
- **The desktop app remembers its panel arrangement** between launches, and says so when a
  saved layout could not be read rather than quietly opening on the defaults.
- **A peer is only shown as connected when we can actually reach it.** A session the far
  peer opened to us is no longer reported as a working connection, because that is exactly
  the state in which sharing is half-broken. The direction now comes from the connection
  itself rather than from our memory of having dialled, so a connection that drops mid-session
  stops being reported as a route — and is re-established by the next pass instead of waiting
  for someone to reconnect by hand.
- **A mount says whether its watcher is actually running**, in the shell and in the desktop
  app, with the reason when it has failed. A mount whose watcher has stopped looks healthy in
  every other respect and silently produces no more documents, which was previously the one
  thing no surface could tell you. Three states are kept apart rather than two: running,
  stopped, and *no watcher has ever reported for this folder* — they send you to different
  places.
- **`mounts` counts mounts.** It had been counting every entity in the configuration
  namespace, so a peer with two mounts could report four while listing two.

### Fixed

- **A published root whose sequence number goes backwards is refused.** A verifying
  reader now spans a session, so an origin replaying a previous publish page by page —
  every response correctly signed — is detected rather than invisible.
- Markdown link-reference definitions no longer render a spurious "unsupported block"
  notice; inline HTML inside a markdown page is lowered to its text rather than dropped.
- **Sharing one folder granted a read of the whole machine.** The permission written when
  you shared a folder covered every entity and every mounted file on the peer, not the
  folder. Measured across the wire: a file from an unshared folder came back, with its
  content hash. The permission is now derived from the folder being shared.
- **Deletes never propagated**, and the acknowledgement said they had. A delete was
  dispatched at the sender's path on the receiver, which only coincides when both machines
  happen to name the folder identically.
- **Every subscription was dead after a restart.** The engine's index was rebuilt from the
  tree by nothing, so a restarted peer resumed its watcher, reported its mounts healthy and
  never produced another document.
- **The first change after a restart is late, not lost.** It arrives on the next catch-up
  pass with no action from you. This was recorded as a permanent loss for five days on the
  strength of a test window shorter than the mechanism's own retry interval.
- **`--identity` could not create an identity**, so the example every document carried could
  not work on a first run. `--new-identity` is the creating form.
- **Peers discovered on the local network were invisible to everything that consumed
  discovery.** Three consumers joined on a field that the protocol leaves empty until later
  in the handshake, so they silently matched nothing, for every peer, on every pass.
- **A remembered address is now a hypothesis, not the answer.** A peer that has moved is
  found by its live announcement and the working address is written back; previously a
  stored address was tried forever while the peer sat on the network announcing a different
  one.
- **Sites written through the SDK were invisible to the application that reads them** — the
  writer and both readers disagreed about where a site lives.
- **A publish over a prefix with nothing in it** produced a well-formed, correctly signed,
  entirely empty origin. It is refused, and the refusal names what the tree actually holds.
- **A large folder could never finish transferring.** The bounded catch-up walk restarted
  from the beginning every pass, so beyond its limit the same files were re-examined forever
  and the rest were unreachable. It resumes where it stopped.
- **Several crashes in the desktop app.** The cause was signal-stack exhaustion on threads
  that had no enlarged stack installed — the platform default is far too small for this
  process's handler chain under real pointer input, and the size needed turns out to depend
  on the CPU. A separate hazard in list-row templates could end the process on an ordinary
  list update. An earlier diagnosis of one of these as runaway recursion was wrong and was
  withdrawn: the evidence for it was a truncated backtrace read as an unbounded one.
- **A file's timestamp could end the process.** Every file row threw on a unit mismatch, and
  the ninth click killed the app.

### Known limitations

- The first change to a shared folder after a peer restarts arrives on the next catch-up
  pass rather than immediately. No upper bound is promised; **Pull now** forces it.
- The incoming leg of a sync carries no rollback witness, so an out-of-order delivery is
  followed rather than refused. The statically published road does refuse one. Every
  folder reading says which of the two it is.
- Reading feeds is one implementation reading one publisher, and no verb removes an entry
  once posted. Republishing somebody else's entries — so a reader who cannot reach the author
  can still verify who wrote them — works and is reachable from nothing: there is no command
  and no control for it.
- A feed entry posted since the last publish is invisible to readers, with no warning, in a
  way that looks identical to never having posted. Publishing again makes it visible; the
  feed listing says when your published root has fallen behind what you have written.
- Version history is recorded and never pruned. A file rewritten continuously will grow it
  until a per-path budget stops recording for that path, which keeps the oldest versions
  and loses the newest — the folder reading says when this has happened and what to do.
- **Eight tests fail on a clean checkout, in two suites, and the causes are known.** Four are
  in the shell's browse surface and are not about this code at all: they read a frozen copy of
  another implementation's federation, whose signed name bindings carry a real 30-day lifetime
  and lapsed on 2026-09-20. They fail at the freshness step, correctly, and the test says so in
  those words rather than leaving you to find it. Repairing it needs a fresh emission from that
  implementation, which has been requested. The other four — three in the SDK and one in the
  shell — are a cross-peer continuation being refused by the layer below this one, reported
  upstream and not yet fixed there; the fourth of them presents differently and its cause is
  honestly still unknown. Everything else passes.
- **173 of the 177 short-SHA citations in the published documents do not resolve for a
  reader of the public history**, which is authored fresh at the release boundary — so they
  are provenance notes, not links you can follow. 0.9.0 disclosed 117 of them; the count is
  larger here because the documents grew, not because anything regressed. **116 are in
  `docs/STATUS.md`**, the rolling engineering log, which is published deliberately: it is
  written for the next working session first, and it cites the commits that session would
  look up. The remaining 57 sit in the framework documents, where each pins the defect that
  earned a rule, and those are the ones being converted to content-addressed citations
  first — a dead reference costs a stranger something there.

## [0.9.0] — 2026-08-25

The first release since `v0.8.0`. The theme is **reach**: several arcs that were
complete at the model layer but had no surface a person could touch now have one,
and the CDN corridor gained its second end.

### Added

- **The consume leg of the CDN corridor — a journey, not an inspector.** A name now
  resolves the whole way: registry → binding → transports → the target's signed
  published root → a verified walk → a page. Three surfaces drive it — the
  `registry` / `browse` / `open` verbs in `entity-shell`, the **Browser** panel in the
  desktop app, and `entity-fetch -registry`.
- **A publisher that emits a real signed root.** `entity-publish` writes a signed
  `system/peer/published-root` and uploads the full closure of `root_hash`; the
  http-poll transport profile it advertises is what a consumer enters through, so no
  URL is derived by convention on either side.
- **Peer liveness read from the tree.** `peer status` in the shell and a liveness
  surface in the desktop app, both backed by the `system/peer/status` entity rather
  than by a connection-pool snapshot — so `suspect` is expressible and a transition
  carries its reason.
- **Transport self-publication.** A listening peer advertises its own transport
  profile under its own peer-id, wired into the shell's listener bind.
- **The handler browser and the name arc**, each reachable from a menu or a verb
  rather than existing only as a model.
- **`programs/`** — a module of its own (extracted from `workbench/`) holding the
  generic compute host, the program descriptors, and the Life / Snake / Asteroids /
  heavyfield programs, with a standard controller input model and an interactive Life.
- **A front door.** `make doctor` (is this machine set up?), `make run`, `make gui`,
  `make gui-run`, `make demo`, and `make test-each` — the last runs every Go suite to
  completion and prints a pass/fail table instead of stopping at the first failure.
- **`make reachability`** — a sweep that fails when a model has no user-reachable
  surface, and **`make crossimpl-go`**, which stands up the Go reference
  implementation's federation publisher in a container and drives our verifying
  consumer at it over a real network.

### Changed

- The desktop app defaults to **software rendering**; the GPU path is opt-in.
- The three legacy per-program panels were retired in favour of the generic host.
- `make build` / `test` / `lint` / `gui` now run a **preflight** that names the
  missing sibling checkout in one sentence instead of failing forty lines deep in
  module resolution.

### Fixed

- **A crash that had gone unreproduced for a month** in the desktop app under real
  pointer input: exhaustion of the UI thread's alternate signal stack, whose platform
  default is 16 KB. Measured at 6 of 8 seeds crashing before, 0 of 8 after.
- **Interactive Life's on-screen controller was inert from the day it shipped**,
  through two independent defects — the host sampled its input ports only at tick
  time, so a click shorter than a tick was never observed (1 of 6 presses landed), and
  the toolkit was silently discarding the panel's pointer handlers. Every value
  offered to a port is now observed by exactly one tick, in order.
- **Life's "Regen" was sliding one fixed pattern rather than generating a new one** —
  a linear hash under a power-of-two modulus makes bumping the generation counter
  arithmetically equivalent to shifting the cell index.
- **The query index did not survive a restart.** With a persistent store the tree
  came back and the index did not, so `find`, `grep` and `compute aggregate` were
  blind to everything written before the process started while `ls` listed it
  happily. The index is now rebuilt when the peer opens.
- **`compute aggregate` could not read a numeric field written by the shell's own
  `put`** — JSON numbers decode as floats and the aggregate accepted only integer
  kinds. Non-integral values are now refused rather than truncated.
- **An experimental alternate compute engine mishandled an error raised inside a
  collection operation.** In this system an error is an ordinary value, and what
  happens to one depends on where it lands: `map` *places* each result into its
  output array, so a failing element becomes an error value there and the
  operation succeeds; a filter predicate is *read*, so a failing one stops the
  filter. The alternate engine stopped in both cases, which made
  `length(map(items, f))` report a failure where the reference engine reports the
  item count. The same distinction was missing for `fold`'s accumulator (a
  function that ignores a failed accumulator is supposed to recover), for an error
  read back out of a collection, and at the point where a contained error is
  written out — it now reduces to its code alone, so two implementations that word
  the same failure differently still agree on the bytes. Found by the 300-case
  equivalence sweep, which is green for the first time; five new
  position-by-position vectors pin it, since a generator reaches this shape only by
  luck of the draw. *(Earlier releases of this file listed this as an open question
  with one failing case and no known cause. All three parts of that were wrong: there
  were three cases — the sweep stopped at the first — and the cause had in fact been
  correctly identified before being retracted on a probe that could not test it.)*
- A peer held ~20 MB for a delivery ring it never released.
- A persistent store now yields a persistent peer identity across restarts.
- The watch hub could send on a closed channel.

### Known limitations

Stated because they are real and reproducible, not because they are comfortable:

- **A sibling `entity-core-go` checkout is required to build.** Every module resolves
  the kernel through a local `replace`, so this repo must be cloned beside it —
  README § *Repository layout* has the shape, `make doctor` verifies it, and the build
  now refuses early with instructions. There is no published module path yet, so
  `go get` of the SDK is not available in this release.
- **A rare failure under full-suite load** in a bidirectional burst-write end-to-end
  test, traced to a terminal write loss below this layer and routed upstream; and one
  unidentified desktop-test flake observed once in eight runs.
- **117 short-SHA citations across the published documents do not resolve for a reader
  of the public history**, which is authored fresh at the release boundary. They are
  provenance notes on internal commits — not links you can follow — and replacing them
  with content-addressed citations is in progress. **72 of them are in
  `docs/STATUS.md`**, the rolling engineering log, which is published deliberately: it
  is written for the next working session first, and it cites the commits that session
  would look up. The remainder sit in the framework documents, where each pins the
  defect that earned a rule.

---

## [0.8.0] — 2026-06-21

- Initial public research-preview release.
