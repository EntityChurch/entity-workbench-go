package workbench

// MEASUREMENT PROBE — `WGO-2`, both halves, and nobody else in the cohort can
// run it.
//
// `entity-system-architecture` asked twice (`ROUTING-2026-11-03-c` §3,
// `ROUTING-2026-11-03-d` §3) for two things a real disk has to answer, and they
// wrote the rule first and are waiting on code as the argument rather than on
// an opinion:
//
//  1. §9 — point a `local/files` root at a directory the daemon's OS user
//     CANNOT READ, and one it CANNOT WRITE. Say what the handler returns and
//     what the watcher does. Their rule: **`403 filesystem_refused`, never
//     `404`**; other OS failures are core's `500 io_error`; **a refused reverse
//     write is never silent and never retried in a loop.**
//  2. §8/§13 — the disk-state record: pending reverse writes, the last
//     refusal. Our three-state watcher readout is the cohort's only built
//     instance, so the spec shape follows what it holds. Say what it holds.
//
// ⭐ **THIS FILE IS THE ANSWER, AND IT IS A TEST RATHER THAN A PARAGRAPH ON
// PURPOSE.** A prose measurement goes stale the first time core-go touches
// `ext/localfiles` and nothing says so. Every assertion below pins the
// behaviour we reported; when core-go adopts arch's rule these tests go RED
// WITH THEIR OWN RETIREMENT INSTRUCTIONS in the failure message, which is the
// same discipline `localfiles_reverse_window_test.go` was built on and the
// reason that file caught its own blocker lifting.
//
// ⚠ **WHAT WE MEASURED, in one table, so a reader does not have to run it:**
//
//	case                               rule says                we MEASURED
//	---------------------------------  -----------------------  ------------------
//	read an unreadable FILE            403 filesystem_refused   500 io_error
//	read under an unreadable DIR       403 filesystem_refused   500 io_error
//	list an unreadable DIR             403 filesystem_refused   500 io_error
//	write into an unwritable DIR       403 filesystem_refused   500 io_error
//	reverse write into unwritable DIR  never silent             SILENT ⛔
//	  "                                never retried in a loop  not retried ✅
//	watch an unreadable root           (unspecified, then       500 watcher_error,
//	                                   WGO-2 §9 adopted)        record says
//	                                                            "error" ✅ FIXED
//
// ⭐ **The watcher row FLIPPED, and it is the one row that has.** Re-measured
// 2026-12-22: `watch` on an unreadable root is now REFUSED (`500
// watcher_error`, *"start watcher: permission denied"*) and the record persists
// `status: "error"` with the reason in `error_message`. That is arch's rule
// reaching the watcher, and it is the behaviour the first draft of this probe
// predicted and the second measured the opposite of. **The test that reported
// the defect now asserts the fix and keeps the old finding as its falsifier**,
// so a regression to `200`/`active` fails with the original text.
//
// So the refusal-code half is **uniformly `500 io_error`**: we satisfy *never
// `404`* and we do not produce `403 filesystem_refused` anywhere — the string
// does not exist in core-go's tree. **`EACCES` is not distinguished from a disk
// fault at any callsite.** Three of the four codes above come from one
// `if err != nil` arm that is reached by every OS error alike.
//
// ⚠ **TWO ROWS OF THAT TABLE CONTRADICTED WHAT READING THE SOURCE PREDICTED,
// and that is the argument for the file existing.** The first draft of this
// probe predicted `watch` would REFUSE an unreadable root (because
// `inotify_add_watch` wants read permission) and persist `status: "error"` —
// which would have made the watcher record the one place the cohort already
// had the disk-state record arch is asking for. At the time it did the
// opposite: 200, and `active`. Had this been written as a paragraph instead of
// a test, we would have routed that prediction to arch as a measurement.
// ⭐ **The prediction is now the behaviour** (see the flipped row above) — but
// it became true by core-go adopting arch's rule, not by the first reading
// having been right, and the test is what told us which.
//
// ⛔ And the sharpest finding, which is the one that is OURS rather than
// core-go's: **the reverse-write refusal is silent in every shipped binary.**
// `reverseWrite` reports failure by `h.logf(...)` and `return`, and
// `Handler.logf` is a no-op when the handler's logger is nil —
// `entitysdk/app.go:624` passes `cfg.DebugLog`, and **no shipped binary in this
// tree ever sets it** (grep: only tests do). A file that cannot be written to
// disk therefore leaves NO trace on any channel a user or a surface can reach:
// not an error, not a log line, not a tree binding, not a counter. The tree
// says the file is there and the disk does not have it, forever, and the next
// `sweep` is entitled to delete the binding.
//
// ⭐ **The disk-state record (half 2) does not exist, and this file is how we
// know rather than how we assume.** `TestLocalFilesDiskState_*` snapshots the
// WHOLE location index across a failed reverse write and asserts nothing
// anywhere changed. There is no pending-write list, no last-refusal field, and
// no accessor on the handler for either; the only persisted disk-state record
// of any kind is `WatcherConfigData` (`active`/`stopped`/`error` + message) at
// `system/config/local/files/watch/{root}`, which is about the WATCHER and
// says nothing about a write. That is the honest answer to "say what it holds":
// it holds one of three watcher states and nothing else.
//
// ✅ **The `error` state used to be weaker than it looks, and that is the part
// arch has now had answered.** `error` was reachable only when
// `fsnotify.NewWatcher()` itself failed (inotify-instance or fd exhaustion); a
// watched directory the daemon could not READ did not produce it, because the
// walk in `newWatcher` and the one in `initialScan` both opened
// `if err != nil { return nil }` and discarded the refusal. So the one state
// that would carry a filesystem refusal was the one state a filesystem refusal
// did not produce, and a three-state readout whose red is unreachable from the
// commonest cause is effectively two states. **As of the 2026-12-22
// re-measurement the red is reachable from that cause**, which is what makes
// the three-state readout worth the spec shape following it.
//
// ⚠ **THE ANTI-VACUITY ARM IS `requireRealRefusal` AND IT IS NOT OPTIONAL.**
// Every test here depends on the OS actually refusing. Under `root`, inside a
// container running as uid 0, or on a filesystem that ignores mode bits, every
// `chmod` below is cosmetic and each test would pass by measuring a SUCCESS
// path while reading as a confirmed refusal — the worst outcome available,
// because it is a green gate reporting on behaviour it never reached. So each
// case proves the refusal with a direct syscall first and SKIPS loudly if the
// refusal did not happen.
//
// Tier: integration (TESTING-STRATEGY) — real core-go handler, real root
// mapping, real disk, real permission bits, no network.

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"
	"go.entitychurch.org/entity-core-go/ext/localfiles"
)

