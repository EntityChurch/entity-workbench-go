package shellcmd

import (
	"strings"
	"testing"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// cmd_folder_test.go — the `folder` verb, which is what makes the `files/`
// plane reachable by a person at all.
//
// Tier: integration over a real peer and store (TESTING-STRATEGY §3) — the
// verb's whole job is to drive the workbench model against a store, and a
// unit test with a fake would not have caught the thing this file exists
// for.
//
// ⛔ **The gap these tests close was invisible to `make reachability` for
// as long as it existed.** That sweep walks `workbench/*_model.go`; the
// folder API is in `workbench/files_folder.go`, so `CreateFilesFolder`,
// `ListFilesFolders` and `LoadFilesFolder` had no verb and no panel while
// the sweep printed *"ok, every model has a surface"* (AP110 — a gate
// scoped to one corpus reads as a gate on the rule). The sweep now has a
// noun-level arm, mutation-checked both ways against this very verb.

func folderShell(t *testing.T) (*Shell, *workbench.Store) {
	t.Helper()
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })
	return &Shell{ShellWorkspace: NewShellWorkspace(ap, "self", "")}, ap.Store()
}

// TestCmdFolderNewMintsAnIDAndTakesNoneFromTheCaller is the F-1 rule at the
// surface: the id is minted, carries ≥128 bits, and is NOT derived from the
// label — so the verb has no way to supply one.
func TestCmdFolderNewMintsAnIDAndTakesNoneFromTheCaller(t *testing.T) {
	sh, st := folderShell(t)

	out := run(t, sh, cmdFolder, "new", "My Notes")
	if !strings.Contains(out, "My Notes") {
		t.Errorf("output does not name the label: %s", out)
	}

	folders := workbench.ListFilesFolders(st)
	if len(folders) != 1 {
		t.Fatalf("after `folder new`, the store holds %d folder(s)", len(folders))
	}
	f := folders[0]
	if f.Record.Label != "My Notes" {
		t.Errorf("label = %q", f.Record.Label)
	}
	// Minted, not derived: the id must not be the label in any guise.
	if strings.Contains(strings.ToLower(f.ID), "notes") {
		t.Errorf("id %q looks derived from the label; F-1 forbids it, because every "+
			"attachment keys on the folder's prefix and a rename must not re-key a "+
			"person's history", f.ID)
	}
	if len(f.ID) != filesplane.FolderIDBytes*2 {
		t.Errorf("id %q is %d chars, want %d (F-1's 128-bit floor, hex)",
			f.ID, len(f.ID), filesplane.FolderIDBytes*2)
	}

	// The same label twice is two folders, which is the observable
	// consequence of the id not being derived.
	if _, err := cmdFolder(sh, []string{"new", "My Notes"}); err != nil {
		t.Fatalf("a second folder with the same label was refused: %v", err)
	}
	if got := workbench.ListFilesFolders(st); len(got) != 2 {
		t.Errorf("two folders named `My Notes` collapsed to %d", len(got))
	}

	// And the whole point of the plane: no disk was touched.
	if mounts := st.List(workbench.MountConfigPrefix); len(mounts) != 0 {
		t.Errorf("`folder new` wrote %d mount config(s); a folder of the person's "+
			"files needs no host directory", len(mounts))
	}
	if other := st.List("local/files/"); len(other) != 0 {
		t.Errorf("`folder new` wrote %d entity(ies) into the MACHINE's files plane", len(other))
	}
}

