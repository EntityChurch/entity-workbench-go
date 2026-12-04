package workbench_test

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// files_byte_fetch_test.go — F-14's second leg, and the A5-1 road it runs on.
//
// Tier: the grant-shape arms are unit; the rest are two-peer integration over
// `pullRoadPeers`, because what is under test is a dispatch to another peer's
// `app/files` handler and there is no narrower configuration that contains it.

// TestFolderPullSenderGrantsNameNoContentNamespace is A5-1's enforcement
// point, and it is a negative because the thing that went wrong was an entry
// that EXISTED.
//
// The withdrawn road was `system/content` `get` on a per-folder namespace.
// Two hosts built it independently in Amendment 4's gap and named the
// namespace two different ways, so a folder shared from one could not be read
// by the other — and both were *correct* against their own tests. A grant set
// that still writes it would keep working between two peers of ours and keep
// failing against the other host, which is the failure mode no two-peer test
// of ours can see.
func TestFolderPullSenderGrantsNameNoContentNamespace(t *testing.T) {
	id := mintID(t)
	grants := workbench.FolderPullSenderGrants([]string{id})
	if len(grants) == 0 {
		t.Fatal("no grants for a valid folder id")
	}
	for i, g := range grants {
		for _, h := range g.Handlers.Include {
			if h == "system/content" || strings.HasPrefix(h, "system/content/") {
				t.Errorf("entry %d names handler %q — A5-1 withdrew the content-namespace "+
					"road for a folder's bytes (*and no `system/content` entry*); the bytes "+
					"are read through `app/files` `get-request` on the file's own path", i, h)
			}
		}
		for _, r := range g.Resources.Include {
			if strings.HasPrefix(r, "system/content") {
				t.Errorf("entry %d names resource %q, which is a content namespace — "+
					"a namespace is storage and storage decides nothing (A5-1)", i, r)
			}
		}
	}
}

// TestFolderPullSenderGrantsNameTheByteHandler is the positive half: the leg
// is authorized, by the handler and operation A5-1 names and not by a
// wildcard.
func TestFolderPullSenderGrantsNameTheByteHandler(t *testing.T) {
	id := mintID(t)
	grants := workbench.FolderPullSenderGrants([]string{id})

	var found bool
	for _, g := range grants {
		if !contains(g.Handlers.Include, workbench.FilesHandlerPattern) {
			continue
		}
		found = true
		if !contains(g.Operations.Include, workbench.FilesGetRequestOp) {
			t.Errorf("the %s entry does not name %q: %v",
				workbench.FilesHandlerPattern, workbench.FilesGetRequestOp, g.Operations.Include)
		}
		if contains(g.Operations.Include, "*") {
			t.Errorf("the %s entry grants `*` — the operation is named because this handler "+
				"is a host-wide one and a folder we serve is not one we invited writes into",
				workbench.FilesHandlerPattern)
		}
		want := filesplane.ContentPrefix(id) + "*"
		if !contains(g.Resources.Include, want) {
			t.Errorf("the %s entry's resources are %v, want %q — the resource is the FILE'S "+
				"path (A5-1), so the pattern has to cover the folder's subtree",
				workbench.FilesHandlerPattern, g.Resources.Include, want)
		}
	}
	if !found {
		t.Fatalf("no %s entry in the grant set, so F-14's byte leg is unauthorized: %s",
			workbench.FilesHandlerPattern, workbench.SummarizeGrants(grants))
	}
}

