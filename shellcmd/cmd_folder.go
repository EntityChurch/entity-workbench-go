package shellcmd

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/workbench"
	"entity-workbench-go/workbench/filesplane"
)

// cmd_folder.go — the verb surface for the `files/` plane: a person's own
// folders, with the peer as authority and **no disk required**.
//
// # Why this exists, and why it is D23 and not a nicety
//
// `workbench.CreateFilesFolder` and friends implement
// `PROPOSAL-APP-CONVENTION-FILES` F-1, and until this file existed **nothing
// a person can run reached any of them.** The plane could be created,
// listed, labelled and browsed by a test, and by nothing else. That is
// D23's exact shape — *a model with no surface a user can reach is not
// shipped* — and it is the third time this repo has hit it (the name arc,
// the handler browser, `PeerLiveness`).
//
// ⛔ **And `make reachability` said "ok, every model has a surface" the
// whole time.** The sweep walks `workbench/*_model.go`; the folder API
// lives in `workbench/files_folder.go`, which that glob cannot see. **A
// gate scoped to one corpus reads, to everybody downstream, as a gate on
// the rule** (AP110) — and a clean scan of the wrong corpus prints
// byte-identically to a clean scan. The glob is widened alongside this
// file.
//
// # The verb is `folder`, not `files`
//
// `files` would collide in a reader's head with the OTHER plane — the
// machine's files, reached through `mount` / `mounts` and addressed at
// `local/files/{root}/`. The two are distinguished by
// `GUIDE-PEER-CONCERNS-AND-NAMESPACES` §4.2a and conflating them is the
// thing the `filesplane` package exists to prevent, so the verb names the
// NOUN this plane is about. A folder here has no host directory, needs no
// mount, and is meaningful on a peer with no filesystem at all.

// cmdFolder dispatches the `folder` verb's sub-verbs.
func cmdFolder(sh *Shell, args []string) (Result, error) {
	if len(args) == 0 {
		return Result{}, fmt.Errorf("usage: folder new <label> | folder ls | folder show <id> | " +
			"folder write <id> <name> <text…> | folder rm <id> <name> [--expect <hash>] | " +
			"folder versions <id> [on] | " +
			"folder mirror <id> | " +
			"folder pull <id> <remote-alias> [remote-id] [--records-only] | " +
			"folder fetch <id> <remote-alias> [remote-id] | " +
			"folder follow <id> <remote-alias> [remote-id] | " +
			"folder unfollow <id> <remote-alias> | folder follows | " +
			"folder share <id> <peer-alias> [--pull-only] | " +
			"folder unshare <id> <peer-alias> | folder shares")
	}
	switch args[0] {
	case "new":
		return cmdFolderNew(sh, args[1:])
	case "ls", "list":
		return cmdFolderLs(sh, args[1:])
	case "show":
		return cmdFolderShow(sh, args[1:])
	case "write":
		return cmdFolderWrite(sh, args[1:])
	case "rm":
		return cmdFolderRm(sh, args[1:])
	case "versions":
		return cmdFolderVersions(sh, args[1:])
	case "mirror":
		return cmdFolderMirror(sh, args[1:])
	case "pull":
		return cmdFolderPull(sh, args[1:])
	case "fetch":
		return cmdFolderFetch(sh, args[1:])
	case "follow":
		return cmdFolderFollow(sh, args[1:])
	case "unfollow":
		return cmdFolderUnfollow(sh, args[1:])
	case "follows":
		return cmdFolderFollows(sh, args[1:])
	case "share":
		return cmdFolderShare(sh, args[1:])
	case "unshare":
		return cmdFolderUnshare(sh, args[1:])
	case "shares":
		return cmdFolderShares(sh, args[1:])
	default:
		return Result{}, fmt.Errorf(
			"folder: unknown sub-verb %q (new | ls | show | write | rm | versions | mirror | pull | "+
				"fetch | follow | unfollow | follows | share | unshare | shares)", args[0])
	}
}

// cmdFolderNew creates a folder of the person's own files.
//
// ⚠ **It takes a LABEL and never an id.** F-1 mints the id, requires ≥128
// bits behind it, and forbids deriving it from the label — because every
// attachment (a mount, a share, a history) keys on the folder's prefix, so
// an id that moved when a person renamed would re-key their own history.
// A caller-supplied id is the hole that rule exists to close, which is why
// there is no flag for one.
func cmdFolderNew(sh *Shell, args []string) (Result, error) {
	label := strings.TrimSpace(strings.Join(args, " "))
	if label == "" {
		return Result{}, fmt.Errorf("usage: folder new <label>  (the id is minted; it is never derived from the label)")
	}
	f, err := workbench.CreateFilesFolder(sh.Local.Peer.Store(), label)
	if err != nil {
		return Result{}, fmt.Errorf("folder new: %w", err)
	}
	return LinesResult([]string{
		fmt.Sprintf("created folder %q", f.Display()),
		fmt.Sprintf("  id:     %s", f.ID),
		fmt.Sprintf("  record: %s", filesplane.FolderPath(f.ID)),
		fmt.Sprintf("  files:  %s", filesplane.ContentPrefix(f.ID)),
		"",
		"No directory was created and no mount is involved — this folder lives in",
		"the person's own files and needs no disk. Bind it to a host directory with",
		"`mount` only if you want one.",
	}), nil
}

// cmdFolderLs lists the person's folders.
func cmdFolderLs(sh *Shell, args []string) (Result, error) {
	_ = args
	folders := workbench.ListFilesFolders(sh.Local.Peer.Store())
	if len(folders) == 0 {
		// Not "no folders" alone: an empty plane and an unreadable one are
		// different claims, and this plane is simply empty until somebody
		// makes one. Say where it would be.
		return LinesResult([]string{
			"no folders in your files yet",
			"  make one with `folder new <label>`; it needs no disk and no mount",
		}), nil
	}
	lines := make([]string, 0, len(folders)*2+1)
	lines = append(lines, fmt.Sprintf("folders: %d", len(folders)))
	for _, f := range folders {
		label := f.Record.Label
		if label == "" {
			// F-1 permits showing the id for a folder with no record, and
			// that is the honest rendering: a label is never DERIVED from
			// an id, because a derived one reads as something the person
			// chose. The reason is named so the row is not mistaken for a
			// bug — a `pull` can deliver files before the record.
			lines = append(lines, fmt.Sprintf("  %-34s (no label yet — record not delivered)", f.ID))
			continue
		}
		lines = append(lines, fmt.Sprintf("  %-34s %s", f.ID, label))
	}
	return LinesResult(lines), nil
}

