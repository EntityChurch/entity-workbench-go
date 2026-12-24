package shellboot_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"entity-workbench-go/shellboot"
	"entity-workbench-go/shellcmd"

	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/workbench"
)

// M2b: a delivered file is an ENTITY on the receiver, not only bytes.
//
// Tier: real-session (TESTING-STRATEGY §4).
//
// # Why this test exists
//
// Every sync test in this tree asserted on **bytes on disk**. Not one
// read the receiver's tree. So the entire tree-side half of the receive
// path — the half M3's conflict detection, `blob_resolve`'s F9
// already-current check and `revision` all depend on — had zero
// coverage, and a claim that it did not work at all was consistent with
// a fully green suite.
//
// That claim was made on 2026-09-06 ("the receiving peer binds no file
// entity") and it is FALSE; see the handoff of 2026-09-07 for the
// measurement that produced it. This test is the assertion whose absence
// let it stand for a day.
//
// # What it asserts, and why each arm is here
//
//   - The receiver's LOCATION INDEX has a binding at the target path,
//     read from the live index rather than from any surface.
//   - The bound entity is a local-files file entity whose blob hash
//     EQUALS the sender's. That equality is the comparison point M3's
//     conflict detection is built on (blob_resolve.go's F9 branch), so
//     asserting existence alone would leave the interesting property
//     untested.
//   - The `ls` verb reports the same file. The podman harness cannot
//     read a peer's store directly, so it has to ask the shell; gating
//     the surface against the index here is what makes that assertion
//     trustworthy over there.
//
// The four arms vary the two things that differ between this test and
// the containerised run: the storage backend (memory vs. sqlite), and
// whether the two peers named the folder the same (`accept` takes a
// directory, so a received folder has two root names — AGENTS.md).
func TestM2b_TheReceiverBindsTheDeliveredFile(t *testing.T) {
	for _, tc := range []struct {
		name       string
		storage    string
		recvFolder string // "" means the same name as the sender's
	}{
		{"memory_symmetric", "", ""},
		{"memory_asymmetric", "", "received"},
		{"sqlite_symmetric", "sqlite", ""},
		{"sqlite_asymmetric", "sqlite", "received"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertReceiverBinds(t, tc.storage, tc.recvFolder)
		})
	}
}

