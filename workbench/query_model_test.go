package workbench

import (
	"testing"

	"go.entitychurch.org/entity-core-go/core/store"

	"entity-workbench-go/entitysdk"
)

func testQueryModel(t *testing.T) (*QueryModel, store.ContentStore, store.LocationIndex) {
	t.Helper()

	// ⚠ **This used to hand-build the peer** — `peer.New` + a
	// `query.NewIndexMaintainer` + `NewExecutor(...)` — with the comment
	// *"use a real peer so namespaced paths, query handler and sync hooks
	// all work the same as in the actual application."* The intent was
	// right and the construction diverged from the application in the one
	// way that mattered: `entitysdk.CreatePeer` mints a **peer-owner
	// self-capability** and stamps it on every dispatch
	// (`app.go::mintOwnerSelfCap`), and a hand-built executor carries
	// none.
	//
	// ⛔ That was invisible until core-go deleted the default self-grant
	// (`4467dab5`) and made an absent principal DENY (`4414afcd`). Then
	// `system/query:find` answered **200 with an empty match set** — not a
	// 403 — so eight tests here reported *"got 0 matches, want 2"* and
	// read exactly like a broken index. The product road was fine
	// throughout; the harness was testing a peer this application never
	// builds.
	//
	// ⇒ Build the peer the way the application builds it. The query
	// maintainer, its sync hook and the handler are all wired by
	// `CreatePeer`.
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{})
	if err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	st := ap.Store()
	pc := NewPeerContext(ap.Executor(), st)

	// Seeded through the L1 store, which routes through the notifying
	// index, so the query extension's sync hook sees each write.
	for _, seed := range []struct {
		path, typ, key, val string
	}{
		{"test/alpha", "doc/paper", "title", "Alpha"},
		{"test/beta", "doc/paper", "title", "Beta"},
		{"other/gamma", "test/config", "key", "val"},
	} {
		if _, err := st.Put(seed.path, seed.typ, map[string]string{seed.key: seed.val}); err != nil {
			t.Fatalf("seed %s: %v", seed.path, err)
		}
	}

	m := NewQueryModel(pc)
	return m, ap.RawContentStore(), ap.RawLocationIndex()
}

func TestQueryModel_EmptyQuery_ReturnsAll(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.Execute()
	if m.LastError != "" {
		t.Fatalf("query error: %s", m.LastError)
	}
	// Real peer has system entities (types, handlers, grants) plus our 3 test entities
	if len(m.Matches) < 3 {
		t.Fatalf("got %d matches, want at least 3", len(m.Matches))
	}
}

func TestQueryModel_TypeFilter(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.TypeFilter = "doc/paper"
	m.Execute()

	if m.LastError != "" {
		t.Fatalf("query error: %s", m.LastError)
	}
	if len(m.Matches) != 2 {
		t.Fatalf("got %d matches, want 2", len(m.Matches))
	}
	// Results should be the two doc/paper entities
	for _, match := range m.Matches {
		if match.Type != "doc/paper" {
			t.Errorf("match type = %q, want doc/paper", match.Type)
		}
	}
}

func TestQueryModel_TypeAndPathPrefix(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.TypeFilter = "*"
	m.PathPrefix = "test/"
	m.Execute()

	if m.LastError != "" {
		t.Fatalf("query error: %s", m.LastError)
	}
	if len(m.Matches) != 2 {
		t.Fatalf("got %d matches, want 2 (test/alpha and test/beta)", len(m.Matches))
	}
}

func TestQueryModel_PathPrefixOnly(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.PathPrefix = "test/"
	m.Execute()

	if m.LastError != "" {
		t.Fatalf("query error: %s", m.LastError)
	}
	if len(m.Matches) != 2 {
		t.Fatalf("got %d matches, want 2", len(m.Matches))
	}
}

func TestQueryModel_NoMatches(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.TypeFilter = "nonexistent/type"
	m.Execute()

	if m.LastError != "" {
		t.Fatalf("query error: %s", m.LastError)
	}
	if len(m.Matches) != 0 {
		t.Fatalf("got %d matches, want 0", len(m.Matches))
	}
	if m.StatusLine() != "no matches" {
		t.Errorf("status = %q", m.StatusLine())
	}
}

func TestQueryModel_Selection(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.TypeFilter = "doc/paper"
	m.Execute()

	if m.Selected != 0 {
		t.Errorf("initial selection = %d, want 0", m.Selected)
	}

	m.SelectNext()
	if m.Selected != 1 {
		t.Errorf("after next: selection = %d, want 1", m.Selected)
	}

	m.SelectNext() // at end, should not go past
	if m.Selected != 1 {
		t.Errorf("past end: selection = %d, want 1", m.Selected)
	}

	m.SelectPrev()
	if m.Selected != 0 {
		t.Errorf("after prev: selection = %d, want 0", m.Selected)
	}

	match := m.SelectedMatch()
	if match == nil {
		t.Fatal("expected non-nil match")
	}
	if match.Type != "doc/paper" {
		t.Errorf("selected match type = %q", match.Type)
	}
}

func TestQueryModel_PublishSelection(t *testing.T) {
	m, _, _ := testQueryModel(t)

	m.TypeFilter = "doc/paper"
	m.Execute()

	state := NewWorkspaceState(m.PeerCtx().Store())
	m.BindSelection(state, 0)
	m.PublishSelection()

	if sel, ok := state.ReadSelection(0); !ok || sel.Path == "" {
		t.Error("expected selection to be published")
	}
}

func TestQueryModel_StatusLine(t *testing.T) {
	m, _, _ := testQueryModel(t)

	// Before execute
	if s := m.StatusLine(); s != "Enter to query (type/path filters optional)" {
		t.Errorf("initial status = %q", s)
	}

	// After execute
	m.TypeFilter = "doc/paper"
	m.Execute()
	if s := m.StatusLine(); s != "2 matches" {
		t.Errorf("after execute status = %q", s)
	}
}
