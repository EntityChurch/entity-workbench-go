package workbench

import (
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/workbench/filesplane"
)

// Tier: model (TESTING-STRATEGY §2) — a real Store over memory
// content/location, no peer, no network, and **no filesystem**, which in
// this file is the claim under test rather than a convenience.
//
// These tests are the spike `DIRECTION-FILES-AND-FOLDERS.md` §8 step 2
// called for: "build one `files/` folder with no disk, end to end. If
// this is hard, the split is wrong and we find out for the price of a
// spike." They are written so that a future reader can see WHICH part of
// the split each one supports, because the document's §7 is explicit
// that the three-noun split is a candidate and not a discipline.

// writeDocInto writes a markdown document at a tree path through the same
// chunk→blob→Put path MarkdownViewModel.Save uses.
//
// ⚠ It stands in for a create-new verb THAT DOES NOT EXIST.
// MarkdownViewModel.EnterEdit refuses a path whose entity is absent
// (markdown_view_model.go:117), so the model can edit and save a file but
// cannot bring one into being — exactly as DIRECTION-FILES-AND-FOLDERS.md
// §2 said ("no create-new, no folder, and no namespace of its own").
// Keeping that gap visible in a helper comment is deliberate: a test that
// silently papered over it would make the plane look more finished than
// it is.
func writeDocInto(t *testing.T, pc *PeerContext, path, title, body string) {
	t.Helper()
	raw := []byte(body)
	ranges := chunker.ChunkFastCDC(raw, types.DefaultChunkSize)
	blobHash, err := content.IngestBlob(raw, ranges, types.ChunkingFastCDC,
		types.DefaultChunkSize, pc.Store().ContentStore())
	if err != nil {
		t.Fatalf("ingest %s: %v", path, err)
	}
	if _, err := pc.Store().Put(path, MarkdownFileType, MarkdownFileData{
		Path:    path,
		Title:   title,
		Content: blobHash,
		Size:    int64(len(raw)),
	}); err != nil {
		t.Fatalf("put %s: %v", path, err)
	}
}

// TestFilesFolder_ExistsWithNoDiskAnywhere is row one of §4's
// composition table — "notes I keep in the system; no disk anywhere" —
// which that table records as INEXPRESSIBLE before this package.
func TestFilesFolder_ExistsWithNoDiskAnywhere(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())

	fd, err := CreateFilesFolder(st, "notes", "My Notes")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	if fd.ID != "notes" || fd.Label != "My Notes" {
		t.Fatalf("folder = %+v", fd)
	}

	ent, ok := st.Get("files/notes")
	if !ok {
		t.Fatal("nothing bound at files/notes")
	}
	if ent.Type != filesplane.FolderType {
		t.Fatalf("type = %q, want %q", ent.Type, filesplane.FolderType)
	}

	// The point of the whole exercise: no mount config was written, so
	// no host directory is implied, named, or required.
	if got := st.List(MountConfigPrefix); len(got) != 0 {
		t.Errorf("creating a folder wrote %d mount config(s) under %s; it must write none",
			len(got), MountConfigPrefix)
	}
	// And nothing landed in the OTHER plane.
	if got := st.List("local/files/"); len(got) != 0 {
		t.Errorf("creating a folder wrote %d entity(ies) under local/files/", len(got))
	}
}

func TestFilesFolder_CreateRefusesDuplicateAndBadID(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())

	if _, err := CreateFilesFolder(st, "notes", ""); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if _, err := CreateFilesFolder(st, "notes", ""); err == nil {
		t.Error("second create succeeded; a create that adopts an existing folder " +
			"makes `new` and `open` the same verb")
	}
	if _, err := CreateFilesFolder(st, "a/b", ""); err == nil {
		t.Error("an id with a separator was accepted")
	}
}

