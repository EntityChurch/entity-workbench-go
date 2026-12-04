package entitysdk_test

import (
	"fmt"

	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/types"
)

// refusal_text_ext_test.go — `refusalOfEntity` for the EXTERNAL test
// package. Its sibling `refusal_text_test.go` holds the response form for
// the internal one; the two live apart only because the suites do, and
// the reason either exists is written there: *a status is not a diagnosis,
// and the kernel wrote one.*

// refusalOfEntity renders a bare entity's refusal — a delivery payload, a
// continuation result, anything that arrived wrapped rather than as a
// response. A non-error entity is reported by its type, because *the
// handler answered something else* is itself what a reader needs told.
func refusalOfEntity(ent entity.Entity) string {
	if ent.Type != types.TypeError {
		return "type=" + ent.Type
	}
	data, err := types.ErrorDataFromEntity(ent)
	if err != nil {
		return "type=" + ent.Type + " <did not decode>"
	}
	return fmt.Sprintf("%s: %s", data.Code, data.Message)
}
