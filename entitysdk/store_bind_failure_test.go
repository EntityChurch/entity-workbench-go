package entitysdk

import (
	"errors"
	"testing"

	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/store"
)

// failingBindIndex is a LocationIndex whose binding write always fails, the
// way a full disk or a SQLITE_BUSY past the busy_timeout fails. Everything
// else is the memory index's behaviour.
type failingBindIndex struct {
	*store.MemoryLocationIndex
	err error
}

func (f *failingBindIndex) Set(path string, h hash.Hash) error { return f.err }

// TestStorePut_BindFailureIsReportedToTheCaller is the falsifier for the
// store contract's rule 2 at this seat: a write the storage refused leaves
// nothing applied AND says so. core-go's LocationIndex.Set has an error
// channel — unlike entity-core-rust's, which returns () — so a bind failure
// is reportable here, and whether it is reported is ours alone.
//
// Read with entity-system-architecture's ANALYSIS-2026-11-17-c §2: a Store
// or Bind failure means the write did not land, and the answer is a refusal.
// A `nil` here is this seat answering "saved" for a write that is not in the
// tree.
func TestStorePut_BindFailureIsReportedToTheCaller(t *testing.T) {
	bindErr := errors.New("disk full")
	cs := store.NewMemoryContentStore()
	li := &failingBindIndex{MemoryLocationIndex: store.NewMemoryLocationIndex(), err: bindErr}
	s := NewStore(cs, li)

	h, err := s.Put("docs/note.md", "doc/markdown-file", map[string]interface{}{"title": "n"})
	if err == nil {
		t.Fatalf("Store.Put returned (%s, nil) for a write whose binding failed with %v: "+
			"the caller is told the write succeeded and the path is unbound", h, bindErr)
	}

	// And the refusal must be true: nothing bound at the path.
	if _, ok := s.Get("docs/note.md"); ok {
		t.Fatalf("Store.Get found a binding at a path whose bind was refused")
	}
}
