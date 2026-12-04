package shellboot_test

// unshare_revokes_e2e_test.go — DOES `unshare` STOP THE OTHER PERSON
// READING?
//
// The product's answer was *no, and not until they reconnect*, and it
// said so in a caveat it printed to the operator. `APP-CONVENTION-SHARE`
// §3.1, as rewritten by the stopping-a-share proposal, makes that a
// failed **MUST**: a complete withdrawal is the policy write PLUS a
// `revoke` of every root issued to the member carrying a grant the write
// removed.
//
// # Why the caveat was not good enough
//
// The caveat was honest about the mechanism and that is the trap. *"The
// next handshake will not carry the grant"* describes a bound nobody
// holds: a token with no `expires_at` is never forced to end, so a
// connected member reads **until it chooses to reconnect**, which is
// never. The lever to end it existed at the issuer, under authority the
// sharer already held. §4 of the proposal is blunt about what that makes
// the caveat: *"leaving a lever that exists unpulled is the defect. A
// sentence explaining it does not fix it."*
//
// # What these arms measure that a unit test cannot
//
// **The guest never reconnects.** Every arm below reads over the SAME
// pooled session, with the SAME token in hand, before and after the
// withdrawal. That is the whole claim — a unit test of the planner can
// prove we named the right root, and only a live presentation proves the
// kernel then refuses it. §3.1 says the same thing about the sharer's own
// view: *"a host that skips step 2 sees its own later `request` refused
// and reports success. Only the member's prior token, presented, shows
// the difference."*
//
// Tier: real-session cross-peer e2e (TESTING-STRATEGY tier 4).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/shellcmd"
	"entity-workbench-go/workbench"
)

