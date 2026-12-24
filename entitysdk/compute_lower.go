package entitysdk

// Lowering toolkit (Phase H.2) — the reusable functional decompositions
// the foundational guide names as the layer ABOVE the IR-assembly SDK.
//
// Per GUIDE-CORE-COMPUTATIONAL-ARCHITECTURE.md §8: the build past the
// SDK is *not* a language. It is the lowering toolkit — the small,
// shared functional patterns every frontend will compile down to when
// targeting compute. Loop→TCO, record access, signed/unsigned-intent
// via Rule 11, eventually compute/match. Each decomposition lives here
// as a free function over *ComputeBuilder; together they form the
// "machinery many frontends share."
//
// Style note: these are free functions, not methods on ComputeBuilder.
// The toolkit is a layer above S1; mixing the two would blur the seam
// the guide §8 draws. If the toolkit grows large enough that namespace
// matters, introduce a Lower wrapper type — until then, free functions
// keep call sites short and the layering honest.

import (
	"fmt"
	"sort"
)

// NumericIntent is the lowering toolkit's representation of signed-
// versus-unsigned numeric semantics. Per v3.18 integer model: add/sub/
// mul are sign-agnostic (wraparound semantics are the same for both),
// so SignedIntent and UnsignedIntent produce identical IR for those
// ops. For div/mod/compare (signed-default), UnsignedIntent inlines a
// numeric-cast to primitive/uint at the operand site per Rule 11.
//
// Frontends use this to thread their source-language type's signedness
// through to the IR without writing the cast machinery themselves.
type NumericIntent int

const (
	// SignedIntent — bare arithmetic / compare with no cast wrapping.
	// Matches the v3.18 signed-default behavior.
	SignedIntent NumericIntent = iota

	// UnsignedIntent — for div/mod/compare, wraps each operand in
	// NumericCast(_, "primitive/uint") at the operand site so Rule 11
	// makes the operation unsigned. For sign-agnostic ops (add/sub/mul)
	// emits the bare op since the bit-level semantics are identical.
	UnsignedIntent
)

func (i NumericIntent) String() string {
	switch i {
	case SignedIntent:
		return "signed"
	case UnsignedIntent:
		return "unsigned"
	default:
		return "unknown"
	}
}

// signedDefaultOps lists the ops whose default interpretation is
// signed and where UnsignedIntent therefore requires the Rule 11
// numeric-cast inlining. add/sub/mul are sign-agnostic and absent
// from this set.
var signedDefaultArithmeticOps = map[string]bool{
	"div": true,
	"mod": true,
}

// LowerArithmetic builds compute/arithmetic with the cast machinery
// for the given intent inlined per Rule 11. Op is the arithmetic
// operation ("add", "sub", "mul", "div", "mod"). For sign-agnostic
// ops, the function emits a bare cb.Arithmetic regardless of intent
// (the bit-level behavior is identical and adding a cast would be
// noise). For div/mod under UnsignedIntent, each operand is wrapped
// in a NumericCast to primitive/uint at the operand site — the cast
// is the *direct operand* of the arithmetic per Rule 11.
//
// The point of this function: a frontend lowering a host-language
// arithmetic site says intent + op + operands; the toolkit decides
// when Rule 11's cast is needed and emits the canonical IR. The
// caller never has to know Rule 11 to write correct unsigned
// arithmetic.
//
//	// Source (Rust-style):  let y: u32 = x / 2;
//	// Toolkit call:
//	expr := LowerArithmetic(cb, UnsignedIntent, "div", xBuilder, cb.Literal(uint64(2)))
//	// IR: Arithmetic("div", NumericCast(xBuilder, "primitive/uint"),
//	//                       NumericCast(cb.Literal(2), "primitive/uint"))
func LowerArithmetic(cb *ComputeBuilder, intent NumericIntent, op string, left, right *Builder) *Builder {
	if cb == nil {
		return nil
	}
	if left == nil || right == nil {
		return errBuilder(cb, kindArithmetic, "compute/arithmetic",
			fmt.Errorf("LowerArithmetic: nil operand (left=%v right=%v)", left, right))
	}
	if intent == UnsignedIntent && signedDefaultArithmeticOps[op] {
		left = cb.NumericCast(left, "primitive/uint")
		right = cb.NumericCast(right, "primitive/uint")
	}
	return cb.Arithmetic(op, left, right)
}

