package workbench

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// SweepResult reports the outcome of a single mount sweep.
type SweepResult struct {
	RootName       string
	FilesystemRoot string

	// SourceRemoved lists tree paths under local/files/{root}/ that
	// were unbound because their filesystem counterpart no longer
	// exists. Each entry is the qualified tree path (peer-id stripped).
	SourceRemoved []string

	// TargetRemoved lists tree paths under the mount's target prefix
	// (e.g. archives/notes/) whose downstream doc/* entity was
	// removed in cascade. Empty when no target prefix is registered
	// in the notification-ingest mount map.
	TargetRemoved []string

	// SourceAdded lists tree paths that were bound because a file
	// exists on disk but no FileData was present in the tree (peer
	// was offline when the file appeared and the initial-scan
	// already ran for the live root). v1: counts only; actual
	// re-binding is left to a watcher rescan in a follow-on commit.
	SourceAdded []string

	// SourceHeld lists paths the sweep found absent from disk and
	// deliberately did NOT unbind, because a reverse write for them is
	// pending and the disk still matches what the record held
	// (DOMAIN-LOCAL-FILES DRAFT 3 §8).
	//
	// Reported rather than skipped silently: a held path is the sweep
	// doing its job and looking like it did nothing, and an operator
	// comparing counts would otherwise go looking for the wrong fault.
	SourceHeld []string

	// SourceFailed lists paths the sweep tried to unbind and could not,
	// because the store refused the unbind. The binding is still bound
	// and still readable, so these are deliberately NOT in SourceRemoved.
	//
	// ⛔ **Reported for the same reason SourceHeld is, one step further,
	// and this is AP119's own file.** Until core-go gave
	// `LocationIndex.Remove` an error channel (their `A-G1`, our `K-1`),
	// a refused unbind and an absent binding were the same `false` — so
	// this sweep scored a storage failure as *nothing to do*, and an
	// operator comparing counts saw a short SourceRemoved list with
	// nothing anywhere to explain it. AP119 was this sweep deleting a
	// shared folder's bindings off an unplugged drive; this is the
	// opposite direction of the same hole, and a sweep that cannot
	// establish a removal must not report one.
	SourceFailed []string

	// TargetFailed is SourceFailed's cascade half: the source binding
	// went, the downstream doc/* entity would not. The target is still
	// bound, so it is not in TargetRemoved — a half-done cascade is the
	// state most worth naming, because the two namespaces now disagree.
	TargetFailed []string

	// SourceConflicted lists paths where a reverse write was pending AND
	// the disk changed underneath it — the person deleted the old file
	// while the new version waited. Both versions are kept: the binding
	// stays and a conflict record is written for a surface to show.
	SourceConflicted []string

	// FilesystemFiles is the count of files seen on disk under the
	// mount root (excluding directories). For operator reporting.
	FilesystemFiles int

	// SourcePresent is the count of tree paths seen under the source
	// prefix before sweep. For operator reporting.
	SourcePresent int
}