// mintID is F-1's id, minted the only way this plane should produce one.
func mintID(t *testing.T) string {
	t.Helper()
	id, err := filesplane.MintFolderID()
	if err != nil {
		t.Fatalf("MintFolderID: %v", err)
	}
	return id
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// TestFetchFolderBytes_TheFolderRecordIsNotAFile pins the first bug this leg
// shipped with, which a two-peer run found in one line of output.
//
// `.folder` was excluded by comparing the listed path against
// `filesplane.FolderPath(id)` — but `Store.List` answers PEER-QUALIFIED paths
// (`/{peer}/files/{id}/.folder`) and that helper composes the unqualified
// form, so the comparison never matched and the folder's own record was
// reported as `not_a_file`. Harmless-looking, and it would have put a
// permanent `! .folder — app/files/folder is bound at this path` line in front
// of every person who pulled a folder.
func TestFetchFolderBytes_TheFolderRecordIsNotAFile(t *testing.T) {
	alice, _, ctx, _ := pullRoadPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Just a record")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	// No remote is reached: an empty folder has nothing to fetch, which is
	// what makes this the narrowest configuration for the question.
	res, err := workbench.FetchFolderBytes(ctx, alice, folder.ID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if len(res.Files) != 0 {
		t.Errorf("a folder holding only its own `.folder` record reported %d file(s): %+v",
			len(res.Files), res.Files)
	}
	if res.NotAFile != 0 {
		t.Errorf("NotAFile=%d — the folder's own record is not a file that is not a file",
			res.NotAFile)
	}
	if got := res.Summary(); got != "no files in this folder yet — nothing to fetch" {
		t.Errorf("Summary() = %q", got)
	}
}

// TestFetchFolderBytes_ANestedDotFolderIsAnOrdinaryFile is F-4's depth rule on
// this road: `.folder` is reserved at the TOP LEVEL only, so the exclusion
// must be an equality on the folder-relative name and never a basename match.
func TestFetchFolderBytes_ANestedDotFolderIsAnOrdinaryFile(t *testing.T) {
	alice, _, ctx, _ := pullRoadPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Nested")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	if _, err := workbench.WriteFilesFile(alice, folder.ID, "notes/.folder",
		[]byte("an ordinary file with a reserved-looking name\n"),
		workbench.FilesFileWriteOptions{}); err != nil {
		t.Fatalf("write notes/.folder: %v", err)
	}
	res, err := workbench.FetchFolderBytes(ctx, alice, folder.ID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if len(res.Files) != 1 || res.Files[0].Rel != "notes/.folder" {
		t.Fatalf("want the one nested file, got %+v", res.Files)
	}
	if res.Held != 1 {
		t.Errorf("held=%d, want 1 — alice wrote these bytes, so they are hers", res.Held)
	}
}

// TestFetchFolderBytes_WithoutTheByteGrantTheBytesAreUnavailableNotMissing is
// the negative arm for the new grant entry, and it checks the WORDS as well as
// the status.
//
// F-14 makes *missing*, *empty* and *deleted* MUST NOTs for a file whose bytes
// are on another device, so a refusal has to reach a person as *not available
// until the holder is reachable*. A status enum that was right while the
// sentence was wrong would pass a test that only looked at the status.
func TestFetchFolderBytes_WithoutTheByteGrantTheBytesAreUnavailableNotMissing(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, write := seedFolder(t, ctx, alice, "Short grant", "notes/a.md", []byte("hello\n"))

	// The pull road's grants MINUS the `app/files` entry — hand-built, so
	// this measures the entry rather than the function that writes it.
	short := []types.GrantEntry{
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/revision"}},
			Operations: types.CapabilityScope{Include: []string{"fetch", "fetch-entities"}},
			Resources:  types.CapabilityScope{Include: []string{filesplane.ContentPrefix(folderID) + "*"}},
		},
		{
			Handlers:   types.CapabilityScope{Include: []string{"system/tree"}},
			Operations: types.CapabilityScope{Include: []string{"get"}},
			Resources:  types.CapabilityScope{Include: []string{filesplane.ContentPrefix(folderID) + "*"}},
		},
	}
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(), short,
		"test: records but not bytes"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()

	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("the records should still converge without the byte grant: %v", err)
	}

	res, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes returned an error; the per-file outcome is the surface: %v", err)
	}
	if res.Fetched != 0 {
		t.Fatalf("fetched %d file(s) with no `app/files` grant — the entry is not what "+
			"authorizes the leg, or something else is serving these bytes", res.Fetched)
	}
	if res.Unavailable != 1 {
		t.Fatalf("unavailable=%d not_held_there=%d, want 1 and 0: a refusal says something "+
			"about our access, never about what the holder has — %+v",
			res.Unavailable, res.NotHeldThere, res.Files)
	}
	if bob.Store().ContentStore().Has(write.Content) {
		t.Errorf("bob holds %s after a refused byte leg", write.Content)
	}

	// F-14's words, on the sentence a person actually sees.
	sentence := res.Summary()
	if !strings.Contains(sentence, "not available until") {
		t.Errorf("Summary() = %q, which does not say *not available until <holder> is "+
			"reachable* — F-14 fixes that phrasing", sentence)
	}
	for _, forbidden := range []string{"missing", "empty", "deleted"} {
		if strings.Contains(strings.ToLower(sentence), forbidden) {
			t.Errorf("Summary() = %q contains %q — F-14 makes that a MUST NOT for a file "+
				"whose bytes are intact on another device", sentence, forbidden)
		}
	}
}

