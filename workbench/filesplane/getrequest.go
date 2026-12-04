package filesplane

import (
	"fmt"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
)

// A5-1's byte-road params, and **the type we were missing rather than the
// type we were spelling wrongly.**
//
// # ⛔ What was wrong, found by the first cross-implementation folder run
//
// `entity-browser-rust` ran one folder between their peer and our shipped
// `entity-shell` on 2026-11-28 and the byte leg came back red one way, with
// their holder answering every ask of ours:
//
//	400 invalid_params: expected app/files/get-request,
//	                    got system/content/get-request
//
// **We had been sending `types.ContentGetRequestData{Hashes}`** — the
// kernel's type for `system/content:get`, `EXTENSION-CONTENT` §6.2 — **for a
// §4.2 handler operation.** The two are different operations with different
// inputs, and reading §4.2 makes the distinction plain:
//
//   - **§6.2 `system/content:get`** is the *system* content handler's road.
//     Its params are `{hashes}`, and core-go's `ContentGetRequestData` is
//     exactly right for it. Nothing is wrong in the kernel.
//   - **§4.2 `<handler-uri>:get-request`** is the *handler's* road — ours is
//     `app/files:get-request` (A5-1) — and its input is **`{blob_hash,
//     hashes}`**. A5-1 restates it: *"`EXTENSION-CONTENT` §4.2:
//     `{blob_hash, hashes}` → `system/content/content-response`"*.
//
// ⇒ The defect was reusing a system type for a handler operation, and the
// missing `blob_hash` was its visible symptom.
//
// # Why this type's NAME is ours to mint, and why it is not `system/content/…`
//
// **§4.2 gives the input's fields and no name for it.** That is a real
// ambiguity and both hosts had to guess; browser-rust minted
// `app/files/get-request` and we reached for §6.2's name.
//
// ⭐ **The spec's own asymmetry settles it, and it settles it in THEIR
// favour.** §4.2's schema block names the output and only the output:
// `output_type: "system/content/content-response"`, with the prose *"The
// response reuses `system/content/content-response` (§6.2)"*. **It says
// "reuses" of the response and says nothing of the kind about the input** — a
// document that meant the input to be reused too had the sentence open in
// front of it and did not write it. A handler-specific input beside a reused
// response is also what §4.2's whole framing describes: the operation is the
// handler's (`get-request` is *"not a system-level op"*), and the `found` /
// `missing` answer is the system's.
//
// ⚠ **So we adopt `app/files/get-request`, which is not our guess — it is
// theirs, and we think the evidence favours it over the one we had.** It is
// also the convention's own naming argument for the *handler* name applied to
// the handler's own type: *"the record types are `app/files/*`, and a handler
// beside its types is the core's own shape."* Routed to arch with that
// reading; if arch rules the other way it is one constant here.
const GetRequestType = "app/files/get-request"

// GetRequestData is `app/files:get-request`'s input, `EXTENSION-CONTENT`
// §4.2's `{blob_hash, hashes}`.
type GetRequestData struct {
	// BlobHash is the `system/content/blob` the caller believes the file's
	// record binds — the file record's `content`.
	//
	// ⭐ **It is a DECLARATION the holder cross-checks, never an authority.**
	// A5-1 step 2: *"The record's `content` is not `blob_hash` … that hash is
	// inadmissible, and it is answered exactly as a hash not held."* So the
	// holder's admission set comes from the record at the resource path, and
	// `blob_hash` is what lets the holder say *you are asking about a version
	// of this file I have moved past* instead of silently serving the current
	// one. §4.2 puts it the same way: it *"enables the handler to validate
	// chunk ownership efficiently"*.
	//
	// ⚠ **Which is why a holder that ignores it can still be conformant**, as
	// ours was: `admissibleForRecord` derives blob and chunks from the bound
	// record alone, so no caller-supplied hash ever widened what we serve.
	// Sending it is still required — the params shape is A5-1's, and a
	// conformant holder is entitled to refuse params that are not.
	BlobHash hash.Hash `cbor:"blob_hash"`
	// Hashes are the chunk hashes being asked for — or the blob itself, on
	// the first round, before its chunk list is known here.
	Hashes []hash.Hash `cbor:"hashes"`
}

// ToEntity encodes the params as an `app/files/get-request`.
func (d GetRequestData) ToEntity() (entity.Entity, error) {
	raw, err := ecf.Encode(d)
	if err != nil {
		return entity.Entity{}, fmt.Errorf("encode %s: %w", GetRequestType, err)
	}
	return entity.NewEntity(GetRequestType, cbor.RawMessage(raw))
}

// GetRequestDataFromParams decodes `get-request` params.
//
// ✏️ **The tolerance this function used to document is GONE, and the reason it
// existed is the reusable part.** It read *"deliberately TOLERANT of the type
// tag, and of a missing `blob_hash` … the tag is unspecified, so refusing an
// unexpected one makes an ambiguity fatal"*, and it ended with the condition
// for its own removal: **"do not add a tag check here without a spec sentence
// to cite."** The sentence landed on 2026-11-28 (FILES **A12-1**): the type is
// `app/files/get-request`, `blob_hash` is required, and a handler refuses
// anything else with `400 invalid_params`. [workbench.FilesGetRequest] is
// where the two refusals are applied, because the type tag lives on the params
// *entity* and this function only ever sees its bytes.
//
// ⭐ **Being strict about a field the spec states and liberal about a name it
// does not was the right posture while the ambiguity was open** — it is what
// let a counterpart spelling the tag the other way read our folders at all,
// and the run that produced the ruling happened over that tolerance.
//
// It still returns whether a `blob_hash` was supplied: the caller refuses the
// absent case under A12-1, and A5-1's cross-check reads the flag rather than
// assuming it.
func GetRequestDataFromParams(data []byte) (d GetRequestData, declared bool, err error) {
	if len(data) == 0 {
		return d, false, nil
	}
	if err := ecf.Decode(data, &d); err != nil {
		return d, false, err
	}
	return d, !d.BlobHash.IsZero(), nil
}