// cmdFolderShow reports one folder: its record, its prefix, and what is in
// it.
func cmdFolderShow(sh *Shell, args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: folder show <id>")
	}
	id := args[0]
	st := sh.Local.Peer.Store()

	f, found, err := workbench.LoadFilesFolder(st, id)
	if err != nil {
		// Present-but-undecodable is its OWN outcome and is reported as
		// one. A surface that renders it as "not found" is lying about
		// which of the two happened (AP33) — and F-8 is the reason it can
		// occur at all: a folder's prefix is a path a sync can deliver
		// anything to.
		return Result{}, fmt.Errorf("folder show %s: %w", id, err)
	}

	lines := []string{fmt.Sprintf("folder %s", id)}
	switch {
	case found:
		lines = append(lines, fmt.Sprintf("  label:  %s", f.Display()))
	default:
		// Not an error: F-11 makes this reachable, because a `pull` can
		// deliver a file before the record. Whether the folder EXISTS is
		// answered by what is under its prefix, below.
		lines = append(lines, "  label:  (no record at "+filesplane.FolderPath(id)+")")
	}
	lines = append(lines,
		fmt.Sprintf("  record: %s", filesplane.FolderPath(id)),
		fmt.Sprintf("  files:  %s", filesplane.ContentPrefix(id)),
	)

	var names []string
	for _, e := range st.List(filesplane.ContentPrefix(id)) {
		if rel, ok := filesplane.RelativeToFolder(e.Path, id); ok {
			names = append(names, rel)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		if !found {
			return Result{}, fmt.Errorf("no folder %q: nothing is bound at %s and its prefix is empty",
				id, filesplane.FolderPath(id))
		}
		lines = append(lines, "", "  (empty)")
		return LinesResult(lines), nil
	}
	lines = append(lines, "", fmt.Sprintf("  %d file(s):", len(names)))
	for _, n := range names {
		lines = append(lines, "    "+n)
	}
	return LinesResult(lines), nil
}

// cmdFolderWrite places text in a folder as a file — F-2's record, and
// the first thing in this tree to write one.
//
// ⚠ **No media type is written, and that is F-2 rather than an
// omission.** `media_type` is a *declaration* by whoever wrote the file,
// and a host that infers one from the name MUST NOT write the guess into
// the record, because two hosts' extension tables differ — the same
// ruling `APP-CONVENTION-APPLICATION` §6.3 already makes for *Open
// with*. Inference belongs at display time, off the record. This verb is
// handed text by a person and has nothing to declare, so the field stays
// absent, which is a different record from one carrying a value (F-10).
//
// ⚠ **No `modified_at` either.** It means *when the writer changed the
// content* and must be carried unchanged by every replica. Writing the
// local clock here would make it this device's observation of its own
// write — exactly the class F-2 removes — and nothing downstream needs
// it. A caller that genuinely holds the writer's time passes it through
// [workbench.FilesFileWriteOptions].
func cmdFolderWrite(sh *Shell, args []string) (Result, error) {
	if len(args) < 3 {
		return Result{}, fmt.Errorf("usage: folder write <id> <name> <text…>")
	}
	id, name := args[0], args[1]
	body := strings.Join(args[2:], " ")

	w, err := workbench.WriteFilesFile(sh.Local.Peer, id, name, []byte(body), workbench.FilesFileWriteOptions{})
	if err != nil {
		return Result{}, fmt.Errorf("folder write: %w", err)
	}
	lines := []string{}
	switch w.Status {
	case workbench.FilesFileUnchanged:
		// F-3: *a party that re-reads or re-saves a file whose bytes hash
		// to the content already bound at that path MUST NOT rebind the
		// path.* Said out loud, because "nothing happened" and "it
		// worked" look the same to a person and only one of them is a
		// no-op they should know about.
		lines = append(lines,
			fmt.Sprintf("unchanged: %s already holds these exact bytes", w.Rel),
			"  nothing was rebound, so no version records a change (F-3)")
	default:
		lines = append(lines, fmt.Sprintf("wrote %s", w.Rel))
	}
	lines = append(lines,
		fmt.Sprintf("  path:    %s", w.Path),
		fmt.Sprintf("  bytes:   %d", w.Size),
		fmt.Sprintf("  content: %s", w.Content),
	)
	if w.Rel != strings.TrimPrefix(name, "/") {
		// F-4 normalizes rather than refusing, and the stated cost is
		// that an app writing a decomposed name reads back the composed
		// one. A person who typed one name and got another is owed the
		// sentence.
		lines = append(lines, "",
			fmt.Sprintf("  the name was normalized to Form C: %q -> %q", name, w.Rel),
			"  one name means the same bytes on every device (F-4); there is no case folding")
	}
	if w.Note != "" {
		lines = append(lines, "", "  note: "+w.Note)
	}
	return LinesResult(lines), nil
}

// cmdFolderRm removes a file from a folder.
//
// ⛔ **It says what still has to happen before the delete is on the
// person's other devices**, and that is the whole reason this verb has
// prose at all. A delete reaches another peer only as a version binding
// the deletion marker; an unversioned folder's delete is not a version
// yet, so the file is still on every other device with nothing failing
// on either side. Both states are locally consistent, which is why only
// a sentence can tell them apart.
//
// ⚠ **The sentence used to be *"this delete stays on this device"*, and
// that was false** — a version made by an explicit `commit` binds the
// marker too (REVISION §6.1 Am. 2), so the delete travels on that road
// as well. See [workbench.FilesDeleteRoad] for how that correction was
// found.
// ⭐ **`--expect <content-hash>` is FILES A12-4's compare-and-remove, and it
// exists because the model had no surface.** A12-4 (arch, 2026-11-28) rules
// that a remove is a `system/tree` `put` with `entity` absent and
// `expected_hash` **the record the remover read**, refusing `409
// hash_mismatch` rather than removing something it never saw.
// `workbench.DeleteFilesFileExpecting` has implemented that since 11-27 and
// **nothing a person could run reached it** — `make reachability` was red for a
// day saying exactly that, which is D23's whole job and the fourth time this
// repo has shipped a model with no surface.
//
// ⚠ **A bare `folder rm` passes a ZERO expectation deliberately, and that is
// A12-4-conformant**: a path typed at a prompt was read from nothing, so there
// is no hash to compare against and arch's §4 says so in as many words. The
// flag is for a caller that LISTED first — a GUI row, a script that read
// `folder show` — and for that caller A12-4's SHOULD is a MUST.
func cmdFolderRm(sh *Shell, args []string) (Result, error) {
	var expect hash.Hash
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--expect" {
			if i+1 >= len(args) {
				return Result{}, fmt.Errorf("folder rm: --expect needs the content hash the " +
					"listing showed (A12-4: a remove names the record it read)")
			}
			// `parseHashHex` and not `hash.ParseHex`: a person copies the
			// hash out of a listing, where it is rendered `ecf-sha256:<hex>`
			// with no format byte, and `hash.ParseHex` correctly rejects that
			// form. The shell-friendly parser already in this package accepts
			// all three spellings a surface here emits.
			parsed, err := parseHashHex(args[i+1])
			if err != nil {
				return Result{}, fmt.Errorf("folder rm: --expect %q is not a content hash: %w",
					args[i+1], err)
			}
			expect = parsed
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	if len(rest) != 2 {
		return Result{}, fmt.Errorf("usage: folder rm <id> <name> [--expect <content-hash>]")
	}
	args = rest
	id := args[0]
	del, err := workbench.DeleteFilesFileExpecting(sh.Local.Peer.Store(), id, args[1], expect)
	if err != nil {
		return Result{}, fmt.Errorf("folder rm: %w", err)
	}
	if !del.Removed {
		return Result{}, fmt.Errorf("folder rm: nothing is bound at %s", del.Path)
	}
	lines := []string{fmt.Sprintf("removed %s", del.Rel), fmt.Sprintf("  path: %s", del.Path)}
	switch del.Road {
	case workbench.FilesDeleteAutoVersioned:
		lines = append(lines, "  this folder is versioned, so the delete reaches the peers that pull it")
	default:
		// ⚠ Not "stays on this device" — that sentence was wrong, and it
		// was wrong in the direction that matters. A delete here is not
		// stuck, it is **not a version yet**: committing the prefix
		// sends it, because an explicit commit binds the deletion marker
		// too (REVISION §6.1 Am. 2). Telling the person it never leaves
		// would have them delete again elsewhere, or trust a copy that
		// is about to vanish.
		lines = append(lines, "", "  ⚠ this delete has not left this device yet.", "  "+del.Note,
			fmt.Sprintf("  turn versions on with `folder versions %s on`", id))
	}
	return LinesResult(lines), nil
}

