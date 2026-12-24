package entitysdk

import (
	"fmt"
	"os"
	"path/filepath"
)

// PeersDir returns the absolute path to ~/.entity/peers/, the
// directory containing per-peer state (one subdirectory per named
// peer; see GUIDE-PERSISTENCE.md §1.1).
func PeersDir() (string, error) { return peersDir() }

func peersDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".entity", "peers"), nil
}

// DefaultPeerStoragePath returns the spec-conventional SQLite path
// for a named peer: ~/.entity/peers/{name}/store.db. The filename
// `store.db` matches GUIDE-PERSISTENCE.md §1.1 / §3.
//
// Returns an error if name is empty (no identity → no default
// location).
func DefaultPeerStoragePath(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("no peer name; cannot derive default storage path")
	}
	dir, err := peersDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name, "store.db"), nil
}

// EnsurePeerStorageDir creates the parent directory of path with
// 0700 permissions. Idempotent; safe to call on every startup.
func EnsurePeerStorageDir(path string) error {
	if path == "" || path == ":memory:" {
		return nil
	}
	return os.MkdirAll(filepath.Dir(path), 0o700)
}

// ownStatePaths is every file or directory this peer reads or writes
// AS ITSELF, for `localfiles.Handler.SetOwnState` (L-10). A root may be
// a home directory or `/`, so a path resolving to one of these — named
// directly or through a link — is refused by every local/files
// operation as a path outside the root is, and omitted from listings
// and watches.
//
// ⚠ **Name the state, not the mounts.** This is not a deny-list a
// caller tunes: it is where *we* keep key material, grants and the
// store. Adding a path here makes it permanently unreachable through
// every root, so a path belongs here only because the peer itself
// owns it.
//
// What we declare:
//
//   - `~/.entity` — the whole tree. Every named peer's keys, grants and
//     `store.db` live under `~/.entity/peers/{name}/` (GUIDE-PERSISTENCE
//     §1.1), and naming the parent covers peers this process does not
//     run but the host does, which L-10 asks for by name.
//   - the configured SQLite store, when one is set, **plus its
//     `-journal`, `-wal` and `-shm` siblings**. SQLite writes peer data
//     into those three and they are ordinary files beside the database:
//     declaring only `store.db` leaves the write-ahead log readable,
//     which is the same bytes. This matches what `entity-peer`
//     declares (go `-13-a` §2).
//
// An in-memory store (`:memory:`) and an empty path name no file and
// are skipped. A peer with no home directory contributes no `~/.entity`
// rather than failing: `SetOwnState` must still be called, because
// "declared, and these are the paths" is what unblocks `AddRoot`, and a
// peer with no resolvable home keeps no state we can name.
func ownStatePaths(cfg PeerConfig) []string {
	var paths []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, ".entity"))
	}
	if p := cfg.Storage.Path; p != "" && p != ":memory:" {
		paths = append(paths, p,
			p+"-journal",
			p+"-wal",
			p+"-shm",
		)
	}
	return paths
}