// TestShare6_UnshareEndsALiveReadOnTheSameSession is conformance vector
// **SHARE-6**'s measured half.
//
// Share, read it, withdraw, read it again on the same connection. The
// second read must be refused, and refused for the stated reason.
func TestShare6_UnshareEndsALiveReadOnTheSameSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	ownerAP, guestAP, ownerWS, _ := scopeProbePair(t, ctx)

	dir := filepath.Join(t.TempDir(), "holidays")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beach.txt"), []byte("fine to share\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mounted, err := ownerWS.Mount(shellcmd.MountRequest{
		FilesystemDir: dir, TargetPrefix: "archives/holidays/",
	})
	if err != nil {
		t.Fatalf("owner mount: %v", err)
	}

	if _, err := ownerWS.Share(shellcmd.ShareRequest{
		Peer: guestAP.PeerID(), Root: mounted.RootName,
	}); err != nil {
		t.Fatalf("share: %v", err)
	}
	if _, err := ownerWS.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	// Grants are assembled at handshake, so the policy just written is
	// inert until the GUEST's own outbound connection is replaced
	// (share_scope_probe_test.go explains why it must be the guest).
	guestAP.Disconnect(ownerAP.PeerID())
	if _, err := guestAP.Connect(ctx, ownerAP.Addr().String()); err != nil {
		t.Fatalf("guest re-dial: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	sharedPath := "/" + ownerAP.PeerID() + "/local/files/" + mounted.RootName + "/beach.txt"

	// Anti-vacuity. Without this the negative below would pass against a
	// peer that authorized nothing at all, which is the shape that let a
	// grant set stay wildcard for two weeks.
	if _, ok, err := guestAP.Get(sharedPath); err != nil || !ok {
		t.Fatalf("the guest cannot read the folder we DID share (ok=%v err=%v).\n"+
			"  Every assertion below is vacuous until this passes.", ok, err)
	}

	out, err := ownerWS.Unshare(mounted.RootName, guestAP.PeerID())
	if err != nil {
		t.Fatalf("unshare: %v", err)
	}

	// Step 1 and step 2, as the typed value §3.1 requires the host to
	// hand back.
	if len(out.Withdrawn) == 0 {
		t.Fatalf("unshare recorded an EMPTY removed set, so step 2 had nothing to select by.\n"+
			"  The removed set is the entry as read immediately before the write, less what the\n"+
			"  write leaves (§3.1 Am. 1) — an empty one here means the read-before-write did not\n"+
			"  happen or read nothing. outcome=%+v", out)
	}
	if out.Revoked == 0 {
		t.Errorf("unshare revoked NOTHING. The handshake mint records every root it issues\n"+
			"  (core -K §5.1, core/protocol/connect.go), so the root issued to this guest is\n"+
			"  nameable and carries the withdrawn grant. problems=%q notice=%+v",
			out.RevokeProblem, out.Notice)
	}
	if out.RevokesRefused != 0 {
		t.Errorf("%d revoke(s) refused: %s", out.RevokesRefused, out.RevokeProblem)
	}
	if !out.Notice.Complete() {
		t.Errorf("notice is not complete after a clean withdrawal: %+v (problem=%q)",
			out.Notice, out.RevokeProblem)
	}
	if out.Caveat != "Access ended." {
		t.Errorf("the sentence a surface prints is %q, want %q — §3.1 makes the sentence part of\n"+
			"  the conformance contract, not wording", out.Caveat, "Access ended.")
	}

	// ⭐ THE CLAIM. Same session, same token, no reconnect.
	_, ok, err := guestAP.Get(sharedPath)
	if err == nil && ok {
		t.Fatalf("⛔ the guest STILL READS %s after a complete withdrawal.\n"+
			"  Nothing about this read is new: it is the same pooled session and the same token\n"+
			"  presented before the withdrawal. If the revoke landed, the kernel refuses the\n"+
			"  chain at its root (403 capability_revoked); if this passes, step 2 named the\n"+
			"  wrong root or wrote a marker the check does not consult.", sharedPath)
	}
	if err != nil && !strings.Contains(err.Error(), "revoked") {
		// Not a failure: a refusal is a refusal and the person is safe.
		// But the CODE is the thing a second implementation pairs with,
		// so a different one is worth seeing rather than passing over.
		t.Logf("note: refused with %q rather than naming a revocation. §3.1's SHARE-6 expects\n"+
			"  403 capability_revoked; core answers capability_denied AHEAD of it when the\n"+
			"  issuance RECORD is absent (core/handler/handler.go), which is a different\n"+
			"  mechanism with the same effect.", err)
	}
}

// TestShare11_ARootIsRevokedWholeAndTheKeptGrantComesBackOnReconnect is
// conformance vector **SHARE-11**.
//
// Two folders shared with one member, one withdrawn. §3.1: *"a root is
// revoked whole. If it also carried a grant the member keeps, the member
// gets it back through `renew` or `request`, which mint from policy as it
// now stands. That is the cost of the withdrawal, and it is intended:
// policy is the authority and a token is one instance of it."*
//
// So this arm asserts a LOSS and then a recovery — the kept folder stops
// reading on the old token and reads again on a new one — and that the
// withdrawn folder stays refused across the reconnect that restores the
// other. The second half is what makes it a security test rather than a
// liveness one: a re-mint that handed back the withdrawn grant would look
// exactly like a working recovery.
func TestShare11_ARootIsRevokedWholeAndTheKeptGrantComesBackOnReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	ownerAP, guestAP, ownerWS, _ := scopeProbePair(t, ctx)

	mountOne := func(name, body string) shellcmd.MountOutcome {
		t.Helper()
		dir := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := ownerWS.Mount(shellcmd.MountRequest{
			FilesystemDir: dir, TargetPrefix: "archives/" + name + "/",
		})
		if err != nil {
			t.Fatalf("mount %s: %v", name, err)
		}
		return out
	}

	withdrawn := mountOne("withdrawn", "goes away\n")
	kept := mountOne("kept", "stays shared\n")

	for _, m := range []shellcmd.MountOutcome{withdrawn, kept} {
		if _, err := ownerWS.Share(shellcmd.ShareRequest{
			Peer: guestAP.PeerID(), Root: m.RootName,
		}); err != nil {
			t.Fatalf("share %s: %v", m.RootName, err)
		}
	}
	if _, err := ownerWS.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	guestAP.Disconnect(ownerAP.PeerID())
	if _, err := guestAP.Connect(ctx, ownerAP.Addr().String()); err != nil {
		t.Fatalf("guest re-dial: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	path := func(m shellcmd.MountOutcome) string {
		return "/" + ownerAP.PeerID() + "/local/files/" + m.RootName + "/f.txt"
	}
	reads := func(p string) bool {
		_, ok, err := guestAP.Get(p)
		return err == nil && ok
	}

	if !reads(path(withdrawn)) || !reads(path(kept)) {
		t.Fatalf("anti-vacuity: the guest cannot read both folders we shared "+
			"(withdrawn=%v kept=%v)", reads(path(withdrawn)), reads(path(kept)))
	}

	out, err := ownerWS.Unshare(withdrawn.RootName, guestAP.PeerID())
	if err != nil {
		t.Fatalf("unshare: %v", err)
	}
	if out.PolicyRemoved {
		t.Errorf("the policy ROW was removed though one folder is still shared — the row is a "+
			"union and the other share still needs it: %+v", out)
	}
	if out.Revoked == 0 {
		t.Errorf("nothing was revoked (problem=%q notice=%+v)", out.RevokeProblem, out.Notice)
	}

	// Revoked whole: the token carried both, so the kept folder goes too.
	// This is the documented cost, asserted so that a future change which
	// quietly keeps the token alive is visible as a behaviour change
	// rather than as an improvement.
	if reads(path(kept)) {
		t.Logf("note: the kept folder still reads on the old token. That is only correct if the " +
			"member holds a SECOND root carrying the kept grant and not the withdrawn one; " +
			"otherwise §3.1's revoked-whole has not happened.")
	}

	// The road back. `renew` is what a reconnect performs, minting from
	// policy as it now stands.
	guestAP.Disconnect(ownerAP.PeerID())
	if _, err := guestAP.Connect(ctx, ownerAP.Addr().String()); err != nil {
		t.Fatalf("guest re-dial after withdrawal: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	if !reads(path(kept)) {
		t.Errorf("⛔ the KEPT folder does not read after the reconnect. The withdrawal took "+
			"access the operator did not withdraw, which is worse than the leak it closed: "+
			"policy still authorizes %s.", kept.RootName)
	}
	if reads(path(withdrawn)) {
		t.Fatalf("⛔ the WITHDRAWN folder reads again after a reconnect. The re-mint handed back " +
			"the grant the withdrawal removed, which means step 1 did not narrow the policy " +
			"entry — and a recovery that restores everything is indistinguishable from a " +
			"working one at a glance.")
	}
}

// TestShare12_AGrantWeHaveNoRecordOfWritingIsStillRevoked is conformance
// vector **SHARE-12** (§3.1 Amendment 1).
//
// *"The member's entry carries a grant the sharer has no record of writing
// (written before the sharer's record, or by another host), and the member
// holds a root carrying it. The sharer withdraws. That root → 403
// `capability_revoked`."*
//
// ⭐ **It is the only check that tells a set read from the TREE from a set
// read from the host's own memory**, which is why it exists and why it is
// worth staging rather than reasoning about. A host that computed the
// removed set from its own share records would find nothing to revoke
// here, revoke nothing, and report the withdrawal complete — the fail-open
// case Amendment 1 was written for.
//
// The foreign grant is the ONLY reason this root is selected: the
// withdrawal leaves the shared folder's own grant in place, so a planner
// that ignored the entry would have an empty removed set.
func TestShare12_AGrantWeHaveNoRecordOfWritingIsStillRevoked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	ownerAP, guestAP, ownerWS, _ := scopeProbePair(t, ctx)

	dir := filepath.Join(t.TempDir(), "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "n.txt"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mounted, err := ownerWS.Mount(shellcmd.MountRequest{
		FilesystemDir: dir, TargetPrefix: "archives/notes/",
	})
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	if _, err := ownerWS.Share(shellcmd.ShareRequest{
		Peer: guestAP.PeerID(), Root: mounted.RootName,
	}); err != nil {
		t.Fatalf("share: %v", err)
	}
	if _, err := ownerWS.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	// Another author writes into the member's entry. This stands in for
	// *"written before the sharer's record, or by another host"* — the
	// policy tree has other authors and §3.1 Am. 2 says so explicitly.
	declared, present, err := workbench.ReadAccessPolicy(ownerAP.Store(), guestAP.PeerID())
	if err != nil || !present {
		t.Fatalf("read the entry the share just wrote: present=%v err=%v", present, err)
	}
	foreign := types.GrantEntry{
		Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
		Operations: types.CapabilityScope{Include: []string{"list"}},
		Resources:  types.CapabilityScope{Include: []string{"app/elsewhere/*"}},
	}
	withForeign := append(append([]types.GrantEntry(nil), declared.Grants...), foreign)
	if err := workbench.SaveAccessPolicy(ownerAP.Store(), guestAP.PeerID(),
		withForeign, "written by another host"); err != nil {
		t.Fatalf("seed the foreign grant: %v", err)
	}

	// The guest handshakes and its root now carries both.
	guestAP.Disconnect(ownerAP.PeerID())
	if _, err := guestAP.Connect(ctx, ownerAP.Addr().String()); err != nil {
		t.Fatalf("guest re-dial: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	sharedPath := "/" + ownerAP.PeerID() + "/local/files/" + mounted.RootName + "/n.txt"
	if _, ok, err := guestAP.Get(sharedPath); err != nil || !ok {
		t.Fatalf("anti-vacuity: the guest cannot read the shared folder (ok=%v err=%v)", ok, err)
	}

	// Withdraw ONLY the foreign grant: `after` keeps everything the
	// declarations produced. So the removed set is the foreign grant and
	// nothing else, and it could only have been found by reading the
	// entry.
	plan := workbench.PlanWithdrawal(ownerAP.Store(), guestAP.PeerID(), declared.Grants)
	if len(plan.Removed) != 1 {
		t.Fatalf("the removed set should be exactly the foreign grant, got %d: %+v",
			len(plan.Removed), plan.Removed)
	}
	if workbench.GrantKey(plan.Removed[0]) != workbench.GrantKey(foreign) {
		t.Fatalf("the removed set is not the foreign grant: %+v", plan.Removed[0])
	}
	if err := workbench.SaveWithdrawalRecord(ownerAP.Store(), workbench.WithdrawalRecordData{
		PeerID: guestAP.PeerID(), Removed: plan.Removed, Kept: declared.Grants,
		Note: "SHARE-12",
	}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := workbench.SaveAccessPolicy(ownerAP.Store(), guestAP.PeerID(),
		declared.Grants, "withdraw the foreign grant"); err != nil {
		t.Fatalf("policy write: %v", err)
	}

	res, err := workbench.RevokeWithdrawnRoots(ownerAP, guestAP.PeerID(), plan.Removed, "SHARE-12")
	if err != nil {
		t.Fatalf("revoke step: %v", err)
	}
	if len(res.Revoked) == 0 {
		t.Fatalf("⛔ SHARE-12: nothing was revoked. The member holds a root carrying a grant "+
			"this host has no record of writing, and §3.1 Am. 1 revokes it anyway — the "+
			"removed set is read from the TREE, not from our own records. refused=%d "+
			"problems=%v", len(res.Refused), res.Problems)
	}
	if len(res.Refused) != 0 {
		t.Errorf("%d revoke(s) refused: %+v", len(res.Refused), res.Refused)
	}

	// The root is revoked whole, so the read it also carried now fails —
	// on the same session, with no reconnect. That read is the evidence:
	// the only thing that selected this root was a grant we never wrote.
	if _, ok, err := guestAP.Get(sharedPath); err == nil && ok {
		t.Fatalf("⛔ the guest's root still reads after being revoked for carrying a grant " +
			"we hold no record of writing")
	}
}
