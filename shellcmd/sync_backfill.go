package shellcmd

// Backfill — the files that were ALREADY in the folder when the sync
// was established.
//
// # The defect this closes
//
// `Sync` subscribes with Events{"created","updated"}. A subscription is
// a future tense: it reports what happens after it exists. So a folder
// that already had files in it transferred NOTHING, because no file in
// it ever "changed" again — and the operator, who had done exactly what
// the product is named after (pick a directory, share it with a peer),
// watched an empty folder and correctly concluded that sync was broken.
//
// `USAGE-SHARE-A-FOLDER.md` disclosed this, in its last section, as
// "history replay ... files already sitting in A's folder arrive when
// they next change, or when A remounts." That is an accurate sentence
// about the implementation and a wrong one about the product: a file
// share whose first act is not to share the files is not a file share.
// A known-limitations entry is not a substitute for the feature, and
// the fact that it was written down is why nobody re-derived it from
// the symptom for a week.
//
// # Why this is not a second implementation of the flow
//
// The rule in AGENTS.md is that the share flow has one implementation
// and renderers are thin over it; the same rule binds this. Backfill
// does NOT re-derive "pull a blob and write a file". It synthesizes the
// notification the subscription engine would have delivered had the
// file changed, and dispatches it at the SAME handler
// (`workbench/blob-resolve:receive`) through `ExecuteWithIncluded`,
// which is the same shape the live delivery arrives in — the changed
// entity presented in HandlerContext.Included.
//
// Everything downstream is therefore shared with the live path by
// construction, not by inspection: the mount lookup, the F9
// already-current short-circuit, the capability-checked cross-peer blob
// closure pull, the `local/files:write` materialization, and the
// deletion branch's absence (a backfill has nothing to delete). If the
// live path is correct, this is; if it regresses, both regress
// together, which is the only kind of sharing worth having here.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
)

// maxBackfillErrors bounds what we carry back to a surface. The count
// is always exact; only the transcript is capped, because a folder that
// fails 4,000 files has one cause and a renderer does not need 4,000
// lines of it to say so.
const maxBackfillErrors = 12

// backfillWalkLimit bounds the remote enumeration. A sync points at
// somebody else's machine, and "how many entries are under this prefix"
// is their answer, not ours — an unbounded walk driven by a remote
// response is a denial of service with our own CPU. Hitting the limit
// is REPORTED, never silently truncated: a partial backfill that claims
// to be complete is the failure mode this whole file exists to fix.
const backfillWalkLimit = 20000

