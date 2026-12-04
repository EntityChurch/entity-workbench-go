package shellcmd

import (
	"fmt"
	"strings"

	"entity-workbench-go/workbench"
)

// The shell commands in this file bridge a host filesystem
// directory to a revision-tracked tree prefix. They're DELIBERATELY
// not named after the underlying `local/files` handler — that
// handler does the lower-level watch/read/write/list/delete
// operations against a single mount; the bridge commands here
// compose it with the workbench's ingest-transform handler, a
// scoped chain capability, and on_error routing to produce a
// higher-level "mount this directory, propagate changes through
// the revision system" behavior.
//
// Top-level commands (registered in commands.go):
//
//	mount <fs-dir> <tree-prefix>
//	    Install the bridge. Builds the 3-step continuation chain
//	    (read → transform → put), persists the localfiles
//	    RootConfig, starts the fsnotify watcher, installs the
//	    subscription that drives the chain.
//
//	unmount <name>
//	    Tear down the bridge — abandon the chain continuations.
//	    (Subscription cleanup is a Phase E v1 limitation; see
//	    cmdUnmount for the TODO.)
//
//	mounts
//	    List currently-mounted bridges from the tree-resident
//	    `system/config/local/files/*` config.

// defaultMountExclude is the canonical "don't ingest these" list
// applied to every mount unless the caller passes -exclude to
// override. Covers VCS metadata, package-manager artifacts, common
// build outputs, and large binary artifacts that the watcher would
// otherwise read into FileData entities and OOM the peer on. The list
// is filename-only (filepath.Match patterns); paths are matched by
// basename at each level, so ".git" prunes the entire directory
// subtree.
var defaultMountExclude = []string{
	".git",
	".svn",
	".hg",
	"node_modules",
	"target",
	"dist",
	"build",
	"vendor",
	".venv",
	"__pycache__",
	"*.exe",
	"*.bin",
	"*.so",
	"*.dylib",
	"*.dll",
	"*.a",
	"*.o",
	"*.class",
	"*.pyc",
}