// LowerFold builds an iteration over a collection — the practical
// "loop" pattern for compute. Per the foundational guide §9
// ("Collection iteration → the stdlib"), iteration over a CBOR array
// lowers to `system/compute/builtins/fold` with a (acc, elem)
// lambda. This is the canonical loop-over-collection shape for any
// frontend that doesn't need self-referential recursion (which is
// the rarer pattern, parked as future work).
//
// Parameters:
//
//   - collection — a *Builder producing the CBOR array to iterate
//   - initial    — a *Builder producing the starting accumulator
//   - step       — a Go callback that receives placeholder *Builders
//     for acc and elem and returns the body expression
//     for one iteration. The toolkit wraps the body in
//     a Lambda(["acc","elem"], body); the lambda is then
//     invoked per element by fold.
//
// Example — summing a list of params.numbers:
//
//	expr := LowerFold(
//	    cb,
//	    cb.Field(cb.LookupScope("params"), "numbers"),
//	    cb.Literal(uint64(0)),
//	    func(acc, elem *Builder) *Builder {
//	        return cb.Arithmetic("add", acc, elem)
//	    },
//	)
//
// The IR is `BuiltinsCall("fold", {collection, initial, fn:Lambda})`;
// the fold builtin's evaluator (`ext/compute/builtins.go::builtinFold`)
// threads initial through fn(acc, element) left-to-right.
//
// For the rarer self-referential recursive pattern (loops not over a
// pre-built collection — e.g., factorial via lambda-self-call), see
// the future LowerRecurse / LowerTCO when those decompositions land.
// The guide §9 names "loops → recursion + TCO" as the shape; this
// fold-based LowerLoop covers the common iteration case without
// the complexity of self-reference plumbing.
func LowerFold(cb *ComputeBuilder, collection, initial *Builder, step func(acc, elem *Builder) *Builder) *Builder {
	if cb == nil {
		return nil
	}
	if collection == nil || initial == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerFold: nil collection or initial"))
	}
	if step == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerFold: nil step function"))
	}
	accRef := cb.LookupScope("acc")
	elemRef := cb.LookupScope("elem")
	body := step(accRef, elemRef)
	if body == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerFold: step returned nil body"))
	}
	lam := cb.Lambda([]string{"acc", "elem"}, body)
	return cb.BuiltinsCall("fold", map[string]*Builder{
		"collection": collection,
		"initial":    initial,
		"fn":         lam,
	})
}