// cmdFolderMirror writes what the folder holds out to the host directory it is
// mounted on — **the folder → disk direction, as a rough prototype.**
//
// ⚠ **Why this is a verb and not a step inside `folder follow`**, which is
// where it belongs and where it is going. ✅ **The prefix-form blocker is
// gone** — it required a peer-qualified root prefix while our `mount` verb
// registers relative ones, and core-go fixed both sides at `4853b2c3`
// (gated here by `TestARelativeRootPrefixIsReachableFromADispatchedWrite`).
// What the standing wiring now waits on is this road's own two gaps, not the
// kernel's: **the delete, and one conflict authority rather than two**
// (`workbench/files_folder_disk.go` lists them, and arch's LOCAL-FILES rework
// answers the conflict question first). The verb stays until then, because a
// person being able to run the road and read exactly what it says is how both
// gaps got named.
func cmdFolderMirror(sh *Shell, args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: folder mirror <id>")
	}
	res, err := workbench.MirrorFolderToDisk(context.Background(), sh.Local.Peer, args[0])
	if err != nil {
		return Result{}, fmt.Errorf("folder mirror: %w", err)
	}
	lines := []string{res.Summary(), ""}
	for _, f := range res.Files {
		switch f.Status {
		case workbench.FolderDiskWritten:
			lines = append(lines, fmt.Sprintf("    · %s — written", f.Rel))
		default:
			lines = append(lines, fmt.Sprintf("    ! %s — %s: %s", f.Rel, f.Status, f.Reason))
		}
	}
	// ⛔ **The not-mounted case is answered once, and it is answered with the
	// verb that fixes it.** It used to print one 404 per file and leave the
	// person to infer the cause from a kernel code; the cause is one fact
	// about the folder, so it reads as one sentence.
	if res.NotMounted {
		lines = append(lines, "",
			"  Nothing is mounted at this folder's prefix on this device, so there is no host",
			"  directory to write to. Mount one with `mount`, then run this again.")
	} else if res.Refused > 0 {
		lines = append(lines, "",
			"  A refusal above is the finding: each names the admission rule that stopped it.",
			"  This road is a prototype — workbench/files_folder_disk.go lists what it does",
			"  not do yet (no delete, no conflict handling).")
	}
	return LinesResult(lines), nil
}

// cmdFolderVersions reports, and turns on, F-7's versions attachment.
//
// ⚠ **It is not a preference.** Versions are what a pull follows, so a
// folder without them cannot be kept current in either direction and a
// delete in it cannot travel. The verb exists because that is a choice
// with consequences a person should be able to see and make, rather than
// a flag a host sets behind them.
func cmdFolderVersions(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 || len(args) > 2 {
		return Result{}, fmt.Errorf("usage: folder versions <id> [on]")
	}
	id := args[0]
	st := sh.Local.Peer.Store()

	if len(args) == 2 {
		if args[1] != "on" {
			// Deliberately no `off`. Removing the attachment from a
			// folder that another device is pulling makes that device's
			// pulls stop converging with no error anywhere, and
			// retention is what a deleted file is recovered from — so
			// turning it off is not the inverse of turning it on, and it
			// is not shipped as if it were.
			return Result{}, fmt.Errorf("folder versions: the only argument is `on` " +
				"(there is no `off`: another device may be pulling this folder, and its " +
				"pulls would stop converging with nothing reporting why — use " +
				"`revision config delete <id>` if you really mean it)")
		}
		v, err := workbench.EnableFilesFolderVersions(context.Background(), sh.Local.Peer, id)
		if err != nil {
			return Result{}, fmt.Errorf("folder versions: %w", err)
		}
		return LinesResult([]string{
			fmt.Sprintf("versions are on for folder %s", id),
			fmt.Sprintf("  prefix: %s", v.Prefix),
			fmt.Sprintf("  config: %s", v.ConfigPath),
			"",
			"Every change in this folder now makes a version. That is what another peer",
			"follows when it pulls, and it is what makes a delete reach it.",
		}), nil
	}

	v, on := workbench.FilesFolderVersionsEnabled(st, id)
	if !on {
		return LinesResult([]string{
			fmt.Sprintf("versions are OFF for folder %s", id),
			fmt.Sprintf("  prefix: %s", v.Prefix),
			"",
			"Without them this folder cannot be kept the same as another peer's copy,",
			"and a delete in it stays on this device.",
			fmt.Sprintf("  turn them on with `folder versions %s on`", id),
		}), nil
	}
	return LinesResult([]string{
		fmt.Sprintf("versions are on for folder %s", id),
		fmt.Sprintf("  prefix: %s", v.Prefix),
		fmt.Sprintf("  config: %s", v.ConfigPath),
	}), nil
}

