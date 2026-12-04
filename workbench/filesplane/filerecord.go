package filesplane

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"golang.org/x/text/unicode/norm"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
)

// F-2's record, and F-4's names.
//
// # ⛔ What this type is NOT, which is the whole of F-2
//
// A file record is **its bytes, and nothing a disk observed**:
//
//	app/files/file := {content, size, media_type?, modified_at?}
//
// There is no `path`, no `name`, no `kind`, no permission bit and no
// *written* flag — **and the file's name is the last segment of the path
// it is bound at**, which is why a copy is one new binding of the same
// entity, a rename is a re-bind, and two identical files are one entity.
//
// The reason is not economy. A disk's modification time, a root-relative
// path and a guessed media type are each true of one device and false of
// the next, so *a record carrying any of them is a different entity on
// every device that holds the same bytes*. Two replicas of one folder
// then disagree about a file neither changed, and versioning records a
// version for it. Where a bridge needs those values it keeps them in its
// own host-local record (`DOMAIN-LOCAL-FILES` L-1), never here.
//
// ⚠ **Compare `workbench.DocFileData`, which carries five of them**
// (`path`, `title`, `language`, `kind`, and an extension-table
// `media_type`). That is not a violation — it is the *mount* road's
// record and it predates this convention — but it is the shape this
// plane must not adopt. This plane had never written a file record
// before this type existed, so it carries **no migration debt**, and it
// keeps that only while every writer here writes this type.
//
// # `media_type` and `modified_at` are DECLARATIONS, not observations
//
// An app that saved a file knows its media type; a writer knows when it
// changed the content. ⛔ **A host that infers a media type from an
// extension MUST NOT write the guess into the record** — two hosts'
// extension tables differ, and the same ruling is already made for *Open
// with* (`APP-CONVENTION-APPLICATION` §6.3). Inference happens at
// display time, in the renderer, off the record.
//
// Both are pointers so that **absent stays distinguishable from
// written-out**: F-10 pins this record, so an explicit value and an
// absent field are two different records of one file and a reader that
// collapsed them would report a cross-peer byte difference as sameness.
const (
	// FileType is F-2's type tag. Like [FolderType] it is a CONVENTION
	// type and not ours to respell: a reader checks the tag before
	// decoding (F-8), so a host writing a different one writes a file no
	// conformant counterpart will read as a file.
	FileType = "app/files/file"
)

// FileData is one file of the person's files, per F-2.
type FileData struct {
	// Content is the `system/content/blob` carrying the file's bytes.
	Content hash.Hash `cbor:"content"`
	// Size is the blob's `total_size`, and MUST equal it. It is not an
	// independent fact about the file — [ValidateFileAgainstBlob] is
	// where the two are held to each other.
	Size uint64 `cbor:"size"`
	// MediaType is what whoever wrote the file declared. Absent when
	// nobody declared one — never a guess from the name.
	MediaType *string `cbor:"media_type,omitempty"`
	// ModifiedAt is ms since epoch, when the WRITER changed the content.
	// Carried unchanged by every replica and every mount; never a
	// replica's own observation of when it received the bytes.
	ModifiedAt *uint64 `cbor:"modified_at,omitempty"`
}

// ErrInvalidFileRecord is the sentinel for a record this convention does
// not admit.
var ErrInvalidFileRecord = errors.New("filesplane: invalid file record")

// Validate refuses a record that cannot name bytes.
//
// A zero `content` is the one that matters: F-6 distinguishes *a record
// whose content is not delivered* — listed, with no bytes, becoming
// readable when the bytes arrive — from a record that names **no**
// content at all, which is not a file by this convention and would
// render as an empty file forever.
func (d FileData) Validate() error {
	if d.Content.IsZero() {
		return fmt.Errorf("%w: content names no blob", ErrInvalidFileRecord)
	}
	if d.MediaType != nil && *d.MediaType == "" {
		return fmt.Errorf("%w: media_type is present and empty — absent means nobody declared "+
			"one, and an empty declaration is a third state this convention does not have",
			ErrInvalidFileRecord)
	}
	return nil
}

// ToEntity encodes the file record as an entity of type [FileType].
func (d FileData) ToEntity() (entity.Entity, error) {
	raw, err := ecf.Encode(d)
	if err != nil {
		return entity.Entity{}, fmt.Errorf("encode %s: %w", FileType, err)
	}
	return entity.NewEntity(FileType, cbor.RawMessage(raw))
}