// cmdMount: wire a filesystem dir to a tree prefix via the
// Phase E ingest pipeline.
//
// Usage:
//
//	mount <fs-dir> <tree-prefix> [-include "*.md,*.txt"] [-exclude "vendor,*.log"]
//
// Filters: -include and -exclude take comma-separated filepath.Match
// globs. Include defaults to empty (admit everything not excluded);
// Exclude defaults to a curated VCS/build-artifact list (see
// defaultMountExclude). Passing -exclude REPLACES the defaults — if
// you want to extend them, restate the defaults explicitly in your
// flag. (This is intentional: callers should know exactly what's
// filtered.)
//
// Revision auto-versioning is a separate concern handled by
// `revision config put <name> <prefix> -auto` — run that after the
// mount when you want writes under the target prefix to produce
// revisions. The two verbs are intentionally separate because
// "filesystem-sync this prefix" and "version-track this prefix" are
// orthogonal: you might want one without the other.
//
// End to end:
//  1. Validate the filesystem dir exists.
//  2. Pick a root name (slug from dir basename) and target prefix
//     (caller-supplied), and confirm neither collides with an
//     existing mount.
//  3. Mint a scoped chain capability authorizing only the
//     notification-ingest receive op.
//  4. Register the workbench source→target mapping.
//  5. Persist the RootConfig (with include/exclude) in the tree.
//  6. Subscribe on local/files/{root}/* with delivery to the
//     workbench notification-ingest handler.
//  7. Start the fsnotify watcher — initial scan + event loop
//     respect include + exclude.
//
// Restart-equivalence: the RootConfig in the tree carries the
// filters, so a reopen reload sees the same set of files.
func cmdMount(sh *Shell, args []string) (Result, error) {
	// Sub-verb dispatch. Backward-compat: the legacy positional form
	// `mount <fs-dir> <tree-prefix>` keeps working as the first arg
	// is a path, not one of the reserved sub-verb literals.
	if len(args) >= 1 {
		switch args[0] {
		case "sweep":
			return cmdMountSweep(sh, args[1:])
		case "pending":
			return cmdMountPending(sh, args[1:])
		case "include":
			return cmdMountFilterUpdate(sh, args[1:], "include")
		case "exclude":
			return cmdMountFilterUpdate(sh, args[1:], "exclude")
		case "filter":
			return cmdMountFilterShow(sh, args[1:])
		}
	}
	if len(args) < 2 {
		return Result{}, fmt.Errorf("usage: mount <fs-dir> <tree-prefix> [-include PATTERNS] [-exclude PATTERNS] [-force] [-readonly]\n   or: mount sweep <root> [-add]\n   or: mount pending <root> [-clear]\n   or: mount include|exclude <root> PATTERNS\n   or: mount filter <root>")
	}

	// Strip flags out of args so the positional parse below stays
	// minimal. -include / -exclude take a single comma-separated value.
	var includePatterns, excludePatterns []string
	excludeSet := false
	force := false
	readOnly := false
	positional := args[:0:0]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-include":
			if i+1 >= len(args) {
				return Result{}, fmt.Errorf("-include requires a value")
			}
			includePatterns = splitFilterPatterns(args[i+1])
			i++
		case "-exclude":
			if i+1 >= len(args) {
				return Result{}, fmt.Errorf("-exclude requires a value")
			}
			excludePatterns = splitFilterPatterns(args[i+1])
			excludeSet = true
			i++
		case "-force":
			force = true
		case "-readonly", "-read-only":
			// Send-only, in Syncthing's vocabulary: disk changes flow into
			// the tree and nothing flows back out. The kernel's
			// RootConfigData has carried this field from the start and
			// nothing in this repo could set it, so the mode was
			// expressible in the substrate and unreachable from every
			// surface we ship. Both spellings, because an operator who
			// guesses one should not have to guess again.
			readOnly = true
		default:
			positional = append(positional, a)
		}
	}
	if !excludeSet {
		excludePatterns = append([]string(nil), defaultMountExclude...)
	}
	for _, p := range positional {
		if p == "-auto" {
			return Result{}, fmt.Errorf("-auto is not a mount flag; run `revision config put <name> <prefix> -auto` after the mount to enable auto-versioning")
		}
		if strings.HasPrefix(p, "-") {
			return Result{}, fmt.Errorf("unknown flag: %s (mount accepts -include, -exclude, -force, -readonly)", p)
		}
	}
	if len(positional) < 2 {
		return Result{}, fmt.Errorf("usage: mount <fs-dir> <tree-prefix> [-include PATTERNS] [-exclude PATTERNS]")
	}
	if len(positional) > 2 {
		return Result{}, fmt.Errorf("too many arguments (got %d positional): expected <fs-dir> <tree-prefix>", len(positional))
	}
	fsDir, targetPrefix := positional[0], positional[1]

	// Everything above this line is argv. Everything below it is the
	// operation, and the operation lives in mount_op.go so the GUI can
	// perform it without composing a command line. See that file's header
	// for why the seam is here.
	out, err := sh.Mount(MountRequest{
		FilesystemDir: fsDir,
		TargetPrefix:  targetPrefix,
		Include:       includePatterns,
		Exclude:       excludePatterns,
		ExcludeSet:    true, // resolved above: explicit flag, or the default list
		Force:         force,
		ReadOnly:      readOnly,
	})
	if err != nil {
		return Result{}, err
	}

	includeDisplay := "(all)"
	if len(out.Include) > 0 {
		includeDisplay = strings.Join(out.Include, ", ")
	}
	excludeDisplay := strings.Join(out.Exclude, ", ")
	if excludeDisplay == "" {
		excludeDisplay = "(none)"
	}

	return LinesResult([]string{
		fmt.Sprintf("mounted %s → %s (root=%s)", out.FilesystemRoot, out.TargetPrefix, out.RootName),
		fmt.Sprintf("  source:    %s", out.SourcePrefix),
		fmt.Sprintf("  target:    %s", out.TargetPrefix),
		fmt.Sprintf("  include:   %s", includeDisplay),
		fmt.Sprintf("  exclude:   %s", excludeDisplay),
		// Stated on every mount, not only the read-only ones. "read-write"
		// is the consequential default and a surface that mentions a write
		// policy only when it is unusual leaves the usual case to be
		// inferred from silence.
		fmt.Sprintf("  writes:    %s", writePolicy(out.ReadOnly)),
		fmt.Sprintf("  chain cap: %s", out.CapabilityPath),
		fmt.Sprintf("  handler:   %s", out.HandlerPattern),
		fmt.Sprintf("  sub:       %s", out.SubscriptionID),
	}), nil
}

// writePolicy phrases the mount's write direction for an operator.
// Named rather than inlined because the shell and the panel must not
// describe the same field with different words.
func writePolicy(readOnly bool) string {
	if readOnly {
		return "read-only (disk → tree only; nothing is written back to disk)"
	}
	return "read-write (disk → tree, and tree → disk)"
}