// cmdFolderPull keeps a folder current from a connected peer — F-11's
// one dispatched `pull`, under the rule the folder itself carries
// (F-13).
//
// The optional third argument is the folder's id **on the other peer**.
// It differs by construction when the counterpart is another person,
// because F-7 makes accepting a share the person's act of placing it:
// the receiving host creates a folder of its own, with its own id.
// Between two of one person's devices the id is the same and the
// argument is left off.
func cmdFolderPull(sh *Shell, args []string) (Result, error) {
	// `--records-only` stops after the records. F-14 makes *which bytes a
	// device keeps* that device's choice, and the per-device record that
	// choice belongs in does not exist yet — so this flag is the interim
	// surface for it, and it is a flag rather than the default because a
	// person who asks for a folder means the files in it.
	recordsOnly := false
	var positional []string
	for _, a := range args {
		if a == "--records-only" {
			recordsOnly = true
			continue
		}
		positional = append(positional, a)
	}
	args = positional
	if len(args) < 2 || len(args) > 3 {
		return Result{}, fmt.Errorf("usage: folder pull <id> <remote-alias> [remote-id] [--records-only]")
	}
	id, alias := args[0], args[1]
	var opts workbench.FilesFolderPullOptions
	if len(args) == 3 {
		opts.RemoteFolderID = args[2]
	}

	pc, err := sh.connForPeerRef(alias)
	if err != nil {
		return Result{}, fmt.Errorf("folder pull: %w", err)
	}
	alias = pc.Alias

	res, err := workbench.PullFilesFolder(context.Background(), sh.Local.Peer, id, pc.PeerID, opts)
	if err != nil {
		return Result{}, fmt.Errorf("folder pull: %w", err)
	}

	lines := []string{
		res.Summary(),
		"",
		fmt.Sprintf("  prefix:  %s", res.Prefix),
		fmt.Sprintf("  from:    %s at %s", alias, res.RemotePrefix),
		fmt.Sprintf("  status:  %s", res.Merge.Status),
	}
	if !res.Merge.Version.IsZero() {
		lines = append(lines, fmt.Sprintf("  version: %s", res.Merge.Version))
	}
	// The rule is reported whether or not it was agreed, because
	// "merged" says nothing about which rule decided a collision, and
	// F-13's fallback is a *different outcome* (a reported conflict)
	// rather than a quieter version of the same one.
	if res.Agreed {
		lines = append(lines, fmt.Sprintf("  rule:    %s / %s (both sides carry it)",
			res.Applied.Strategy, res.Applied.DeletionResolution))
	} else {
		lines = append(lines, fmt.Sprintf("  rule:    %s / %s — the two sides do NOT hold the same rule",
			res.Applied.Strategy, res.Applied.DeletionResolution),
			fmt.Sprintf("           ours %s/%s, theirs %s/%s",
				res.OurRule.Strategy, res.OurRule.DeletionResolution,
				res.TheirRule.Strategy, res.TheirRule.DeletionResolution),
			"           so a collision becomes a conflict to resolve, not a guess")
	}
	if n := len(res.Merge.Conflicts); n > 0 {
		lines = append(lines, "", fmt.Sprintf("  %d conflicted path(s):", n))
		for _, p := range res.Merge.Conflicts {
			lines = append(lines, "    ! "+p)
		}
	}
	for _, note := range res.Notes {
		lines = append(lines, "", "  note: "+note)
	}

	// F-14's second leg, in the same verb and reported as its own section.
	//
	// ⚠ **The two legs stay visibly separate and that is the MUST, not a
	// layout choice.** F-14 forbids reporting a pull's success as the folder
	// being on this device, so the records line and the bytes line are never
	// merged into one verdict: a person has to be able to see that the shape
	// converged and the content did not.
	if recordsOnly {
		lines = append(lines, "",
			"  bytes:   not fetched (--records-only) — the files are listed here and their "+
				"content is still on "+alias,
			"           run `folder fetch "+id+" "+alias+"` to bring it here")
		return LinesResult(lines), nil
	}
	bytes, err := workbench.FetchFolderBytes(context.Background(), sh.Local.Peer, id, pc.PeerID,
		workbench.FolderBytesOptions{RemoteFolderID: opts.RemoteFolderID})
	if err != nil {
		// The records DID converge, so this is reported and not returned as
		// the verb's error: losing the first leg's result because the second
		// failed would make a person re-run a merge that already happened.
		lines = append(lines, "",
			"  bytes:   the byte leg could not run: "+err.Error(),
			"           the records above converged; retry with `folder fetch "+id+" "+alias+"`")
		return LinesResult(lines), nil
	}
	lines = append(lines, "", "  bytes:   "+bytes.Summary())
	lines = append(lines, folderBytesDetail(bytes, alias)...)
	return LinesResult(lines), nil
}

// cmdFolderFetch runs F-14's second leg on its own, for a folder whose
// records are already here.
//
// It exists as its own verb for the two states `folder pull` leaves behind: a
// `--records-only` pull, and a pull whose holder went away mid-leg. Both are
// *the folder is listed and some of it has no bytes*, and the fix for both is
// to ask again — so the surface that asks again is a verb rather than a
// repeated pull, which would re-merge to say nothing new.
func cmdFolderFetch(sh *Shell, args []string) (Result, error) {
	if len(args) < 2 || len(args) > 3 {
		return Result{}, fmt.Errorf("usage: folder fetch <id> <remote-alias> [remote-id]")
	}
	id, alias := args[0], args[1]
	var opts workbench.FolderBytesOptions
	if len(args) == 3 {
		opts.RemoteFolderID = args[2]
	}
	pc, err := sh.connForPeerRef(alias)
	if err != nil {
		return Result{}, fmt.Errorf("folder fetch: %w", err)
	}
	alias = pc.Alias
	res, err := workbench.FetchFolderBytes(context.Background(), sh.Local.Peer, id, pc.PeerID, opts)
	if err != nil {
		return Result{}, fmt.Errorf("folder fetch: %w", err)
	}
	lines := append([]string{res.Summary(), ""}, folderBytesDetail(res, alias)...)
	return LinesResult(lines), nil
}

// folderBytesDetail is the per-file report, listing only what a person has to
// act on.
//
// ⛔ **A file whose bytes are elsewhere is never called missing, empty or
// deleted** — F-14 fixes those words as MUST NOTs, because each of them says
// *this file is gone* about a file that is perfectly intact on another device.
// The sentence is *not available until <holder> is reachable*.
func folderBytesDetail(b workbench.FolderBytes, alias string) []string {
	var lines []string
	for _, f := range b.Files {
		switch f.Status {
		case workbench.FolderBytesHeld, workbench.FolderBytesFetched:
			continue
		case workbench.FolderBytesNotHeldThere:
			lines = append(lines, fmt.Sprintf("    · %s — listed here; %s does not hold its content (%s)",
				f.Rel, alias, f.Reason))
		case workbench.FolderBytesUnavailable:
			lines = append(lines, fmt.Sprintf("    · %s — listed here, not available until %s is reachable (%s)",
				f.Rel, alias, f.Reason))
		case workbench.FolderBytesNotAFile:
			lines = append(lines, fmt.Sprintf("    ! %s — %s", f.Rel, f.Reason))
		}
	}
	if len(lines) > 0 {
		lines = append([]string{fmt.Sprintf("  %d file(s) need attention:", len(lines))}, lines...)
	}
	return lines
}

