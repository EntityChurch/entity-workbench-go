package workbench

import (
	"fmt"
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"

	"entity-workbench-go/workbench/filesplane"
)

// This file is the application half of the `files/` plane — the person's
// own files, with the peer as authority and **no disk required**. The
// vocabulary is in `workbench/filesplane`, which cannot import a
// filesystem; this file is where it meets the store and the explorer.
//
// # Why it exists
//
// `DIRECTION-FILES-AND-FOLDERS.md` measured that every folder this
// product could express began with an `os.Stat`, and proposed splitting
// one welded object into three nouns — folder (a named set of named bytes
// at a tree prefix), mount (an optional binding to a host directory),
// share (an optional binding to a peer). §7 of that document is explicit
// that the split was a CANDIDATE derived from one built kind, and §8 said
// the cheapest thing that could falsify it was to build one `files/`
// folder with no disk, end to end.
//
// This is that build. What it found is recorded in
// `docs/agents/memory/MOUNTS-AND-LOCAL-FILES.md`; the short version is
// that the split survived, and that the weld was in a narrower place than
// the direction document guessed:
//
//   - The explorer's ENUMERATION was already disk-free. `SetRoot` reads a
//     mount config only to LEARN A PREFIX; everything after that is
//     `Store.List(prefix)` plus a string trim. `SetFolder` below is the
//     same machinery with the prefix coming from a folder entity.
//   - The explorer's ROW DECODE was not. `fileEntryLocked` and
//     `sizeOfLocked` called `localfiles.FileDataFromEntity` on every
//     listed path, so the listing only ever understood one plane's
//     record.
//
// ⚠ The second point's consequence was NOT what this comment first
// claimed, and the correction is the more useful finding. The guess was
// that a `doc/*` entity would fail that decode and render as size 0.
// `TestRowAdaptersDoNotCrossDecode` was written to pin that and failed
// immediately: `localfiles.FileDataFromEntity` never checks `ent.Type`,
// and `local/files/file` shares its `path`, `size` and `content` tags
// with our `doc/*` records — so a markdown document decoded into a
// FileData cleanly, with the CORRECT size. The pre-seam code would have
// appeared to work on this plane by reading one record type as another
// and surviving on accidental field alignment, which is strictly worse
// than a visible zero because nothing would have signalled it until a
// field on either side was renamed.
//
// This is why [rowAdapter] exists and why its implementations check the
// entity type themselves rather than trusting a decode to refuse.
// `FolderData.Kind`'s
// comment has long promised "the seam that lets the second kind reuse
// it"; the seam was never exercised, because every kind needed a disk.
// This is the second instance, and the seam is now a real interface with
// two implementations rather than a field nobody branched on.

// rowAdapter decides what the entity at a listed path MEANS for a
// listing row. It is the `Kind` seam, made concrete.
//
// There are two planes and their records are genuinely different types:
// `local/files/file` carries the disk's view (mtime, the watcher's media
// type) and `doc/*` carries the document's. A listing needs size,
// modification time and media type from whichever it is looking at, and
// nothing else — so this interface is deliberately three fields wide and
// not "return me the record".
type rowAdapter interface {
	// Plane names the adapter, for diagnostics and for the empty-listing
	// note. Never shown as a status.
	Plane() string
	// Decode pulls the row metadata out of an entity. The bool is false
	// when the entity is not of this plane's record at all, which is a
	// REAL condition worth distinguishing from a zero-size file — see
	// [FileExplorerModel.sizeOfLocked].
	Decode(ent entity.Entity) (rowMeta, bool)
}

// rowMeta is the per-row metadata a listing needs from a path's entity.
type rowMeta struct {
	Size             int64
	ModifiedAtMillis int64
	MediaType        string
}

// localFilesRows reads `local/files/file` — the machine's files, reached
// through the local-files handler. This is the behaviour the explorer had
// before the seam existed, extracted verbatim.
type localFilesRows struct{}

