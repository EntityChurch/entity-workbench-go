package workbench_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// bound_file_record_inventory_test.go — **the inventory gate for the v1.5
// file-record decoder.**
//
// # Why a gate and not a memory entry
//
// On 2026-11-25 core-go landed DOMAIN-LOCAL-FILES v1.6 DRAFT 4 §11a L-1,
// which split one record type in two: every path now **binds**
// `app/files/file`, and `local/files/file` survives as the shape of a read
// or write RESULT only. Seven production sites in this package read a
// BINDING through the v1.5 decoder and so began answering *not a file* for
// every record — and **a decode that returns absent is indistinguishable
// from an absence**, so nothing errored. A listing lost its rows, the mount
// materialize path skipped every file as `not_a_file_entity`, and conflict
// detection recorded zero conflicts while deliveries overwrote local edits.
//
// ⛔ **The lesson that earned this file is not the type change. It is that
// the first repair fixed FOUR of the seven and was believed complete.** The
// grep that found them was truncated and read from the top; `shellboot` then
// went from 12 failures to 6, and the remaining 6 were the three sites the
// search had missed plus one record this package still *wrote* with the old
// tag. ⇒ **An exhaustive search is a count you compare against, not a list
// you skim** — and the way to hold that is a check that enumerates the sites
// itself and fails on a new one, rather than a sentence asking a future
// session to grep carefully.
//
// Tier: unit (TESTING-STRATEGY §1) — it reads this package's own source.
//
// # What a failure here means
//
// You added a reference to the v1.5 decoder. Decide which one it is:
//
//   - **reading something a path BINDS** → use [workbench.BoundFileRecord],
//     which accepts both tags type-first (F-8). This is almost always the
//     answer.
//   - **reading a `local/files` read/write RESPONSE** → the v1.5 decoder is
//     correct. Add the file to `allowed` below **with the reason**, the way
//     `ingest_transform.go` carries it.
//   - **WRITING a record** → `filesplane.FileData` at
//     `filesplane.FileType`. Nothing in this tree may bind
//     `local/files/file`: the kernel's own handler stopped, and two writers
//     disagreeing about the tag at one path is the shape this gate exists to
//     prevent.
func TestOnlyDocumentedSitesUseTheV15FileDecoder(t *testing.T) {
	// Each entry is a file that may reference the v1.5 decoder, and the
	// reason it may. A reason is not decoration — it is what the next
	// person reads instead of re-deriving the binding/result distinction.
	//
	// Paths are repo-relative, because **the scope is the whole tree and
	// not this package.** Three of the sites that were missed first time
	// were test helpers in `shellboot/` and `shellcmd/`, and a wrong tag
	// in a test is not reliably loud: one only `t.Logf`'d its decode
	// failure, and one returned *not recoverable* for every chain position
	// and so **reported a destructive data loss that had not happened.**
	allowed := map[string]string{
		"workbench/bound_file_record.go": "it IS the two-type reader; the v1.5 arm lives here",
		"workbench/ingest_transform.go": "the Phase-E chain feeds it a `local/files:read` RESPONSE, " +
			"not a binding — L-1 keeps the old tag as the result shape",
		"workbench/files_folder_mount_test.go": "it asserts the tag has NOT reverted to v1.5, so it " +
			"must name the old tag to refuse it",
		"workbench/file_explorer_model_test.go": "a fixture that deliberately BINDS the v1.5 tag, " +
			"which is what exercises BoundFileRecord's compatibility arm",
	}

	// Comments discuss both tags freely and must not trip the gate, so
	// only real code references count. `localfiles.TypeFile` as a bare
	// string in a message is still a reference, which is why this matches
	// the selector rather than the spelling of the type.
	//
	// ⚠ **`localfiles.FileData` as a STRUCT LITERAL is deliberately not
	// matched, and the exclusion is the precise one.** Building that value
	// is how you make a `local/files` read-result fixture or a write
	// request, and both are correct under L-1 — the hazard is only
	// *decoding something a path bound* (`FileDataFromEntity`) or
	// *comparing a binding's tag* (`TypeFile`). Matching the literal made
	// the gate flag four passing fixtures, and a gate that cries about
	// correct code gets its allow-list padded until it means nothing.
	// Note a WRITE is still caught: binding the old record needs
	// `TypeFile` at the `Put`, which is exactly how `mount_sweep.go` was
	// found.
	ref := regexp.MustCompile(`localfiles\.(TypeFile|FileDataFromEntity)`)

	// The repo root is one level up from this package.
	root := ".."
	var goFiles []string
	if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// Skip vendored, generated and non-Go trees. `avalonia/` is
			// the C# frontend and has no Go in it worth scanning.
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
	if len(goFiles) < 50 {
		t.Fatalf("the walk found only %d .go files, which is too few for this tree — the gate is "+
			"looking in the wrong place and would report clean from an empty search", len(goFiles))
	}

	var offenders []string
	var sawAllowed []string
	for _, path := range goFiles {
		name := strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(path, root)), "/")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var hits []string
		for i, line := range strings.Split(string(src), "\n") {
			code := line
			// Strip line comments and skip comment-only lines; the doc
			// comments in this package quote the old decoder by name on
			// purpose, as the record of what changed.
			if idx := strings.Index(code, "//"); idx >= 0 {
				code = code[:idx]
			}
			if strings.TrimSpace(code) == "" {
				continue
			}
			if ref.MatchString(code) {
				hits = append(hits, strings.TrimSpace(line)+"  (line "+itoa(i+1)+")")
			}
		}
		if len(hits) == 0 {
			continue
		}
		if _, ok := allowed[name]; ok {
			sawAllowed = append(sawAllowed, name)
			continue
		}
		offenders = append(offenders, name+":\n      "+strings.Join(hits, "\n      "))
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Errorf("%d file(s) outside the documented set reference the v1.5 file decoder:\n    %s\n\n"+
			"  Since DOMAIN-LOCAL-FILES v1.6 DRAFT 4 §11a L-1, every path BINDS `app/files/file` and\n"+
			"  `local/files/file` is the shape of a read/write RESULT only. Reading a binding through\n"+
			"  the v1.5 decoder returns *absent*, which no caller can tell from a real absence — that\n"+
			"  is how seven sites here failed silently at once.\n\n"+
			"  Reading a BINDING  -> workbench.BoundFileRecord (both tags, type-first per F-8)\n"+
			"  Reading a RESPONSE -> the v1.5 decoder is right; add the file to `allowed` WITH its reason\n"+
			"  WRITING a record   -> filesplane.FileData at filesplane.FileType; nothing here may bind the old tag",
			len(offenders), strings.Join(offenders, "\n    "))
	}

	// ⚠ **And the gate must fail if its own allow-list goes stale**, or a
	// deleted exemption silently becomes a rule nobody is holding.
	for name, reason := range allowed {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("the allow-list exempts %s (%q) and no such file exists — "+
				"remove the entry, or the next file to take that name inherits an exemption "+
				"nobody granted it", name, reason)
			continue
		}
		found := false
		for _, s := range sawAllowed {
			if s == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s is exempted (%q) but no longer references the v1.5 decoder — "+
				"delete the exemption, because an allow-list entry that guards nothing reads "+
				"exactly like one that guards something", name, reason)
		}
	}
}

