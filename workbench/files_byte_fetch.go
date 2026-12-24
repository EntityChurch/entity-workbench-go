package workbench

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// files_byte_fetch.go — **F-14's second leg.** A pull converges a folder's
// records; this is what puts the files' bytes on this device.
//
// # Why this is a separate road and not part of the pull
//
// `PROPOSAL-APP-CONVENTION-FILES` F-14 is a `[MUST]` and its shape is the
// reason [FilesFolderPull] has no field that says *the folder is here*: a
// pull converges **which files exist, at which paths, naming which content
// hashes**, and a content hash is not its bytes. Until this leg runs, every
// file in a pulled folder is *listed, with no bytes* — F-6's kind 2 — and
// F-14 fixes the words for that state: **not available until the holder is
// reachable**, never *missing*, *empty* or *deleted*.
//
// Before 2026-11-25 this leg existed only inside two-peer tests, which drove
// `ContentClient.FetchBlobClosure` by hand. So the road was measured and no
// person could reach it: `folder pull` converged the records and stopped.
// ⭐ **A leg exercised only by a test is a leg the product does not have**,
// and the grant entry that authorizes it read as covered the whole time.
//
// # The road, and the one that was withdrawn under us
//
// **A folder's bytes are read THROUGH THE FOLDER** — FILES Amendment 5
// `A5-1`: `app/files` `get-request`, resource = **the file's own path**,
// admitted under the read grant on that path. [FilesGetRequest] is our side
// of it; this file is the client, and the two meet in
// `files_byte_fetch_twopeer_test.go`.
//
// ⛔ The road this replaces was `system/content` `get` on a per-folder
// namespace, and it was ours — built in Amendment 4's gap, named one way
// here and another way at `entity-browser-rust`, so a folder shared from one
// host could not be read by the other. A5-1 withdrew it: *a namespace is
// storage, and storage decides nothing.* `filesplane.ContentNamespace`
// survives as where [WriteFilesFile] puts the bytes and appears in no grant.
//
// # What the holder's refusals look like from here, and why two of them are
// one branch
//
// A5-1 item 2 is the part a client must not improve on: a hash that is
// **inadmissible** — not this record's blob, not one of its chunks — is
// answered **exactly as a hash the holder does not have**, in `missing`, and
// the request is not an error. That is core `-L` L2, and its whole purpose is
// that the refusal is not an oracle for what the holder's store contains. So
// [FolderBytesNotHeldThere] covers both, deliberately, and this file does not
// try to tell them apart — a client that reported *"the holder refused this"*
// differently from *"the holder does not have this"* would rebuild the oracle
// on the reading side.
//
// ⚠ **And A5-1 serves what the folder holds NOW.** A version the folder has
// moved past is not reachable at the path; those bytes are the versions
// grant's, through `fetch-entities` (H-3). Nothing here falls back to that
// road, because a fallback would quietly turn *this file changed under us*
// into a successful fetch of bytes nobody asked for.

// Per-file outcomes of the byte leg. Each is a thing that was true, and the
// set is closed: a surface switches on these and never on an error string.
const (
	// FolderBytesHeld — the blob and every chunk it commits to were already
	// in this peer's content store. The common case on a second pull, and the
	// reason this leg is cheap to run every time.
	FolderBytesHeld = "held"
	// FolderBytesFetched — the closure was retrieved from the holder and
	// every entity verified against the hash we asked for.
	FolderBytesFetched = "fetched"
	// FolderBytesNotHeldThere — the holder answered our hashes in `missing`.
	// **Covers inadmissible and not-held as one state, per A5-1 item 2.**
	FolderBytesNotHeldThere = "not_held_there"
	// FolderBytesUnavailable — the holder could not be reached, or refused
	// the call (403 at dispatch, 404 at the path, a transport failure). The
	// file's bytes are not here and this peer cannot say why from its own
	// store, which is exactly F-14's *not available until the holder is
	// reachable*.
	FolderBytesUnavailable = "unavailable"
	// FolderBytesNotAFile — an entity is bound at the path and it is not an
	// `app/files/file`. F-8: it is *not a record of this convention*, never
	// an empty or zero-valued one, so it is reported and skipped rather than
	// decoded.
	FolderBytesNotAFile = "not_a_file"
	// FolderBytesTooLarge — the holder serves this file and one of its
	// entities is larger by itself than this connection's frame budget (D-5).
	//
	// ⭐ **Its own status because it is the one failure that must NOT be
	// retried, and the one that is not the holder's fault or ours.** A
	// `too_large` hash is terminal *on this connection* and may be fetchable
	// on another, so a sweep that is the retry (A10-1) asks for it on every
	// run forever unless this state exists — which is the defect D-5 was
	// added to DRAFT 2 to fix, from an implementation's review.
	FolderBytesTooLarge = "too_large"
)

