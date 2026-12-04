//go:build perfreview

package perfreview

// folder_scale_test.go — what a `files/` folder costs as it gets wide, as
// its files get big, and as it keeps being edited for a year.
//
// # Why these four and not a throughput number
//
// Every existing file here measures the SUBSTRATE: writes per second, heap
// per continuation, deliveries per second. The folder is the first thing
// this repo ships that a person leaves running, and the questions a person
// actually has about it are shaped differently:
//
//	how many files can a folder hold before it hurts?   → width
//	how big can one file be?                            → size
//	what does a year of edits look like on disk?        → history
//	does any of it ever get cleaned up?                 → retention
//
// ⭐ **The fourth is the one no throughput number can answer, and it is the
// only one with a yes/no shape.** §2.8 already measured that deletion does
// not shrink the file and VACUUM does. What it did not ask is whether a
// folder's own history is ELIGIBLE to be collected — and the kernel's
// `store.Held` is a direct instrument for it, so this asks rather than
// reasons.
//
// # Read the numbers against what is already known
//
// `docs/architecture/PERFORMANCE-CHARACTERISTICS.md` §2.1 measures a bare
// `tree:put` at ~200 µs p50 holding flat to 400K writes, and §2.7 measures
// **auto-version at roughly 7× write cost when active** (441 w/s vs 3,139).
// A folder is a flat auto-versioned prefix, so the §2.7 multiplier is the
// floor here, not the ceiling: `revision_paired_test.go`'s own header
// records 29 ms/Put at N=500 on a flat auto-versioned prefix. **If width
// reproduces that curve, the folder inherits a cliff that was characterized
// as a substrate finding and never as a product limit.**

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// newVersionedFolder makes one auto-versioned folder and returns its id and
// content prefix. Versions are ON because that is the configuration the
// product ships: F-11's delete only travels from a versioned folder, so an
// unversioned measurement would be of something nobody runs.
func newVersionedFolder(t testing.TB, h *Harness, label string) (string, string) {
	t.Helper()
	f, err := workbench.CreateFilesFolder(h.Peer().Store(), label)
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(context.Background(), h.Peer(), f.ID); err != nil {
		t.Fatalf("EnableFilesFolderVersions: %v", err)
	}
	return f.ID, filesplane.ContentPrefix(f.ID)
}

// writeFiles writes n files of bodySize bytes each, named from startIdx, and
// returns the per-file latency percentiles.
//
// ⚠ Each body is made unique by its index. F-3 forbids rebinding a path whose
// bound blob already hashes to the same content, so a loop writing identical
// bodies would measure the comparison and not the write.
func writeFiles(t testing.TB, h *Harness, folderID string, startIdx, n, bodySize int) (wall time.Duration, p50, p95, p99 time.Duration) {
	t.Helper()
	lat := make([]time.Duration, 0, n)
	t0 := time.Now()
	for i := 0; i < n; i++ {
		rel := fmt.Sprintf("f%07d.bin", startIdx+i)
		body := makeBody(bodySize, startIdx+i)
		start := time.Now()
		if _, err := workbench.WriteFilesFile(h.Peer(), folderID, rel, body, workbench.FilesFileWriteOptions{}); err != nil {
			t.Fatalf("WriteFilesFile %s: %v", rel, err)
		}
		lat = append(lat, time.Since(start))
	}
	wall = time.Since(t0)
	return wall, pct(lat, 50), pct(lat, 95), pct(lat, 99)
}

// humanBytes renders a byte count the way a person reads a folder's cost.
// Signed, because a growth column subtracts.
func humanBytes(n int64) string {
	neg := ""
	if n < 0 {
		neg, n = "-", -n
	}
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%s%.2f GiB", neg, float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%s%.2f MiB", neg, float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%s%.1f KiB", neg, float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%s%d B", neg, n)
	}
}

func makeBody(size, seed int) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte((i + seed*31) % 251)
	}
	return b
}

// blobChunks reports how many chunks the file's blob is in, or -1 when the
// record or the blob is not readable here.
func blobChunks(t testing.TB, h *Harness, folderID, rel string) int {
	t.Helper()
	path, err := filesplane.NormalizedFilePath(folderID, rel)
	if err != nil {
		return -1
	}
	ent, ok := h.Peer().Store().Get(path)
	if !ok {
		return -1
	}
	fd, err := filesplane.FileDataFromEntity(ent)
	if err != nil {
		return -1
	}
	blobEnt, ok := h.Peer().RawContentStore().Get(fd.Content)
	if !ok {
		return -1
	}
	var bd types.ContentBlobData
	if err := ecf.Decode(blobEnt.Data, &bd); err != nil {
		return -1
	}
	return len(bd.Chunks)
}

