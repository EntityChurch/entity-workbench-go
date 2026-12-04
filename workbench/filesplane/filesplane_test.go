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
	// F-1: the record binds INSIDE the folder's prefix, so that it travels
	// with the folder under a `pull` (F-7, F-11). It was `files/notes`
	// until 2026-11-11.
	if got, want := FolderPath("notes"), "files/notes/.folder"; got != want {
		t.Errorf("FolderPath = %q, want %q", got, want)
	}
	if got, want := ContentPrefix("notes"), "files/notes/"; got != want {
		t.Errorf("ContentPrefix = %q, want %q", got, want)
	}
	if !strings.HasPrefix(FolderPath("notes"), ContentPrefix("notes")) {
		t.Error("the folder record is not under the folder's own prefix; a pull would not carry it")
	}
	if got, err := FilePath("notes", "a/b.md"); err != nil || got != "files/notes/a/b.md" {
		t.Errorf("FilePath = %q, %v", got, err)
	}
	// A caller that passes a rooted rel must not produce a doubled slash.
	if got, err := FilePath("notes", "/a.md"); err != nil || got != "files/notes/a.md" {
		t.Errorf("FilePath(rooted rel) = %q, %v", got, err)
	}
}

// TestIsFolderRecordPath pins the one place the record's layout is known.
func TestIsFolderRecordPath(t *testing.T) {
	for _, c := range []struct {
		path, wantID string
		want         bool
	}{
		{"files/notes/.folder", "notes", true},
		{"/files/notes/.folder", "notes", true},
		{"files/notes/a.md", "", false},
		{"files/notes", "", false},
		{"files/.folder", "", false},
		// Depth-one only: a nested `.folder` is an ordinary file, not a
		// second folder record.
		{"files/notes/sub/.folder", "", false},
		{"local/files/notes/.folder", "", false},
	} {
		id, ok := IsFolderRecordPath(c.path)
		if ok != c.want || id != c.wantID {
			t.Errorf("IsFolderRecordPath(%q) = %q, %v; want %q, %v", c.path, id, ok, c.wantID, c.want)
		}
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

// TestFolderIsNotItsOwnChild pins that neither the folder's prefix nor
// its own record is a file in the folder. A caller that let either
// through would render it as the folder's first child.
//
// ⚠ The second case ARRIVED with F-1. While the record sat at
// `files/{id}` it was outside the content prefix and excluded by
// arithmetic; inside the prefix it has to be excluded on purpose.
func TestFolderIsNotItsOwnChild(t *testing.T) {
	if rel, inside := RelativeToFolder("files/notes", "notes"); inside {
		t.Errorf("the folder prefix reported as inside itself (rel=%q)", rel)
	}
	if rel, inside := RelativeToFolder("files/notes/.folder", "notes"); inside {
		t.Errorf("the folder's own record reported as a file in it (rel=%q) — "+
			"every folder would list a phantom first file called %q", rel, FolderRecordName)
	}
	// But a nested one is a real file.
	if rel, inside := RelativeToFolder("files/notes/sub/.folder", "notes"); !inside || rel != "sub/.folder" {
		t.Errorf("RelativeToFolder(nested .folder) = %q, %v; want \"sub/.folder\", true", rel, inside)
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

// TestPlaneHelpersAcceptAPeerQualifiedPath is AP58's arm, and it is here
// because the bug it pins was LIVE and its own test could not see it.
//
// `Store.List` returns PEER-QUALIFIED paths (`/{peer_id}/files/{id}/…`)
// while every literal in our source is peer-relative (`files/{id}/…`). A
// helper that only matched the relative spelling returned a confidently
// empty answer against a real store — `ListFilesFolders` reported zero
// folders on a peer that had them — and the workbench test did not fail,
// because the store it drives happens to list relative paths. It surfaced
// only when a shell verb ran the same function against a real peer.
//
// ⇒ **Both spellings, in every helper that takes a path**, and asserted
// here rather than at one call site.
func TestPlaneHelpersAcceptAPeerQualifiedPath(t *testing.T) {
	const pid = "2KHfy1T6NGE1DktBoDX1QiAoY1LTTqsSdtzf5zybQLBcF6"
	const id = "e17b512e9ce4e31d8df53926f5730e99"

	for _, p := range []string{
		"files/" + id + "/.folder",
		"/files/" + id + "/.folder",
		"/" + pid + "/files/" + id + "/.folder",
	} {
		got, ok := IsFolderRecordPath(p)
		if !ok || got != id {
			t.Errorf("IsFolderRecordPath(%q) = %q, %v; want %q, true", p, got, ok, id)
		}
	}
	for _, p := range []string{
		"files/" + id + "/a.md",
		"/" + pid + "/files/" + id + "/a.md",
		"/" + pid + "/files/" + id + "/.folder",
	} {
		got, ok := FolderIDFromPath(p)
		if !ok || got != id {
			t.Errorf("FolderIDFromPath(%q) = %q, %v; want %q, true", p, got, ok, id)
		}
	}
	// A path in the OTHER plane must still be refused in both spellings —
	// dropping a leading segment must not turn `local/files/…` into a
	// folder of the person's files.
	for _, p := range []string{
		"local/files/notes/a.md",
		"/" + pid + "/local/files/notes/a.md",
		"/" + pid + "/app/workbench/folders/notes",
	} {
		if got, ok := FolderIDFromPath(p); ok {
			t.Errorf("FolderIDFromPath(%q) = %q, true — a path outside the plane was adopted", p, got)
		}
		if got, ok := IsFolderRecordPath(p); ok {
			t.Errorf("IsFolderRecordPath(%q) = %q, true", p, got)
		}
	}
	// And the segment drop happens AT MOST once, so a doubly-qualified
	// path is not quietly accepted.
	if got, ok := FolderIDFromPath("/" + pid + "/" + pid + "/files/" + id + "/a.md"); ok {
		t.Errorf("a doubly-qualified path was accepted as %q", got)
	}
}

// TestRelativeToFolderAcceptsAQualifiedPath — the third helper to need
// this, and the third place the bug was live. See
// TestPlaneHelpersAcceptAPeerQualifiedPath for why it kept surviving its
// own tests: every literal in a test is relative, and only a real store's
// listing is qualified.
func TestRelativeToFolderAcceptsAQualifiedPath(t *testing.T) {
	const pid = "2KHfy1T6NGE1DktBoDX1QiAoY1LTTqsSdtzf5zybQLBcF6"
	for _, p := range []string{
		"files/notes/a.md",
		"/files/notes/a.md",
		"/" + pid + "/files/notes/a.md",
	} {
		if rel, ok := RelativeToFolder(p, "notes"); !ok || rel != "a.md" {
			t.Errorf("RelativeToFolder(%q) = %q, %v; want \"a.md\", true", p, rel, ok)
		}
	}
	// Qualified forms of the exclusions must also be excluded.
	for _, p := range []string{
		"/" + pid + "/files/notes/.folder",
		"/" + pid + "/files/notes",
	} {
		if rel, ok := RelativeToFolder(p, "notes"); ok {
			t.Errorf("RelativeToFolder(%q) = %q, true; the record and the prefix are not files", p, rel)
		}
	}
	// And a sibling folder's file is still not this folder's.
	if rel, ok := RelativeToFolder("/"+pid+"/files/notes-archive/a.md", "notes"); ok {
		t.Errorf("sibling leak: %q", rel)
	}
}