// cmd_folder_follow — the standing pull's verb surface.
//
// ⭐ **This is the verb the product was missing.** Every other folder verb is
// one act by one person: create, write, share, accept, pull, fetch. `folder
// follow` is the one that makes a folder stay the same on two devices without
// anybody doing anything, which is what a person means by *sync*.
//
// The three verbs are deliberately not two. `follows` exists because a
// standing thing with no listing is a standing thing nobody can check, and the
// column it exists for is **declared vs running**: the declaration is durable
// and the loop is a goroutine in this process, so after a restart every follow
// is declared and none is running until something restarts it. Reporting one
// number would be reporting whichever of those two we happened to read.

// cmdFolderFollow starts the standing pull for one folder from one peer.
func cmdFolderFollow(sh *Shell, args []string) (Result, error) {
	if len(args) < 2 || len(args) > 3 {
		return Result{}, fmt.Errorf("usage: folder follow <id> <remote-alias> [remote-id]")
	}
	id, alias := args[0], args[1]
	var opts workbench.FolderFollowOptions
	if len(args) == 3 {
		opts.RemoteFolderID = args[2]
	}
	pc, err := sh.connForPeerRef(alias)
	if err != nil {
		return Result{}, fmt.Errorf("folder follow: %w", err)
	}
	alias = pc.Alias

	// ⛔ **A follow that joins turns versions ON, and this used to be left to
	// the person.** `BW-28e-1`, found by `entity-browser-rust` running the
	// A — B — C chain with this shell at C: the follow joined, C's `folder
	// write` printed a content hash, B's doorbell rang, **and B's pull of C
	// answered `already_in_sync` with C's head unmoved.** `folder versions
	// <id>` at C read *off*. After their person ran `folder versions <id> on`,
	// the same edit crossed in 1.0–2.0 s on every run.
	//
	// ⚠ **It is the worst failure shape available**: green at both ends,
	// nothing moved, no error to chase — the same class `folder share` already
	// warns about, seen from the follower's side. Under A6-1 a follower is a
	// **member** of one folder, not a reader of a copy, so its own edits must
	// travel; a member whose writes mint no version is a member in name only.
	//
	// Before the follow, not after: joining is becoming a member, so the
	// merge the first pull performs is versioned too and our head exists from
	// the join rather than from our first local write. **Not unwound if the
	// follow then fails** — the config is idempotent, and a person who had
	// turned versions on themselves would have them turned off by the unwind,
	// which is worse than a config over a prefix nothing is bound at.
	versionsWereOn := false
	if _, on := workbench.FilesFolderVersionsEnabled(sh.Local.Peer.Store(), id); on {
		versionsWereOn = true
	} else if _, err := workbench.EnableFilesFolderVersions(context.Background(), sh.Local.Peer, id); err != nil {
		return Result{}, fmt.Errorf("folder follow: versions could not be turned on for %s, "+
			"so the follow is not started rather than started as a member whose own edits "+
			"would never travel: %w", id, err)
	}

	follow, err := workbench.StartFolderFollow(context.Background(), sh.Local.Peer, id, pc.PeerID, opts)
	if err != nil {
		return Result{}, fmt.Errorf("folder follow: %w", err)
	}

	// The declaration, so a restart knows what to restore. Written AFTER the
	// follow established: a declaration for a follow that was refused would
	// make every subsequent boot retry something that cannot work, and report
	// it as restored.
	if err := workbench.SaveFolderFollow(sh.Local.Peer.Store(), workbench.FolderFollowBindingData{
		RemotePeerID:   pc.PeerID,
		FolderID:       id,
		RemoteFolderID: opts.RemoteFolderID,
		HeadPath:       follow.HeadPath(),
		SubscriptionID: follow.SubscriptionID(),
	}); err != nil {
		_ = follow.Stop()
		return Result{}, fmt.Errorf("folder follow: established and could not be recorded, "+
			"so it is stopped rather than left running undeclared: %w", err)
	}
	sh.registerFolderFollow(pc.PeerID, id, follow)

	lines := []string{
		fmt.Sprintf("following %s from %s", id, alias),
		"",
		fmt.Sprintf("  watching: %s", follow.HeadPath()),
		fmt.Sprintf("  on %s's commit, this device pulls the folder and fetches the bytes", alias),
	}
	if !versionsWereOn {
		lines = append(lines,
			fmt.Sprintf("  versions: turned ON for %s, so this device's own edits travel back", id))
	}
	if run, ok := follow.Last(); ok {
		lines = append(lines, "", "  "+folderFollowRunLine(run))
	}
	return LinesResult(lines), nil
}

// cmdFolderUnfollow stops the standing pull and drops the declaration.
func cmdFolderUnfollow(sh *Shell, args []string) (Result, error) {
	if len(args) != 2 {
		return Result{}, fmt.Errorf("usage: folder unfollow <id> <remote-alias>")
	}
	id, alias := args[0], args[1]
	pc, err := sh.connForPeerRef(alias)
	if err != nil {
		return Result{}, fmt.Errorf("folder unfollow: %w", err)
	}
	alias = pc.Alias

	var lines []string
	if follow := sh.takeFolderFollow(pc.PeerID, id); follow != nil {
		if err := follow.Stop(); err != nil {
			// Reported, not returned: the loop is stopped either way, and the
			// remote cancel failing is a thing the person should see rather
			// than a reason to leave the follow registered.
			lines = append(lines, "  note: the subscription could not be cancelled at "+
				alias+": "+err.Error())
		}
	} else {
		lines = append(lines, "  note: nothing was running here for that pair — "+
			"declared follows are not running until something restarts them")
	}
	removed, err := workbench.RemoveFolderFollow(sh.Local.Peer.Store(), pc.PeerID, id)
	if err != nil {
		return Result{}, fmt.Errorf("folder unfollow: %w", err)
	}
	if !removed {
		lines = append(lines, "  note: no declaration was bound for that pair either")
	}
	return LinesResult(append([]string{
		fmt.Sprintf("no longer following %s from %s", id, alias), ""}, lines...)), nil
}

// cmdFolderFollows lists what this peer follows, declared and running.
func cmdFolderFollows(sh *Shell, args []string) (Result, error) {
	if len(args) != 0 {
		return Result{}, fmt.Errorf("usage: folder follows")
	}
	declared, undecodable := workbench.LoadFolderFollows(sh.Local.Peer.Store())
	if len(declared) == 0 && len(undecodable) == 0 {
		return LinesResult([]string{
			"this device follows no folders",
			"",
			"  `folder follow <id> <remote-alias>` keeps a folder in step with that peer:",
			"  their commit, this device pulls and fetches the bytes, with nobody asking",
		}), nil
	}
	lines := []string{fmt.Sprintf("%d folder(s) declared as followed:", len(declared)), ""}
	for _, d := range declared {
		alias := sh.AliasFor(d.RemotePeerID)
		if alias == "" {
			alias = d.RemotePeerID
		}
		follow, running := sh.RunningFolderFollow(d.RemotePeerID, d.FolderID)
		state := "DECLARED, not running in this process"
		if running {
			// ⚠ **Three states, not two.** A follower with no head
			// subscription is still converging on its timer (A10-1), so
			// calling it *stopped* would send a person to re-issue a follow
			// that is working — and calling it plain *running* would hide that
			// a far-side commit no longer wakes it, which is the slower of the
			// two convergence paths.
			state = "running"
			if !follow.Subscribed() {
				state = "running on its timer, with no head subscription yet"
			}
		}
		lines = append(lines, fmt.Sprintf("  %s from %s — %s", d.FolderID, alias, state))
		if running {
			if run, ok := follow.Last(); ok {
				lines = append(lines, "      "+folderFollowRunLine(run))
			} else {
				lines = append(lines, "      no run yet")
			}
		}
	}
	for _, u := range undecodable {
		lines = append(lines, "", "  ! "+u+" is at a follow path and is not a follow record")
	}
	return LinesResult(lines), nil
}