func pct(lat []time.Duration, p int) time.Duration {
	if len(lat) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), lat...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	idx := len(sorted) * p / 100
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// TestFolderScale_Width — how many files can one folder hold.
//
// One folder, auto-versioned, grown in steps. Per-file write latency at each
// step is the curve; the DB and heap columns say what the folder costs
// resident.
func TestFolderScale_Width(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	defer h.Close()

	folderID, prefix := newVersionedFolder(t, h, "width")
	t.Logf("folder %s at %s", folderID, prefix)

	steps := []int{50, 100, 200, 500, 1000}
	rows := make([]Metrics, 0, len(steps)+1)
	rows = append(rows, h.Snapshot("empty", 0, 0, 0, 0, 0))

	done := 0
	for _, target := range steps {
		batch := target - done
		wall, p50, p95, p99 := writeFiles(t, h, folderID, done, batch, 1024)
		done = target
		rows = append(rows, h.Snapshot(fmt.Sprintf("N=%d", target), batch, wall, p50, p95, p99))
		t.Logf("N=%-5d  +%-5d files in %-10v  per-file p50 %-10v p95 %-10v p99 %v",
			target, batch, wall.Round(time.Millisecond), p50.Round(time.Microsecond),
			p95.Round(time.Microsecond), p99.Round(time.Microsecond))
	}

	// The listing a person's folder panel rests on. A separate question from
	// the write curve: a folder may be cheap to write and too slow to open.
	t0 := time.Now()
	listed := h.Peer().Store().List(prefix)
	t.Logf("list %d bindings under %s: %v", len(listed), prefix, time.Since(t0).Round(time.Microsecond))

	t.Logf("\n%s", FormatMetricsTable(rows))
}

// TestFolderScale_FileSize — how big can one file be.
//
// Each size is written into its OWN folder, so a 64 MiB write is not also
// paying for the versions of every smaller one. The question is the per-file
// ceiling, not the accumulation.
func TestFolderScale_FileSize(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	defer h.Close()

	sizes := []int{
		1 << 10,  // 1 KiB
		64 << 10, // 64 KiB
		1 << 20,  // 1 MiB
		16 << 20, // 16 MiB
		64 << 20, // 64 MiB
	}
	rows := make([]Metrics, 0, len(sizes)+1)
	rows = append(rows, h.Snapshot("bootstrap", 0, 0, 0, 0, 0))

	for _, size := range sizes {
		folderID, _ := newVersionedFolder(t, h, fmt.Sprintf("size-%d", size))
		wall, p50, _, _ := writeFiles(t, h, folderID, 0, 1, size)

		// The blob's chunk count: what the byte leg iterates over per file
		// (F-14), and the thing that turns one big file into many fetches.
		chunks := blobChunks(t, h, folderID, "f0000000.bin")
		m := h.Snapshot(fmt.Sprintf("file=%s", humanBytes(int64(size))), 1, wall, p50, 0, 0)
		rows = append(rows, m)
		t.Logf("file %-9s  write %-12v  chunks %-6d  db %s  heap %s",
			humanBytes(int64(size)), wall.Round(time.Millisecond), chunks,
			humanBytes(m.SQLiteBytes), humanBytes(int64(m.HeapInUseBytes)))
	}

	t.Logf("\n%s", FormatMetricsTable(rows))
}

// TestFolderScale_HistoryGrowth — what a year of edits looks like on disk.
//
// A fixed set of files, edited round after round. ⭐ **This is the shape a
// followed folder actually has**: the standing follow converges one head
// advance per commit, forever, and nothing in the product ever decides a
// version is old.
//
// The extrapolation at the end is deliberately printed rather than asserted:
// a person's folder does not get edited on a schedule, and a bytes-per-commit
// number times a plausible commit rate is the honest form of the answer.
func TestFolderScale_HistoryGrowth(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	defer h.Close()

	const files = 20
	const rounds = 50

	folderID, prefix := newVersionedFolder(t, h, "history")
	writeFiles(t, h, folderID, 0, files, 4096)
	base := h.Snapshot(fmt.Sprintf("initial %d files", files), files, 0, 0, 0, 0)
	rows := []Metrics{base}

	for r := 1; r <= rounds; r++ {
		// One edit of every file, which is one head advance per write
		// (auto-version cuts a version per put).
		wall, p50, p95, p99 := editFiles(t, h, folderID, files, r)
		if r%10 == 0 || r == 1 {
			m := h.Snapshot(fmt.Sprintf("round %d", r), files, wall, p50, p95, p99)
			rows = append(rows, m)
			t.Logf("round %-3d  %d edits in %-10v  p50 %-10v  db %-10s  entities %-8d  heap %s",
				r, files, wall.Round(time.Millisecond), p50.Round(time.Microsecond),
				humanBytes(m.SQLiteBytes), m.EntityCount, humanBytes(int64(m.HeapInUseBytes)))
		}
	}

	last := rows[len(rows)-1]
	commits := files * rounds
	grown := last.SQLiteBytes - base.SQLiteBytes
	perCommit := float64(grown) / float64(commits)
	t.Logf("\n%d commits grew the store %s → %.0f bytes per commit",
		commits, humanBytes(grown), perCommit)
	for _, rate := range []int{10, 100, 1000} {
		t.Logf("  at %d edits/day, one year = %d commits = %s",
			rate, rate*365, humanBytes(int64(perCommit*float64(rate*365))))
	}

	// How long the chain is, and whether the walk that reads it still answers.
	t0 := time.Now()
	limit := uint64(100000)
	lg, err := h.Peer().Revision().Log(context.Background(), types.RevisionLogParamsData{
		Prefix: prefix, Limit: &limit,
	})
	if err != nil {
		t.Logf("log after %d commits: %v", commits, err)
	} else {
		t.Logf("log walked %d versions (has_more=%v) in %v",
			len(lg.Versions), lg.HasMore, time.Since(t0).Round(time.Millisecond))
	}

	t.Logf("\n%s", FormatMetricsTable(rows))
}

