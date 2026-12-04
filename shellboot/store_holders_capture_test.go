package shellboot_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// store_holders_capture_test.go — **who still holds the store file after a
// `Close` that returned success.**
//
// # Why this is a harness and not an instruction
//
// `W-25c-4` is an intermittent `database is locked (5) (SQLITE_BUSY)` at a
// second `Bootstrap` of the same sqlite path, after a `Close` that reported
// success. It has now been seen at four core-go tips, it has **never**
// reproduced under `-count=3` in isolation, and it reproduced again on
// 2026-11-25 **after both halves of the agreed fix were built** — core-go's
// `9ce1095d`/`298c636b` (shutdown waits for every store writer) and our
// `peer.WithFinalCloseFunc` in `entitysdk/app.go`.
//
// ⛔ **The previous two memory entries asked a future session to capture
// `lsof` "at the moment of failure", and that was worth nothing.** The
// failure only happens inside a ~7-minute background sweep; by the time
// anyone reads the table, the `t.TempDir()` is deleted and every file
// descriptor with it. **An instruction to observe something at the moment of
// failure is worth nothing unless the harness observes it** — so this does.
//
// What it answers that the error message does not: the error names the
// *path*, which we already know. It does not name the **goroutine or process
// still holding it**, which is the only thing that distinguishes core-go's
// clock ticker from their file watcher from something of ours.

// TestW25c4CaptureHarnessDetectsAHeldStore exercises the capture on a file
// this test deliberately holds open.
//
// ⛔ **Without this, the harness is a gate that only runs on a failure
// nobody can force — which is the same as not knowing whether it works.**
// `W-25c-4` reproduces roughly once in three full-suite runs and never in
// isolation, so the first time the capture fires for real must not also be
// the first time it is executed. This row makes the `/proc` arm — the one
// that answers *is the holder US* — run on every sweep.
//
// Tier: unit (TESTING-STRATEGY §1).
func TestW25c4CaptureHarnessDetectsAHeldStore(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the /proc arm this row checks is Linux-only")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create the stand-in store: %v", err)
	}
	defer func() { _ = f.Close() }()

	// The assertion is on the capture's own detection, not on its log text:
	// this process holds `path`, so the /proc scan must find it.
	held := selfHolds(path)
	if len(held) == 0 {
		t.Fatalf("the /proc scan found no descriptor on %s while this test holds it open — "+
			"the capture's only arm that works without lsof is broken, and W-25c-4's next "+
			"occurrence would report nothing", path)
	}
	t.Logf("the capture detects a held store: %v", held)

	// And run the whole thing once, so every branch is at least executed.
	captureStoreHolders(t, path)
}

// selfHolds returns the descriptors this process has open on path and its
// sqlite sidecars. Shared with [captureStoreHolders] so the row above tests
// the same code the failure path uses, rather than a copy of it.
func selfHolds(storePath string) []string {
	self, err := filepath.EvalSymlinks("/proc/self")
	if err != nil {
		return nil
	}
	fdDir := filepath.Join(self, "fd")
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return nil
	}
	want := map[string]bool{storePath: true, storePath + "-wal": true, storePath + "-shm": true}
	var held []string
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join(fdDir, e.Name()))
		if err != nil {
			continue
		}
		if want[target] {
			held = append(held, "fd "+e.Name()+" -> "+filepath.Base(target))
		}
	}
	return held
}

// captureStoreHolders reports, into the test log, everything it can learn
// about who holds dir's store file at this instant. Called on the failure
// path only.
//
// It never fails the test and never skips it: this is evidence attached to a
// failure that has already happened, and a capture that could itself fail
// the run would replace a real finding with a tooling error.
func captureStoreHolders(t *testing.T, storePath string) {
	t.Helper()

	t.Logf("W-25c-4 CAPTURE at %s — taken on the failure path, within milliseconds of it", storePath)

	// The WAL and shared-memory files matter as much as the db: a holder
	// can be on any of the three, and which one it is narrows the caller.
	paths := []string{storePath, storePath + "-wal", storePath + "-shm"}
	var present []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			present = append(present, p)
			t.Logf("  exists: %s (%d bytes, mtime %s)", filepath.Base(p), st.Size(),
				st.ModTime().Format(time.RFC3339Nano))
		} else {
			t.Logf("  absent: %s", filepath.Base(p))
		}
	}

	// `lsof` is the direct answer and is not guaranteed present. Say which
	// happened — *lsof reported nothing* and *lsof was not installed* are
	// different facts, and recording them the same way is how a capture
	// starts lying.
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Logf("  lsof: NOT INSTALLED on this machine (%v) — the fallbacks below are all we have, "+
			"and `dnf install lsof` would make the next occurrence conclusive", err)
	} else if len(present) == 0 {
		t.Logf("  lsof: skipped, none of the three files exists — which is itself the finding, " +
			"because a refusal to open a store whose file is absent is a different bug from a lock")
	} else {
		// Only the files that EXIST: lsof emits a `status error` line per
		// missing path, and three of those buried the one line that named
		// the actual holder the first time this ran.
		args := append([]string{"-w"}, present...)
		out, err := exec.Command("lsof", args...).CombinedOutput()
		trimmed := strings.TrimSpace(string(out))
		switch {
		case trimmed != "":
			t.Logf("  lsof says:\n%s", trimmed)
		case err != nil:
			// lsof exits non-zero when nothing holds the files, which is
			// itself the finding: the holder is gone by now, so the lock
			// was transient rather than leaked.
			t.Logf("  lsof: no process holds any of the three files at capture time (%v) — "+
				"⇒ the holder released between the refusal and this capture, so this is a RACE "+
				"on close ordering and NOT a descriptor leaked for the run's lifetime", err)
		default:
			t.Logf("  lsof: empty output, no error")
		}
	}

	// /proc is always there on Linux and answers the same question for this
	// process, which is the one that matters: a goroutine of OURS holding
	// the file is invisible to lsof's process view but obvious here.
	if runtime.GOOS == "linux" {
		if held := selfHolds(storePath); len(held) > 0 {
			t.Logf("  ⛔ THIS TEST PROCESS still holds: %s\n"+
				"     ⇒ the descriptor is ours (or a goroutine we started), which rules out "+
				"an unrelated process and makes the goroutine dump below the answer",
				strings.Join(held, ", "))
			// Only worth the noise when we are in fact the holder.
			buf := make([]byte, 1<<20)
			n := runtime.Stack(buf, true)
			t.Logf("  goroutine dump at capture (%d bytes):\n%s", n, buf[:n])
		} else {
			t.Logf("  this test process holds NO descriptor on the three files — " +
				"⇒ whoever refused the open had already let go, consistent with a close-ordering " +
				"race rather than a leak")
		}
	}
}
