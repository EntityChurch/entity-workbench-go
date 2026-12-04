package workbench

import (
	"errors"
	"testing"

	"go.entitychurch.org/entity-core-go/core/handler"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
)

// armedBindFailure is a LocationIndex whose binding write fails once armed,
// the way a disk fills up between opening a document and saving it. Before
// arming it is the memory index, so a fixture can be seeded through the same
// surface the product uses.
type armedBindFailure struct {
	*store.MemoryLocationIndex
	armed bool
	err   error
}

func (f *armedBindFailure) Set(path string, h hash.Hash) error {
	if f.armed {
		return f.err
	}
	return f.MemoryLocationIndex.Set(path, h)
}

// TestMarkdownSave_BindFailureReachesThePerson is the surface half of the
// store contract at this seat: a document write the storage refused must not
// reach a person as "saved".
//
// The chain under test is the one a person drives with Ctrl-S:
//
//	console/markdown_view.go  →  MarkdownViewModel.Save()  →  Store.Put
//
// and `console/markdown_view.go` prints "markdown saved: <path>" on a nil
// return. So a nil here IS the lie, one call away from a person's eyes.
//
// Read with entity-system-architecture's ANALYSIS-2026-11-17-c §2: a Bind
// failure means the write did not land, and the answer is a refusal.
func TestMarkdownSave_BindFailureReachesThePerson(t *testing.T) {
	bindErr := errors.New("disk full")
	cs := store.NewMemoryContentStore()
	li := &armedBindFailure{MemoryLocationIndex: store.NewMemoryLocationIndex(), err: bindErr}
	ex := NewExecutor(handler.NewRegistry(), cs, li, "test-peer")
	pc := NewPeerContext(ex, NewStore(cs, li))

	seedMarkdown(t, pc, "docs/note.md", "note", "the body as it was")

	m := NewMarkdownViewModel(pc)
	m.Load("docs/note.md")
	m.EnterEdit()
	m.UpdateContent("the body a person just typed")

	li.armed = true
	if err := m.Save(); err == nil {
		t.Fatalf("MarkdownViewModel.Save() returned nil for a document whose binding failed "+
			"with %v: the console then prints \"markdown saved\" for a document that is not "+
			"in the tree", bindErr)
	}
}