// splitFilterPatterns parses a comma-separated glob list, trimming
// whitespace around each entry and dropping empties.
func splitFilterPatterns(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// cmdUnmount tears down a mount: cancel subscription, abandon the
// chain continuations. Idempotent — missing pieces are ignored.
// Does NOT delete the persisted RootConfig (that requires explicit
// cleanup since other tooling may want to inspect the last-mounted
// state); a future v2 may add `unmount --purge`.
func cmdUnmount(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: unmount <root-name>")
	}
	// The operation is in mount_op.go; this is the argv and the phrasing.
	// The watcher-still-running limitation it reports is not incidental —
	// core-go's localfiles.Handler exposes StartWatching and no
	// StopWatching / RemoveRoot, so it is bounded (one live watcher per
	// distinct root name, because StartWatching replaces its own) rather
	// than leaking, and every surface has to say so rather than imply a
	// clean teardown.
	out, err := sh.Unmount(args[0])
	if err != nil {
		return Result{}, err
	}
	if out.SubscriptionCloseErr != nil {
		return MessageResult(fmt.Sprintf("unmounted %s (ingest + subscription cleared; subscription close reported: %v; watcher stop pending core-go StopWatching)", out.RootName, out.SubscriptionCloseErr)), nil
	}
	return MessageResult(fmt.Sprintf("unmounted %s (ingest registration + subscription cleared; watcher stop pending core-go StopWatching affordance)", out.RootName)), nil
}

// cmdMountSweep reconciles a mount's tree state against its
// filesystem state. Operator tool for cold recovery of drift
// accumulated when the watcher was offline.
//
// Usage:
//
//	mount sweep <root>           — remove tree entries whose fs file is gone
//	mount sweep <root> -add      — also ingest fs files missing from the tree
//
// Phase E v2 §7.2. Safe by construction: scoped to local/files/
// namespace + the mount's registered target prefix; never touches
// other extensions' namespaces; never mutates the content store
// (orphaned blobs remain — that's item 19, awaiting cross-team
// GC contract).
func cmdMountSweep(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: mount sweep <root> [-add]")
	}
	rootName := args[0]
	addMode := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "-add":
			addMode = true
		default:
			return Result{}, fmt.Errorf("unknown flag: %s", args[i])
		}
	}

	res, err := workbench.SweepMount(sh.Local.Peer, sh.NotificationIngest, rootName)
	if err != nil {
		return Result{}, err
	}

	lines := []string{
		fmt.Sprintf("sweep %s: fs files=%d, tree paths=%d", rootName, res.FilesystemFiles, res.SourcePresent),
		fmt.Sprintf("  removed source bindings: %d", len(res.SourceRemoved)),
	}
	for _, rel := range res.SourceRemoved {
		lines = append(lines, fmt.Sprintf("    - %s", rel))
	}
	if len(res.TargetRemoved) > 0 {
		lines = append(lines, fmt.Sprintf("  removed target bindings: %d", len(res.TargetRemoved)))
		for _, rel := range res.TargetRemoved {
			lines = append(lines, fmt.Sprintf("    - %s", rel))
		}
	}
	// Held and conflicted paths are REPORTED, not just skipped. A sweep that
	// quietly declined to act looks identical to a sweep with nothing to do,
	// and the operator's next question — why is this file still listed — then
	// has no answer on the surface that declined.
	if len(res.SourceHeld) > 0 {
		lines = append(lines, fmt.Sprintf("  held (a delivery here has not reached the disk): %d",
			len(res.SourceHeld)))
		for _, rel := range res.SourceHeld {
			lines = append(lines, fmt.Sprintf("    = %s", rel))
		}
		lines = append(lines, fmt.Sprintf("    run `mount pending %s` for what refused them", rootName))
	}
	if len(res.SourceConflicted) > 0 {
		lines = append(lines, fmt.Sprintf("  conflicted (deleted here while an update waited): %d",
			len(res.SourceConflicted)))
		for _, rel := range res.SourceConflicted {
			lines = append(lines, fmt.Sprintf("    ! %s", rel))
		}
		lines = append(lines, "    both versions are kept; run `conflicts` to decide")
	}

	if addMode {
		added, errs, err := workbench.IngestMissingFiles(sh.Local.Peer, rootName)
		if err != nil {
			return Result{}, err
		}
		lines = append(lines, fmt.Sprintf("  ingested missing files: %d", added))
		for _, e := range errs {
			lines = append(lines, "    ! "+e)
		}
	}

	return LinesResult(lines), nil
}