// BackfillResult is what a catch-up pass actually did. Every field is a
// count of an outcome that occurred, so a surface can state the result
// rather than implying one from the absence of an error.
type BackfillResult struct {
	// Scanned is remote entries examined (files only; directory nodes
	// are walked but not counted).
	Scanned int

	// Materialized is files whose bytes were pulled across and written
	// locally by this pass.
	Materialized int

	// AlreadyCurrent is files the local tree already had at the same
	// content hash — the F9 short-circuit. On a re-run this is the
	// number that should be large, and it is the cheap proof that a
	// second pass is idempotent rather than a second transfer.
	AlreadyCurrent int

	// Skipped is entries under the prefix that are not file entities.
	Skipped int

	// Failed is files this pass could not materialize.
	Failed int

	// Errors is a bounded transcript. Len may be < Failed.
	Errors []string

	// Truncated reports that the remote enumeration hit
	// backfillWalkLimit and this result describes a SEGMENT of the
	// folder, not the folder.
	//
	// It no longer means the rest is unreachable — see NextAfter — but
	// it still means this pass did not cover the folder, which is why
	// Complete() keeps reading it.
	Truncated bool

	// ResumedAfter is the cursor this pass STARTED after: the last path
	// the previous pass processed. Empty means it started from the top,
	// which is both the first pass over a folder and the pass after a
	// completed cycle.
	ResumedAfter string

	// NextAfter is where the next pass will resume. Empty means the top,
	// i.e. this pass finished the folder and the cycle wraps.
	//
	// Carried in the RESULT rather than left in the workspace's memory
	// for the reason ReconcileOutcome.Reconciled is: how much of the
	// folder a reading covered is a property of that reading, and a
	// surface that has to recall which pass it was looking at in order to
	// caption the number will eventually caption it wrong.
	NextAfter string

	// Unreachable reports that the remote folder could not be LISTED at
	// all, so this result describes nothing about their folder.
	//
	// It exists because the alternative is the trap this repo already
	// named once about empty registries: `Scanned == 0` has two causes —
	// their folder is empty, and we could not ask — and rendering them
	// identically turns "we do not know" into the confident claim
	// "there is nothing there". The common cause is the grant not
	// having reached us yet, which is a state the operator can fix and
	// will never think to if the surface says the folder is empty.
	Unreachable bool

	// ListError is why the enumeration failed, verbatim.
	ListError string

	// NoOpenConnection reports that this pass was restricted to a
	// connection already open (core -I's `open_connection_only`) and the
	// connection was not there — either before the first read or, and
	// this is the case that only the mark can catch, part way through.
	//
	// ⛔ It is NOT a failure and MUST NOT be counted as one. Nothing was
	// attempted over a link that was not up; the pass stopped. The
	// distinction matters because the mid-pass case was previously
	// *invisible*: the layer underneath simply re-dialled, so a pass
	// documented as non-dialling dialled every offline holder on every
	// interval for months. Turning that into a `Failed` would replace a
	// silent wrong behaviour with a loud wrong number.
	//
	// A pass that recovered some files and then lost the link sets this
	// AND keeps its counts: both are true, and the cursor advances over
	// what was processed, so the next run resumes rather than restarts.
	NoOpenConnection bool
}

// Complete reports whether the pass covered everything it found.
//
// A pass stopped by the absent connection is not complete — it did not
// cover the folder — which is why NoOpenConnection reads here even
// though it is not a failure.
func (r BackfillResult) Complete() bool {
	return r.Failed == 0 && !r.Truncated && !r.Unreachable && !r.NoOpenConnection
}

// Summary is a one-line rendering for a surface that has room for one
// line. It always states the failures, because a summary that reads as
// success while files are missing is the shape of the original bug.
func (r BackfillResult) Summary() string {
	if r.Unreachable {
		// Never "the folder is empty". We did not see the folder.
		return "could not read their folder — " + r.ListError +
			" (usually their grant has not reached this peer yet; the subscription is " +
			"established, so retry with a resync)"
	}
	if r.Scanned == 0 {
		return "no files in the remote folder yet"
	}
	parts := []string{fmt.Sprintf("%d file(s) found", r.Scanned)}
	if r.Materialized > 0 {
		parts = append(parts, fmt.Sprintf("%d transferred", r.Materialized))
	}
	if r.AlreadyCurrent > 0 {
		parts = append(parts, fmt.Sprintf("%d already current", r.AlreadyCurrent))
	}
	if r.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d not a file", r.Skipped))
	}
	if r.Failed > 0 {
		parts = append(parts, fmt.Sprintf("%d FAILED", r.Failed))
	}
	if r.Truncated {
		// Never "this is a PREFIX of the folder" full stop, which is what
		// this said while the walk had no memory: it stated the
		// incompleteness and left an operator to assume the rest was
		// lost. Say where the next pass picks up, because that is the
		// difference between a segment and a ceiling.
		parts = append(parts, fmt.Sprintf(
			"stopped at the %d-entry walk limit — a SEGMENT of the folder; the next pass resumes after %s",
			backfillWalkLimit, trimPeerQualified(r.NextAfter)))
	}
	return strings.Join(parts, ", ")
}

