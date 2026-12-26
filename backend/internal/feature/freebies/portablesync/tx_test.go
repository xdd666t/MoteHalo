package portablesync

import "testing"

func TestDiffTSMapMergeAndReplace(t *testing.T) {
	loc := map[string]int64{"a": 100, "b": 200, "c": 300}
	in := map[string]int64{"a": 150, "b": 200, "d": 400}

	a, u, k, r := DiffTSMap(loc, in, false)
	if a != 1 || u != 1 || k != 2 || r != 0 {
		t.Fatalf("merge mismatch: a=%d u=%d k=%d r=%d", a, u, k, r)
	}
	a, u, k, r = DiffTSMap(loc, in, true)
	if a != 1 || u != 2 || k != 0 || r != 1 {
		t.Fatalf("replace mismatch: a=%d u=%d k=%d r=%d", a, u, k, r)
	}
}