// DefaultFolderByteFileTimeout bounds ONE file's byte leg when a caller names
// no bound of its own.
//
// ⭐ **A10-1 requires a bound and makes it the HOST's: a fetch that does not
// complete *"within a bound the host sets"* is a failure for that file.** Ours
// used to be the dispatch's own timeout plus [mountByteRoadMaxRounds] — a
// bound on round COUNT, which says nothing about elapsed time, so a holder
// that accepted the call and never answered held the whole sweep for as long
// as the transport allowed. `entity-browser-rust` found the same shape in
// their loop (their `-26-a` ①: a wedged fetch costs the folder a ten-minute
// give-up and the next run starts at the same file), and `FILES-ONE-FILE-HANGS`
// is the check both hosts answer.
//
// ⚠ **Two minutes is generous on purpose, because cutting a file short is
// nearly free and cutting it short WRONGLY is not.** Every chunk that arrived
// is already in the content store, so the next run resumes from there
// ([localBlobClosure] is what makes that true) — a deadline costs the round in
// flight and never the transfer. The number is therefore set to be
// uninteresting for a large file on a slow link and still well inside the
// follower's own ceiling (`folderFollowBand`'s 10 minutes), so a hung file
// cannot starve the next scheduled run.
const DefaultFolderByteFileTimeout = 2 * time.Minute

// FolderBytesOptions carries the one thing that is not derivable, for the
// same reason [FilesFolderPullOptions] does.
type FolderBytesOptions struct {
	// RemoteFolderID is the folder's id **on the holder**, when it differs
	// from ours — which it does by construction in the two-people case, where
	// F-7 makes accepting a share the act of placing it under a new id.
	// Empty means the same id.
	RemoteFolderID string

	// PerFileTimeout bounds one file's byte leg. Zero means
	// [DefaultFolderByteFileTimeout]; it is a field rather than only a
	// constant because A10-1 makes the number the host's, and a host driving
	// this from a surface with its own deadline has to be able to say so.
	PerFileTimeout time.Duration
}

// FolderFileBytes is one file's outcome.
type FolderFileBytes struct {
	// Rel is the path relative to the folder — the name a person sees.
	Rel string
	// Path is the local tree path the record is bound at.
	Path string
	// Status is one of the FolderBytes* constants.
	Status string
	// Content is the blob hash the record names, zero when the record did
	// not decode.
	Content hash.Hash
	// Size is the record's own size field, so a surface can say how much is
	// not here without holding any of it.
	Size uint64
	// Rounds is how many `get-request` calls this file took — 0 when it was
	// already held. Chunk drains are frame-budgeted, so this is the
	// observability that distinguishes *slow* from *stuck*.
	Rounds int
	// Reason says what happened, for every status except Held and Fetched.
	// **Never a bare flag**: the three failing statuses are each reachable
	// for several distinct reasons and a surface that cannot name them sends
	// a person to the logs.
	Reason string
}

// FolderBytes is what one run of the byte leg did.
//
// ⚠ It reports per file and it deliberately has **no** `Complete bool`.
// F-14's MUST NOT is about the sentence a host says, and a single boolean is
// how *the folder is on this device* gets written by accident. Ask
// [FolderBytes.Pending] instead, which answers the question a person has.
type FolderBytes struct {
	FolderID       string
	RemotePeer     string
	RemoteFolderID string

	// Files is one entry per path under the folder's prefix, in path order.
	// The `.folder` record is not a file and is not here.
	Files []FolderFileBytes

	// Held, Fetched, NotHeldThere, Unavailable, NotAFile and TooLarge count
	// Files by status — the accounting a surface shows without walking the
	// slice.
	Held, Fetched, NotHeldThere, Unavailable, NotAFile, TooLarge int

	// BytesFetched is the summed record size of the files this run brought
	// here. Reported from the records rather than measured off the wire,
	// which is what a person means by *how much arrived*.
	BytesFetched uint64
}

// RealFiles counts the entries that are records of this convention — [Files] less
// the ones F-8 made us refuse.
//
// ⛔ **It exists because `len(Files)` is the wrong denominator and said so out
// loud.** `Summary` divided by `len(b.Files)` and a folder holding **one
// foreign record and no files** therefore reported *"all 1 file(s) were already
// on this device"* — found by the increment-3 mount spike, where a mounted
// file arrives as a `local/files/file` and is correctly refused. That sentence
// is the exact class F-14 forbids: it claims the folder is here, about a folder
// with nothing in it this plane can read.
func (b FolderBytes) RealFiles() int { return len(b.Files) - b.NotAFile }