func (localFilesRows) Plane() string { return "local/files" }

func (localFilesRows) Decode(ent entity.Entity) (rowMeta, bool) {
	// [BoundFileRecord] reads the record the path BINDS, which since L-1
	// is `app/files/file`; it still reads a v1.5 `local/files/file` from a
	// peer that has not built L-1. Before that reader existed this gated
	// on `localfiles.TypeFile` alone and so lost every row on this plane
	// the day the kernel's watcher moved to the new tag.
	//
	// It checks the TYPE before decoding, because the kernel's own
	// decoder does not: `localfiles.FileDataFromEntity`
	// (ext/localfiles/types.go) calls `ecf.Decode` and never looks at
	// `ent.Type`, so it accepts any entity whose CBOR happens to fit —
	// and `local/files/file` shares `path`, `size` and `content` tags
	// with our own `doc/*` records, so a markdown document decodes into
	// a FileData CLEANLY, with a plausible size.
	//
	// That is how the pre-seam explorer "worked" on this plane: not by
	// failing visibly, but by reading one record type as another and
	// getting the right answer through accidental field alignment. It
	// would have kept working until either side added or renamed a
	// field. `TestRowAdaptersDoNotCrossDecode` pins the refusal, and the
	// permissive decoder is routed to core-go as a finding of its own.
	fd, ok := BoundFileRecord(ent)
	if !ok {
		return rowMeta{}, false
	}
	m := rowMeta{Size: int64(fd.Size)}
	if fd.ModifiedAt != nil {
		m.ModifiedAtMillis = int64(*fd.ModifiedAt)
	}
	if fd.MediaType != nil {
		m.MediaType = *fd.MediaType
	}
	return m, true
}

// filesPlaneRows reads the person's files: the record a path BINDS
// first, and this repo's older `doc/*` records second.
//
// ⚠ **Two record types on one plane is a transition, not a design.**
// F-2 is the convention's record and is what [WriteFilesFile] writes;
// the `doc/*` records are the mount road's, they predate the
// convention, and a folder that was browsed before the create verb
// existed can hold them. Both are decoded **type-first** (F-8) rather
// than by trying decoders until one fits — this tree has measured a
// `doc/*` markdown record decoding cleanly as a `local/files/file`,
// with the correct size, which is how a reader reads one record as
// another and never finds out.
//
// ⛔ **The binding is read with [BoundFileRecord] and not with F-2's
// decoder alone** — which is the same correction [localFilesRows.Decode]
// above already carries, made here on 2026-12-24 after it cost a second
// outage in the same file. This gated on `filesplane.FileType` alone,
// so when FILES Amendment 14 made a mounted path bind
// `app/file-bundle/file` every row of a MOUNTED folder fell through to
// the `doc/*` arm, failed to decode there, and was dropped: the files
// were bound in the tree, listed by the bridge, and invisible in the
// folder that contained them. **A plane that gates on one tag breaks
// the day the kernel adds another**, and it breaks by losing rows
// rather than by erroring — see the ⛔ note on [BoundFileRecord].
//
// ⚠ The gate is [IsFilesPlaneFileType] — F-2's tag and the bundle
// entry — and **not** the broad [IsBoundFileType], which also admits the
// machine plane's `local/files/file`. Reaching for the broad one here is
// the obvious fix and it is wrong: it makes this adapter decode the other
// plane's record, which is what `TestRowAdaptersDoNotCrossDecode` exists
// to refuse, and that test caught it the same session.
//
// `modified_at` comes only from F-2's field, which is *the writer's*
// declaration of when the content changed. A disk's mtime is the disk's
// fact and a folder with no mount has no such fact, so 0 here means
// "not recorded" — which is what the renderer already treats it as,
// rather than as the epoch. ⚠ An Amendment 14 bundle entry carries
// **no size, media type or time at all** (§2), so a mounted row's size
// is 0 for the same reason and means the same thing; the size a person
// sees for those comes from the blob, at the byte leg, not from here.
type filesPlaneRows struct{}

