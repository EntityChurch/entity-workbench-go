// Package filesplane carries this repo's vocabulary for **the person's
// files** — the `files/` plane that `GUIDE-PEER-CONCERNS-AND-NAMESPACES`
// §4.2a specifies and that nothing in this tree authored before this
// package existed.
//
// # The distinction this package exists to hold
//
// §4.2a draws a line that is easy to miss because both sides have
// similar-sounding names, and it writes the second half as a warning:
//
//	files/            a person's own content, with THE PEER as authority
//	imports/{stamp}/  a subgraph that arrived, staged until placed
//	local/files/{r}/  a host filesystem subtree, with THE DISK as authority
//
// `local/files/` is reached through the local-files handler and is *the
// machine's* files. This package is the other plane: entities the peer is
// the authority for, which outlive any application and any disk.
//
// A folder here is **not** a directory. It has no path on any host, it
// needs no mount, and it is meaningful on a peer that has no filesystem
// at all. A mount is a separate, optional binding of a folder to a host
// directory — that is `DOMAIN-LOCAL-FILES`' job and it is not this
// package's.
//
// # The invariant, and it is checked
//
// **No file in this package may import a filesystem.** Not `os`, not
// `io/fs`, not `path/filepath`, not `syscall`. The whole claim of the
// `files/` plane is that the nouns do not need a disk underneath them,
// and an import is how that claim would quietly stop being true.
// `TestVocabularyNeedsNoFilesystem` enforces it by parsing this
// directory, so it fails in the ordinary sweep rather than at a
// cross-compile somebody remembers to run.
//
// Note `path` IS permitted and `path/filepath` is not: tree paths are
// always forward-slashed and are not host paths. That is the entire
// difference, and conflating the two is how a host separator reaches a
// wire path.
//
// # ⚠ Provisional surface — this is a spike
//
// `FolderType`'s tag and `FolderData`'s shape are **ours, proposed, and
// not ruled**. Arch has specified the `files/` plane's *addresses* and
// its two MUSTs; it has not specified a folder entity, and
// `DIRECTION-FILES-AND-FOLDERS.md` §7 records "does a folder need its own
// entity, or is a prefix plus a label enough?" as genuinely open. This
// package takes the position that it does, so that the question can be
// answered by something that runs. Per AGENTS-STANDARD that is the
// sanctioned route — spike a POC and feed it back as a proposal — and the
// tag lives in our own application namespace (`doc/*`, beside
// `doc/markdown-file`) precisely so it cannot be mistaken for ruled
// kernel or extension surface.
package filesplane

import (
	"errors"
	"fmt"
	"strings"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
)

const (
	// Prefix is the plane's root, relative to the peer. On a shared peer
	// the person's files nest under their identity
	// (`storage/{identity}/files/`, §4.2a) — that nesting is the shared
	// peer's concern and is deliberately not baked in here, because a
	// single-person peer must not pay for it.
	Prefix = "files/"

	// ImportsPrefix is the staging plane. §4.2a carries a MUST that an
	// arrived subgraph lands here and never directly in `files/`, so that
	// *I made this* stays distinguishable from *this showed up* until the
	// person places it.
	//
	// ⚠ Declared, NOT implemented. Nothing in this tree writes it yet.
	// It is named here so that the next reader finds the address rather
	// than inventing a different one, and so the gap is visible instead
	// of being an absence nobody can see.
	ImportsPrefix = "imports/"

	// FolderType is the folder entity's type tag. Provisional — see the
	// package doc.
	FolderType = "doc/files-folder"
)

// FolderData is one folder of the person's files.
//
// Compare `workbench.FolderData`, which is the *shared-folder
// relationship* record and whose `Path` and `Root` are mandatory — it
// cannot name a folder that has no host directory. That is the weld this
// type exists without: there is no path here, and there is no mount.
// Whether a folder is materialized anywhere, and whether it is shared
// with anyone, are separate optional bindings that name a folder by ID.
type FolderData struct {
	// ID is the stable identifier and the path segment under Prefix.
	ID string `cbor:"id"`

	// Label is what a person calls it. Unlike a mount's label there is no
	// basename to default to — a folder with no disk has no basename —
	// so an empty Label means "render the ID", not "derive one".
	Label string `cbor:"label,omitempty"`

	// CreatedAtMillis is Unix MILLISECONDS, 0 when unrecorded.
	//
	// The unit is in the name for the reason `ExplorerEntry` gives:
	// seconds-vs-milliseconds is silent on this side and throws on the
	// renderer's, above year 9999.
	CreatedAtMillis int64 `cbor:"created_at_millis,omitempty"`
}