// folderFollowRunLine is one run, said in a sentence.
//
// ⛔ **It never reports a run as simply fine.** F-14 makes *the records
// converged* and *the folder is here* different claims, so the three states a
// run can leave — converged, records-only, failed — each get their own
// sentence, and the pending count is never rendered as a file being missing.
func folderFollowRunLine(run workbench.FolderFollowRun) string {
	switch {
	case run.Err != "":
		return fmt.Sprintf("run %d (%s) did not complete: %s", run.Seq, run.Trigger, run.Err)
	// ⛔ **`remote_empty` is NOT convergence, and it used to print as it.**
	// A folder whose holder never turned versions on has no versions to pull,
	// so every run returns `remote_empty` with nothing fetched and fell into
	// the default arm below — rendering *"every file is on this device"* to a
	// person whose folder is empty and will stay empty. Found 2026-11-27 by
	// `scripts/folder-sync-ws.sh` on its first run, where the harness itself
	// had forgotten `folder versions on`: the follower reported that sentence
	// while `folder show` on the same peer answered *nothing is bound … and
	// its prefix is empty.*
	//
	// `workbench.FilesFolderPull.Summary()` has always said this correctly
	// (*"has no versions of this folder yet — nothing to converge"*). The
	// knowledge existed one layer down and this line threw it away, which is
	// why the fix belongs here and not in the model.
	case run.MergeStatus == "remote_empty":
		return fmt.Sprintf("run %d (%s): the holder has no versions of this folder yet, so "+
			"nothing has converged — `folder versions <id> on` is what makes a folder "+
			"followable, and it is set by the peer that HOLDS it", run.Seq, run.Trigger)
	case len(run.Conflicts) > 0:
		return fmt.Sprintf("run %d (%s): %s, %d conflicted path(s) to resolve, %d file(s) fetched",
			run.Seq, run.Trigger, run.MergeStatus, len(run.Conflicts), run.Fetched)
	case run.Retryable > 0:
		return fmt.Sprintf("run %d (%s): %s, %d file(s) fetched, %d not available until the "+
			"holder is reachable", run.Seq, run.Trigger, run.MergeStatus, run.Fetched, run.Retryable)
	case run.Pending > 0:
		// Pending with nothing retryable is D-5's state and only D-5's: the
		// holder is reachable and serving, and this connection cannot carry
		// the file. F-14's *not available until the holder is reachable* is
		// the wrong sentence — the holder IS reachable.
		return fmt.Sprintf("run %d (%s): %s, %d file(s) fetched, %d too large to fetch over "+
			"this connection", run.Seq, run.Trigger, run.MergeStatus, run.Fetched, run.Pending)
	default:
		return fmt.Sprintf("run %d (%s): %s, %d file(s) fetched, every file is on this device",
			run.Seq, run.Trigger, run.MergeStatus, run.Fetched)
	}
}

// RestoreFolderFollows restarts the standing pull for every folder this peer
// declares as followed from the named counterpart.
//
// ⭐ **This is the half `sync_binding.go` paid for, and the shape differs.** A
// sync's subscription is persistent kernel state the engine rebuilds at open,
// so a restored sync works without anything on our side. A follow's loop is a
// goroutine, so the declaration alone restores nothing — and the failure is
// silent in the worst way: `folder follows` lists the folder, the person
// believes it is syncing, and it has not converged since the last restart.
//
// Called on connect for the counterpart just connected. **The boot-time half
// is [ShellWorkspace.ResumeDeclaredFolderFollows]** — this one stays because
// `connect` is also how a person adds a peer mid-session, and resuming its
// follows at that moment is a round earlier than the next tick.
func RestoreFolderFollows(sh *Shell, remotePeerID string) (restored int, problems []string) {
	declared, undecodable := workbench.LoadFolderFollows(sh.Local.Peer.Store())
	problems = append(problems, undecodable...)
	for _, d := range declared {
		if d.RemotePeerID != remotePeerID {
			continue
		}
		if _, already := sh.RunningFolderFollow(d.RemotePeerID, d.FolderID); already {
			continue
		}
		follow, err := workbench.StartFolderFollow(context.Background(), sh.Local.Peer,
			d.FolderID, d.RemotePeerID, workbench.FolderFollowOptions{
				RemoteFolderID: d.RemoteFolderID,
			})
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s from %s: %v", d.FolderID, remotePeerID, err))
			continue
		}
		sh.registerFolderFollow(d.RemotePeerID, d.FolderID, follow)
		restored++
	}
	return restored, problems
}

// ResumeDeclaredFolderFollows restarts the standing pull for EVERY folder this
// peer declares as followed, from every counterpart, whether or not anything
// is connected yet.
//
// ⛔ **The gap this closes, and it was invisible from every surface.**
// `RestoreFolderFollows` runs on `connect` only. But the REPL, the console and
// the GUI all reconnect their declared devices at boot through the reconciler
// and **never call the `connect` verb** — so a person who restarted
// entity-shell had their peers back, their folders listed by
// `folder follows`, and nothing converging until they happened to type
// `connect` for a peer that was already connected. FILES A10-1 makes this a
// `[MUST]`: *what a device keeps, and which peers it keeps the folder in step
// with, survive a restart.* A durable declaration that no process acts on does
// not survive anything.
//
// ⚠ **Every follow is resumed with [workbench.FolderFollowOptions.ResumeUnreachable]**,
// because at this point in a boot nothing has dialled. A follower whose
// counterpart is unreachable is established, says so in its run history, and
// converges on the first tick after a route exists — which is what makes this
// safe to call before the reconciler rather than after it, and what makes it
// correct for a peer that is simply switched off.
//
// It does not dial. See [workbench.FolderFollow.ensureSubscribed] — the same
// rule the catch-up supervisor keeps, for the same reason.
//
// Idempotent: a pair already running is skipped, so calling this and then
// `connect` costs nothing.
func (ws *ShellWorkspace) ResumeDeclaredFolderFollows() (resumed int, problems []string) {
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		return 0, nil
	}
	declared, undecodable := workbench.LoadFolderFollows(ws.Local.Peer.Store())
	problems = append(problems, undecodable...)
	for _, d := range declared {
		if _, already := ws.RunningFolderFollow(d.RemotePeerID, d.FolderID); already {
			continue
		}
		follow, err := workbench.StartFolderFollow(context.Background(), ws.Local.Peer,
			d.FolderID, d.RemotePeerID, workbench.FolderFollowOptions{
				RemoteFolderID:    d.RemoteFolderID,
				ResumeUnreachable: true,
			})
		if err != nil {
			// With ResumeUnreachable set, only a malformed declaration can
			// land here — a folder id that no longer validates, or a record
			// naming no counterpart. Named, never swallowed: it is a folder
			// that will not converge and the person is the only one who can
			// act.
			problems = append(problems, fmt.Sprintf("%s from %s: %v",
				d.FolderID, d.RemotePeerID, err))
			continue
		}
		ws.registerFolderFollow(d.RemotePeerID, d.FolderID, follow)
		resumed++
	}
	return resumed, problems
}