const permProbePrefix = "local/files/perm/"

// bindOwnCodeGrant binds LOCAL-FILES' own-code grant where the handler reads
// it, so a rig driving the bare handler can write what a rig driving a real
// peer can.
//
// ⛔ **Why a rig needs this at all, and why it is not a widening.** Since core
// -C Am. 8 §14 the watcher's ingest and the reverse writer's disk-to-tree
// writes run as the handler's OWN CODE, judged against the grant at
// `handler.GrantPath("local/files")` before anything binds
// (`core/handler/own_code.go` `ownCodeJudge`). A real peer installs that grant
// at boot from the handler's manifest (`core/peer` `createHandlerGrants`); a
// rig that constructs `localfiles.NewHandler` directly installs nothing, so
// **every watcher bind is `own_code_write_denied` and the watcher looks dead
// while being perfectly alive.**
//
// ⚠ **The scope comes from the handler's OWN manifest and is never written
// here.** A hand-copied scope in a test is a second copy of a security
// decision that drifts from the first silently — and a rig that grants more
// than the manifest declares would make every test above pass against a peer
// that refuses the same write in production. `InternalScope` is read back from
// the handler, so this grants exactly what a real boot grants and nothing
// more.
//
// The token is unsigned on purpose: `loadOwnGrant` verifies the signature only
// when the context carries a local identity (`!localIdentity.IsZero()`), and
// these rigs wire none — the same skip dispatch takes in a test context. A rig
// that later wires a real identity must mint this properly instead.
func bindOwnCodeGrant(t *testing.T, h any, pattern string, cs store.ContentStore, li store.LocationIndex) {
	t.Helper()
	mp, ok := h.(handler.ManifestProvider)
	if !ok {
		t.Fatalf("handler for %q declares no manifest, so there is no scope to grant it from — "+
			"a hand-written scope here would be a second copy of the decision", pattern)
	}
	scope := mp.Manifest().InternalScope
	if len(scope) == 0 {
		t.Fatalf("handler %q declares an EMPTY internal_scope. Per core B-2 a handler that "+
			"declares no scope gets no grant at all, so binding one here would grant it "+
			"authority a real peer withholds", pattern)
	}
	ent, err := types.CapabilityTokenData{Grants: scope}.ToEntity()
	if err != nil {
		t.Fatalf("build own-code grant for %q: %v", pattern, err)
	}
	if _, err := cs.Put(ent); err != nil {
		t.Fatalf("store own-code grant for %q: %v", pattern, err)
	}
	if err := li.Set(handler.GrantPath(pattern), ent.ContentHash); err != nil {
		t.Fatalf("bind own-code grant for %q at %s: %v", pattern, handler.GrantPath(pattern), err)
	}
}

// permRig is a live `local/files` root driven through the real handler, with
// the handler's logger captured so "silent" is a measurement rather than a
// reading of the source.
type permRig struct {
	t    *testing.T
	dir  string
	cs   store.ContentStore
	li   store.LocationIndex
	h    *localfiles.Handler
	hctx *handler.HandlerContext
	logs *syncBuffer

	// lastContext is the mutation context core built for the most recent
	// `bindFile`, which `emit` must carry — see both.
	lastContext *store.MutationContext
}

// syncBuffer is a concurrency-safe sink for the handler's logger. The
// reverse-write loop writes from its own goroutine while the test reads, and
// `bytes.Buffer` is not safe for that — an unsynchronized read here would be a
// race detected by `-race` in a test whose whole job is to be trustworthy.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// newPermRig mounts a root at a fresh temp dir.
//
// ⚠ The handler gets a REAL logger here, which is deliberately NOT what the
// product does. `entitysdk/app.go` passes `cfg.DebugLog` and nothing sets it,
// so production runs with `logger == nil`. Capturing the log lets this file
// measure the difference between *recorded somewhere a developer could see it*
// and *recorded nowhere at all* — and the finding is that even the generous
// case is only a log line.
func newPermRig(t *testing.T) *permRig {
	t.Helper()
	dir := t.TempDir()
	cs := store.NewMemoryContentStore()
	li := store.NewMemoryLocationIndex()

	logs := &syncBuffer{}
	h := localfiles.NewHandler(log.New(logs, "", 0))
	// L-10: no root is configured until the embedder declares where the
	// peer keeps its own state. This rig's peer keeps none on disk — a
	// memory store and a temp-dir root — which is what the empty
	// declaration says, and it is true of a test peer and little else.
	if err := h.SetOwnState(); err != nil {
		t.Fatalf("SetOwnState: %v", err)
	}
	if err := h.AddRoot("perm", localfiles.RootConfigData{
		Prefix:         permProbePrefix,
		FilesystemRoot: dir,
	}, cs, li); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	bindOwnCodeGrant(t, h, "local/files", cs, li)
	t.Cleanup(func() { _ = h.Close() })

	return &permRig{
		t:    t,
		dir:  dir,
		cs:   cs,
		li:   li,
		h:    h,
		logs: logs,
		hctx: &handler.HandlerContext{
			Store:          cs,
			LocationIndex:  li,
			HandlerPattern: "local/files",
		},
	}
}

// withResource scopes a request at a tree path, the way a dispatch does.
func (r *permRig) withResource(path string) *handler.HandlerContext {
	cp := *r.hctx
	cp.Resource = &types.ResourceTarget{Targets: []string{path}}
	return &cp
}

