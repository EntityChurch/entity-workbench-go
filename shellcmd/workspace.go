package shellcmd

import (
	"entity-workbench-go/entitysdk"
	"entity-workbench-go/workbench"
)

// ShellWorkspace is the workspace-level state shared by all Shell
// sessions in a single process. One process holds one AppPeer (per
// active identity), one alias table, and one set of workbench handler
// references; per-panel state (working directory, command history,
// output scrollback) stays on Shell.
//
// In single-shell deployments (the standalone entity-shell binary) the
// workspace has exactly one Shell. In multi-shell deployments
// (canvas, console) every shell panel is a Shell over the same
// workspace, so connecting a remote peer in one panel is immediately
// visible from another.
//
// v1 stance on concurrency: every Shell is driven by a single
// event-loop on its renderer (raylib frame loop, tview event loop,
// the REPL's read-eval-print loop). Commands therefore execute
// serially even when multiple shells live in one process, and the
// workspace needs no mutex. Future concurrent mutation paths (e.g.
// background subscription writers calling addConn) will need locking;
// see Phase G plan §"Concurrency."
type ShellWorkspace struct {
	// Local is the in-process peer the workspace owns. All shells
	// dispatch through this peer; remote peers are reached via the
	// peer's connection pool.
	Local *PeerConn

	// Conns is alias -> PeerConn. Includes the in-process peer keyed
	// by its configured alias (caller-supplied; falls back to "self"
	// when empty — "local" is reserved for the local/* extension
	// namespace).
	Conns map[string]*PeerConn

	// peerMap is peerID -> alias for reverse lookup when resolving
	// paths to connections.
	peerMap map[string]string

	// catchUp is the periodic-backfill supervisor's state — see
	// catchup.go. Not a pointer and not exported: it is process memory
	// about a loop this workspace owns, and a surface reads it through
	// LastCatchUp() so "no drops recovered" and "nothing has run yet"
	// stay distinguishable.
	catchUp catchUpState

	// backfillCursors is where each oversized folder's walk stopped —
	// see backfill_cursor.go. Same category as catchUp and
	// historyBudget: process memory about a loop this workspace owns,
	// deliberately not persisted, with the restart cost stated at its
	// definition rather than discovered.
	backfillCursors backfillCursorState

	// historyBudget is the change-recording growth guard's state — see
	// history_budget.go. Same shape and same reasons as catchUp: process
	// memory about a watch this workspace owns, read through
	// HistoryBudget() so "nothing has grown" and "nothing is counting"
	// stay distinguishable.
	historyBudget historyBudgetState

	// dialFailedThisProcess is the set of peers a dial has already FAILED
	// for since this process started — a cost bound, not a fact about the
	// relationship. Whether we HOLD an outbound connection is read from the
	// pool (`hasOutboundConnection`, adopting core-go's
	// `Connection.IsOutbound()`); remembering that we once dialled made a
	// dropped connection report as a live route forever. Deliberately not
	// persisted: it expires with the process.
	dialFailedThisProcess map[string]bool

	// Identity is the active identity name. Empty means ephemeral.
	// One identity per workspace in v1; multi-identity is deferred
	// (SHELL-DIRECTION §4.8).
	Identity string

	// NotificationIngest is the workbench notification-ingest handler
	// used by the `mount` verb. Bound at workspace construction by
	// shellboot; nil when the workbench handlers aren't wired.
	NotificationIngest *workbench.NotificationIngestHandler

	// Browser is the workspace's consume-side browser: the pinned name
	// authority, the history, and the trust chain for whatever is on
	// screen (`registry` / `browse` / `open`). Nil until first use.
	//
	// It lives on the WORKSPACE, not the shell, because the registry pin
	// is a trust decision: two shells in one workspace resolving the same
	// name through different authorities is a very good way to confuse
	// someone about which one answered.
	//
	// **It holds this workspace's peer** (`bareBrowserOf`), which is what
	// lets it take the live road when a binding advertises one. This
	// comment said the opposite until the chooser landed — *"it holds no
	// peer… and never dispatches anything"* — and that had been true and
	// was the reason every surface read static origins only.
	//
	// A peer is what makes asking a publisher DIRECTLY possible. It is
	// not a stronger check: an authenticated connection proves who, not
	// what, and the same `fetch.Consumer` verifies both roads
	// identically. What it removes is a third party in a position to
	// withhold a newer root. A workspace with no peer still browses, as
	// `entity-fetch` does.
	Browser *workbench.BrowseModel

	// browseAutoPinTried records that the start-up pin has been
	// attempted for this workspace, so a failed one (no network, a
	// withholding origin) is not retried on every browse verb. Attempted,
	// not succeeded: retrying would put a network round trip behind
	// `registry show`, which is a read.
	browseAutoPinTried bool

	// mountSubs holds the source-prefix subscription per mounted root
	// (keyed by root name) so `unmount` can cancel it. Without this,
	// unmount left the subscription live and the subscription engine
	// kept delivering into a torn-down ingest mapping. Not guarded by
	// a mutex — consistent with Conns/peerMap above; the workspace is
	// not concurrently mutated across shells today.
	mountSubs map[string]*entitysdk.RawSubscription

	// syncSubs holds the remote-prefix subscription per established
	// inbound sync, keyed by workbench.SyncBindingKey, so `unsync` can
	// cancel exactly the one it created. Same shape and same reasoning
	// as mountSubs above.
	//
	// A sync RESTORED at startup has no entry here and is not broken:
	// the subscription is persistent kernel state that the engine
	// rebuilds at open, so the handle simply lives somewhere this
	// workspace does not. `SyncRow.Live` reports the distinction rather
	// than letting a surface read "no handle" as "dead".
	syncSubs map[string]*entitysdk.RawSubscription

	// folderFollows holds the RUNNING standing pull per followed folder,
	// keyed by workbench.FolderFollowKey, so `folder unfollow` stops exactly
	// the one it started.
	//
	// ⛔ **Unlike syncSubs, a restored follow is NOT live until something
	// restarts it.** A sync's subscription is persistent kernel state the
	// engine rebuilds at open, so a restored sync works with its handle
	// living somewhere this workspace cannot see. A FOLLOW is a goroutine in
	// this process: the declaration under `app/workbench/folder-follows/`
	// survives a restart and the loop does not. `folder follows` reports
	// declared and running as two columns for that reason — SyncRow.Live's
	// lesson, where the honest answer was a distinction rather than a
	// default.
	folderFollows map[string]*workbench.FolderFollow

	// BlobResolve is the workbench cross-peer materialization handler
	// used by the `sync` verb. Bound at workspace construction by
	// shellboot; nil when the workbench handlers aren't wired.
	BlobResolve *workbench.BlobResolveHandler

	// OnConnAdded / OnConnRemoved, when non-nil, are invoked after
	// addConn / removeConn (remote connections only — the local peer
	// is added directly during NewShellWorkspace and does not fire
	// these). Embedding renderers wire these to persist the alias
	// binding under the workspace; shellcmd stays unaware of where
	// (or whether) the binding is stored.
	OnConnAdded   func(pc *PeerConn)
	OnConnRemoved func(alias string)
}

