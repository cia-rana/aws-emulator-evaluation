package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// pairSpan is how many versions back a version is compared with in advance.
// It keeps the files small however many versions there are; for a longer
// distance the site counts the changes from the checks themselves.
const pairSpan = 1000

// The columns of a pairsDoc, in the order the site reads them.
const (
	pairFixed = iota
	pairRegressed
	pairAdded
	pairRemoved
	pairOther
	pairKinds
)

// pairsDoc says how many checks changed, and how, between one version and
// each version before it. D has a column per kind of change; its first entry
// is for the version just before, the next for the one before that, and so
// on, each given as the difference from the entry before it.
//
// Counting back from the version itself makes the file final: neither later
// releases nor dropping the oldest versions changes what it says.
type pairsDoc struct {
	D [pairKinds][]int `json:"d"`
}

// changeKind must stay in step with App.classify in site/assets/common.js.
// It returns -1 for no change.
func changeKind(before, after string) int {
	switch {
	case before == after:
		return -1
	case before == absent:
		return pairAdded
	case after == absent:
		return pairRemoved
	case before == "f" && after == "p":
		return pairFixed
	case before == "p" && after == "f":
		return pairRegressed
	}
	return pairOther
}

// pairsUpTo compares version to with the versions before it.
func pairsUpTo(units map[string]*Unit, to int) pairsDoc {
	// For each kind, where runs of versions with such a change start and end.
	var edges [pairKinds][]int
	for kind := range edges {
		edges[kind] = make([]int, to+1)
	}
	for _, unit := range units {
		after := absent
		for _, point := range unit.T {
			if point.Idx > to {
				break
			}
			after = point.Code
		}
		mark := func(before string, start, end int) {
			if kind := changeKind(before, after); kind >= 0 && start < end {
				edges[kind][start]++
				edges[kind][end]--
			}
		}
		before, start := absent, 0
		for _, point := range unit.T {
			if point.Idx > to {
				break
			}
			mark(before, start, point.Idx)
			before, start = point.Code, point.Idx
		}
		mark(before, start, to)
	}

	span := min(to, pairSpan)
	var doc pairsDoc
	for kind := range edges {
		counts := make([]int, to)
		running := 0
		for from := range counts {
			running += edges[kind][from]
			counts[from] = running
		}
		doc.D[kind] = make([]int, span)
		prev := 0
		for i := range doc.D[kind] {
			count := counts[to-1-i]
			doc.D[kind][i] = count - prev
			prev = count
		}
	}
	return doc
}

// Tags come from another repository and name files here.
var fileSafeTag = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// writePairs writes a file for every version but the first. A file that is
// there already is final and left alone, so a release costs one comparison.
func writePairs(dataDir string, state *State) error {
	dir := filepath.Join(dataDir, "pairs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	wanted := map[string]bool{}
	for to, version := range state.Versions {
		if to == 0 || !fileSafeTag.MatchString(version.Tag) {
			continue
		}
		name := version.Tag + ".json"
		wanted[name] = true
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if _, err := writeJSON(path, pairsUpTo(state.Units, to)); err != nil {
			return err
		}
	}
	return removeStale(dir, wanted)
}