// LowerFilter builds a filter over a collection — selects elements
// for which the predicate returns truthy. Counterpart to LowerFold
// for the single-param-lambda case.
//
// Parameters:
//   - collection — a *Builder producing the CBOR array to filter
//   - predicate  — a Go callback that receives a placeholder *Builder
//     for `elem` and returns the boolean-shaped expression
//     that decides whether to keep this element. The
//     toolkit wraps it in Lambda(["elem"], body).
//
// Hides F11 friction (BuiltinsCall arg-name inconsistency: filter
// uses "predicate", fold/map use "fn"). Authors writing
// LowerFilter / LowerMap / LowerFold see a uniform shape; the
// underlying spec-arg-name asymmetry is invisible.
//
// Example — filter to elements > 5:
//
//	expr := LowerFilter(
//	    cb,
//	    cb.Field(cb.LookupScope("params"), "numbers"),
//	    func(elem *Builder) *Builder {
//	        return cb.Compare("gt", elem, cb.Literal(uint64(5)))
//	    },
//	)
//
// **F9 secondary manifestation:** if `predicate` references scope-
// typed values via closure capture (e.g., `cb.LookupScope("params")`
// inside the body), the runtime fails — the captured params loses
// its entity.Entity type on the CBOR scope round-trip, and the
// lambda body's Field on it hits evalField's bare-map rejection.
// Hardcoded predicates work; closures over scope don't. Closes
// when F9 lands in core-go.
func LowerFilter(cb *ComputeBuilder, collection *Builder, predicate func(elem *Builder) *Builder) *Builder {
	if cb == nil {
		return nil
	}
	if collection == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerFilter: nil collection"))
	}
	if predicate == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerFilter: nil predicate"))
	}
	elemRef := cb.LookupScope("elem")
	body := predicate(elemRef)
	if body == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerFilter: predicate returned nil body"))
	}
	lam := cb.Lambda([]string{"elem"}, body)
	return cb.BuiltinsCall("filter", map[string]*Builder{
		"collection": collection,
		// Post-v3.19 (F11): map/filter/fold all use "fn" as the
		// lambda arg name. Prior to v3.19 filter used "predicate".
		"fn": lam,
	})
}

// LowerMap builds a map over a collection — transforms each element.
// Counterpart to LowerFilter / LowerFold for the single-param
// "transform per element" case.
//
// Parameters:
//   - collection — a *Builder producing the CBOR array to map over
//   - transform  — a Go callback that receives a placeholder *Builder
//     for `elem` and returns the body that produces the
//     transformed element. The toolkit wraps it in
//     Lambda(["elem"], body).
//
// Example — double each element:
//
//	expr := LowerMap(
//	    cb,
//	    cb.Field(cb.LookupScope("params"), "numbers"),
//	    func(elem *Builder) *Builder {
//	        return cb.Arithmetic("mul", elem, cb.Literal(uint64(2)))
//	    },
//	)
//
// Same F9 secondary manifestation as LowerFilter for closure-
// captured scope values.
func LowerMap(cb *ComputeBuilder, collection *Builder, transform func(elem *Builder) *Builder) *Builder {
	if cb == nil {
		return nil
	}
	if collection == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerMap: nil collection"))
	}
	if transform == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerMap: nil transform"))
	}
	elemRef := cb.LookupScope("elem")
	body := transform(elemRef)
	if body == nil {
		return errBuilder(cb, kindBuiltinsCall, "compute/apply",
			fmt.Errorf("LowerMap: transform returned nil body"))
	}
	lam := cb.Lambda([]string{"elem"}, body)
	return cb.BuiltinsCall("map", map[string]*Builder{
		"collection": collection,
		"fn":         lam,
	})
}

// LowerCompare builds compute/compare with the Rule 11 cast inlined
// for UnsignedIntent. Compare ops ("eq", "ne", "lt", "le", "gt",
// "ge") are signed-default per the v3.18 integer model; the
// unsigned variant casts each operand to primitive/uint at the
// operand site. SignedIntent produces a bare cb.Compare.
//
// "eq" and "ne" are technically sign-agnostic (the bit patterns
// either match or don't), but for consistency with div/mod we still
// emit the cast under UnsignedIntent — it's a no-op for those ops
// at runtime and keeps the toolkit's behavior uniform. (Frontends
// that want bare equality can call cb.Compare directly.)
//
//	// Source: if (x: u32) < 100u32 { ... }
//	// Toolkit call:
//	cond := LowerCompare(cb, UnsignedIntent, "lt", xBuilder, cb.Literal(uint64(100)))
func LowerCompare(cb *ComputeBuilder, intent NumericIntent, op string, left, right *Builder) *Builder {
	if cb == nil {
		return nil
	}
	if left == nil || right == nil {
		return errBuilder(cb, kindCompare, "compute/compare",
			fmt.Errorf("LowerCompare: nil operand (left=%v right=%v)", left, right))
	}
	if intent == UnsignedIntent {
		left = cb.NumericCast(left, "primitive/uint")
		right = cb.NumericCast(right, "primitive/uint")
	}
	return cb.Compare(op, left, right)
}

