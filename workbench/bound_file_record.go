package workbench

import (
	"go.entitychurch.org/entity-core-go/core/entity"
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
	return t == filesplane.FileType || t == localfiles.TypeFile
}

// BoundFileTypes names the tags [IsBoundFileType] admits, for a refusal
// message that has to say what it wanted. It lives here so a caller does
// not have to name the v1.5 type itself — which is what
// `TestOnlyDocumentedSitesUseTheV15FileDecoder` is checking, and it caught
// exactly that reference in an error string.
var BoundFileTypes = filesplane.FileType + " or " + localfiles.TypeFile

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
	}
	return filesplane.FileData{}, false
}
