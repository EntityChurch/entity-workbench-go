package shellcmd

import (
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench"
)

// cmd_folder_revoked_watch_test.go — **`BW-28d-1`: does a share that was taken
// back keep ringing the doorbell?**
//
// Tier: integration over two real peers and a real connection
// (TESTING-STRATEGY §3).
//
// `entity-browser-rust` measured their own teardown leg at our suggestion and
// found two halves, not one:
//
//   - **(a) a STOP by the subscriber cancels at the granter.** Their holder's
//     table was empty ~3.2 s after the follower's person stopped syncing, by
//     the handle's `Drop` alone.
//   - **(b) a TAKE-BACK by the granter does not.** The revoke landed — the
//     follower's `tree:get` of the folder record answered `403` — and **35 s
//     later the granter still held both subscriptions on the head and rang the
//     follower on the next edit.**
//
// They asked whether core-go behaves the same way, because *"if both kernels
// keep delivering, it is a spec gap with two witnesses; if core-go stops, the
// rule exists somewhere we have not read."* `EXTENSION-SUBSCRIPTION` v3.22
// §1.2 validates the caller capability at **subscribe** time; §3.1's
// revocation rule covers the **deliver** token, not the grant that admitted
// the subscribe; §5.4 lists no termination trigger for that grant being
// revoked; and the granter has no op to end it (`unsubscribe` refuses anyone
// but the subscriber, `not_subscription_owner`).
//
// ⚠ **This is a MEASUREMENT, and the gate asserts the behaviour we found
// rather than the behaviour we would prefer.** If arch rules that a revoked
// admitting grant must terminate the subscription, this test is what turns
// red, and that is the point: the assertion is written so its failure reads as
// *the kernel changed*, not as *the test is flaky*.
//
// ⛔ **And it is not only a tidiness question.** What survives the revoke is a
// standing notification to a peer whose read authority is gone, telling them
// **when** the folder changes and **at which path** — a side channel that
// outlives the grant it was admitted under. That is the half worth routing.

