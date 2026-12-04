package shellcmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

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
			"folder write <id> <name> <text…> | folder rm <id> <name> | folder versions <id> [on] | " +
			"folder pull <id> <remote-alias> [remote-id]")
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
	case "pull":
		return cmdFolderPull(sh, args[1:])
	default:
		return Result{}, fmt.Errorf("folder: unknown sub-verb %q (new | ls | show | write | rm | versions | pull)",
			args[0])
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

	w, err := workbench.WriteFilesFile(sh.Local.Peer.Store(), id, name, []byte(body), workbench.FilesFileWriteOptions{})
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
func cmdFolderRm(sh *Shell, args []string) (Result, error) {
	if len(args) != 2 {
		return Result{}, fmt.Errorf("usage: folder rm <id> <name>")
	}
	id := args[0]
	del, err := workbench.DeleteFilesFile(sh.Local.Peer.Store(), id, args[1])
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
	if len(args) < 2 || len(args) > 3 {
		return Result{}, fmt.Errorf("usage: folder pull <id> <remote-alias> [remote-id]")
	}
	id, alias := args[0], args[1]
	var opts workbench.FilesFolderPullOptions
	if len(args) == 3 {
		opts.RemoteFolderID = args[2]
	}

	pc, ok := sh.Conns[alias]
	if !ok {
		return Result{}, fmt.Errorf("not connected: %s (use 'connect <alias> <addr>' first)", alias)
	}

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
	return LinesResult(lines), nil
}