// call runs one operation and returns `(status, code, message)`.
//
// The code is decoded from the error entity rather than matched in the message:
// `code` is the machine-readable half arch's rule is written against, and a
// message match would pass against a handler that returned the right prose with
// the wrong code.
func (r *permRig) call(op, treePath string, params entity.Entity) (uint, string, string) {
	r.t.Helper()
	resp, err := r.h.Handle(context.Background(), &handler.Request{
		Operation: op,
		Params:    params,
		Context:   r.withResource(treePath),
	})
	if err != nil {
		r.t.Fatalf("%s %s: transport-level error %v (the probe wants a RESPONSE, not a Go error)", op, treePath, err)
	}
	if resp == nil {
		r.t.Fatalf("%s %s: nil response", op, treePath)
	}
	if resp.Status == 200 {
		return resp.Status, "", ""
	}
	var ed types.ErrorData
	if resp.Result.Type == types.TypeError {
		if derr := ecf.Decode(resp.Result.Data, &ed); derr != nil {
			r.t.Fatalf("%s %s: status %d but the error entity does not decode: %v", op, treePath, resp.Status, derr)
		}
	}
	return resp.Status, ed.Code, ed.Message
}

// chmodRestoring applies mode and guarantees the bit is put back, because
// `t.TempDir()`'s own cleanup walks the tree and a `0o000` directory left
// behind fails the test at teardown for a reason unrelated to what it measured.
func chmodRestoring(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
}

// requireRealRefusal IS THE ANTI-VACUITY ARM for this whole file.
//
// It performs the syscall the handler is about to perform and requires it to
// fail. If the OS lets it through — uid 0, a container running as root, a
// filesystem mounted without permission enforcement — the chmod above bought
// nothing and every assertion below would be measuring the SUCCESS path while
// reading as a confirmed refusal. Skip, loudly, with the reason: a skipped
// measurement is recoverable and a green one that measured nothing is not.
func requireRealRefusal(t *testing.T, what string, probe func() error) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skipf("running as uid 0: root bypasses DAC, so %s cannot be refused and this "+
			"measurement would be vacuous. Re-run as an unprivileged user — this is the "+
			"measurement arch is waiting on and a root-run green is worth nothing.", what)
	}
	if err := probe(); err == nil {
		t.Skipf("the OS did NOT refuse %s even though the mode bits say it should — "+
			"filesystem without permission enforcement, or an ACL overriding the mode. "+
			"Nothing below would be measuring a refusal.", what)
	} else if !os.IsPermission(err) {
		t.Skipf("%s failed with %v, which is not a permission error — the probe is set up "+
			"wrongly and would measure the wrong refusal.", what, err)
	}
}

// -----------------------------------------------------------------------
// Half 1 — §9: what the handler returns on a disk it cannot read or write.
// -----------------------------------------------------------------------