// Recur builds a self-recursive call inside a LowerRecurse body. It
// threads the `self` argument for you, and that is its whole purpose:
// under EXTENSION-COMPUTE §4.8 the recursive call must carry the
// function itself, and a body that forgets to pass `self` fails at the
// FIRST recursive step — not at build time — with the next frame having
// no function to apply. Making the threading unrepresentable-wrong is
// cheaper than documenting it.
type Recur func(args map[string]*Builder) *Builder

// SelfParam is the scope name LowerRecurse binds the recursive function
// to inside its own body. It is reserved: `params` may not contain it.
const SelfParam = "self"

// lowerRecurseFn is the let-binding name LowerRecurse uses for the
// lambda at the entry site. Internal — a caller never writes it.
const lowerRecurseFn = "__recurse_fn"

// LowerRecurse builds a recursive function and its first invocation as
// the **self-application fixpoint**: the lambda takes itself as its
// first argument, so every reference in the program is by scope or by
// content hash from the root, and the whole expression is *supplied
// code* that runs with the caller's authority.
//
// The returned builder is, in IR terms:
//
//	let __recurse_fn = λ(self, params...) body
//	in  __recurse_fn(self = __recurse_fn, initial...)
//
// ⛔ **BREAKING, 2026-12-09 — this function used to tie the fixpoint
// through the tree, and that shape no longer runs anywhere.** It stored
// the lambda at a caller-chosen path and had the body call itself via
// `LookupTree(lambdaPath)`. `EXTENSION-COMPUTE` 3.41 §4.8 (*Authority
// follows the code's source*, `[MUST]`, Active as of 2026-12-09) makes
// an expression that an evaluation reads through `compute/lookup/tree`
// evaluate **with no authority and in an empty scope**, so a tree-read
// lambda's body does not resolve at all. Measured, not inferred: against
// `entity-core-go` at `38e654a1` the old shape returned
// `not_found: Cannot resolve hash for closure body: …` at every depth,
// the base case included.
//
// **The old `ctx` and `lambdaPath` parameters are gone rather than
// ignored, and a compile error is the honest form of that.** The path is
// no longer part of the mechanism; a caller who kept passing one would
// otherwise be handed silently different semantics. Nothing stores the
// lambda separately now — the caller's own `Build` (typically inside
// `RegisterComputeHandler`) writes the whole DAG, and the lambda is
// reached from the root by content hash, which is what §4.8 clause 1
// requires of supplied code.
//
// The security property behind the rule is reason to want this shape
// independently of conformance: under the old one, **whoever could write
// `lambdaPath` got code run with the authority of whoever evaluated the
// program.** There is no such path now.
//
// Tail position still matters, and for the same reason as before. The
// self-call is a closure-mode `compute/apply`, so the evaluator's TCO
// trampoline iterates a tail-position recursive call without consuming
// evaluator depth; a non-tail shape (`n * fact(n-1)`) exhausts the depth
// budget instead.
//
// Parameters:
//   - ap      — the peer whose ComputeBuilder assembles the IR.
//   - params  — the recursion's own parameter names, NOT including
//     `self`, which LowerRecurse adds as the first parameter.
//   - body    — receives `recur` (which threads `self`) and one *Builder
//     per name in `params`, in order; returns the body expression.
//   - initial — the first invocation's arguments. The keys MUST be
//     exactly `params`: a param with no initial argument is unresolvable
//     in scope at eval time, so it is refused here instead.
//
// Example — tail-recursive factorial, as a handler's own expression:
//
//	expr, err := entitysdk.LowerRecurse(ap, []string{"n", "acc"},
//	    func(recur entitysdk.Recur, args ...*entitysdk.Builder) *entitysdk.Builder {
//	        n, acc := args[0], args[1]
//	        return c.If(
//	            c.Compare("eq", n, c.Literal(uint64(0))),
//	            acc,
//	            recur(map[string]*entitysdk.Builder{
//	                "n":   c.Arithmetic("sub", n, c.Literal(uint64(1))),
//	                "acc": c.Arithmetic("mul", n, acc),
//	            }),
//	        )
//	    },
//	    map[string]*entitysdk.Builder{
//	        "n":   c.Field(c.LookupScope("params"), "n"),
//	        "acc": c.Literal(uint64(1)),
//	    })
//
// The returned builder IS the handler's expression. There is no separate
// entry wrapper to write, and so no second tree path for one to read
// through — which is what the old call sites actually got wrong.
//
// Mutual recursion takes the same shape and is deliberately NOT a
// variant of this function: bind both lambdas in one `Let` and pass both
// to each as parameters (worked, with a falsifier, in
// `compute_mutual_recursion_test.go`). ⚠ **Build order stops being free
// when you do.** Under the old tree-mediated shape the two lambdas could
// be built and registered independently, in either order, because each
// resolved the other at eval time; self-application puts them in one
// expression, so the freedom goes with the tree read.
//
// The toolkit still handles the fixpoint-bootstrap knot ("need the hash
// to build the body, need the body to build the hash") mechanically, and
// resolves the gap left open in workbench's original H.2 toolkit per
// PROPOSAL-COMPUTE-RECURSION-AND-SUM-TYPES §2 — the knot is now untied
// by `self` being a parameter rather than by an indirection through a
// mutable namespace.
func LowerRecurse(ap *AppPeer, params []string,
	body func(recur Recur, args ...*Builder) *Builder,
	initial map[string]*Builder) (*Builder, error) {
	if ap == nil {
		return nil, fmt.Errorf("LowerRecurse: nil AppPeer")
	}
	if len(params) == 0 {
		return nil, fmt.Errorf("LowerRecurse: at least one param required")
	}
	if body == nil {
		return nil, fmt.Errorf("LowerRecurse: nil body function")
	}
	for _, p := range params {
		if p == SelfParam {
			return nil, fmt.Errorf("LowerRecurse: param %q is reserved — LowerRecurse binds the function itself to that name and supplies it as the first parameter", SelfParam)
		}
	}
	// An initial argument set that does not match `params` exactly is a
	// runtime scope failure deep inside an evaluation; name it here,
	// where the caller is still looking at the call site.
	if len(initial) != len(params) {
		return nil, fmt.Errorf("LowerRecurse: initial has %d argument(s) for %d param(s) — its keys must be exactly %v", len(initial), len(params), params)
	}
	for _, p := range params {
		if initial[p] == nil {
			return nil, fmt.Errorf("LowerRecurse: initial is missing param %q — a param with no initial argument cannot be resolved in scope at eval time", p)
		}
	}
	cb := ap.Compute()

	// Inside the body, `self` is the function itself, read from the
	// lambda's own scope — never through the tree (§4.8 clause 2).
	selfRef := cb.LookupScope(SelfParam)
	recur := func(args map[string]*Builder) *Builder {
		withSelf := make(map[string]*Builder, len(args)+1)
		for k, v := range args {
			withSelf[k] = v
		}
		// Threaded unconditionally, and after the caller's args so a
		// caller who passes `self` by hand cannot shadow it with
		// something that is not the function.
		withSelf[SelfParam] = selfRef
		return cb.ApplyClosure(selfRef, withSelf)
	}

	paramRefs := make([]*Builder, len(params))
	for i, p := range params {
		paramRefs[i] = cb.LookupScope(p)
	}
	bodyExpr := body(recur, paramRefs...)
	if bodyExpr == nil {
		return nil, fmt.Errorf("LowerRecurse: body callback returned nil")
	}

	// The lambda's first parameter is `self`, and the entry applies the
	// lambda to itself. The lambda is evaluated to a closure in the
	// entry's own frame — one that has the evaluation's authority — so
	// the closure is in the authorized set of §4.8 clause 3, and stays
	// in it when it is passed to itself.
	lambdaParams := make([]string, 0, len(params)+1)
	lambdaParams = append(lambdaParams, SelfParam)
	lambdaParams = append(lambdaParams, params...)
	lambda := cb.Lambda(lambdaParams, bodyExpr)

	fnRef := cb.LookupScope(lowerRecurseFn)
	entryArgs := make(map[string]*Builder, len(initial)+1)
	for k, v := range initial {
		entryArgs[k] = v
	}
	entryArgs[SelfParam] = fnRef
	return cb.Let(map[string]*Builder{lowerRecurseFn: lambda},
		cb.ApplyClosure(fnRef, entryArgs)), nil
}

