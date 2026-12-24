package workbench

import (
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/ext/filebundle"
	"go.entitychurch.org/entity-core-go/ext/localfiles"

	"entity-workbench-go/workbench/filesplane"
)

// BoundFileRecord reads the file record BOUND at a tree path, which since
// DOMAIN-LOCAL-FILES v1.6 DRAFT 4 §11a L-1 is `app/files/file`.
//
// # Why two types, and which one a caller actually meets
//
// L-1 split what had been one type into a binding and a result:
//
//   - **`app/files/file` is what every path binds** — the watcher, `put`,
//     the reverse write and `get` all bind this and nothing binds
//     `local/files/file` any more.
//   - **`local/files/file` survives as the shape of a read or write
//     RESULT only** (`ext/localfiles/operations.go`, the `fileData` built
//     before each bind), and as what a v1.5 peer that has not built L-1
//     still binds.
//
// So a caller reading an operation's RESPONSE wants
// `localfiles.FileDataFromEntity` and is correct today —
// [IngestTransformHandler] is the worked example, and it is fed by
// `local/files:read` rather than by the tree. A caller reading the TREE
// wants this function.
//
// ⛔ **Getting that distinction wrong does not fail loudly.** When L-1
// landed at the kernel, four readers here gated on
// `ent.Type != localfiles.TypeFile` and began answering *not a file* for
// every bound record. Nothing errored: a listing lost its rows, a mount's
// conflict arm stopped naming the bound version, and
// `TestReverseWindow_WatcherIngestIsNotSuppressed` reported the operator's
// edit as never arriving while the bytes were in the tree the whole time
// (core-go `ROUTING-2026-11-25-l-entity-workbench-go-your-lost-edit-is-your-row-reading-the-new-record-with-the-old-decoder-and-l-1-l-2-merges-into-dev-no-earlier-than-11-26`
// §1). **A decode that returns "absent" is indistinguishable from an
// absence** — which is why the return is a two-value form and every caller
// must decide what a false means.
//
// # The shape is F-2's, deliberately
//
// Both types decode into [filesplane.FileData] — F-2's record, *its bytes
// and nothing a disk observed*. The v1.5 type additionally carries `path`
// and `written`; both are **dropped here on purpose**. The name of a file
// is the last segment of the path it is bound at (F-4), so a caller that
// needs a path has one already — it is the key it just looked up — and a
// record-carried path is the field that makes one folder two entities on
// two devices.
//
// Type-first, never decoder-first (F-8): this tree has twice measured a
// `doc/*` markdown record decoding cleanly as a `local/files/file` and
// reporting the correct size, so trying decoders until one fits reads one
// record as another and never finds out.
// IsBoundFileType reports whether a type tag is one [BoundFileRecord]
// reads, so a caller can tell *not a file record* from *a file record
// that would not decode* and answer each differently. A caller with no
// such distinction to make should use [BoundFileRecord] alone.
func IsBoundFileType(t string) bool {
	return t == filesplane.FileType || t == localfiles.TypeFile || t == filebundle.TypeFile
}

// BoundFileTypes names the tags [IsBoundFileType] admits, for a refusal
// message that has to say what it wanted. It lives here so a caller does
// not have to name the v1.5 type itself — which is what
// `TestOnlyDocumentedSitesUseTheV15FileDecoder` is checking, and it caught
// exactly that reference in an error string.
var BoundFileTypes = filesplane.FileType + ", " + filebundle.TypeFile + " or " + localfiles.TypeFile

// IsFilesPlaneFileType reports whether a tag is a file record of **the
// person's `files/` plane** — F-2's own, or the bundle entry a mount
// binds under it since FILES Amendment 14.
//
// ⛔ **It is deliberately narrower than [IsBoundFileType], and the
// difference is `local/files/file`.** That tag is the MACHINE's plane
// (`DIRECTION-FILES-AND-FOLDERS.md` §4.2a), and the two planes carry
// similar names over unrelated records: `local/files/file` shares its
// `path`, `size` and `content` tags with this repo's `doc/*` records, so
// each decodes cleanly as the other and reports a plausible size.
// `TestRowAdaptersDoNotCrossDecode` pins the refusal in both directions,
// and it caught this exact over-widening on 2026-12-24 when the
// Amendment 14 fix to `filesPlaneRows` first reached for the broad
// predicate. **Admitting one more tag than a plane owns is how a listing
// starts reading one record as another** — the failure that whole seam
// exists to prevent.
//
// A caller reading a path's binding with no plane to respect wants
// [IsBoundFileType]; a caller rendering the `files/` plane wants this.
func IsFilesPlaneFileType(t string) bool {
	return t == filesplane.FileType || t == filebundle.TypeFile
}

// FilesPlaneFileTypes names the tags [IsFilesPlaneFileType] admits, for a
// refusal that has to say what it wanted.
var FilesPlaneFileTypes = filesplane.FileType + " or " + filebundle.TypeFile

func BoundFileRecord(ent entity.Entity) (filesplane.FileData, bool) {
	switch ent.Type {
	case filesplane.FileType:
		fd, err := filesplane.FileDataFromEntity(ent)
		if err != nil {
			return filesplane.FileData{}, false
		}
		return fd, true
	case localfiles.TypeFile:
		fd, err := localfiles.FileDataFromEntity(ent)
		if err != nil {
			return filesplane.FileData{}, false
		}
		return filesplane.FileData{
			Content:    fd.Content,
			Size:       fd.Size,
			MediaType:  fd.MediaType,
			ModifiedAt: fd.ModifiedAt,
		}, true
	case filebundle.TypeFile:
		// FILES Amendment 14: a mounted path binds a file-bundle entry,
		// because a person's folder IS a file bundle (`ext/filebundle`
		// package doc). The entry carries **`content` and `executable`
		// and nothing else** — §2 is explicit that there is no time,
		// owner, media type, size or name on it, because the path is
		// the name.
		//
		// ⚠ **So Size, MediaType and ModifiedAt come back zero here,
		// and that is the record, not a decode failure.** A caller that
		// needs a size reads the blob it names; a caller that renders a
		// media type derives it from the path's extension. The two
		// fields were never load-bearing on this road — the byte leg
		// addresses the blob by `Content` — and leaving them zero is
		// honest where inventing them is not. [filesplane.FileData.Size]
		// is `omitempty` on the wire, so a zero is an absent field
		// rather than a claim that the file is empty.
		entry, err := filebundle.Decode(ent)
		if err != nil || entry.Kind != filebundle.KindFile {
			// A link or an empty directory is a legitimate bundle entry
			// and is NOT a file: `false` here is "not a file record",
			// which is the answer a caller of this function wants, and
			// `IsBoundFileType` is what distinguishes it from a
			// malformed one.
			return filesplane.FileData{}, false
		}
		return filesplane.FileData{Content: entry.Content}, true
	}
	return filesplane.FileData{}, false
}