// TestFilesFolder_EndToEnd is the spike's headline: a folder with no
// disk, a document written into it, and a listing that reads it back —
// through the SAME explorer machinery a mount uses.
func TestFilesFolder_EndToEnd(t *testing.T) {
	pc, _, _ := testPeerContext(t)
	st := pc.Store()

	if _, err := CreateFilesFolder(st, "notes", "My Notes"); err != nil {
		t.Fatalf("create: %v", err)
	}
	const body = "# Hello\n\nthis file has never been on a disk"
	writeDocInto(t, pc, filesplane.FilePath("notes", "hello.md"), "Hello", body)

	m := NewFileExplorerModel(st)
	defer m.Close()
	if err := m.SetFolder("notes"); err != nil {
		t.Fatalf("SetFolder: %v", err)
	}

	out := m.Render()
	if out.Error != "" {
		t.Fatalf("render error: %s", out.Error)
	}
	if out.FilesystemRoot != "" {
		t.Errorf("FilesystemRoot = %q, want empty — this folder has no host directory",
			out.FilesystemRoot)
	}
	if out.SourcePrefix != "files/notes/" {
		t.Errorf("SourcePrefix = %q, want files/notes/", out.SourcePrefix)
	}
	if out.TotalFiles != 1 {
		t.Fatalf("TotalFiles = %d, want 1 (entries: %+v, note: %q)",
			out.TotalFiles, out.Entries, out.Note)
	}
	if len(out.Entries) != 1 {
		t.Fatalf("entries = %+v", out.Entries)
	}

	e := out.Entries[0]
	if e.Name != "hello.md" || e.IsDir {
		t.Errorf("entry = %+v", e)
	}
	// The row-decode seam: before rowAdapter existed this was 0, because
	// the listing decoded every path as localfiles.FileData and a
	// doc/markdown-file silently failed that decode.
	if e.Size != int64(len(body)) {
		t.Errorf("Size = %d, want %d — the row decode is reading the wrong plane's record",
			e.Size, len(body))
	}
	if !e.Ingested {
		t.Error("Ingested = false; in the files/ plane the document entity IS the file, " +
			"so there is nothing pending and reporting otherwise invents a gap")
	}
	if e.EntityType != MarkdownFileType {
		t.Errorf("EntityType = %q, want %q", e.EntityType, MarkdownFileType)
	}
	if out.NotIngested != 0 {
		t.Errorf("NotIngested = %d, want 0", out.NotIngested)
	}
}

// TestFilesFolder_SaveRoundTripsThroughTheModel drives the real
// MarkdownViewModel edit→save path at a files/ path, which is the half
// §2 of the direction document predicted "may be nearly free" because
// Save binds at a TREE path with the disk optional.
func TestFilesFolder_SaveRoundTripsThroughTheModel(t *testing.T) {
	pc, _, _ := testPeerContext(t)
	if _, err := CreateFilesFolder(pc.Store(), "notes", ""); err != nil {
		t.Fatalf("create: %v", err)
	}
	path := filesplane.FilePath("notes", "hello.md")
	writeDocInto(t, pc, path, "Hello", "first")

	vm := NewMarkdownViewModel(pc)
	vm.Load(path)
	vm.EnterEdit()
	if !vm.IsEditing() {
		t.Fatal("EnterEdit did not take — the document is not readable at a files/ path")
	}
	vm.UpdateContent("second, longer body")
	if err := vm.Save(); err != nil {
		t.Fatalf("Save at a files/ path: %v", err)
	}

	if out := vm.Render(); out.Content != "second, longer body" {
		t.Errorf("after save, Content = %q", out.Content)
	}

	// And the explorer sees the new size, so the write and the listing
	// agree on one plane.
	m := NewFileExplorerModel(pc.Store())
	defer m.Close()
	if err := m.SetFolder("notes"); err != nil {
		t.Fatalf("SetFolder: %v", err)
	}
	out := m.Render()
	if len(out.Entries) != 1 {
		t.Fatalf("entries = %+v", out.Entries)
	}
	if got, want := out.Entries[0].Size, int64(len("second, longer body")); got != want {
		t.Errorf("Size = %d, want %d", got, want)
	}
}

