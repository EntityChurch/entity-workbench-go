package workbench

// MEASUREMENT PROBE → then the teeth. `entity-system-architecture`'s
// LOCAL-FILES DRAFT 3 §1 (`ROUTING-2026-11-04-c-entity-workbench-go-…`) names
// `LocalFilesSweep` as the instance of a rule they wrote FROM our own WGO-2
// measurement:
//
//	⛔ No reconciliation — the handler's, a rescan, or a host's own — unbinds
//	   *or rebinds* a path while a pending reverse write is recorded for it and
//	   the disk still matches what the entry recorded.
//	   If the disk changed since, it is a CONFLICT, both versions kept.
//
// Their derivation was: a refused reverse write is silent, so the sweep then
// reads the missing file as stale and unbinds it — and in a shared folder that
// unbind propagates, so a disk refusal here deletes a person's file there.
//
// ⛔ **Tracing the value before theorizing (A1) found a SECOND road to the same
// deletion, wider than the one arch derived, and it needs no refusal at all:**
// `SweepMount` treated `fs.ErrNotExist` on the root walk as "nothing on disk"
// and swept on with an EMPTY disk set — so a root whose directory is absent
// (an unplugged drive, an unmounted share, a folder the operator renamed)
// unbound EVERY file under it in one pass. The disk was not consulted and
// disagreed with; it was never there to consult.
//
// The two cases are one invariant, and it is the one these tests pin:
// **an unbind requires POSITIVE evidence that the file is gone, which means a
// disk view we actually obtained.** Absence of evidence is not evidence.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/entitysdk"
)

// sweepRig is a peer with one `local/files` root over a temp directory and
// three files bound in the tree, with no watcher running — the sweep's own
// subject, and nothing else moving underneath it.
type sweepRig struct {
	ap     *entitysdk.AppPeer
	dir    string
	root   string
	prefix string
}

func newSweepRig(t *testing.T) *sweepRig {
	t.Helper()
	const rootName = "swept"
	prefix := "local/files/" + rootName + "/"
	dir := t.TempDir()

	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	lf := ap.LocalFilesHandler()
	if lf == nil {
		t.Fatal("peer has no local/files handler")
	}
	if err := lf.AddRoot(rootName, localfiles.RootConfigData{
		Prefix:         prefix,
		FilesystemRoot: dir,
	}, ap.RawContentStore(), ap.RawLocationIndex()); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	for _, name := range []string{"a.md", "b.md", "c.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# "+name+"\n"), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	added, errs, err := IngestMissingFiles(ap, rootName)
	if err != nil {
		t.Fatalf("IngestMissingFiles: %v", err)
	}
	if len(errs) > 0 {
		t.Fatalf("IngestMissingFiles errors: %v", errs)
	}
	if added != 3 {
		t.Fatalf("seeded %d bindings, want 3", added)
	}
	return &sweepRig{ap: ap, dir: dir, root: rootName, prefix: prefix}
}

func (r *sweepRig) bound() []string {
	var out []string
	for _, name := range []string{"a.md", "b.md", "c.md"} {
		if r.ap.Store().Has(r.prefix + name) {
			out = append(out, name)
		}
	}
	return out
}

// TestSweepMount_AnAbsentRootUnbindsNothing is the wide road, and it is the
// one a person loses a folder to. The drive is unplugged — not refused, not
// unreadable, ABSENT — and the tree still holds the bindings it held a second
// ago. A sweep must refuse, by name, and leave every binding alone.
func TestSweepMount_AnAbsentRootUnbindsNothing(t *testing.T) {
	rig := newSweepRig(t)

	// The whole directory goes away. `t.TempDir` cleanup tolerates this.
	if err := os.RemoveAll(rig.dir); err != nil {
		t.Fatalf("remove root dir: %v", err)
	}

	res, err := SweepMount(rig.ap, nil, rig.root)
	if err == nil {
		t.Fatalf("sweep of an absent root RETURNED OK and removed %v — "+
			"an empty disk view is not evidence of deletion", res.SourceRemoved)
	}
	// The refusal has to name the cause, because the operator's next move
	// differs: plug the drive in versus accept the deletion.
	if !strings.Contains(err.Error(), rig.dir) {
		t.Errorf("refusal does not name the directory: %v", err)
	}
	if got := rig.bound(); len(got) != 3 {
		t.Errorf("bindings after refused sweep = %v, want all three intact", got)
	}
	if len(res.SourceRemoved) != 0 {
		t.Errorf("SourceRemoved = %v on a refusal, want empty", res.SourceRemoved)
	}
}

// TestSweepMount_AnEmptyButPresentRootStillSweeps is the anti-vacuity arm. The
// fix above must not buy its safety by refusing the legitimate case: an
// operator who deleted every file in a folder while the peer was off is
// exactly who the sweep exists for, and a present-and-readable empty directory
// IS positive evidence.
func TestSweepMount_AnEmptyButPresentRootStillSweeps(t *testing.T) {
	rig := newSweepRig(t)

	for _, name := range []string{"a.md", "b.md", "c.md"} {
		if err := os.Remove(filepath.Join(rig.dir, name)); err != nil {
			t.Fatalf("remove %s: %v", name, err)
		}
	}

	res, err := SweepMount(rig.ap, nil, rig.root)
	if err != nil {
		t.Fatalf("sweep of an empty-but-present root: %v", err)
	}
	if len(res.SourceRemoved) != 3 {
		t.Errorf("SourceRemoved = %v, want all three", res.SourceRemoved)
	}
	if got := rig.bound(); len(got) != 0 {
		t.Errorf("bindings after sweep = %v, want none", got)
	}
}