// Pending is how many files still have no bytes on this device.
//
// ⚠ **`TooLarge` is counted here and is NOT retryable on this connection.**
// The two facts are separate on purpose: the bytes are not here (so it is
// pending, and F-14's sentence applies), and asking again on this connection
// cannot change that (so [FolderBytes.Retryable] excludes it). A follower's
// cadence keys on Retryable, because a folder whose only gap is a too-large
// file is **settled**, not busy — treating it as busy is a loop that never
// backs off and never succeeds.
func (b FolderBytes) Pending() int { return b.NotHeldThere + b.Unavailable + b.TooLarge }

// Retryable is how many files another run on this connection could still
// bring. See [FolderBytes.Pending] for why the two differ.
func (b FolderBytes) Retryable() int { return b.NotHeldThere + b.Unavailable }

// Summary is the one line a surface may say, phrased to keep F-14's MUST
// NOT: it never calls a file whose bytes are elsewhere *missing*, and it
// never claims the folder is here unless every file's bytes are.
func (b FolderBytes) Summary() string {
	n := b.RealFiles()
	var head string
	switch {
	case len(b.Files) == 0:
		return "no files in this folder yet — nothing to fetch"
	case n == 0:
		// Nothing here is a record of this convention, so there is no honest
		// sentence about files at all — only about what is actually bound.
		return fmt.Sprintf("nothing under this folder is an %s record, so there are no file "+
			"bytes to fetch (%d other entit%s bound under the prefix)",
			filesplane.FileType, b.NotAFile, plural(b.NotAFile, "y is", "ies are"))
	case b.Pending() == 0 && b.Fetched == 0:
		head = fmt.Sprintf("all %d file(s) were already on this device", n)
	case b.Pending() == 0:
		head = fmt.Sprintf("fetched %d of %d file(s); every file in this folder is now on this device",
			b.Fetched, n)
	default:
		head = fmt.Sprintf("fetched %d of %d file(s); %d not available until %s is reachable",
			b.Fetched, n, b.Retryable(), b.RemotePeer)
	}
	if b.TooLarge > 0 {
		// D-5's own sentence, and never F-14's. *Not available until the
		// holder is reachable* is false here — the holder is reachable and
		// serving; this connection cannot carry the file. A person told the
		// first sentence waits for something that has already happened.
		head += fmt.Sprintf("; %d file(s) too large to fetch over this connection",
			b.TooLarge)
	}
	if b.NotAFile > 0 {
		// Never folded into the file count: F-8 makes a foreign record *not a
		// record of this convention*, and counting it as a file in either
		// column is how it becomes invisible.
		head += fmt.Sprintf(" (and %d entit%s bound under the prefix that %s not %s records)",
			b.NotAFile, plural(b.NotAFile, "y", "ies"), plural(b.NotAFile, "is", "are"),
			filesplane.FileType)
	}
	return head
}