// TestCmdFolder_ARevokedShareKeepsItsSubscriptionAtTheGranter is leg (b) at
// this seat.
func TestCmdFolder_ARevokedShareKeepsItsSubscriptionAtTheGranter(t *testing.T) {
	holderSh, followerSh, ctx, addr := followPair(t)

	// The holder's folder, versioned, with one file and a real share — the
	// declaration road, so the withdrawal road is the real one too.
	folder, err := workbench.CreateFilesFolder(holderSh.Local.Peer.Store(), "Taken back")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	if _, err := workbench.EnableFilesFolderVersions(ctx, holderSh.Local.Peer, folder.ID); err != nil {
		t.Fatalf("EnableFilesFolderVersions: %v", err)
	}
	if _, err := workbench.WriteFilesFile(holderSh.Local.Peer, folder.ID, "a.md",
		[]byte("first\n"), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("WriteFilesFile: %v", err)
	}
	followerID := followerSh.Local.Peer.PeerID()

	// ⛔ **The share and the withdrawal both go through the VERBS.** The first
	// draft of this test wrote the policy row directly with `SaveAccessPolicy`
	// and then withdrew through `folder unshare` — and the row survived the
	// withdrawal with every folder grant intact, because the reconciler
	// re-derives a row from DECLARATIONS and a row nobody declared is not a row
	// it can take away. That is AP68 from the other end: a direct policy write
	// is not merely erased later, it is **unrevocable by the surface a person
	// uses.** Measured, not reasoned: the diagnostic printed the full grant set
	// after the unshare, and the follower's pull still converged.
	//
	// So the fixture is the product's own road, which also means this test
	// exercises `folder share` against a peer that only dialed in.
	run(t, followerSh, cmdConnect, "holder", addr)
	if !pollUntil(5*time.Second, func() bool {
		for _, p := range holderSh.Local.Peer.ConnectedPeers() {
			if p.PeerID == followerID {
				return true
			}
		}
		return false
	}) {
		t.Fatal("the holder never saw the follower's connection")
	}
	followerName := shortPeerAlias(followerID)
	shared := run(t, holderSh, cmdFolder, "share", folder.ID, followerName)
	if !strings.Contains(shared, "may now read folder") {
		t.Fatalf("`folder share` said: %q", shared)
	}

	// A grant is authority at a handshake, and the handshake that matters is
	// theirs — we cannot dial a peer that dialed us.
	run(t, followerSh, cmdDisconnect, "holder")
	run(t, followerSh, cmdConnect, "holder", addr)

	out := run(t, followerSh, cmdFolder, "follow", folder.ID, "holder")
	if !strings.Contains(out, "following "+folder.ID) {
		t.Fatalf("`folder follow` said: %q", out)
	}
	follow, running := followerSh.RunningFolderFollow(holderSh.Local.Peer.PeerID(), folder.ID)
	if !running {
		t.Fatal("the follow is not registered, so there is no doorbell to measure")
	}

	headPath := follow.HeadPath()
	subsBefore := subscriptionPathsAt(holderSh, headPath)
	if len(subsBefore) == 0 {
		t.Fatalf("the granter holds no subscription on %s, so leg (b) has no subject", headPath)
	}

	// Control: while the share stands, an edit rings the doorbell.
	if !headChangeRuns(t, follow, holderSh, folder.ID, "b.md", "second\n", 15*time.Second) {
		t.Fatal("the doorbell did not ring while the share stood — the control failed, so " +
			"nothing below would mean anything")
	}

	// ── The take-back. ──────────────────────────────────────────────────
	run(t, holderSh, cmdFolder, "unshare", folder.ID, followerName)

	// A policy row becomes authority at a HANDSHAKE, so the withdrawal is not
	// in force until one happens. The follower dialed us and we cannot dial
	// back, so we drop the connection and let them re-dial — which is what a
	// browser does, and what makes the revoke observable at all.
	holderSh.Local.Peer.Disconnect(followerID)
	run(t, followerSh, cmdDisconnect, "holder")
	run(t, followerSh, cmdConnect, "holder", addr)

	// The revoke landed: the follower can no longer read the folder record.
	// ⭐ This is the assertion that makes the rest a finding rather than a
	// story about a share that was never withdrawn.
	var pullErr error
	var pullOut Result
	if !pollUntil(10*time.Second, func() bool {
		pullOut, pullErr = cmdFolder(followerSh, []string{"pull", folder.ID, "holder"})
		return pullErr != nil
	}) {
		t.Logf("the pull after the revoke answered: %+v", pullOut)
		t.Logf("policy row at the holder for the follower: %s",
			policyDump(holderSh, followerID))
		t.Fatal("after `folder unshare` and a re-handshake the follower can still pull the " +
			"folder — the revoke did not land, so leg (b) is not under test")
	}
	t.Logf("the revoke landed: the follower's own pull is refused — %v", pullErr)

	// ⭐ **The finding, and it is NOT core-rust's.** The subscription entity is
	// still in the granter's table right after the revoke — so far, their leg
	// (b) — but core-go never delivers on it again: `liveAtDelivery`
	// (`../entity-core-go/ext/subscription/engine.go`) re-checks the stored
	// `subscriber_capability` for liveness **at every delivery**, and on a
	// revoked one it binds §4.7's `lost` marker and calls
	// `terminateSubscription`. The rule browser-rust could not find is at
	// DELIVERY and is keyed on the subscriber's capability, not on the grant
	// that admitted the subscribe — which is why reading §5.4's termination
	// triggers found nothing.
	subsAfter := subscriptionPathsAt(holderSh, headPath)
	if len(subsAfter) == 0 {
		t.Logf("⚠ the granter's subscription on %s was gone before any further event. "+
			"That is a stronger behaviour than the one measured on 2026-11-28 "+
			"(termination at the next delivery) — re-read the kernel before "+
			"repeating either claim.", headPath)
	} else {
		t.Logf("measured: %d subscription(s) on %s survive the revoke itself: %v",
			len(subsAfter), headPath, subsAfter)
	}

	// ⛔ **The assertion: the doorbell does not ring after the revoke.** This
	// is the half that differs from core-rust, where the granter *"rings B on
	// the next edit"* 35 s later.
	if headChangeRuns(t, follow, holderSh, folder.ID, "c.md", "third\n", 12*time.Second) {
		t.Errorf("⛔ an edit AFTER the share was taken back woke the follower. At core-go " +
			"`liveAtDelivery` is supposed to end the subscription instead, so either the " +
			"capability was not revoked (check step 2 of `folder unshare`) or the kernel " +
			"stopped checking. A wake tells a peer with no read authority WHEN the folder " +
			"changed and at WHICH path.")
	}

	// And the subscription is ended rather than left sitting: the kernel
	// terminates it at the delivery it refuses.
	if !pollUntil(10*time.Second, func() bool {
		return len(subscriptionPathsAt(holderSh, headPath)) == 0
	}) {
		t.Errorf("⚠ the subscription on %s is still registered after an event that should "+
			"have ended it. It is not delivering — the assertion above passed — but the "+
			"row is accumulating, which is what browser-rust reported at their kernel "+
			"and the half that would make §7 a real gap here too", headPath)
	}
}

