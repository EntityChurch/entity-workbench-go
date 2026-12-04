package entitysdk

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// hash_carriage_gate_test.go — the gate for the defect class that cost a
// whole session on 2026-11-20, named in that handoff's §3:
//
//	⭐ **A hash the caller names is authority to nothing.**
//
// Four dispatches in this SDK named a hash in their params and carried
// nothing with it — a continuation's `dispatch_capability`, `find-ancestor`'s
// two versions, the composed pull's remote version, TREE `diff`'s two
// snapshots. Each was diagnosed as its own unrelated bug; the pattern was
// named on the fourth. Three properties make the class invisible:
//
//   - **it compiles** — nothing about the call changes;
//   - **it passes locally**, because a peer's own act skips admission
//     entirely, so a single-peer test over held entities is green and is no
//     evidence at all about the operation;
//   - **the refusal is uninformative by design** — *not carried* is
//     answered exactly as *not held*, so the error never names the cause.
//
// ⇒ That handoff's own conclusion was that this *could* become a check and
// therefore should (`AGENTS.md`: an entry that could become a check SHOULD
// become one). This is that check.
//
// # What it enforces, stated narrowly
//
// It is an **inventory gate**, not a verifier. It parses this package for
// every `extDispatch` — the SDK's single door to a dispatched extension
// operation — and requires each `<uri>:<operation>` to appear in the table
// below with a disposition saying how the hashes that operation's params
// name are authorized at the far side. A new or renamed dispatch fails it,
// and the message asks the one question that has to be answered before the
// op can be trusted across a peer boundary.
//
// ⚠ **It cannot see whether the carriage happens**, only whether somebody
// stated what the answer is. That limit is why each disposition names a
// mechanism rather than a boolean: a reviewer comparing the table against
// the code has something to compare.
//
// ⚠ **It sees only this package, and only this door.** A raw `Execute`
// built in `workbench` or `shellcmd` is outside its reach, and so is a
// dispatch whose operation is a variable — which it reports rather than
// counts as covered (AP119: *could not look* is not *nothing to see*).

// hashCarriage is how one dispatched operation's hash-naming params are
// authorized at the far side.
type hashCarriage string

const (
	// hcNoHash: the params name no hash the handler must admit — paths,
	// patterns, names and strings only.
	hcNoHash hashCarriage = "no hash in params"
	// hcCarried: we stage the named entity in the request envelope's
	// `included`, which is what core §6.5 as restated by `-L` requires.
	hcCarried hashCarriage = "carried in included"
	// hcReadable: the far side admits the hash because it is reachable
	// from a reference of a history the caller may READ — so the
	// authority is a grant (`system/tree:get` on the prefix), not
	// carriage. ⚠ These are the ones where a short grant presents as
	// `missing` rather than as a refusal; `workbench.FolderPullSenderGrants`
	// and `shellcmd.followChainGrants` are what make them true.
	hcReadable hashCarriage = "readable under a tree grant"
	// hcLocalOnly: the client refuses a remote target, so no admission
	// happens at another peer. `PullOp` is the worked example — it
	// refuses by name, because the direction would silently invert.
	hcLocalOnly hashCarriage = "local dispatch only, refused at a remote target"
)

