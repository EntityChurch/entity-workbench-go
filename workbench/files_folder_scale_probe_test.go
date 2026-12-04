package workbench_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_folder_scale_probe_test.go — **how the folder road's cost grows with
// the number of files in the folder.**
//
// Tier: instrument (TESTING-STRATEGY) — it measures rather than asserting a
// contract, and its thresholds are deliberately loose. It runs in the normal
// sweep because it is cheap at these sizes and because the thing it guards
// against is a change that makes a per-file step superlinear, which no
// correctness test can see.
//
// # Why this exists
//
// The operator asked whether resiliency, scale and performance had been dealt
// with on this road, and the honest answer on 2026-11-28 was: **restart
// survival is built and gated (A10-1), per-file bounds are built and gated
// (A10-1's deadline, A10-3's frame budget), and growth in the number of files
// had never been measured at more than one size.** Two prior scale facts in
// this tree were both about something else — versions minted per pull (flat,
// 2, measured at 5 and 13 bound paths) and whether a run reads held bytes
// (`Has` not `Get`, after browser-rust's review). Neither says what a folder
// with hundreds of files costs.
//
// ⚠ **One size cannot answer this.** The repo has already paid for that: *"+2
// on four files is equally consistent with per-merge and per-path, and one
// reading would have been reported as an answer."* So this runs three sizes
// and reports per-file cost at each; a step that is O(files²) shows up as a
// per-file cost that grows with n, which is the only shape worth gating.
//
// # What it does NOT measure
//
//   - **No second peer.** This is the local cost of the per-file loops (the
//     listing, the record decode, the closure check, the disk write). The
//     network leg's cost is per-file dispatches to a counterpart and is a
//     different instrument.
//   - **No large files.** Bodies are small on purpose; the frame-budget and
//     chunk-closure paths are measured in the largefile suites.
//   - **No disk.** The mirror leg needs a mount, which is one root per run and
//     would make this an I/O benchmark of the host rather than a growth probe.