// backfill drives every file already present under the remote's
// sourcePrefix through the live materialization path.
//
// It is deliberately synchronous and deliberately best-effort: a
// failure here does not undo the subscription, because the subscription
// is the durable half and a folder that catches up on the next write is
// strictly better than no relationship at all. The caller reports what
// happened; it does not unwind.
func (ws *ShellWorkspace) backfill(
	remotePeerID, sourcePrefix, targetPrefix, subscriptionID string,
) BackfillResult {
	return ws.backfillContext(context.Background(), remotePeerID, sourcePrefix, targetPrefix, subscriptionID)
}

// backfillContext is backfill carrying the caller's context into every
// remote read it makes — the listing, each entity read, and the byte leg
// dispatched at the local handler.
//
// ⚠ **All three, or none.** A pass marked `open_connection_only` at its
// reads but not at its walk, or at its walk but not at the byte leg, is
// a pass that still dials: the restriction is only as good as the
// read it does not reach. That is not a hypothetical ordering worry — a
// pass is many dispatches, and the one this repo missed for months was
// the one inside the extension rather than the one in the loop.
func (ws *ShellWorkspace) backfillContext(
	ctx context.Context, remotePeerID, sourcePrefix, targetPrefix, subscriptionID string,
) BackfillResult {
	var res BackfillResult
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		res.Failed++
		res.Errors = append(res.Errors, "workspace has no local peer")
		return res
	}
	local := ws.Local.Peer

	// AP11: a dispatched read of a peer-qualified path is a REMOTE
	// read. That is exactly what is wanted here — this must be their
	// current folder, not our cached idea of it — but it is also why
	// every one of these calls can fail for their reasons, and why the
	// error text names the peer.
	// Resume where the last pass stopped. A folder smaller than the walk
	// limit never has a cursor, so this is a no-op for every ordinary
	// folder and the cost is one map read.
	res.ResumedAfter = ws.backfillCursor(remotePeerID, sourcePrefix)

	paths, truncated, listErr := ws.walkRemoteFilesAfter(
		ctx, local, remotePeerID, sourcePrefix, res.ResumedAfter)
	res.Truncated = truncated
	if listErr != nil {
		// The connection this pass was restricted to is not there. Not
		// Unreachable, which an operator reads as "their grant has not
		// arrived, go and fix it": there is nothing to fix, the other
		// machine is simply not connected right now.
		if entitysdk.IsNoOpenConnection(listErr) {
			res.NoOpenConnection = true
			return res
		}
		// The BASE prefix failed, so we learned nothing about their
		// folder. Reported as its own state rather than folded into
		// Failed, because "one file did not transfer" and "we never saw
		// the folder" send an operator to different places.
		res.Unreachable = true
		res.ListError = listErr.Error()
		return res
	}

	// lastProcessed is the cursor's real high-water mark: the last path
	// this pass FINISHED with. It matters only when the pass stops part
	// way — see the cursor's own note below — and for a pass that runs to
	// the end it is the last path either way.
	lastProcessed := ""

	for _, remotePath := range paths {
		res.Scanned++

		// Leg 2 of 3 (see noDialRefusal): the entity read. ⭐ This is the
		// mid-pass case, and the only place it can be seen — the walk
		// succeeded over a link that then went away, so this is a pass
		// that genuinely started and genuinely stopped.
		//
		// Checked BEFORE the dispatch, which is the whole point: a check
		// after it has already paid for the dial it was meant to prevent.
		if entitysdk.IsNoOpenConnection(ws.noDialRefusal(ctx, remotePeerID)) {
			res.NoOpenConnection = true
			break
		}

		ent, found, err := local.GetContext(ctx, remotePath)
		if err != nil {
			// Stop the loop rather than count every remaining file as
			// failed: the cursor below advances over what was processed,
			// so the next run resumes here.
			if entitysdk.IsNoOpenConnection(err) {
				res.NoOpenConnection = true
				break
			}
			res.Failed++
			ws.noteBackfillError(&res, fmt.Sprintf("read %s from %s: %v",
				remotePath, shortPeer(remotePeerID), err))
			lastProcessed = remotePath
			continue
		}
		if !found {
			// Raced with a delete on their side. Not an error: the
			// subscription is live by now and will carry the deletion
			// if it matters.
			res.Skipped++
			lastProcessed = remotePath
			continue
		}

		// Leg 3 of 3 (see noDialRefusal): the byte leg, dispatched at the
		// local handler, which fetches from the holder. Guarded here
		// rather than inside `materializeOne` because this is where the
		// pass's posture is known.
		err = ws.noDialRefusal(ctx, remotePeerID)
		outcome := materializedSkipped
		if err == nil {
			outcome, err = ws.materializeOne(ctx, remotePeerID, remotePath, sourcePrefix, ent, subscriptionID)
		}
		switch {
		case err != nil && entitysdk.IsNoOpenConnection(err):
			// The byte leg's own refusal. Same reading as the read
			// above: the file was found, its bytes were not fetched
			// because there was no link to fetch them over.
			res.NoOpenConnection = true
		case err != nil:
			res.Failed++
			ws.noteBackfillError(&res, fmt.Sprintf("%s: %v", trimPeerQualified(remotePath), err))
		case outcome == materializedAlreadyCurrent:
			res.AlreadyCurrent++
		case outcome == materializedSkipped:
			res.Skipped++
		default:
			res.Materialized++
		}
		if res.NoOpenConnection {
			// The byte leg refused. `break` inside the switch above
			// would have left the switch, not the loop — so the stop
			// is here, where it is a stop.
			break
		}
		lastProcessed = remotePath
	}

	// Advance the cursor over everything this pass PROCESSED — failures
	// included, for the reason backfill_cursor.go states: holding at the
	// first failure turns one unreadable file into a wall the folder
	// never gets past.
	//
	// A pass that was NOT truncated covered the rest of the folder, so
	// the cycle wraps to the top. That wrap is what makes the loop
	// idempotent in the operator-visible sense: run `resync` twice on a
	// folder under the cap and the second reports everything already
	// current, which is this flow's only positive confirmation.
	res.NextAfter = nextBackfillCursor(paths, truncated)
	if res.NoOpenConnection {
		// ⛔ The pass stopped before the end of its own segment, so the
		// walk's last path is NOT where to resume. Advancing to it would
		// skip every file between where the link died and the end of the
		// segment — silently, and permanently, because the cursor is the
		// only record of where to pick up. Resume at what was finished.
		res.NextAfter = lastProcessed
	}
	ws.setBackfillCursor(remotePeerID, sourcePrefix, res.NextAfter)

	sort.Strings(res.Errors)
	return res
}

