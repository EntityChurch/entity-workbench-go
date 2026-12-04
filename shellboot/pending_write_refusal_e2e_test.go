package shellboot_test

// Real-session tier (TESTING-STRATEGY §4). Two peers, one shared folder, a
// disk that refuses, and then the sweep — the whole composition arch's
// `DOMAIN-LOCAL-FILES` DRAFT 3 §8 is about, through the shipped verbs.
//
// # Why this test exists separately from `workbench/mount_sweep_safety_test.go`
//
// Those tests put the pending-write record there by hand and prove the sweep
// honours it. That is the consuming half, and a guard nothing populates is a
// guard that reads as working forever. **This is the producing half:** a real
// refusal from a real disk, through `local/files:write`, reaching the record.
//
// ⚠ **And it corrects arch's derivation of where the hazard is in our tree.**
// Their §1 reasoned: a refused reverse write is silent, so the sweep reads the
// missing file as stale and unbinds it. The second step is right. The first
// does not compose in OUR binaries, and the measurement is this:
// `local/files:write` writes the DISK FIRST and binds the tree second
// (`ext/localfiles/operations.go` handleWrite), so a refused write leaves **no
// binding** for a sweep to misread, and nothing is at risk. Our shipped path
// has no reverse-write loop at all — `StartReverseWrite` is called in exactly
// one non-test place in the cohort and it is core-go's own daemon
// (`cmd/entity-peer/main.go:923`), never by us.
//
// What IS reachable here, and what this test drives, is one step along: a
// refused **update** leaves the OLD binding and the OLD file in place, and
// then the person deletes that file. Now the tree holds a version whose disk
// copy is gone for two different reasons at once, and the sweep has to tell
// them apart. That is the conflict arm, and without the record it is an
// unbind that propagates to the sender.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"entity-workbench-go/shellcmd"
	"entity-workbench-go/workbench"
)

