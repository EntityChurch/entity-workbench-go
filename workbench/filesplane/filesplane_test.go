package filesplane

import (
	"go/parser"
	"go/token"
	"io/fs"
	"strconv"
	"strings"
	"testing"
)

// Tier: unit (TESTING-STRATEGY §1) — pure functions and a parse of this
// package's own source. No store, no peer, no filesystem under test.

// TestVocabularyNeedsNoFilesystem is the check that
// `DIRECTION-FILES-AND-FOLDERS.md` §5 said was owed.
//
// That section measured the equivalent claim about core-go's
// `ext/localfiles/types.go` by copying it into a scratch module and
// cross-compiling for `js/wasm` and `wasip1/wasm`. The measurement was
// real but it lived in `.agents/`, which is git-ignored — so it was a
// measurement and not a check, and §5 said so: it becomes a check "when
// there is a folder vocabulary of OURS to assert it against".
//
// This is that assertion, and it is deliberately a parse rather than a
// cross-compile. A cross-compile proves more but only runs when somebody
// remembers the command; this fails in `make test-workbench` on the
// commit that adds the import. The cross-compile remains worth running at
// a release boundary and the command is in the direction doc.
//
// `path` is allowed and `path/filepath` is not. Tree paths are
// forward-slashed always; a host separator reaching a wire path is the
// defect this distinction prevents.
func TestVocabularyNeedsNoFilesystem(t *testing.T) {
	forbidden := map[string]string{
		"os":            "host filesystem and process state",
		"io/fs":         "filesystem interfaces",
		"path/filepath": "HOST-separator paths; tree paths are forward-slashed (use `path`)",
		"syscall":       "the kernel directly",
		"os/exec":       "subprocesses",
		"net":           "the network",
	}

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		// Non-test files only: a _test.go file is not in the wasm build,
		// and this very file needs go/parser to do its job.
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse package dir: %v", err)
	}
	if len(pkgs) == 0 {
		t.Fatal("parsed no packages — the guard would pass vacuously, which is worse than failing")
	}

	checked := 0
	for _, pkg := range pkgs {
		for name, file := range pkg.Files {
			checked++
			for _, imp := range file.Imports {
				p, uerr := strconv.Unquote(imp.Path.Value)
				if uerr != nil {
					t.Fatalf("%s: unquote import %s: %v", name, imp.Path.Value, uerr)
				}
				if why, bad := forbidden[p]; bad {
					t.Errorf("%s imports %q (%s).\n"+
						"The `files/` plane's whole claim is that a person's files need no disk "+
						"underneath them. If this import is genuinely required, the claim is wrong "+
						"and DIRECTION-FILES-AND-FOLDERS.md §4 needs correcting — do not relax the "+
						"guard to make it pass.", name, p, why)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("checked no files — guard passed vacuously")
	}
}

func TestValidateFolderID(t *testing.T) {
	ok := []string{"notes", "Taxes 2026", "a", "writing-drafts", "ünïcode"}
	for _, id := range ok {
		if err := ValidateFolderID(id); err != nil {
			t.Errorf("ValidateFolderID(%q) = %v, want nil", id, err)
		}
	}

	bad := []struct {
		id, why string
	}{
		{"", "empty"},
		{"a/b", "a separator would make one folder look like two"},
		{".", "relative segment"},
		{"..", "relative segment — and an escape if it ever reached a path join"},
		{" notes", "leading space is invisible in every renderer we have"},
		{"notes ", "trailing space likewise"},
		{"no\ttab", "control character"},
		{"no\nnewline", "control character — and it would split a log line"},
	}
	for _, c := range bad {
		if err := ValidateFolderID(c.id); err == nil {
			t.Errorf("ValidateFolderID(%q) = nil, want an error (%s)", c.id, c.why)
		}
	}
}

func TestPathHelpers(t *testing.T) {
	if got, want := FolderPath("notes"), "files/notes"; got != want {
		t.Errorf("FolderPath = %q, want %q", got, want)
	}
	if got, want := ContentPrefix("notes"), "files/notes/"; got != want {
		t.Errorf("ContentPrefix = %q, want %q", got, want)
	}
	if got, want := FilePath("notes", "a/b.md"), "files/notes/a/b.md"; got != want {
		t.Errorf("FilePath = %q, want %q", got, want)
	}
	// A caller that passes a rooted rel must not produce a doubled slash.
	if got, want := FilePath("notes", "/a.md"), "files/notes/a.md"; got != want {
		t.Errorf("FilePath(rooted rel) = %q, want %q", got, want)
	}
}

// TestContentPrefixIsNotASubstringMatch pins the reason ContentPrefix
// carries its trailing slash. Without it, "files/notes" is a prefix of
// "files/notes-archive/x.md" and one folder silently lists another's
// files.
func TestContentPrefixIsNotASubstringMatch(t *testing.T) {
	if _, inside := RelativeToFolder("files/notes-archive/x.md", "notes"); inside {
		t.Error("files/notes-archive/x.md reported as inside folder `notes` — " +
			"a prefix match without the trailing separator leaks between sibling folders")
	}
	if rel, inside := RelativeToFolder("files/notes/x.md", "notes"); !inside || rel != "x.md" {
		t.Errorf("RelativeToFolder = %q, %v; want \"x.md\", true", rel, inside)
	}
}

// TestFolderIsNotItsOwnChild pins that the folder entity's own path is
// not a file in the folder. A caller that let it through would render the
// folder as its first child.
func TestFolderIsNotItsOwnChild(t *testing.T) {
	if rel, inside := RelativeToFolder("files/notes", "notes"); inside {
		t.Errorf("the folder entity path reported as inside itself (rel=%q)", rel)
	}
}

func TestRelativeToFolderAcceptsALeadingSlash(t *testing.T) {
	// Tree paths reach us both ways depending on whether a LocationEntry
	// or a literal was the source.
	rel, inside := RelativeToFolder("/files/notes/x.md", "notes")
	if !inside || rel != "x.md" {
		t.Errorf("RelativeToFolder(rooted) = %q, %v; want \"x.md\", true", rel, inside)
	}
}

func TestFolderIDFromPath(t *testing.T) {
	cases := []struct {
		path, id string
		ok       bool
	}{
		{"files/notes/a/b.md", "notes", true},
		{"files/notes", "notes", true},
		{"/files/notes/a.md", "notes", true},
		{"local/files/notes/a.md", "", false}, // the OTHER plane
		{"docs/notes/a.md", "", false},
		{"files/", "", false},
		{"files", "", false},
	}
	for _, c := range cases {
		id, ok := FolderIDFromPath(c.path)
		if id != c.id || ok != c.ok {
			t.Errorf("FolderIDFromPath(%q) = %q, %v; want %q, %v", c.path, id, ok, c.id, c.ok)
		}
	}
}

// TestTheTwoPlanesAreNotPrefixesOfEachOther is the whole §4.2a warning as
// a test: `files/` and `local/files/` have similar names and mean
// different things, and nothing may read one as the other.
func TestTheTwoPlanesAreNotPrefixesOfEachOther(t *testing.T) {
	const machinePlane = "local/files/"
	if strings.HasPrefix(machinePlane, Prefix) {
		t.Errorf("%q starts with %q — the machine's files would be read as the person's",
			machinePlane, Prefix)
	}
	if strings.HasPrefix(Prefix, machinePlane) {
		t.Errorf("%q starts with %q", Prefix, machinePlane)
	}
	if _, ok := FolderIDFromPath("local/files/notes/a.md"); ok {
		t.Error("a local/files path resolved to a files/ folder id")
	}
}