// dispatchInventory is every operation this package dispatches, with the
// disposition for the hashes its params name. Keyed `<uri expr>:<op>`
// exactly as the source spells it, because that is what a reader greps
// for. Add a row when you add a dispatch; the gate tells you so.
var dispatchInventory = map[string]hashCarriage{
	// --- revision: the extension the class was found in ----------------
	"rc.revisionURI:status":         hcNoHash,
	"rc.revisionURI:commit":         hcNoHash,
	"rc.revisionURI:log":            hcNoHash,
	"rc.revisionURI:config":         hcNoHash,
	"rc.revisionURI:merge-config":   hcNoHash,
	"rc.revisionURI:find-ancestor":  hcReadable, // + prefix (WG-20f-1)
	"rc.revisionURI:diff":           hcReadable,
	"rc.revisionURI:merge":          hcReadable,
	"rc.revisionURI:resolve":        hcReadable,
	"rc.revisionURI:branch":         hcReadable,
	"rc.revisionURI:checkout":       hcReadable,
	"rc.revisionURI:tag":            hcReadable,
	"rc.revisionURI:cherry-pick":    hcReadable,
	"rc.revisionURI:revert":         hcReadable,
	"rc.revisionURI:push":           hcReadable,
	"rc.revisionURI:fetch":          hcReadable,
	"rc.revisionURI:fetch-entities": hcReadable,
	// base admission + the per-leaf filter, both in the system/tree frame.
	// Measured both ways in revision_fetch_diff_grant_test.go.
	"rc.revisionURI:fetch-diff": hcReadable,
	"rc.revisionURI:pull":       hcLocalOnly,

	// --- the capability operations --------------------------------------
	//
	// `revoke`'s params DO name a hash — the token — and the answer is
	// local-by-construction rather than a refusal: the client passes the
	// bare handler URI `"system/capability"`, which the executor routes
	// locally, and there is **no peer parameter to make it remote**. So
	// there is nothing to refuse, which is a stronger claim than
	// `PullOp`'s refusal-by-name.
	//
	// ⚠ **A remote revoke is a real spec case we do not implement**: V7
	// §6.2 contemplates a delegator revoking at the root peer, where it
	// succeeds only if that peer's grant to it covers `revoke` on
	// `system/capability/revocations/{hex(target)}`. If this client ever
	// gains a peer parameter, this row becomes `hcReadable` and the grant
	// has to be written — the marker's path is the resource, and the
	// target travels in params where dispatch cannot see it.
	"system/capability:revoke": hcLocalOnly,

	// --- the rest, by extension ----------------------------------------
	"cc.clockURI:now":                      hcNoHash,
	"cc.clockURI:compare":                  hcNoHash,
	"cc.continuationURI:advance":           hcNoHash,
	"cc.continuationURI:resume":            hcNoHash,
	"cc.continuationURI:abandon":           hcNoHash,
	"nc.networkURI:maintain-peer":          hcNoHash,
	"nc.networkURI:release-peer":           hcNoHash,
	"nc.networkURI:status":                 hcNoHash,
	"nc.networkURI:close":                  hcNoHash,
	"hc.historyURI:query":                  hcNoHash,
	"hc.historyURI:rollback":               hcReadable,
	"ic.identityURI:configure":             hcNoHash,
	"ic.identityURI:create_quorum":         hcCarried,
	"ic.identityURI:create_attestation":    hcCarried,
	"ic.identityURI:supersede_attestation": hcCarried,
	"ic.identityURI:revoke_attestation":    hcCarried,
	"ic.identityURI:publish_attestation":   hcCarried,
	"qc.quorumURI:create":                  hcCarried,
	"qc.quorumURI:update":                  hcCarried,
	"qc.quorumURI:publish":                 hcCarried,
	"qc.quorumURI:verify":                  hcCarried,
	"ac.attestationURI:create":             hcCarried,
	"ac.attestationURI:supersede":          hcCarried,
	"ac.attestationURI:revoke":             hcCarried,
	"ac.attestationURI:verify":             hcCarried,
	"sc.nodeURI:signaling.OpOffer":         hcNoHash,
	"sc.nodeURI:signaling.OpCollect":       hcNoHash,
	"sc.nodeURI:signaling.OpAdvertise":     hcNoHash,
}

// theFloor is the number of inventoried dispatch sites below which the
// scan is assumed broken rather than the package assumed shrunk. A gate
// that finds nothing reports clean, which is the failure mode AP123 is
// about — and a floor is the cheap half of not repeating it. (The other
// half is the mutation check, which is not automatable here: rename an
// operation string and confirm this test fails.)
const theFloor = 35