// TestFilesFolder_NestedPathsInferFolderRows pins that nesting needs no
// entity per level — the explorer already infers a folder from the paths
// beneath it, and that behaviour is plane-independent.
func TestFilesFolder_NestedPathsInferFolderRows(t *testing.T) {
	pc, _, _ := testPeerContext(t)
	if _, err := CreateFilesFolder(pc.Store(), "notes", ""); err != nil {
		t.Fatalf("create: %v", err)
	}
	writeDocInto(t, pc, filesplane.FilePath("notes", "top.md"), "Top", "a")
	writeDocInto(t, pc, filesplane.FilePath("notes", "sub/deep.md"), "Deep", "bbb")

	m := NewFileExplorerModel(pc.Store())
	defer m.Close()
	if err := m.SetFolder("notes"); err != nil {
		t.Fatalf("SetFolder: %v", err)
	}

	out := m.Render()
	if out.TotalFiles != 2 {
		t.Fatalf("TotalFiles = %d, want 2", out.TotalFiles)
	}
	var dir, file *ExplorerEntry
	for i := range out.Entries {
		if out.Entries[i].IsDir {
			dir = &out.Entries[i]
		} else {
			file = &out.Entries[i]
		}
	}
	if dir == nil || dir.Name != "sub" {
		t.Fatalf("no inferred folder row for `sub`: %+v", out.Entries)
	}
	if dir.ChildFiles != 1 || dir.ChildBytes != 3 {
		t.Errorf("folder row = %+v, want ChildFiles 1 / ChildBytes 3", *dir)
	}
	if file == nil || file.Name != "top.md" {
		t.Fatalf("no file row for top.md: %+v", out.Entries)
	}

	// Navigation works too, and the folder entity itself is not a child.
	m.SetDir("sub")
	sub := m.Render()
	if len(sub.Entries) != 1 || sub.Entries[0].Name != "deep.md" {
		t.Errorf("inside sub: %+v", sub.Entries)
	}
}

func TestFilesFolder_SetFolderRefusesWhatDoesNotExist(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())
	m := NewFileExplorerModel(st)
	defer m.Close()

	// Absent: an error, not an empty listing. "No such folder" and "a
	// folder with no files" are different claims (AP33).
	if err := m.SetFolder("nope"); err == nil {
		t.Error("SetFolder on an absent folder returned nil")
	}
	if out := m.Render(); out.Error == "" {
		t.Error("render after a failed bind reports no error")
	}

	// A foreign entity bound at a folder address is possible by sync and
	// must not be adopted as a folder.
	if _, err := st.Put("files/impostor", localfiles.TypeRootConfig,
		localfiles.RootConfigData{Prefix: "local/files/x/", FilesystemRoot: "/tmp/x"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFolder("impostor"); err == nil {
		t.Error("SetFolder adopted a local/files RootConfig as a folder of the person's files")
	}

	if err := m.SetFolder("a/b"); err == nil {
		t.Error("SetFolder accepted a multi-segment id")
	}
}

// TestSetRootRefusesAForeignEntityAtAMountConfigPath is SetFolder's check
// in the other direction, and it exists because none of
// `ext/localfiles`' five *FromEntity helpers checks `ent.Type` (they call
// ecf.Decode and return whatever fits).
//
// Without the type check in SetRoot, a foreign entity at a mount-config
// path decodes into a RootConfig whose fields are all empty — and an
// empty Prefix is not an error, it is the prefix that matches THE WHOLE
// TREE. The mount would then bind and list everything.
func TestSetRootRefusesAForeignEntityAtAMountConfigPath(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())
	m := NewFileExplorerModel(st)
	defer m.Close()

	// A folder of the person's files, bound where a mount config goes.
	if _, err := st.Put(MountConfigPrefix+"notes", filesplane.FolderType,
		filesplane.FolderData{ID: "notes", Label: "N"}); err != nil {
		t.Fatal(err)
	}

	if err := m.SetRoot("notes"); err == nil {
		t.Fatal("SetRoot accepted a non-RootConfig entity as a mount config")
	}
	out := m.Render()
	if out.Error == "" {
		t.Error("render reports no error after a refused bind")
	}
	if out.SourcePrefix == "" && out.TotalFiles > 0 {
		t.Error("bound at the empty prefix — the mount is listing the whole tree")
	}
}

