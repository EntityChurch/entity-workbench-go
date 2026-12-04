package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ⛔ **The routing defect found on 2026-11-19, as a check.**
//
// `BlobResolveHandler.Handle` routes on two values read out of the
// notification — the source peer-id and the path — and a notification is
// a thing the DELIVERING peer composes. A delivery reaching this handler
// establishes only that the sender may deliver *here*: the delivery token
// minted by our own `Sync` (and the standing policy row `accept` writes)
// name the handler and the operation, not the folder the notification may
// speak about.
//
// So before this fix, any peer whose folder this one had accepted could:
//
//   - name **another peer's** folder prefix, have its own bytes fetched
//     from itself and written into that folder's directory; or
//   - name a **deletion** under that prefix and have the file removed
//     from this disk.
//
// The grant was for one folder. The routing honoured it for every folder.
//
// Two halves close it and each one leaves the other's hole open:
//
//  1. the mount map is keyed on **(peer, prefix)**, so a prefix only
//     routes for the peer it was registered for — without it, a sender
//     claiming its OWN id against another folder's prefix still lands;
//  2. `Handle` refuses a notification whose source peer is not the peer
//     that delivered it (unless the deliverer is this peer itself, which
//     is the backfill dispatching our own synthesized notification) —
//     without it, a sender claiming ANOTHER peer's id still reaches that
//     peer's registration, which is enough for the delete.
//
// This file checks half 1 and the gate on the escape hatch, both of which
// are reachable without standing up two peers and a connection. Half 2 is
// a refusal inside `Handle` and is exercised where a delivery can be
// composed.
func TestBlobResolveMountsAreKeyedOnTheSourcePeer(t *testing.T) {
	const (
		alice   = "2KAliceAliceAliceAliceAliceAliceAliceAliceAl"
		mallory = "2KMalloryMalloryMalloryMalloryMalloryMalloryM"
		prefix  = "local/files/photos/"
		target  = "archives/photos/"
	)

	h := NewBlobResolveHandler()
	h.RegisterMount(alice, prefix, target)

	// The registration routes for alice.
	if got := h.LookupMount(alice, prefix); got != target {
		t.Fatalf("LookupMount(alice, %s) = %q, want %q", prefix, got, target)
	}
	if sp, tp := h.resolveMount(alice, prefix+"holiday.jpg"); sp != prefix || tp != target {
		t.Fatalf("resolveMount(alice, …) = (%q, %q), want (%q, %q)", sp, tp, prefix, target)
	}

	// ⛔ And it routes for NOBODY else. This is the assertion that was
	// impossible to write before the key had a peer in it: the map held
	// one entry, and every caller matched it.
	if got := h.LookupMount(mallory, prefix); got != "" {
		t.Errorf("LookupMount(mallory, %s) = %q — a peer this folder was never shared with "+
			"resolves to its target directory, so a notification it composes writes there",
			prefix, got)
	}
	if sp, tp := h.resolveMount(mallory, prefix+"holiday.jpg"); sp != "" || tp != "" {
		t.Errorf("resolveMount(mallory, %s…) = (%q, %q), want nothing. Mallory is authorized to "+
			"deliver here for ITS OWN folder; naming alice's prefix must not route",
			prefix, sp, tp)
	}

	// Unregistering is per peer too — one peer's unsync must not silently
	// take another peer's routing with it, and the shared-prefix case is
	// exactly where that would happen.
	h.RegisterMount(mallory, "local/files/mine/", "archives/mine/")
	h.UnregisterMount(mallory, "local/files/mine/")
	if got := h.LookupMount(alice, prefix); got != target {
		t.Errorf("unregistering mallory's mount removed alice's routing (%q)", got)
	}
}

// TestBlobResolveWildcardMountRoutesAnySource states what the escape
// hatch does, so that the gate below is guarding something whose cost is
// written down rather than implied.
func TestBlobResolveWildcardMountRoutesAnySource(t *testing.T) {
	h := NewBlobResolveHandler()
	h.RegisterMountAnyPeer("local/files/open/", "archives/open/")

	for _, who := range []string{"2KAnyone", "2KSomeoneElse", ""} {
		if sp, _ := h.resolveMount(who, "local/files/open/f.txt"); sp == "" && who != "" {
			t.Errorf("a wildcard mount did not route for %q; this test exists to record that "+
				"it routes for everyone, so if that changed the gate below is now pointless",
				who)
		}
	}

	// A precise registration still wins over the wildcard, which is what
	// makes a half-migrated handler safe for the peers it does know.
	h.RegisterMount("2KAlice", "local/files/open/", "archives/alices-own/")
	if _, tp := h.resolveMount("2KAlice", "local/files/open/f.txt"); tp != "archives/alices-own/" {
		t.Errorf("the wildcard outranked a peer-keyed registration (target %q) — the fallback "+
			"must be a fallback", tp)
	}
}

// TestNoProductionCodeRegistersAWildcardMount is the gate, in the same
// shape as `TestNothingHereWritesAMergeRule`: the rule is only worth
// stating if something checks it.
//
// ⚠ It scans the repo's non-test Go files, so it fails for a *new*
// production caller rather than for a rule in a document nobody reads.
func TestNoProductionCodeRegistersAWildcardMount(t *testing.T) {
	root := repoRootForScan(t)
	var offenders []string
	scanned := 0

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", ".test-logs", "node_modules", "bin", "obj":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		scanned++
		text := string(body)
		rel, _ := filepath.Rel(root, path)
		// ⚠ The declaring file is exempt, and only it: `RegisterMountAnyPeer`
		// is defined there in terms of the empty-peer key, so a gate that
		// did not exempt it would fail on the definition and teach the
		// next person to delete the gate.
		if strings.HasSuffix(rel, "workbench/blob_resolve.go") {
			return nil
		}
		if strings.Contains(text, "RegisterMountAnyPeer(") {
			offenders = append(offenders, rel)
		}
		// An empty-peer `RegisterMount("" …)` is the same hole with a
		// different spelling, so it is refused by the same gate.
		if strings.Contains(text, `RegisterMount("",`) {
			offenders = append(offenders, rel+` (RegisterMount("", …))`)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	if scanned == 0 {
		t.Fatalf("scanned no files under %s — a gate that reads nothing reports clean", root)
	}
	if len(offenders) > 0 {
		t.Errorf("⛔ production code registers a blob-resolve mount that routes whatever source "+
			"peer a notification claims: %v\n"+
			"A wildcard mount lets any peer authorized to deliver here write into — or delete "+
			"from — a folder shared by somebody else. Pass the peer the binding already "+
			"carries (`SyncBindingData.RemotePeerID`).", offenders)
	}
	t.Logf("scanned %d non-test Go files under %s", scanned, root)
}

// repoRootForScan walks up from the test's working directory to the
// directory holding AGENTS.md, which is the repo root.
//
// ⚠ A gate that silently scans the wrong tree prints identically to a
// clean one, so a root it cannot establish is a fatal error and never a
// default.
func repoRootForScan(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for i := 0; i < 6; i++ {
		if _, statErr := os.Stat(filepath.Join(dir, "AGENTS.md")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("could not find the repo root (no AGENTS.md above %q) — this gate must not "+
		"fall back to scanning a subtree, because a partial scan reports clean", dir)
	return ""
}
