package workbench_test

import (
	"testing"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// ⛔⭐ **`W-28b-2`: our follower grant named an operation the kernel never
// dispatches, and it had done since the grant was written.**
//
// `FolderFollowerGrants` granted `system/subscription` × **`subscribe`,
// `cancel`**. The subscription extension's operations are `subscribe` and
// **`unsubscribe`** — `cancel` is the name of `unsubscribe`'s *input type*
// (`types.TypeSubscriptionCancel`), which is where the mistake came from, and
// F-12 lists the watch as `subscribe`, `unsubscribe`.
//
// **Why nothing here caught it, which is the part worth keeping.** Three
// independent reasons, and each one alone would have been enough:
//
//  1. **Both ends read the same wrong constant.** In every go↔go gate the
//     granter's grant and the follower's expectation come from one source, so
//     a wrong name is consistent and invisible. Only a counterpart that reads
//     the *manifest* sees it — `entity-browser-rust` did, from our grant's
//     text, in the first cross-implementation folder run.
//  2. **The failure is on the TEARDOWN leg**, which no convergence test
//     exercises. Everything we gate is about a folder arriving.
//  3. ⛔ **And the surface reports it as a note, deliberately.**
//     `cmdFolderUnfollow` prints *"the subscription could not be cancelled at
//     <alias>"* and carries on, because the local loop is stopped either way
//     and a person should not be blocked by it. That is the right behaviour
//     and it is also why this could fail for months in plain sight.
//
// ⭐ **So the gate is BEHAVIOURAL, not a name comparison.** Asserting that
// our grant contains the string `unsubscribe` would re-encode the same
// guess one layer up and would still pass if the kernel renamed the op.
// This drives the actual property — *a follower holding nothing but
// `FolderFollowerGrants` can both start and STOP its watch at the granter* —
// so the kernel's own dispatch decides whether we are right.
//
// Tier 3 (real-session / integration) per `TESTING-STRATEGY.md`: two live
// peers, a real connection, no wildcard, the kernel's own subscription
// handler.
func TestFolderFollowerGrants_TheFollowerCanStopItsWatchAtTheGranter(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Trip")
	if err != nil {
		t.Fatalf("alice CreateFilesFolder: %v", err)
	}
	if _, err := workbench.WriteFilesFile(alice, folder.ID, "notes/a.md", []byte("first\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("alice WriteFilesFile: %v", err)
	}
	if _, err := alice.Revision().Commit(ctx, filesplane.ContentPrefix(folder.ID),
		"first"); err != nil {
		t.Fatalf("alice commit: %v", err)
	}

	// ⭐ **The follower grant and nothing else.** No wildcard, no
	// `OpenAccessGrants`: if the watch's operations are wrong, the kernel
	// refuses and this test is the only thing that says so.
	grants := workbench.FolderFollowerGrants(alice.PeerID(), []string{folder.ID})
	if len(grants) == 0 {
		t.Fatal("FolderFollowerGrants returned nothing for a valid folder id")
	}
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(), grants,
		"alice grants bob the follower's watch"); err != nil {
		t.Fatalf("alice's policy for bob: %v", err)
	}
	connect()

	follow, err := workbench.StartFolderFollow(ctx, bob, folder.ID, alice.PeerID(),
		workbench.FolderFollowOptions{})
	if err != nil {
		t.Fatalf("the SUBSCRIBE half of the grant is short, so the stop below would prove "+
			"nothing: %v\n  granted: %s", err, workbench.SummarizeGrants(grants))
	}

	// ⭐ The assertion. `Stop` returns the remote cancel's error, so a grant
	// that does not cover the operation the kernel dispatches fails here and
	// nowhere else in this repo.
	if err := follow.Stop(); err != nil {
		t.Fatalf("⛔ the follower could not stop its own watch at the granter: %v\n"+
			"  this is W-28b-2's shape: the grant names an operation the subscription "+
			"handler does not dispatch, so `folder unfollow` leaves a subscription running "+
			"at the granter forever — and reports it only as a note.\n  granted: %s",
			err, workbench.SummarizeGrants(grants))
	}

	// Idempotent, because a shutdown path and an explicit unfollow both
	// reach `Stop` and the second one must not report a refusal either.
	if err := follow.Stop(); err != nil {
		t.Errorf("a second Stop reported %v; it is documented as idempotent", err)
	}
}

// ⭐ **The mutation check was RUN, and the first version of this test failed
// it — which is the part worth writing down.**
//
// Put `"cancel"` back in `FolderFollowerGrants` and this test now fails on
// the `Stop` line with `sdk error 403 (capability_denied)`, while every other
// folder test in this package stays green. **But the first draft passed both
// ways**, and the reason was a second defect sitting underneath the first:
//
//	entitysdk/subscription.go, Subscription.Close:
//	    _, _ = s.ap.executor.ExecuteWithParams(subURI, "unsubscribe", …)
//	    …
//	    return nil
//
// **`Close` declared an error, discarded the unsubscribe's, and always
// returned `nil`.** So `FolderFollow.Stop` could not report a refused cancel,
// `cmdFolderUnfollow`'s *"the subscription could not be cancelled at
// <alias>"* note could never fire, and this gate measured nothing. The SDK
// now captures that error and returns it **after** unconditional local
// teardown.
//
// ⇒ *Run the mutation check. A gate for a silent failure is itself the most
// likely thing to be silently broken* — and the instrument was disarmed one
// layer below the thing it was pointed at.