// plural picks between two spellings, because a count of one in a sentence
// about somebody's files is the common case and "1 entities" reads as a bug.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// FetchFolderBytes runs F-14's second leg for one folder: for every
// `app/files/file` under `files/{folderID}/`, make sure the blob it names and
// every chunk that blob commits to are in this peer's content store, fetching
// what is absent from the holder through `app/files` `get-request`.
//
// It is **idempotent and cheap to re-run**: a file whose closure is already
// complete costs one local store walk and no dispatch. That is what lets a
// caller run it after every pull without asking whether it is needed, and it
// is why [FolderBytesHeld] is a reported status rather than a silent skip.
//
// An unreachable holder is not an error return. One file's failure must not
// abandon the rest — the common shape of a partial folder is *most files
// arrived* — so every outcome lands in the result and the error return is
// reserved for *this call could not be made at all*.
func FetchFolderBytes(
	ctx context.Context,
	ap *entitysdk.AppPeer,
	folderID, remotePeer string,
	opts FolderBytesOptions,
) (FolderBytes, error) {
	if ap == nil {
		return FolderBytes{}, fmt.Errorf("FetchFolderBytes: nil peer")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return FolderBytes{}, err
	}
	remoteID := folderID
	if opts.RemoteFolderID != "" {
		if err := filesplane.ValidateFolderID(opts.RemoteFolderID); err != nil {
			return FolderBytes{}, fmt.Errorf("remote folder id: %w", err)
		}
		remoteID = opts.RemoteFolderID
	}
	if strings.TrimSpace(remotePeer) == "" {
		return FolderBytes{}, fmt.Errorf("FetchFolderBytes: no holder named")
	}
	st := ap.Store()
	if st == nil {
		return FolderBytes{}, fmt.Errorf("FetchFolderBytes: nil store")
	}
	cs := st.ContentStore()
	if cs == nil {
		return FolderBytes{}, fmt.Errorf("FetchFolderBytes: nil content store")
	}

	out := FolderBytes{FolderID: folderID, RemotePeer: remotePeer, RemoteFolderID: remoteID}

	// The handler URI names WHO we ask; the resource names WHAT about —
	// readCounterpartRule's idiom, one layer up, because this one carries
	// params and needs the response's Included map.
	holder := "entity://" + remotePeer + "/" + FilesHandlerPattern

	// ⭐ **A10-1's two bounds, and they are different in KIND — which is the
	// part that took a review at two hosts to see.** A per-file deadline
	// bounds one file and the run carries on past it
	// (`FILES-ONE-FILE-HANGS`: every other kept file arrives on the same run,
	// and the hung one arrives on a later run once the holder answers). An
	// unreachable holder ends the leg toward that holder **for the whole run**
	// (A10-1's SHOULD). Collapsing the two either way is a defect:
	//
	//   - one bound for the run, and a single hung file takes the folder's
	//     other files with it;
	//   - no leg-level stop, and a holder that is switched off costs every
	//     remaining file its own full deadline — `n × perFile` of a person's
	//     time to learn one fact that was known at the first file.
	perFile := opts.PerFileTimeout
	if perFile <= 0 {
		perFile = DefaultFolderByteFileTimeout
	}
	// legEnded is empty while the leg is live, and otherwise the reason every
	// remaining file is reported unavailable without being asked for.
	// noAnswers counts consecutive files the holder said nothing about.
	legEnded := ""
	noAnswers := 0

	for _, f := range folderFilePaths(st, folderID) {
		rec := FolderFileBytes{Rel: f.rel, Path: f.path}
		ent, ok := st.Get(f.path)
		if !ok {
			// Listed a moment ago and gone now. Not an error and not a file:
			// a concurrent delete is the ordinary cause.
			continue
		}
		// ⛔ **Read the BINDING, which since FILES Amendment 14 may be a
		// bundle entry.** This called `filesplane.FileDataFromEntity`
		// and so answered *not a file* for every file of a MOUNTED
		// folder — the bytes were on the device and the leg reported
		// there were none to fetch, which is the sentence F-14 forbids,
		// said about every file at once.
		//
		// The gate is the `files/` plane's own ([IsFilesPlaneFileType]),
		// not the broad bound-record one: a `local/files/file` under this
		// prefix would be the machine plane's record on the person's
		// plane (§4.2a) and decoding it here would hide that, not fix it.
		if !IsFilesPlaneFileType(ent.Type) {
			rec.Status = FolderBytesNotAFile
			rec.Reason = fmt.Sprintf("%s is bound at this path, not a %s", ent.Type, FilesPlaneFileTypes)
			out.NotAFile++
			out.Files = append(out.Files, rec)
			continue
		}
		fd, ok := BoundFileRecord(ent)
		if !ok {
			rec.Status = FolderBytesNotAFile
			rec.Reason = fmt.Sprintf("a %s is bound at this path and does not decode", ent.Type)
			out.NotAFile++
			out.Files = append(out.Files, rec)
			continue
		}
		rec.Content, rec.Size = fd.Content, fd.Size
		// An Amendment 14 entry carries no size (§2); the blob it names
		// is where the size is, and this leg holds the content store
		// already. A record that declares its own size keeps it — that
		// one is F-2's and is held to the blob elsewhere.
		if rec.Size == 0 {
			if total, present, sizeErr := BlobTotalSize(cs, fd.Content); sizeErr == nil && present {
				rec.Size = total
			}
		}

		if _, complete := localBlobClosure(cs, fd.Content); complete {
			rec.Status = FolderBytesHeld
			out.Held++
			out.Files = append(out.Files, rec)
			continue
		}

		// ⚠ **The leg-ended check sits AFTER the local-closure check above, not
		// before it.** A file already complete here is `held` whether or not
		// the holder is reachable — it costs no dispatch and saying
		// *unavailable* about bytes that are on this device is the exact
		// sentence F-14 forbids. And a skipped file is still **reported**,
		// because [FolderBytes.Pending] is what a surface's sentence is built
		// from and a file left out of Files is a file nobody says anything
		// about.
		if legEnded != "" {
			rec.Status = FolderBytesUnavailable
			rec.Reason = legEnded
			out.Unavailable++
			out.Files = append(out.Files, rec)
			continue
		}

		fileCtx, cancelFile := context.WithTimeout(ctx, perFile)
		rounds, err := fetchFolderFileClosure(fileCtx, ap, cs, holder,
			filesplane.ContentPrefix(remoteID)+f.rel, fd.Content)
		// ⛔ **Asked BEFORE the cancel, and the order is load-bearing.** After
		// `cancelFile()` the context's error is `context.Canceled` for every
		// file, timed out or not — so reading it afterwards classified *every*
		// failure as our own deadline. Caught by
		// `TestFetchFolderBytes_AHashTheHolderCannotServeIsNotAFault`, which
		// asserts the `missing` answer is `not_held_there` and not a fault: the
		// arm that was already here for A5-1 item 2 is what found a bug in the
		// bound added for A10-1.
		fileDeadlineHit := fileCtx.Err() != nil
		cancelFile()
		rec.Rounds = rounds
		switch {
		case err == nil:
			rec.Status = FolderBytesFetched
			out.Fetched++
			out.BytesFetched += fd.Size
			noAnswers = 0
		case ctx.Err() != nil:
			// The RUN is over — the follower stopping, or the caller's own
			// deadline — which is neither this file's fault nor the holder's.
			// It ends the leg for the obvious reason: there is no run left to
			// ask anything in.
			rec.Status = FolderBytesUnavailable
			rec.Reason = fmt.Sprintf("the run ended before %s was fetched: %v", f.rel, ctx.Err())
			out.Unavailable++
			legEnded = fmt.Sprintf("the run ended during the byte leg toward %s: %v",
				remotePeer, ctx.Err())
		case fileDeadlineHit, isNoAnswer(err):
			// ⭐ **One branch for both, because the holder said nothing either
			// way** — our bound expired, or the dispatch did not complete. The
			// file is `unavailable` and therefore RETRYABLE: A10-1 asks again
			// on a later run with no further write, and the chunks that did
			// arrive are already stored, so the next run resumes rather than
			// restarts.
			rec.Status = FolderBytesUnavailable
			if fileDeadlineHit {
				rec.Reason = fmt.Sprintf(
					"%s did not answer for %s within %s (%d round(s) made); what arrived is kept "+
						"and the next run resumes from it", remotePeer, f.rel, perFile, rounds)
			} else {
				rec.Reason = err.Error()
			}
			out.Unavailable++
			// A10-1's SHOULD, taken on a RUN of no-answers rather than on one
			// — see [folderByteLegNoAnswerBudget] for why the number is two
			// and why this is evidence rather than a diagnosis.
			noAnswers++
			if noAnswers >= folderByteLegNoAnswerBudget {
				legEnded = fmt.Sprintf(
					"the byte leg toward %s ended for this run after %d file(s) in a row produced "+
						"no answer (the last was %s): A10-1 ends a leg toward a holder that is not "+
						"answering rather than spending every remaining file's bound on it",
					remotePeer, noAnswers, f.rel)
			}
		case isTooLarge(err):
			rec.Status = FolderBytesTooLarge
			rec.Reason = err.Error()
			out.TooLarge++
			noAnswers = 0
		case isNotHeldThere(err):
			rec.Status = FolderBytesNotHeldThere
			rec.Reason = err.Error()
			out.NotHeldThere++
			noAnswers = 0
		default:
			// The holder refused this path — a `403` at dispatch, a `404` at
			// the path, or any other status it chose to answer with. An
			// answer, so it resets the leg's evidence: a scoped grant that
			// covers some of a folder's files and not others is ordinary, and
			// it says nothing about whether the holder is there.
			rec.Status = FolderBytesUnavailable
			rec.Reason = err.Error()
			out.Unavailable++
			noAnswers = 0
		}
		out.Files = append(out.Files, rec)
	}
	return out, nil
}

