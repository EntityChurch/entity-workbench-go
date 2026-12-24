package publish_test

// repo_static_probe_test.go — P1's static repository slice: **the
// measurement**, not a design.
//
// # What was asked, and by whom
//
// An internal coordination request (WG-10a-2) asked for one
// repository published as static objects with nothing serving them, then
// walked by a reader holding only the publisher's root, **reporting the
// fetches made and the bytes moved per step**. `entity-system-architecture`
// `ROUTING-2026-12-10-e` narrowed it the same day: publish **one** chosen
// branch, the reader **looks a ref up by name** rather than listing the
// ref set, and the **directory-listing row is the evidence `B-518` waits
// on** — report it "even if it looks fine".
//
// ⛔ **Two constraints this probe is held to, both recorded in
// `docs/STATUS.md` before it was written.**
//
//  1. **No per-directory index is invented here.** Whether listing a
//     directory costs the whole structure is an open question upstream;
//     a slice that hid the cost behind an index of our own would answer
//     it wrongly and permanently. If it is expensive, this table says so
//     with a number. (Arch names the fallback if the number is bad —
//     `EXTENSION-SUBSTITUTE` §2.4's `snapshot-manifest` `path_index` —
//     and says to start there, *after* the measurement.)
//  2. **The reader does not share code with the publisher.** What it
//     uses is stated exactly, below, rather than claimed.
//
// # What the reader is and is not allowed to know
//
// It holds the origin URL, the repository's tracked prefix, and one
// branch name. Everything else it derives from bytes it fetched.
//
// It uses the **kernel's** primitives — `core/tree` for CHAMP descent,
// `core/types` for record shapes, `core/ecf` + `core/hash` to decode and
// verify — and **nothing from `publish/`**. That is the honest line: a
// second implementation (browser-rust is the reader after P1) must
// reimplement exactly those kernel primitives and will read these same
// objects, whereas reusing a publisher helper would have measured what
// our two halves agree on. ⚠ It is still *a* Go implementation reading
// *a* Go publisher's bytes; cross-implementation agreement is not
// claimed and is not what this slice is for.
//
// Tier: instrument (TESTING-STRATEGY.md). It asserts the premises it
// needs in order to be measuring anything at all — a wrong premise makes
// a number meaningless — and then **reports**. It is not a gate: no
// number here is a threshold, because nobody yet knows what good looks
// like, which is the whole reason the measurement was asked for.

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/tree"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/publish"
)

// ── the origin: a directory and an HTTP file server, nothing else ──────

// countingOrigin serves the published directory and counts what a reader
// takes from it. `http.FileServer` is the entire serve-time machinery,
// which is the point: REPOS §3.2's static route says a reader "that
// cannot ask can still walk history", so nothing here dispatches,
// resolves or computes.
type countingOrigin struct {
	mu sync.Mutex
	// fetches is every request. distinct is how many different objects
	// those requests named.
	//
	// ⭐ Both are reported, because conflating them would overstate the
	// finding. This reader holds no cache, so `fetches` is what a naive
	// reader does and `distinct` is the floor no cache can get under —
	// "the objects a reader must name". A claim about the structure has
	// to rest on `distinct`; a claim about a real client's request count
	// sits between the two.
	fetches  int
	distinct map[string]bool
	bytes    int64
	misses   []string
	// win, when non-nil, collects the objects named inside one measured
	// window, so a column reads "objects THIS step named" rather than
	// "objects this step named that no earlier step had". The difference
	// is not academic: the first draft reported 0 distinct objects for a
	// listing that made a real fetch, because the one node it needed had
	// already been pulled by the step before it.
	win map[string]bool
}

func (o *countingOrigin) handler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &sizeRecorder{ResponseWriter: w}
		files.ServeHTTP(rec, r)
		o.mu.Lock()
		o.fetches++
		if o.distinct == nil {
			o.distinct = map[string]bool{}
		}
		o.distinct[r.URL.Path] = true
		if o.win != nil {
			o.win[r.URL.Path] = true
		}
		o.bytes += rec.n
		if rec.status == http.StatusNotFound {
			o.misses = append(o.misses, r.URL.Path)
		}
		o.mu.Unlock()
	})
}

func (o *countingOrigin) mark() (int, int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.fetches, o.bytes
}

// beginWindow starts counting the distinct objects named from now on.
func (o *countingOrigin) beginWindow() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.win = map[string]bool{}
}

// endWindow reports how many different objects the window named.
func (o *countingOrigin) endWindow() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := len(o.win)
	o.win = nil
	return n
}

type sizeRecorder struct {
	http.ResponseWriter
	n      int64
	status int
}

func (s *sizeRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *sizeRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.n += int64(n)
	return n, err
}

// ── the reader ─────────────────────────────────────────────────────────

