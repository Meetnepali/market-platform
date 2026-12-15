package ingest

import "testing"

func TestChunk(t *testing.T) {
	toks := make([]uint32, 1203)
	for i := range toks {
		toks[i] = uint32(i)
	}
	got := Chunk(toks, 500)
	if len(got) != 3 || len(got[0]) != 500 || len(got[1]) != 500 || len(got[2]) != 203 {
		t.Fatalf("sizes: %d batches", len(got))
	}
	// Nothing lost, nothing duplicated, order kept.
	n := uint32(0)
	for _, b := range got {
		for _, v := range b {
			if v != n {
				t.Fatalf("token %d out of place (want %d)", v, n)
			}
			n++
		}
	}
	if len(Chunk(nil, 500)) != 0 || len(Chunk(toks, 0)) != 0 {
		t.Error("empty input or size 0 must yield no batches")
	}
	if got := Chunk(toks[:500], 500); len(got) != 1 {
		t.Errorf("exact multiple: %d batches", len(got))
	}
}