// cmdFolderShare grants a peer the authority to read — and optionally to keep
// current — one files-plane folder.
//
// ⭐ **`BW-25c-1`, and it is the verb that was missing from the granting
// side.** `entity-browser-rust` found it by running their reader against this
// host: `FolderFollowerGrants` and `FolderPullSenderGrants` had no caller
// outside tests, so a person at this shell could follow a folder and not share
// one, and their cross-impl rig had to drive our exported Go API from a program
// in their tree to build the fixture.
//
// ⚠ **`share <root>` is NOT this.** That verb is the LOCAL-FILES mount share —
// a disk root, the mirror road, and `FolderData`'s id space. This one names
// F-1's folder id and grants the FILES-plane road. The two are different
// objects with different ids, which is why this is a new verb and not a flag
// on that one (see workbench/files_share.go).
//
// It records a declaration and then asks the reconciler to re-derive the
// peer's policy row. **Not a direct policy write** — that would be erased on
// the next pass, which is AP68.
func cmdFolderShare(sh *Shell, args []string) (Result, error) {
	pullOnly := false
	var rest []string
	for _, a := range args {
		if a == "--pull-only" {
			pullOnly = true
			continue
		}
		rest = append(rest, a)
	}
	if len(rest) != 2 {
		return Result{}, fmt.Errorf("usage: folder share <id> <peer-alias> [--pull-only]")
	}
	id, alias := rest[0], rest[1]
	if err := filesplane.ValidateFolderID(id); err != nil {
		return Result{}, fmt.Errorf("folder share: %w", err)
	}
	if _, ok, err := workbench.LoadFilesFolder(sh.Local.Peer.Store(), id); err != nil || !ok {
		// Refused rather than allowed-and-useless. A grant over a folder that
		// is not here is a well-formed authorization for a prefix nothing is
		// bound at: the counterpart's pull answers empty, and nothing on
		// either side reports a problem.
		return Result{}, fmt.Errorf("folder share: no folder %s on this device "+
			"(`folder ls` lists them)", id)
	}
	// ⛔ **This used to be `sh.Conns[alias]` alone**, which meant a peer that
	// *dialed us* had no name this verb would accept — see `peer_ref.go`. A
	// browser cannot listen, so that was increment 1 blocked at this line.
	pc, err := sh.connForPeerRef(alias)
	if err != nil {
		return Result{}, fmt.Errorf("folder share: %w", err)
	}
	alias = pc.Alias

	if err := workbench.SaveFilesShare(sh.Local.Peer.Store(), workbench.FilesShareData{
		PeerID:          pc.PeerID,
		FolderID:        id,
		CreatedAtMillis: uint64(time.Now().UnixMilli()),
		Follow:          !pullOnly,
	}); err != nil {
		return Result{}, fmt.Errorf("folder share: %w", err)
	}

	// DERIVED from the declaration, exactly as the mirror road's `share`
	// does it — see share_op.go's note at the same call, and AP68.
	changed, err := sh.ApplyDeclaredPolicy(pc.PeerID, "folder share: "+id)
	if err != nil {
		// Unwind the declaration: an intention recorded with no authority
		// behind it reads from `folder shares` as a working share.
		_, _ = workbench.RemoveFilesShare(sh.Local.Peer.Store(), pc.PeerID, id)
		return Result{}, fmt.Errorf("folder share: declared and could not be authorized, "+
			"so the declaration is withdrawn rather than left unbacked: %w", err)
	}

	road := "pull it on demand, and keep it current by watching its head"
	if pullOnly {
		road = "pull it on demand (no head subscription, so nothing of theirs wakes on a commit)"
	}
	lines := []string{
		fmt.Sprintf("%s may now read folder %s", alias, id),
		"",
		"  they can: " + road,
		"  the grant covers: " + workbench.SummarizeGrants(folderShareGrantsFor(sh, id, pullOnly)),
	}

	// ⛔ **The same class as the refusal above, and it was not covered.** That
	// one refuses a share over a folder that is not here, because *"a grant
	// over a folder that is not here is a well-formed authorization for a
	// prefix nothing is bound at: the counterpart's pull answers empty, and
	// nothing on either side reports a problem."* **A folder with versions OFF
	// fails identically**: the grant is well-formed, the counterpart's pull
	// answers `remote_empty`, both sides report success, and nothing ever
	// converges. Said rather than refused, because enabling versions after
	// sharing is a legitimate order and refusing would break it.
	//
	// Found 2026-11-27 by `scripts/folder-sync-ws.sh`, whose own first run
	// made exactly this mistake and was told the share was fine. ⚠ It is the
	// worst failure available in a cross-implementation run: both ends green,
	// nothing transferred, and no error to chase.
	if _, on := workbench.FilesFolderVersionsEnabled(sh.Local.Peer.Store(), id); !on {
		lines = append(lines, "",
			"  ⚠ versions are OFF for this folder, so there is nothing for them to follow.",
			"    Their pull will answer \"no versions yet\" and converge nothing, and neither",
			"    side will report an error. Run `folder versions "+id+" on` to fix it.")
	}
	if !changed {
		lines = append(lines, "",
			"  note: their policy row already carried this — nothing changed in the substrate")
	}
	// ⛔ **Said every time, because it is the part that surprises.** A policy
	// row becomes authority at the HANDSHAKE, so a peer connected right now
	// holds what it was given when it connected.
	reconnected, note := sh.refreshGrantConnection(pc.PeerID)
	if reconnected {
		lines = append(lines, "", "  reconnected to "+alias+" so the new grant is in force now")
	} else {
		lines = append(lines, "",
			"  ! a grant takes effect at the next handshake — "+note)
	}
	return LinesResult(lines), nil
}

