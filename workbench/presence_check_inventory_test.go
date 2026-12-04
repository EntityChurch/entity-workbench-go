package workbench_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// presence_check_inventory_test.go — the enforcement point for AP139 and for
// `APP-CONVENTION-FILES` A10-1's SHOULD: *what a run lacks is decided from the
// store's presence of each hash, never by reading the bytes it holds.*
//
// Tier: static. It reads this tree's source, which is the only configuration
// that can see the defect at all — the reason it exists is that **no runtime
// test can.**

// TestNoContentStoreGetDecidesPresence fails on a content-store `Get` whose
// entity is thrown away.
//
// ⛔ **Why this is a source gate and not a behavioural test.** The defect is a
// cost, not a wrong answer: `Get` and `Has` agree on every question, and every
// arm in this package runs on `MemoryContentStore`, where reading an entity you
// already hold is a map lookup. So the defect is **invisible to every test we
// have and to every test we could add at this tier** — it shows up only as a
// sweep that reads a folder's whole content on a disk-backed store, once per
// run, forever.
//
// ⭐ **Its history is the argument for the gate.** `entity-browser-rust` routed
// five defects in their own sync loop on 2026-11-26, one of which (③, *every
// run re-reads every held byte*) we answered **"not ours"** — on the strength
// of `localBlobClosure`'s own comment, which said *presence* directly above a
// loop calling `Get` per chunk. It was ours, identically (AP139). Two sites
// were fixed that day by reading the code carefully. **A third survived the
// careful reading** (`fetchFolderFileClosure`'s blob probe) and a fourth sat in
// `entitysdk`; both were found the next day by grepping for the class. ⇒ The
// lesson is not *read more carefully*. It is **AGENTS.md's rule**: an entry
// that could become a check should become one, because the second instance of a
// cost-shaped defect is found by the instrument or it is not found.
func TestNoContentStoreGetDecidesPresence(t *testing.T) {
	// The pattern is *the entity is discarded*: `_` in the value position of a
	// two-value `Get`. A site that uses the entity is correct and common —
	// `localBlobClosure` must read the blob to see its chunk list — so
	// matching `Get` itself would flag forty honest call sites and the
	// allow-list would swallow the gate.
	//
	// ⚠ Deliberately NOT matched: `ent, _ := cs.Get(h)` (the entity is used
	// and the miss is handled elsewhere, e.g. `mustGet`). The hazard is the
	// mirror of it.
	discards := regexp.MustCompile(`_\s*,\s*\w+\s*:?=\s*\w+\.Get\(`)

	// A store `Get` keyed by a PATH answers a different question and has no
	// `Has`-shaped alternative at the same cost, so the receiver matters. These
	// are the content-store receiver names this tree uses; a new one needs a
	// line here, which is a cheaper failure than a silent exemption.
	contentReceivers := map[string]bool{"cs": true, "ContentStore": true, "contentStore": true}
	receiver := regexp.MustCompile(`(\w+)\.Get\(`)

	allowed := map[string]string{}

	root := ".."
	var goFiles []string
	if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".test-logs", "node_modules", "vendor", "docs", "avalonia", "scripts":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			goFiles = append(goFiles, path)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk the tree: %v", err)
	}
	// The same self-check `bound_file_record_inventory_test.go` carries: a gate
	// that found nothing to look at reports clean, which is the one failure
	// mode a gate must not have.
	if len(goFiles) < 50 {
		t.Fatalf("the walk found only %d .go files, which is too few for this tree — the gate is "+
			"looking in the wrong place and would report clean from an empty search", len(goFiles))
	}

	var offenders []string
	for _, path := range goFiles {
		name := strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(path, root)), "/")
		// Test files are out of scope: a fixture asserting *this hash is not
		// in the store* reads naturally as a discarded `Get`, and the cost
		// this gate is about is a cost the product pays.
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code := line
			if idx := strings.Index(code, "//"); idx >= 0 {
				code = code[:idx]
			}
			if !discards.MatchString(code) {
				continue
			}
			m := receiver.FindStringSubmatch(code)
			if m == nil || !contentReceivers[m[1]] {
				continue
			}
			if why, ok := allowed[name]; ok {
				t.Logf("allowed: %s:%d — %s", name, i+1, why)
				continue
			}
			offenders = append(offenders,
				fmt.Sprintf("%s:%d: %s", name, i+1, strings.TrimSpace(line)))
		}
	}

	if len(offenders) > 0 {
		t.Errorf("%d content-store Get(s) decide PRESENCE and discard the entity they read — "+
			"use `Has`, which is A10-1's SHOULD (presence by hash, never by reading bytes) and "+
			"AP139's fix. On a memory store the two are indistinguishable; on a disk-backed one "+
			"this is the whole cost of a sweep:\n\t%s",
			len(offenders), strings.Join(offenders, "\n\t"))
	}
}
