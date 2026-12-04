package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/entitysdk"
)

// pending_writes.go — the disk-state record: what sync was told to put on
// disk, could not, and must therefore not be read as deleted.
//
// # What asked for this, and what it is NOT
//
// `DOMAIN-LOCAL-FILES` DRAFT 3 §8, which arch wrote from our own WGO-2
// measurement and routed as `ROUTING-2026-11-04-c-entity-workbench-go-…`:
//
//	⛔ No reconciliation — the handler's, a rescan, or a host's own — unbinds
//	   *or rebinds* a path while a pending reverse write is recorded for it
//	   and the disk still matches what the entry recorded. If the disk changed
//	   since, it is a CONFLICT and both versions are kept.
//
// Their §8 answer to our `A-51` fixes three things about the record, and each
// one is load-bearing rather than tidy:
//
//   - **Host-local.** One peer's state, never on the file entity, never
//     replicated. A refusal is a fact about this machine's disk; a peer that
//     learned about it could do nothing with it but act on it wrongly.
//   - **It holds what the disk HELD when the write became pending**, not just
//     that something is pending. That single field is what tells *the write
//     never landed* apart from *the person deleted the old file while the new
//     one waited* — the first is held, the second is a conflict, and they look
//     identical from the disk alone.
//   - **Bounded, and a full record STOPS reconciliation for the root rather
//     than dropping entries.** Eviction would be the dangerous direction: a
//     dropped pending write reads to the sweep as *no pending write*, which is
//     the deletion this record exists to prevent. Refusing to record, and
//     refusing to reconcile while incomplete, fails toward keeping files.
//
// **Arch pins where it is bound from the first implementation that builds it,
// and that is this file** (§2, `A-51`: *"likely you"*). It is bound in the
// tree under [PendingWritePrefix] — the application namespace, not under any
// share prefix and not on the file — so it survives a restart. In-memory would
// have been less code and would have lost the record across exactly the
// restart a disk problem provokes, re-arming the deletion on the next sweep.
//
// # What this is not yet
//
// Arch's §8 also says a pending write is *"retried on the next notification,
// on watcher start, or on request"*. The first of those is how it already
// works — the catch-up supervisor re-derives and the delivery arrives again.
// **The other two are not built**, and the record discharging itself on a
// later successful write ([DischargePendingWrite]) is what makes that
// survivable rather than permanent. Stated here because a reader would
// otherwise assume the whole clause is implemented.

// PendingWritePrefix is where the disk-state record lives, per root:
// `app/workbench/localfiles/pending/{root}/{key}`.
//
// Under `app/workbench/` because it is this host's own state. Deliberately
// NOT under `local/files/`: that prefix is what a share grants on, and a
// record of our disk failures must not be something a sync counterpart can
// read or write.
const PendingWritePrefix = "app/workbench/localfiles/pending/"

// PendingWriteType is the entity type at [PendingWritePrefix].
const PendingWriteType = "workbench/pending-write"

// PendingWriteLimit bounds one root's record.
//
// The bound is per root, because arch's rule stops reconciliation per root —
// one unwritable folder must not stop the sweep on every other folder. 256 is
// chosen to be far above any plausible real refusal set (a refusal is a disk
// or permission fault, which is folder-wide and arrives as one cause) and far
// below a size at which a `List` over the prefix costs anything.
const PendingWriteLimit = 256

// DiskState is what the disk held at the moment a write became pending. The
// values are deliberately only the two the decision needs; see the type
// comment above on why a third "unknown" would be the unsafe default.
type DiskState string

const (
	// DiskAbsent — nothing was at the path when the write was refused. A
	// sweep finding nothing there now agrees with the record, so the path
	// is HELD.
	DiskAbsent DiskState = "absent"
	// DiskPresent — a file was there. A sweep finding nothing there now
	// means the person deleted it while the delivery waited, which is the
	// CONFLICT arm: holding alone would roll their deletion back, and
	// honouring it would delete the newer version at the sender too.
	DiskPresent DiskState = "present"
)