// subscriptionPathsAt is the granter's own subscription table, filtered to one
// pattern — the equivalent of browser-rust's `list_subscriptions` on A, read
// from the store because that is where the registry is rebuilt from.
func subscriptionPathsAt(sh *Shell, pattern string) []string {
	var out []string
	st := sh.Local.Peer.Store()
	for _, e := range st.List("system/subscription/") {
		ent, ok := st.Get(e.Path)
		if !ok || ent.Type != types.TypeSubscription {
			continue
		}
		var d types.SubscriptionData
		if err := ecf.Decode(ent.Data, &d); err != nil {
			continue
		}
		// The stored pattern is PEER-QUALIFIED where the follow's head path is
		// what the subscribe asked for, so compare both directions rather than
		// equality — AP58's shape, and the reason this helper exists instead of
		// an `==`.
		if d.Pattern == pattern ||
			strings.HasSuffix(d.Pattern, strings.TrimPrefix(pattern, "/")) ||
			strings.HasSuffix(pattern, strings.TrimPrefix(d.Pattern, "/")) {
			out = append(out, e.Path+" pattern="+d.Pattern+" events="+strings.Join(d.Events, ","))
		}
	}
	return out
}

// headChangeRuns writes a file at the holder and reports whether the
// follower's doorbell produced a head-change run within the window.
//
// ⚠ Head-change runs are counted, never total runs: the follow also has a
// catch-up timer, and a timer run would be read as a doorbell that rang.
func headChangeRuns(t *testing.T, follow *workbench.FolderFollow,
	holderSh *Shell, folderID, rel, body string, window time.Duration) bool {
	t.Helper()
	before := countHeadChange(follow)
	if _, err := workbench.WriteFilesFile(holderSh.Local.Peer, folderID, rel,
		[]byte(body), workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("the holder's write: %v", err)
	}
	return pollUntil(window, func() bool { return countHeadChange(follow) > before })
}

func countHeadChange(follow *workbench.FolderFollow) int {
	n := 0
	for _, r := range follow.Runs() {
		if r.Trigger == workbench.FolderFollowTriggerHead {
			n++
		}
	}
	return n
}

// policyDump is the holder's declared policy row for one peer, for diagnosis.
func policyDump(sh *Shell, peerID string) string {
	p, ok := workbench.LoadAccessPolicy(sh.Local.Peer.Store(), peerID)
	if !ok {
		return "(none)"
	}
	return workbench.SummarizeGrants(p.Grants)
}