// TestFilesFolder_RebindingToAMountRestoresTwoLayers is the drift guard
// resetBindingLocked exists for. A stale unifiedLayer would report every
// un-ingested file in a real mount as ingested — which is the exact
// failure the explorer was built to make visible.
func TestFilesFolder_RebindingToAMountRestoresTwoLayers(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())
	if _, err := CreateFilesFolder(st, "notes", ""); err != nil {
		t.Fatal(err)
	}

	_, m := explorerFixtureOn(t, st)
	defer m.Close()

	// Bind to the folder, then back to the mount.
	if err := m.SetFolder("notes"); err != nil {
		t.Fatalf("SetFolder: %v", err)
	}
	if err := m.SetRoot(testRoot); err != nil {
		t.Fatalf("SetRoot: %v", err)
	}

	out := m.Render()
	if out.FilesystemRoot != testFSRoot {
		t.Errorf("FilesystemRoot = %q, want %q — the mount's binding did not take",
			out.FilesystemRoot, testFSRoot)
	}
	if out.TotalFiles == 0 {
		t.Fatal("the mount fixture listed nothing")
	}
	// The fixture is built so that only SOME files reached the document
	// layer. If unifiedLayer leaked across the rebind, everything would
	// read as ingested and NotIngested would be 0.
	if out.NotIngested == 0 {
		t.Error("NotIngested = 0 after rebinding to a mount whose fixture has un-ingested " +
			"files — unifiedLayer leaked across the rebind and the ingest gap is now invisible")
	}
	if out.Ingested == out.TotalFiles {
		t.Errorf("Ingested == TotalFiles (%d) in a fixture that has un-ingested files",
			out.TotalFiles)
	}
}

// TestFilesFolder_MountRowsStillDecodeTheirOwnPlane is the other half of
// the seam: extracting the decode behind an interface must not have
// changed what a mount reports.
func TestFilesFolder_MountRowsStillDecodeTheirOwnPlane(t *testing.T) {
	_, m := explorerFixture(t)
	defer m.Close()

	out := m.Render()
	if out.TotalBytes == 0 {
		t.Error("TotalBytes = 0 for a mount fixture with content — the local/files row " +
			"adapter is not reading localfiles.FileData any more")
	}
	var sized int
	for _, e := range out.Entries {
		if !e.IsDir && e.Size > 0 {
			sized++
		}
	}
	if sized == 0 {
		t.Error("no file row carried a size")
	}
}