// PendingWrite is one path whose write to disk did not land.
type PendingWrite struct {
	// TreePath is the bare (unqualified) local tree path the write targeted.
	TreePath string `cbor:"tree_path"`
	// Root is the mount root name, so a surface can group by folder and the
	// per-root bound can be counted without re-parsing paths.
	Root string `cbor:"root"`

	// DiskState is what the disk held when this became pending.
	DiskState DiskState `cbor:"disk_state"`
	// DiskBlob is the blob the disk held, when it was known. Zero under
	// [DiskAbsent], and zero under [DiskPresent] when the caller could not
	// name it — in which case a conflict raised from this entry reports its
	// replaced version as unrecoverable rather than guessing.
	DiskBlob hash.Hash `cbor:"disk_blob"`

	// IncomingBlob is the version that was trying to land.
	IncomingBlob hash.Hash `cbor:"incoming_blob"`
	// SourcePeerID is the peer the version came from, for the operator line.
	SourcePeerID string `cbor:"source_peer_id"`

	// Refusal is the status and message the write came back with, verbatim.
	// Kept as text rather than parsed into a code: every refusal we have
	// measured is `500 io_error` with the cause only in the message
	// (`workbench/localfiles_permission_probe_test.go`), so a parsed code
	// would discard the only part that tells an operator what to fix.
	Refusal string `cbor:"refusal"`

	// AtMillis is when the refusal happened, Unix milliseconds.
	AtMillis uint64 `cbor:"at_millis"`
	// Attempts counts refusals at this path, so a surface can tell a
	// transient full disk from a folder that has been unwritable all week.
	Attempts uint32 `cbor:"attempts"`
}

// PendingWriteKey is the single path segment one entry is stored under.
//
// Keyed on the TREE PATH ALONE, which is the opposite choice from
// [ConflictKey] and for a reason: a conflict record is history and every
// collision deserves its own row, whereas a pending write is CURRENT STATE
// and a path has exactly one. A newer delivery for the same path supersedes
// the older pending one — that is the version that would land now.
func PendingWriteKey(treePath string) string {
	sum := sha256.Sum256([]byte(treePath))
	tail := treePath
	if i := strings.LastIndexByte(tail, '/'); i >= 0 {
		tail = tail[i+1:]
	}
	tail = sanitizeKeySegment(tail)
	if tail == "" {
		tail = "path"
	}
	if len(tail) > 40 {
		tail = tail[:40]
	}
	return tail + "-" + hex.EncodeToString(sum[:6])
}

// Key is the entry's own storage key.
func (p PendingWrite) Key() string { return PendingWriteKey(p.TreePath) }

// PendingWrites is one root's record, read and written through the store.
type PendingWrites struct {
	st     *Store
	root   string
	prefix string
}

// PendingWritesFor opens the record for one root on one peer.
func PendingWritesFor(ap *entitysdk.AppPeer, root string) *PendingWrites {
	if ap == nil {
		return &PendingWrites{root: root, prefix: PendingWritePrefix + root + "/"}
	}
	return PendingWritesIn(ap.Store(), root)
}

// PendingWritesIn opens the record over a store directly, for callers that
// hold one without an [entitysdk.AppPeer].
func PendingWritesIn(st *Store, root string) *PendingWrites {
	return &PendingWrites{st: st, root: root, prefix: PendingWritePrefix + root + "/"}
}

// Prefix is where this root's entries live.
func (p *PendingWrites) Prefix() string { return p.prefix }

// List returns the record, oldest refusal first — the order an operator reads
// it in, because the oldest unwritable path is the one that has been wrong
// longest.
func (p *PendingWrites) List() []PendingWrite {
	if p == nil || p.st == nil {
		return nil
	}
	var out []PendingWrite
	for _, e := range p.st.List(p.prefix) {
		key, under := RelativeUnder(e.Path, p.prefix)
		if !under || key == "" || strings.Contains(key, "/") {
			continue
		}
		ent, ok := p.st.Get(e.Path)
		if !ok || ent.Type != PendingWriteType {
			continue
		}
		var pw PendingWrite
		if err := ecf.Decode(ent.Data, &pw); err != nil {
			continue
		}
		out = append(out, pw)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AtMillis != out[j].AtMillis {
			return out[i].AtMillis < out[j].AtMillis
		}
		return out[i].TreePath < out[j].TreePath
	})
	return out
}