// cmdMountPending lists one root's disk-state record: deliveries that could
// not be written to disk, and what refused them.
//
// Usage:
//
//	mount pending <root>          — list the refusals
//	mount pending <root> -clear   — drop the record
//
// # Why this verb exists at all
//
// `DOMAIN-LOCAL-FILES` DRAFT 3 §8's record changes what reconciliation does:
// a path in it is held out of the sweep, which means the folder stops
// converging at that path and SAYS NOTHING. That is the right trade — the
// alternative deletes files — but it is only the right trade if the operator
// can find out. A guard that silently stops a folder syncing is
// indistinguishable from sync being broken.
//
// `-clear` is the escape hatch, and it is honest about what it does: it does
// not fix the disk, it tells us to stop holding the paths. The next sweep is
// then free to unbind them, which is why the output says so rather than
// reporting a count.
func cmdMountPending(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: mount pending <root> [-clear]")
	}
	rootName := args[0]
	clear := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "-clear":
			clear = true
		default:
			return Result{}, fmt.Errorf("unknown flag: %s", args[i])
		}
	}

	pend := workbench.PendingWritesFor(sh.Local.Peer, rootName)
	entries := pend.List()

	if clear {
		if len(entries) == 0 {
			return LinesResult([]string{
				fmt.Sprintf("pending %s: nothing recorded, nothing to clear", rootName),
			}), nil
		}
		pend.Clear()
		return LinesResult([]string{
			fmt.Sprintf("pending %s: dropped %d record(s)", rootName, len(entries)),
			"  the disk is unchanged. These paths are no longer held, so the next",
			fmt.Sprintf("  `mount sweep %s` may unbind any whose file is still missing", rootName),
		}), nil
	}

	if len(entries) == 0 {
		return LinesResult([]string{
			fmt.Sprintf("pending %s: no refused writes recorded", rootName),
		}), nil
	}

	lines := []string{fmt.Sprintf("pending %s: %d refused write(s)", rootName, len(entries))}
	if pend.Full() {
		lines = append(lines,
			fmt.Sprintf("  ⛔ the record is FULL at %d entries, so this folder is not being",
				workbench.PendingWriteLimit),
			"     reconciled at all until the disk accepts writes and it drains")
	}
	for _, e := range entries {
		lines = append(lines, "  "+e.Summary())
	}
	return LinesResult(lines), nil
}

// cmdMountFilterUpdate replaces the runtime include OR exclude
// pattern set for an existing mount. Phase E v2 §7.3 workbench-
// application layer — see notification_ingest.go::SetMountFilters
// for the live-filter semantics + the FEEDBACK memo for the
// localfiles-side gap.
//
// Usage:
//
//	mount include <root> PATTERNS    — set include (comma-separated)
//	mount include <root> -reset      — clear include (= match all)
//	mount exclude <root> PATTERNS    — set exclude (comma-separated)
//	mount exclude <root> -reset      — clear exclude
func cmdMountFilterUpdate(sh *Shell, args []string, kind string) (Result, error) {
	if len(args) < 2 {
		return Result{}, fmt.Errorf("usage: mount %s <root> PATTERNS|-reset", kind)
	}
	rootName := args[0]
	sourcePrefix := "local/files/" + rootName + "/"

	if sh.NotificationIngest == nil {
		return Result{}, fmt.Errorf("workbench notification-ingest handler not wired on this shell")
	}
	curInclude, curExclude, ok := sh.NotificationIngest.MountFilters(sourcePrefix)
	if !ok {
		return Result{}, fmt.Errorf("no mount with root name %q", rootName)
	}

	var newPatterns []string
	if args[1] != "-reset" {
		newPatterns = splitFilterPatterns(args[1])
	}

	switch kind {
	case "include":
		curInclude = newPatterns
	case "exclude":
		curExclude = newPatterns
	}
	if !sh.NotificationIngest.SetMountFilters(sourcePrefix, curInclude, curExclude) {
		return Result{}, fmt.Errorf("could not update %q filters (mount gone?)", rootName)
	}

	includeDisplay := "(all)"
	if len(curInclude) > 0 {
		includeDisplay = strings.Join(curInclude, ",")
	}
	excludeDisplay := "(none)"
	if len(curExclude) > 0 {
		excludeDisplay = strings.Join(curExclude, ",")
	}
	return LinesResult([]string{
		fmt.Sprintf("mount %s %s filter updated (workbench-application layer)", kind, rootName),
		fmt.Sprintf("  include: %s", includeDisplay),
		fmt.Sprintf("  exclude: %s", excludeDisplay),
		"  note: localfiles watcher still emits FileData for non-matching files;",
		"        run `mount sweep " + rootName + "` to remove residue at the source prefix",
		"        if you tightened the filter and want to clean up.",
	}), nil
}

