package entitysdk

import (
	"fmt"

	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/types"
)

// refusal_text_test.go — one helper, and it exists because of a standing
// complaint in `docs/agents/memory/TESTING-AND-SWEEPS.md`: *a convergence
// test that cannot say why the hop refused sends every session back to
// reading kernel source.*
//
// Two of this suite's three long-standing failures reported a bare status
// and nothing else — `subscribe: status=500 err=<nil>` and `delivery wraps
// unexpected type: system/protocol/error`. Both had a `system/protocol/error`
// entity **in hand**, carrying the code and the sentence that names the
// cause, and threw it away. A status is not a diagnosis; the kernel wrote
// one and the harness declined to read it.
//
// ⇒ Any assertion on a status or on a wrapped entity type should render
// through this, so the failure line is the finding rather than the start of
// an investigation.

// refusalOf renders a handler.Response's refusal as `status code: message`,
// decoding a `system/protocol/error` result when the response carries one.
// A non-error result is reported by its type, because *the handler answered
// something else* is itself the thing a reader needs told.
func refusalOf(resp *handler.Response) string {
	if resp == nil {
		return "<nil response>"
	}
	if resp.Result.Type == types.TypeError {
		if data, err := types.ErrorDataFromEntity(resp.Result); err == nil {
			return fmt.Sprintf("%d %s: %s", resp.Status, data.Code, data.Message)
		}
		return fmt.Sprintf("%d <error entity did not decode>", resp.Status)
	}
	return fmt.Sprintf("%d result=%s", resp.Status, resp.Result.Type)
}