// TestCmdFolderNewReportsTheAddressesAPersonWillNeed pins that the verb
// says where the folder is, because the id is opaque by rule and a person
// who cannot see the prefix cannot mount, share or inspect it.
func TestCmdFolderNewReportsTheAddressesAPersonWillNeed(t *testing.T) {
	sh, st := folderShell(t)
	out := run(t, sh, cmdFolder, "new", "Taxes")

	id := workbench.ListFilesFolders(st)[0].ID
	for _, want := range []string{
		id,
		filesplane.FolderPath(id),    // files/{id}/.folder
		filesplane.ContentPrefix(id), // files/{id}/
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not carry %q:\n%s", want, out)
		}
	}
	// It must not imply a directory was made. The verb's own text is the
	// only place this distinction reaches a person.
	if !strings.Contains(out, "no mount") && !strings.Contains(out, "needs no disk") {
		t.Errorf("output does not say that no directory was created:\n%s", out)
	}
}

func TestCmdFolderLsAndShow(t *testing.T) {
	sh, st := folderShell(t)

	// Empty is its own answer, and says what to do about it.
	empty := run(t, sh, cmdFolder, "ls")
	if !strings.Contains(empty, "folder new") {
		t.Errorf("the empty listing does not name the verb that fixes it: %s", empty)
	}

	run(t, sh, cmdFolder, "new", "Notes")
	id := workbench.ListFilesFolders(st)[0].ID

	listing := run(t, sh, cmdFolder, "ls")
	if !strings.Contains(listing, id) || !strings.Contains(listing, "Notes") {
		t.Errorf("listing = %s", listing)
	}

	show := run(t, sh, cmdFolder, "show", id)
	if !strings.Contains(show, "Notes") || !strings.Contains(show, "(empty)") {
		t.Errorf("show of an empty folder = %s", show)
	}

	// A file in the folder is listed; the folder's OWN record is not.
	if _, err := st.Put(filesplane.ContentPrefix(id)+"a.md", workbench.MarkdownFileType,
		workbench.MarkdownFileData{Path: "a.md", Size: 1}); err != nil {
		t.Fatal(err)
	}
	show = run(t, sh, cmdFolder, "show", id)
	if !strings.Contains(show, "a.md") {
		t.Errorf("show does not list the file: %s", show)
	}
	// ⚠ Checked against the FILE ENTRIES only, not the whole output: the
	// `record:` line legitimately ends in `.folder`, and a substring
	// search over everything flags it. A test that reports a correct
	// surface as broken is the other half of this gate's job.
	for _, line := range strings.Split(show, "\n") {
		entry, isEntry := strings.CutPrefix(line, "    ")
		if isEntry && strings.TrimSpace(entry) == filesplane.FolderRecordName {
			t.Errorf("show lists the folder's own record as a file in it — the record "+
				"is inside the prefix since F-1 and has to be excluded on purpose:\n%s", show)
		}
	}
	if !strings.Contains(show, "1 file") {
		t.Errorf("show reports the wrong count: %s", show)
	}
}