// cmdMountFilterShow reads back the current workbench filter for a mount.
func cmdMountFilterShow(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: mount filter <root>")
	}
	rootName := args[0]
	sourcePrefix := "local/files/" + rootName + "/"

	if sh.NotificationIngest == nil {
		return Result{}, fmt.Errorf("workbench notification-ingest handler not wired on this shell")
	}
	include, exclude, ok := sh.NotificationIngest.MountFilters(sourcePrefix)
	if !ok {
		return Result{}, fmt.Errorf("no mount with root name %q", rootName)
	}
	includeDisplay := "(all)"
	if len(include) > 0 {
		includeDisplay = strings.Join(include, ",")
	}
	excludeDisplay := "(none)"
	if len(exclude) > 0 {
		excludeDisplay = strings.Join(exclude, ",")
	}
	return LinesResult([]string{
		fmt.Sprintf("mount %s filter:", rootName),
		fmt.Sprintf("  include: %s", includeDisplay),
		fmt.Sprintf("  exclude: %s", excludeDisplay),
	}), nil
}

// cmdMounts shows currently-mounted bridges from the tree-resident config
// namespace, through [workbench.LocalFilesModel] — the same model the GUI's
// Local Files panel renders.
//
// ⚠ **It used to walk `system/config/local/files/` itself, and that went
// wrong the moment the kernel put a second kind of entity in there.**
// `Handler.persistWatcherState` writes a watch record per root at
// `.../watch/{root}` (core-go tracker row 3, 2026-09-17), so the old
// `len(entries)` header counted mounts AND watch records: a peer with two
// mounts reported *"mounted roots: 4"*. The per-row loop was already correct —
// it skipped nested paths — so the count and the list disagreed with each
// other, which is the shape that reads as a tree problem rather than a
// counting one. The model owns the filter, in one place, and the header is now
// the number of rows actually listed.
//
// This is the repo's own "DRY the integration, not the renderer" rule arriving
// late: two surfaces answering one question had two implementations of the
// namespace filter, and only one of them learned.
func cmdMounts(sh *Shell, args []string) (Result, error) {
	_ = args
	out := workbench.NewLocalFilesModel(sh.Local.Peer.Store()).Render()
	if len(out.Mounts) == 0 {
		if out.Note != "" {
			return MessageResult(out.Note), nil
		}
		return MessageResult("no mounts"), nil
	}

	lines := make([]string, 0, len(out.Mounts)*2+1)
	lines = append(lines, fmt.Sprintf("mounted roots: %d", len(out.Mounts)))
	for _, m := range out.Mounts {
		lines = append(lines, fmt.Sprintf("  %-30s @ %s", m.Root, m.ConfigPath))

		// Three states, not two: no record is where a mount whose watcher
		// never started lands, and it is not `stopped`.
		watcher := "no watch record"
		if m.WatcherObservable {
			watcher = m.WatcherStatus
		}
		lines = append(lines, fmt.Sprintf("      %s → %s  ·  watcher: %s",
			m.FilesystemRoot, m.Prefix, watcher))
		if m.WatcherStatus == "error" && m.WatcherError != "" {
			// The only line that says why a mount stopped producing documents.
			lines = append(lines, fmt.Sprintf("      watcher error: %s", m.WatcherError))
		}
		if m.Err != "" {
			lines = append(lines, fmt.Sprintf("      config unreadable: %s", m.Err))
		}
	}
	return LinesResult(lines), nil
}

// sanitizeRootName produces a stable, filesystem-safe slug from a
// directory basename. Lowercases; replaces non-alphanumeric/hyphen
// runs with a single hyphen; trims leading/trailing hyphens.
func sanitizeRootName(s string) string {
	var b strings.Builder
	lastHyphen := true
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastHyphen = false
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
			lastHyphen = false
		default:
			if !lastHyphen {
				b.WriteRune('-')
				lastHyphen = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}
