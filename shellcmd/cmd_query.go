package shellcmd

import (
	"fmt"
	"strings"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"

	"github.com/fxamacker/cbor/v2"
)

// cmdQuery implements `query <prefix> [-type T] [-field F=V] [-limit N]`
// — Tier E (QUERY-derived) per GUIDE-SHELL-FRAMING.md. Runs system/query
// find against the local peer and returns matching paths + types as a
// LinesResult.
//
// Companion to `find` (substring path search) and `count` (cardinality
// only). `find` filters client-side; `query` pushes the predicate
// server-side via system/query.
func cmdQuery(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: query <prefix> [-type T] [-field F=V] [-limit N]")
	}
	expr, err := parseQueryArgs(args)
	if err != nil {
		return Result{}, err
	}

	pc, target, err := queryTarget(sh, "query", &expr)
	if err != nil {
		return Result{}, err
	}

	lines, total, hasMore, err := QueryAt(pc.Peer, target, expr)
	if err != nil {
		return Result{}, err
	}
	if len(lines) == 0 {
		return MessageResult(fmt.Sprintf("(no matches under %s)", expr.PathPrefix)), nil
	}
	hdr := fmt.Sprintf("# %d match(es)", total)
	if hasMore {
		hdr += " (more available — pass -limit higher)"
	}
	return LinesResult(append([]string{hdr, ""}, lines...)), nil
}

// cmdCount implements `count <prefix> [-type T] [-field F=V]` — Tier E
// (QUERY-derived). Runs system/query count and returns the cardinality
// as a single message.
func cmdCount(sh *Shell, args []string) (Result, error) {
	if len(args) < 1 {
		return Result{}, fmt.Errorf("usage: count <prefix> [-type T] [-field F=V]")
	}
	expr, err := parseQueryArgs(args)
	if err != nil {
		return Result{}, err
	}

	pc, target, err := queryTarget(sh, "count", &expr)
	if err != nil {
		return Result{}, err
	}

	n, err := CountAt(pc.Peer, target, expr)
	if err != nil {
		return Result{}, err
	}
	return MessageResult(fmt.Sprintf("%d", n)), nil
}

// queryTarget resolves which peer a query/count runs on, and rewrites
// the expression's prefix into the form that peer expects.
//
// ⛔ **The prefix names a peer; it does not route the call.** `query`
// and `count` ran unconditionally on `sh.Local`, so `count /{R}/`
// counted R's namespace in OUR tree and answered `0` — while `ls
// @r/system/capability/policy` listed three entries one line earlier. A
// `0` for a prefix this peer does not own reads as *R is empty*, which
// is a wrong answer and not a refusal. browser-rust measured it against
// a real B (`-13-i` §3) and gave us the choice: dispatch it, or refuse
// it. We dispatch, because that is what `ls`, `cat` and `exec` already
// do with a peer-qualified path, and a verb that refuses what its
// neighbour accepts is its own surprise.
//
// ⚠ **Only a prefix that NAMES a peer is routed.** A bare relative
// prefix (`count system/`) still runs on the local peer, with the
// prefix untouched. That is deliberate and was measured: a one-shot
// starts at `/`, so resolving `system/` against the working directory
// yields `/system/`, whose first segment is read as a peer-id and
// matches no connection — `ls system/` answers "no connection for path
// /system/" for exactly this reason. Routing every prefix through
// resolution would have made `count system/` share that, turning a
// wrong answer into a broken verb. The defect browser-rust found is in
// the peer-qualified case alone, and that is the case this changes.
//
// The returned target is "" for the local peer (so the SDK keeps the
// bare handler pattern) and the peer-id otherwise. For a routed call
// expr.PathPrefix becomes the resolved absolute form, because a remote
// peer is asked about a path in its own namespace.
func queryTarget(sh *Shell, verb string, expr *types.QueryExpressionData) (*PeerConn, string, error) {
	if sh.Local == nil {
		return nil, "", fmt.Errorf("%s: no local peer", verb)
	}
	if !namesAPeer(expr.PathPrefix) {
		return sh.Local, "", nil
	}
	resolved := sh.Resolve(expr.PathPrefix)
	if resolved.IsRoot() {
		return nil, "", fmt.Errorf("%s: %q names every peer, not a prefix — name one (`%s @alias/...`)",
			verb, expr.PathPrefix, verb)
	}
	pc := sh.ConnForPath(resolved)
	if pc == nil {
		return nil, "", fmt.Errorf("no connection for path %s", resolved)
	}
	expr.PathPrefix = resolved.String()
	if pc.PeerID == sh.Local.PeerID {
		return pc, "", nil
	}
	return pc, pc.PeerID, nil
}