// TestCmdFolderShowDistinguishesTheThreeStates keeps absent, present, and
// present-but-no-record apart. Collapsing any two is AP33's shape, and the
// middle one is reachable by design: F-11 means a `pull` can deliver a file
// before the folder's record.
func TestCmdFolderShowDistinguishesTheThreeStates(t *testing.T) {
	sh, st := folderShell(t)

	// Absent: an error, not an empty folder.
	if _, err := cmdFolder(sh, []string{"show", "nope"}); err == nil {
		t.Error("`folder show` on an absent folder returned no error")
	}

	// Files but no record: NOT an error — the folder exists, it just has
	// no label yet, and saying so is different from inventing one.
	if _, err := st.Put("files/arrived/first.md", workbench.MarkdownFileType,
		workbench.MarkdownFileData{Path: "first.md", Size: 1}); err != nil {
		t.Fatal(err)
	}
	out := run(t, sh, cmdFolder, "show", "arrived")
	if !strings.Contains(out, "first.md") {
		t.Errorf("a folder with files and no record did not list them: %s", out)
	}
	if !strings.Contains(out, "no record") {
		t.Errorf("output does not say the record is missing, so an unlabelled folder "+
			"is indistinguishable from one labelled with its id: %s", out)
	}
	if ls := run(t, sh, cmdFolder, "ls"); !strings.Contains(ls, "no label yet") {
		t.Errorf("the listing does not mark the folder as unlabelled: %s", ls)
	}

	// Present but undecodable: its own outcome, reported as one.
	if _, err := st.Put("files/weird/.folder", workbench.MarkdownFileType,
		workbench.MarkdownFileData{Path: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cmdFolder(sh, []string{"show", "weird"}); err == nil {
		t.Error("a foreign entity at a folder's record address was shown as a folder; " +
			"F-8 makes a reader check the type, and a sync can deliver anything there")
	}
}

func TestCmdFolderRefusesWhatItCannotDo(t *testing.T) {
	sh, _ := folderShell(t)
	for _, args := range [][]string{
		{},
		{"wat"},
		{"new"},
		{"new", "   "},
		{"show"},
		{"show", "a", "b"},
	} {
		if _, err := cmdFolder(sh, args); err == nil {
			t.Errorf("folder %v was accepted", args)
		}
	}
}

// TestCmdFolderWriteAndRm covers the two verbs that make a folder hold
// something, and the one sentence each of them owes a person.
//
// ⚠ The surface text is asserted, not just the store state. Both verbs
// have an outcome that looks like success and is not the one the person
// expects: `write` can be a no-op (F-3 forbids rebinding unchanged
// bytes), and `rm` can delete locally without the delete ever leaving
// this device (F-11 — a delete travels only as a version). Each state is
// locally consistent, so only the sentence distinguishes them.
func TestCmdFolderWriteAndRm(t *testing.T) {
	sh, st := folderShell(t)
	run(t, sh, cmdFolder, "new", "Notes")
	id := workbench.ListFilesFolders(st)[0].ID

	out := run(t, sh, cmdFolder, "write", id, "a.txt", "hello", "world")
	if !strings.Contains(out, "wrote a.txt") {
		t.Errorf("write output = %s", out)
	}
	ent, ok := st.Get(filesplane.ContentPrefix(id) + "a.txt")
	if !ok {
		t.Fatalf("nothing bound at %sa.txt", filesplane.ContentPrefix(id))
	}
	if ent.Type != filesplane.FileType {
		t.Fatalf("the verb bound a %s, want %s — the convention's record is what keeps this "+
			"plane free of migration debt", ent.Type, filesplane.FileType)
	}
	rec, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	// "hello world": the verb joins its text arguments with a space.
	if rec.Size != uint64(len("hello world")) {
		t.Errorf("size = %d, want %d", rec.Size, len("hello world"))
	}
	// F-2: no guessed media type from the name, ever.
	if rec.MediaType != nil {
		t.Errorf("the verb declared media_type=%q; a host MUST NOT write a guess from the "+
			"extension, because two hosts' extension tables differ", *rec.MediaType)
	}

	// F-3 at the surface.
	again := run(t, sh, cmdFolder, "write", id, "a.txt", "hello", "world")
	if !strings.Contains(again, "unchanged") {
		t.Errorf("re-writing identical bytes did not say so: %s", again)
	}

	// `rm` says what still has to happen before the delete is on the
	// person's other devices, because this folder is unversioned.
	//
	// ⛔ **It used to assert the words "stays on this device", and that
	// sentence was FALSE.** An explicit `commit` binds the deletion
	// marker too (REVISION §6.1 Am. 2), so an unversioned folder's delete
	// is not stuck here — it is *not a version yet*, and committing the
	// prefix sends it. A person told their delete never leaves would
	// delete again elsewhere, or trust a copy that is about to vanish.
	// What the verb must do is name the thing that sends it.
	rm := run(t, sh, cmdFolder, "rm", id, "a.txt")
	if strings.Contains(rm, "stays on this device") {
		t.Errorf("rm claims the delete stays on this device, which is false for an unversioned "+
			"folder — committing the prefix propagates it: %s", rm)
	}
	if !strings.Contains(rm, "has not left this device yet") {
		t.Errorf("rm does not say the delete has not travelled yet: %s", rm)
	}
	if !strings.Contains(rm, "Commit the folder's prefix") {
		t.Errorf("rm does not name the act that sends the delete, so a person is told something "+
			"is wrong without being told what to do: %s", rm)
	}
	if _, stillBound := st.Get(filesplane.ContentPrefix(id) + "a.txt"); stillBound {
		t.Error("rm left the binding in place")
	}
	// And removing what is not there is an error, not a silent success.
	if _, err := cmdFolder(sh, []string{"rm", id, "a.txt"}); err == nil {
		t.Error("rm of an absent file reported success")
	}
}

// TestCmdFolderVersions is F-7's versions attachment at the surface, and
// the reason it is a verb rather than a default.
func TestCmdFolderVersions(t *testing.T) {
	sh, st := folderShell(t)
	run(t, sh, cmdFolder, "new", "Notes")
	id := workbench.ListFilesFolders(st)[0].ID

	off := run(t, sh, cmdFolder, "versions", id)
	if !strings.Contains(off, "OFF") {
		t.Errorf("a new folder does not report versions off: %s", off)
	}
	if !strings.Contains(off, "stays on this device") {
		t.Errorf("the off state does not say what it costs: %s", off)
	}

	on := run(t, sh, cmdFolder, "versions", id, "on")
	if !strings.Contains(on, "versions are on") {
		t.Errorf("enable output = %s", on)
	}
	if _, enabled := workbench.FilesFolderVersionsEnabled(st, id); !enabled {
		t.Fatal("the verb reported success and the store says versions are off")
	}
	if now := run(t, sh, cmdFolder, "versions", id); !strings.Contains(now, "versions are on") {
		t.Errorf("after enabling, the report says: %s", now)
	}

	// A delete in a versioned folder says the opposite thing.
	run(t, sh, cmdFolder, "write", id, "a.txt", "x")
	rm := run(t, sh, cmdFolder, "rm", id, "a.txt")
	if strings.Contains(rm, "stays on this device") {
		t.Errorf("rm in a versioned folder still says the delete does not travel: %s", rm)
	}

	// ⛔ There is no `off`. Removing the attachment from a folder another
	// device is pulling makes that device's pulls stop converging with
	// nothing reporting why, and retention is what a deleted file is
	// recovered from — so it is not the inverse of `on` and is not
	// shipped as if it were.
	if _, err := cmdFolder(sh, []string{"versions", id, "off"}); err == nil {
		t.Error("`folder versions <id> off` was accepted")
	}
}

func TestCmdFolderNewSubVerbsRefuseBadArity(t *testing.T) {
	sh, _ := folderShell(t)
	for _, args := range [][]string{
		{"write"},
		{"write", "id"},
		{"write", "id", "name"},
		{"rm"},
		{"rm", "id"},
		{"rm", "id", "name", "extra"},
		{"versions"},
		{"versions", "id", "on", "extra"},
		{"pull"},
		{"pull", "id"},
		{"pull", "id", "alias", "remote-id", "extra"},
	} {
		if _, err := cmdFolder(sh, args); err == nil {
			t.Errorf("folder %v was accepted", args)
		}
	}
}

// TestCmdFolderPullRefusesAnUnknownAlias pins the one failure a person
// hits first. The converging half is measured against two live peers in
// `workbench/files_pull_twopeer_test.go`, which is where it belongs.
func TestCmdFolderPullRefusesAnUnknownAlias(t *testing.T) {
	sh, st := folderShell(t)
	run(t, sh, cmdFolder, "new", "Notes")
	id := workbench.ListFilesFolders(st)[0].ID

	_, err := cmdFolder(sh, []string{"pull", id, "nobody"})
	if err == nil {
		t.Fatal("pulling from an alias nobody is connected to was accepted")
	}
	if !strings.Contains(err.Error(), "not connected") {
		t.Errorf("the error does not name the cause: %v", err)
	}
}
