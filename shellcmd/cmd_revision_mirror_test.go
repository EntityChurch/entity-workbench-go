package shellcmd

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/peer"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/tree"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/publishedroot"

	"entity-workbench-go/entitysdk"
)

// Tier: two-peer integration (`make test-shellcmd`).
//
// InstallRevisionMirrorChain — the standing-chain half of §5.1 step 3
// of REVIEW-SHARE-AND-CONNECTIVITY-ALIGNMENT-2026-08-17.
//
// The one-shot pull (entitysdk MirrorSinceLastSeen) and the standing
// chain fail in different ways, which is why both are measured. The
// one-shot returns its error to the caller. The chain does not: a
// merge step that 403s routes to `system/inbox/follow-errors/…` and
// the chain keeps looking installed, so a capability defect here
// presents as "the mirror is just empty" — the silent-failure shape
// the follow chain's own OnError wiring exists to fight. This test
// asserts data actually arrives, and asserts it arrives in the
// publisher's namespace and not ours.

// mirrorChainPeer is a listening, open-access peer.
func newMirrorChainPeer(t *testing.T, ctx context.Context, name string) *entitysdk.AppPeer {
	t.Helper()
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{
		ListenAddr: "127.0.0.1:0",
		RawOptions: []peer.Option{peer.WithConnectionGrants(peer.OpenAccessGrants())},
	})
	if err != nil {
		t.Fatalf("CreatePeer %s: %v", name, err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	ready := make(chan struct{})
	errCh := make(chan error, 1)
	go func() { errCh <- ap.ListenReady(ctx, ready) }()
	select {
	case <-ready:
	case err := <-errCh:
		t.Fatalf("%s listen: %v", name, err)
	case <-time.After(3 * time.Second):
		t.Fatalf("%s not ready in 3s", name)
	}
	return ap
}

// TestInstallRevisionMirrorChain_DeliversIntoPublisherNamespace: a
// commit made AFTER the chain is installed reaches the follower's tree
// under /{publisher}/{prefix}, and never under the follower's own.
//
// ⭐ **This test was red for weeks and the chain was never the defect: the
// test installed the chain with NO BOOTSTRAP, which no caller does**
// (`cmdRevisionMirror` bootstraps at `bootstrapMirror`, and reports a
// bootstrap failure as a WARN precisely because the chain is not usable
// without one). Measured 2026-11-25, two arms differing only in the
// bootstrap: with one, 2 entries delivered and 0 chain-error markers;
// without one, 0 entries and a 403 on the seed. `G-25b-2`.
//
// Why a bootstrap is load-bearing rather than a convenience, which is the
// part worth not rediscovering:
//
//  1. the chain injects `base=$notification.previous_hash`, so step 1
//     returns a DIFF, and a diff legitimately omits leaves unchanged in
//     that window;
//  2. the snapshot trie it carries still BINDS every leaf, so the merge
//     walks bindings its own envelope does not supply;
//  3. under a caller capability, A-67 DRAFT 3 §1
//     (`core/tree/operations.go`, the `capScoped` block) admits such a
//     leaf only if it is already bound at the target at that exact hash —
//     which is what the bootstrap establishes.
//
// The `readable at source_prefix` arm cannot cover it for a MIRROR:
// `source_prefix` is relative, and `checkPathPerm` canonicalizes it
// against the LOCAL peer, while a mirror's data lives in the publisher's
// namespace. See `TestMirrorChain_MissedDeltaIsNotSelfHealing` in
// `entitysdk` for the gap that leaves behind.
func TestInstallRevisionMirrorChain_DeliversIntoPublisherNamespace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	const prefix = "shared/"

	publisher := newMirrorChainPeer(t, ctx, "publisher")
	follower := newMirrorChainPeer(t, ctx, "follower")

	// Both directions: the follower dispatches fetch-diff to the
	// publisher, and the publisher delivers head notifications back.
	if _, err := follower.Connect(ctx, publisher.Addr().String()); err != nil {
		t.Fatalf("follower→publisher connect: %v", err)
	}
	if _, err := publisher.Connect(ctx, follower.Addr().String()); err != nil {
		t.Fatalf("publisher→follower connect: %v", err)
	}

	autoTrue := true
	if _, err := publisher.Revision().ConfigPut(ctx, "mirror-chain", types.RevisionConfigData{
		Prefix:      prefix,
		AutoVersion: &autoTrue,
	}, nil); err != nil {
		t.Fatalf("ConfigPut: %v", err)
	}

	// Seed one entity so the prefix has a revision head, then publish
	// a signed root declaring it — the chain's destination comes from
	// that declaration, so it has to exist before the install.
	if _, err := publisher.Put(prefix+"seed", "test/file", "seed"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	st, err := publisher.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("revision status: %v", err)
	}
	tracker := tree.NewRootTracker(publisher.RawContentStore(), publisher.PeerID(), nil)
	pub := publishedroot.NewPublisher(publisher.RawContentStore(), tracker, prefix, nil,
		publishedroot.WithDebounce(0))
	if err := pub.SetupAuthority(publisher.RawLocationIndex(), publisher.RawPeer().Keypair(),
		publisher.RawPeer().Identity(), false); err != nil {
		t.Fatalf("publisher SetupAuthority: %v", err)
	}
	if _, err := pub.Publish(st.Head); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	sub, err := InstallRevisionMirrorChain(ctx, follower, publisher.PeerID(), prefix)
	if err != nil {
		t.Fatalf("InstallRevisionMirrorChain: %v", err)
	}
	t.Logf("mirror chain installed (sub=%s)", sub.ID())

	// The bootstrap the product always runs, and which the merge's leaf
	// admission needs — see this test's header. Without it every
	// unchanged leaf in the first delta is inadmissible and the chain
	// 403s into its error inbox.
	if _, err := follower.MirrorSinceLastSeen(ctx, publisher.PeerID(), prefix, hash.Hash{}); err != nil {
		t.Fatalf("bootstrap mirror: %v", err)
	}

	// A commit made after the install is what the standing chain is
	// for. Give the subscription a moment to be live first.
	time.Sleep(500 * time.Millisecond)
	if _, err := publisher.Put(prefix+"after-install", "test/file", "post"); err != nil {
		t.Fatalf("post-install put: %v", err)
	}

	// Read the follower's OWN store, never List(): a peer-qualified
	// path names another peer, so a dispatched List routes to the
	// publisher and reports the publisher's own tree — an assertion
	// that is green whether or not anything was mirrored. A mutation
	// check caught exactly that here.
	target := "/" + publisher.PeerID() + "/" + prefix
	deadline := time.Now().Add(20 * time.Second)
	var got []store.LocationEntry
	for time.Now().Before(deadline) {
		got = follower.Store().List(target)
		if len(got) >= 2 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if len(got) < 2 {
		paths := make([]string, 0, len(got))
		for _, e := range got {
			paths = append(paths, e.Path)
		}
		// ⭐ REPORT THE REFUSAL, NOT THE ABSENCE (AP130, D27). The chain
		// fails into `system/runtime/chain-errors/lost/…` markers that
		// nothing watches, so *0 entries* used to be the entire output of
		// a failure whose cause was bound in the follower's own tree the
		// whole time. `DeliveryFailures` is the reader that exists for it.
		for _, e := range follower.RawLocationIndex().List("system/inbox/follow-errors/") {
			if ent, ok := follower.RawContentStore().Get(e.Hash); ok {
				t.Logf("FOLLOW-ERROR %s: type=%s data=%s", e.Path, ent.Type, string(ent.Data))
			} else {
				t.Logf("FOLLOW-ERROR %s: (entity not in store)", e.Path)
			}
		}
		rep := DeliveryFailures(follower.Store())
		var why string
		if !rep.Observable {
			why = "\n  the chain-error subtree could not be read, which is not the same as no failures"
		} else if rep.Total == 0 {
			why = "\n  and NO chain-error marker was bound. ⛔ **That is not evidence the chain did " +
				"not run, and on 2026-11-22 it was actively misleading**: a continuation step " +
				"that sets OnError records NOTHING when its own forward dispatch is refused " +
				"(`ext/continuation/advance.go`: the OnError branch tests the INCOMING " +
				"delivery's status, and the lost-error marker is bound only `if cont.OnError " +
				"== nil`). Both of this chain's steps set OnError, so a 403 from tree:merge " +
				"was invisible in both namespaces.\n" +
				"  To see it: give both peers a `DebugLog` (PeerConfig) and read " +
				"`inbox: advance at …: advanced=true/false` — `advanced=false` is answered as " +
				"200 by the kernel, so it is indistinguishable from success at the delivery " +
				"layer. Then drop the merge step's OnError and the marker appears with the " +
				"refusal in it. Routed to core-go."
		} else {
			why = fmt.Sprintf("\n  %d chain-error marker(s); the most recent:", rep.Total)
			for _, f := range rep.Recent {
				why += fmt.Sprintf("\n    status=%d code=%q target=%s", f.Status, f.Code, f.TargetURI)
			}
		}
		t.Fatalf("mirror at %s holds %d entries %v after 20s, want the seed + the post-install commit%s",
			target, len(got), paths, why)
	}

	// The negative half: nothing landed in the follower's own
	// namespace at the same relative prefix.
	local := follower.Store().List("/" + follower.PeerID() + "/" + prefix)
	if len(local) != 0 {
		t.Errorf("%d entries landed in the FOLLOWER's namespace at %q", len(local), prefix)
	}
	t.Logf("standing chain delivered %d entries to %s; follower's own %q empty",
		len(got), target, prefix)
}

// TestInstallRevisionMirrorChain_RequiresPublishedRoot: without a
// published root there is no signed destination, so the chain refuses
// to install rather than defaulting to somewhere plausible.
func TestInstallRevisionMirrorChain_RequiresPublishedRoot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	publisher := newMirrorChainPeer(t, ctx, "publisher")
	follower := newMirrorChainPeer(t, ctx, "follower")
	if _, err := follower.Connect(ctx, publisher.Addr().String()); err != nil {
		t.Fatalf("connect: %v", err)
	}

	_, err := InstallRevisionMirrorChain(ctx, follower, publisher.PeerID(), "shared/")
	if err == nil {
		t.Fatal("want an error installing a mirror chain against an unpublished peer")
	}
	if entitysdk.CodeOf(err) != "no_published_root" {
		t.Fatalf("code = %q, want no_published_root (err: %v)", entitysdk.CodeOf(err), err)
	}
}