// FileDataFromEntity decodes a file record, refusing another type.
//
// ⛔ **F-8 is a MUST and this is its enforcement point.** A share can
// deliver any entity to a path, and a decoder that fits whatever fields
// happen to align reads one record as another without failing — measured
// in this tree twice: a `doc/*` markdown record decodes cleanly as a
// `local/files/file` and reports the *correct* size. **A zero-valued
// record is not the absence of a record.**
func FileDataFromEntity(ent entity.Entity) (FileData, error) {
	if ent.Type != FileType {
		return FileData{}, fmt.Errorf("expected %s, got %s", FileType, ent.Type)
	}
	var d FileData
	if err := ecf.Decode(ent.Data, &d); err != nil {
		return FileData{}, fmt.Errorf("decode %s: %w", FileType, err)
	}
	return d, nil
}

// ValidateFileAgainstBlob holds F-2's `size` MUST to the blob it names:
// *"the blob's total_size. MUST equal it."*
//
// It is a separate function from [FileData.Validate] because the record
// alone cannot answer it — the blob is in the content store, and the
// caller is the one holding it.
func ValidateFileAgainstBlob(d FileData, blobTotalSize uint64) error {
	if d.Size != blobTotalSize {
		return fmt.Errorf("%w: size %d does not equal the blob's total_size %d",
			ErrInvalidFileRecord, d.Size, blobTotalSize)
	}
	return nil
}

// ErrInvalidName is the sentinel for a name F-4 refuses.
var ErrInvalidName = errors.New("filesplane: invalid name")

// NormalizeName applies F-4 to a folder-relative path: **valid UTF-8 in
// Unicode Normalization Form C, compared as bytes.**
//
// ⚠ **It normalizes rather than refusing**, and that order is the rule:
// *"Whoever binds a name normalizes it first"* — an app's write through
// the host, a host's own surface, a bridge indexing a disk. The stated
// cost is accepted: an app that writes a decomposed name reads back the
// composed one.
//
// ⛔ **No case folding, anywhere.** `Notes` and `notes` are two files.
//
// ⛔ **And nothing stricter than `ENTITY-CORE-PROTOCOL` §1.4 plus this
// convention's own `.folder` reservation.** A host MUST NOT apply a name
// floor written for another domain — a registry local-name, a handler
// pattern — because *refusing a name another conformant host stores
// breaks replication at the seam exactly as admitting a bad one does,
// and it is harder to see: nothing fails, and a conformant counterpart's
// folder cannot be held.* A space is a naming character. So the only
// refusal here is the one F-4 names: invalid UTF-8.
//
// # Why one form, and why this one
//
// Disks disagree. One family stores a name's bytes verbatim; another
// hands back a decomposed form of a name it was given composed. A folder
// replicated between the two holds one file under two names, and each
// replica sends the other a "new" file. Pinning the form at the binding
// is what makes *the same name* mean the same bytes on every device.
func NormalizeName(rel string) (string, error) {
	if !utf8.ValidString(rel) {
		// `DOMAIN-LOCAL-FILES` §10.2's `invalid_filename`, which F-4
		// cites by name rather than inventing a second refusal.
		return "", fmt.Errorf("%w: %q is not valid UTF-8 (invalid_filename)", ErrInvalidName, rel)
	}
	return norm.NFC.String(rel), nil
}

// IsNFC reports whether a name is already in Form C.
//
// It exists for the read side, which must NOT rewrite: *"a name that
// arrives in a version is not rewritten"* — renaming a received path
// would change its trie and so its hash, so a merge that would bind a
// non-NFC name records a **conflict** at that path instead, for the
// person or the sender to resolve. A reader therefore needs to *detect*
// the condition it must not fix.
func IsNFC(name string) bool { return norm.NFC.IsNormalString(name) }

// NormalizedFilePath is [FilePath] with F-4 applied first — the entry
// point a writer uses.
//
// ⚠ **Normalize, then check the reservation, in that order.** `.folder`
// is ASCII and survives normalization unchanged, so the two orders agree
// today; they stop agreeing the moment the reserved set holds a name
// with a composable character in it, and a reservation checked before
// normalization is then bypassable by writing the decomposed spelling.
func NormalizedFilePath(id, rel string) (string, error) {
	clean, err := NormalizeName(strings.TrimPrefix(rel, "/"))
	if err != nil {
		return "", err
	}
	return FilePath(id, clean)
}
