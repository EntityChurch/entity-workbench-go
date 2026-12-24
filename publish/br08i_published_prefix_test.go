package publish_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.entitychurch.org/entity-core-go/core/store"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/fetch"
	"entity-workbench-go/publish"
)

// `BR-08i-1` — the declared prefix and the trie's key space must be the
// SAME one of EXTENSION-TREE §3.3's three admissible shapes.
//
// §3.3 `[MUST; ruled 2026-08-08]` admits exactly three, and each one
// fixes the key space it goes with:
//
//	"system/"      peer-relative   → keys relative to /{peer}/system/
//	"/{peer}/"     peer-qualified  → keys relative to /{peer}/
//	"/"            universal tree  → the trim is a NO-OP, keys are FULLY QUALIFIED
//
// A publisher that declares one shape and keys under another is not
// making a cosmetic mistake: a consumer reconstructs `absolute_prefix +
// relative_key` (§3.3) and gets a path that names no peer, which arrives
// as a 404 — read by every operator as a withholding origin rather than
// as a producer defect.
//
// ⛔ **This is exactly what our `Prefix: ""` publish did.** `MintOpts.Prefix`
// is peer-relative by contract and `""` means the whole peer namespace, so
// `trieBindings` keyed relative to `QualifyPath(peerID, "")` = `/{peer}/` —
// shape 2, correctly — while `publishedPrefix("")` declared `"/"` — shape 3.
// Reported by `entity-browser-rust` (`ROUTING-2026-12-08-i`) after they fixed
// the MIRROR of it in their own reader, which had been reading `"/"` as *no
// prefix* and passing a peer-relative key straight through. **Two bugs that
// cancel make a passing gate**, and neither seat could see it from its own
// fixtures.
//
// The gate is stated over §3.3's reconstruction rule and NOT over a literal
// prefix string, deliberately: both of the fixes browser-rust offered (declare
// `/{peer}/`, or key fully qualified and keep declaring `"/"`) conform, and
// this test must pass under either. It fails only on a producer whose two
// halves disagree.
//
// ⛔ **The publisher's own location index CANNOT be the oracle here, and
// finding out why is half the value of this gate.** The first version of this
// test resolved each reconstructed path through `ap.RawLocationIndex().Get` —
// and reported the peer-root arm CLEAN while it was broken. `NamespacedIndex`
// qualifies a BARE path against the local namespace (core-go
// `core/store/namespaced_test.go:476` asserts it in as many words: *"Set via
// qualified path, get via bare path"*), so `docs/page-00` — the very
// under-qualified string a consumer would 404 on — resolves locally. The index
// forgives precisely the mistake under test.
//
// **That is also the whole reason this defect lived for three months in two
// implementations.** A qualification bug is invisible to every oracle that has
// a local namespace to supply the missing half. So the oracle below is
// consumer-shaped: the reconstructed path must be ABSOLUTE and must name the
// publishing peer, judged from the string alone, which is all a consumer has.
//
// Tier: integration (real HTTP, real emitted directory, our own verifying
// consumer walking the signed root).
func TestBR08i_TheDeclaredPrefixAndTheKeySpaceAreTheSameShape(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefix string
		// whole is the operator's explicit acknowledgement that the
		// publish commits to `system/` keys too — required for the
		// peer-root scan, meaningless for the narrow one.
		whole bool
	}{
		// The narrow prefix is the CONTROL: it was conformant before this
		// gate existed and must stay so. It is what localizes the defect —
		// without it a red run looks like a consumer bug.
		{name: "peer-relative prefix (the control)", prefix: "docs/"},
		// The peer-root scan is the gate.
		{name: "whole peer namespace (the gate)", prefix: "", whole: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
			if err != nil {
				t.Fatalf("CreatePeer: %v", err)
			}
			t.Cleanup(func() { ap.Close() })

			var seeded []string
			for i := 0; i < 8; i++ {
				p := fmt.Sprintf("docs/page-%02d", i)
				if _, err := ap.Store().Put(p, "test/note", map[string]string{
					"body": "reconstructed by prefix + relative_key",
				}); err != nil {
					t.Fatalf("seed %s: %v", p, err)
				}
				seeded = append(seeded, p)
			}

			dir := t.TempDir()
			srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
			t.Cleanup(srv.Close)

			if _, err := publish.Publish(ctx, publish.Opts{
				Peer: ap, Prefix: tc.prefix, OutputDir: dir, OriginURL: srv.URL,
				AllowWholePeer: tc.whole,
			}); err != nil {
				t.Fatalf("Publish(prefix=%q): %v", tc.prefix, err)
			}

			layout, err := fetch.LoadLayout(ctx, srv.URL, nil)
			if err != nil {
				t.Fatalf("LoadLayout: %v", err)
			}
			c := fetch.NewConsumer(layout, nil)

			root, err := c.VerifiedRoot(ctx)
			if err != nil {
				t.Fatalf("VerifiedRoot: %v", err)
			}
			walk, err := c.Walk(ctx, root.Data.RootHash)
			if err != nil {
				t.Fatalf("Walk: %v", err)
			}

			peerID := ap.PeerID()
			declared := root.Data.Prefix
			t.Logf("published prefix=%q declared=%q → absolute_prefix=%q, %d committed keys",
				tc.prefix, declared, fetch.AbsolutePrefix(declared, peerID), len(walk.Bindings))

			// §3.3a: REQUIRED, and a non-empty prefix MUST end with "/".
			if declared == "" {
				t.Errorf("declared prefix is empty; §3.3a makes the field REQUIRED")
			} else if declared[len(declared)-1] != '/' {
				t.Errorf("declared prefix %q does not end in %q, which §3.3 makes a MUST", declared, "/")
			}

			wantNS := peerID
			bad := 0
			for _, b := range walk.Bindings {
				abs := fetch.AbsolutePath(declared, peerID, b.Key)
				ns, bare := store.SplitNamespace(abs)
				if ns == "" || bare == "" || ns != wantNS {
					bad++
					if bad <= 4 {
						t.Errorf("committed key %q reconstructs to %q under declared prefix %q, which "+
							"names peer %q — a consumer joining `absolute_prefix + relative_key` (§3.3) "+
							"gets a path outside the publisher's namespace and 404s, and reads that as a "+
							"withholding origin rather than as our defect", b.Key, abs, declared, ns)
					}
				}
			}
			if bad > 4 {
				t.Errorf("... and %d more of the %d committed keys reconstruct outside the publisher's "+
					"namespace", bad-4, len(walk.Bindings))
			}
			if bad == 0 && len(walk.Bindings) == 0 {
				t.Fatalf("the signed root commits to nothing, so this gate measured nothing")
			}

			// The seeded keys specifically: whatever the shape, each must
			// reconstruct back to the absolute path it was stored at.
			for _, s := range seeded {
				want := "/" + peerID + "/" + s
				found := false
				for _, b := range walk.Bindings {
					if fetch.AbsolutePath(declared, peerID, b.Key) == want {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("no committed key reconstructs to the seeded path %q", want)
				}
			}
		})
	}
}