// TestInstallRevisionMirrorChain_WithoutBootstrapRefusesObservably is the
// other half of G-25b-2, and it exists so the finding cannot be
// rediscovered: installing the chain without a bootstrap does not
// half-work and does not fail silently — it refuses, and the refusal is
// readable.
//
// This is the control arm for the test above. The two differ ONLY in the
// bootstrap, so a future change that makes the bootstrap unnecessary turns
// this test red rather than leaving the pair quietly agreeing.
//
// ⚠ It asserts a REFUSAL IS OBSERVABLE, not that refusing is right. The
// observability is new and is core-go's: until their `on_error` build, a
// continuation step that set `OnError` recorded nothing when its own
// forward dispatch was refused, so this same 403 was invisible in both
// namespaces and the only symptom was "the mirror is empty". That is why
// this assertion could not have been written before 2026-11-25.
func TestInstallRevisionMirrorChain_WithoutBootstrapRefusesObservably(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	const prefix = "shared/"

	publisher := newMirrorChainPeer(t, ctx, "publisher")
	follower := newMirrorChainPeer(t, ctx, "follower")
	if _, err := follower.Connect(ctx, publisher.Addr().String()); err != nil {
		t.Fatalf("follower→publisher connect: %v", err)
	}
	if _, err := publisher.Connect(ctx, follower.Addr().String()); err != nil {
		t.Fatalf("publisher→follower connect: %v", err)
	}

	autoTrue := true
	if _, err := publisher.Revision().ConfigPut(ctx, "mirror-chain", types.RevisionConfigData{
		Prefix:      prefix,
		AutoVersion: &autoTrue,
	}, nil); err != nil {
		t.Fatalf("ConfigPut: %v", err)
	}
	if _, err := publisher.Put(prefix+"seed", "test/file", "seed"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	st, err := publisher.Revision().Status(ctx, prefix)
	if err != nil {
		t.Fatalf("revision status: %v", err)
	}
	tracker := tree.NewRootTracker(publisher.RawContentStore(), publisher.PeerID(), nil)
	pub := publishedroot.NewPublisher(publisher.RawContentStore(), tracker, prefix, nil,
		publishedroot.WithDebounce(0))
	if err := pub.SetupAuthority(publisher.RawLocationIndex(), publisher.RawPeer().Keypair(),
		publisher.RawPeer().Identity(), false); err != nil {
		t.Fatalf("publisher SetupAuthority: %v", err)
	}
	if _, err := pub.Publish(st.Head); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	// Install, and deliberately do NOT bootstrap.
	if _, err := InstallRevisionMirrorChain(ctx, follower, publisher.PeerID(), prefix); err != nil {
		t.Fatalf("InstallRevisionMirrorChain: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := publisher.Put(prefix+"after-install", "test/file", "post"); err != nil {
		t.Fatalf("post-install put: %v", err)
	}

	// Wait for the refusal to be recorded, not for a timeout to elapse.
	target := "/" + publisher.PeerID() + "/" + prefix
	deadline := time.Now().Add(25 * time.Second)
	var rep DeliveryFailureReport
	for time.Now().Before(deadline) {
		rep = DeliveryFailures(follower.Store())
		if rep.Total > 0 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	if !rep.Observable {
		t.Fatal("the chain-error subtree could not be read, which is not the same as no failures")
	}
	if rep.Total == 0 {
		t.Fatalf("no chain-error marker after 25s. Either the chain now works without a "+
			"bootstrap — in which case fold this arm into the positive test and delete it — or "+
			"the refusal went silent again, which is the regression this test exists for. "+
			"Mirror at %s holds %d entries.", target, len(follower.Store().List(target)))
	}

	// The refusal has to name WHY, not merely that something failed.
	var found bool
	for _, f := range rep.Recent {
		t.Logf("chain-error: status=%d code=%q target=%s", f.Status, f.Code, f.TargetURI)
		if f.Status == 403 && f.Code == "capability_denied" {
			found = true
		}
	}
	if !found {
		t.Errorf("want a 403 capability_denied among %d marker(s) — the merge's A-67 §1 leaf "+
			"admission refusing an unchanged leaf the diff omitted; got the markers logged above",
			rep.Total)
	}

	// And it genuinely delivered nothing: a partial mirror would be worse
	// than a refusal, because it reads as a working follow.
	if got := follower.Store().List(target); len(got) != 0 {
		t.Errorf("want nothing delivered without a bootstrap, got %d entries at %s", len(got), target)
	}
}