func TestEveryDispatchedOperationDeclaresItsHashCarriage(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("parse entitysdk: %v", err)
	}

	type site struct{ key, where string }
	var literal, dynamic []site
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn, ok := call.Fun.(*ast.Ident)
				if !ok || fn.Name != "extDispatch" || len(call.Args) < 3 {
					return true
				}
				where := fset.Position(call.Pos()).String()
				uri, uok := uriKey(call.Args[1])
				op, ook := operationKey(call.Args[2])
				if !uok || !ook {
					dynamic = append(dynamic, site{key: "<dynamic>", where: where})
					return true
				}
				literal = append(literal, site{key: uri + ":" + op, where: where})
				return true
			})
		}
	}

	if len(literal) < theFloor {
		t.Fatalf("the scan found %d statically-keyable dispatch sites, below the floor of %d. "+
			"Either the matcher broke (check that extDispatch is still called by that name, "+
			"unqualified) or this package really did shrink — in which case lower the floor in "+
			"the same commit that removes the calls", len(literal), theFloor)
	}

	var missing []string
	for _, s := range literal {
		if _, ok := dispatchInventory[s.key]; !ok {
			missing = append(missing, s.key+"  ("+s.where+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d dispatched operation(s) are not in dispatchInventory:\n  %s\n\n"+
			"Add a row for each, answering ONE question: dispatched at ANOTHER peer, how is "+
			"every hash these params name authorized there?\n"+
			"  no hash in the params .................. hcNoHash\n"+
			"  we stage the entity in `included` ...... hcCarried\n"+
			"  the far side admits it from a reference we may read ... hcReadable\n"+
			"  the client refuses a remote target ..... hcLocalOnly\n"+
			"⚠ hcReadable is the answer that needs a GRANT to be true, and a short grant is "+
			"answered as `missing`, never as a refusal — see workbench/files_pull_grants.go.",
			len(missing), strings.Join(missing, "\n  "))
	}

	// Stale rows are a finding too, in the opposite direction: a row for
	// an operation nobody dispatches any more is a rule with no subject,
	// and it is how an inventory starts describing a tree that no longer
	// exists.
	present := map[string]bool{}
	for _, s := range literal {
		present[s.key] = true
	}
	var stale []string
	for k := range dispatchInventory {
		if !present[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("%d inventory row(s) name an operation this package no longer dispatches: %s\n"+
			"  => remove them, or the table stops describing this tree",
			len(stale), strings.Join(stale, ", "))
	}

	if len(dynamic) > 0 {
		// Not a failure: `role.go` builds its operation from a parameter,
		// which is legitimate. Logged so the gate's blind spot appears in
		// its own output instead of being implied by its silence.
		var where []string
		for _, s := range dynamic {
			where = append(where, s.where)
		}
		sort.Strings(where)
		t.Logf("%d dispatch site(s) have a non-literal uri or operation and are OUTSIDE this "+
			"gate's reach:\n  %s", len(dynamic), strings.Join(where, "\n  "))
	}
}

// uriKey renders a handler-URI expression: a selector (`rc.revisionURI`),
// a string literal, or a plain identifier — all three are stable text a
// reader can grep.
func uriKey(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.SelectorExpr:
		if id, ok := v.X.(*ast.Ident); ok {
			return id.Name + "." + v.Sel.Name, true
		}
	case *ast.BasicLit:
		return unquoteLit(v)
	case *ast.Ident:
		return v.Name, true
	}
	return "", false
}

// operationKey is deliberately stricter than uriKey: an operation that is
// a bare identifier is a VARIABLE, and inventorying it by the variable's
// name would record the spelling of a parameter as though it were an
// operation. Only a literal or a qualified constant counts.
func operationKey(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		return unquoteLit(v)
	case *ast.SelectorExpr:
		if id, ok := v.X.(*ast.Ident); ok {
			return id.Name + "." + v.Sel.Name, true
		}
	}
	return "", false
}

func unquoteLit(v *ast.BasicLit) (string, bool) {
	if v.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(v.Value)
	if err != nil {
		return "", false
	}
	return s, true
}