// TestLocalFilesPermissions_ReadOfAnUnreadableFile — the file exists, `stat`
// succeeds (the parent is traversable), and `os.ReadFile` is refused.
//
// This is the narrowest case: nothing about the path is in doubt, the handler
// knows the file is there, and the only thing it cannot do is read the bytes.
// If `403 filesystem_refused` is ever to be returned anywhere, it is here.
func TestLocalFilesPermissions_ReadOfAnUnreadableFile(t *testing.T) {
	rig := newPermRig(t)

	fsPath := filepath.Join(rig.dir, "sealed.txt")
	if err := os.WriteFile(fsPath, []byte("bytes the daemon may not read\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chmodRestoring(t, fsPath, 0o000)
	requireRealRefusal(t, "reading a 0o000 file", func() error {
		_, err := os.ReadFile(fsPath)
		return err
	})

	status, code, msg := rig.call("read", permProbePrefix+"sealed.txt", entity.Entity{})
	t.Logf("MEASURED read-of-unreadable-file: status=%d code=%q message=%q", status, code, msg)

	if status == 404 {
		t.Fatalf("⛔ the rule's hard prohibition is BROKEN: a file that exists and cannot be read "+
			"returned 404 %q. `404` tells the caller the file is absent, so a sync peer deletes its "+
			"binding and the refusal becomes data loss. Route this to core-go immediately.", code)
	}
	if status == 403 && code == "filesystem_refused" {
		t.Fatalf("✅ RETIRE THIS ASSERTION — core-go now returns 403 filesystem_refused, which is " +
			"arch's rule (WGO-2 §9). The measurement this file was written to report is obsolete: " +
			"update the table in the package comment, flip this case to assert the new code, and " +
			"tell arch their rule landed.")
	}
	if status != 500 || code != "io_error" {
		t.Fatalf("the measurement has MOVED: got status=%d code=%q, and we reported 500/io_error to "+
			"arch. Re-measure before citing the old answer anywhere.", status, code)
	}
	if !strings.Contains(msg, "read:") {
		t.Errorf("expected the message to name the failing syscall stage (%q), got %q — "+
			"500 io_error is already undifferentiated, and without the stage a reader cannot "+
			"tell a permission refusal from a disk fault at all", "read:", msg)
	}
}

// TestLocalFilesPermissions_ReadUnderAnUnreadableDirectory — the refusal lands
// one syscall earlier, at `stat`, because the parent directory is not
// traversable.
//
// Measured separately from the file case because it travels a DIFFERENT arm:
// `os.Stat` fails, `os.IsNotExist` is false, and the `if err != nil` beneath it
// catches everything. That arm is the one with a 404 sitting directly above it,
// so it is where a 404 would come from if the `IsNotExist` check were ever
// loosened to a bare `err != nil`.
func TestLocalFilesPermissions_ReadUnderAnUnreadableDirectory(t *testing.T) {
	rig := newPermRig(t)

	sub := filepath.Join(rig.dir, "sealed-dir")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(sub, "note.txt")
	if err := os.WriteFile(inner, []byte("inside a directory the daemon cannot enter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chmodRestoring(t, sub, 0o000)
	requireRealRefusal(t, "stat-ing through a 0o000 directory", func() error {
		_, err := os.Stat(inner)
		return err
	})

	status, code, msg := rig.call("read", permProbePrefix+"sealed-dir/note.txt", entity.Entity{})
	t.Logf("MEASURED read-under-unreadable-dir: status=%d code=%q message=%q", status, code, msg)

	if status == 404 {
		t.Fatalf("⛔ 404 %q for a file that EXISTS behind an unreadable directory. This is the exact "+
			"confusion arch's *never 404* clause is written against: absent and forbidden are "+
			"different facts and a sync peer acts on them differently.", code)
	}
	if status == 403 && code == "filesystem_refused" {
		t.Fatalf("✅ RETIRE THIS ASSERTION — see the sibling case; core-go adopted the rule.")
	}
	if status != 500 || code != "io_error" {
		t.Fatalf("the measurement has MOVED: got status=%d code=%q, we reported 500/io_error", status, code)
	}
	if !strings.Contains(msg, "stat:") {
		t.Errorf("expected the message to name `stat:` as the stage, got %q", msg)
	}
}

// TestLocalFilesPermissions_ListOfAnUnreadableDirectory — `readdir` refused.
//
// The third distinct arm, and the one a BROWSING surface hits first: a user
// opens a mounted folder in the Local Files panel and the handler cannot
// enumerate it. Our panel renders whatever the error says, so the code here is
// what decides whether the operator is told "forbidden" or "something broke".
func TestLocalFilesPermissions_ListOfAnUnreadableDirectory(t *testing.T) {
	rig := newPermRig(t)

	sub := filepath.Join(rig.dir, "sealed-dir")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chmodRestoring(t, sub, 0o000)
	requireRealRefusal(t, "readdir on a 0o000 directory", func() error {
		_, err := os.ReadDir(sub)
		return err
	})

	status, code, msg := rig.call("list", permProbePrefix+"sealed-dir", entity.Entity{})
	t.Logf("MEASURED list-of-unreadable-dir: status=%d code=%q message=%q", status, code, msg)

	if status == 404 {
		t.Fatalf("⛔ 404 %q for a directory that EXISTS and cannot be entered", code)
	}
	if status == 403 && code == "filesystem_refused" {
		t.Fatalf("✅ RETIRE THIS ASSERTION — core-go adopted the rule.")
	}
	if status != 500 || code != "io_error" {
		t.Fatalf("the measurement has MOVED: got status=%d code=%q, we reported 500/io_error", status, code)
	}
	if !strings.Contains(msg, "readdir:") {
		t.Errorf("expected the message to name `readdir:` as the stage, got %q", msg)
	}
}

// TestLocalFilesPermissions_WriteIntoAnUnwritableDirectory — the write half of
// arch's §9 ask.
//
// ⚠ Note what this case does NOT collide with: `403 read_only_root` already
// exists and is returned when the ROOT MAPPING is configured read-only. That is
// a policy refusal we chose; this is the disk refusing underneath us. The two
// are different facts and arch's `filesystem_refused` is the name for the
// second — which is a decent argument for the rule, since right now a
// configured read-only root is reported more precisely than a genuinely
// unwritable disk.
func TestLocalFilesPermissions_WriteIntoAnUnwritableDirectory(t *testing.T) {
	rig := newPermRig(t)

	chmodRestoring(t, rig.dir, 0o555)
	requireRealRefusal(t, "creating a file in a 0o555 directory", func() error {
		f, err := os.Create(filepath.Join(rig.dir, ".probe"))
		if err == nil {
			f.Close()
			os.Remove(f.Name())
		}
		return err
	})

	params := writeParams(t, []byte("bytes that cannot land\n"), true)
	status, code, msg := rig.call("write", permProbePrefix+"blocked.txt", params)
	t.Logf("MEASURED write-into-unwritable-dir: status=%d code=%q message=%q", status, code, msg)

	if status == 404 {
		t.Fatalf("⛔ 404 %q for a write into a directory that exists and is not writable", code)
	}
	if status == 403 && code == "filesystem_refused" {
		t.Fatalf("✅ RETIRE THIS ASSERTION — core-go adopted the rule.")
	}
	if status == 403 && code == "read_only_root" {
		t.Fatalf("the root mapping is NOT configured read-only, so `read_only_root` here would mean " +
			"the handler is conflating a policy refusal with a disk refusal — which is a worse " +
			"outcome than the undifferentiated 500 we reported. Re-read handleWrite.")
	}
	if status != 500 || code != "io_error" {
		t.Fatalf("the measurement has MOVED: got status=%d code=%q, we reported 500/io_error", status, code)
	}
	if !strings.Contains(msg, "write:") {
		t.Errorf("expected the message to name `write:` as the stage, got %q", msg)
	}

	// And the refusal is total — no partial file, no orphaned temp. The
	// atomic-write path creates a sibling temp before the rename, so a
	// half-implemented refusal would leave `.blocked.txt.*.tmp` behind.
	entries, err := os.ReadDir(rig.dir)
	if err != nil {
		t.Fatalf("readdir the root: %v", err)
	}
	for _, e := range entries {
		t.Errorf("the refused write left %q in the mount root — a failed atomic write must clean "+
			"up its temp file, or every refusal accumulates litter in a user's folder", e.Name())
	}
}

// writeParams builds the `local/files:write` request entity.
func writeParams(t *testing.T, body []byte, createDirs bool) entity.Entity {
	t.Helper()
	raw, err := ecf.Encode(localfiles.WriteRequestData{Bytes: body, CreateDirs: createDirs})
	if err != nil {
		t.Fatalf("encode write request: %v", err)
	}
	ent, err := entity.NewEntity(localfiles.TypeWriteRequest, cbor.RawMessage(raw))
	if err != nil {
		t.Fatalf("build write request: %v", err)
	}
	return ent
}

// -----------------------------------------------------------------------
// Half 1b — the watcher, which arch asked about in the same sentence.
// -----------------------------------------------------------------------

// TestLocalFilesPermissions_WatchAnUnreadableRootIsRefusedDurably
// — ⭐ **THE FINDING THIS FILE REPORTED IS FIXED, and this case now asserts the
// fix rather than the defect.** Retired 2026-12-22, deliberately, on the
// measurement below and not because it "went stale".
//
// ⚠ **Renamed.** It was
// `…_WatchAnUnreadableRootReportsActiveAndIngestsNothing`, which is the name
// handoffs and `docs/status/` cite; that name now states the opposite of what
// the case measures, so it went with the behaviour.
//
// **What it measures today:** `watch` on a root the daemon cannot read is
// REFUSED — `500 watcher_error`, *"start watcher: permission denied"* — and the
// persisted record says `status: "error"` with the refusal in
// `error_message`. That is exactly the behaviour this seat told arch was
// missing (WGO-2 §9): **the three-state readout now distinguishes a filesystem
// refusal**, so a refusal has a durable, addressable row.
//
// **What it used to measure, kept because the shape is the lesson.** `watch`
// returned `200` and the record said `active`, leaving the watcher completely
// blind. Two independent error swallows put it there, and neither was reachable
// by reading one function:
//
//   - `newWatcher`'s `filepath.Walk` callback opened with `if err != nil {
//     return nil }`, so the `readdir` refusal on the root was discarded and the
//     walk "succeeded" having added one watch descriptor and found no
//     subdirectories.
//   - `initialScan`'s walk had the identical swallow, so the pre-existing files
//     in the root were never queued and never ingested.
//
// The consequence was the one AP45 exists to name, landing on the single record
// that is supposed to carry watcher truth: the Local Files panel rendered a
// green `active` row, with `fileCount` 0, for a folder the daemon could not
// read at all. The operator was told their folder was mounted and empty. It was
// neither.
//
// ⚠ **`error` used to be unreachable for this cause** — it was reachable only
// when `fsnotify.NewWatcher()` itself failed (an fd/inotify-instance
// exhaustion), NOT when the watched directory was unreadable, so the one state
// that would carry a filesystem refusal was the one state a filesystem refusal
// did not produce. That is what changed.
//
// ⛔ **The falsifier is kept both ways.** A regression to `200`/`active` fails
// here with the old finding's text, so the defect cannot come back silently.
func TestLocalFilesPermissions_WatchAnUnreadableRootIsRefusedDurably(t *testing.T) {
	if testing.Short() {
		t.Skip("real inotify plus the watcher's debounce window")
	}
	rig := newPermRig(t)

	// A file is already in the folder when the watcher starts. `initialScan`
	// exists precisely to ingest this, so it is the cleanest probe of whether
	// the watcher can see anything at all.
	preExisting := []byte("this file was in the folder before the watcher started\n")
	if err := os.WriteFile(filepath.Join(rig.dir, "pre-existing.txt"), preExisting, 0o600); err != nil {
		t.Fatal(err)
	}

	chmodRestoring(t, rig.dir, 0o000)
	requireRealRefusal(t, "readdir on the 0o000 mount root", func() error {
		_, err := os.ReadDir(rig.dir)
		return err
	})

	raw, err := ecf.Encode(localfiles.WatchRequestData{RootName: "perm", Action: "start"})
	if err != nil {
		t.Fatal(err)
	}
	params, err := entity.NewEntity(localfiles.TypeWatchRequest, cbor.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}

	status, code, msg := rig.call("watch", permProbePrefix, params)
	t.Logf("MEASURED watch-an-unreadable-root: status=%d code=%q message=%q", status, code, msg)

	wc := readWatcherConfig(t, rig.li, rig.cs, "perm")
	if wc == nil {
		t.Fatalf("no watcher record at system/config/local/files/watch/perm at all — neither the " +
			"success nor the error arm persisted one, so the three-state readout has no row to " +
			"render and the WGO-2 answer about what it holds needs re-measuring")
	}
	t.Logf("MEASURED watcher record: status=%q error_message=%q", wc.Status, wc.ErrorMessage)

	// --- what the fix requires, asserted ----------------------------------
	//
	// A root the daemon cannot read is refused, and the refusal is durable.
	// Both halves matter: a 500 with an `active` record would still render a
	// healthy row, which was the whole finding.
	if status == 200 && wc.Status == "active" {
		t.Fatalf("⛔ REGRESSION to the original finding: `watch` returned 200 and the record says "+
			"%q for a root the OS refuses to let the daemon read. The watcher is then blind and "+
			"every surface reads it as healthy — the Local Files panel renders a green `active` "+
			"row, fileCount 0, for a folder that is neither mounted nor empty (AP45). The two "+
			"swallows to look at first are ext/localfiles/watcher.go newWatcher's Walk callback "+
			"and initialScan's, which both open `if err != nil { return nil }` and discard the "+
			"readdir refusal on the root itself.", wc.Status)
	}
	if status != 500 || code != "watcher_error" {
		t.Errorf("watch on an unreadable root answered status=%d code=%q, want 500 watcher_error — "+
			"the refusal is WGO-2 §9's rule as it reached the watcher, and a different code is a "+
			"move we must re-measure before citing it anywhere", status, code)
	}
	if wc.Status != "error" {
		t.Errorf("the persisted watcher record says %q, want \"error\" — a refusal that is not "+
			"durable leaves the three-state readout with no row to render, which is the half of "+
			"the finding that made `active` a lie", wc.Status)
	}
	if wc.ErrorMessage == "" {
		t.Errorf("the watcher record carries an empty error_message for a refused start — the " +
			"state says something is wrong and nothing says what, which is the readout arch " +
			"asked for minus the only part a person can act on")
	}
	t.Logf("⭐ MEASURED: watch is REFUSED (%d %q, %q) and the record is durable (status=%q, "+
		"error_message=%q). The three-state readout distinguishes a filesystem refusal.",
		status, code, msg, wc.Status, wc.ErrorMessage)

	// A refused start must not have half-started a watcher: nothing ingests.
	if awaitBinding(rig.li, permProbePrefix+"pre-existing.txt", 6*time.Second) {
		t.Errorf("⛔ `watch` was refused and a file was ingested out of the root anyway — a " +
			"refusal that leaves a live watcher behind is worse than either outcome alone, " +
			"because the record says `error` while the tree keeps changing")
	}

	// --- ANTI-VACUITY ARM --------------------------------------------------
	//
	// "The file was not ingested" is satisfied just as well by a watcher that
	// never works in this rig at all — in which case the test measures the rig,
	// not the permission. Restore the mode, start the watcher again, and
	// require the SAME file to arrive. If this fails, nothing above means
	// anything and it must be fixed before the finding is routed.
	if err := os.Chmod(rig.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rStatus, rCode, rMsg := rig.call("watch", permProbePrefix, params)
	rwc := readWatcherConfig(t, rig.li, rig.cs, "perm")
	retryState, retryErr := "<no record>", ""
	if rwc != nil {
		retryState, retryErr = rwc.Status, rwc.ErrorMessage
	}
	t.Logf("MEASURED retry-after-the-cause-is-fixed: status=%d code=%q message=%q · record "+
		"status=%q error_message=%q", rStatus, rCode, rMsg, retryState, retryErr)
	preExistingIngested := awaitBinding(rig.li, permProbePrefix+"pre-existing.txt", 15*time.Second)

	// ⛔ **Which kind of blind, discriminated.** "The pre-existing file did
	// not arrive" has two very different causes and they are routed to
	// different places: either the retried watcher is LIVE and only its
	// `initialScan` was skipped (a re-scan defect — the folder's existing
	// contents never arrive, new edits do), or the retried watcher is DEAD
	// (`active` over nothing at all, which is the original finding of this
	// file coming back through the refusal door). A file written AFTER the
	// retry tells them apart, and nothing else here does.
	afterRetry := []byte("written after the retry, with the mode bits already fixed\n")
	if err := os.WriteFile(filepath.Join(rig.dir, "after-retry.txt"), afterRetry, 0o600); err != nil {
		t.Fatal(err)
	}
	liveAfterRetry := awaitBinding(rig.li, permProbePrefix+"after-retry.txt", 15*time.Second)
	t.Logf("MEASURED retry liveness: pre-existing ingested=%v · written-after-retry ingested=%v",
		preExistingIngested, liveAfterRetry)
	t.Logf("HANDLER LOG over the whole case:\n%s", rig.logs.String())

	if !preExistingIngested {
		switch {
		case liveAfterRetry:
			t.Fatalf("⛔ A REFUSED WATCH DOES NOT RE-SCAN WHEN IT IS RETRIED, and this is a "+
				"finding rather than a rig fault. The second `watch` answered status=%d %q and "+
				"the record says %q, a NEW file written afterwards IS ingested, and the file "+
				"that was sitting in the folder the whole time is STILL not bound. So the "+
				"watcher is live and its `initialScan` did not run on the retry: an operator "+
				"who fixes the permissions is told `active`, sees new edits sync, and never "+
				"learns that everything already in the folder is invisible. Route to core-go "+
				"with this measurement; do NOT read it as this rig.", rStatus, rCode, retryState)
		default:
			t.Fatalf("⛔ A REFUSED WATCH CANNOT BE RETRIED AT ALL. The second `watch` answered "+
				"status=%d %q, the record says %q — and NOTHING ingests, neither the "+
				"pre-existing file nor one written after the retry. That is this file's "+
				"original finding (a green `active` row over a blind watcher) reached through "+
				"the refusal path, which is the path arch's rule added. Route to core-go.\n"+
				"⚠ If instead the rig itself cannot watch, the first `watch` would not have "+
				"reached a filesystem refusal (it did: %q), so rig noise is already ruled out.",
				rStatus, rCode, retryState, msg)
		}
	}
	t.Logf("anti-vacuity arm: the same watcher on the same folder ingests the same file as soon as " +
		"the mode bits allow it, so the negative above is the permission and nothing else")
}

// awaitBinding polls for a tree binding to appear.
func awaitBinding(li store.LocationIndex, path string, budget time.Duration) bool {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if _, ok := li.Get(path); ok {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// readWatcherConfig returns the persisted watcher record for a root, or nil.
func readWatcherConfig(t *testing.T, li store.LocationIndex, cs store.ContentStore, root string) *localfiles.WatcherConfigData {
	t.Helper()
	fh, ok := li.Get("system/config/local/files/watch/" + root)
	if !ok {
		return nil
	}
	ent, ok := cs.Get(fh)
	if !ok {
		t.Fatalf("the watcher record is bound at system/config/local/files/watch/%s but the entity "+
			"is not in the content store — a dangling binding, which is its own defect", root)
	}
	var wc localfiles.WatcherConfigData
	if err := ecf.Decode(ent.Data, &wc); err != nil {
		t.Fatalf("decode watcher config: %v", err)
	}
	return &wc
}

// -----------------------------------------------------------------------
// Half 2 — §8/§13: the disk-state record, and the reverse write that
// disappears.
// -----------------------------------------------------------------------

// TestLocalFilesDiskState_ARefusedReverseWriteLeavesNoRecord is the half of
// `WGO-2` that matters most, because it is the one where our answer is *we do
// not have this and here is what breaks without it*.
//
// The scenario is ordinary and is exactly what two-machine folder sync is made
// of: a peer delivers a file, the tree binds it, and the reverse-write loop
// cannot put it on disk because the user's folder is not writable by the
// daemon's OS user (a read-only mount, a root-owned directory, a full-disk
// `EDQUOT`, an SELinux denial — permission is simply the cheapest to stage).
//
// Arch's rule has two clauses and we measure both:
//
//   - **"never silent"** — ⛔ WE FAIL THIS. The only report is `h.logf`, and
//     the shipped binaries pass a nil logger, so the refusal reaches nothing.
//     Here the rig passes a REAL logger, so the test can prove even the
//     generous case produces nothing but a log line.
//   - **"never retried in a loop"** — ✅ we satisfy this. `reverseWrite`
//     returns after logging; there is no retry timer, so one event produces at
//     most one attempt. The test counts attempts to show it is not a spin.
//
// And the record question: the location index is snapshotted whole, before and
// after, and nothing changes. There is no pending-write list and no
// last-refusal field anywhere in the handler.
func TestLocalFilesDiskState_ARefusedReverseWriteLeavesNoRecord(t *testing.T) {
	rig := newPermRig(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan store.TreeChangeEvent, 16)
	rig.h.StartReverseWrite(ctx, events, rig.cs, rig.li, permProbePeerID)

	// A control delivery FIRST, while the directory is still writable. Without
	// it a later "the file is not on disk" assertion is satisfied just as well
	// by a reverse-write loop that is not running at all, and the measurement
	// would be of the rig rather than of the refusal.
	controlBody := []byte("the loop is alive and writing\n")
	emitFile(t, rig, events, "control.txt", controlBody)
	if !awaitDisk(rig.dir, "control.txt", controlBody, 10*time.Second) {
		t.Fatalf("CONTROL FAILED: the reverse-write loop never delivered a file to a WRITABLE " +
			"directory, so nothing below measures a refusal. The rig is wrong, not the substrate.")
	}

	// Now take the write permission away and snapshot everything.
	chmodRestoring(t, rig.dir, 0o555)
	requireRealRefusal(t, "creating a file in the now-0o555 mount root", func() error {
		f, err := os.Create(filepath.Join(rig.dir, ".probe"))
		if err == nil {
			f.Close()
			os.Remove(f.Name())
		}
		return err
	})
	// ⚠ The snapshot boundary is AFTER the binding and BEFORE the event, which
	// is why `bindFile` and `emit` are separate calls here. Snapshotting before
	// the bind puts the rig's own tree binding into the diff, and the first cut
	// of this probe did exactly that — it reported "the index changed across a
	// refused reverse write" and the change was the test's own setup. The
	// question is what the HANDLER records, so the handler's starting state is
	// the baseline.
	blockedBody := []byte("a file delivered by a peer that cannot reach the disk\n")
	blockedHash := bindFile(t, rig, "delivered.txt", blockedBody)
	before := snapshotIndex(rig.li)
	emit(rig, events, "delivered.txt", blockedHash)

	// A barrier would normally make "the loop has decided" observable, but the
	// barrier itself is a disk write and the disk is now unwritable. Settle on
	// the log instead: the loop reports every refusal, so the appearance of the
	// line IS the decision point. The budget is generous; the assertion that
	// matters is what has NOT happened by then.
	if !awaitLog(rig.logs, "delivered.txt", 10*time.Second) {
		t.Fatalf("the reverse-write loop produced no log line for the refused write within 10s. " +
			"Either it is stuck (worse than silent) or the report has moved; re-read " +
			"ext/localfiles/reverse.go before citing the WGO-2 answer.")
	}
	// Let any retry that exists have room to fire.
	time.Sleep(1500 * time.Millisecond)

	// --- clause 1: the file is not on disk, which is the premise ---------
	if _, err := os.Stat(filepath.Join(rig.dir, "delivered.txt")); err == nil {
		t.Fatalf("the file landed on disk in a 0o555 directory — the refusal did not happen and " +
			"this run measures nothing")
	}

	// --- clause 2: NOTHING anywhere recorded it --------------------------
	after := snapshotIndex(rig.li)
	if diff := indexDiff(before, after); len(diff) > 0 {
		t.Errorf("⭐ RETIRE OR UPDATE: the location index CHANGED across a refused reverse write, and "+
			"when we measured for arch it did not. New/changed paths: %v\n"+
			"  If one of these is a disk-state record, WGO-2 half 2 has been answered by core-go "+
			"and our report is out of date — re-measure and say so to arch rather than leaving the "+
			"old answer standing. (If instead the rig started binding something, fix the rig: the "+
			"baseline is taken after the bind and before the event on purpose.)", diff)
	}

	// The tree STILL binds the file, which is the consequence worth stating.
	if _, ok := rig.li.Get(permProbePrefix + "delivered.txt"); !ok {
		t.Fatalf("the tree no longer binds %sdelivered.txt — the rig did not set up the scenario",
			permProbePrefix)
	}
	t.Logf("MEASURED disk-state: the tree binds %sdelivered.txt, the disk does not have it, and "+
		"no record anywhere holds that divergence.", permProbePrefix)

	// And specifically: no watcher record was repurposed to carry it. This is
	// the only persisted disk-state record that exists, so it is the only place
	// a refusal could plausibly have been filed without a new type.
	if wc := readWatcherConfig(t, rig.li, rig.cs, "perm"); wc != nil {
		t.Logf("NOTE: a watcher record exists (status=%q msg=%q). It is about the WATCHER, not about "+
			"the refused write — if it has started carrying write refusals, re-measure.",
			wc.Status, wc.ErrorMessage)
	}

	// --- clause 3: "never silent" — measured, and we fail it -------------
	//
	// The buffer is dumped verbatim. A count alone cannot distinguish "one
	// attempt that logs two lines" from "two attempts", and those are opposite
	// answers to arch's never-retried-in-a-loop clause.
	t.Logf("MEASURED handler log, verbatim:\n%s", rig.logs.String())

	// ⚠ COUNT LINES, NOT SUBSTRING HITS. The first cut of this probe counted
	// occurrences of the filename and reported TWO attempts for one event —
	// because the message names the path twice, once as the target and once
	// inside the sibling temp filename. The verbatim dump above is what caught
	// it. A retry-detection gate that cannot tell one noisy line from two
	// attempts would have had us route a false defect to core-go.
	logged := countLines(rig.logs.String(), "reverse write error")
	if logged == 0 {
		t.Fatalf("not even a log line for the refused write (awaitLog returned true, so this is a " +
			"logic error in the probe)")
	}
	t.Logf("MEASURED reporting: %d log LINE(s), and NOTHING else. In a shipped binary the logger is "+
		"nil (entitysdk/app.go:624 passes cfg.DebugLog; nothing sets it), so the shipped count is 0 "+
		"on every channel. This is the ⛔ half of arch's rule we do not satisfy.", logged)

	// --- clause 4: "never retried in a loop" — measured, and we pass -----
	//
	// One event, one attempt. A retry timer would show as a rising count over
	// the settle window above. The bound is 1 rather than "small": there is no
	// retry mechanism at all in `reverseWrite`, so anything above 1 means one
	// was added and the loop is now spinning against a disk that will keep
	// refusing — the failure mode arch's clause names.
	if logged > 1 {
		t.Errorf("⛔ the refused reverse write was attempted %d times for ONE tree event (counted as "+
			"distinct log LINES, so this is not the substring artefact). Arch's rule "+
			"(WGO-2 §9) forbids retrying a refusal in a loop, and a permission refusal never clears "+
			"on its own — so this spins for as long as the peer is up, against a disk that will "+
			"refuse every time. We reported to arch that we satisfy this clause.", logged)
	}

	// --- clause 5: the loop is still alive --------------------------------
	//
	// A refusal must not poison the loop for everything after it. Restore the
	// permission and deliver again: if this never lands, the refusal took the
	// whole reverse-write direction down with it, which is strictly worse than
	// silence and is not something the measurement above would have caught.
	if err := os.Chmod(rig.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	recoverBody := []byte("the loop survived the refusal\n")
	emitFile(t, rig, events, "recovered.txt", recoverBody)
	if !awaitDisk(rig.dir, "recovered.txt", recoverBody, 10*time.Second) {
		t.Errorf("after a refused write the loop never delivered again — a single unwritable path " +
			"stalls the entire tree-to-disk direction for the peer")
	}

	// ⚠ And the file refused earlier is STILL not on disk, even though the
	// permission came back. There is no pending queue, so the delivery is lost
	// until something else re-emits an event for that path — which, for a file
	// whose content has not changed upstream, nothing will. THIS is the
	// concrete cost of having no disk-state record, and it is the sentence
	// arch's §8/§13 ask is really about.
	if _, err := os.Stat(filepath.Join(rig.dir, "delivered.txt")); err == nil {
		t.Logf("⭐ RETIRE: the earlier refusal WAS replayed once the directory became writable. " +
			"A pending-write record now exists in some form — re-measure and tell arch, because " +
			"we reported that the delivery is lost permanently.")
	} else {
		t.Logf("MEASURED the cost: %sdelivered.txt is bound in the tree, was refused once, and is "+
			"still absent from disk after the permission was restored. Nothing will retry it. The "+
			"tree and the disk have diverged permanently and no surface can report it.",
			permProbePrefix)
	}
}

// permProbePeerID is the local namespace the reverse-write loop filters on.
const permProbePeerID = "TestPeer1234567890abcdefghijklmnopqrstuvwxyz01"

// bindFile ingests body and binds a file entity at the tree path, WITHOUT
// emitting an event. Kept separate from `emit` so a test can take an index
// snapshot between the two — see the snapshot-boundary note at the callsite.
// bindFile binds a file entity for body at the tree path and returns its hash.
//
// ⛔ **The write goes through `HandlerContext.TreeSet` and the closure rides
// in `Included`, because the reverse write now ADMITS the blob rather than
// reading the store** — core-go `312266df` (binding-admission Amendment 4
// §16.1): a blob is admitted only for the principal whose tree write placed
// the binding, and *a write with no known writer admits nothing*. This used
// to be `cs.Put` + `li.Set`, which is exactly that, so the control arm of
// `…ARefusedReverseWriteLeavesNoRecord` started failing — correctly — and
// said the rig was wrong rather than the substrate. It was right.
//
// See `localfiles_reverse_window_test.go`'s `bind` for the full note,
// including why this is a rig correction and not a product adoption: nothing
// in this repo starts the tree→disk direction.
func bindFile(t *testing.T, rig *permRig, name string, body []byte) hash.Hash {
	t.Helper()
	blob, closure := ingestBlob(t, rig.cs, body)
	fd := localfiles.FileData{Path: name, Size: uint64(len(body)), Content: blob}
	ent, err := fd.ToEntity()
	if err != nil {
		t.Fatalf("FileData.ToEntity: %v", err)
	}
	fh, err := rig.cs.Put(ent)
	if err != nil {
		t.Fatalf("put file entity: %v", err)
	}
	ci := &capturingIndex{LocationIndex: rig.li}
	hctx := &handler.HandlerContext{
		Store:          rig.cs,
		LocationIndex:  ci,
		HandlerPattern: "system/tree",
		Origin:         handler.OriginPeer,
		Included:       closure,
		LocalPeerID:    permProbePeerID,
	}
	if _, err := hctx.TreeSet(permProbePrefix+name, fh, "put"); err != nil {
		t.Fatalf("TreeSet: %v", err)
	}
	if ci.last == nil {
		t.Fatal("TreeSet made no contextual write, so no event can carry a writer")
	}
	rig.lastContext = ci.last
	return fh
}

// emit sends the tree change event in the qualified form the store's fan-out
// delivers it in — `/{peerID}/{barePath}` — carrying the mutation context
// core built for the write `bindFile` just made. **An event with a nil
// context is a write with no known writer and admits nothing.**
func emit(rig *permRig, events chan store.TreeChangeEvent, name string, fh hash.Hash) {
	events <- store.TreeChangeEvent{
		Path:       "/" + permProbePeerID + "/" + permProbePrefix + name,
		PeerID:     permProbePeerID,
		Hash:       fh,
		ChangeType: store.ChangeCreated,
		Context:    rig.lastContext,
	}
}

// emitFile is bindFile + emit, for the cases that do not need a snapshot
// boundary between them.
func emitFile(t *testing.T, rig *permRig, events chan store.TreeChangeEvent, name string, body []byte) {
	t.Helper()
	emit(rig, events, name, bindFile(t, rig, name, body))
}

// ingestBlob chunks and stores body exactly the way the watcher and
// `local/files:write` do, so the reverse-write circuit breaker's recompute
// agrees with it. Same chunker, same chunk_size.
// It returns the blob hash AND its closure — blob plus every chunk — because
// the reverse write now admits each one for the writer rather than reading
// the store. See bindFile.
func ingestBlob(t *testing.T, cs store.ContentStore, body []byte) (hash.Hash, map[hash.Hash]entity.Entity) {
	t.Helper()
	ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
	blobEnt, chunks, err := content.BuildBlob(body, ranges, types.ChunkingFastCDC, types.DefaultChunkSize)
	if err != nil {
		t.Fatalf("BuildBlob: %v", err)
	}
	closure := make(map[hash.Hash]entity.Entity, len(chunks)+1)
	for _, c := range chunks {
		if _, err := cs.Put(c); err != nil {
			t.Fatalf("put chunk: %v", err)
		}
		closure[c.ContentHash] = c
	}
	bh, err := cs.Put(blobEnt)
	if err != nil {
		t.Fatalf("put blob: %v", err)
	}
	closure[blobEnt.ContentHash] = blobEnt
	return bh, closure
}

func awaitDisk(dir, name string, want []byte, budget time.Duration) bool {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && string(b) == string(want) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// countLines counts LOG LINES containing needle. See the note at the callsite:
// counting substring hits across the whole buffer conflates a message that
// names a path twice with two separate attempts.
func countLines(buf, needle string) int {
	n := 0
	for _, line := range strings.Split(buf, "\n") {
		if strings.Contains(line, needle) {
			n++
		}
	}
	return n
}

func awaitLog(logs *syncBuffer, needle string, budget time.Duration) bool {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), needle) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// snapshotIndex captures every binding in the index. Whole-index rather than
// prefix-scoped on purpose: the question is whether a refusal is recorded
// ANYWHERE, and scoping the snapshot to the paths we already know about would
// make the answer true by construction.
func snapshotIndex(li store.LocationIndex) map[string]string {
	out := map[string]string{}
	for _, e := range li.List("") {
		out[e.Path] = fmt.Sprintf("%v", e.Hash)
	}
	return out
}

func indexDiff(before, after map[string]string) []string {
	var diff []string
	for p, h := range after {
		if old, ok := before[p]; !ok || old != h {
			diff = append(diff, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			diff = append(diff, "(removed) "+p)
		}
	}
	return diff
}