func assertReceiverBinds(t *testing.T, storage, recvFolder string) {
	senderDir := t.TempDir()
	receiverDir := t.TempDir()

	sender := newStorageTestPeer(t, "sender", storage)
	receiver := newStorageTestPeer(t, "receiver", storage)
	connectPeers(t, sender, receiver)

	const folder = "shared"
	if recvFolder == "" {
		recvFolder = folder
	}
	senderMount := filepath.Join(senderDir, folder)
	receiverMount := filepath.Join(receiverDir, recvFolder)
	mkdirOrFail(t, senderMount)
	mkdirOrFail(t, receiverMount)

	senderOut := mountOrFail(t, sender, senderMount, "archives/"+folder+"/")
	recvOut := mountOrFail(t, receiver, receiverMount, "archives/"+recvFolder+"/")
	root, localRoot := senderOut.RootName, recvOut.RootName

	if _, err := receiver.ws.Sync(shellcmd.SyncRequest{
		Remote:     sender.id,
		Root:       root,
		TargetRoot: localRoot,
	}); err != nil {
		t.Fatalf("sync: %v", err)
	}

	const body = "# M2b\n\nThe receiver stores this, not only writes it.\n"
	const name = "note.md"
	if err := os.WriteFile(filepath.Join(senderMount, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write on sender: %v", err)
	}
	if !awaitFileContent(filepath.Join(receiverMount, name), body, 30*time.Second) {
		t.Fatal("precondition failed: the file never reached the receiver's disk")
	}

	// The binding, from the live index. The index and not a surface,
	// because the surface is what this test exists to certify.
	//
	// A store copied out from under a running peer is NOT the store:
	// file-backed SqliteStore opens WAL (core/store/sqlite.go,
	// buildSqliteDSN defaults JournalMode to "WAL"), so writes since the
	// last checkpoint live in the `-wal` sidecar. Reading the main file
	// alone returns zero rows and no error, which is how "the receiver
	// binds nothing" came to be reported. Measured: 0 rows against the
	// copied main file, 2 against main+WAL, same instant, same store.
	//
	// And POLLED, not read once. The bytes landing on disk and the binding
	// appearing in the index are two ends of an asynchronous chain — the
	// delivery writes the file and the ingest handler binds the entity —
	// so asserting on the second immediately after observing the first is
	// a race, and it reads as a product defect ("the receiver has the
	// bytes and no binding") rather than as a test that looked too early.
	//
	// It failed exactly that way, 1 run in 3, under full-suite load on
	// 2026-09-07, beside an unrelated change — which is the expensive
	// shape, because the obvious conclusion is that the change caused it.
	// The window is not wide: it lost the race by less than 100 ms every
	// time. But a race that is usually won is a race.
	qualified := "/" + receiver.id + "/local/files/" + localRoot + "/" + name
	h, bound := awaitBinding(receiver, qualified, 30*time.Second)
	if !bound {
		t.Fatalf("the receiver has the bytes on disk and no binding at %s\n"+
			"  receiver bindings under local/files: %v",
			qualified, bindingPaths(receiver, "/"+receiver.id+"/local/files"))
	}

	ent, ok := receiver.ap.RawContentStore().Get(h)
	if !ok {
		t.Fatalf("the receiver bound %s to a hash its own store does not hold", qualified)
	}
	// ⚠ **The expected tag CHANGED under this row, TWICE, and both times
	// it was the kernel's change and not a defect.** First
	// DOMAIN-LOCAL-FILES v1.6 DRAFT 4 §11a L-1 replaced
	// `local/files/file` with `app/files/file`; then FILES Amendment 14
	// made a mounted path bind `app/file-bundle/file`, because a folder
	// IS a file bundle. Each time this row asserted the previous tag and
	// went red saying the receiver bound the *new* one — the row being
	// right about a rule that had been replaced.
	//
	// ⇒ **So it no longer names a tag.** What this row is actually for is
	// *the receiver bound a FILE RECORD and its blob matches*, and which
	// tag carries a file record is `workbench`'s question, answered in
	// one place by [workbench.IsBoundFileType] / [workbench.BoundFileRecord].
	// Asserting through them means the next amendment to the record type
	// is one edit in `bound_file_record.go` and none here. A row that has
	// to be edited every time the thing it does not test changes is
	// testing the wrong thing.
	if !workbench.IsBoundFileType(ent.Type) {
		t.Fatalf("the receiver bound %s to a %s, which is no file record (want one of %s)",
			qualified, ent.Type, workbench.BoundFileTypes)
	}
	recvFile, ok := workbench.BoundFileRecord(ent)
	if !ok {
		t.Fatalf("the receiver bound %s to a %s this tree admits but could not decode",
			qualified, ent.Type)
	}

	// The blob hashes must MATCH. This is the comparison F9 makes, and
	// the one M3's conflict detection will branch on: equal means the
	// receiver is current, different means somebody edited. A test that
	// stopped at "a binding exists" would pass with the two sides
	// pointing at unrelated content.
	senderQualified := "/" + sender.id + "/local/files/" + root + "/" + name
	sh, sbound := sender.ap.RawLocationIndex().Get(senderQualified)
	if !sbound {
		t.Fatalf("control arm broken: the sender has no binding at %s", senderQualified)
	}
	sent, _ := sender.ap.RawContentStore().Get(sh)
	// Read through the same door as the receiver's, for the same reason:
	// whichever tag the kernel binds, both sides bind it.
	sendFile, sok := workbench.BoundFileRecord(sent)
	if !sok {
		t.Fatalf("control arm broken: the sender bound %s to a %s that is no file record",
			senderQualified, sent.Type)
	}
	if recvFile.Content != sendFile.Content {
		t.Fatalf("blob hash differs across the two peers: receiver %s, sender %s — "+
			"the F9 already-current check can never fire and conflict detection "+
			"has no comparison point", recvFile.Content, sendFile.Content)
	}

	// And the surface agrees. The containerised harness has no way to
	// read a peer's store — the alpine image ships no sqlite3, and a
	// copied WAL store lies — so it asks the shell instead. That is only
	// sound if the shell and the index cannot disagree.
	if !listingNames(t, receiver, "local/files/"+localRoot+"/")[name] {
		t.Errorf("`ls local/files/%s/` does not report %s, which the location "+
			"index has bound — the surface the podman harness relies on "+
			"disagrees with the store", localRoot, name)
	}
}

// --- helpers -------------------------------------------------------

// newStorageTestPeer is newSyncTestPeer with the storage backend as a
// parameter. Every other in-process test runs memory while the
// containerised runs use sqlite, so the backend is a live variable
// between the two and has to be controlled rather than assumed
// irrelevant.
func newStorageTestPeer(t *testing.T, name, storage string) *syncTestPeer {
	t.Helper()
	if storage != "sqlite" {
		return newSyncTestPeer(t, name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	// A per-peer HOME, so a run never touches the developer's ~/.entity.
	home := t.TempDir()
	t.Setenv("HOME", home)

	ap, ws, err := shellboot.Bootstrap(ctx, shellboot.Config{
		Identity:       name,
		CreateIdentity: true,
		LocalAlias:     name,
		ListenAddr:     "127.0.0.1:0",
		OpenAccess:     true,
		StorageKind:    "sqlite",
		StoragePath:    filepath.Join(home, name+".db"),
	})
	if err != nil {
		t.Fatalf("Bootstrap %s (sqlite): %v", name, err)
	}
	t.Cleanup(func() { _ = ap.Close() })
	if ws.BlobResolve == nil {
		t.Fatalf("%s: shellboot did not wire the blob-resolve handler", name)
	}
	return &syncTestPeer{ap: ap, ws: ws, id: ap.PeerID()}
}

func mkdirOrFail(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func mountOrFail(t *testing.T, p *syncTestPeer, dir, target string) shellcmd.MountOutcome {
	t.Helper()
	out, err := p.ws.Mount(shellcmd.MountRequest{FilesystemDir: dir, TargetPrefix: target})
	if err != nil {
		t.Fatalf("mount %s: %v", dir, err)
	}
	return out
}

// awaitBinding polls the live location index for a qualified path.
//
// Deliberately NOT a helper that also waits for the file on disk: the
// two are separate observations and the point of this test is that the
// second follows the first. Collapsing them would hide the very ordering
// the test exists to certify.
func awaitBinding(p *syncTestPeer, qualified string, timeout time.Duration) (hash.Hash, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if h, ok := p.ap.RawLocationIndex().Get(qualified); ok {
			return h, true
		}
		if time.Now().After(deadline) {
			var zero hash.Hash
			return zero, false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func bindingPaths(p *syncTestPeer, prefix string) []string {
	var out []string
	for _, e := range p.ap.RawLocationIndex().List(prefix) {
		out = append(out, e.Path)
	}
	return out
}

// listingNames drives the REAL `ls` verb — through Registry.Dispatch,
// the same route the REPL takes — and returns the names it reported.
//
// Reading p.ap.Store().List here instead would be the fake this repo
// keeps finding (AP58, AP61): it would certify the model while claiming
// to certify the surface, and the podman harness's assertion depends on
// the surface specifically.
//
// WD is seeded canonical, never `/@alias/...` — store-side surfaces
// panic on a leading alias (AGENTS.md).
func listingNames(t *testing.T, p *syncTestPeer, relPrefix string) map[string]bool {
	t.Helper()
	sh := shellcmd.NewShellInWorkspace(p.ws)
	sh.WD = shellcmd.Path("/" + p.id + "/")

	res, err := shellcmd.Default().Dispatch(sh, "ls", []string{relPrefix})
	if err != nil {
		t.Fatalf("`ls %s` on the receiver: %v", relPrefix, err)
	}
	names := map[string]bool{}
	for _, row := range res.Listing {
		names[row.Name] = true
	}
	if len(names) == 0 {
		t.Logf("`ls %s` reported no rows", relPrefix)
	}
	return names
}