// notHeldThereError marks the one outcome a caller must not read as a fault:
// the holder answered, and answered that it has nothing admissible for us.
type notHeldThereError struct{ msg string }

func (e *notHeldThereError) Error() string { return e.msg }

func isNotHeldThere(err error) bool {
	_, ok := err.(*notHeldThereError)
	return ok
}

// tooLargeError marks D-5's outcome: the holder serves this file and one of
// its entities cannot be carried on this connection. Terminal here, and
// **not** a fault of either side.
type tooLargeError struct{ msg string }

func (e *tooLargeError) Error() string { return e.msg }

func isTooLarge(err error) bool {
	_, ok := err.(*tooLargeError)
	return ok
}

// noAnswerError marks a call that produced **no answer from the holder** —
// the dispatch could not be made, or was cut off in flight.
//
// ⛔ **It is NOT *the holder is unreachable*, and the difference is the one
// thing this road cannot measure.** A10-1 asks for two different behaviours in
// two situations that arrive here identically:
//
//   - the holder is gone (closed, unrouteable) — end the leg for this run;
//   - the holder is up and never answers ONE file's `get-request` — carry on,
//     because `FILES-ONE-FILE-HANGS` requires every other kept file to arrive
//     on the same run.
//
// Both reach us as `500 dispatch_failed` from `entitysdk`, and both demote the
// peer's recorded liveness to `suspect` at the kernel (an outbound transport
// error does, whatever caused it), so **neither the error nor
// `PeerLivenessOf` separates them.** Measured, not assumed: that is why this
// type says *no answer* and the leg-level decision is taken on a RUN of them
// (see `folderByteLegNoAnswerBudget`) rather than on one.
//
// ⚠ **A `>= 400` answer is deliberately not this.** A `403` at dispatch and a
// `404` at the path are the holder *answering* — about our grant, or about
// that one path — and both can be true of one file while every other file in
// the folder is served. Treating a refusal as *no answer* would end the leg on
// the first file a scoped grant does not cover, which is the ordinary case
// when two people share one folder out of several.
type noAnswerError struct{ msg string }