// SweepMount reconciles a single mount's tree state against its
// filesystem state. Removes tree entries for files that no longer
// exist on disk; cascades through the notification-ingest mount
// registry to the target prefix if one is configured.
//
// Safe by construction (Phase E v2 §7.2):
//   - Scoped exclusively to local/files/{root}/ and the registered
//     target prefix. No content store mutation. No effect on other
//     extensions' tree namespaces.
//   - Uses the actual filesystem as authority — only removes tree
//     entries whose path is provably absent from disk. Never
//     removes entries for files that exist (even if they're
//     stale or modified — content reconciliation is the watcher's job).
//
// This is a cold-recovery tool. The live deletion path (watcher
// + notification-ingest "deleted" event + blob-resolve "deleted"
// event) handles deletes as they happen. Sweep catches drift that
// accumulated when the watcher was offline.
//
// The notification-ingest registry is consulted to derive the
// target prefix; if `ingest` is nil or the mount isn't registered,
// only the source prefix is swept.
//
// # An unbind requires POSITIVE evidence, and twice it did not
//
// *"Uses the actual filesystem as authority"* was the intent above and was
// not what the code did. Two ways a path can be absent from the disk view
// without being deleted, and this function unbound the folder in both —
// which in a shared folder propagates, so the sweep deleted a person's file
// on the other machine:
//
//   - ⛔ **The disk view was never obtained.** `fs.ErrNotExist` on the root
//     walk was tolerated as *nothing on disk*, so an unplugged drive, an
//     unmounted share or a renamed folder swept with an EMPTY set and
//     unbound every file under the root in one pass. Measured in
//     `mount_sweep_safety_test.go`: three bindings in, `err == nil`, three
//     removals out. **Absence of evidence is not evidence** — the root is
//     now stat'd first and a missing or unreadable root is a refusal that
//     names the directory.
//   - ⛔ **A refused write looks exactly like a deletion.** Arch derived
//     this one from our WGO-2 measurement and wrote it as
//     `DOMAIN-LOCAL-FILES` DRAFT 3 §8; [PendingWrites] is the record and
//     its file comment carries the rule. A pending path is HELD when the
//     disk still matches what the record held, and is a CONFLICT when it
//     does not.
//
// A full pending record stops the sweep for that root, by arch's §8: a
// record that could not take every refusal cannot be asked whether a path
// is pending, and the wrong answer deletes files.
//
// The legitimate case still works and is the anti-vacuity arm of the test:
// a present, readable, EMPTY directory is positive evidence, and the
// operator who deleted every file while the peer was off is who the sweep
// is for.
func SweepMount(ap *entitysdk.AppPeer, ingest *NotificationIngestHandler, rootName string) (SweepResult, error) {
	res := SweepResult{RootName: rootName}

	lfHandler := ap.LocalFilesHandler()
	if lfHandler == nil {
		return res, errors.New("local/files handler not wired on this peer")
	}
	root, ok := lookupRoot(ap, rootName)
	if !ok {
		return res, fmt.Errorf("no mount with root name %q", rootName)
	}
	res.FilesystemRoot = root.FilesystemRoot
	sourcePrefix := root.Prefix
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}

	// The pending-write record is consulted BEFORE any disk work, because a
	// full record means no path's pending-ness can be established and the
	// sweep has nothing safe to do (arch DRAFT 3 §8).
	pending := PendingWritesFor(ap, rootName)
	if pending.Full() {
		return res, fmt.Errorf(
			"not sweeping %s: its pending-write record is full at %d entries, so "+
				"whether a missing file is deleted or merely unwritten cannot be "+
				"established. Fix what is refusing writes to %s, then sweep",
			rootName, PendingWriteLimit, root.FilesystemRoot)
	}

	// Positive evidence first: the disk view has to be one we actually got.
	// A root that is absent or unreadable is a refusal, never an empty set.
	info, err := os.Stat(root.FilesystemRoot)
	if err != nil {
		return res, fmt.Errorf(
			"not sweeping %s: its directory %s could not be read (%v). An empty "+
				"disk view is not evidence that files were deleted, and sweeping on "+
				"one would unbind every file under this root — which propagates to "+
				"anyone the folder is shared with",
			rootName, root.FilesystemRoot, err)
	}
	// A root that is not a directory is not a disk view either — the same
	// invariant, and the case a bare existence check passes.
	if !info.IsDir() {
		return res, fmt.Errorf(
			"not sweeping %s: %s is not a directory, so there is no folder here to "+
				"compare the tree against", rootName, root.FilesystemRoot)
	}

	// Build the set of relative paths actually on disk.
	fsRel := map[string]struct{}{}
	walkErr := filepath.WalkDir(root.FilesystemRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root.FilesystemRoot, path)
		if err != nil {
			return err
		}
		fsRel[filepath.ToSlash(rel)] = struct{}{}
		res.FilesystemFiles++
		return nil
	})
	// Every walk error is carried out, `fs.ErrNotExist` included: the root
	// was there a moment ago (stat'd above), so NotExist now means it
	// vanished mid-walk and the view is partial. It used to be the one error
	// swallowed, and swallowing it was the whole defect.
	if walkErr != nil {
		return res, fmt.Errorf(
			"not sweeping %s: walking %s failed partway (%v), so the disk view is "+
				"incomplete and anything missing from it may simply not have been "+
				"seen", rootName, root.FilesystemRoot, walkErr)
	}

	// Walk the tree's local-peer slice under the source prefix.
	store := ap.Store()
	sourceEntries := store.List(sourcePrefix)
	res.SourcePresent = len(sourceEntries)

	// Lookup the target prefix from the notification-ingest registry
	// (if wired). Cascade removals follow the same source→target
	// mapping the live deletion path uses.
	targetPrefix := ""
	if ingest != nil {
		targetPrefix = ingest.LookupMount(sourcePrefix)
	}

	for _, e := range sourceEntries {
		// e.Path is qualified: /{peerID}/local/files/{root}/{rel}
		relInTree := stripPeerIDPath(e.Path)
		if !strings.HasPrefix(relInTree, sourcePrefix) {
			continue
		}
		rel := strings.TrimPrefix(relInTree, sourcePrefix)
		if rel == "" {
			continue
		}
		if _, onDisk := fsRel[rel]; onDisk {
			continue
		}

		// Absent from disk — but a pending reverse write means the absence
		// is OUR failure to write, not somebody's deletion (DRAFT 3 §8).
		if pw, ok := pending.Get(relInTree); ok {
			if pw.DiskState == DiskPresent {
				// The disk changed under the pending write: the old file was
				// there when the write was refused and is gone now. Keep both
				// — the binding stays, and the divergence becomes a record a
				// person can act on instead of a silent rollback either way.
				res.SourceConflicted = append(res.SourceConflicted, rel)
				h := pw.IncomingBlob
				if h.IsZero() {
					if cur, ok := treeFileBlob(store, relInTree); ok {
						h = cur
					}
				}
				// QUALIFIED, like every other conflict record. `ConflictKey`
				// hashes the path, so a bare one here would key the same file
				// differently from the handler's records and show the operator
				// a row whose address does not match its neighbours.
				_ = SaveConflict(store, ConflictData{
					Path:         qualify(ap.PeerID(), relInTree),
					Root:         rootName,
					RemotePeerID: pw.SourcePeerID,
					MineHash:     pw.DiskBlob,
					TheirsHash:   h,
					Recoverable:  !pw.DiskBlob.IsZero(),
					AtMillis:     uint64(time.Now().UnixMilli()),
				})
				continue
			}
			res.SourceHeld = append(res.SourceHeld, rel)
			continue
		}

		// File is in tree but not on disk — remove the binding.
		// Use Level 0 Store.Remove since this is a sweep dispatched
		// by an operator; we're not going through cap-checked dispatch.
		// (The mount itself is the operator's deliberate authorization
		// to manage this namespace.)
		// A refused unbind is not a removal and does not stop the sweep:
		// the other files in this root are unaffected, and aborting here
		// would turn one stuck path into a root that never gets swept.
		// It also does not cascade — unbinding the target for a source
		// that is still bound is how the two namespaces drift apart.
		unbound, err := store.Remove(relInTree)
		if err != nil {
			res.SourceFailed = append(res.SourceFailed, rel)
			continue
		}
		if unbound {
			res.SourceRemoved = append(res.SourceRemoved, rel)
			if targetPrefix != "" {
				targetPath := targetPrefix + rel
				targetUnbound, terr := store.Remove(targetPath)
				switch {
				case terr != nil:
					res.TargetFailed = append(res.TargetFailed, rel)
				case targetUnbound:
					res.TargetRemoved = append(res.TargetRemoved, rel)
				}
			}
		}
	}

	sort.Strings(res.SourceRemoved)
	sort.Strings(res.TargetRemoved)
	sort.Strings(res.SourceFailed)
	sort.Strings(res.TargetFailed)
	sort.Strings(res.SourceHeld)
	sort.Strings(res.SourceConflicted)
	return res, nil
}