func (filesPlaneRows) Plane() string { return "files" }

func (filesPlaneRows) Decode(ent entity.Entity) (rowMeta, bool) {
	if IsFilesPlaneFileType(ent.Type) {
		fd, ok := BoundFileRecord(ent)
		if !ok {
			return rowMeta{}, false
		}
		m := rowMeta{Size: int64(fd.Size)}
		if fd.MediaType != nil {
			m.MediaType = *fd.MediaType
		}
		if fd.ModifiedAt != nil {
			m.ModifiedAtMillis = int64(*fd.ModifiedAt)
		}
		return m, true
	}
	dd, err := DocFileDataFromEntity(ent)
	if err != nil {
		return rowMeta{}, false
	}
	return rowMeta{Size: dd.Size, MediaType: dd.MediaType}, true
}

// --- folders -------------------------------------------------------------

// CreateFilesFolder mints a folder id and binds its record at
// `files/{id}/.folder`.
//
// No directory is created, nothing is stat-ed, and no mount is involved.
// That is the entire point: this is row one of
// `DIRECTION-FILES-AND-FOLDERS.md` §4's table — *"notes I keep in the
// system; no disk anywhere"* — which was inexpressible before this
// function existed.
//
// ⚠ **It takes a label and NOT an id**, which is the F-1 adoption and not
// a convenience. The id is minted here, carries ≥128 bits, and never
// changes; a caller-supplied id is the hole a label-derived or
// root-name-derived id walks through, and that is exactly what this
// package's own `workbench.FolderID` does for the other (relationship)
// object. To bind a folder whose id already exists elsewhere — one that
// arrived by `pull`, or a restore — use [BindFilesFolder].
func CreateFilesFolder(st *Store, label string) (filesplane.Folder, error) {
	if st == nil {
		return filesplane.Folder{}, fmt.Errorf("CreateFilesFolder: nil store")
	}
	id, err := filesplane.MintFolderID()
	if err != nil {
		return filesplane.Folder{}, err
	}
	return BindFilesFolder(st, id, label)
}

// BindFilesFolder binds a folder record for an id the caller already
// holds — a folder that arrived by `pull`, or one being restored.
//
// An existing folder is an error rather than a silent overwrite: a create
// that quietly adopted an existing folder would make "new" and "open" the
// same verb, and the operator would have no way to find out which one
// happened.
//
// ⚠ It does NOT mint, so it is the wrong entry point for a new folder of
// the person's own — see [CreateFilesFolder]. It validates the id as a
// path segment but cannot check F-1's entropy floor, because an id that
// arrived from another device is that device's to have minted properly.
func BindFilesFolder(st *Store, id, label string) (filesplane.Folder, error) {
	if st == nil {
		return filesplane.Folder{}, fmt.Errorf("BindFilesFolder: nil store")
	}
	if err := filesplane.ValidateFolderID(id); err != nil {
		return filesplane.Folder{}, err
	}
	path := filesplane.FolderPath(id)
	if _, exists := st.Get(path); exists {
		return filesplane.Folder{}, fmt.Errorf("a folder already exists at %s", path)
	}
	f := filesplane.Folder{ID: id, Record: filesplane.FolderData{Label: label}}
	if _, err := st.Put(path, filesplane.FolderType, f.Record); err != nil {
		return filesplane.Folder{}, fmt.Errorf("bind folder at %s: %w", path, err)
	}
	return f, nil
}