// walkRemoteFiles enumerates leaf paths under a remote prefix from the
// TOP, descending into subdirectories.
//
// It is `walkRemoteFilesAfter` with no cursor, and it is kept as its own
// name for two readers: callers that genuinely want the whole folder from
// the start, and `TestProbe_BoundedWalkMakesNoProgress`, which is the
// control arm for the resumable walk — it measures that a walk WITHOUT a
// cursor still converges to a fixed incomplete prefix, so the cursor
// cannot pass vacuously.
func (ws *ShellWorkspace) walkRemoteFiles(
	local *entitysdk.AppPeer, remotePeerID, sourcePrefix string,
) ([]string, bool, error) {
	return ws.walkRemoteFilesAfter(context.Background(), local, remotePeerID, sourcePrefix, "")
}

type materializeOutcome int

const (
	materializedWritten materializeOutcome = iota
	materializedAlreadyCurrent
	materializedSkipped
)

// materializeOne synthesizes the delivery the subscription engine would
// have produced for this file and dispatches it at the real handler.
//
// The URI shape is load-bearing and is the handler's own contract:
// `splitPeerIDFromURI` expects `/{sourcePeerID}/{relativePath}` and the
// mount table is keyed on the relative part, so a URI built any other
// way produces a 404 no_mount_for_uri that looks like a routing bug.
func (ws *ShellWorkspace) materializeOne(
	ctx context.Context,
	remotePeerID, remotePath, sourcePrefix string, ent entity.Entity, subscriptionID string,
) (materializeOutcome, error) {
	local := ws.Local.Peer

	entHash := ent.ContentHash
	if entHash.IsZero() {
		return materializedSkipped, fmt.Errorf("remote entity has no content hash")
	}

	relative := trimPeerQualified(remotePath)
	if !strings.HasPrefix(relative, sourcePrefix) {
		return materializedSkipped, fmt.Errorf(
			"remote path %q is not under the synced prefix %q", relative, sourcePrefix)
	}

	notif := types.SubscriptionNotificationData{
		SubscriptionID: subscriptionID,
		Event:          "created",
		URI:            "/" + remotePeerID + "/" + relative,
		Hash:           entHash,
	}
	notifEnt, err := notif.ToEntity()
	if err != nil {
		return materializedSkipped, fmt.Errorf("build notification: %w", err)
	}

	// The context carries this pass's dialing posture into a LOCAL
	// dispatch whose handler reads the holder's bytes itself — the one
	// remote read in a pass that is not visible as one at this layer.
	resp, err := local.Executor().ExecuteWithIncludedContext(
		ctx, workbench.BlobResolvePattern, "receive", notifEnt, nil,
		map[hash.Hash]entity.Entity{entHash: ent},
	)
	if err != nil {
		return materializedSkipped, err
	}
	if resp == nil {
		return materializedSkipped, fmt.Errorf("blob-resolve returned no response")
	}
	if resp.Status >= 400 {
		return materializedSkipped, fmt.Errorf("blob-resolve status %d", resp.Status)
	}

	// The handler reports its own short-circuits in the ack body, and
	// they are the difference between "we transferred this" and "this
	// was already here" — a distinction the operator is specifically
	// trying to see when they run a second pass to check the first one.
	reason, skipped := ackSkipReason(resp)
	if skipped {
		if reason == "already_current" {
			return materializedAlreadyCurrent, nil
		}
		return materializedSkipped, nil
	}
	return materializedWritten, nil
}