// TestThroughputProbe_ASustainedRateDoesNotDecayAndManyFoldersCostTheSame
// covers the two axes the first probe named as unmeasured and the operator
// asked about by name: **a rate, and many folders at once.**
//
// Tier: instrument. Two questions, both cheap, both previously answered only
// by "we have not measured that":
//
//  1. **Throughput, as a rate rather than a per-op cost.** The first probe
//     reports µs/file at three folder sizes, which is a cost. A rate over a
//     sustained burst is what an operator means by throughput, and it carries
//     one extra signal a cost cannot: **whether the rate DECAYS inside a
//     single run.** A rate that falls from its first quarter to its last is
//     accumulation showing up at a size small enough to debug, and it is the
//     cheapest early warning for the soak's question.
//  2. **Many folders on one peer.** Every scale fact on this road is about
//     files inside ONE folder. A person with 60 folders exercises a different
//     set of loops — the folder listing, and whichever per-folder step walks
//     the whole plane rather than one prefix.
//
// ⚠ **It still measures none of what the soak has to**: no second peer, no
// memory or goroutine accounting, no duration, no many members. A flat rate
// here is evidence for this volume and this process, and the accumulation
// question stays open until the smoke test runs (arch `A-28h-5`).
func TestThroughputProbe_ASustainedRateDoesNotDecayAndManyFoldersCostTheSame(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	// ---- 1. the sustained rate, in quarters ----
	const burst = 400
	folder, err := workbench.CreateFilesFolder(ap.Store(), "Throughput")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	quarter := burst / 4
	quarters := make([]time.Duration, 4)
	for q := 0; q < 4; q++ {
		start := time.Now()
		for i := 0; i < quarter; i++ {
			n := q*quarter + i
			if _, err := workbench.WriteFilesFile(ap, folder.ID,
				fmt.Sprintf("notes/t%04d.md", n),
				[]byte(fmt.Sprintf("# file %d\n\nbody for file %d\n", n, n)),
				workbench.FilesFileWriteOptions{}); err != nil {
				t.Fatalf("WriteFilesFile %d: %v", n, err)
			}
		}
		quarters[q] = time.Since(start)
	}
	rate := func(d time.Duration, n int) float64 { return float64(n) / d.Seconds() }
	total := quarters[0] + quarters[1] + quarters[2] + quarters[3]
	t.Logf("sustained write throughput, one folder, one peer, small files: %.0f files/s over %d "+
		"(%s total)", rate(total, burst), burst, total.Round(time.Millisecond))
	for q, d := range quarters {
		t.Logf("  quarter %d (files %4d-%4d): %8s  %.0f files/s",
			q+1, q*quarter, (q+1)*quarter-1, d.Round(time.Millisecond), rate(d, quarter))
	}

	// ⛔ **The gate: the last quarter's rate is not a fraction of the first's.**
	// Loose for the same reason the first probe's factor is loose — this is
	// one process on a shared machine. A 4× collapse inside 400 writes is not
	// noise; it is a per-op step that walks what has already been written.
	first, last := rate(quarters[0], quarter), rate(quarters[3], quarter)
	if first > 0 && last*4 < first {
		t.Errorf("⛔ write throughput DECAYED inside one run: %.0f files/s over the first "+
			"quarter, %.0f over the last (%.1f× slower). A rate that falls as the folder "+
			"fills is the accumulation shape, and it is visible here at 400 files rather "+
			"than at whatever size a person hits it", first, last, first/last)
	}

	// ---- 2. many folders on one peer ----
	const folders = 60
	const perFolder = 3
	ids := make([]string, 0, folders)
	start := time.Now()
	for f := 0; f < folders; f++ {
		fl, err := workbench.CreateFilesFolder(ap.Store(), fmt.Sprintf("Folder %02d", f))
		if err != nil {
			t.Fatalf("CreateFilesFolder %d: %v", f, err)
		}
		ids = append(ids, fl.ID)
		for i := 0; i < perFolder; i++ {
			if _, err := workbench.WriteFilesFile(ap, fl.ID, fmt.Sprintf("f%d.md", i),
				[]byte("x"), workbench.FilesFileWriteOptions{}); err != nil {
				t.Fatalf("WriteFilesFile in folder %d: %v", f, err)
			}
		}
	}
	build := time.Since(start)

	// The folder listing — the one a person's surface opens with, and the one
	// loop whose input is the number of FOLDERS rather than of files.
	start = time.Now()
	listed := workbench.ListFilesFolders(ap.Store())
	folderListing := time.Since(start)
	// +1: the throughput folder above is on this peer too.
	if len(listed) != folders+1 {
		t.Errorf("ListFilesFolders reports %d folders, want %d — the probe is measuring the "+
			"wrong thing", len(listed), folders+1)
	}

	// ⭐ **Is reading ONE folder more expensive because sixty exist?** The
	// first folder created and the last are read the same way; a difference
	// between them means a per-folder step is walking the plane instead of the
	// folder's own prefix. This is the "many folders" analogue of the first
	// probe's question, and it is the one a person with a full workbench feels.
	readOne := func(id string) time.Duration {
		s := time.Now()
		if _, ok, err := workbench.LoadFilesFolder(ap.Store(), id); err != nil || !ok {
			t.Fatalf("LoadFilesFolder %s: ok=%v err=%v", id, ok, err)
		}
		for _, e := range ap.Store().List(filesplane.ContentPrefix(id)) {
			if ent, found := ap.Store().Get(e.Path); found {
				_, _ = workbench.BoundFileRecord(ent)
			}
		}
		return time.Since(s)
	}
	firstFolder, lastFolder := readOne(ids[0]), readOne(ids[len(ids)-1])

	t.Logf("%d folders x %d files built in %s (%s/folder); ListFilesFolders %s; "+
		"reading one folder: first %s, last %s",
		folders, perFolder, build.Round(time.Millisecond),
		(build / folders).Round(time.Microsecond), folderListing.Round(time.Microsecond),
		firstFolder.Round(time.Microsecond), lastFolder.Round(time.Microsecond))

	if firstFolder > 0 && lastFolder > firstFolder*8 {
		t.Errorf("⛔ reading the LAST of %d folders cost %s against %s for the first — a "+
			"per-folder read whose cost depends on how many folders exist",
			folders, lastFolder.Round(time.Microsecond), firstFolder.Round(time.Microsecond))
	}
}