func (e *noAnswerError) Error() string { return e.msg }

func isNoAnswer(err error) bool {
	_, ok := err.(*noAnswerError)
	return ok
}

// holderAnswered reports whether an executor error carries the holder's own
// answer. `dispatch_failed` and `remote_unavailable` are this peer's report
// that it could not complete a call; every other SDK status is something a
// responder said.
func holderAnswered(err error) bool {
	switch entitysdk.CodeOf(err) {
	case "dispatch_failed", "remote_unavailable":
		return false
	}
	// A plain, non-SDK error never came from a responder either.
	return entitysdk.StatusOf(err) != 0
}

// folderByteLegNoAnswerBudget is how many files in a row may produce no answer
// before the leg toward this holder ends for the run.
//
// ⭐ **Two, and the number is the whole design.** A10-1's SHOULD (*a holder
// found unreachable ends the byte leg toward it for this run*) and its
// `FILES-ONE-FILE-HANGS` check (*every other kept file arrives on the same
// run*) point opposite ways on an error we cannot attribute — see
// [noAnswerError]. One would fail the check the moment the hung file sorts
// first; `n` is the cost A10-1's SHOULD exists to avoid. **Two discharges both
// in the case each was written for**: a single wedged file costs its own bound
// and the folder's other files still arrive, while a holder that has gone away
// costs two files' bounds instead of every file's.
//
// ⚠ **It is a heuristic and is written down as one.** *A run of no-answers* is
// not a diagnosis of unreachability; it is the strongest evidence this layer
// can obtain. Any answer at all — bytes, `missing`, `too_large`, or a refusal
// — resets it, because any answer proves the holder is there.
const folderByteLegNoAnswerBudget = 2

// fetchFolderFileClosure brings one file's blob and every chunk it commits to
// into cs, and returns how many `get-request` rounds it took.
//
// Two phases, because the holder's first answer carries most of the work:
// [FilesGetRequest] serves a blob **with the chunks it lists inline** (§4.3),
// so a small file is one round. The drain exists for the case that answer is
// frame-budgeted, and for a blob that was already here without its chunks —
// the half-fetched state [localBlobClosure] refuses to call complete.
func fetchFolderFileClosure(
	ctx context.Context,
	ap *entitysdk.AppPeer,
	cs store.ContentStore,
	holderURI, remotePath string,
	blobHash hash.Hash,
) (int, error) {
	rounds := 0
	// ⚠ **`Has`, not `Get`** — A10-1's SHOULD (presence by hash, never by
	// reading bytes) and **the third site of AP139's defect**, found by
	// grepping the class rather than by a test. The two sites fixed on
	// 2026-11-26 were the expensive ones (a chunk loop per file); this one
	// reads a single small blob entity and throws it away, so it was cheap and
	// invisible — which is exactly why the fix needed a check and not a second
	// careful reading. [TestNoContentStoreGetDecidesPresence] is that check.
	if !cs.Has(blobHash) {
		placed, _, included, answer, err := folderGetRequest(
			ctx, ap, cs, holderURI, remotePath, blobHash, []hash.Hash{blobHash})
		rounds++
		if err != nil {
			return rounds, err
		}
		if len(answer.TooLarge) > 0 {
			// The blob entity itself cannot cross this connection. Nothing
			// about this file is fetchable here, so there is no drain to run.
			return rounds, &tooLargeError{msg: fmt.Sprintf(
				"%s serves %s but its blob %s alone exceeds this connection's frame budget",
				holderURI, remotePath, blobHash)}
		}
		if placed == 0 {
			return rounds, &notHeldThereError{msg: fmt.Sprintf(
				"%s answers the blob %s for %s as not held", holderURI, blobHash, remotePath)}
		}
		// ⭐ **The inline chunks, harvested against the blob's OWN list.**
		// [harvestChunks] stores only hashes the caller asked for, which is
		// the rule that stops a holder volunteering an entity into this
		// store — and the first cut of this road obeyed it so literally that
		// it asked for the blob, threw the chunks served beside it away, and
		// came back for them. Measured: **a 5-byte file cost two rounds.**
		//
		// The resolution is that *what we asked for* is not only the literal
		// request list. Once the blob is stored it is stored VERIFIED
		// (`storeVerified`), so its chunk list is a statement we have
		// authenticated, not one the holder made in this envelope — and
		// harvesting those hashes is asking for them. A hash in `Included`
		// that the blob does not name is still ignored, which is the whole
		// property.
		if blob, derr := decodeBlobEntity(mustGet(cs, blobHash)); derr == nil {
			if _, err := harvestChunks(cs, included, missingChunks(cs, blob.Chunks)); err != nil {
				return rounds, err
			}
		}
	}

	blob, complete := localBlobClosure(cs, blobHash)
	for !complete {
		if rounds >= mountByteRoadMaxRounds {
			return rounds, fmt.Errorf(
				"%d chunk(s) of %s still absent after %d rounds",
				len(missingChunks(cs, blob.Chunks)), blobHash, rounds)
		}
		want := missingChunks(cs, blob.Chunks)
		placed, answered, _, answer, err := folderGetRequest(ctx, ap, cs, holderURI, remotePath, blobHash, want)
		rounds++
		if err != nil {
			return rounds, err
		}
		if len(answer.TooLarge) > 0 {
			// D-5: **stop, and do not come back on this connection.** Without
			// this the loop below would re-ask for the same chunk every round
			// until `mountByteRoadMaxRounds`, and then the sweep would do the
			// whole thing again on the next run, forever, telling the person
			// only that the file is *not available*.
			return rounds, &tooLargeError{msg: fmt.Sprintf(
				"%s serves %s and %d of its chunk(s) exceed this connection's frame budget "+
					"individually", holderURI, remotePath, len(answer.TooLarge))}
		}
		if placed == 0 && len(answer.Deferred) > 0 {
			// A legitimate 200 that moved nothing because the budget was
			// already spent by the inline closure of a previous round. Not a
			// fault and not *not held*: ask again, which the loop does.
			//
			// ⚠ It still costs a round, so a pathological holder cannot spin
			// us forever — `mountByteRoadMaxRounds` bounds it, and D-2's
			// progress MUST is what makes that bound generous rather than
			// load-bearing.
			continue
		}
		if placed == 0 {
			// A 200 that moved nothing. The holder's own count is reported
			// beside ours, because the two disagreeing is the interesting
			// part: `found` without a usable entity is a different fault from
			// an honest `missing`.
			return rounds, &notHeldThereError{msg: fmt.Sprintf(
				"%s answered %d of %d chunk(s) of %s as held and supplied none",
				holderURI, answered, len(want), blobHash)}
		}
		blob, complete = localBlobClosure(cs, blobHash)
	}
	return rounds, nil
}

