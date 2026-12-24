package entitysdk

import (
	"fmt"

	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/types"
)

// Query executes a find operation against the system/query handler.
// Returns matching entities filtered by the expression criteria.
//
// The query handler wraps its result in a system/envelope (root =
// QueryResultData, included = domain entities when requested). We
// decode the envelope and return the root; included domain entities
// are dropped for now — surface them if a caller needs IncludeEntities.
func (ex *Executor) Query(expr types.QueryExpressionData) (types.QueryResultData, error) {
	return ex.QueryAt("", expr)
}

// QueryAt is [Executor.Query] against a named peer. An empty peerID is
// the local peer, so `Query` is `QueryAt("")`.
//
// ⚠ **A query carries a path prefix, and the prefix does not route it.**
// `system/query` runs wherever it is dispatched, so a find over
// `/{R}/some/prefix` dispatched locally searches OUR tree for paths
// under R's namespace and truthfully reports none. The caller that
// means "ask R" has to say so here. browser-rust measured the
// consequence (`-13-i` §3): `count /{R}/` answered `0` while `ls` of the
// same peer listed three entries, and a `0` for a prefix this peer does
// not own reads as *R is empty*.
func (ex *Executor) QueryAt(peerID string, expr types.QueryExpressionData) (types.QueryResultData, error) {
	paramEnt, err := expr.ToEntity()
	if err != nil {
		return types.QueryResultData{}, WrapError(400, "encode_failed", "query encode", err)
	}

	resp, err := ex.ExecuteWithParams(queryHandlerAt(peerID), "find", paramEnt)
	if err != nil {
		return types.QueryResultData{}, err
	}

	if resp.Type != "system/envelope" {
		return types.QueryResultData{}, NewError(500, "unexpected_result_type",
			"query find: expected system/envelope, got "+resp.Type)
	}
	var env entity.Envelope
	if err := ecf.Decode(resp.Data, &env); err != nil {
		return types.QueryResultData{}, WrapError(500, "decode_failed",
			"query envelope decode", err)
	}
	result, err := types.QueryResultDataFromEntity(env.Root)
	if err != nil {
		return types.QueryResultData{}, WrapError(500, "decode_failed", "query decode", err)
	}

	if ex.log != nil {
		ex.log.Verbosef("query find → %d matches (%d total)", len(result.Matches), result.Total)
	}
	return result, nil
}

// QueryCount executes a count operation against the system/query handler.
// Returns the number of matching entities.
func (ex *Executor) QueryCount(expr types.QueryExpressionData) (uint64, error) {
	return ex.QueryCountAt("", expr)
}

// QueryCountAt is [Executor.QueryCount] against a named peer. An empty
// peerID is the local peer. See [Executor.QueryAt] on why the
// expression's prefix does not route the call.
func (ex *Executor) QueryCountAt(peerID string, expr types.QueryExpressionData) (uint64, error) {
	paramEnt, err := expr.ToEntity()
	if err != nil {
		return 0, WrapError(400, "encode_failed", "query encode", err)
	}

	resp, err := ex.ExecuteWithParams(queryHandlerAt(peerID), "count", paramEnt)
	if err != nil {
		return 0, err
	}

	// Count returns a primitive/uint — decode from the result entity data
	var count uint64
	if err := decodeEntityField(resp.Data, &count); err != nil {
		return 0, WrapError(500, "decode_failed", "query count decode", err)
	}

	if ex.log != nil {
		ex.log.Verbosef("query count → %d", count)
	}
	return count, nil
}

// queryHandlerAt is the dispatch pattern for system/query at peerID: a
// bare pattern for the local peer, the `entity://` form for a named one
// (the same qualification `shellcmd.Exec` does, so local and remote
// route uniformly).
func queryHandlerAt(peerID string) string {
	if peerID == "" {
		return "system/query"
	}
	return "entity://" + peerID + "/system/query"
}

// decodeEntityField decodes a single CBOR value from entity data.
func decodeEntityField(data []byte, v interface{}) error {
	if len(data) == 0 {
		return fmt.Errorf("empty data")
	}
	return ecf.Decode(data, v)
}
