package shellcmd

import "fmt"

// subscription_rearm_note.go — the fourth standing fact a status reading
// carries, beside saturation, history limits and conflicts.
//
// It belongs with those three for their shared property: **the system is
// behaving exactly as designed and the person has silently lost
// something.** A subscription record the engine declined to arm is a mount
// or a folder that has stopped producing, with the record still in the
// tree, the watcher still running and every row reporting healthy. The
// mechanism and why it cannot be repaired from here are in
// `entitysdk/subscription_rearm.go`.
//
// ⚠ **It is a read, so it cannot say the subscription stopped DELIVERING**
// — only that this peer will not arm the record. Armed and delivering are
// different claims and the status surface already keeps them apart
// (`status.go`: inbound authority is never rendered as health).

// noteUnarmedSubscriptions records un-armable subscription records on an
// outcome — the ONE place either entry point does it, so a read and a
// pass cannot drift on a fact neither of them computes differently.
func (ws *ShellWorkspace) noteUnarmedSubscriptions(out *ReconcileOutcome) {
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		return
	}
	dead := ws.Local.Peer.UnarmedSubscriptions()
	out.UnarmedSubscriptions = dead
	for _, s := range dead {
		// The pattern first, because it is what names the thing that went
		// quiet; the remedy named explicitly, because "subscribe again" is
		// not inferable from the sentence above it and the subscriber may
		// not be this peer.
		who := "the subscriber must subscribe again"
		if s.DeliverURI != "" {
			who = "deliveries went to " + s.DeliverURI + "; " + who
		}
		out.Problems = append(out.Problems, fmt.Sprintf(
			"subscription %s on %q will NOT be armed after a restart (%s) — nothing watching "+
				"this pattern fires, and the record stays in the tree looking live: %s",
			s.SubscriptionID, s.Pattern, s.Reason, who))
	}
}