// folderGetRequest is one `app/files` `get-request` at the holder. It returns
// how many of the wanted hashes it stored, and how many the holder claimed to
// have found.
//
// ⭐ **It harvests only what we asked for**, through [harvestChunks], which
// walks our own want-list and looks each hash up in the served map — never
// the other way round. A holder cannot volunteer an entity into this store by
// adding it to `Included`, and [storeVerified] means it cannot file one under
// a name that is not its bytes either. That is the same rule the mount byte
// road earned; this road is a second caller of it rather than a second
// implementation.
// ⭐ **It returns the holder's own answer**, because D-1 and D-5 put two facts
// in it that cannot be derived from what arrived: *there is more and I will
// serve it* (`deferred`) and *I serve this and this connection cannot carry
// it* (`too_large`). Before those fields existed, both looked identical from
// here to *the holder does not have it* — and the second one then retried
// forever.
func folderGetRequest(
	ctx context.Context,
	ap *entitysdk.AppPeer,
	cs store.ContentStore,
	holderURI, remotePath string,
	blobHash hash.Hash,
	want []hash.Hash,
) (placed, answered int, included map[hash.Hash]entity.Entity, answer types.ContentGetResponseData, err error) {
	// ⛔ **`blob_hash` is A5-1's, and leaving it out cost the first
	// cross-implementation folder run its byte leg in one direction.** We
	// sent `types.ContentGetRequestData{Hashes}` — the kernel's type for
	// `system/content:get`, EXTENSION-CONTENT §6.2 — for a §4.2 *handler*
	// operation whose input is `{blob_hash, hashes}`. A conformant holder
	// refuses that with `400 invalid_params`, and browser-rust's did, twice,
	// while every go↔go gate stayed green because our own holder derives its
	// admission set from the bound record and never read the params' type.
	// See [filesplane.GetRequestData].
	paramEnt, err := filesplane.GetRequestData{BlobHash: blobHash, Hashes: want}.ToEntity()
	if err != nil {
		return 0, 0, nil, answer, fmt.Errorf("encode %s params: %w", FilesGetRequestOp, err)
	}
	// ⭐ **The context-taking form, which is what makes A10-1's bound reach a
	// single dispatch.** `ExecuteOnResource` starts from
	// `context.Background()`, so before `ExecuteOnResourceContext` existed a
	// per-file deadline could only be observed BETWEEN rounds — one round was
	// bounded by the executor's own timeout and nothing else. A file that
	// drains slowly over many rounds was bounded at
	// `mountByteRoadMaxRounds × that timeout`, which is not a bound any host
	// set on purpose.
	resp, err := ap.Executor().ExecuteOnResourceContext(ctx, holderURI, FilesGetRequestOp, paramEnt,
		&types.ResourceTarget{Targets: []string{remotePath}})
	if err != nil {
		// ⚠ **A refusal arrives HERE, not below.** `ExecuteOnResource` turns
		// every `>= 400` response into an `*entitysdk.Error`
		// (`executor.go`'s `ErrorFromResponse`), so the `resp.Status` branch
		// further down is belt-and-braces and the holder's own `403`/`404` is
		// this error. [holderAnswered] is what tells the two apart, and
		// getting it wrong was a live bug: wrapping every error as *no
		// answer* made a `404` at one path end the whole leg.
		if holderAnswered(err) {
			return 0, 0, nil, answer, fmt.Errorf("%s:%s %s refused: %w",
				holderURI, FilesGetRequestOp, remotePath, err)
		}
		return 0, 0, nil, answer, &noAnswerError{msg: fmt.Sprintf(
			"%s:%s %s: %v", holderURI, FilesGetRequestOp, remotePath, err)}
	}
	if resp == nil {
		return 0, 0, nil, answer, &noAnswerError{msg: fmt.Sprintf(
			"%s:%s %s: no response", holderURI, FilesGetRequestOp, remotePath)}
	}
	if resp.Status >= 400 {
		// 404 at the path and 403 at the dispatch are both *unavailable* and
		// not *not held*: they say something about our access or about the
		// holder's view of the path, not about the bytes.
		return 0, 0, nil, answer, fmt.Errorf("%s:%s %s refused: status %d",
			holderURI, FilesGetRequestOp, remotePath, resp.Status)
	}
	// Decoded through OUR mirror of the response type, which reads `deferred`
	// and `too_large` as well as the two fields the kernel's decoder knows —
	// the kernel's own type, which carries `deferred` and `too_large` since K1
	// step 2 (our mirror of it is deleted).
	// A holder that sends neither field decodes to empty slices, which is the
	// pre-D-1 behaviour exactly.
	if r, derr := types.ContentGetResponseDataFromEntity(resp.Entity()); derr == nil {
		answer = r
		answered = len(r.Found)
	}
	// ⚠ **Intersected with what we asked for.** A holder naming a hash we did
	// not request in `too_large` must not stop us fetching the ones we did —
	// the same rule [harvestChunks] keeps for `Included`, one field over.
	answer.TooLarge = intersectHashes(answer.TooLarge, want)
	answer.Deferred = intersectHashes(answer.Deferred, want)
	placed, err = harvestChunks(cs, resp.Included, want)
	if err != nil {
		return placed, answered, resp.Included, answer, err
	}
	return placed, answered, resp.Included, answer, nil
}

