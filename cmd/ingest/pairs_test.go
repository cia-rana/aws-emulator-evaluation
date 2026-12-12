package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func codeAt(unit *Unit, idx int) string {
	code := absent
	for _, point := range unit.T {
		if point.Idx <= idx {
			code = point.Code
		}
	}
	return code
}

// Every pair must give what comparing the checks one by one gives.
func checkPairs(t *testing.T, state *State, to int, doc pairsDoc) {
	t.Helper()
	var got [pairKinds]int
	for back := 1; back <= to; back++ {
		var want [pairKinds]int
		for _, unit := range state.Units {
			if kind := changeKind(codeAt(unit, to-back), codeAt(unit, to)); kind >= 0 {
				want[kind]++
			}
		}
		for kind := range got {
			got[kind] += doc.D[kind][back-1]
		}
		if got != want {
			t.Errorf("version %d against %d: got %v, want %v", to, to-back, got, want)
		}
	}
}

func pairState() *State {
	return build(
		[]rawUnit{check("flips", "fail", "a"), check("breaks", "pass", "a"), check("goes", "pass", "b")},
		[]rawUnit{check("flips", "pass", "a"), check("breaks", "pass", "a"), check("new", "fail", "b")},
		[]rawUnit{check("flips", "fail", "a"), check("breaks", "skipped", "a"), check("new", "pass", "b")},
		[]rawUnit{check("flips", "pass", "a"), check("breaks", "fail", "a"), check("goes", "fail", "b")},
	)
}

func TestPairsCountEveryComparison(t *testing.T) {
	state := pairState()
	for to := 1; to < len(state.Versions); to++ {
		checkPairs(t, state, to, pairsUpTo(state.Units, to))
	}
}

func TestPairFilesAreFinal(t *testing.T) {
	dir := t.TempDir()
	state := pairState()
	if err := saveState(state, dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	newest := filepath.Join(dir, "pairs", state.Versions[3].Tag+".json")
	before, err := os.ReadFile(newest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pairs", state.Versions[0].Tag+".json")); err == nil {
		t.Error("the first version has nothing to be compared with, but has a file")
	}

	// Dropping the oldest versions leaves the entries for the others as they were.
	truncate(state, 3)
	var doc pairsDoc
	if err := readJSON(newest, &doc); err != nil {
		t.Fatal(err)
	}
	checkPairs(t, state, 2, doc)
	if err := saveState(state, dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(newest)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, string(after), string(before))
	files, _ := os.ReadDir(filepath.Join(dir, "pairs"))
	eq(t, len(files), 2)
}

func TestPairsSkipUnsafeTags(t *testing.T) {
	state := pairState()
	state.Versions[2].Tag = "../outside"
	dir := filepath.Join(t.TempDir(), "data")
	if err := writePairs(dir, state); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(filepath.Join(dir, "pairs"))
	eq(t, len(files), 2)
	if _, err := os.Stat(filepath.Join(dir, "outside.json")); err == nil {
		t.Error("a tag wrote outside its directory")
	}
}