// namesAPeer reports whether a user-typed prefix addresses a specific
// peer rather than a path relative to the working directory: the
// `@alias` sigil, the deprecated `alias:` form, or an absolute path
// (whose first segment is a peer-id, per GUIDE-SHELL-FRAMING §3.4).
func namesAPeer(prefix string) bool {
	if _, _, ok := splitAtSigil(prefix); ok {
		return true
	}
	if _, _, ok := splitAliasPrefix(prefix); ok {
		return true
	}
	return strings.HasPrefix(prefix, "/")
}

// parseQueryArgs parses the shared query/count argument shape:
// positional prefix + optional -type / -field / -limit flags. -field
// uses F=V syntax with `=` as the eq predicate (other operators TBD
// when cross-impl convention emerges).
func parseQueryArgs(args []string) (types.QueryExpressionData, error) {
	expr := types.QueryExpressionData{PathPrefix: args[0]}
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "-type":
			if i+1 >= len(args) {
				return expr, fmt.Errorf("query: -type requires a value")
			}
			expr.TypeFilter = args[i+1]
			i++
		case "-field":
			if i+1 >= len(args) {
				return expr, fmt.Errorf("query: -field requires F=V")
			}
			pred, err := parseFieldPredicate(args[i+1])
			if err != nil {
				return expr, err
			}
			expr.FieldFilters = append(expr.FieldFilters, pred)
			i++
		case "-limit":
			if i+1 >= len(args) {
				return expr, fmt.Errorf("query: -limit requires a value")
			}
			var limit uint64
			if _, err := fmt.Sscanf(args[i+1], "%d", &limit); err != nil || limit == 0 {
				return expr, fmt.Errorf("query: -limit must be a positive integer, got %q", args[i+1])
			}
			expr.Limit = &limit
			i++
		default:
			return expr, fmt.Errorf("query: unknown flag %q", args[i])
		}
	}
	return expr, nil
}

func parseFieldPredicate(s string) (types.QueryFieldPredicateData, error) {
	idx := strings.IndexByte(s, '=')
	if idx <= 0 || idx == len(s)-1 {
		return types.QueryFieldPredicateData{}, fmt.Errorf("query: -field expects F=V form, got %q", s)
	}
	field := s[:idx]
	valueStr := s[idx+1:]
	raw, err := cbor.Marshal(valueStr)
	if err != nil {
		return types.QueryFieldPredicateData{}, fmt.Errorf("query: encode -field value %q: %w", valueStr, err)
	}
	return types.QueryFieldPredicateData{
		Field:    field,
		Operator: "eq",
		Value:    raw,
	}, nil
}

// Query is the exported verb-op (GUIDE-SHELL-FRAMING.md §8.1). Runs the
// expression against the local peer's system/query handler and returns
// matches formatted as lines, the reported total, and whether more
// pages are available.
//
// Pure callable: takes a peer + expr, returns shaped output. Reusable
// from panels, palette forms, and library callers.
func Query(ap *entitysdk.AppPeer, expr types.QueryExpressionData) (lines []string, total uint64, hasMore bool, err error) {
	return QueryAt(ap, "", expr)
}

// QueryAt is [Query] against a named peer; an empty peerID is the local
// peer. See queryTarget on why the expression's prefix cannot route the
// call by itself.
func QueryAt(ap *entitysdk.AppPeer, peerID string, expr types.QueryExpressionData) (lines []string, total uint64, hasMore bool, err error) {
	res, err := ap.Executor().QueryAt(peerID, expr)
	if err != nil {
		return nil, 0, false, fmt.Errorf("query: %w", err)
	}
	lines = make([]string, 0, len(res.Matches))
	for _, m := range res.Matches {
		lines = append(lines, fmt.Sprintf("%-50s  %s", m.Path, m.Type))
	}
	return lines, res.Total, res.HasMore, nil
}

// Count is the exported verb-op companion to Query — same expression
// shape, returns just the cardinality.
func Count(ap *entitysdk.AppPeer, expr types.QueryExpressionData) (uint64, error) {
	return CountAt(ap, "", expr)
}

// CountAt is [Count] against a named peer; an empty peerID is the local
// peer.
func CountAt(ap *entitysdk.AppPeer, peerID string, expr types.QueryExpressionData) (uint64, error) {
	n, err := ap.Executor().QueryCountAt(peerID, expr)
	if err != nil {
		return 0, fmt.Errorf("count: %w", err)
	}
	return n, nil
}
