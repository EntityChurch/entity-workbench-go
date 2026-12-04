package entitysdk

import (
	"fmt"
	"path/filepath"
	"testing"

	"go.entitychurch.org/entity-core-go/core/store"
)

// TestSqliteStore_ReadYourWritesAcrossThePools measures the composition
// text's §4.1 promise on the one substrate in the cohort whose store reads
// and writes go through DIFFERENT connection pools.
//
// SYSTEM-COMPOSITION §4.1: "When the outermost tree_put returns, all
// synchronous consumers … have completed. The caller can immediately read
// the settled state." core §6.10: "readers observe either the pre-write or
// post-write binding, never a partial state."
//
// core-go's file-backed SqliteStore runs a serialized write pool and a
// separate `mode=ro` read pool over WAL (`core/store/sqlite.go`,
// buildSqliteReadDSN). Writes land on one, reads on the other. core-go's
// own Remove and CAS failure paths deliberately re-read through the WRITE
// pool "so the follow-up lookup reflects the committed result of the
// just-attempted write, not a (possibly older) snapshot from the read
// pool" — which states the hazard without measuring whether an ordinary
// Get is exposed to it.
//
// This is the measurement. Read-your-writes on the ordinary path, through
// the pool a reader actually uses.
func TestSqliteStore_ReadYourWritesAcrossThePools(t *testing.T) {
	dir := t.TempDir()
	ss, err := store.NewSqliteStore(filepath.Join(dir, "store.db"))
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer ss.Close()

	cs := ss.ContentStore()
	li := ss.LocationIndex()
	s := NewStore(cs, li)

	const n = 500
	for i := 0; i < n; i++ {
		path := fmt.Sprintf("/p/docs/note-%d", i)
		h, err := s.Put(path, "doc/markdown-file", map[string]interface{}{
			"title": fmt.Sprintf("note %d", i),
		})
		if err != nil {
			t.Fatalf("put %d: %v", i, err)
		}
		// The read immediately after the write, on the read pool.
		got, ok := li.Get(path)
		if !ok {
			t.Fatalf("iteration %d: the binding just written at %s is absent from the "+
				"read pool — §4.1's \"can immediately read the settled state\" does not "+
				"hold across core-go's split pools", i, path)
		}
		if got != h {
			t.Fatalf("iteration %d: read pool holds %s at %s, write pool wrote %s", i, got, path, h)
		}
		ent, ok := cs.Get(h)
		if !ok {
			t.Fatalf("iteration %d: the entity just stored under %s is absent from the "+
				"read pool", i, h)
		}
		if ent.Type != "doc/markdown-file" {
			t.Fatalf("iteration %d: read back type %q", i, ent.Type)
		}
	}
}
