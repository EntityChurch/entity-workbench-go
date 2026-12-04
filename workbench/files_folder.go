package workbench

import (
	"fmt"
	"sort"
	"time"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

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
	// Check the TYPE before decoding, because the kernel's decoder does
	// not. `localfiles.FileDataFromEntity` (ext/localfiles/types.go:50)
	// calls `ecf.Decode` and never looks at `ent.Type`, so it accepts any
	// entity whose CBOR happens to fit — and `local/files/file` shares
	// `path`, `size` and `content` tags with our own `doc/*` records, so
	// a markdown document decodes into a FileData CLEANLY, with a
	// plausible size.
	//
	// That is how the pre-seam explorer "worked" on this plane: not by
	// failing visibly, but by reading one record type as another and
	// getting the right answer through accidental field alignment. It
	// would have kept working until either side added or renamed a
	// field. `TestRowAdaptersDoNotCrossDecode` pins the refusal, and the
	// permissive decoder is routed to core-go as a finding of its own.
	if ent.Type != localfiles.TypeFile {
		return rowMeta{}, false
	}
	fd, err := localfiles.FileDataFromEntity(ent)
	if err != nil {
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

// filesPlaneRows reads `doc/*` — the person's files, where the document
// entity IS the file and there is no separate source layer to ingest
// from.
//
// It decodes through [DocFileDataFromEntity], which handles every
// registry doc type including markdown. There is no modification time:
// the disk's mtime is the disk's fact, and a folder with no mount has no
// such fact. Reporting 0 is correct here and the renderer already treats
// 0 as "not recorded" rather than as the epoch.
type filesPlaneRows struct{}

func (filesPlaneRows) Plane() string { return "files" }

func (filesPlaneRows) Decode(ent entity.Entity) (rowMeta, bool) {
	dd, err := DocFileDataFromEntity(ent)
	if err != nil {
		return rowMeta{}, false
	}
	return rowMeta{Size: dd.Size, MediaType: dd.MediaType}, true
}

// --- folders -------------------------------------------------------------

// CreateFilesFolder binds a new folder entity at `files/{id}`.
//
// No directory is created, nothing is stat-ed, and no mount is involved.
// That is the entire point: this is row one of
// `DIRECTION-FILES-AND-FOLDERS.md` §4's table — *"notes I keep in the
// system; no disk anywhere"* — which was inexpressible before this
// function existed.
//
// An existing folder is an error rather than a silent overwrite: a
// create that quietly adopted an existing folder would make "new" and
// "open" the same verb, and the operator would have no way to find out
// which one happened.
func CreateFilesFolder(st *Store, id, label string) (filesplane.FolderData, error) {
	if st == nil {
		return filesplane.FolderData{}, fmt.Errorf("CreateFilesFolder: nil store")
	}
	if err := filesplane.ValidateFolderID(id); err != nil {
		return filesplane.FolderData{}, err
	}
	path := filesplane.FolderPath(id)
	if _, exists := st.Get(path); exists {
		return filesplane.FolderData{}, fmt.Errorf("a folder already exists at %s", path)
	}
	fd := filesplane.FolderData{
		ID:              id,
		Label:           label,
		CreatedAtMillis: time.Now().UnixMilli(),
	}
	if _, err := st.Put(path, filesplane.FolderType, fd); err != nil {
		return filesplane.FolderData{}, fmt.Errorf("bind folder at %s: %w", path, err)
	}
	return fd, nil
}

// LoadFilesFolder reads the folder entity at `files/{id}`.
//
// The three outcomes are kept distinct — found, absent, and present but
// undecodable — because a surface that renders the last two identically
// is lying about one of them (AP33, and the same reasoning `SetRoot`
// gives for refusing a missing mount instead of showing an empty list).
func LoadFilesFolder(st *Store, id string) (filesplane.FolderData, bool, error) {
	if st == nil {
		return filesplane.FolderData{}, false, fmt.Errorf("LoadFilesFolder: nil store")
	}
	ent, ok := st.Get(filesplane.FolderPath(id))
	if !ok {
		return filesplane.FolderData{}, false, nil
	}
	fd, err := filesplane.FolderDataFromEntity(ent)
	if err != nil {
		return filesplane.FolderData{}, true,
			fmt.Errorf("folder at %s did not decode: %w", filesplane.FolderPath(id), err)
	}
	return fd, true, nil
}

// ListFilesFolders returns every folder in the plane, ID-ordered.
//
// It lists only folder ENTITIES, not every path under `files/`: a folder
// holding a thousand files is one row here. Paths with a further
// separator are therefore skipped rather than mistaken for folders whose
// IDs contain one — which `filesplane.ValidateFolderID` makes impossible
// to create, but not impossible to arrive by sync.
func ListFilesFolders(st *Store) []filesplane.FolderData {
	if st == nil {
		return nil
	}
	var out []filesplane.FolderData
	for _, e := range st.List(filesplane.Prefix) {
		rel, under := RelativeUnder(e.Path, filesplane.Prefix)
		if !under || rel == "" {
			continue
		}
		if id, _ := filesplane.FolderIDFromPath(e.Path); id != rel {
			// A path deeper than one segment: a file, not a folder.
			continue
		}
		ent, ok := st.Get(e.Path)
		if !ok {
			continue
		}
		fd, err := filesplane.FolderDataFromEntity(ent)
		if err != nil {
			// Not a folder entity (or not decodable): a foreign entity
			// bound at a folder address is possible by sync, and it is
			// not a folder of the person's files.
			continue
		}
		if fd.ID == "" {
			fd.ID = rel
		}
		out = append(out, fd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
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

	for _, e := range m.store.List(sourcePrefix) {
		if rel, under := RelativeUnder(e.Path, sourcePrefix); under && rel != "" {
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
}
