package entitysdk_test

// Gate-1 probe for the native-compute peer step D: mutual recursion
// across two compute lambdas.
//
// Arch's `EXPLORATION-STAGE-0-FLOOR-AND-GENOME-BOOTSTRAP.md §4 gate 1`
// posed the question:
//
//   "are mutual references (handler A's body calls B, B's calls A)
//   permitted, and if so how are they bootstrapped? Content-addressing
//   forbids a literal cycle in the *hash* graph (a hash can't contain
//   itself), so mutual reference must go through a *path*
//   (`lookup/tree`) indirection — which means the two handlers register
//   independently and resolve each other at dispatch, not at load.
//   Tentative: path-mediated mutual reference is fine (register both,
//   resolve at eval); hash-mediated cycles are impossible by construction.
//   Worth confirming against a worked two-handler-mutual-recursion genome."
//
// ⛔ **That tentative answer is superseded by arch's own specification,
// and this file is the measurement that says so.** `EXTENSION-COMPUTE`
// 3.41 §4.8 (*Authority follows the code's source*, `[MUST]`, Active
// 2026-12-09) evaluates an expression read through `compute/lookup/tree`
// **with no authority and in an empty scope**. So the path indirection
// the gate-1 answer rests on does not merely become discouraged — it
// stops resolving. These two tests previously passed, and went red
// against `entity-core-go` at `38e654a1` with
// `not_found: Cannot resolve hash for closure body` at every depth.
//
// **The premise was right and the conclusion inverted.** A hash cycle
// *is* impossible by construction, so mutual reference cannot be
// hash-mediated — but the alternative is not a path. It is a
// **parameter**: each function receives both functions as arguments, so
// the cycle lives in the scope at application time, where no cycle in
// the hash graph is needed and nothing is read from a mutable namespace.
//
// What that costs, stated plainly because the old file claimed the
// opposite: **build-order independence goes with the tree read.** The old
// shape let the two lambdas be built and registered independently, in
// either order, each resolving the other at dispatch. Self-application
// puts both in one expression, so one expression builds both. The old
// file concluded *"the DAG order is required only for HASH-mediated
// references; path-mediated references float"* — under 3.41 there is
// nothing left to float.
//
// Pattern (classical Scheme-style mutual recursion, via parameters):
//
//	isEven(ev, od, n) = if n == 0 then 1 else od(ev, od, n - 1)
//	isOdd (ev, od, n) = if n == 0 then 0 else ev(ev, od, n - 1)
//
// (Returns 1/0 instead of true/false since compute deals in numeric
// values; treat 1 as "even", 0 as "odd".)
//
// This is deliberately built from the primitives rather than through a
// `LowerMutualRecurse` helper: two worked call sites are not yet
// evidence for an exported API, and `LowerRecurse`'s own doc comment
// points here instead.

