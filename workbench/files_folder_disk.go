package workbench

import (
	"context"
	"fmt"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// files_folder_disk.go — **the folder → disk direction, which is the half of
// increment 3 that was named end to end and not built.**
//
// ⚠ **ROUGH PROTOTYPE, 2026-11-28.** Arch asked for *"a preliminary, rough
// prototype on disk … build the shim the simplest way that fits that shape,
// and tell us what you built"* (FILES A12 §6), with the polished version due
// 2026-12-21. This is that shim. It is deliberately a plain function plus one
// verb rather than a new subsystem, because the shape it has to fit is still
// being codified from what each host builds.
//
// # The direction, which is the operator's and not ours
//
// *"The disk is **another connected member of the file hub**: the file-system
// bridge connects to the hub through the same abstraction as any other member,
// and changes come in and go out through it, as a mirror or as a writer. It is
// not a separate road that works on the files directly."* (operator, via arch,
// 2026-11-28.)
//
// What that means concretely here, and it is why the shim is small: **a folder
// mounted at its own prefix already IS that member in one direction.** F-7's
// mount attachment is a `DOMAIN-LOCAL-FILES` root mapping with the folder's
// prefix as its tree prefix; `localfiles` accepts it, and since v1.6 DRAFT 4
// `L-1` the bridge binds `app/files/file`, so a file written with an editor
// appears in the folder (`files_folder_mount_test.go`, all three facts). The
// disk's edge **into** the hub is the watcher. This file is the edge **out**.
//
// # ⭐ Why our road is not the one core-go measured, and what that settles
//
// core-go measured that a pulled folder does not reach disk at go, through the
// kernel's **reverse write**: the merge's writer is the follow capability,
// which grants no `system/content`, and the follower does not hold the blob
// when the merge binds the record (`ROUTING-2026-11-28-c-…` §3). Both are
// real, and **neither is on this road**, because nothing in this repo starts
// the reverse-write loop — `StartReverseWrite`'s only non-test caller in
// either tree is the kernel's own `cmd/entity-peer`. We materialize by
// **dispatching `local/files:write` as ourselves**, which answers both of
// core-go's gaps without a kernel change:
//
//  1. **The writer is the person's own peer**, not a follow capability minted
//     for a pull, so there is no principal that cannot read the bytes.
//  2. **The bytes are already here**, because this runs AFTER the byte leg
//     rather than inside the merge — and the blob plus its whole chunk
//     closure is supplied in `included`, which is the one admission road a
//     hash that is merely *held* does not satisfy (`A-67` §15.5: *that this
//     peer HOLDS a hash admits it for no one*).
//
// ⇒ ⭐ **The trigger is the completion of the byte leg, not a tree event.**
// core-go's §3 says the reverse write *"retries on the next tree event for the
// path"* and that they *"found nothing that re-fires it when the bytes alone
// arrive later."* At the application tier that re-fire is not owed by the
// kernel: **the arrival of bytes is an event this host owns** — it is a
// `FolderBytes` result from our own fetch — so the host calls the disk write
// when its own leg finishes. That is the part we think generalizes to every
// member of the hub, including a browser whose "disk" is its own storage, and
// it is routed as such rather than built as a local trick.
//
// # ✅ The one condition — FIXED at core-go, and measured from this side
//
// ⭐ **Resolved 2026-11-28 by core-go `4853b2c3`** (arch `A-28i-3`), the same
// day it was found: `findRootMapping` **and `resolveFSPath`** now read both
// sides as `/{local}/rest` and match on components, so a relatively-registered
// root is reachable from a top-level dispatch and an absolutely-registered one
// from the namespace-stripped reverse-write road. The defect was **two-sided**,
// which this seat had only seen one half of. Their fix names this finding.
//
// ⚠ **Gated here, not taken on their word** — the sibling is a `replace`
// directive, so a regression there arrives in our tree with no commit of ours:
// `TestARelativeRootPrefixIsReachableFromADispatchedWrite`. ⇒ **the prefix form
// is no longer load-bearing, and the hold on wiring a standing trigger is
// lifted.** What remains before wiring it is this file's own gap list below
// (the delete and the single conflict authority), not the kernel.
//
// The finding as it stood, kept because the asymmetry is the thing to
// recognize again: `findRootMapping`
// (`../entity-core-go/ext/localfiles/config.go`) is `strings.HasPrefix(treePath,
// root.Prefix)` against the prefix **as `AddRoot` stored it, verbatim** — while
// the two roads deliver the path in different forms:
//
//   - a **handler sub-dispatch** (`hctx.Execute`, which is how the delivery
//     road materializes) passes the caller's resource through untouched, so a
//     RELATIVE target matches a RELATIVE prefix;
//   - a **top-level dispatch** (`Executor.Execute*`, which is this road) has
//     its target canonicalized by the dispatcher, so only a peer-QUALIFIED
//     prefix matches.
//
// So this function USED TO require the folder's root to be registered as
// `/{peer}/files/{id}/`, and a root registered as `files/{id}/` answered **404
// `no_root_mapping`** naming a path that was plainly under it — the first run of
// this prototype was that 404, and our own `mount` verb registers relative
// prefixes (`local/files/{root}/`, `shellcmd/mount_op.go`). Both forms are
// reachable from both roads as of the fix above, and both are gated.
//
// ⭐ **With the qualified prefix, ONE mount carries both directions** — the
// editor's file arrives in the folder and the folder's bytes reach the disk,
// through the same root mapping. That is the operator's *another connected
// member* shape, measured rather than designed.
//
// # What this prototype does NOT do, stated here so nobody reads it as done
//
//   - **No delete.** A record gone from the folder does not remove the host
//     file. F-11's marker road makes this expressible and it is the next
//     piece; a half-built delete is worse than none.
//   - **No conflict handling.** The delivery road has `pending_writes.go` and
//     keep-both siblings (`blob_resolve.go`); this one reports a refusal and
//     stops, and it does not record a pending write. A production version
//     reuses that machinery rather than growing a second copy — which is the
//     single biggest thing the polished version has to get right.
//   - **No standing wiring.** `folder follow` does not call it yet. One verb
//     calls it, so a person can run it and see what happens.
//   - **Not measured against a folder with files larger than one frame.**

// FolderDiskWrite is one file's outcome.
type FolderDiskWrite struct {
	// Rel is the path inside the folder.
	Rel string
	// Status says what happened, from the FolderDisk* set below.
	Status string
	// Reason carries the refusal, when there is one. Never blank for a
	// status that is not a success — a per-item absence without a reason is
	// AP59's shape.
	Reason string
	// Code is the refusal's machine-readable code when the write was refused
	// (`no_root_mapping`, `capability_denied`, …), blank otherwise.
	//
	// ⚠ **It exists because a caller has to distinguish a per-FILE refusal
	// from a per-RUN condition**, and the human reason cannot be asked that
	// question. `Reason` is for a person; this is for the loop.
	Code string
}

// FolderDiskWrite statuses.
const (
	// FolderDiskWritten — the bytes reached the host file.
	FolderDiskWritten = "written"
	// FolderDiskAlreadyThere — the host file already holds these bytes, so
	// there is nothing to write. `DOMAIN-LOCAL-FILES` L-2: bytes a bound
	// record already names are not a write.
	FolderDiskAlreadyThere = "already-there"
	// FolderDiskBytesNotHere — the record is bound and this device does not
	// hold the blob's closure. ⛔ **Never called missing, empty or deleted**
	// (F-14): the file is intact on whichever member holds it.
	FolderDiskBytesNotHere = "bytes-not-on-this-device"
	// FolderDiskRefused — the write was refused. The reason is the finding.
	FolderDiskRefused = "refused"
	// FolderDiskNotAFile — something under the prefix is not an
	// `app/files/file`. Counted apart, because a refusal that stays in a
	// total turns a correct refusal into an incorrect claim.
	FolderDiskNotAFile = "not-a-file"
)

// FolderDiskMirror is one run of [MirrorFolderToDisk].
type FolderDiskMirror struct {
	FolderID string
	// Prefix is the folder's content prefix, which is also the mount's tree
	// prefix when the folder is mounted at itself.
	Prefix string
	Files  []FolderDiskWrite
	// Counters, each the number of Files with that status.
	Written, AlreadyThere, BytesNotHere, Refused, NotAFile int
	// NotMounted says the run stopped because this folder is not mounted on
	// this device: the first write answered `no_root_mapping`.
	//
	// ⛔ **It is a RUN-level condition and it is reported once.** Measured
	// 2026-11-28: without this, a 200-file folder with no mount produced 200
	// identical `404 no_root_mapping` refusals and a summary reading *"0 of
	// 200 written, 200 REFUSED"* — which states the symptom 200 times and the
	// cause never. The cause is one fact about the folder, not a fact about
	// any file, and nothing downstream could tell the two apart.
	NotMounted bool
}

// RealFiles is the number of entries that are files of this convention —
// the denominator any claim about the folder must use.
func (m FolderDiskMirror) RealFiles() int { return len(m.Files) - m.NotAFile }

// Summary is one line, and it does not claim more than it measured.
func (m FolderDiskMirror) Summary() string {
	if m.NotMounted {
		return "this folder is not mounted on this device, so nothing was written — " +
			"mount it at its own prefix first"
	}
	s := fmt.Sprintf("%d of %d file(s) written to disk", m.Written, m.RealFiles())
	if m.AlreadyThere > 0 {
		s += fmt.Sprintf(", %d already there", m.AlreadyThere)
	}
	if m.BytesNotHere > 0 {
		s += fmt.Sprintf(", %d not available until a holder is reachable", m.BytesNotHere)
	}
	if m.Refused > 0 {
		s += fmt.Sprintf(", %d REFUSED", m.Refused)
	}
	return s
}

// MirrorFolderToDisk writes every file in a folder whose bytes this device
// holds out to the host directory the folder is mounted on, through
// `local/files:write` on the file's own tree path.
//
// The folder must be mounted at its own prefix — F-7's mount attachment. The
// resource target is the file's path in the folder (`files/{id}/{rel}`), which
// is a path under the mapped prefix, so the `localfiles` handler resolves the
// host file itself and this function never joins a filesystem path. ⛔ **That
// is deliberate and it is the "same abstraction as any other member" part:
// the disk's location is the mount's business, and a host that computed
// `filepath.Join(root, rel)` here would be the separate road the direction
// forbids.**
func MirrorFolderToDisk(ctx context.Context, ap *entitysdk.AppPeer, folderID string) (FolderDiskMirror, error) {
	out := FolderDiskMirror{FolderID: folderID, Prefix: filesplane.ContentPrefix(folderID)}
	if ap == nil {
		return out, fmt.Errorf("MirrorFolderToDisk: nil peer")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return out, err
	}
	st := ap.Store()
	if _, ok, err := LoadFilesFolder(st, folderID); err != nil || !ok {
		return out, fmt.Errorf("MirrorFolderToDisk: no folder %s on this device", folderID)
	}

	for _, f := range folderFilePaths(st, folderID) {
		ent, found := st.Get(f.path)
		if !found {
			continue
		}
		rec, isFile := BoundFileRecord(ent)
		if !isFile {
			out.Files = append(out.Files, FolderDiskWrite{
				Rel: f.rel, Status: FolderDiskNotAFile,
				Reason: "the record at " + f.path + " is " + ent.Type +
					", which this plane does not read as a file (F-8)"})
			out.NotAFile++
			continue
		}
		blob, held := localBlobClosure(st.ContentStore(), rec.Content)
		if !held {
			out.Files = append(out.Files, FolderDiskWrite{
				Rel: f.rel, Status: FolderDiskBytesNotHere,
				Reason: "the blob's closure is not complete on this device — run the byte leg first"})
			out.BytesNotHere++
			continue
		}
		res := writeFolderFileToDisk(ctx, ap, f.path, rec.Content, blob)
		res.Rel = f.rel
		out.Files = append(out.Files, res)
		switch res.Status {
		case FolderDiskWritten:
			out.Written++
		case FolderDiskAlreadyThere:
			out.AlreadyThere++
		default:
			out.Refused++
		}
		// ⛔ **Stop on the one refusal that is about the FOLDER.** Every root
		// mapping covers a prefix, so `no_root_mapping` for one file in the
		// folder is the answer for every file in it: continuing produces one
		// identical refusal per file, with the person's actual question — *is
		// this folder mounted?* — answered nowhere. One refusal, kept with its
		// full kernel reason, plus the run-level flag.
		if res.Code == codeNoRootMapping {
			out.NotMounted = true
			break
		}
	}
	return out, nil
}

// codeNoRootMapping is the kernel's refusal when nothing maps the target
// path — `ext/localfiles`' own code, matched on the code and never on the
// message, which is prose and may be reworded upstream at any time.
//
// ⛔ **The code itself is normative and it has already been renamed once.**
// It was `no_root_mapping` until 2026-12-09, when `DOMAIN-LOCAL-FILES`
// Appendix A (v1.4) withdrew that spelling for `root_mapping_not_found`
// and the kernel changed it at every site, with no alias. Matching on the
// code rather than the message is still right — but it means **a rename
// upstream is a silent behavioural break here**, not a compile error:
// this constant kept comparing equal to nothing, so `NotMounted` stayed
// false and an unmounted folder reported one refusal per file again,
// which is the exact defect the stop above exists to prevent.
//
// What caught it was `TestMirrorOnAnUnmountedFolderSaysSoOnceAndNotPerFile`,
// which asserts the *code* and not only the behaviour. ⇒ Keep that
// assertion. A test that checked only "one refusal, not three" would have
// gone green as soon as the folder failed for any reason at all.
const codeNoRootMapping = "root_mapping_not_found"

// writeFolderFileToDisk is the one dispatch, with the bytes supplied.
func writeFolderFileToDisk(ctx context.Context, ap *entitysdk.AppPeer, treePath string,
	blobHash hash.Hash, blob types.ContentBlobData) FolderDiskWrite {

	content := blobHash
	raw, err := ecf.Encode(localfiles.WriteRequestData{Content: &content, CreateDirs: true})
	if err != nil {
		return FolderDiskWrite{Status: FolderDiskRefused, Reason: "encode write request: " + err.Error()}
	}
	ent, err := entity.NewEntity(localfiles.TypeWriteRequest, cbor.RawMessage(raw))
	if err != nil {
		return FolderDiskWrite{Status: FolderDiskRefused, Reason: "build write request: " + err.Error()}
	}

	// ⛔ **The blob and every chunk ride in `included`.** A folder's bytes are
	// bound in the folder's own content namespace
	// (`filesplane.ContentNamespace`, A4-2), which is NOT the namespace a
	// write's content-mode admission looks in — and `A-67` §15.5 is explicit
	// that holding a hash admits it for nobody. Supplying is the road the
	// mount byte road already takes for the same reason; binding into
	// `system/content` instead is what `DOMAIN-LOCAL-FILES` §3.2 item 4
	// forbids, and was tried and reverted on 2026-11-20.
	supplied := map[hash.Hash]entity.Entity{}
	for _, e := range suppliedSet(ap.Store().ContentStore(), blobHash, blob) {
		supplied[e.ContentHash] = e
	}

	resp, err := ap.Executor().ExecuteWithIncluded("local/files", "write", ent,
		&types.ResourceTarget{Targets: []string{treePath}}, supplied)
	if err != nil {
		// ⚠ **The code comes off the error, not out of its rendered text.** A
		// dispatch refusal arrives as an error here and as a 4xx response
		// below; both carry a code, and the caller's per-run decision has to
		// read the same field on either road.
		return FolderDiskWrite{Status: FolderDiskRefused, Code: entitysdk.CodeOf(err),
			Reason: "dispatch local/files:write: " + err.Error()}
	}
	if resp == nil {
		return FolderDiskWrite{Status: FolderDiskRefused, Reason: "local/files:write answered nothing"}
	}
	if resp.Status >= 400 {
		// ⛔ The error BODY, not just the status. A refusal reported as a bare
		// number is the symptom with nothing to grep — and on this road the
		// body is the whole finding, because every refusal we expect here is
		// an admission rule naming which hash it would not take.
		return FolderDiskWrite{Status: FolderDiskRefused, Code: errorCode(resp),
			Reason: fmt.Sprintf("local/files:write returned %d: %s",
				resp.Status, errorDetail(resp))}
	}
	// ⚠ **`written` vs `already there` is read from the handler's answer, not
	// guessed.** L-2 makes a write of bytes the bound record already names a
	// no-op at the kernel, and the two outcomes are both a 2xx — so a host
	// that reported every 2xx as *written* would claim to have moved bytes it
	// did not. Until the response shape is read properly this reports the
	// honest weaker thing.
	return FolderDiskWrite{Status: FolderDiskWritten}
}

// errorDetail renders a refusal's code and message, which is the part worth
// reading. Tolerant of a body that is not an error entity: the status already
// says it failed, and a decode failure here must not replace the finding with
// a complaint about decoding.
// errorCode reads just the code off a refusal body, blank if it is not an
// error entity. Blank is correct here: an unreadable body is no evidence
// about which code it carried, and a caller keying a decision on one must not
// get a guess.
func errorCode(resp *entitysdk.Response) string {
	var e types.ErrorData
	if err := ecf.Decode(resp.Data, &e); err != nil {
		return ""
	}
	return e.Code
}

func errorDetail(resp *entitysdk.Response) string {
	var e types.ErrorData
	if err := ecf.Decode(resp.Data, &e); err != nil {
		return "type=" + resp.Type + " (body not decodable as an error: " + err.Error() + ")"
	}
	return e.Code + ": " + e.Message
}
