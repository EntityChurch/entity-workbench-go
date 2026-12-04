package entitysdk

import (
	"strings"
	"testing"
	"time"
)

// Tier: integration (TESTING-STRATEGY) — a real peer, the real
// subscription extension, the real minted token. What is faked is only
// the clock's reach: [deliveryTokenTTL] is compressed so the expiry
// happens inside a test's patience.
//
// # What these are for
//
// Every subscription this SDK mints authorizes deliveries for
// [deliveryTokenTTL] and **nothing renews it**. Arch found it and routed
// it as the finding that mattered most in their read of this SDK
// (`ROUTING-2026-11-19-h-entity-workbench-go-every-sdk-subscription-dies-at-24-hours-and-the-spec-never-said-how-long-one-lives`),
// against `SDK-OPERATIONS` §6.1: a watch MUST NOT silently drop. We
// cannot build renewal yet — §5.3's renewal key cannot match a
// per-subscription inbox whose id is new at each restart, and the
// address is arch's to specify — so what is enforced here is the other
// half: **the stop is observable.**
//
// ⚠ These gates do NOT establish that delivery actually ceases at the
// publisher. That is the kernel's capability check on a token whose
// `expires_at` has passed, and it is the kernel's gate. What is ours is
// that this SDK tells its caller, which is the part that was missing.

// withShortDeliveryTTL compresses the delivery token's lifetime for the
// duration of one test. Serial by construction: these tests must not be
// marked parallel, since the var is package-wide.
func withShortDeliveryTTL(t *testing.T, d time.Duration) {
	t.Helper()
	prev := deliveryTokenTTL
	deliveryTokenTTL = d
	t.Cleanup(func() { deliveryTokenTTL = prev })
}

// TestSubscription_DeliveryExpiryIsReadableBeforeItHappens is the arm
// that matters most for a long-running host: the stop is knowable in
// advance, so a surface can say *"this sync stops at 14:02 tomorrow"*
// rather than discovering it afterwards. A zero time here would mean the
// SDK mints an expiring authorization and keeps the expiry to itself.
func TestSubscription_DeliveryExpiryIsReadableBeforeItHappens(t *testing.T) {
	ap, err := CreatePeer(PeerConfig{
		Extensions: ExtensionsConfig{Subscription: &SubscriptionConfig{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ap.Close()

	before := time.Now()
	sub, err := ap.Subscribe("workspace/data/*", SubscribeOpts{})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Close()

	exp := sub.DeliveryExpiresAt()
	if exp.IsZero() {
		t.Fatal("DeliveryExpiresAt is zero — the SDK minted an expiring token and did not say when")
	}
	if !exp.After(before) {
		t.Errorf("DeliveryExpiresAt = %s, which is not after the mint at %s", exp, before)
	}
	if sub.Expired() {
		t.Error("Expired() is true on a subscription just created")
	}

	// The value must be the TOKEN's, not a recomputation. Compressing the
	// TTL after the mint must not move it.
	withShortDeliveryTTL(t, time.Millisecond)
	if got := sub.DeliveryExpiresAt(); !got.Equal(exp) {
		t.Errorf("DeliveryExpiresAt moved after the TTL var changed: %s → %s "+
			"— it is being recomputed rather than carried from the token", exp, got)
	}
}

// TestSubscription_StopIsSignalledNotSilent drives the real expiry. It is
// the falsifier for the whole finding: with the timer removed, this test
// hangs on Done() and times out, which is precisely the silence a
// subscriber gets today after a day.
func TestSubscription_StopIsSignalledNotSilent(t *testing.T) {
	withShortDeliveryTTL(t, 150*time.Millisecond)

	ap, err := CreatePeer(PeerConfig{
		Extensions: ExtensionsConfig{Subscription: &SubscriptionConfig{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ap.Close()

	sub, err := ap.Subscribe("workspace/data/*", SubscribeOpts{})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Close()

	select {
	case <-sub.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done() never fired: the subscription's delivery authorization expired and " +
			"the subscriber was told nothing — SDK-OPERATIONS §6.1")
	}

	if !sub.Expired() {
		t.Error("Done() fired but Expired() is false — a consumer cannot tell an expiry " +
			"from its own Close(), which is the silence in a different shape")
	}

	// ⛔ The event channel must stay OPEN. Closing it would report the
	// stop by making it indistinguishable from a clean shutdown: a
	// `for ev := range sub.Events()` loop would simply end, and the
	// consumer would conclude it had been told to stop.
	select {
	case _, ok := <-sub.Events():
		if !ok {
			t.Error("the event channel was closed on expiry — a ranging consumer reads that " +
				"as a clean shutdown, so the stop is still silent")
		}
	default:
	}

	// And the event log carries it, for a consumer that reads neither.
	found := false
	for _, e := range ap.EventLog().Entries() {
		if strings.Contains(e.Message, "STOPPED") && strings.Contains(e.Message, "expired") {
			found = true
			break
		}
	}
	if !found {
		t.Error("no STOPPED entry in the event log — a host that does not select on Done() " +
			"has no record of why its subscription went quiet")
	}
}

// TestSubscription_CloseIsNotAnExpiry keeps the two reasons apart from
// the other side. Close must wake a Done() waiter — otherwise a consumer
// selecting on it leaks a goroutine forever — while reporting that
// nothing expired.
func TestSubscription_CloseIsNotAnExpiry(t *testing.T) {
	ap, err := CreatePeer(PeerConfig{
		Extensions: ExtensionsConfig{Subscription: &SubscriptionConfig{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ap.Close()

	sub, err := ap.Subscribe("workspace/data/*", SubscribeOpts{})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if err := sub.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	select {
	case <-sub.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("Done() did not fire on Close() — a consumer selecting on it never wakes")
	}
	if sub.Expired() {
		t.Error("Expired() is true after an explicit Close() — the caller's own act is " +
			"being reported as the token running out")
	}
	// Idempotent: Close is documented safe to call more than once, and it
	// now closes a channel.
	if err := sub.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

// TestRawSubscription_CarriesItsDeliveryExpiry covers the form the folder
// sync actually uses. It has no Go channel — deliveries land at a
// continuation — so the time is the only surface there can be, and a
// zero one would leave the sync road unable to report its own lifetime.
func TestRawSubscription_CarriesItsDeliveryExpiry(t *testing.T) {
	ap, err := CreatePeer(PeerConfig{
		Extensions: ExtensionsConfig{Subscription: &SubscriptionConfig{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ap.Close()

	rs, err := ap.SubscribeRawAt(ap.PeerID(), "workspace/data/*",
		"system/inbox", "receive", SubscribeOpts{})
	if err != nil {
		t.Skipf("SubscribeRawAt unavailable in this configuration: %v", err)
	}
	defer func() { _ = rs.Close() }()

	if rs.DeliveryExpiresAt().IsZero() {
		t.Error("RawSubscription.DeliveryExpiresAt is zero — the sync road cannot report " +
			"when its own deliveries stop being authorized")
	}
}