import (
	"context"
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// mutualEvenOdd builds the mutual-recursion program: both lambdas bound
// in one let, each passed both functions, entered at isEven with n read
// from scope.params.
//
// bindOrder selects which binding is constructed first. It must make no
// difference — a `let` normalizes its bindings by name (ComputeBuilder.Let
// sorts them), so both orders produce the *same* expression hash. That is
// the honest remnant of the old build-order claim: order is irrelevant
// because it is not represented, not because resolution is deferred.
func mutualEvenOdd(t *testing.T, ap *entitysdk.AppPeer, bindOrder string) *entitysdk.Builder {
	t.Helper()
	c := ap.Compute()

	const evenFn = "ev"
	const oddFn = "od"

	// Inside either body, both functions are scope lookups.
	evRef := c.LookupScope(evenFn)
	odRef := c.LookupScope(oddFn)
	n := c.LookupScope("n")

	// call builds `fn(ev, od, n-1)` — both functions travel with every
	// call, which is what keeps the pair in scope one frame deeper.
	call := func(fn *entitysdk.Builder) *entitysdk.Builder {
		return c.ApplyClosure(fn, map[string]*entitysdk.Builder{
			evenFn: evRef,
			oddFn:  odRef,
			"n":    c.Arithmetic("sub", n, c.Literal(uint64(1))),
		})
	}

	// isEven(n) = if n == 0 then 1 else isOdd(n-1)
	isEven := c.Lambda([]string{evenFn, oddFn, "n"}, c.If(
		c.Compare("eq", n, c.Literal(uint64(0))),
		c.Literal(uint64(1)),
		call(odRef),
	))
	// isOdd(n) = if n == 0 then 0 else isEven(n-1)
	isOdd := c.Lambda([]string{evenFn, oddFn, "n"}, c.If(
		c.Compare("eq", n, c.Literal(uint64(0))),
		c.Literal(uint64(0)),
		call(evRef),
	))

	bindings := map[string]*entitysdk.Builder{}
	switch bindOrder {
	case "even-first":
		bindings[evenFn] = isEven
		bindings[oddFn] = isOdd
	case "odd-first":
		bindings[oddFn] = isOdd
		bindings[evenFn] = isEven
	default:
		t.Fatalf("mutualEvenOdd: unknown bindOrder %q", bindOrder)
	}

	// Enter at isEven, reading n from the dispatch's params.
	return c.Let(bindings, c.ApplyClosure(c.LookupScope(evenFn),
		map[string]*entitysdk.Builder{
			evenFn: c.LookupScope(evenFn),
			oddFn:  c.LookupScope(oddFn),
			"n":    c.Field(c.LookupScope("params"), "n"),
		}))
}

// TestMutualRecursion_SelfApplication_EvenOdd — isEven and isOdd receive
// each other as parameters. Answers arch gate-1 under 3.41: mutual
// reference is permitted, and it is mediated by scope, not by a path.
func TestMutualRecursion_SelfApplication_EvenOdd(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	expr := mutualEvenOdd(t, ap, "even-first")

	const isEvenPattern = "app/mutual-rec/is-even"
	h, err := ap.RegisterComputeHandler(context.Background(), entitysdk.HandlerSpec{
		Pattern: isEvenPattern,
		Name:    "is-even",
		Operations: map[string]types.HandlerOperationSpec{
			"compute": {InputType: "primitive/any", OutputType: "primitive/any"},
		},
	}, expr)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { _ = h.Close() })

	cases := []struct {
		n       uint64
		isEven  uint64 // expected isEven result: 1 if even, 0 if odd
		comment string
	}{
		{0, 1, "0 is even (base case isEven)"},
		{1, 0, "1 is odd (isEven → isOdd → base case)"},
		{2, 1, "2 is even (isEven → isOdd → isEven → base)"},
		{4, 1, "4 is even (4 mutual-rec hops)"},
		{7, 0, "7 is odd (7 mutual-rec hops)"},
		{10, 1, "10 is even (10 hops — non-trivial mutual-rec depth)"},
	}
	for _, tc := range cases {
		params, _ := entitysdk.PrimitiveAny(map[string]interface{}{"n": tc.n})
		resp, err := ap.Executor().ExecuteWithParams(isEvenPattern, "compute", params)
		if err != nil {
			t.Fatalf("dispatch n=%d: %v", tc.n, err)
		}
		if resp.Status != 200 {
			t.Fatalf("n=%d status %d (type=%s, data=%s) — mutual-rec failed",
				tc.n, resp.Status, resp.Type, string(respData(resp)))
		}
		got := decodeBare(resp.Data)
		if !numEq(got, float64(tc.isEven)) {
			t.Errorf("isEven(%d) = %v, want %d (%s)", tc.n, got, tc.isEven, tc.comment)
		}
	}
	if !t.Failed() {
		t.Logf("PASS mutual-rec gate 1 under COMPUTE 3.41: isEven/isOdd receive each other as parameters; mutual recursion at depths 0..10 returns correct parity")
		t.Logf("SUPERSEDES arch's gate-1 tentative answer (STAGE-0-FLOOR-AND-GENOME-BOOTSTRAP §4 gate 1): mutual reference is scope-mediated, NOT path-mediated — §4.8 gives a tree-read expression no authority and an empty scope")
	}
}