// ackSkipReason reads the handler's ack for its skip flag. Best-effort:
// an ack we cannot decode is treated as a successful write, which is
// the direction that over-reports transfers rather than under-reporting
// them — a wrong "transferred" is caught by the next pass showing
// "already current", while a wrong "skipped" hides a real file.
func ackSkipReason(resp *entitysdk.Response) (string, bool) {
	if resp == nil {
		return "", false
	}
	var fields map[string]interface{}
	if err := ecf.Decode(resp.Data, &fields); err != nil || fields == nil {
		return "", false
	}
	if v, ok := fields["skipped"]; !ok || v != true {
		return "", false
	}
	reason, _ := fields["reason"].(string)
	return reason, true
}

func (ws *ShellWorkspace) noteBackfillError(res *BackfillResult, msg string) {
	if len(res.Errors) < maxBackfillErrors {
		res.Errors = append(res.Errors, msg)
	}
}

// trimPeerQualified drops a leading `/{peerID}/` from a store path.
//
// It exists rather than a TrimPrefix at each call site because of AP58:
// entries come back peer-qualified and trimming them with a relative
// prefix silently removes nothing, and the comparison after it then
// gets a confidently wrong answer.
func trimPeerQualified(p string) string {
	if !strings.HasPrefix(p, "/") {
		return p
	}
	rest := p[1:]
	i := strings.Index(rest, "/")
	if i < 0 {
		return rest
	}
	return rest[i+1:]
}

// qualifyTo returns path in `/{peerID}/{relative}` form.
//
// Idempotent: a path already qualified to this peer is returned
// unchanged, so applying it is never wrong. A path qualified to a
// DIFFERENT peer is returned unchanged too — it is not ours to rewrite,
// and silently re-homing it would manufacture a read against a peer the
// listing never named.
func qualifyTo(peerID, path string) string {
	if path == "" || peerID == "" {
		return path
	}
	if strings.HasPrefix(path, "/") {
		return path
	}
	return "/" + peerID + "/" + path
}

func shortPeer(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:12] + "…"
}