func editFiles(t testing.TB, h *Harness, folderID string, files, round int) (wall time.Duration, p50, p95, p99 time.Duration) {
	t.Helper()
	lat := make([]time.Duration, 0, files)
	t0 := time.Now()
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("f%07d.bin", i)
		body := makeBody(4096, round*1000+i)
		start := time.Now()
		if _, err := workbench.WriteFilesFile(h.Peer(), folderID, rel, body, workbench.FilesFileWriteOptions{}); err != nil {
			t.Fatalf("edit %s round %d: %v", rel, round, err)
		}
		lat = append(lat, time.Since(start))
	}
	return time.Since(t0), pct(lat, 50), pct(lat, 95), pct(lat, 99)
}

// TestFolderScale_HistoryRetention — is a folder's history HELD, or is it
// content the store is free to collect?
//
// ⛔ **This is a yes/no question with two bad answers, and it is asked here
// because both are consequential.**
//
// `core/store/held.go` defines held as *bound at a path, or retained as an
// effect a specification declares*, and names *"a version a history extension
// retains"* as one of the declared retentions. It then says plainly: **content
// in the content store for no declared reason is not held, when it is
// collected is the implementation's choice, and nothing reads it.**
//
// So: if the ancestors of a folder's head are not held, then `log`,
// `find-ancestor`, `diff`, `fetch` and every merge's ancestry walk read
// content that no rule obliges any peer to keep. Go collects nothing today,
// so it works — which is exactly the configuration where this goes unnoticed.
//
// This test REPORTS; it asserts only that the head itself is held, which is
// the one part that must be true for the folder to exist at all.
func TestFolderScale_HistoryRetention(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	defer h.Close()

	folderID, prefix := newVersionedFolder(t, h, "retention")
	const files, rounds = 3, 6
	writeFiles(t, h, folderID, 0, files, 1024)
	for r := 1; r <= rounds; r++ {
		editFiles(t, h, folderID, files, r)
	}

	limit := uint64(10000)
	lg, err := h.Peer().Revision().Log(context.Background(), types.RevisionLogParamsData{
		Prefix: prefix, Limit: &limit,
	})
	if err != nil {
		t.Fatalf("log: %v", err)
	}
	if len(lg.Versions) == 0 {
		t.Fatalf("log answered no versions for a folder with %d commits", files*(rounds+1))
	}

	cs := h.Peer().RawContentStore()
	li := h.Peer().RawPeer().LocationIndex()

	heldCount, unheldCount := 0, 0
	var firstUnheld hash.Hash
	for i, v := range lg.Versions {
		held, err := store.Held(cs, li, v)
		if err != nil {
			t.Fatalf("Held(%s): %v", v, err)
		}
		if held {
			heldCount++
		} else {
			unheldCount++
			if firstUnheld.IsZero() {
				firstUnheld = v
			}
		}
		if i == 0 && !held {
			t.Errorf("the HEAD version %s is not held — a folder whose own head "+
				"is collectible is not a folder", v)
		}
	}

	t.Logf("chain of %d versions: %d held, %d NOT held", len(lg.Versions), heldCount, unheldCount)
	if unheldCount > 0 {
		t.Logf("first unheld version: %s", firstUnheld)
		t.Logf("⇒ %d of %d versions are content with no declared reason to exist. "+
			"go collects nothing, so history survives by implementation choice, "+
			"not by rule (core/store/held.go)", unheldCount, len(lg.Versions))
	}

	// And the other half of the question: does anything in the product ever
	// shrink a folder? Measured rather than asserted, because the answer is
	// a number a person would want: the store after a full round of deletes.
	before := h.Snapshot("before deletes", 0, 0, 0, 0, 0)
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("f%07d.bin", i)
		if _, err := workbench.DeleteFilesFile(h.Peer().Store(), folderID, rel); err != nil {
			t.Fatalf("delete %s: %v", rel, err)
		}
	}
	after := h.Snapshot("after deletes", 0, 0, 0, 0, 0)
	t.Logf("deleting every file: db %s → %s, entities %d → %d",
		humanBytes(before.SQLiteBytes), humanBytes(after.SQLiteBytes),
		before.EntityCount, after.EntityCount)
	t.Logf("⇒ a delete is a version too: the folder's cost after emptying it is " +
		"its cost before, plus the deletion markers")
}
