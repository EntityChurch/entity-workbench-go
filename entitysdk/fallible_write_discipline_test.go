package entitysdk

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// D29's enforcement point: a store write whose error nobody reads.
//
// On 2026-11-17, `Store.Put` discarded `LocationIndex.Set`'s error and six
// call sites in `workspace_state.go` discarded `Store.Put`'s, so a person
// was told "markdown saved" for a document that never bound. The error
// channel existed at every one of those sites. Nothing could see it,
// because a discarded error is not a compile error in Go and no suite
// asserts on a write that cannot fail in a memory store.
//
// This gate reads CODE, not prose (AP123): a bare-statement call to one of
// the fallible store writes, with no `:=`, no `=`, no `return` and no
// explicit `_ =`, in any non-test Go file in this repo. The explicit `_ =`
// form is allowed on purpose — it is a decision a reviewer can see and
// argue with, which is the whole difference from silence.
//
// Mutation-checked on the day it was written: restoring one
// `ws.store.Put(…)` bare statement in `workspace_state.go` turns it red.
func TestNoStoreWriteDiscardsItsErrorSilently(t *testing.T) {
	// The fallible store surface. Each of these returns an error (or a
	// (value, error) pair) that is load-bearing: the write did not land.
	fallible := regexp.MustCompile(
		`^\s*[A-Za-z_][A-Za-z0-9_.\[\]]*\.(Put|PutCAS|Set|SetWithContext|Retain|Release|ReleaseExcept|IngestBlob)\(`)

	// Exemptions are written down, one per entry, with a reason — never
	// expressed by narrowing the corpus the gate scans. A narrowed corpus
	// goes blind to a receiver nobody thought of and prints byte-identically
	// to a clean run (AP123); an exemption list is something a reviewer can
	// argue with. Keyed on the file plus the statement text, so moving the
	// line does not break the gate but a NEW site is not covered by it.
	exempt := map[string]string{
		"entitysdk/axis1/frame.go|s.Set(name, v)": "compute.Scope.Set binds a " +
			"variable in an in-memory evaluation scope. Returns nothing, touches " +
			"no store, cannot fail.",
	}

	root := repoRootForDiscipline(t)
	var offenders []string
	candidates := 0

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "bin", "node_modules", "obj", "dist", "dist-native", ".test-logs", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		rel, _ := filepath.Rel(root, path)
		for i, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			// Comments and the allowed explicit discard.
			if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "_ =") {
				continue
			}
			if !fallible.MatchString(line) {
				continue
			}
			// An assignment, a return, a condition or an argument position
			// all keep the error reachable.
			if strings.Contains(trimmed, ":=") || strings.Contains(trimmed, "= ") ||
				strings.HasPrefix(trimmed, "return ") || strings.HasPrefix(trimmed, "if ") ||
				strings.HasPrefix(trimmed, "defer ") || strings.HasPrefix(trimmed, "go ") {
				continue
			}
			candidates++
			if _, ok := exempt[filepath.ToSlash(rel)+"|"+trimmed]; ok {
				continue
			}
			offenders = append(offenders, rel+":"+strconv.Itoa(i+1)+": "+trimmed)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	// Anti-vacuity. A gate whose corpus has gone empty — a moved root, a
	// renamed surface, a SkipDir that swallowed the tree — reports clean,
	// and that is the one outcome indistinguishable from doing the work.
	// `candidates` counts every bare-statement match before exemption; the
	// exempted scope write alone keeps it above zero today.
	if candidates == 0 {
		t.Fatalf("the gate matched NOTHING across %q — it cannot be clean, because the "+
			"exempted compute.Scope write is in this tree. The corpus is wrong, not the code", root)
	}

	if len(offenders) > 0 {
		t.Fatalf("a store write's error is discarded at %d site(s) — a write the storage "+
			"refused is reported to the caller as success (D29, AP125). Read the error, or "+
			"write `_ = ` and say why:\n  %s", len(offenders), strings.Join(offenders, "\n  "))
	}
}

// repoRootForDiscipline walks up from the test's working directory to the
// directory holding AGENTS.md — this repo's root, whichever module the test
// runs from.
func repoRootForDiscipline(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("could not find the repo root (no AGENTS.md above %q) — the gate would scan "+
		"nothing and report clean, which is the failure it exists to prevent", dir)
	return ""
}