// TestSweepMount_AnUnreadableRootUnbindsNothing is the refusal arm of the same
// invariant. Measured, not assumed: `WalkDir` surfaces the `EACCES` from the
// root's `ReadDir`, and the sweep must carry it out rather than sweep a
// partial view. Skipped as root, where the mode is advisory.
func TestSweepMount_AnUnreadableRootUnbindsNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: mode 000 does not refuse")
	}
	rig := newSweepRig(t)

	if err := os.Chmod(rig.dir, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(rig.dir, 0o700) })

	// Prove the refusal is real on this filesystem before asserting on it.
	if _, err := os.ReadDir(rig.dir); err == nil {
		t.Skip("filesystem does not refuse a 000 directory to this user")
	}

	res, err := SweepMount(rig.ap, nil, rig.root)
	if err == nil {
		t.Fatalf("sweep of an unreadable root RETURNED OK and removed %v",
			res.SourceRemoved)
	}
	if got := rig.bound(); len(got) != 3 {
		t.Errorf("bindings after refused sweep = %v, want all three intact", got)
	}
}

// TestSweepMount_APendingWriteHoldsTheBinding is arch DRAFT 3 §8 as they wrote
// it: a pending reverse write is recorded for the path, the disk still matches
// what the entry recorded (here: nothing, because the write never landed), and
// so the sweep MUST NOT unbind. The incoming version survives the refusal
// instead of being deleted at the sender.
func TestSweepMount_APendingWriteHoldsTheBinding(t *testing.T) {
	rig := newSweepRig(t)

	// `b.md` arrived by sync and its write to disk was refused: the binding
	// is in the tree, the file is not on disk, and the refusal is recorded.
	if err := os.Remove(filepath.Join(rig.dir, "b.md")); err != nil {
		t.Fatalf("remove b.md: %v", err)
	}
	pend := PendingWritesFor(rig.ap, rig.root)
	pend.Record(PendingWrite{
		TreePath:  rig.prefix + "b.md",
		DiskState: DiskAbsent,
		Refusal:   "500 io_error: write: permission denied",
	})
	t.Cleanup(pend.Clear)

	res, err := SweepMount(rig.ap, nil, rig.root)
	if err != nil {
		t.Fatalf("SweepMount: %v", err)
	}
	if !rig.ap.Store().Has(rig.prefix + "b.md") {
		t.Error("the pending path was UNBOUND — a refused write just deleted " +
			"the sender's file")
	}
	if len(res.SourceHeld) != 1 || res.SourceHeld[0] != "b.md" {
		t.Errorf("SourceHeld = %v, want [b.md] — a held path is reported, "+
			"because silence here is what sent the operator looking at the wrong thing",
			res.SourceHeld)
	}
	if len(res.SourceRemoved) != 0 {
		t.Errorf("SourceRemoved = %v, want empty", res.SourceRemoved)
	}
}

// TestSweepMount_APendingWriteOverAChangedDiskIsAConflict is the arm the
// independent review added to arch's first wording, and it is the one that
// matters: the operator deleted the old file locally WHILE the new version was
// waiting to land. Holding the binding would roll their deletion back; honouring
// the deletion would delete the newer version everywhere. Both versions are
// kept — so the binding stays AND the divergence is recorded for a person.
func TestSweepMount_APendingWriteOverAChangedDiskIsAConflict(t *testing.T) {
	rig := newSweepRig(t)

	// The pending write became pending while `b.md` was still on disk...
	pend := PendingWritesFor(rig.ap, rig.root)
	pend.Record(PendingWrite{
		TreePath:  rig.prefix + "b.md",
		DiskState: DiskPresent,
		Refusal:   "500 io_error: write: permission denied",
	})
	t.Cleanup(pend.Clear)

	// ...and the person deleted it afterwards.
	if err := os.Remove(filepath.Join(rig.dir, "b.md")); err != nil {
		t.Fatalf("remove b.md: %v", err)
	}

	res, err := SweepMount(rig.ap, nil, rig.root)
	if err != nil {
		t.Fatalf("SweepMount: %v", err)
	}
	if !rig.ap.Store().Has(rig.prefix + "b.md") {
		t.Error("the incoming version was unbound — the newer version is now " +
			"deleted at the sender too")
	}
	if len(res.SourceConflicted) != 1 || res.SourceConflicted[0] != "b.md" {
		t.Errorf("SourceConflicted = %v, want [b.md]", res.SourceConflicted)
	}
	if len(res.SourceRemoved) != 0 {
		t.Errorf("SourceRemoved = %v, want empty", res.SourceRemoved)
	}
}

