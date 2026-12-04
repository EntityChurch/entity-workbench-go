package workbench_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/handler"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_byte_fetch_bounds_test.go — `APP-CONVENTION-FILES` A10-1's two bounds
// on the byte leg, and the check requirement `FILES-ONE-FILE-HANGS`.
//
// Tier 3 (real-session): two live peers, a real connection, the holder's
// `app/files` handler substituted for one that never answers. **A holder that
// accepts a call and then says nothing is not a state the real handler can be
// driven into from outside**, which is why the substitution exists and why it
// is on the holder only — bob's client is what is under test and is
// unmodified.
//
// ⛔ **Why this file exists at all.** Until 2026-11-27 this leg's only bound
// was `mountByteRoadMaxRounds` — a bound on round COUNT — plus whatever the
// SDK executor's own dispatch timeout happened to be. A10-1 asks for a bound
// *"the host sets"*, and ours was neither set by us nor expressed in time.
// `entity-browser-rust` found the same shape in their loop the day before
// (their `-26-a` ①), from their own code, and routed it.

// mutePaths is a holder whose `app/files` handler never answers for a chosen
// set of folder-relative names, and behaves normally for the rest.
//
// It blocks until the request's context ends rather than returning an error,
// because the two are different failures and only the first one is a hang: an
// error comes back immediately and costs nobody their bound.
type mutePaths struct {
	*workbench.FilesHandler
	mute []string
}

func (m *mutePaths) Handle(ctx context.Context, req *handler.Request) (*handler.Response, error) {
	targets := []string{}
	if req != nil && req.Context != nil && req.Context.Resource != nil {
		targets = req.Context.Resource.Targets
	}
	for _, target := range targets {
		for _, name := range m.mute {
			if strings.HasSuffix(target, "/"+name) {
				<-ctx.Done()
				return nil, ctx.Err()
			}
		}
	}
	return m.FilesHandler.Handle(ctx, req)
}

// TestFetchFolderBytes_OneHangingFileDoesNotCostTheRest is
// `FILES-ONE-FILE-HANGS`, which is in the I1 gate: *the holder never answers
// one file's `get-request`; every other kept file arrives on the same run, and
// the hung file arrives on a later run once the holder answers.*
//
// ⭐ **The hung file sorts FIRST on purpose.** `folderFilePaths` walks in path
// order, so `a-hangs.md` is attempted before `b-arrives.md` — which is the
// arrangement that fails if a host ends the whole leg on one unanswered file.
// It is also the arrangement that made the first cut of this work wrong: every
// dispatch error was being read as *the holder is unreachable*, so the second
// file was never asked for.
func TestFetchFolderBytes_OneHangingFileDoesNotCostTheRest(t *testing.T) {
	holder := &mutePaths{FilesHandler: workbench.NewFilesHandler(), mute: []string{"a-hangs.md"}}
	alice, bob, ctx, connect := pullRoadPeersWithHolder(t, holder)

	folderID, _ := seedFolder(t, ctx, alice, "Two files", "a-hangs.md", []byte("never served\n"))
	writeIntoFolder(t, ctx, alice, folderID, "b-arrives.md", []byte("served fine\n"))

	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}), "test: full set"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()
	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	started := time.Now()
	res, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{PerFileTimeout: 1500 * time.Millisecond})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	elapsed := time.Since(started)

	byRel := map[string]workbench.FolderFileBytes{}
	for _, f := range res.Files {
		byRel[f.Rel] = f
	}
	if got := byRel["b-arrives.md"].Status; got != workbench.FolderBytesFetched {
		t.Errorf("b-arrives.md = %q (%q), want %q — A10-1 MUSTs that one file's failure does not "+
			"stop the rest, and this file sorts AFTER the one that hangs: %s",
			got, byRel["b-arrives.md"].Reason, workbench.FolderBytesFetched, res.Summary())
	}
	hung := byRel["a-hangs.md"]
	if hung.Status != workbench.FolderBytesUnavailable {
		t.Errorf("a-hangs.md = %q, want %q", hung.Status, workbench.FolderBytesUnavailable)
	}
	// Retryable, not terminal: A10-1 has the sweep ask again with no further
	// write, and `too_large` is the only pending state that is NOT retryable.
	if res.Retryable() != 1 {
		t.Errorf("retryable=%d, want 1 — a hung file arrives on a later run once the holder "+
			"answers, so the follower must still see work to do: %s", res.Retryable(), res.Summary())
	}
	// The bound is what is under test, so measure it: without one, this run
	// would last as long as the executor's own dispatch timeout (10s by
	// default) and the assertions above would still pass.
	if elapsed > 8*time.Second {
		t.Errorf("the run took %s with a 1.5s per-file bound — the bound is not reaching the "+
			"dispatch, which is what `ExecuteOnResourceContext` was added for", elapsed)
	}
}