// treeFileBlob reads the blob hash of the file entity bound at a bare tree
// path. Used by the sweep's conflict arm to name the version that is still
// bound when the pending record did not carry it.
func treeFileBlob(st *Store, treePath string) (hash.Hash, bool) {
	if st == nil {
		return hash.Hash{}, false
	}
	ent, ok := st.Get(treePath)
	if !ok {
		return hash.Hash{}, false
	}
	// The bound record is `app/files/file` since L-1; [BoundFileRecord]
	// reads either tag. Gating on `localfiles.TypeFile` here left the
	// conflict arm unable to name the version that was still bound.
	file, ok := BoundFileRecord(ent)
	if !ok {
		return hash.Hash{}, false
	}
	return file.Content, true
}

// IngestMissingFiles is the second half of sweep: re-ingest files
// that exist on disk but have no source binding in the tree. Useful
// when a watcher missed a creation (e.g. peer was offline at the time)
// or when the operator wants to re-baseline.
//
// Reads each missing file's bytes, chunks via FastCDC + IngestBlob,
// writes a FileData entity at the source path. Does NOT trigger the
// notification-ingest cascade automatically — operator should rely
// on the subscription firing on the new FileData write to drive the
// downstream binding.
//
// This is intentionally additive: SweepMount handles removals,
// IngestMissingFiles handles additions. Operators typically call
// both via the shell verb's --add flag.
//
// # Rebinding is the half that reads safe and is not
//
// Arch's DRAFT 3 §8 forbids a reconciliation from unbinding **or
// rebinding** a path with a pending reverse write, and the review that
// found the second verb was right: re-ingesting the file on disk at a path
// whose incoming version has not landed republishes the version the
// delivery was about to replace. That is a rollback, and because it is
// written as a fresh local edit, it syncs — so the sender's newer version
// loses to the bytes their update was replacing. Nothing about it looks
// like a deletion, which is why it needs its own arm and its own test.
func IngestMissingFiles(ap *entitysdk.AppPeer, rootName string) (added int, errs []string, retErr error) {
	root, ok := lookupRoot(ap, rootName)
	if !ok {
		return 0, nil, fmt.Errorf("no mount with root name %q", rootName)
	}
	pending := PendingWritesFor(ap, rootName)
	if pending.Full() {
		return 0, nil, fmt.Errorf(
			"not re-ingesting %s: its pending-write record is full at %d entries, "+
				"so a file on disk cannot be told apart from one whose incoming "+
				"version has not landed. Fix what is refusing writes to %s first",
			rootName, PendingWriteLimit, root.FilesystemRoot)
	}
	sourcePrefix := root.Prefix
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}

	store := ap.Store()
	cs := store.ContentStore()
	idHash := ap.IdentityHash()

	walkErr := filepath.WalkDir(root.FilesystemRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			errs = append(errs, fmt.Sprintf("%s: %s", path, walkErr))
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root.FilesystemRoot, path)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: rel: %s", path, err))
			return nil
		}
		sourcePath := sourcePrefix + filepath.ToSlash(rel)
		if store.Has(sourcePath) {
			return nil
		}
		// A pending incoming version owns this path until it lands.
		if _, pendingHere := pending.Get(sourcePath); pendingHere {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: read: %s", path, err))
			return nil
		}
		// ⚠ L0, and therefore NOT servable: no §6.4.2 binding, so a
		// counterpart's `content:get` for this hash is answered as a hash
		// not held. The sweep's bytes are the same bytes the kernel's own
		// `local/files` handler writes on the watcher road, and core-go
		// says those are *correctly* missing from `system/content:get` —
		// so making this one call dispatch would not close the gap, it
		// would only widen this half of it. The gap is item 1 of the
		// 2026-11-20 backlog and it is a spec question, not a call-site
		// fix.
		ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
		blobHash, err := content.StoreBlob(body, ranges, types.ChunkingFastCDC, types.DefaultChunkSize, cs)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: ingest blob: %s", path, err))
			return nil
		}
		info, err := d.Info()
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: stat: %s", path, err))
			return nil
		}
		// ⛔ **The tag this binds has to be the one the WATCHER binds, or
		// one path ends up with two record types depending on which writer
		// reached it first.** L-1 makes every path under a mapped prefix
		// bind `app/files/file`, and `local/files/file` is never bound by
		// the kernel any more — so re-baselining with the old tag would
		// author a record this peer's own handler would not, and the
		// readers that then disagree are the kernel's, not ours.
		//
		// F-2 admits `modified_at` here specifically: a bridge indexing a
		// disk-only file takes the writer's time from the disk once, when
		// it indexes new bytes. `path` is NOT carried — the file's name is
		// the last segment of the path it is bound at (F-4), which is
		// `sourcePath` below.
		modMillis := uint64(info.ModTime().UnixMilli())
		file := filesplane.FileData{
			Size:       uint64(len(body)),
			ModifiedAt: &modMillis,
			Content:    blobHash,
		}
		_ = idHash // not needed for L0 put; future cap-checked dispatch would use it
		if _, err := store.Put(sourcePath, filesplane.FileType, file); err != nil {
			errs = append(errs, fmt.Sprintf("%s: store.put: %s", path, err))
			return nil
		}
		added++
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
		return added, errs, fmt.Errorf("walk fs root %s: %w", root.FilesystemRoot, walkErr)
	}
	return added, errs, nil
}

