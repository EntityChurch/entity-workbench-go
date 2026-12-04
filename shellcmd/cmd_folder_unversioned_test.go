package shellcmd

import (
	"strings"
	"testing"

	"entity-workbench-go/workbench"
)

// cmd_folder_unversioned_test.go — a folder with versions OFF is the one state
// in which this road fails with both ends reporting success.
//
// Tier: Go unit / package (the two rendering paths, driven directly).
//
// # What found this
//
// `scripts/folder-sync-ws.sh`, on its first run, 2026-11-27. The harness
// itself had forgotten `folder versions on`, and the product told it
// everything was fine twice over:
//
//	run 1 (start): remote_empty, 0 file(s) fetched, every file is on this device
//	error: no folder "1d32839d…": nothing is bound at files/1d32839d…/.folder
//	                              and its prefix is empty
//
// ⛔ **Those two lines are the same peer, seconds apart.** The follower
// reported convergence with the bytes while holding nothing whatsoever.
//
// # Why it is a defect and not a harness mistake
//
// `cmdFolderShare` **already refuses** the sibling case — a share over a
// folder that is not on this device — with the reason written out: *"a grant
// over a folder that is not here is a well-formed authorization for a prefix
// nothing is bound at: the counterpart's pull answers empty, and nothing on
// either side reports a problem."* A folder with versions off fails by that
// exact mechanism. The rule was already held; one of its two instances was
// uncovered, which is what makes this earned rather than speculative.
//
// And `workbench.FilesFolderPull.Summary()` has always said it correctly
// (*"has no versions of this folder yet — nothing to converge"*). The
// knowledge existed one layer down; the follow's run line discarded it.

// TestFolderFollowRunLine_RemoteEmptyIsNotConvergence is the falsifier for the
// sentence the harness was given.
func TestFolderFollowRunLine_RemoteEmptyIsNotConvergence(t *testing.T) {
	run := workbench.FolderFollowRun{
		Seq:         1,
		Trigger:     workbench.FolderFollowTriggerStart,
		MergeStatus: "remote_empty",
		Fetched:     0,
	}
	line := folderFollowRunLine(run)
	t.Logf("remote_empty renders as: %s", line)

	if strings.Contains(line, "every file is on this device") {
		t.Errorf("a run against a holder with no versions renders as %q. "+
			"Nothing converged and nothing ever will until the holder enables versions; "+
			"this is the reassuring sentence, handed to a person whose folder is empty.", line)
	}
	if !strings.Contains(line, "no versions") {
		t.Errorf("rendered %q — it must name the actual state (the holder has no versions), "+
			"because that is the one state a person can fix and the fix is not guessable", line)
	}
	if !strings.Contains(line, "folder versions") {
		t.Errorf("rendered %q — it should name the verb that fixes it; the whole road is "+
			"inert without it and nothing else in the product says so at this moment", line)
	}
}

// TestFolderFollowRunLine_ConvergedStillSaysSo is the control arm, and it is
// load-bearing: a fix that reported "no versions" for every run would satisfy
// the test above while destroying the only sentence that means success.
func TestFolderFollowRunLine_ConvergedStillSaysSo(t *testing.T) {
	cases := []struct {
		name string
		run  workbench.FolderFollowRun
		want string
	}{
		{
			name: "fast_forward with bytes",
			run: workbench.FolderFollowRun{
				Seq: 2, Trigger: workbench.FolderFollowTriggerHead,
				MergeStatus: "fast_forward", Fetched: 3,
			},
			want: "every file is on this device",
		},
		{
			name: "records converged, bytes not here yet",
			run: workbench.FolderFollowRun{
				Seq: 3, Trigger: workbench.FolderFollowTriggerTimer,
				MergeStatus: "fast_forward", Fetched: 1, Retryable: 2,
			},
			want: "not available until the holder is reachable",
		},
		{
			name: "a failed run still leads with the failure",
			run: workbench.FolderFollowRun{
				Seq: 4, Trigger: workbench.FolderFollowTriggerHead,
				MergeStatus: "remote_empty", Err: "dial refused",
			},
			want: "did not complete",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line := folderFollowRunLine(tc.run)
			if !strings.Contains(line, tc.want) {
				t.Errorf("rendered %q, want it to contain %q", line, tc.want)
			}
		})
	}
}

// TestFolderFollowRunLine_ErrorWinsOverRemoteEmpty pins the precedence, because
// the new arm sits beside the error arm and ordering is the whole of it.
//
// A run that failed to reach the holder also carries `remote_empty` from the
// pull that never happened. Reporting "the holder has no versions" there would
// send a person to enable versions on a peer they cannot reach — a confident
// wrong diagnosis, which is worse than the vague right one.
func TestFolderFollowRunLine_ErrorWinsOverRemoteEmpty(t *testing.T) {
	line := folderFollowRunLine(workbench.FolderFollowRun{
		Seq: 5, Trigger: workbench.FolderFollowTriggerStart,
		MergeStatus: "remote_empty", Err: "remote connection refused",
	})
	if !strings.Contains(line, "remote connection refused") {
		t.Errorf("rendered %q — a run that failed must lead with why it failed", line)
	}
	if strings.Contains(line, "no versions") {
		t.Errorf("rendered %q — it diagnoses a versions problem on a peer that was never "+
			"reached, which sends a person to fix the wrong thing", line)
	}
}