// NewShellWorkspace creates a workspace bound to the given in-process
// AppPeer. The peer is registered under localAlias; when empty it
// falls back to "self" (the term "local" is reserved for the local/*
// extension namespace). Identity is the identity name used when
// establishing new remote connections; empty means ephemeral.
func NewShellWorkspace(local *entitysdk.AppPeer, localAlias, identity string) *ShellWorkspace {
	if localAlias == "" {
		localAlias = "self"
	}
	localID := local.PeerID()
	pc := &PeerConn{
		Alias:  localAlias,
		Peer:   local,
		PeerID: localID,
	}
	return &ShellWorkspace{
		Local:     pc,
		Conns:     map[string]*PeerConn{localAlias: pc},
		peerMap:   map[string]string{localID: localAlias},
		Identity:  identity,
		mountSubs: map[string]*entitysdk.RawSubscription{},
		syncSubs:  map[string]*entitysdk.RawSubscription{},

		folderFollows: map[string]*workbench.FolderFollow{},
	}
}

// registerFolderFollow records a running standing pull. Overwrites any prior
// entry for the pair, stopping it first — re-following the same folder from
// the same peer must not leave two loops converging it.
func (ws *ShellWorkspace) registerFolderFollow(remotePeerID, folderID string, f *workbench.FolderFollow) {
	if ws.folderFollows == nil {
		ws.folderFollows = map[string]*workbench.FolderFollow{}
	}
	key := workbench.FolderFollowKey(remotePeerID, folderID)
	if prior, ok := ws.folderFollows[key]; ok && prior != nil {
		_ = prior.Stop()
	}
	ws.folderFollows[key] = f
}

