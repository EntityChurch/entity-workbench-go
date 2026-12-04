package entitysdk_test

import (
	"runtime"
	"strings"
	"testing"

	"entity-workbench-go/entitysdk"
)

// mdns_watcher_lifecycle_test.go — D7's symmetric-state rule at the one
// backend that writes to the store on a timer.
//
// Tier: unit. One peer, created and closed, and a goroutine dump.

// TestClosedPeerLeavesNoMDNSWatcher is `W-25c-4`'s gate, and the defect it
// pins is the cause of a failure we had filed against the KERNEL for two
// sessions.
//
// ⛔ **What was wrong.** `assembleAppPeer` built the mDNS discovery backend
// into a **local variable**, registered it, and dropped the reference.
// `discovery.Backend` does not carry `Close` in the interface and
// `discovery.Handler` has no close at all, so `mdns.Backend.Close` — which
// cancels the watcher and joins it, and is correct — became unreachable the
// moment `assembleAppPeer` returned.
//
// ⭐ **And the watcher is not a passive leak.** It starts at REGISTRATION
// (`SetObserveCallback` starts it when the observe hook is non-nil), so every
// peer built with a `ListenAddr` had one. Each browse cycle runs
// `discovery.Handler.observe` → `writeLocked` → `PeerBinder.Bind` →
// `SqliteLocationIndex.Set` → `database/sql` Exec: **a closed peer's watcher
// keeps opening and closing connections against its own database file.**
//
// The symptom was `shellboot`'s
// `TestHandlerGrantMigration_RestartMigratesTheInstalledGrant` failing
// intermittently at the SECOND bootstrap of one path with
// `503 storage_version_read_failed … database is locked (SQLITE_BUSY)`, and
// it was filed as `W-25c-4` against core-go's shutdown ordering. Both seats
// built the wrong fix, because **this writer was not one the peer knew
// about.** The capture that settled it found 62 live `runWatcher` goroutines
// out of 85, and one of them inside sqlite's `_robust_close` reached from
// `SqliteLocationIndex.Set`.
//
// ⇒ This test exists because the pairing was documented and not enforced —
// the same shape as the subscription engine's `cancelSubEngine`, whose doc
// comment said *"cancelled on AppPeer.Close"* while nothing called it. **A
// named hazard with no gate is a comment.**
func TestClosedPeerLeavesNoMDNSWatcher(t *testing.T) {
	// A ListenAddr is what wires the discovery substrate, and therefore the
	// backend. A peer without one has no watcher to leak, so a fixture that
	// omits it measures nothing — which is why this is stated rather than
	// defaulted.
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{ListenAddr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	if !strings.Contains(goroutineDump(), "discovery/mdns") {
		// Fail rather than skip: if registration stops starting the watcher,
		// this test silently measures nothing and the leak can return
		// unobserved. That is the failure mode of the tripwire this repo
		// replaced on the same day (AP142).
		_ = ap.Close()
		t.Fatal("no mdns watcher goroutine exists after CreatePeer with a ListenAddr, so this " +
			"test cannot observe the leak it exists for — the backend is no longer registered " +
			"at construction, or no longer starts its watcher on registration")
	}

	if err := ap.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// `mdns.Backend.Close` cancels the watcher's context AND waits on its
	// done channel, so by the time Close returns the goroutine is gone.
	// No sleep, no retry: if this needs a grace period, the join is not
	// happening and that is the bug, not flakiness.
	if dump := goroutineDump(); strings.Contains(dump, "discovery/mdns") {
		t.Errorf("an mdns browse watcher is still running after AppPeer.Close.\n"+
			"It writes to the store on every cycle (observe → PeerBinder.Bind → "+
			"SqliteLocationIndex.Set), so a closed peer keeps writing to its own database "+
			"and the next Bootstrap of that path can get SQLITE_BUSY — this is W-25c-4.\n%s",
			mdnsFrames(dump))
	}
}

func goroutineDump() string {
	buf := make([]byte, 1<<20)
	return string(buf[:runtime.Stack(buf, true)])
}

// mdnsFrames keeps only the dump's mdns lines, because a megabyte of
// unrelated stacks in a failure message is how a real finding gets scrolled
// past.
func mdnsFrames(dump string) string {
	var keep []string
	for _, line := range strings.Split(dump, "\n") {
		if strings.Contains(line, "discovery/mdns") {
			keep = append(keep, strings.TrimSpace(line))
		}
	}
	return "  " + strings.Join(keep, "\n  ")
}