// TestIngestMissingFiles_APendingWriteIsNotRebound is the REBIND half, which
// the review added to arch's rule and which is easy to miss because it reads
// like the safe direction. `-add` re-ingesting the old file on disk would
// republish the version the incoming write was about to replace — a rollback
// that then syncs as an edit.
func TestIngestMissingFiles_APendingWriteIsNotRebound(t *testing.T) {
	rig := newSweepRig(t)

	// `d.md` is on disk with the OLD bytes and has no binding; the new
	// version is pending.
	if err := os.WriteFile(filepath.Join(rig.dir, "d.md"), []byte("old\n"), 0600); err != nil {
		t.Fatalf("write d.md: %v", err)
	}
	pend := PendingWritesFor(rig.ap, rig.root)
	pend.Record(PendingWrite{
		TreePath:  rig.prefix + "d.md",
		DiskState: DiskPresent,
		Refusal:   "500 io_error: write: permission denied",
	})
	t.Cleanup(pend.Clear)

	added, errs, err := IngestMissingFiles(rig.ap, rig.root)
	if err != nil {
		t.Fatalf("IngestMissingFiles: %v", err)
	}
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if added != 0 {
		t.Errorf("added = %d, want 0 — the pending path was REBOUND to the "+
			"version the pending write replaces", added)
	}
	if rig.ap.Store().Has(rig.prefix + "d.md") {
		t.Error("d.md was bound to its pre-delivery bytes")
	}
}

// TestPendingWrites_AHeldPathIsNotHeldForever is the drain, stated as a
// property of the record rather than of one delivery path.
//
// A pending write is discharged by a later successful write at the path
// (`shellboot/pending_write_refusal_e2e_test.go` drives that one against a
// real disk) **and by a delete of the same path** — the version it names no
// longer exists at the sender, and no later delivery will arrive to discharge
// it, so holding the path would be holding it for nothing and for good. Both
// discharges go through [PendingWrites.Discharge]; this pins that the sweep's
// behaviour actually changes back when it fires, because a discharge that
// leaves the path held is the same bug wearing a cleanup.
func TestPendingWrites_AHeldPathIsNotHeldForever(t *testing.T) {
	rig := newSweepRig(t)
	if err := os.Remove(filepath.Join(rig.dir, "b.md")); err != nil {
		t.Fatalf("remove b.md: %v", err)
	}
	pend := PendingWritesFor(rig.ap, rig.root)
	pend.Record(PendingWrite{TreePath: rig.prefix + "b.md", DiskState: DiskAbsent, Refusal: "500 io_error"})
	t.Cleanup(pend.Clear)

	if res, _ := SweepMount(rig.ap, nil, rig.root); len(res.SourceHeld) != 1 {
		t.Fatalf("the path was not held to begin with: %+v", res)
	}
	if discharged, err := pend.Discharge(rig.prefix + "b.md"); err != nil {
		t.Fatalf("Discharge: %v", err)
	} else if !discharged {
		t.Fatal("Discharge reported nothing to discharge")
	}
	res, err := SweepMount(rig.ap, nil, rig.root)
	if err != nil {
		t.Fatalf("SweepMount: %v", err)
	}
	if len(res.SourceRemoved) != 1 || res.SourceRemoved[0] != "b.md" {
		t.Errorf("after the discharge, SourceRemoved = %v, want [b.md] — the path is held for "+
			"good and the folder never converges again", res.SourceRemoved)
	}
	if len(res.SourceHeld) != 0 {
		t.Errorf("SourceHeld = %v after a discharge", res.SourceHeld)
	}
}

// TestPendingWrites_IsBoundedAndStopsRatherThanDrops is arch's A-51 ruling
// (§8): the record is bounded, and **a full record stops reconciliation for
// that root rather than dropping entries.** Dropping the oldest would make the
// record lie in exactly the direction that deletes files — the sweep would
// read a dropped path as having no pending write.
func TestPendingWrites_IsBoundedAndStopsRatherThanDrops(t *testing.T) {
	rig := newSweepRig(t)
	pend := PendingWritesFor(rig.ap, rig.root)
	t.Cleanup(pend.Clear)

	for i := 0; i < PendingWriteLimit+5; i++ {
		pend.Record(PendingWrite{
			TreePath:  rig.prefix + "f" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".md",
			DiskState: DiskAbsent,
			Refusal:   "500 io_error",
		})
	}
	if n := pend.Len(); n != PendingWriteLimit {
		t.Errorf("record holds %d, want it capped at %d", n, PendingWriteLimit)
	}
	if !pend.Full() {
		t.Fatal("record does not report itself full")
	}

	// The FIRST path recorded must still be there — bounded by refusing new
	// entries, never by evicting known ones.
	first := rig.prefix + "fa" + string(rune('a')) + ".md"
	if _, ok := pend.Get(first); !ok {
		t.Errorf("the oldest entry %q was evicted; a dropped pending write is "+
			"read by the sweep as no pending write", first)
	}

	// And reconciliation stops for the root rather than running on a record
	// it knows is incomplete.
	if _, err := SweepMount(rig.ap, nil, rig.root); err == nil {
		t.Error("sweep ran against a full pending record")
	}
}
