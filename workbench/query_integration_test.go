package workbench

import (
	"testing"

	"go.entitychurch.org/entity-core-go/core/types"

	"entity-workbench-go/entitysdk"
)

// TestQueryIntegration_RealPeer tests query through a peer assembled the
// way the application assembles one.
//
// ⚠ **"Real peer" used to mean `peer.New` plus a hand-wired query
// maintainer**, which is not the peer any binary here builds: it carries
// no peer-owner self-capability. See `query_model_test.go::testQueryModel`
// for what that cost once core-go deleted the default self-grant — eight
// green-to-red tests that all read as a broken index while the product
// road was fine.
func TestQueryIntegration_RealPeer(t *testing.T) {
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	defer ap.Close()

	ex := ap.Executor()
	st := ap.Store()

	// Seeded through the L1 store, which routes through the notifying
	// index, so the query extension's sync hook sees each write.
	if _, err := st.Put("test/alpha", "doc/paper", map[string]string{"title": "Alpha"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := st.Put("test/beta", "doc/paper", map[string]string{"title": "Beta"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := st.Put("other/gamma", "test/config", map[string]string{"key": "val"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Query by type
	result, err := ex.Query(types.QueryExpressionData{TypeFilter: "doc/paper"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(result.Matches) != 2 {
		t.Fatalf("got %d matches, want 2", len(result.Matches))
	}

	// Query by type + path prefix
	result, err = ex.Query(types.QueryExpressionData{TypeFilter: "*", PathPrefix: "test/"})
	if err != nil {
		t.Fatalf("query path prefix: %v", err)
	}
	if len(result.Matches) != 2 {
		t.Fatalf("got %d matches for test/ prefix, want 2", len(result.Matches))
	}

	// Query count
	count, err := ex.QueryCount(types.QueryExpressionData{TypeFilter: "doc/paper"})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}

	// QueryModel on the same peer
	m := NewQueryModel(NewPeerContext(ex, st))
	m.TypeFilter = "doc/paper"
	m.Execute()
	if m.LastError != "" {
		t.Fatalf("model query error: %s", m.LastError)
	}
	if len(m.Matches) != 2 {
		t.Fatalf("model got %d matches, want 2", len(m.Matches))
	}
}