// ToEntity encodes the folder as an entity of type [FolderType].
func (d FolderData) ToEntity() (entity.Entity, error) {
	raw, err := ecf.Encode(d)
	if err != nil {
		return entity.Entity{}, fmt.Errorf("encode %s: %w", FolderType, err)
	}
	return entity.NewEntity(FolderType, cbor.RawMessage(raw))
}

// FolderDataFromEntity decodes a folder entity.
//
// It refuses a different type rather than decoding whatever happens to
// fit: `files/{id}` is a path a sync could deliver anything to, and a
// permissive decode would render a foreign entity as an empty folder.
func FolderDataFromEntity(ent entity.Entity) (FolderData, error) {
	if ent.Type != FolderType {
		return FolderData{}, fmt.Errorf("expected %s, got %s", FolderType, ent.Type)
	}
	var d FolderData
	if err := ecf.Decode(ent.Data, &d); err != nil {
		return FolderData{}, fmt.Errorf("decode %s: %w", FolderType, err)
	}
	return d, nil
}

// ErrInvalidFolderID is the sentinel for a malformed folder ID.
var ErrInvalidFolderID = errors.New("filesplane: invalid folder id")

// ValidateFolderID refuses an ID that cannot be a single tree-path
// segment.
//
// This is the refusal `mount <dir> <prefix>` does not have: that verb
// takes its prefix positionally with no default and no check, which is
// how a person's content can land in an application namespace — the exact
// case §4.2a's first MUST exists to stop. The address here is not a
// caller's choice, so there is nothing to get wrong.
func ValidateFolderID(id string) error {
	switch {
	case id == "":
		return fmt.Errorf("%w: empty", ErrInvalidFolderID)
	case strings.ContainsRune(id, '/'):
		return fmt.Errorf("%w: %q contains a separator; a folder id is ONE segment", ErrInvalidFolderID, id)
	case id == "." || id == "..":
		return fmt.Errorf("%w: %q is a relative-path segment", ErrInvalidFolderID, id)
	case strings.TrimSpace(id) != id:
		return fmt.Errorf("%w: %q is surrounded by whitespace", ErrInvalidFolderID, id)
	}
	// A control byte in a tree path is not renderable and not loggable
	// without escaping; refuse at the boundary rather than downstream.
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: %q holds a control character", ErrInvalidFolderID, id)
		}
	}
	return nil
}

// FolderPath is where the folder entity binds: `files/{id}`.
func FolderPath(id string) string { return Prefix + id }

// ContentPrefix is the prefix every file in the folder sits under:
// `files/{id}/`. The trailing slash is part of it — a prefix without one
// matches a sibling folder whose ID shares a leading substring.
func ContentPrefix(id string) string { return Prefix + id + "/" }

// FilePath is where one file binds: `files/{id}/{rel}`.
//
// rel is a forward-slashed path relative to the folder and may contain
// separators — nested folders inside a folder are inferred from the paths
// beneath it, exactly as the explorer already infers them, with no entity
// per level.
func FilePath(id, rel string) string {
	return ContentPrefix(id) + strings.TrimPrefix(rel, "/")
}

// RelativeToFolder returns the folder-relative path of a tree path, and
// whether it is inside the folder at all.
//
// The folder's own entity path (`files/{id}`, no trailing slash) reports
// false: the folder is not a file in itself, and a caller that let it
// through would list the folder as its own first child.
func RelativeToFolder(path, id string) (string, bool) {
	p := strings.TrimPrefix(path, "/")
	cp := ContentPrefix(id)
	if !strings.HasPrefix(p, cp) {
		return "", false
	}
	rel := strings.TrimPrefix(p, cp)
	if rel == "" {
		return "", false
	}
	return rel, true
}

// FolderIDFromPath pulls the folder ID out of any path inside the plane,
// returning false for a path that is not in it.
func FolderIDFromPath(path string) (string, bool) {
	p := strings.TrimPrefix(path, "/")
	if !strings.HasPrefix(p, Prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(p, Prefix)
	if rest == "" {
		return "", false
	}
	if idx := strings.Index(rest, "/"); idx >= 0 {
		rest = rest[:idx]
	}
	if rest == "" {
		return "", false
	}
	return rest, true
}