// intersectHashes keeps only the members of `got` that appear in `want`,
// preserving `got`'s order.
func intersectHashes(got, want []hash.Hash) []hash.Hash {
	if len(got) == 0 {
		return nil
	}
	asked := make(map[hash.Hash]struct{}, len(want))
	for _, w := range want {
		asked[w] = struct{}{}
	}
	var out []hash.Hash
	for _, g := range got {
		if _, ok := asked[g]; ok {
			out = append(out, g)
		}
	}
	return out
}

// mustGet reads an entity this function has just stored. A miss is
// unreachable — [storeVerified] returned without error — and the zero entity
// fails [decodeBlobEntity]'s type check, so the caller's harvest is skipped
// rather than run against nothing.
func mustGet(cs store.ContentStore, h hash.Hash) entity.Entity {
	ent, _ := cs.Get(h)
	return ent
}

// folderFile is one path under a folder's prefix.
type folderFile struct{ rel, path string }

// folderFilePaths lists the folder's file paths in path order, excluding the
// reserved `.folder` record at the top level.
//
// ⚠ **`.folder` is reserved at the TOP LEVEL only** (F-4, DRAFT 4's answer to
// our own ask): a `.folder` inside a directory within the folder is an
// ordinary file and travels. So the exclusion is on the folder-relative name
// being exactly `.folder` — never a basename match, which would swallow the
// nested one.
//
// ⛔ **And it is on the RELATIVE name because a store path is
// peer-qualified.** `st.List` answers `/{peer-id}/files/{id}/.folder` and
// `filesplane.FolderPath` composes the unqualified `files/{id}/.folder`, so
// the first cut of this compared the two for equality, never matched, and
// reported the folder's own record as a file that is not a file. [RelativeUnder]
// is what tolerates the qualification, which is why every comparison here goes
// through it.
func folderFilePaths(st *Store, folderID string) []folderFile {
	prefix := filesplane.ContentPrefix(folderID)
	var out []folderFile
	for _, e := range st.List(prefix) {
		rel, under := RelativeUnder(e.Path, prefix)
		if !under || rel == "" {
			continue
		}
		if filesplane.IsReservedRel(rel) {
			continue
		}
		out = append(out, folderFile{rel: rel, path: e.Path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out
}