// LoadFilesFolder reads the folder record at `files/{id}/.folder`.
//
// The three outcomes are kept distinct — found, absent, and present but
// undecodable — because a surface that renders the last two identically
// is lying about one of them (AP33, and the same reasoning `SetRoot`
// gives for refusing a missing mount instead of showing an empty list).
func LoadFilesFolder(st *Store, id string) (filesplane.Folder, bool, error) {
	if st == nil {
		return filesplane.Folder{}, false, fmt.Errorf("LoadFilesFolder: nil store")
	}
	path := filesplane.FolderPath(id)
	ent, ok := st.Get(path)
	if !ok {
		return filesplane.Folder{}, false, nil
	}
	fd, err := filesplane.FolderDataFromEntity(ent)
	if err != nil {
		return filesplane.Folder{ID: id}, true,
			fmt.Errorf("folder at %s did not decode: %w", path, err)
	}
	return filesplane.Folder{ID: id, Record: fd}, true, nil
}

// ListFilesFolders returns every folder in the plane, ID-ordered.
//
// It lists folder RECORDS, not every path under `files/`: a folder
// holding a thousand files is one row here. Since F-1 the record is a
// `.folder` *inside* each folder's prefix, so this selects on that name
// rather than on depth — [filesplane.IsFolderRecordPath] is the one place
// that layout is known.
//
// ⚠ **A folder with files and no record is still a folder, and is
// listed.** F-1 permits it (*"a host MAY show the id when a folder has no
// record"*) and F-11 makes it reachable: a `pull` can deliver a file
// before the record, and a reader that showed nothing until the record
// landed would report an empty plane during every first sync. Such a
// folder renders as its id, which is what [filesplane.Folder.Display]
// returns for an empty label.
func ListFilesFolders(st *Store) []filesplane.Folder {
	if st == nil {
		return nil
	}
	byID := map[string]filesplane.Folder{}
	for _, e := range st.List(filesplane.Prefix) {
		if id, isRecord := filesplane.IsFolderRecordPath(e.Path); isRecord {
			ent, ok := st.Get(e.Path)
			if !ok {
				continue
			}
			fd, err := filesplane.FolderDataFromEntity(ent)
			if err != nil {
				// F-8: a reader checks the type before decoding. A path a
				// sync can deliver to holds whatever was delivered, so a
				// foreign entity at a record address is not a folder
				// record — but the folder's prefix still exists, so keep
				// the id without inventing a label for it.
				if _, seen := byID[id]; !seen {
					byID[id] = filesplane.Folder{ID: id}
				}
				continue
			}
			byID[id] = filesplane.Folder{ID: id, Record: fd}
			continue
		}
		// Any other path inside the plane establishes that its folder
		// EXISTS, without saying anything about its label.
		//
		// ⚠ Both the helper and `RelativeUnder` are used, and the pairing
		// is AP58: `Store.List` returns PEER-QUALIFIED paths, so the id
		// comes from a helper that handles both spellings and the
		// depth check comes from the one that strips the qualification.
		// An earlier version of this loop used neither correctly and
		// reported ZERO folders on a peer that had them.
		id, ok := filesplane.FolderIDFromPath(e.Path)
		if !ok {
			continue
		}
		if rel, under := RelativeUnder(e.Path, filesplane.Prefix); under && rel == id {
			// `files/{id}` with nothing under it. Before F-1 this was
			// where the record lived; it is not a folder now, and the
			// migration below moves it rather than this listing adopting
			// it silently.
			continue
		}
		if _, seen := byID[id]; !seen {
			byID[id] = filesplane.Folder{ID: id}
		}
	}
	out := make([]filesplane.Folder, 0, len(byID))
	for _, f := range byID {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// MigrateFilesFolderRecords moves pre-F-1 folder records from
// `files/{id}` to `files/{id}/.folder`, re-typing them to
// `app/files/folder` and dropping the `id` and `created_at_millis`
// members.
//
// ⚠ **It reads the record back from the store after writing it**, rather
// than trusting the `Put`. These are a person's folders; the label is the
// only thing the record carries, and a migration that wrote a record the
// reader cannot decode would present every migrated folder as unnamed
// with the original already removed. The read-back is the difference
// between a failed migration and a silent one.
//
// It is idempotent and safe to run on a tree that has never held the old
// shape: with nothing at the old address it reports nothing moved.
func MigrateFilesFolderRecords(st *Store) (moved []string, problems []string) {
	if st == nil {
		return nil, nil
	}
	// Collect first. The loop writes and removes inside the plane, and
	// iterating a listing while mutating what it enumerates is how a
	// migration skips an entry.
	type candidate struct{ id, oldPath string }
	var todo []candidate
	for _, e := range st.List(filesplane.Prefix) {
		rel, under := RelativeUnder(e.Path, filesplane.Prefix)
		if !under || rel == "" || strings.Contains(rel, "/") {
			continue
		}
		todo = append(todo, candidate{id: rel, oldPath: filesplane.Prefix + rel})
	}
	sort.Slice(todo, func(i, j int) bool { return todo[i].id < todo[j].id })

	for _, c := range todo {
		ent, ok := st.Get(c.oldPath)
		if !ok {
			continue
		}
		// Only the OLD folder type migrates. Anything else at this
		// address is a foreign entity (F-8) and moving it would be
		// inventing a folder out of whatever a sync delivered.
		if ent.Type != legacyFilesFolderType {
			problems = append(problems,
				fmt.Sprintf("%s holds a %s, not a %s — left alone", c.oldPath, ent.Type, legacyFilesFolderType))
			continue
		}
		var legacy legacyFolderData
		if err := ecf.Decode(ent.Data, &legacy); err != nil {
			problems = append(problems, fmt.Sprintf("%s did not decode: %v — left alone", c.oldPath, err))
			continue
		}
		newPath := filesplane.FolderPath(c.id)
		if _, exists := st.Get(newPath); exists {
			problems = append(problems,
				fmt.Sprintf("%s would migrate to %s, which already exists — left alone", c.oldPath, newPath))
			continue
		}
		if _, err := st.Put(newPath, filesplane.FolderType, filesplane.FolderData{Label: legacy.Label}); err != nil {
			problems = append(problems, fmt.Sprintf("bind %s: %v — %s left in place", newPath, err, c.oldPath))
			continue
		}
		// READ BACK before removing the original. R8 governs a person's
		// bytes and this is the only copy of the label.
		readBack, found, err := LoadFilesFolder(st, c.id)
		if err != nil || !found || readBack.Record.Label != legacy.Label {
			problems = append(problems, fmt.Sprintf(
				"%s was written but does not read back as the same label (found=%v err=%v) — %s left in place",
				newPath, found, err, c.oldPath))
			continue
		}
		st.Remove(c.oldPath)
		moved = append(moved, c.oldPath+" -> "+newPath)
	}
	sort.Strings(problems)
	return moved, problems
}

// The pre-F-1 shape, kept only so the migration can read what it is
// migrating. Nothing else may use these — the live shape is
// `filesplane.FolderData`.
const legacyFilesFolderType = "doc/files-folder"

type legacyFolderData struct {
	ID              string `cbor:"id"`
	Label           string `cbor:"label,omitempty"`
	CreatedAtMillis int64  `cbor:"created_at_millis,omitempty"`
}

// --- the explorer, bound to a folder instead of a mount -----------------

// SetFolder binds the explorer to a folder of the person's files,
// replacing any previous binding.
//
// This is [FileExplorerModel.SetRoot]'s counterpart for the other plane,
// and the comparison is the finding: SetRoot's only disk-dependent step
// is reading a mount config to learn a prefix and a filesystem root.
// Here the prefix is derived from the folder ID and there is no
// filesystem root, so everything downstream — the seed from
// `Store.List`, the subscription, navigation, the folder-row inference —
// is reached unchanged.
//
// Unlike a mount, this plane has ONE layer. A mount has a source layer
// (`local/files/{root}/`, the watcher's records) and a target layer
// (`docs/…`, the ingested documents), and the gap between them is the
// thing the explorer was built to show. In the `files/` plane the
// document entity IS the file: there is nothing to ingest and no gap to
// report, so the model is told the layers are unified rather than being
// handed a second prefix equal to the first. A duplicated prefix would
// have meant two subscriptions over one prefix and a second presence set
// that goes stale on the first write.
//
// A folder that does not exist is an error, not an empty listing, for
// SetRoot's reason: "no such folder" and "a folder with no files" are
// different claims.
func (m *FileExplorerModel) SetFolder(folderID string) error {
	// Detach BEFORE the lock — see Close for why cancelling under it
	// deadlocks against the SDK's delivery goroutine.
	m.detachSubscriptions()

	if err := filesplane.ValidateFolderID(folderID); err != nil {
		m.mu.Lock()
		m.resetBindingLocked()
		m.bindErr = err.Error()
		m.mu.Unlock()
		return err
	}

	m.mu.Lock()
	m.resetBindingLocked()
	m.root = folderID
	m.rows = filesPlaneRows{}
	m.unifiedLayer = true

	folderPath := filesplane.FolderPath(folderID)
	ent, ok := m.store.Get(folderPath)
	if !ok {
		m.bindErr = "no folder named " + folderID + " (nothing at " + folderPath + ")"
		err := fmt.Errorf("%s", m.bindErr)
		m.mu.Unlock()
		return err
	}
	if ent.Type != filesplane.FolderType {
		m.bindErr = folderPath + " holds a " + ent.Type + ", not a " + filesplane.FolderType
		err := fmt.Errorf("%s", m.bindErr)
		m.mu.Unlock()
		return err
	}
	if _, decErr := filesplane.FolderDataFromEntity(ent); decErr != nil {
		m.bindErr = "folder did not decode: " + decErr.Error()
		err := fmt.Errorf("%s", m.bindErr)
		m.mu.Unlock()
		return err
	}

	// No FilesystemRoot: there is no host directory, and leaving the
	// field empty is what tells a renderer so. The target prefix is the
	// source prefix because the layers are unified; it is set so that a
	// row's TargetPath is addressable, not to drive a second index.
	m.sourcePrefix = filesplane.ContentPrefix(folderID)
	m.targetPrefix = m.sourcePrefix
	sourcePrefix := m.sourcePrefix
	// F-1's record lives INSIDE this prefix, so it is in everything the
	// prefix enumerates and is not a file. See recordRel.
	m.recordRel = filesplane.FolderRecordName

	for _, e := range m.store.List(sourcePrefix) {
		if rel, under := RelativeUnder(e.Path, sourcePrefix); under && rel != "" && !m.isNotAFileLocked(rel) {
			m.source[rel] = struct{}{}
		}
	}
	m.mu.Unlock()

	// Subscribe OUTSIDE the lock, for SetRoot's reason: OnPrefixChange
	// may deliver its seed synchronously on this goroutine.
	cancel := m.store.OnPrefixChange(sourcePrefix, m.onSourceEvent)
	m.mu.Lock()
	m.cancelSource = cancel
	m.mu.Unlock()
	return nil
}

// resetBindingLocked clears every per-binding field. Caller holds the
// lock.
//
// Extracted because SetRoot and SetFolder must clear the SAME set, and
// the failure mode of two hand-maintained copies is a field that one
// path forgets — leaving, say, `unifiedLayer` true after rebinding to a
// mount, which would report every un-ingested file as ingested.
func (m *FileExplorerModel) resetBindingLocked() {
	m.root = ""
	m.dir = ""
	m.filesystemRoot = ""
	m.sourcePrefix = ""
	m.targetPrefix = ""
	m.include, m.exclude = nil, nil
	m.source = map[string]struct{}{}
	m.target = map[string]struct{}{}
	m.sizes = map[string]int64{}
	m.bindErr = ""
	m.rows = localFilesRows{}
	m.unifiedLayer = false
	m.recordRel = ""
}