// TestFetchFolderBytes_ALegEndsWhenTheHolderAnswersNothing is A10-1's SHOULD:
// *a holder found unreachable ends the byte leg toward that holder for this
// run.*
//
// ⚠ **It asserts the HEURISTIC, because that is what was built.** A holder
// that has gone away and a holder that is up and silent about one file arrive
// identically at this client — both are `500 dispatch_failed`, and both demote
// the peer's recorded liveness to `suspect`, so `PeerLivenessOf` does not
// separate them either. `folderByteLegNoAnswerBudget` consecutive no-answers
// is the evidence the leg ends on. The thing that must hold is the OUTCOME: a
// folder of many unanswered files does not cost one bound per file.
func TestFetchFolderBytes_ALegEndsWhenTheHolderAnswersNothing(t *testing.T) {
	names := []string{"a.md", "b.md", "c.md", "d.md", "e.md"}
	holder := &mutePaths{FilesHandler: workbench.NewFilesHandler(), mute: names}
	alice, bob, ctx, connect := pullRoadPeersWithHolder(t, holder)

	folderID, _ := seedFolder(t, ctx, alice, "All silent", names[0], []byte("one\n"))
	for _, n := range names[1:] {
		writeIntoFolder(t, ctx, alice, folderID, n, []byte(n+"\n"))
	}
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}), "test: full set"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()
	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	res, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{PerFileTimeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}

	// Every file is still REPORTED — a skipped file left out of Files is a
	// file no surface says anything about, and `Pending` is what F-14's
	// sentence is built from.
	if len(res.Files) != len(names) || res.Unavailable != len(names) {
		t.Fatalf("files=%d unavailable=%d, want %d of each: %+v",
			len(res.Files), res.Unavailable, len(names), res.Files)
	}
	var attempted, skipped int
	for _, f := range res.Files {
		if f.Rounds > 0 {
			attempted++
			continue
		}
		skipped++
		if !strings.Contains(f.Reason, "ended for this run") {
			t.Errorf("%s was not asked for and its Reason does not say the leg ended: %q",
				f.Rel, f.Reason)
		}
	}
	if attempted > 2 {
		t.Errorf("%d of %d files were asked for after the holder answered nothing — A10-1's "+
			"SHOULD is that the leg ends rather than spending every file's bound: %+v",
			attempted, len(names), res.Files)
	}
	if skipped == 0 {
		t.Fatal("no file was skipped, so the leg never ended")
	}
}

// writeIntoFolder puts one more committed file into an existing folder, and
// commits — the records have to be pullable for the byte leg to have anything
// to be bounded about.
func writeIntoFolder(t *testing.T, ctx context.Context, ap *entitysdk.AppPeer, folderID, rel string, body []byte) {
	t.Helper()
	if _, err := workbench.WriteFilesFile(ap, folderID, rel, body,
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("WriteFilesFile %s: %v", rel, err)
	}
	if _, err := ap.Revision().Commit(ctx, filesplane.ContentPrefix(folderID), "seed "+rel); err != nil {
		t.Fatalf("commit after %s: %v", rel, err)
	}
}