// TestMutualRecursion_TreeMediatedIsRefused — the falsifier, and the
// reason this file is not just a rewrite. It builds the OLD shape (each
// lambda reading its partner through LookupTree) and asserts it does
// **not** produce a parity answer.
//
// Without it, the rewrite above proves only that a new shape works; it
// would not catch a kernel that still honoured the old one, which is the
// case that would have let the previous bug keep shipping. If §4.8 is
// ever relaxed, or a peer evaluates a tree-read body with authority, this
// test goes red and names the reason.
func TestMutualRecursion_TreeMediatedIsRefused(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	c := ap.Compute()
	const isEvenPath = "app/mutual-rec-tree/is-even/lambda"
	const isOddPath = "app/mutual-rec-tree/is-odd/lambda"

	n := c.LookupScope("n")
	isEvenLambda := c.Lambda([]string{"n"}, c.If(
		c.Compare("eq", n, c.Literal(uint64(0))),
		c.Literal(uint64(1)),
		c.ApplyClosure(c.LookupTree(isOddPath, false), map[string]*entitysdk.Builder{
			"n": c.Arithmetic("sub", n, c.Literal(uint64(1))),
		}),
	))
	if _, err := isEvenLambda.Build(context.Background(), isEvenPath); err != nil {
		t.Fatalf("build isEven: %v", err)
	}
	isOddLambda := c.Lambda([]string{"n"}, c.If(
		c.Compare("eq", n, c.Literal(uint64(0))),
		c.Literal(uint64(0)),
		c.ApplyClosure(c.LookupTree(isEvenPath, false), map[string]*entitysdk.Builder{
			"n": c.Arithmetic("sub", n, c.Literal(uint64(1))),
		}),
	))
	if _, err := isOddLambda.Build(context.Background(), isOddPath); err != nil {
		t.Fatalf("build isOdd: %v", err)
	}

	const isEvenPattern = "app/mutual-rec-tree/is-even"
	wrapper := c.ApplyClosure(c.LookupTree(isEvenPath, false),
		map[string]*entitysdk.Builder{
			"n": c.Field(c.LookupScope("params"), "n"),
		})
	h, err := ap.RegisterComputeHandler(context.Background(), entitysdk.HandlerSpec{
		Pattern: isEvenPattern,
		Name:    "is-even-tree",
		Operations: map[string]types.HandlerOperationSpec{
			"compute": {InputType: "primitive/any", OutputType: "primitive/any"},
		},
	}, wrapper)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { _ = h.Close() })

	// n = 4 is even, so the OLD shape would answer 1. Under §4.8 the
	// tree-read body never resolves, so anything but 1 is the pass — and
	// we assert on the value rather than the status, because the failure
	// arrives as a 200 carrying a compute error, not as a non-200.
	params, _ := entitysdk.PrimitiveAny(map[string]interface{}{"n": uint64(4)})
	resp, err := ap.Executor().ExecuteWithParams(isEvenPattern, "compute", params)
	if err != nil {
		// A transport-level refusal is also a refusal of the old shape.
		t.Logf("PASS falsifier: tree-mediated mutual recursion refused at dispatch: %v", err)
		return
	}
	got := decodeBare(resp.Data)
	if numEq(got, float64(1)) {
		t.Errorf("tree-mediated isEven(4) answered 1 — the shape EXTENSION-COMPUTE 3.41 §4.8 forbids still evaluates with authority. Either the kernel regressed, or §4.8 moved and LowerRecurse's rewrite needs revisiting (status %d, data=%s)",
			resp.Status, string(respData(resp)))
		return
	}
	t.Logf("PASS falsifier: tree-mediated mutual recursion does not resolve (§4.8 clause 2) — status %d, got %v", resp.Status, got)
}