// takeFolderFollow removes and returns the running follow for a pair, or nil.
func (ws *ShellWorkspace) takeFolderFollow(remotePeerID, folderID string) *workbench.FolderFollow {
	key := workbench.FolderFollowKey(remotePeerID, folderID)
	f, ok := ws.folderFollows[key]
	if !ok {
		return nil
	}
	delete(ws.folderFollows, key)
	return f
}

// RunningFolderFollow returns the running follow for a pair, if this process
// is running one.
func (ws *ShellWorkspace) RunningFolderFollow(remotePeerID, folderID string) (*workbench.FolderFollow, bool) {
	f, ok := ws.folderFollows[workbench.FolderFollowKey(remotePeerID, folderID)]
	return f, ok && f != nil
}

// StopAllFolderFollows ends every running follow and leaves every declaration
// alone, which is what a process shutdown means: *we stop converging*, not
// *forget what we were converging*.
func (ws *ShellWorkspace) StopAllFolderFollows() {
	for key, f := range ws.folderFollows {
		if f != nil {
			_ = f.Stop()
		}
		delete(ws.folderFollows, key)
	}
}

// registerSyncSub records the remote-prefix subscription for an
// established sync so unsync can later cancel it. Overwrites any prior
// entry (re-syncing the same pair).
func (ws *ShellWorkspace) registerSyncSub(remotePeerID, root string, sub *entitysdk.RawSubscription) {
	if ws.syncSubs == nil {
		ws.syncSubs = map[string]*entitysdk.RawSubscription{}
	}
	ws.syncSubs[workbench.SyncBindingKey(remotePeerID, root)] = sub
}

// takeSyncSub removes and returns the subscription for a sync, or nil.
// Returning it rather than closing it keeps the error handling at the
// caller, where the outcome struct that has to carry it lives.
func (ws *ShellWorkspace) takeSyncSub(remotePeerID, root string) *entitysdk.RawSubscription {
	key := workbench.SyncBindingKey(remotePeerID, root)
	sub, ok := ws.syncSubs[key]
	if !ok {
		return nil
	}
	delete(ws.syncSubs, key)
	return sub
}

// registerMountSub records the source-prefix subscription for a mounted
// root so unmount can later cancel it. Overwrites any prior entry
// (remount of the same root name).
func (ws *ShellWorkspace) registerMountSub(rootName string, sub *entitysdk.RawSubscription) {
	if ws.mountSubs == nil {
		ws.mountSubs = map[string]*entitysdk.RawSubscription{}
	}
	ws.mountSubs[rootName] = sub
}

// closeMountSub cancels and forgets the subscription for a mounted
// root. Idempotent — a root with no recorded subscription is a no-op.
func (ws *ShellWorkspace) closeMountSub(rootName string) error {
	sub, ok := ws.mountSubs[rootName]
	if !ok || sub == nil {
		return nil
	}
	delete(ws.mountSubs, rootName)
	return sub.Close()
}

// AliasFor returns the alias bound to a peer-id, or empty string if
// no connection matches.
func (ws *ShellWorkspace) AliasFor(peerID string) string {
	return ws.peerMap[peerID]
}

// addConn registers a connection under the given alias and peer-id.
// Used by the connect command. Fires OnConnAdded (if set) so embedders
// can persist the binding.
func (ws *ShellWorkspace) addConn(pc *PeerConn) {
	ws.Conns[pc.Alias] = pc
	ws.peerMap[pc.PeerID] = pc.Alias
	if ws.OnConnAdded != nil {
		ws.OnConnAdded(pc)
	}
}

// removeConn unregisters a connection. The caller is responsible for
// closing the underlying connection if it's a remote peer. Fires
// OnConnRemoved (if set) so embedders can drop the persisted binding.
func (ws *ShellWorkspace) removeConn(alias string) *PeerConn {
	pc, ok := ws.Conns[alias]
	if !ok {
		return nil
	}
	delete(ws.Conns, alias)
	delete(ws.peerMap, pc.PeerID)
	if ws.OnConnRemoved != nil {
		ws.OnConnRemoved(alias)
	}
	return pc
}