// LowerMatch builds a sum-type discriminator: lowers a `match value
// { tag1 => body1, tag2 => body2, ..., _ => default }` pattern to a
// right-nested if/eq chain on `field(value, tagField)`. The matched
// value is bound for each arm so the arm body can navigate into it.
//
// Per PROPOSAL-COMPUTE-RECURSION-AND-SUM-TYPES §3, this is the
// entity-native sum-type pattern (no spec change needed). A variant
// is lowered to an entity with a discriminant field inside `.data`;
// LowerMatch reads that field via Field(value, tagField) and branches.
// Closes the standing 4-B gap; unblocks Rust enum/Result/Option
// lowering immediately without v3.20 spec work.
//
// Parameters:
//   - value     — the *Builder producing the value to discriminate.
//   - tagField  — the field name inside the value's data holding the
//     discriminant (typically "$variant" or similar).
//   - arms      — map of tag-value → arm-body builder. Each arm-body
//     receives the matched value as its only Builder argument so it
//     can do further Field nav (e.g. `Some(x) => x + 1` reads `value`).
//   - defaultArm — optional; receives the matched value. If nil and no
//     tag matches at eval time, the IR returns a compute/error via
//     a default `compute/error/no_match` value (see body for shape).
//     Frontends with static exhaustiveness can pass nil safely; frontends
//     that need runtime match defaults pass a real defaultArm.
//
// Limitations (vs a hypothetical v3.20 `compute/match` primitive):
//   - No static exhaustiveness checking — the runtime knows nothing
//     about which tags the value's type CAN have; a missing arm is a
//     runtime no-match, not a build error.
//   - Discrimination is on a `.data` tag, not the entity's `.type`. If
//     `compute/field` someday gets a `type-of`-style reader, that
//     becomes the cleaner shape (no redundant tag); until then this
//     pattern is the canonical workbench-side answer.
//
// Example — Option<T>:
//
//	expr := entitysdk.LowerMatch(c, value, "$variant", map[string]func(*entitysdk.Builder) *entitysdk.Builder{
//	    "some": func(v *entitysdk.Builder) *entitysdk.Builder {
//	        return c.Arithmetic("add", c.Field(v, "value"), c.Literal(uint64(1)))
//	    },
//	    "none": func(_ *entitysdk.Builder) *entitysdk.Builder {
//	        return c.Literal(uint64(0))
//	    },
//	}, nil /* no default arm */)
func LowerMatch(cb *ComputeBuilder, value *Builder, tagField string,
	arms map[string]func(matched *Builder) *Builder,
	defaultArm func(matched *Builder) *Builder) *Builder {
	if cb == nil {
		return nil
	}
	if value == nil {
		return errBuilder(cb, kindIf, "compute/if",
			fmt.Errorf("LowerMatch: nil value"))
	}
	if tagField == "" {
		return errBuilder(cb, kindIf, "compute/if",
			fmt.Errorf("LowerMatch: empty tagField"))
	}
	if len(arms) == 0 && defaultArm == nil {
		return errBuilder(cb, kindIf, "compute/if",
			fmt.Errorf("LowerMatch: must provide at least one arm or a defaultArm"))
	}

	// Right-nested if-chain on Field(value, tagField).
	//
	// Sort tags for canonical IR shape (same tag-arm set → same hash).
	// This mirrors the canonicalization Construct does on field-keys.
	tagOrder := make([]string, 0, len(arms))
	for tag := range arms {
		tagOrder = append(tagOrder, tag)
	}
	sort.Strings(tagOrder)

	tag := cb.Field(value, tagField)

	// Default arm — innermost else. Either the user-provided default,
	// or a compute/error literal flagging the runtime no-match.
	var defaultExpr *Builder
	if defaultArm != nil {
		defaultExpr = defaultArm(value)
		if defaultExpr == nil {
			return errBuilder(cb, kindIf, "compute/if",
				fmt.Errorf("LowerMatch: defaultArm returned nil"))
		}
	} else {
		// No default: emit a Literal compute/error-shaped record. The
		// evaluator will return it as a compute/error (per F10 / v3.19c
		// — the IR layer just builds the value; the eval boundary wraps
		// it as compute/error semantics).
		defaultExpr = cb.Literal(map[string]interface{}{
			"$compute_error": "no_match",
			"code":           "no_match",
			"message":        "LowerMatch: no arm matched tag",
		})
	}

	// Build right-nested if chain: for tags T1, T2, ..., Tn:
	//   if eq(tag, T1) then arm1(value)
	//   else if eq(tag, T2) then arm2(value)
	//   ...
	//   else defaultExpr
	expr := defaultExpr
	// Iterate in reverse so the leftmost tag becomes the outermost if.
	for i := len(tagOrder) - 1; i >= 0; i-- {
		t := tagOrder[i]
		arm := arms[t]
		body := arm(value)
		if body == nil {
			return errBuilder(cb, kindIf, "compute/if",
				fmt.Errorf("LowerMatch: arm %q returned nil body", t))
		}
		cond := cb.Compare("eq", tag, cb.Literal(t))
		expr = cb.If(cond, body, expr)
	}
	return expr
}

