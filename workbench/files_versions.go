package workbench

import (
	"context"
	"fmt"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench/filesplane"
)

// F-7's **versions** attachment, and it turned out to be the thing that
// makes a delete travel.
//
// F-7's table gives the row in one line — *"versions: `system/revision/
// config` with `prefix` = the folder's prefix and `auto_version: true`"*
// — and reads like configuration. It is not. ⭐ **It is the difference
// between a delete that reaches the person's other devices and one that
// silently does not**, and this tree measured that rather than deducing
// it (`TestFilesFolderPull_TwoPeer_DeleteTravels`).
//
// # Why, in the two sentences that matter
//
// F-11: *"A delete is a version. The deleting side's version binds the
// path to the canonical deletion marker. **Mere absence is not
// deletion.** The receiving `merge` applies the marker as an unbind."*
//
// Unbinding a path and committing manually produces a version whose trie
// simply **lacks** the path — which is absence, not deletion, so the
// receiving merge preserves its own binding and the file stays on the
// other device forever. The marker is emitted by the **auto-versioner**
// (`ext/revision/auto_version.go`, `emitDeletionMarkers`) and by nothing
// on the manual-commit road; this tree's own
// `entitysdk/poc_delete_propagation_test.go` recorded that gap in July
// and left it as *"callers who want deletes to propagate bind the
// canonical deletion marker themselves."* F-7 answers it differently and
// better: **turn the attachment on, and the substrate emits markers for
// you.**
//
// ⚠ **This is also F-11's own open question, Q7**, and arch said how it
// gets answered: *"a folder that is auto-versioned by its own writes and
// kept current from another peer at once — `revision:merge`'s own tree
// writes would then be versioned on top of the other side's … It is the
// case a person's two devices are in, so it is decided by two hosts
// running `FILES-DELETE-TRAVELS` and `FILES-EDIT-APART` against each
// other, before it is worded."* So the measurements in
// `files_pull_twopeer_test.go` are not our convenience — they are the
// evidence that question is waiting on.

// FilesFolderVersions reports a folder's versions attachment.
type FilesFolderVersions struct {
	// FolderID and Prefix are what the attachment is bound to.
	FolderID string
	Prefix   string
	// ConfigName is the `{name}` the revision config is stored under.
	// It is the folder's id: one config per folder, stable across a
	// relabel, and never derived from the label.
	ConfigName string
	// ConfigPath is where the kernel bound it, as the kernel reported.
	ConfigPath string
	// Enabled is whether auto-versioning is on for the prefix.
	Enabled bool
}

// EnableFilesFolderVersions turns on F-7's versions attachment for a
// folder: a revision config over the folder's prefix with
// `auto_version: true`.
//
// It is idempotent — the kernel's config `set` is a write of one entity,
// and re-issuing the same content costs nothing.
//
// ⛔ **The prefix is the folder's content prefix, which is also where
// the folder's own record lives** (`files/{id}/.folder`, F-1). That is
// deliberate and is the whole reason the record moved inside the prefix:
// a relabel is then a change the versions carry and a pull delivers.
func EnableFilesFolderVersions(ctx context.Context, ap *entitysdk.AppPeer, folderID string) (FilesFolderVersions, error) {
	if ap == nil {
		return FilesFolderVersions{}, fmt.Errorf("EnableFilesFolderVersions: nil peer")
	}
	if err := filesplane.ValidateFolderID(folderID); err != nil {
		return FilesFolderVersions{}, err
	}
	out := FilesFolderVersions{
		FolderID:   folderID,
		Prefix:     filesplane.ContentPrefix(folderID),
		ConfigName: folderID,
	}
	auto := true
	res, err := ap.Revision().ConfigPut(ctx, out.ConfigName, types.RevisionConfigData{
		Prefix:      out.Prefix,
		AutoVersion: &auto,
		// ⛔ No MergeOrder. F-13 makes `deterministic` a MUST for a
		// folder's prefix and that is the substrate's own default, so
		// writing it out would be a host restating a convention
		// constant — the same defect F-13 names for the merge rule
		// itself. If the substrate default ever moves, this is one of
		// the places that has to be revisited rather than one that
		// quietly kept working.
	}, nil)
	if err != nil {
		return out, fmt.Errorf("enable versions for %s: %w", out.Prefix, err)
	}
	out.ConfigPath = res.ConfigPath
	out.Enabled = true
	return out, nil
}

// FilesFolderVersionsEnabled reports whether a folder has the versions
// attachment — read from the config the kernel actually holds, never
// from a host-local flag.
//
// ⚠ It answers **false** for a config that exists with `auto_version`
// absent or false. A config over the prefix without auto-versioning
// tracks nothing by itself: the person's writes produce no versions, so
// there is nothing for a counterpart to pull and no marker for a delete.
// Reporting that as *versions: on* is the kind of true-sounding sentence
// that costs a day.
//
// ⛔ **The stored `prefix` is PEER-QUALIFIED and we wrote it relative**,
// which is AP58 in a shape `tree_path.go` does not name: that file's
// rule is about a path the store *handed back* — a `LocationEntry.Path`,
// a `ChangeEvent.Path` — and this is a path we sent *through a handler*
// and read back out of an entity's own field. The kernel canonicalizes
// it into its own namespace on the way in, so the round trip turns
// `files/{id}/` into `/{peer}/files/{id}/`. The first draft of this
// function compared the two directly and reported **versions off for a
// folder that had just had them switched on** — one `t.Fatalf` away from
// shipping, and nothing about it looks wrong at the call site.
func FilesFolderVersionsEnabled(st *Store, folderID string) (FilesFolderVersions, bool) {
	out := FilesFolderVersions{
		FolderID:   folderID,
		Prefix:     filesplane.ContentPrefix(folderID),
		ConfigName: folderID,
	}
	if st == nil {
		return out, false
	}
	for _, e := range st.List("system/revision/") {
		ent, ok := st.Get(e.Path)
		if !ok || ent.Type != types.TypeRevisionConfig {
			continue
		}
		cfg, err := types.RevisionConfigDataFromEntity(ent)
		if err != nil || TreeRelative(cfg.Prefix) != out.Prefix {
			continue
		}
		out.ConfigPath = e.Path
		out.Enabled = cfg.AutoVersion != nil && *cfg.AutoVersion
		return out, out.Enabled
	}
	return out, false
}