// LookupMount returns the target prefix registered for the given
// source prefix, or "" if no mount matches. Exposed for sweep so it
// can cascade removals through the same mapping the live deletion
// path uses.
func (h *NotificationIngestHandler) LookupMount(sourcePrefix string) string {
	if !strings.HasSuffix(sourcePrefix, "/") {
		sourcePrefix += "/"
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.mounts[sourcePrefix].target
}

// lookupRoot reads the localfiles handler's root config for rootName.
func lookupRoot(ap *entitysdk.AppPeer, rootName string) (localfiles.RootConfigData, bool) {
	configPath := "system/config/local/files/" + rootName
	ent, ok := ap.Store().Get(configPath)
	if !ok {
		return localfiles.RootConfigData{}, false
	}
	cfg, err := localfiles.RootConfigDataFromEntity(ent)
	if err != nil {
		return localfiles.RootConfigData{}, false
	}
	return cfg, true
}

// stripPeerIDPath drops the leading `/{peer-id}/` segment from a
// fully-qualified tree path; returns the input unchanged if there's
// no leading peer-id.
func stripPeerIDPath(qualified string) string {
	if !strings.HasPrefix(qualified, "/") {
		return qualified
	}
	rest := qualified[1:]
	idx := strings.Index(rest, "/")
	if idx < 0 {
		return rest
	}
	return rest[idx+1:]
}