// Len is how many paths are pending for this root.
func (p *PendingWrites) Len() int { return len(p.List()) }

// Full reports whether the record has reached [PendingWriteLimit].
//
// A full record is not a soft signal: [SweepMount] and [IngestMissingFiles]
// both refuse to run against one, per arch §8.
func (p *PendingWrites) Full() bool { return p.Len() >= PendingWriteLimit }

// Get reads one entry by tree path.
func (p *PendingWrites) Get(treePath string) (PendingWrite, bool) {
	if p == nil || p.st == nil || treePath == "" {
		return PendingWrite{}, false
	}
	ent, ok := p.st.Get(p.prefix + PendingWriteKey(treePath))
	if !ok || ent.Type != PendingWriteType {
		return PendingWrite{}, false
	}
	var pw PendingWrite
	if err := ecf.Decode(ent.Data, &pw); err != nil {
		return PendingWrite{}, false
	}
	return pw, true
}

// Record puts one refusal in the record.
//
// Refuses once the root's record is full, rather than evicting — see the file
// comment. The refusal is returned so a caller can say so; it is not an error
// the caller can fix, and nothing it does about it should be to carry on as
// though the path were not pending.
func (p *PendingWrites) Record(pw PendingWrite) error {
	if p == nil || p.st == nil {
		return fmt.Errorf("no store for the pending-write record")
	}
	if pw.TreePath == "" {
		return fmt.Errorf("a pending write needs a tree path")
	}
	pw.Root = p.root
	if pw.DiskState == "" {
		pw.DiskState = DiskAbsent
	}
	if pw.AtMillis == 0 {
		pw.AtMillis = uint64(time.Now().UnixMilli())
	}
	// Supersede rather than duplicate, and carry the attempt count across so
	// a repeatedly-refused path says so.
	if prev, ok := p.Get(pw.TreePath); ok {
		pw.Attempts = prev.Attempts + 1
		// The FIRST observation of the disk is the one that matters: it is
		// what the disk held before any of this started. A later attempt
		// seeing the file gone must not overwrite `present` with `absent`
		// and turn a conflict back into a hold.
		if prev.DiskState == DiskPresent {
			pw.DiskState = DiskPresent
			if pw.DiskBlob.IsZero() {
				pw.DiskBlob = prev.DiskBlob
			}
		}
	} else {
		pw.Attempts = 1
		if p.Full() {
			return fmt.Errorf(
				"pending-write record for root %q is full at %d entries: "+
					"reconciliation is stopped for this root until the disk "+
					"accepts writes again and the record drains",
				p.root, PendingWriteLimit)
		}
	}
	if _, err := p.st.Put(p.prefix+pw.Key(), PendingWriteType, pw); err != nil {
		return fmt.Errorf("persist pending write at %s: %w", pw.TreePath, err)
	}
	return nil
}

// Discharge drops one entry, because the write finally landed. Reports
// whether there was one.
func (p *PendingWrites) Discharge(treePath string) (bool, error) {
	if p == nil || p.st == nil || treePath == "" {
		return false, nil
	}
	return p.st.Remove(p.prefix + PendingWriteKey(treePath))
}

// Clear drops the whole record for this root — the operator's escape hatch
// for a folder they have decided to stop syncing, and the test cleanup.
func (p *PendingWrites) Clear() {
	if p == nil || p.st == nil {
		return
	}
	for _, e := range p.st.List(p.prefix) {
		if _, under := RelativeUnder(e.Path, p.prefix); under {
			p.st.Remove(TreeRelative(e.Path))
		}
	}
}

// Summary is one operator-facing line for a pending write.
func (p PendingWrite) Summary() string {
	what := "nothing was at the path"
	if p.DiskState == DiskPresent {
		what = "a file was already there"
	}
	line := fmt.Sprintf("%s — a change from %s could not be written to disk (%s); %s when it was refused",
		p.TreePath, ShortPeerID(p.SourcePeerID), p.Refusal, what)
	if p.Attempts > 1 {
		line += fmt.Sprintf("; refused %d times", p.Attempts)
	}
	return line + ". The folder is NOT being reconciled at this path, so nothing here is deleted"
}