// LowerRecord builds a compute/construct expression for a record with
// the given entity type. Each field value may be either:
//
//   - a *Builder — passed through as that field's computed expression
//   - any other Go value — wrapped via cb.Literal at the field site
//
// The IR produced is identical to the equivalent hand-written
// cb.Construct(...); LowerRecord is sugar that eliminates the most
// common authoring rote (writing cb.Literal(...) at every field
// site for record values that are mostly constants with a few
// computed cells).
//
//	// Before (S1 only):
//	expr := cb.Construct("primitive/any", map[string]*Builder{
//	    "name":  cb.Literal("alice"),
//	    "age":   cb.Literal(uint64(30)),
//	    "score": cb.Arithmetic("add", computedX, computedY),
//	})
//
//	// After (with LowerRecord):
//	expr := LowerRecord(cb, "primitive/any", map[string]interface{}{
//	    "name":  "alice",
//	    "age":   uint64(30),
//	    "score": cb.Arithmetic("add", computedX, computedY),
//	})
//
// Field-key canonicalization (length-then-lex sort on CBOR encode) is
// handled by cb.Construct as usual; LowerRecord does not interact with
// that ordering.
func LowerRecord(cb *ComputeBuilder, entityType string, fields map[string]interface{}) *Builder {
	if cb == nil {
		// Bare *Builder we can't even build a useful error against.
		// Return nil; downstream Build will surface a clean error.
		return nil
	}
	if entityType == "" {
		return errBuilder(cb, kindConstruct, "compute/construct",
			fmt.Errorf("LowerRecord: empty entityType"))
	}
	wrapped := make(map[string]*Builder, len(fields))
	for k, v := range fields {
		switch val := v.(type) {
		case *Builder:
			wrapped[k] = val
		case nil:
			return errBuilder(cb, kindConstruct, "compute/construct",
				fmt.Errorf("LowerRecord: field %q has nil value (pass a zero-value of the intended type, or omit the field)", k))
		default:
			wrapped[k] = cb.Literal(val)
		}
	}
	return cb.Construct(entityType, wrapped)
}
