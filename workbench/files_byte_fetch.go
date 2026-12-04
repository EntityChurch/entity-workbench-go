package workbench

import (
	"context"
	"fmt"
	"sort"
	"strings"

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
)

// FolderBytesOptions carries the one thing that is not derivable, for the
// same reason [FilesFolderPullOptions] does.
type FolderBytesOptions struct {
	// RemoteFolderID is the folder's id **on the holder**, when it differs
	// from ours — which it does by construction in the two-people case, where
	// F-7 makes accepting a share the act of placing it under a new id.
	// Empty means the same id.
	RemoteFolderID string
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

	// Held, Fetched, NotHeldThere, Unavailable and NotAFile count Files by
	// status — the accounting a surface shows without walking the slice.
	Held, Fetched, NotHeldThere, Unavailable, NotAFile int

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
func (b FolderBytes) Pending() int { return b.NotHeldThere + b.Unavailable }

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
			b.Fetched, n, b.Pending(), b.RemotePeer)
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

	for _, f := range folderFilePaths(st, folderID) {
		rec := FolderFileBytes{Rel: f.rel, Path: f.path}
		ent, ok := st.Get(f.path)
		if !ok {
			// Listed a moment ago and gone now. Not an error and not a file:
			// a concurrent delete is the ordinary cause.
			continue
		}
		fd, err := filesplane.FileDataFromEntity(ent)
		if err != nil {
			rec.Status = FolderBytesNotAFile
			rec.Reason = fmt.Sprintf("%s is bound at this path, not a %s", ent.Type, filesplane.FileType)
			out.NotAFile++
			out.Files = append(out.Files, rec)
			continue
		}
		rec.Content, rec.Size = fd.Content, fd.Size

		if _, complete := localBlobClosure(cs, fd.Content); complete {
			rec.Status = FolderBytesHeld
			out.Held++
			out.Files = append(out.Files, rec)
			continue
		}

		rounds, err := fetchFolderFileClosure(ctx, ap, cs, holder,
			filesplane.ContentPrefix(remoteID)+f.rel, fd.Content)
		rec.Rounds = rounds
		switch {
		case err == nil:
			rec.Status = FolderBytesFetched
			out.Fetched++
			out.BytesFetched += fd.Size
		case isNotHeldThere(err):
			rec.Status = FolderBytesNotHeldThere
			rec.Reason = err.Error()
			out.NotHeldThere++
		default:
			rec.Status = FolderBytesUnavailable
			rec.Reason = err.Error()
			out.Unavailable++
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
	if _, held := cs.Get(blobHash); !held {
		placed, _, included, err := folderGetRequest(
			ctx, ap, cs, holderURI, remotePath, []hash.Hash{blobHash})
		rounds++
		if err != nil {
			return rounds, err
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
		placed, answered, _, err := folderGetRequest(ctx, ap, cs, holderURI, remotePath, want)
		rounds++
		if err != nil {
			return rounds, err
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
func folderGetRequest(
	ctx context.Context,
	ap *entitysdk.AppPeer,
	cs store.ContentStore,
	holderURI, remotePath string,
	want []hash.Hash,
) (placed, answered int, included map[hash.Hash]entity.Entity, err error) {
	paramEnt, err := types.ContentGetRequestData{Hashes: want}.ToEntity()
	if err != nil {
		return 0, 0, nil, fmt.Errorf("encode %s params: %w", FilesGetRequestOp, err)
	}
	resp, err := ap.Executor().ExecuteOnResource(holderURI, FilesGetRequestOp, paramEnt,
		&types.ResourceTarget{Targets: []string{remotePath}})
	if err != nil {
		return 0, 0, nil, fmt.Errorf("%s:%s %s: %w", holderURI, FilesGetRequestOp, remotePath, err)
	}
	if resp == nil {
		return 0, 0, nil, fmt.Errorf("%s:%s %s: no response", holderURI, FilesGetRequestOp, remotePath)
	}
	if resp.Status >= 400 {
		// 404 at the path and 403 at the dispatch are both *unavailable* and
		// not *not held*: they say something about our access or about the
		// holder's view of the path, not about the bytes.
		return 0, 0, nil, fmt.Errorf("%s:%s %s refused: status %d",
			holderURI, FilesGetRequestOp, remotePath, resp.Status)
	}
	if r, derr := types.ContentGetResponseDataFromEntity(resp.Entity()); derr == nil {
		answered = len(r.Found)
	}
	placed, err = harvestChunks(cs, resp.Included, want)
	if err != nil {
		return placed, answered, resp.Included, err
	}
	return placed, answered, resp.Included, nil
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
		if rel == filesplane.FolderRecordName {
			continue
		}
		out = append(out, folderFile{rel: rel, path: e.Path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out
}