// staticReader is the whole reader. It is a `store.ContentStore` over
// the origin's `/content/{wire_hex}` route, which is the trick that
// makes this measurement cheap to trust: the kernel's own CHAMP walkers
// take a ContentStore, so pointing them at HTTP means every node the
// real algorithm touches is one counted fetch, with no reimplementation
// of the descent to get subtly right.
//
// ⚠ Writes are refused rather than stubbed. A reader that silently
// accepted a Put would let a walker "repair" the trie into local memory
// and report a walk that no remote reader could reproduce.
type staticReader struct {
	base   string
	peerID string
	ep     types.TransportEndpoint
	t      *testing.T
}

func (r *staticReader) getURL(url string) ([]byte, int, bool) {
	resp, err := http.Get(url)
	if err != nil {
		r.t.Fatalf("reader: GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("reader: read %s: %v", url, err)
	}
	return body, resp.StatusCode, resp.StatusCode == http.StatusOK
}

func (r *staticReader) get(rel string) ([]byte, int, bool) {
	return r.getURL(r.base + "/" + strings.TrimPrefix(rel, "/"))
}

// enter is step 0: read the publisher's advertised http-poll profile and
// take every route from it.
//
// ⛔ **Do not skip this and hardcode the layout.** The first draft of
// this probe did, and spent a cycle on a 404: it built
// `content/{hex}` while this publisher emits `sharded-2-4`
// (`content/{2}/{2}/{hex}`). That is **one of the exact four divergences
// `fetch/`'s package comment records** from 2026-08-19, when our
// consumer could not fetch one byte from our own publisher. Reproducing
// one of them from scratch, in a fresh reader, three months later, is
// the argument for deriving rather than deriving-by-convention — so this
// reader asks, and `types.BuildContentURL` builds.
func (r *staticReader) enter() {
	body, code, ok := r.get(publish.TransportProfileFile)
	if !ok {
		r.t.Fatalf("reader: no transport profile at the origin root (GET %s → %d); a reader "+
			"holding only the root has nothing to derive from", publish.TransportProfileFile, code)
	}
	var ent entity.Entity
	if err := ecf.Decode(body, &ent); err != nil {
		r.t.Fatalf("reader: decode transport profile: %v", err)
	}
	profile, err := types.HTTPPollProfileDataFromEntity(ent)
	if err != nil {
		r.t.Fatalf("reader: profile is not an http-poll profile: %v", err)
	}
	if profile.PeerID != r.peerID {
		r.t.Fatalf("reader: the origin advertises peer %s, not %s", profile.PeerID, r.peerID)
	}
	r.ep = profile.Endpoint
	if r.ep.ContentURLPrefix == "" {
		r.t.Fatal("reader: the profile carries no content_url_prefix, which is REQUIRED " +
			"(EXTENSION-SUBSTITUTE §2.2) — there is no derivation default")
	}
}

// treeURL builds a path-bound leaf or listing URL from the advertised
// prefixes and suffixes.
func (r *staticReader) treeURL(path, suffix string) string {
	return strings.TrimRight(r.ep.TreeURLPrefix, "/") + "/" + r.peerID + "/" + path + suffix
}

// Get resolves one content object and **verifies it**: recompute
// hash(type, data) and require the hash that was asked for. The body is
// the bare 2-key hashable form, so `entity.Validate` is the wrong check
// here — it enforces the 3-key wire invariant and rejects every
// conformant content object.
func (r *staticReader) Get(h hash.Hash) (entity.Entity, bool) {
	wire := hex.EncodeToString(h.Bytes())
	url, err := types.BuildContentURL(r.ep.ContentURLPrefix, r.ep.ContentLayout, h)
	if err != nil {
		r.t.Fatalf("reader: the origin advertises content layout %q, which this reader "+
			"cannot build a URL for: %v", r.ep.ContentLayout, err)
	}
	body, _, ok := r.getURL(url)
	if !ok {
		return entity.Entity{}, false
	}
	var ent entity.Entity
	if err := ecf.Decode(body, &ent); err != nil {
		r.t.Errorf("reader: decode content %s: %v", wire, err)
		return entity.Entity{}, false
	}
	got, err := hash.Compute(ent.Type, ent.Data)
	if err != nil || got != h {
		r.t.Errorf("reader: content %s does not hash to the name it was fetched by "+
			"(got %s, err %v) — the origin's bytes are not the bytes the trie bound", wire, got, err)
		return entity.Entity{}, false
	}
	return ent, true
}

func (r *staticReader) Has(h hash.Hash) bool { _, ok := r.Get(h); return ok }
func (r *staticReader) Len() int             { return 0 }
func (r *staticReader) Put(entity.Entity) (hash.Hash, error) {
	r.t.Fatal("reader: a static reader must never write; a walker that repairs the " +
		"trie locally reports a walk no remote reader can reproduce")
	return hash.Hash{}, nil
}
func (r *staticReader) Remove(hash.Hash) bool { return false }

// leaf reads a path-bound tree leaf: the `.bin` object is an Amendment 6
// `system/hash` pointer, so a bound entity is always TWO fetches — the
// pointer, then the content. Worth stating as a unit: every "point read"
// number below is in these.
func (r *staticReader) leaf(path string) (entity.Entity, bool) {
	ent, _, ok := r.leafWhy(path)
	return ent, ok
}

// leafWhy is [staticReader.leaf] with the hop that failed named. A
// two-hop read has two ways to 404 and they mean opposite things: a
// missing pointer is "nothing is bound here", a missing content object
// is "the binding exists and the publication is incomplete" — which is
// a publisher bug, and was the first one this probe found.
func (r *staticReader) leafWhy(path string) (entity.Entity, string, bool) {
	url := r.treeURL(path, r.ep.EffectiveTreeLeafSuffix())
	body, code, ok := r.getURL(url)
	if !ok {
		return entity.Entity{}, fmt.Sprintf("no pointer object: GET %s → %d", url, code), false
	}
	var ptr entity.Entity
	if err := ecf.Decode(body, &ptr); err != nil {
		return entity.Entity{}, fmt.Sprintf("pointer at %s did not decode: %v", path, err), false
	}
	var target hash.Hash
	if err := ecf.Decode(ptr.Data, &target); err != nil {
		return entity.Entity{}, fmt.Sprintf("bound hash at %s did not decode (pointer type %q): %v",
			path, ptr.Type, err), false
	}
	ent, ok := r.Get(target)
	if !ok {
		return entity.Entity{}, fmt.Sprintf(
			"%s is bound to %s and that content object is NOT at the origin — the "+
				"binding published, the body did not", path, target), false
	}
	return ent, "", true
}

// descend is a CHAMP point lookup, one fetched node per level. This is
// the shape of "read a file at a path **in a version**": the version's
// trie is hash-linked, so there is no path-bound object to GET.
func (r *staticReader) descend(root hash.Hash, key string) (hash.Hash, int, bool) {
	hk := tree.HashKey(key)
	node, ok := tree.LoadTrieNode(r, root)
	levels := 1
	if !ok {
		return hash.Hash{}, levels, false
	}
	for level := 0; ; level++ {
		p := tree.HashSlice(hk, level)
		if !tree.BitmapGet(node.Map, p) {
			return hash.Hash{}, levels, false
		}
		e := node.Data[tree.PopcountBelow(node.Map, p)]
		if e.IsBucket() {
			v, found := tree.BucketFind(e.Bucket, key)
			return v, levels, found
		}
		node, ok = tree.LoadTrieNode(r, *e.Link)
		levels++
		if !ok {
			return hash.Hash{}, levels, false
		}
	}
}

// ── what the publisher had to be told ──────────────────────────────────

// repoReferences is the `publish.Opts.References` hook.
//
// ⭐ **`References` had ZERO production call sites in this tree before
// P1** (`grep -rn "References:"`), and a repository is the thing that
// needs it: the publisher's path walk reaches what is *bound*, and a
// version's files are not bound — a `system/revision/entry` is
// `{root, parents}` and its `root` is a **hash-linked** CHAMP trie. So a
// static publication of a repository that does not wire this emits refs
// and head records whose every pointer 404s. That is finding P1-1 and it
// is the first thing a second publisher will hit too.
func repoReferences(ent entity.Entity) []hash.Hash {
	switch ent.Type {
	case types.TypeRevisionEntry:
		d, err := types.RevisionEntryDataFromEntity(ent)
		if err != nil {
			return nil
		}
		return append([]hash.Hash{d.Root}, d.Parents...)
	case types.TypeTreeSnapshotNode:
		var node types.SnapshotNodeData
		if err := ecf.Decode(ent.Data, &node); err != nil {
			return nil
		}
		var out []hash.Hash
		for _, e := range node.Data {
			if e.IsLink() {
				out = append(out, *e.Link)
				continue
			}
			for _, t := range e.Bucket {
				out = append(out, t.ValueHash)
			}
		}
		return out
	}
	return nil
}

// prefixHash mirrors EXTENSION-REVISION's ref keying:
// `system/revision/{H}/branches/{name}` where H is the hash of the
// **absolute** tracked prefix.
//
// ⭐ Finding P1-2: a reader cannot find a ref without knowing the
// repository's tracked prefix STRING. H is a hash, so it is not
// discoverable from the published tree by inspection — `branches/` sits
// under a directory named by a digest the reader must compute. A
// repository record (`app/repos/{repo_id}/repo`) that names the prefix is
// therefore not optional metadata for a static reader; it is the entry
// point. Reimplemented here rather than imported because `ext/revision`
// exports `PrefixHash` but not `resolvePrefix`.
func prefixHash(peerID, prefix string) string {
	abs := "/" + peerID + "/" + prefix
	data, _ := ecf.Encode(abs)
	h, _ := hash.Compute("system/tree/path", cbor.RawMessage(data))
	return hex.EncodeToString(h.Bytes())
}

// ── the probe ──────────────────────────────────────────────────────────

func TestRepoStaticProbe_WhatBrowsingARepositoryCosts(t *testing.T) {
	ctx := context.Background()
	const prefix = "wt/"
	const mainBranch = "main"

	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	defer ap.Close()
	peerID := ap.PeerID()

	// ── the repository: one directory, two diverged branches, one tag ──
	//
	// Arch narrowed publication to ONE branch; the second branch stays in
	// the repository because divergence is what makes "follow parents
	// back one step" a real step rather than a walk down a list.
	v1Files := map[string]string{
		"README":            "a repository, statically published\n",
		"src/main.go":       "package main\n\nfunc main() {}\n",
		"src/util/str.go":   "package util\n",
		"src/util/math.go":  "package util\n",
		"docs/guide.md":     "# guide\n",
		"docs/ref/api.md":   "# api\n",
		"docs/ref/cli.md":   "# cli\n",
		"docs/ref/types.md": "# types\n",
	}
	for p, body := range v1Files {
		if _, err := ap.Put(prefix+p, "test/file", body); err != nil {
			t.Fatalf("put %s: %v", p, err)
		}
	}
	v1, err := ap.Revision().Commit(ctx, prefix, "v1")
	if err != nil {
		t.Fatalf("commit v1: %v", err)
	}

	// ⭐ Finding P1-5: **a fresh repository has no branches at all.** A
	// commit advances `head`; a branch ref exists only once something
	// creates one, and only advances with later commits once it is the
	// ACTIVE branch. So "publish one chosen branch" (arch -12-10-e)
	// presupposes a step no draft mentions: the publisher must create and
	// check out the branch it intends to name, or there is no ref for the
	// reader to look up — only `head`, which has no name.
	//
	// ⚠ And `BranchSwitch` could not do this until today: it sent an
	// action `system/revision:branch` does not accept, so it always
	// answered 400 — including from `entity-shell revision branch switch`.
	// Fixed in the same session this probe found it, with its own gates in
	// `entitysdk/revision_branch_switch_test.go`.
	if _, err := ap.Revision().BranchCreate(ctx, prefix, mainBranch, v1.Version); err != nil {
		t.Fatalf("branch create %s: %v", mainBranch, err)
	}
	if _, err := ap.Revision().BranchSwitch(ctx, prefix, mainBranch); err != nil {
		t.Fatalf("branch switch %s: %v", mainBranch, err)
	}

	// A second commit on the published branch, so there is a parent to
	// follow back to.
	if _, err := ap.Put(prefix+"src/main.go", "test/file", "package main\n\nfunc main() { println(1) }\n"); err != nil {
		t.Fatalf("put main.go v2: %v", err)
	}
	if _, err := ap.Put(prefix+"CHANGELOG", "test/file", "v2\n"); err != nil {
		t.Fatalf("put CHANGELOG: %v", err)
	}
	v2, err := ap.Revision().Commit(ctx, prefix, "v2")
	if err != nil {
		t.Fatalf("commit v2: %v", err)
	}

	if _, err := ap.Revision().TagCreate(ctx, prefix, "v0.1.0", v1.Version); err != nil {
		t.Fatalf("tag v0.1.0: %v", err)
	}

	// The diverged branch. Created from v1, so it is not an ancestor of
	// the published head.
	if _, err := ap.Revision().BranchCreate(ctx, prefix, "feature", v1.Version); err != nil {
		t.Fatalf("branch feature: %v", err)
	}

	status, err := ap.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.Head != v2.Version {
		t.Fatalf("premise gone: head is %s, not the v2 commit %s — the walk below would "+
			"be measuring a different history than the one described", status.Head, v2.Version)
	}
	branches, err := ap.Revision().BranchList(ctx, prefix)
	if err != nil {
		t.Fatalf("branch list: %v", err)
	}
	if branches.Branches[mainBranch] != v2.Version {
		t.Fatalf("premise gone: branch %q points at %s, not the head %s — the reader would "+
			"look up a ref that is not the tip and every number below would describe the "+
			"wrong version", mainBranch, branches.Branches[mainBranch], v2.Version)
	}
	if branches.Branches["feature"] != v1.Version {
		t.Fatalf("premise gone: the second branch is not diverged (feature=%s, v1=%s)",
			branches.Branches["feature"], v1.Version)
	}

	// ── publish: static objects, nothing serving them ──────────────────
	//
	// ⭐ Finding P1-4, and it is a shape problem rather than a bug: a
	// repository's static publication needs **two disjoint subtrees** —
	// the refs at `system/revision/{H}/…` and the files at `wt/…` — and
	// `publish.Opts` takes **one** `Prefix`. The only way to get both
	// today is the whole peer, which is why `AllowWholePeer` has to be
	// set here, and that flag exists precisely to make "every byte of
	// this peer lands in an upload directory" a deliberate act. So the
	// numbers below are an UPPER bound on bytes published: a repository
	// publication that could name its two subtrees would emit less.
	// The origin is stood up BEFORE the publish, so the profile the
	// publisher writes advertises the URL the reader will really use.
	// `http.FileServer` reads lazily, so serving an empty directory for a
	// moment is fine — and it keeps the reader honest: a probe that
	// rebased the advertised prefixes onto a different host would be
	// quietly correcting the artifact it is supposed to be reading.
	out := t.TempDir()
	origin := &countingOrigin{}
	srv := httptest.NewServer(origin.handler(out))
	defer srv.Close()

	res, err := publish.Publish(ctx, publish.Opts{
		Peer:           ap,
		Prefix:         "",
		OutputDir:      out,
		OriginURL:      srv.URL,
		References:     repoReferences,
		AllowWholePeer: true,
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	r := &staticReader{base: srv.URL, peerID: peerID, t: t}

	type row struct {
		step    string
		fetches int
		bytes   int64
		note    string
	}
	var table []row
	step := func(name, note string, fn func()) {
		f0, b0 := origin.mark()
		fn()
		f1, b1 := origin.mark()
		table = append(table, row{name, f1 - f0, b1 - b0, note})
	}

	ph := prefixHash(peerID, prefix)

	// ── step 0: enter the origin holding only its root ─────────────────
	step("0. read the advertised transport profile", "every route below is derived from it", func() {
		r.enter()
	})

	// ── step 1: look the branch up by name ─────────────────────────────
	var head types.RevisionEntryData
	step("1. look up branch by name", "arch -12-10-e: a lookup, not a listing", func() {
		ent, why, ok := r.leafWhy("system/revision/" + ph + "/branches/" + mainBranch)
		if !ok {
			t.Fatalf("branch %q did not resolve statically: %s\n"+
				"what the origin DOES hold under system/revision:\n%s",
				mainBranch, why, emittedUnder(out, peerID, "system/revision"))
		}
		head, err = types.RevisionEntryDataFromEntity(ent)
		if err != nil {
			t.Fatalf("decode branch head: %v", err)
		}
	})

	// ── step 2: follow parents back one step ───────────────────────────
	var parent types.RevisionEntryData
	step("2. follow parents back one step", "the version record is {root, parents}", func() {
		if len(head.Parents) == 0 {
			t.Fatal("premise gone: the published head has no parent, so there is nothing to follow")
		}
		ent, ok := r.Get(head.Parents[0])
		if !ok {
			t.Fatalf("parent %s is not at the origin", head.Parents[0])
		}
		parent, err = types.RevisionEntryDataFromEntity(ent)
		if err != nil {
			t.Fatalf("decode parent: %v", err)
		}
	})

	// ── step 3: read one file at a path, IN the published version ──────
	step("3. read one file at a path (in the version)", "CHAMP descent + content", func() {
		valueHash, levels, found := r.descend(head.Root, "src/main.go")
		if !found {
			t.Fatalf("src/main.go not found in the head version's trie (descended %d levels)", levels)
		}
		ent, ok := r.Get(valueHash)
		if !ok {
			t.Fatalf("the file's bound entity %s is not at the origin", valueHash)
		}
		var body string
		if err := ecf.Decode(ent.Data, &body); err != nil {
			t.Fatalf("decode file body: %v", err)
		}
		if !strings.Contains(body, "println(1)") {
			t.Errorf("read the wrong version of src/main.go: %q — the walk resolved, but to "+
				"the parent's bytes, which would make every number below describe the wrong tree", body)
		}
	})

	// ── step 3b: the same file at the HEAD's live bound path ───────────
	//
	// The contrast arch's B-518 needs: the current state of a repository
	// is also path-bound, so reading it is a point read and does not
	// touch the trie at all.
	step("3b. read the same file at its bound path", "the live road: path-bound, no trie", func() {
		if _, ok := r.leaf(prefix + "src/main.go"); !ok {
			t.Fatalf("%ssrc/main.go is not bound at a path on this origin", prefix)
		}
	})

	// ── step 4: list one directory ─────────────────────────────────────
	//
	// ⭐ THE ROW B-518 WAITS ON. Two roads, measured separately, because
	// they are different questions and conflating them is how the
	// upstream question gets answered wrongly.
	var versionListing map[string]hash.Hash
	step("4a. list a directory IN the version (trie walk)", "no path locality: costs the whole trie", func() {
		versionListing, err = tree.CollectAllBindings(r, head.Root, "")
		if err != nil {
			t.Fatalf("walk the version's trie: %v", err)
		}
	})
	var underDocsRef int
	for k := range versionListing {
		if strings.HasPrefix(k, "docs/ref/") {
			underDocsRef++
		}
	}

	step("4b. list the same directory at the bound path", "the publisher's precomputed .list", func() {
		body, _, ok := r.getURL(r.treeURL(prefix+"docs/ref", r.ep.EffectiveTreeListingSuffix()))
		if !ok {
			t.Logf("NOTE: no .list object at %s%sdocs/ref — the listing road is not "+
				"available for this prefix shape, which is itself the answer for 4b", prefix, "")
			return
		}
		var ent entity.Entity
		if err := ecf.Decode(body, &ent); err != nil {
			t.Fatalf("decode listing: %v", err)
		}
	})

	// ── step 5: the log's first page ───────────────────────────────────
	//
	// ⭐ Finding P1-3 is this step's result, whatever it is: `revision:log`
	// is an OPERATION. A static origin has no operations, so a reader
	// either finds a published log record or walks the parent chain
	// itself — one fetch per version, unbounded in history length.
	logDepth := 0
	step("5. read the log's first page", "walked, because a log is an operation", func() {
		cur := head
		seen := map[hash.Hash]bool{}
		for i := 0; i < 10; i++ {
			logDepth++
			if len(cur.Parents) == 0 {
				return
			}
			next := cur.Parents[0]
			if seen[next] {
				return
			}
			seen[next] = true
			ent, ok := r.Get(next)
			if !ok {
				t.Fatalf("log walk: version %s is not at the origin", next)
			}
			cur, err = types.RevisionEntryDataFromEntity(ent)
			if err != nil {
				t.Fatalf("log walk: decode %s: %v", next, err)
			}
		}
	})

	// ── what we could NOT do statically ───────────────────────────────
	notStatic := []string{}
	step("6. (control) list the ref set", "arch dropped this as REQUIRED; measured anyway", func() {
		body, _, ok := r.getURL(r.treeURL("system/revision/"+ph+"/branches", r.ep.EffectiveTreeListingSuffix()))
		if !ok {
			notStatic = append(notStatic,
				"the BRANCH SET: no .list object exists at system/revision/{H}/branches — "+
					"a reader that is not given a branch name cannot discover one")
		} else {
			var ent entity.Entity
			if err := ecf.Decode(body, &ent); err != nil {
				t.Fatalf("decode branch listing: %v", err)
			}
		}
	})

	// ── the table ──────────────────────────────────────────────────────
	var b strings.Builder
	fmt.Fprintf(&b, "\n=== P1 · what browsing a static repository costs ===\n")
	fmt.Fprintf(&b, "published: %d paths, %d content objects, %d bytes on disk\n",
		res.Paths, res.Entities, res.Bytes)
	fmt.Fprintf(&b, "repository: head=%s parent=%s; %d files in the head version\n",
		shortHash(head.Root), shortHash(parent.Root), len(versionListing))
	fmt.Fprintf(&b, "%-46s %8s %10s  %s\n", "step", "fetches", "bytes", "note")
	for _, row := range table {
		fmt.Fprintf(&b, "%-46s %8d %10d  %s\n", row.step, row.fetches, row.bytes, row.note)
	}
	fmt.Fprintf(&b, "\nlisting detail: the version's trie holds %d keys; %d are under docs/ref/.\n",
		len(versionListing), underDocsRef)
	fmt.Fprintf(&b, "a prefix-filtered listing fetched the whole trie to return %d of %d keys.\n",
		underDocsRef, len(versionListing))
	fmt.Fprintf(&b, "\n⚠ DO NOT READ ROW 4a AS GOOD NEWS. This repository holds %d files, and a\n"+
		"CHAMP node fans out 32 ways, so the whole trie IS one node — row 4a measures\n"+
		"the fixture, not the structure. The cost of listing is in the companion table\n"+
		"(TestRepoStaticProbe_WhatListingCostsAsTheRepositoryGrows), where the same\n"+
		"16-file directory costs 601 fetches once the repository holds 4096 files.\n",
		len(versionListing))
	if len(notStatic) > 0 {
		fmt.Fprintf(&b, "\ncould not be produced statically:\n")
		for _, s := range notStatic {
			fmt.Fprintf(&b, "  - %s\n", s)
		}
	}
	if len(origin.misses) > 0 {
		fmt.Fprintf(&b, "\n404s during the walk (%d):\n", len(origin.misses))
		for _, m := range dedupeSorted(origin.misses) {
			fmt.Fprintf(&b, "  - %s\n", m)
		}
	}
	t.Log(b.String())

	// The report is the deliverable, so it is written where a packet can
	// cite it rather than living only in a test log.
	if dir := os.Getenv("P1_REPORT_DIR"); dir != "" {
		path := filepath.Join(dir, "p1-static-repository-walk.txt")
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Errorf("write report: %v", err)
		} else {
			t.Logf("report written to %s", path)
		}
	}
}

// emittedUnder lists what the publisher actually wrote under a subtree.
//
// It exists because the first failure of this probe was *"the branch did
// not resolve"*, which is true of a wrong path, a wrong hash derivation
// and an unpublished subtree alike — three different problems with one
// symptom. A failure that says which is the difference between a minute
// and an afternoon.
func emittedUnder(out, peerID, sub string) string {
	root := filepath.Join(out, peerID, filepath.FromSlash(sub))
	var found []string
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil //nolint:nilerr // a missing subtree is the answer, not an error
		}
		rel, _ := filepath.Rel(filepath.Join(out, peerID), p)
		found = append(found, "  "+filepath.ToSlash(rel))
		return nil
	})
	if len(found) == 0 {
		return "  (nothing — the publisher emitted no object under " + sub + ")"
	}
	sort.Strings(found)
	if len(found) > 25 {
		found = append(found[:25], fmt.Sprintf("  … and %d more", len(found)-25))
	}
	return strings.Join(found, "\n")
}