// TestFetchFolderBytes_AHashTheHolderCannotServeIsNotAFault is A5-1 item 2
// from the client's side, and the first cut of it measured item 1 by mistake.
//
// ⛔ **A5-1's two refusals are different states and this test originally
// conflated them.** It bound a record at a path alice has NO record at, which
// is item 1 — `404 not_found`, and a correct *unavailable*, because it says
// something about her view of the path. Item 2 is the one worth an arm: the
// record exists on both sides and **the hash we ask for is not the one her
// record names**, which is what a folder looks like the moment the two sides'
// records diverge — A5-1's closing sentence, *a version the folder has moved
// past is not served through the path*. She must answer that in `missing`,
// identically to a hash she does not hold, so that the refusal is not an
// oracle. Both arms are below, because the pair is the property.
func TestFetchFolderBytes_AHashTheHolderCannotServeIsNotAFault(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "Phantom", "real.md", []byte("real\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}), "test: full set"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()
	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	// Item 2: the path exists on both sides and bob's record names a hash
	// alice's does not. Rebinding `real.md` on bob is how the records diverge
	// in practice — a version he merged and she has moved past.
	var phantom [32]byte
	if _, err := rand.Read(phantom[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	divergedPath, err := filesplane.FilePath(folderID, "real.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	if _, err := bob.Store().Put(divergedPath, filesplane.FileType,
		filesplane.FileData{Content: hash.NewSHA256(phantom), Size: 11}); err != nil {
		t.Fatalf("rebind real.md on bob: %v", err)
	}

	// Item 1, in the same run: a path alice has no record at at all.
	ghostPath, err := filesplane.FilePath(folderID, "ghost.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	if _, err := bob.Store().Put(ghostPath, filesplane.FileType,
		filesplane.FileData{Content: hash.NewSHA256(phantom), Size: 11}); err != nil {
		t.Fatalf("bind the phantom record: %v", err)
	}

	res, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if res.NotHeldThere != 1 {
		t.Errorf("not_held_there=%d, want 1 (the DIVERGED path) — a hash the holder's own "+
			"record does not name is answered in `missing`, and `missing` is not a fault: %+v",
			res.NotHeldThere, res.Files)
	}
	if res.Unavailable != 1 {
		t.Errorf("unavailable=%d, want 1 (the path she has NO record at) — A5-1 item 1 is a "+
			"404 and it is not the same state as item 2: %+v", res.Unavailable, res.Files)
	}
	if res.Pending() != 2 {
		t.Errorf("Pending()=%d, want 2", res.Pending())
	}
	// Per-file, so the two cannot pass by cancelling each other out.
	byRel := map[string]string{}
	for _, f := range res.Files {
		byRel[f.Rel] = f.Status
	}
	if byRel["real.md"] != workbench.FolderBytesNotHeldThere {
		t.Errorf("real.md (diverged hash, her record present) = %q, want %q",
			byRel["real.md"], workbench.FolderBytesNotHeldThere)
	}
	if byRel["ghost.md"] != workbench.FolderBytesUnavailable {
		t.Errorf("ghost.md (no record of hers) = %q, want %q",
			byRel["ghost.md"], workbench.FolderBytesUnavailable)
	}
}

// TestFetchFolderBytes_OneRoundForASmallFile pins the efficiency bug the
// two-peer run exposed, because the only evidence of it was a round count in
// a log line.
//
// [FilesGetRequest] serves a blob **with the chunks it lists inline** (§4.3),
// so a small file is one `get-request`. The first cut of the client obeyed
// *harvest only what you asked for* so literally that it stored the blob,
// discarded the chunks served beside it, and came back for them: **two rounds
// for five bytes, and a doubled round trip for every file in every folder.**
// Nothing failed, which is why this is a test and not a comment.
func TestFetchFolderBytes_OneRoundForASmallFile(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	folderID, _ := seedFolder(t, ctx, alice, "Small", "a.md", []byte("five\n"))
	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}), "test: full set"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()
	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	res, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if res.Fetched != 1 {
		t.Fatalf("fetched=%d — %s", res.Fetched, res.Summary())
	}
	if got := res.Files[0].Rounds; got != 1 {
		t.Errorf("a one-chunk file took %d get-request round(s), want 1 — the holder serves "+
			"the blob's chunks inline and the client is throwing them away", got)
	}
}

// TestFetchFolderBytes_AForeignRecordUnderTheFolderIsReportedNotDecoded is
// F-8: a reader checks the type first and treats another type as *not a record
// of this convention*, never as an empty or zero-valued one.
//
// ⚠ The spike that built this plane found that `local/files/file` and our
// document record decode into each other CLEANLY on shared field names, so the
// failure this guards against is not a crash — it is a file reported with a
// plausible size and a hash from another plane's record.
func TestFetchFolderBytes_AForeignRecordUnderTheFolderIsReportedNotDecoded(t *testing.T) {
	alice, _, ctx, _ := pullRoadPeers(t)

	folder, err := workbench.CreateFilesFolder(alice.Store(), "Mixed")
	if err != nil {
		t.Fatalf("CreateFilesFolder: %v", err)
	}
	path, err := filesplane.FilePath(folder.ID, "intruder.md")
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	if _, err := alice.Store().Put(path, "doc/markdown-file",
		map[string]any{"path": "intruder.md", "size": uint64(42)}); err != nil {
		t.Fatalf("bind a foreign record: %v", err)
	}

	res, err := workbench.FetchFolderBytes(ctx, alice, folder.ID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if res.NotAFile != 1 || len(res.Files) != 1 {
		t.Fatalf("NotAFile=%d files=%+v, want one reported foreign record", res.NotAFile, res.Files)
	}
	f := res.Files[0]
	if f.Size != 0 || !f.Content.IsZero() {
		t.Errorf("the foreign record was DECODED: size=%d content=%s — F-8 makes it *not a "+
			"record of this convention*, so neither field may be read off it", f.Size, f.Content)
	}
	if !strings.Contains(f.Reason, "doc/markdown-file") {
		t.Errorf("Reason=%q does not name the type that was actually there", f.Reason)
	}
}

// TestFetchFolderBytes_ALargeFileCompletesItsClosure is the configuration the
// drain exists for: a file of many chunks, where the holder's inline include
// may not fit one frame.
//
// **Phase-change rule** (`METHODOLOGY` F5): the inline-include path is what a
// small file takes, so a small file proves nothing about the drain. This one
// is sized past the default chunk size by enough to need a real chunk list.
func TestFetchFolderBytes_ALargeFileCompletesItsClosure(t *testing.T) {
	alice, bob, ctx, connect := pullRoadPeers(t)

	body := make([]byte, 3*1024*1024)
	if _, err := rand.Read(body); err != nil {
		t.Fatalf("rand: %v", err)
	}
	folderID, write := seedFolder(t, ctx, alice, "Big", "big.bin", body)

	if err := workbench.SaveAccessPolicy(alice.Store(), bob.PeerID(),
		workbench.FolderPullSenderGrants([]string{folderID}), "test: full set"); err != nil {
		t.Fatalf("write alice's policy: %v", err)
	}
	connect()
	if _, err := workbench.PullFilesFolder(ctx, bob, folderID, alice.PeerID(),
		workbench.FilesFolderPullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	res, err := workbench.FetchFolderBytes(ctx, bob, folderID, alice.PeerID(),
		workbench.FolderBytesOptions{})
	if err != nil {
		t.Fatalf("FetchFolderBytes: %v", err)
	}
	if res.Fetched != 1 || res.Pending() != 0 {
		t.Fatalf("fetched=%d pending=%d — %s: %+v", res.Fetched, res.Pending(), res.Summary(), res.Files)
	}
	// ⚠ **Measured: 3 MiB arrives in ONE round, so this test does not reach
	// the drain loop** — our holder puts the whole closure in `Included`
	// whatever its size. That is a **named hole and not coverage**: the drain
	// exists for a holder that budgets its frames (another implementation, or
	// ours once it does), and nothing here measures it. Logged rather than
	// asserted, because asserting 1 would pin OUR holder's generosity as the
	// client's contract.
	t.Logf("3 MiB in %d get-request round(s) — the drain loop is unreached at this size",
		res.Files[0].Rounds)

	// The bytes, not the bookkeeping: reassembled from the closure bob now
	// holds and compared to what alice wrote. A complete closure that does not
	// rebuild the file is the failure a chunk-count assertion cannot see.
	got, ok, err := entitysdk.ResolveBlobBytes(bob.Store().ContentStore(), write.Content)
	if err != nil || !ok {
		t.Fatalf("reassemble %s: ok=%v err=%v", write.Content, ok, err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("the reassembled file is %d bytes, alice wrote %d", len(got), len(body))
	}
}