// folderShareGrantsFor is the grant set this share authorizes, for the
// summary line only. Derived the same way the reconciler derives it, so the
// sentence a person reads cannot drift from what was written.
func folderShareGrantsFor(sh *Shell, folderID string, pullOnly bool) []types.GrantEntry {
	if pullOnly {
		return workbench.FolderPullSenderGrants([]string{folderID})
	}
	return workbench.FolderFollowerGrants(sh.Local.Peer.PeerID(), []string{folderID})
}

// cmdFolderUnshare withdraws one files-plane share.
//
// ⛔ **This verb used to withdraw a declaration and nothing else, and that is
// the defect, not a gap.** It called `ApplyDeclaredPolicy`, which is the SHARE
// path's helper and **deliberately does not remove a row** — *"withdrawing
// access is an operator's decision to make (`unshare`, via
// WithdrawDeclaredPolicy), and a verb that half-failed must not take it as a
// side effect."* So on the files plane:
//
//   - **the policy row survived the unshare with every folder grant in it**,
//     whenever the unshared folder was the only thing declared for that peer —
//     `declaredGrantsFor` then returns the empty set, and the empty set is the
//     one input `ApplyDeclaredPolicy` treats as *change nothing*;
//   - **no token was ever revoked**, so capabilities already minted from the
//     withdrawn grant stayed live until they expired.
//
// Both halves of APP-CONVENTION-SHARE §3.1 Am. 1's two-step MUST were missing,
// on the newer of the two roads, while the older one (`Unshare`, the LOCAL-FILES
// mirror) has done it correctly since the rule landed. **Measured, not read**:
// `cmd_folder_revoked_watch_test.go` set out to answer somebody else's question
// about subscriptions, could not get the revoke to land, and the diagnostic
// printed the full grant set still sitting in the row after the verb reported
// success. Nothing was lying — every sentence the verb printed was about the
// declaration, which really had gone.
//
// ⚠ **The shape to carry away: a helper whose doc comment names the OTHER
// caller's verb is a helper you are probably using wrongly.**
// `ApplyDeclaredPolicy`'s comment said *"`unshare`, via
// WithdrawDeclaredPolicy"* — the right answer was in the function this verb
// was calling, in the sentence explaining why it would not do what the verb
// needed.
func cmdFolderUnshare(sh *Shell, args []string) (Result, error) {
	if len(args) != 2 {
		return Result{}, fmt.Errorf("usage: folder unshare <id> <peer-alias>")
	}
	id, alias := args[0], args[1]
	pc, err := sh.connForPeerRef(alias)
	if err != nil {
		return Result{}, fmt.Errorf("folder unshare: %w", err)
	}
	alias = pc.Alias
	removed, err := workbench.RemoveFilesShare(sh.Local.Peer.Store(), pc.PeerID, id)
	if err != nil {
		return Result{}, fmt.Errorf("folder unshare: %w", err)
	}
	lines := []string{fmt.Sprintf("%s no longer has folder %s declared", alias, id), ""}
	if !removed {
		lines = append(lines, "  note: no share of that folder with that peer was declared")
	}
	// Step 1: re-derive the row from what is still declared, and REMOVE it when
	// nothing is. Reads and records the removed set before the write, because
	// `configure` overwrites and a host that computes the set afterwards
	// revokes nothing and fails open.
	note := "folder unshare: " + id
	step1, err := sh.WithdrawDeclaredPolicy(pc.PeerID, note)
	if err != nil {
		// Returned, not reported. The old code reported a re-derive failure as
		// a note on the grounds that *"the declaration is gone either way"* —
		// but the declaration being gone is precisely what makes a surviving
		// policy row unrecoverable by the next reconcile pass, which derives
		// from declarations. A withdrawal that could not write the row has
		// left authority in place and must say so as an error.
		return Result{}, fmt.Errorf("folder unshare: the declaration is withdrawn and the "+
			"policy row could NOT be re-derived, so %s may still hold this folder's "+
			"grant: %w", alias, err)
	}
	if step1.RowRemoved {
		lines = append(lines, "  their policy row is removed — nothing declared authorizes them now")
	} else if step1.PolicyWritten {
		lines = append(lines, "  their policy row is re-derived, narrowed to what is still declared")
	}

	// Step 2, and it runs AFTER the write by rule: a revoke that ran first
	// could be undone by a `renew` minting from the old policy.
	res, rerr := workbench.RevokeWithdrawnRoots(sh.Local.Peer, pc.PeerID, step1.Plan.Removed, note)
	if rerr != nil {
		lines = append(lines, "  ! the tokens minted from this grant could not be enumerated, "+
			"so some may still be live: "+rerr.Error())
	}
	if n := len(res.Revoked); n > 0 {
		lines = append(lines, fmt.Sprintf("  %d capability token(s) revoked", n))
	}
	// ⛔ **A refused revoke names a token that is still live**, so its reason
	// is the most load-bearing string here — counting them is the swallow the
	// mirror road had to learn out of.
	for _, r := range res.Refused {
		if r.Error == nil {
			continue
		}
		lines = append(lines, "  ! revoke "+r.Root.String()+" refused: "+r.Error.Error())
	}
	if claim := res.Notice().UserFacingClaim(); claim != "" {
		lines = append(lines, "  "+claim)
	}
	// ⛔ **The honest sentence about revocation**, which `unshare` on the
	// mirror road had to learn: a connected peer keeps what its handshake gave
	// it. Re-handshaking is what ends access, and saying *access ended*
	// without it reports an intention.
	reconnected, note := sh.refreshGrantConnection(pc.PeerID)
	if reconnected {
		lines = append(lines, "", "  reconnected to "+alias+", so their access has ended now")
	} else {
		lines = append(lines, "",
			"  ! their existing connection still carries the old grant until it is "+
				"re-established — "+note)
	}
	return LinesResult(lines), nil
}

// cmdFolderShares lists what this device has shared on the files plane.
func cmdFolderShares(sh *Shell, args []string) (Result, error) {
	if len(args) != 0 {
		return Result{}, fmt.Errorf("usage: folder shares")
	}
	shares, undecodable := workbench.LoadFilesShares(sh.Local.Peer.Store())
	if len(shares) == 0 && len(undecodable) == 0 {
		return LinesResult([]string{
			"this device shares no folders",
			"",
			"  `folder share <id> <peer-alias>` lets that peer read one folder and keep it",
			"  current; `--pull-only` withholds the head subscription",
		}), nil
	}
	lines := []string{fmt.Sprintf("%d folder share(s) declared:", len(shares)), ""}
	for _, s := range shares {
		alias := sh.AliasFor(s.PeerID)
		if alias == "" {
			alias = s.PeerID
		}
		road := "may follow"
		if !s.Follow {
			road = "pull only"
		}
		lines = append(lines, fmt.Sprintf("  %s → %s (%s)", s.FolderID, alias, road))
	}
	for _, u := range undecodable {
		lines = append(lines, "", "  ! "+u+" is at a share path and is not a share record")
	}
	return LinesResult(lines), nil
}