func shortHash(h hash.Hash) string {
	s := hex.EncodeToString(h.Bytes())
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func dedupeSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

var _ store.ContentStore = (*staticReader)(nil)

// ── the scaling curve: the row B-518 actually waits on ─────────────────

// TestRepoStaticProbe_WhatListingCostsAsTheRepositoryGrows is the other
// half of the measurement, and the half that carries the answer.
//
// # Why the first table was not enough, stated because it was mine
//
// The walk above reports *"list a directory in the version: 1 fetch"* —
// true, and useless. That repository holds 9 files, and a CHAMP node
// fans out 32 ways, so the whole trie IS one node: the number measures
// the fixture, not the structure. Arch asked for this row "even if it
// looks fine", and at one node it looks perfect for the wrong reason.
//
// So this runs the same two reads over repositories of growing size and
// reports the shape of the curve. **A point read should stay nearly
// flat** (it descends by hash bits, so it pays depth, which grows like
// log32 N). **A prefix listing should grow with N**, because
// `EXTENSION-TREE` 4.19 fixes how a key routes and sorts but not where
// it lands, and Appendix B says prefix queries do not navigate the trie
// — which is exactly what meta's AR-10a-1 asked and arch answered "No"
// to in prose. This turns that prose into numbers.
//
// ⚠ What this is NOT: a benchmark, a threshold, or a claim about
// constant factors. Node fetches over `httptest` are not node fetches
// over a CDN, and nothing here models latency, HTTP/2 multiplexing or a
// cache. It measures **how many objects a reader must name**, which is
// the part that does not change when the transport does.
func TestRepoStaticProbe_WhatListingCostsAsTheRepositoryGrows(t *testing.T) {
	if testing.Short() {
		t.Skip("publishes several repositories; -short skips it")
	}
	ctx := context.Background()
	const prefix = "wt/"
	// 16 files per directory, so the listed directory is a constant size
	// and only the repository around it grows. That is the question: does
	// listing a SMALL directory cost more because the REPOSITORY is big?
	const perDir = 16
	sizes := []int{16, 64, 256, 1024, 4096}

	type scaleRow struct {
		files        int
		published    int64
		pointFetches int
		pointBytes   int64
		listFetches  int
		listBytes    int64
		listReturned int
		listDistinct int
		trieKeys     int
		listRoad     int
	}
	var rows []scaleRow

	for _, n := range sizes {
		row := scaleRow{files: n}

		ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
		if err != nil {
			t.Fatalf("CreatePeer: %v", err)
		}

		for i := 0; i < n; i++ {
			p := fmt.Sprintf("src/pkg%03d/file%04d.go", i/perDir, i)
			if _, err := ap.Put(prefix+p, "test/file", fmt.Sprintf("package pkg%03d // %d\n", i/perDir, i)); err != nil {
				ap.Close()
				t.Fatalf("n=%d put %s: %v", n, p, err)
			}
		}
		v1, err := ap.Revision().Commit(ctx, prefix, "v1")
		if err != nil {
			ap.Close()
			t.Fatalf("n=%d commit: %v", n, err)
		}

		out := t.TempDir()
		origin := &countingOrigin{}
		srv := httptest.NewServer(origin.handler(out))

		res, err := publish.Publish(ctx, publish.Opts{
			Peer: ap, Prefix: "", OutputDir: out, OriginURL: srv.URL,
			References: repoReferences, AllowWholePeer: true,
		})
		if err != nil {
			srv.Close()
			ap.Close()
			t.Fatalf("n=%d publish: %v", n, err)
		}
		row.published = res.Bytes

		r := &staticReader{base: srv.URL, peerID: ap.PeerID(), t: t}
		r.enter()

		ent, ok := r.Get(v1.Version)
		if !ok {
			srv.Close()
			ap.Close()
			t.Fatalf("n=%d: the committed version is not at the origin", n)
		}
		version, err := types.RevisionEntryDataFromEntity(ent)
		if err != nil {
			srv.Close()
			ap.Close()
			t.Fatalf("n=%d decode version: %v", n, err)
		}

		// A point read of one known path, deep in the tree.
		target := fmt.Sprintf("src/pkg%03d/file%04d.go", (n-1)/perDir, n-1)
		f0, b0 := origin.mark()
		valueHash, _, found := r.descend(version.Root, target)
		if !found {
			srv.Close()
			ap.Close()
			t.Fatalf("n=%d: %s not found in the version trie", n, target)
		}
		if _, ok := r.Get(valueHash); !ok {
			srv.Close()
			ap.Close()
			t.Fatalf("n=%d: %s resolved to a content object that is not published", n, target)
		}
		f1, b1 := origin.mark()
		row.pointFetches, row.pointBytes = f1-f0, b1-b0

		// A prefix listing of ONE directory, which holds `perDir` files
		// whatever n is.
		dir := fmt.Sprintf("src/pkg%03d/", (n-1)/perDir)
		f0, b0 = origin.mark()
		origin.beginWindow()
		all, err := tree.CollectAllBindings(r, version.Root, "")
		if err != nil {
			srv.Close()
			ap.Close()
			t.Fatalf("n=%d walk trie: %v", n, err)
		}
		for k := range all {
			if strings.HasPrefix(k, dir) {
				row.listReturned++
			}
		}
		f1, b1 = origin.mark()
		row.listFetches, row.listBytes = f1-f0, b1-b0
		row.listDistinct = origin.endWindow()
		row.trieKeys = len(all)

		if row.trieKeys != n {
			t.Errorf("n=%d: the version's trie holds %d keys, not %d — the fixture and the "+
				"measurement disagree about what was committed", n, row.trieKeys, n)
		}
		if row.listReturned != perDir {
			t.Errorf("n=%d: listing %s returned %d entries, want %d", n, dir, row.listReturned, perDir)
		}

		// The contrast road: the publisher's precomputed listing of the
		// same directory, at the live bound path.
		f0, _ = origin.mark()
		if _, _, ok := r.getURL(r.treeURL(prefix+strings.TrimSuffix(dir, "/"), r.ep.EffectiveTreeListingSuffix())); ok {
			f1, _ = origin.mark()
			row.listRoad = f1 - f0
		}

		rows = append(rows, row)
		srv.Close()
		ap.Close()
	}

	var b strings.Builder
	fmt.Fprintf(&b, "\n=== P1 · does listing a directory cost the whole repository? ===\n")
	fmt.Fprintf(&b, "one directory of %d files, in a repository of N files. One version, one trie.\n\n", perDir)
	fmt.Fprintf(&b, "%6s %10s | %8s %9s | %6s %8s %10s %8s | %9s\n",
		"N", "published", "pt-read", "pt-bytes", "list", "distinct", "list-bytes", "returned", ".list road")
	for _, r := range rows {
		fmt.Fprintf(&b, "%6d %10d | %8d %9d | %6d %8d %10d %8d | %9d\n",
			r.files, r.published, r.pointFetches, r.pointBytes,
			r.listFetches, r.listDistinct, r.listBytes, r.listReturned, r.listRoad)
	}
	fmt.Fprintf(&b, "\npt-read  = fetches to read ONE known path in the version (trie descent + content)\n")
	fmt.Fprintf(&b, "list     = fetches to list ONE directory of %d files from the version's trie\n", perDir)
	fmt.Fprintf(&b, "distinct = how many DIFFERENT objects that listing named (the floor a cache reaches)\n")
	fmt.Fprintf(&b, ".list    = fetches for the same listing via the publisher's precomputed object\n")
	if len(rows) >= 2 {
		first, last := rows[0], rows[len(rows)-1]
		fmt.Fprintf(&b, "\nacross %dx more files (%d → %d):\n", last.files/first.files, first.files, last.files)
		fmt.Fprintf(&b, "  a point read went %d → %d fetches\n", first.pointFetches, last.pointFetches)
		fmt.Fprintf(&b, "  listing %d files went %d → %d fetches, %d → %d distinct objects (%d → %d bytes)\n",
			perDir, first.listFetches, last.listFetches,
			first.listDistinct, last.listDistinct, first.listBytes, last.listBytes)
		fmt.Fprintf(&b, "  the directory listed is the SAME SIZE in both rows.\n")
	}
	t.Log(b.String())

	if dir := os.Getenv("P1_REPORT_DIR"); dir != "" {
		path := filepath.Join(dir, "p1-listing-scaling.txt")
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Errorf("write report: %v", err)
		}
	}
}