// TestNoReaderGatesOnTheFilesPlaneTagAlone is the companion gate, and it
// exists because **the gate above did not catch the same failure a second
// time.**
//
// # The failure it was earned on, 2026-12-24
//
// `TestOnlyDocumentedSitesUseTheV15FileDecoder` watches for the OLD tag.
// FILES Amendment 14 added a THIRD: a mounted path binds
// `app/file-bundle/file`. The sites that broke this time were not using
// the v1.5 decoder at all — they were comparing a binding's tag against
// `filesplane.FileType`, the tag that had been correct the day before.
// So every one of them was invisible to a gate keyed on the old spelling,
// and three production roads went silently wrong again:
//
//   - `filesPlaneRows.Decode` dropped every row of a mounted folder;
//   - `FetchFolderBytes` answered *not a file* for every file in one;
//   - `folderFilePaths` counted Amendment 14's declaration records as
//     phantom non-files, one per real file.
//
// ⛔ **And the sharpest part: `localFilesRows.Decode`, sixty lines above
// the first of those in the same file, carried a long doc comment about
// having already been fixed for the identical bug on the sibling plane.**
// A correction that landed as prose beside the uncorrected copy did not
// generalize. ⇒ **A tag comparison is the construct that rots when the
// kernel adds a type, so the gate is keyed on the CONSTRUCT and not on any
// particular tag's spelling** — that is the only form of it that survives
// a fourth type.
//
// Tier: unit (TESTING-STRATEGY §1) — it reads this tree's own source.
//
// # What a failure here means
//
// You compared an entity's type against `filesplane.FileType`. Decide:
//
//   - **gating a READ of something a path binds** → use
//     [workbench.IsFilesPlaneFileType] (F-2's tag plus the bundle entry)
//     and decode with [workbench.BoundFileRecord]. Almost always this.
//   - **gating a read on a plane that is NOT `files/`** → the broader
//     [workbench.IsBoundFileType], but see §4.2a first: the machine plane
//     and the person's plane must not decode each other's records.
//   - **WRITING, or asserting what we wrote** → correct, and not matched
//     here: a `Put` passes the tag as an argument rather than comparing it.
//     Add the file to `allowed` with its reason only for a genuine
//     comparison.
func TestNoReaderGatesOnTheFilesPlaneTagAlone(t *testing.T) {
	// Each entry may compare against F-2's tag, and why. ⚠ Every exemption
	// here is the SAME reason — *this asserts a record we wrote ourselves* —
	// and that is the only reason this gate has ever accepted. A reason
	// that is not that one deserves a second reader.
	allowed := map[string]string{
		"workbench/bound_file_record.go": "it IS the type-first reader; the switch and both " +
			"predicates are the documented home of every tag comparison in this tree",
		"workbench/files_file_test.go": "asserts WriteFilesFile — OUR write — binds the " +
			"convention's record and not a `doc/*` one; the tag is the thing under test",
		"shellcmd/cmd_folder_test.go": "asserts the `folder write` verb — OUR write — binds F-2's " +
			"record, which is what keeps this plane free of migration debt",
		"shellcmd/cmd_local_files_sweep_test.go": "asserts OUR re-baseline sweep (mount_sweep.go) " +
			"binds F-2's record; two writers disagreeing about the tag at one path is the thing " +
			"it refuses",
	}

	// ⚠ Matched: comparing a tag (`==` / `!=`, either operand order, and a
	// `case` arm). NOT matched: passing the tag to a Put, building a
	// FileData, or naming it in a message — those are writes and prose,
	// and a gate that flags correct code gets its allow-list padded until
	// it means nothing (the lesson of the sibling gate's struct-literal
	// exclusion, above).
	ref := regexp.MustCompile(
		`(==|!=)\s*filesplane\.FileType|filesplane\.FileType\s*(==|!=)|case\s+filesplane\.FileType`)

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
	if len(goFiles) < 50 {
		t.Fatalf("the walk found only %d .go files, which is too few for this tree — the gate is "+
			"looking in the wrong place and would report clean from an empty search", len(goFiles))
	}

	var offenders []string
	var sawAllowed []string
	for _, path := range goFiles {
		name := strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(path, root)), "/")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var hits []string
		for i, line := range strings.Split(string(src), "\n") {
			code := line
			if idx := strings.Index(code, "//"); idx >= 0 {
				code = code[:idx]
			}
			if strings.TrimSpace(code) == "" {
				continue
			}
			if ref.MatchString(code) {
				hits = append(hits, strings.TrimSpace(line)+"  (line "+itoa(i+1)+")")
			}
		}
		if len(hits) == 0 {
			continue
		}
		if _, ok := allowed[name]; ok {
			sawAllowed = append(sawAllowed, name)
			continue
		}
		offenders = append(offenders, name+":\n      "+strings.Join(hits, "\n      "))
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Errorf("%d file(s) outside the documented set gate a read on F-2's tag alone:\n    %s\n\n"+
			"  FILES Amendment 14 makes a MOUNTED path bind `app/file-bundle/file`, so a reader\n"+
			"  admitting only `app/files/file` drops every file of a mounted folder — silently,\n"+
			"  by returning *not a file* rather than by erroring. Three production roads failed\n"+
			"  exactly this way on 2026-12-24, one of them sixty lines below the same fix.\n\n"+
			"  Reading the `files/` plane -> workbench.IsFilesPlaneFileType + workbench.BoundFileRecord\n"+
			"  Reading another plane      -> workbench.IsBoundFileType, but read §4.2a first\n"+
			"  WRITING, or asserting our own write -> correct; add the file to `allowed` WITH its reason",
			len(offenders), strings.Join(offenders, "\n    "))
	}

	for name, reason := range allowed {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("the allow-list exempts %s (%q) and no such file exists — "+
				"remove the entry, or the next file to take that name inherits an exemption "+
				"nobody granted it", name, reason)
			continue
		}
		found := false
		for _, s := range sawAllowed {
			if s == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s is exempted (%q) but no longer compares against F-2's tag — "+
				"delete the exemption, because an allow-list entry that guards nothing reads "+
				"exactly like one that guards something", name, reason)
		}
	}
}

// itoa avoids an strconv import for one call in a message.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
