package search

import "testing"

func TestBM25ScoreAll_should_OrderTiesByDocID(t *testing.T) {
	t.Parallel()
	idx := NewInvertedIndex()
	const n = 50
	for id := int32(1); id <= n; id++ {
		idx.AddDocumentSimple(id, []string{"same", "tokens", "here"})
	}
	scorer := NewBM25Scorer(idx)

	for run := 0; run < 20; run++ {
		results := scorer.ScoreAll([]string{"same"})
		if len(results) != n {
			t.Fatalf("got %d results, want %d", len(results), n)
		}
		for i, r := range results {
			if r.DocID != int32(i+1) {
				t.Fatalf("run %d: result %d has DocID %d, want %d (ties must not follow map order)", run, i, r.DocID, i+1)
			}
		}
	}
}