func TestListFilesFolders(t *testing.T) {
	pc, _, _ := testPeerContext(t)
	st := pc.Store()

	for _, id := range []string{"taxes", "notes"} {
		if _, err := CreateFilesFolder(st, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	// Files inside a folder are not folders.
	writeDocInto(t, pc, filesplane.FilePath("notes", "a.md"), "A", "a")
	writeDocInto(t, pc, filesplane.FilePath("notes", "sub/b.md"), "B", "b")

	got := ListFilesFolders(st)
	if len(got) != 2 {
		t.Fatalf("ListFilesFolders = %+v, want 2 folders", got)
	}
	if got[0].ID != "notes" || got[1].ID != "taxes" {
		t.Errorf("not ID-ordered: %+v", got)
	}
}

// TestFilesFolder_LoadDistinguishesAbsentFromUndecodable pins the three
// outcomes apart. Collapsing the last two is AP33's shape.
func TestFilesFolder_LoadDistinguishesAbsentFromUndecodable(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())

	if _, found, err := LoadFilesFolder(st, "nope"); found || err != nil {
		t.Errorf("absent folder: found=%v err=%v, want false/nil", found, err)
	}

	if _, err := CreateFilesFolder(st, "notes", "N"); err != nil {
		t.Fatal(err)
	}
	fd, found, err := LoadFilesFolder(st, "notes")
	if !found || err != nil || fd.Label != "N" {
		t.Errorf("present folder: %+v found=%v err=%v", fd, found, err)
	}

	if _, err := st.Put("files/weird", MarkdownFileType, MarkdownFileData{Path: "x"}); err != nil {
		t.Fatal(err)
	}
	_, found, err = LoadFilesFolder(st, "weird")
	if !found {
		t.Error("an entity IS bound at files/weird; found must be true")
	}
	if err == nil {
		t.Error("a non-folder entity at a folder address decoded as a folder")
	} else if !strings.Contains(err.Error(), filesplane.FolderType) {
		t.Errorf("error does not name the expected type: %v", err)
	}
}

// TestRowAdaptersDoNotCrossDecode is the evidence that the seam was
// NECESSARY rather than tidy, and it is the reason `rowAdapter` exists at
// all.
//
// ⚠ This test failed when first written, and the failure corrected the
// reasoning behind the seam. The expectation had been that a `doc/*`
// entity would simply fail `localfiles.FileDataFromEntity` and render as
// size 0. It does not: that function (ext/localfiles/types.go:50) calls
// `ecf.Decode` and NEVER CHECKS `ent.Type`, and `local/files/file` shares
// its `path`, `size` and `content` tags with our `doc/*` records — so a
// markdown document decoded into a FileData cleanly and reported the
// right size.
//
// So the pre-seam listing would have looked correct on this plane while
// reading one record type as another, surviving on accidental field
// alignment between two unrelated records. That is worse than a zero,
// because nothing signals it until either side renames a field.
//
// The refusal pinned below is therefore OURS: `localFilesRows.Decode`
// checks the entity type before delegating, because the decoder it
// delegates to will not. Deleting that check makes this test fail and
// restores the type confusion.
func TestRowAdaptersDoNotCrossDecode(t *testing.T) {
	docEnt, err := MarkdownFileData{Path: "files/notes/a.md", Title: "A", Size: 99}.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	mtime := uint64(1700000000000)
	fileEnt, err := localfiles.FileData{
		Path:       "a.md",
		Size:       42,
		ModifiedAt: &mtime,
	}.ToEntity()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := (localFilesRows{}).Decode(docEnt); ok {
		t.Error("the local/files adapter decoded a doc/markdown-file. If this ever " +
			"succeeds, a files/ listing bound to the wrong adapter stops being " +
			"detectable and silently renders wrong sizes instead")
	}
	if _, ok := (filesPlaneRows{}).Decode(fileEnt); ok {
		t.Error("the files adapter decoded a local/files/file")
	}

	// And each reads its own.
	if meta, ok := (filesPlaneRows{}).Decode(docEnt); !ok || meta.Size != 99 {
		t.Errorf("files adapter on its own record: %+v ok=%v", meta, ok)
	}
	meta, ok := (localFilesRows{}).Decode(fileEnt)
	if !ok || meta.Size != 42 {
		t.Errorf("local/files adapter on its own record: %+v ok=%v", meta, ok)
	}
	if meta.ModifiedAtMillis != int64(mtime) {
		t.Errorf("ModifiedAtMillis = %d, want %d", meta.ModifiedAtMillis, mtime)
	}
}

// TestFilesPlane_IsNotTheMachinesPlane is §4.2a's warning, at the model
// layer: the two planes have similar names and a folder of the person's
// files must never be satisfied by a local/files mount of the same name.
func TestFilesPlane_IsNotTheMachinesPlane(t *testing.T) {
	st := NewStore(store.NewMemoryContentStore(), store.NewMemoryLocationIndex())
	_, m := explorerFixtureOn(t, st) // registers mount root `notes`
	defer m.Close()

	// A mount named `notes` exists. A FOLDER named `notes` does not.
	if err := m.SetFolder(testRoot); err == nil {
		t.Fatalf("SetFolder(%q) succeeded because a MOUNT of that name exists — "+
			"the two planes were read as one", testRoot)
	}
	if len(ListFilesFolders(st)) != 0 {
		t.Error("a local/files mount showed up as a folder of the person's files")
	}
}