func TestScaleProbe_TheFolderRoadsPerFileCostDoesNotGrowWithTheFolder(t *testing.T) {
	sizes := []int{10, 50, 200}
	type row struct {
		n              int
		write, listing time.Duration
		byteLeg        time.Duration
	}
	var rows []row

	for _, n := range sizes {
		ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
		if err != nil {
			t.Fatalf("CreatePeer: %v", err)
		}
		folder, err := workbench.CreateFilesFolder(ap.Store(), fmt.Sprintf("Scale %d", n))
		if err != nil {
			ap.Close()
			t.Fatalf("CreateFilesFolder: %v", err)
		}

		prefix := filesplane.ContentPrefix(folder.ID)
		start := time.Now()
		for i := 0; i < n; i++ {
			if _, err := workbench.WriteFilesFile(ap, folder.ID,
				fmt.Sprintf("notes/f%04d.md", i),
				[]byte(fmt.Sprintf("# file %d\n\nsome body text for file %d\n", i, i)),
				workbench.FilesFileWriteOptions{}); err != nil {
				ap.Close()
				t.Fatalf("WriteFilesFile %d: %v", i, err)
			}
		}
		write := time.Since(start)

		// The listing a person's surface reads, and the one every per-file loop
		// starts from.
		// ⚠ Done the way every surface does it, because there is no exported
		// helper: `Store.List(prefix)` plus a per-entry type check. (That there
		// is no one helper is its own small finding — the shell, the explorer
		// and the byte leg each re-derive this loop.)
		start = time.Now()
		listed := 0
		for _, e := range ap.Store().List(prefix) {
			ent, found := ap.Store().Get(e.Path)
			if !found {
				continue
			}
			if _, isFile := workbench.BoundFileRecord(ent); isFile {
				listed++
			}
		}
		listing := time.Since(start)
		if listed != n {
			ap.Close()
			t.Fatalf("the listing reports %d files, want %d — the probe is measuring the "+
				"wrong thing", listed, n)
		}

		// The byte leg against ourselves: every file's closure is already here,
		// so this is the cost of the per-file DECISION (A10-1's `Has` walk),
		// which is the step that was quadratic-ish in a different shape at
		// another host and the one worth watching.
		start = time.Now()
		res, err := workbench.FetchFolderBytes(context.Background(), ap, folder.ID, ap.PeerID(),
			workbench.FolderBytesOptions{})
		if err != nil {
			ap.Close()
			t.Fatalf("FetchFolderBytes: %v", err)
		}
		byteLeg := time.Since(start)
		if res.RealFiles() != n {
			ap.Close()
			t.Fatalf("the byte leg saw %d files of this convention, want %d", res.RealFiles(), n)
		}

		rows = append(rows, row{n: n, write: write, listing: listing, byteLeg: byteLeg})
		ap.Close()
	}

	t.Log("per-file cost by folder size (one peer, small files, no disk, no network):")
	for _, r := range rows {
		t.Logf("  n=%4d  write %8s (%7s/file)  listing %8s (%7s/file)  byte-leg %8s (%7s/file)",
			r.n,
			r.write.Round(time.Millisecond), (r.write / time.Duration(r.n)).Round(time.Microsecond),
			r.listing.Round(time.Microsecond), (r.listing / time.Duration(r.n)).Round(time.Microsecond),
			r.byteLeg.Round(time.Millisecond), (r.byteLeg / time.Duration(r.n)).Round(time.Microsecond))
	}

	// ⛔ **The gate: per-file cost at the largest size is not a multiple of the
	// per-file cost at the smallest.** That is the signal for a step that is
	// quadratic in the folder — re-reading the listing per file, re-walking the
	// prefix per record, or reading bytes to decide about bytes.
	//
	// ⚠ **The factor is deliberately loose (8×) and the reason matters**: at
	// n=10 the per-file figures are microseconds, so scheduling noise alone can
	// move them several-fold, and a tight bound here would make this a flaky
	// test that teaches people to ignore the sweep. A genuine O(n²) step shows
	// up as 20× between n=10 and n=200, not as 2×.
	const factor = 8
	first, last := rows[0], rows[len(rows)-1]
	for _, leg := range []struct {
		name         string
		small, large time.Duration
	}{
		{"write", first.write / time.Duration(first.n), last.write / time.Duration(last.n)},
		{"listing", first.listing / time.Duration(first.n), last.listing / time.Duration(last.n)},
		{"byte-leg", first.byteLeg / time.Duration(first.n), last.byteLeg / time.Duration(last.n)},
	} {
		if leg.small <= 0 {
			continue
		}
		if leg.large > leg.small*factor {
			t.Errorf("⛔ %s per-file cost grew %.1f× between n=%d and n=%d (%s → %s). "+
				"A per-file step whose cost depends on the folder's size is the shape that "+
				"makes a big folder unusable while every correctness test stays green",
				leg.name, float64(leg.large)/float64(leg.small), first.n, last.n,
				leg.small.Round(time.Microsecond), leg.large.Round(time.Microsecond))
		}
	}
}
