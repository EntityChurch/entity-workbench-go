package workbench

// `app/files` `get-request` under a frame budget — FILES `A10-3`, arch
// `A-26f-2`, and the `deferred`/`too_large` rules of
// `PROPOSAL-A-RESPONSE-THAT-STOPS-AT-THE-FRAME-BUDGET-DEFERS-THE-REST-AND-MISSING-STAYS-TERMINAL`
// DRAFT 2 (D-1, D-2, D-5).
//
// ⭐ **WHAT THIS CATCHES THAT NOTHING ELSE COULD.** Before A10-3 this handler
// inlined whatever the record admitted — the blob plus its entire chunk
// closure — so a file larger than the connection's frame built a response the
// connection is **required to refuse on the way out**. Every layer reported
// success: the handler returned 200, the store held the bytes, the grant was
// correct, and the file simply never arrived. `FILES-OVER-ONE-FRAME` is the
// requirement; these are its unit-tier arms.
//
// ⛔ **The failure mode the budget introduces is worse than the one it fixes,
// and that is what most of this file is about.** A bounded responder that puts
// the spill in `missing` has made the file **permanently** unfetchable rather
// than merely unfetchable now, because `missing` is terminal — a caller does
// not come back for it (D-3). So `TestBudgetSpillIsDeferredNeverMissing` is
// the load-bearing assertion here, not the one about the budget being
// respected.
//
// Tier: unit (TESTING-STRATEGY) — real records, real store and index, real
// handler body, a stub connection state for the budget, no peer and no
// dispatch.

import (
	"bytes"
	"context"
	"testing"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench/filesplane"
)

// budgetState is a connection whose frame budget is whatever the test says.
//
// ⚠ **The method set is matched STRUCTURALLY by the handler**
// (`filesGetRequestFrameLimit` asserts `interface{ EffectiveFrameBudget() uint64 }`),
// which is how `workbench` reads the budget without importing `core/protocol`.
// So this stub is not a mock of an interface — it *is* the contract, and a
// rename at the kernel would make the handler silently fall back to its
// default. `TestBudgetStubIsActuallyConsulted` is what makes that visible
// instead of turning every budget test green for the wrong reason.
type budgetState struct{ budget uint64 }

func (b budgetState) EffectiveFrameBudget() uint64 { return b.budget }

// getWithBudget drives the handler with a declared frame budget, in A12-1's
// params shape — `app/files/get-request` with the record's `blob_hash`, which
// is required since 2026-11-28 and which this rig sent neither of before.
func (r *byteRig) getWithBudget(path string, hashes []hash.Hash, budget uint64) *handler.Response {
	r.t.Helper()
	params, err := filesplane.GetRequestData{BlobHash: r.blobAt[path], Hashes: hashes}.ToEntity()
	if err != nil {
		r.t.Fatalf("params: %v", err)
	}
	resp, err := FilesGetRequest(context.Background(), &handler.Request{
		Path:      FilesHandlerPattern,
		Operation: FilesGetRequestOp,
		Params:    params,
		Context: &handler.HandlerContext{
			Store:           r.cs,
			LocationIndex:   r.li,
			HandlerPattern:  FilesHandlerPattern,
			Origin:          handler.OriginPeer,
			LocalPeerID:     byteHandlerPeerID,
			Resource:        &types.ResourceTarget{Targets: []string{path}},
			ConnectionState: budgetState{budget: budget},
		},
	})
	if err != nil {
		r.t.Fatalf("FilesGetRequest: %v", err)
	}
	return resp
}