func TestPendingWrite_ARefusedUpdateIsRecordedAndTheSweepHoldsThePath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: an unwritable directory does not refuse")
	}

	senderDir := t.TempDir()
	receiverDir := t.TempDir()

	sender := newSyncTestPeer(t, "sender")
	receiver := newSyncTestPeer(t, "receiver")
	connectPeers(t, sender, receiver)

	const folder = "refused"
	senderMount := filepath.Join(senderDir, folder)
	receiverMount := filepath.Join(receiverDir, folder)
	for _, d := range []string{senderMount, receiverMount} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	senderOut, err := sender.ws.Mount(shellcmd.MountRequest{
		FilesystemDir: senderMount,
		TargetPrefix:  "archives/" + folder + "/",
	})
	if err != nil {
		t.Fatalf("sender mount: %v", err)
	}
	receiverOut, err := receiver.ws.Mount(shellcmd.MountRequest{
		FilesystemDir: receiverMount,
		TargetPrefix:  "archives/" + folder + "/",
	})
	if err != nil {
		t.Fatalf("receiver mount: %v", err)
	}
	if senderOut.RootName != receiverOut.RootName {
		t.Fatalf("mounts derived different root names (%q vs %q)",
			senderOut.RootName, receiverOut.RootName)
	}
	root := senderOut.RootName

	if _, err := receiver.ws.Sync(shellcmd.SyncRequest{Remote: sender.id, Root: root}); err != nil {
		t.Fatalf("sync: %v", err)
	}

	// First version lands normally, so there is something to update.
	const v1 = "one\n"
	if err := os.WriteFile(filepath.Join(senderMount, "note.md"), []byte(v1), 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	landed := filepath.Join(receiverMount, "note.md")
	if !awaitFileContent(landed, v1, 30*time.Second) {
		t.Fatal("v1 never arrived; the refusal case below would be untestable")
	}

	treePath := "local/files/" + root + "/note.md"
	if !receiver.ap.Store().Has(treePath) {
		t.Fatalf("v1 landed on disk but is not bound at %s", treePath)
	}

	// The receiver's folder stops accepting writes. Read and traverse stay,
	// because this is the ordinary shape of the fault — a permission change,
	// a read-only remount, a full disk — and not a folder that vanished.
	if err := os.Chmod(receiverMount, 0o500); err != nil {
		t.Fatalf("chmod receiver mount: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(receiverMount, 0o700) })
	if f, err := os.CreateTemp(receiverMount, "probe"); err == nil {
		f.Close()
		os.Remove(f.Name())
		t.Skip("this filesystem does not refuse writes to a 0500 directory")
	}

	// The update that cannot land.
	const v2 = "two\n"
	if err := os.WriteFile(filepath.Join(senderMount, "note.md"), []byte(v2), 0o600); err != nil {
		t.Fatalf("write v2: %v", err)
	}

	pend := workbench.PendingWritesFor(receiver.ap, root)
	var rec workbench.PendingWrite
	if !awaitTrue(20*time.Second, func() bool {
		r, ok := pend.Get(treePath)
		if ok {
			rec = r
		}
		return ok
	}) {
		t.Fatalf("a refused delivery left NO pending-write record for %s — "+
			"the refusal is silent again, and the next sweep is free to read "+
			"the path as deleted", treePath)
	}

	if rec.DiskState != workbench.DiskPresent {
		t.Errorf("DiskState = %q, want %q: a file WAS at the path when the "+
			"write was refused, and recording it as absent turns the conflict "+
			"arm below into a silent hold", rec.DiskState, workbench.DiskPresent)
	}
	if rec.DiskBlob.IsZero() {
		t.Error("DiskBlob is zero, so a conflict raised from this entry cannot " +
			"name the version it replaced")
	}
	if rec.Refusal == "" {
		t.Error("Refusal is empty — the operator is told a write failed and not what refused it")
	}
	if rec.SourcePeerID != sender.id {
		t.Errorf("SourcePeerID = %q, want the sender %q", rec.SourcePeerID, sender.id)
	}
	// The old bytes are untouched on disk. A refusal must not be a partial write.
	if got, err := os.ReadFile(landed); err != nil || string(got) != v1 {
		t.Errorf("on-disk bytes after a refused update = %q (err %v), want %q",
			string(got), err, v1)
	}

	// Now the person deletes the file the refused update was replacing. Write
	// permission comes back first, because deleting needs it — which is also
	// the realistic order (somebody fixes the permissions, then tidies up).
	if err := os.Chmod(receiverMount, 0o700); err != nil {
		t.Fatalf("restore chmod: %v", err)
	}
	if err := os.Remove(landed); err != nil {
		t.Fatalf("remove landed file: %v", err)
	}

	res, err := workbench.SweepMount(receiver.ap, receiver.ws.NotificationIngest, root)
	if err != nil {
		t.Fatalf("SweepMount: %v", err)
	}
	if !receiver.ap.Store().Has(treePath) {
		t.Fatalf("the sweep UNBOUND %s. In a shared folder that unbind "+
			"propagates, so this is the sender's file being deleted by our "+
			"disk refusal", treePath)
	}
	if len(res.SourceConflicted) != 1 || res.SourceConflicted[0] != "note.md" {
		t.Errorf("SourceConflicted = %v, want [note.md]", res.SourceConflicted)
	}
	if len(res.SourceRemoved) != 0 {
		t.Errorf("SourceRemoved = %v, want nothing removed", res.SourceRemoved)
	}

	// And the divergence reached a person rather than only a return value.
	conflicts, problems := workbench.UnresolvedConflicts(receiver.ap.Store())
	if len(problems) > 0 {
		t.Errorf("conflict records did not decode: %v", problems)
	}
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %d, want 1 for the held path", len(conflicts))
	}
	if conflicts[0].Root != root {
		t.Errorf("conflict root = %q, want %q", conflicts[0].Root, root)
	}
}

// TestPendingWrite_ASuccessfulWriteDischargesTheRecord is the other half, and
// it is what keeps a transient fault from holding a path out of reconciliation
// for good. A record that only ever grows would make the first full disk a
// permanent stop on the folder.
func TestPendingWrite_ASuccessfulWriteDischargesTheRecord(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: an unwritable directory does not refuse")
	}

	senderDir := t.TempDir()
	receiverDir := t.TempDir()
	sender := newSyncTestPeer(t, "sender")
	receiver := newSyncTestPeer(t, "receiver")
	connectPeers(t, sender, receiver)

	const folder = "drains"
	senderMount := filepath.Join(senderDir, folder)
	receiverMount := filepath.Join(receiverDir, folder)
	for _, d := range []string{senderMount, receiverMount} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	senderOut, err := sender.ws.Mount(shellcmd.MountRequest{
		FilesystemDir: senderMount, TargetPrefix: "archives/" + folder + "/"})
	if err != nil {
		t.Fatalf("sender mount: %v", err)
	}
	if _, err := receiver.ws.Mount(shellcmd.MountRequest{
		FilesystemDir: receiverMount, TargetPrefix: "archives/" + folder + "/"}); err != nil {
		t.Fatalf("receiver mount: %v", err)
	}
	root := senderOut.RootName
	if _, err := receiver.ws.Sync(shellcmd.SyncRequest{Remote: sender.id, Root: root}); err != nil {
		t.Fatalf("sync: %v", err)
	}

	const v1 = "one\n"
	if err := os.WriteFile(filepath.Join(senderMount, "note.md"), []byte(v1), 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	landed := filepath.Join(receiverMount, "note.md")
	if !awaitFileContent(landed, v1, 30*time.Second) {
		t.Fatal("v1 never arrived")
	}

	if err := os.Chmod(receiverMount, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(receiverMount, 0o700) })
	if f, err := os.CreateTemp(receiverMount, "probe"); err == nil {
		f.Close()
		os.Remove(f.Name())
		t.Skip("this filesystem does not refuse writes to a 0500 directory")
	}

	treePath := "local/files/" + root + "/note.md"
	pend := workbench.PendingWritesFor(receiver.ap, root)
	if err := os.WriteFile(filepath.Join(senderMount, "note.md"), []byte("two\n"), 0o600); err != nil {
		t.Fatalf("write v2: %v", err)
	}
	if !awaitTrue(20*time.Second, func() bool { _, ok := pend.Get(treePath); return ok }) {
		t.Fatal("no pending record for the refused update")
	}

	// The disk accepts writes again, and a third version arrives.
	if err := os.Chmod(receiverMount, 0o700); err != nil {
		t.Fatalf("restore chmod: %v", err)
	}
	const v3 = "three\n"
	if err := os.WriteFile(filepath.Join(senderMount, "note.md"), []byte(v3), 0o600); err != nil {
		t.Fatalf("write v3: %v", err)
	}
	if !awaitFileContent(landed, v3, 30*time.Second) {
		t.Fatal("v3 never arrived after the disk recovered")
	}
	if !awaitTrue(10*time.Second, func() bool { _, ok := pend.Get(treePath); return !ok }) {
		rec, _ := pend.Get(treePath)
		t.Fatalf("the record still holds %s after a successful write (%+v) — "+
			"the path stays out of reconciliation for good", treePath, rec)
	}
}

// awaitTrue polls until cond holds or the budget runs out.
func awaitTrue(budget time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return cond()
}