func decodeFilesGetResponse(t *testing.T, resp *handler.Response) types.ContentGetResponseData {
	t.Helper()
	var out types.ContentGetResponseData
	if err := ecf.Decode(resp.Result.Data, &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

// TestBudgetStubIsActuallyConsulted proves the structural match holds, so
// every other test in this file is measuring the budget it declared.
//
// It asserts the NEGATIVE: with a budget smaller than one chunk, something has
// to give. A handler that ignored the stub would serve everything and this
// fails.
func TestBudgetStubIsActuallyConsulted(t *testing.T) {
	rig := newByteRig(t)
	blob, chunks := rig.writeFile("aa", "big.bin", largeBody())
	if len(chunks) == 0 {
		t.Fatal("fixture: expected a chunked blob")
	}

	// A budget at the margin floors the limit at 1 byte, so no entity fits.
	resp := rig.getWithBudget("files/aa/big.bin", []hash.Hash{blob}, 1)
	got := decodeFilesGetResponse(t, resp)
	if len(got.Found) != 0 {
		t.Fatalf("a 1-byte budget served %d entit(ies) — the budget is not being read; "+
			"check filesGetRequestFrameLimit's structural interface against the kernel",
			len(got.Found))
	}
	if len(got.TooLarge) != 1 || got.TooLarge[0] != blob {
		t.Fatalf("an entity that cannot fit any budget must be too_large (D-5); got %+v", got.TooLarge)
	}
	// D-5: too_large is a SUBSET of missing, so a caller that does not know
	// the field still reads a terminal answer rather than waiting forever.
	if len(got.Missing) != 1 || got.Missing[0] != blob {
		t.Fatalf("too_large must also appear in missing (D-5); missing=%+v", got.Missing)
	}
}

// TestBudgetSpillIsDeferredNeverMissing is the one that matters.
//
// Two chunks requested, a budget that fits one. The second MUST be `deferred`
// — and MUST NOT be `missing`, because `missing` is terminal and a sweep that
// is the retry (A10-1) would never ask for it again.
func TestBudgetSpillIsDeferredNeverMissing(t *testing.T) {
	rig := newByteRig(t)
	_, chunks := rig.writeFile("aa", "big.bin", largeBody())
	if len(chunks) < 2 {
		t.Skipf("fixture produced %d chunk(s); this arm needs two", len(chunks))
	}
	want := []hash.Hash{chunks[0], chunks[1]}

	// A budget that admits the first chunk and not the second.
	one := entitySizeInStore(t, rig, chunks[0])
	resp := rig.getWithBudget("files/aa/big.bin", want, frameMargin+one+one/2)
	got := decodeFilesGetResponse(t, resp)

	if len(got.Found) != 1 || got.Found[0] != chunks[0] {
		t.Fatalf("expected exactly the first requested chunk in found; got %+v", got.Found)
	}
	if len(got.Deferred) != 1 || got.Deferred[0] != chunks[1] {
		t.Fatalf("the spill must be deferred (D-1); deferred=%+v", got.Deferred)
	}
	for _, m := range got.Missing {
		if m == chunks[1] {
			t.Fatal("⛔ the spill is in `missing`, which is TERMINAL (D-1, D-3) — " +
				"a caller does not come back for it, so the file never arrives. " +
				"This is the defect the deferred field exists to prevent.")
		}
	}
	// D-2's progress MUST: at least one requested hash in found or missing,
	// which is what makes a caller re-asking only for `deferred` terminate.
	if len(got.Found)+len(got.Missing) == 0 {
		t.Fatal("a response must make progress (D-2)")
	}
	if _, ok := resp.Included[chunks[1]]; ok {
		t.Fatal("a deferred hash must not be included — the budget was declared, not advisory")
	}
}

// TestInlineClosureStopsAtTheBudget covers the case A10-3 was written for: the
// blob is requested, its whole chunk closure does not fit, and the response
// must still be valid rather than oversized.
//
// ⭐ **And it asserts DETERMINISM, which is the part that was a real bug
// risk.** The closure used to be a map, so a truncated prefix would be
// whichever chunks Go's iteration reached — two identical requests returning
// different sets, and a resuming caller re-asking for a different gap every
// round. The order is the blob's own now, and this is the check that keeps it.
func TestInlineClosureStopsAtTheBudget(t *testing.T) {
	rig := newByteRig(t)
	blob, chunks := rig.writeFile("aa", "big.bin", largeBody())
	if len(chunks) < 2 {
		t.Skipf("fixture produced %d chunk(s); this arm needs two", len(chunks))
	}

	// Room for the blob and some but not all of its chunks.
	budget := frameMargin + entitySizeInStore(t, rig, blob) + entitySizeInStore(t, rig, chunks[0]) + 1

	first := rig.getWithBudget("files/aa/big.bin", []hash.Hash{blob}, budget)
	got := decodeFilesGetResponse(t, first)
	if len(got.Found) != 1 || got.Found[0] != blob {
		t.Fatalf("the blob itself fits and must be served; found=%+v", got.Found)
	}
	if len(first.Included) == len(chunks)+1 {
		t.Fatal("the whole closure was inlined despite the budget — A10-3 is not in force")
	}
	if _, ok := first.Included[blob]; !ok {
		t.Fatal("the blob must be included when it is found")
	}

	// The same request twice returns the same prefix. A map-ordered closure
	// fails this intermittently, which is the worst way for it to fail.
	for i := 0; i < 8; i++ {
		again := rig.getWithBudget("files/aa/big.bin", []hash.Hash{blob}, budget)
		if len(again.Included) != len(first.Included) {
			t.Fatalf("round %d inlined %d entities where the first inlined %d — "+
				"the truncated closure is not deterministic, so a resuming caller "+
				"re-asks for a different gap each time", i, len(again.Included), len(first.Included))
		}
		for h := range first.Included {
			if _, ok := again.Included[h]; !ok {
				t.Fatalf("round %d inlined a different chunk set from the first", i)
			}
		}
	}
}

// TestUnbudgetedResponseIsUnchanged is the compatibility arm: a request that
// fits defers nothing, and the two new fields are absent from the encoding.
//
// ⚠ **This is what makes emitting the fields ahead of K1 safe.** A caller
// built before `deferred` existed must see byte-identical responses for every
// request that does not overflow — which is every request anyone makes today.
func TestUnbudgetedResponseIsUnchanged(t *testing.T) {
	rig := newByteRig(t)
	blob, _ := rig.writeFile("aa", "small.txt", []byte("hello"))

	resp := rig.get("files/aa/small.txt", []hash.Hash{blob})
	got := decodeFilesGetResponse(t, resp)
	if len(got.Deferred) != 0 || len(got.TooLarge) != 0 {
		t.Fatalf("a response that fits must defer nothing; deferred=%+v too_large=%+v",
			got.Deferred, got.TooLarge)
	}

	// The optional fields are `omitempty`, so they are not in the CBOR at
	// all — which is what an older decoder sees.
	var asMap map[string]any
	if err := ecf.Decode(resp.Result.Data, &asMap); err != nil {
		t.Fatalf("decode as map: %v", err)
	}
	if _, ok := asMap["deferred"]; ok {
		t.Error("`deferred` must be omitted when empty, so the wire shape is unchanged")
	}
	if _, ok := asMap["too_large"]; ok {
		t.Error("`too_large` must be omitted when empty")
	}
	// And the type tag stays the kernel's: a reader discriminating on it must
	// find what it expects.
	if resp.Result.Type != types.TypeContentGetResponse {
		t.Errorf("result type is %q, want the kernel's %q",
			resp.Result.Type, types.TypeContentGetResponse)
	}
}

// TestKernelResponseCarriesTheTwoBudgetFields replaces a tripwire that could
// not fire.
//
// ⛔ **The one it replaces.** `TestFilesGetResponseMirrorsKernelShape` guarded
// `FilesGetResponseData`, our two-day mirror of the kernel's content-response
// carrying D-1's `deferred` and D-5's `too_large` while no kernel had them. It
// was documented as *"fails the day the kernel grows the fields, which is the
// signal to delete this"* — and it **compared the two encodings with only
// `found` and `missing` set**. Both new fields are `omitempty`, so the kernel
// growing them changed nothing the test looked at. core-go landed them (K1
// step 2) and the test stayed green; the mirror was found by reading core-go's
// `types/content.go`, not by the instrument built to find it.
//
// ⇒ **A tripwire must be driven by the state it is WAITING FOR, not by the
// state it is waiting to leave.** This one encodes with both fields set, so it
// fails if a kernel ever drops them — which would silently turn our handler's
// D-1/D-5 answers into nothing on the wire, the same class of silence in the
// other direction.
func TestKernelResponseCarriesTheTwoBudgetFields(t *testing.T) {
	h := hash.Hash{}
	raw, err := ecf.Encode(types.ContentGetResponseData{
		Found:    []hash.Hash{},
		Missing:  []hash.Hash{h},
		Deferred: []hash.Hash{h},
		TooLarge: []hash.Hash{h},
	})
	if err != nil {
		t.Fatalf("encode the kernel's type with both fields set: %v", err)
	}
	for _, key := range []string{"deferred", "too_large"} {
		if !bytes.Contains(raw, []byte(key)) {
			t.Fatalf("the kernel's content-response does not carry %q on the wire (%x).\n"+
				"A10-3 needs both fields: `deferred` is how a caller learns there is more and "+
				"comes back, and `too_large` is how it learns not to. Without them this "+
				"handler's budgeted answers are indistinguishable from `missing`, which is "+
				"terminal — a file over one frame becomes a file that never arrives.", key, raw)
		}
	}
	// And the round trip, because a key on the wire that the kernel's own
	// decoder drops would be the same silence one layer in.
	ent, err := types.ContentGetResponseData{
		Found: []hash.Hash{}, Missing: []hash.Hash{h},
		Deferred: []hash.Hash{h}, TooLarge: []hash.Hash{h},
	}.ToEntity()
	if err != nil {
		t.Fatalf("ToEntity: %v", err)
	}
	back, err := types.ContentGetResponseDataFromEntity(ent)
	if err != nil {
		t.Fatalf("ContentGetResponseDataFromEntity: %v", err)
	}
	if len(back.Deferred) != 1 || len(back.TooLarge) != 1 {
		t.Errorf("the kernel's decoder dropped the fields: deferred=%d too_large=%d",
			len(back.Deferred), len(back.TooLarge))
	}
}

// frameMargin mirrors filesGetRequestFrameLimit's envelope margin, so a test
// that wants "room for exactly N entities" can say so.
const frameMargin = 64 * 1024

// entitySizeInStore is what one stored entity costs in a response, measured
// the way the handler measures it.
func entitySizeInStore(t *testing.T, rig *byteRig, h hash.Hash) uint64 {
	t.Helper()
	ent, ok := rig.cs.Get(h)
	if !ok {
		t.Fatalf("fixture: %s is not in the store", h)
	}
	size, err := encodedEntitySize(ent)
	if err != nil {
		t.Fatalf("size %s: %v", h, err)
	}
	return size
}

// largeBody is a body big enough that the chunker cuts it into several
// chunks, so the closure arms above have something to truncate.
//
// ⚠ Pseudo-random rather than repeated bytes: FastCDC cuts on content, and a
// run of identical bytes produces one chunk however long it is — a fixture
// that looked large and chunked to one entity would make every arm in this
// file pass vacuously.
func largeBody() []byte {
	const n = 3 << 20
	out := make([]byte, n)
	x := uint32(2463534242)
	for i := range out {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		out[i] = byte(x)
	}
	return out
}
