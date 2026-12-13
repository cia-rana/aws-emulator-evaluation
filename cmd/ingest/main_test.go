package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	ddb = "com.amazonaws.dynamodb#DynamoDB_20120810"
	s3  = "com.amazonaws.s3#AmazonS3"
)

func check(id, outcome string, services ...string) rawUnit {
	return rawUnit{UnitID: id, Kind: "behavioral", Outcome: outcome, Services: services}
}

func wire(id, outcome string, steps []rawStep, services ...string) rawUnit {
	unit := rawUnit{UnitID: id, Kind: "wire", Outcome: outcome, Services: services}
	unit.Detail = rawDetail{Operation: "Op", Steps: steps, TotalSteps: len(steps)}
	if outcome == "fail" {
		unit.Detail.Mismatch = "status"
		unit.Detail.FailedStep = 1
		unit.Detail.Expected = json.RawMessage(`{"status": 200}`)
		unit.Detail.Actual = json.RawMessage(`{"status": 501}`)
	}
	return unit
}

var (
	v1 = []rawUnit{
		check("a", "pass", ddb),
		check("b", "fail", ddb),
		check("c", "pass", ddb, s3),
		check("gone", "pass", s3),
	}
	v2 = []rawUnit{
		check("a", "fail", ddb),
		check("b", "pass", ddb),
		check("c", "pass", ddb, s3),
		check("new", "skipped", s3),
		wire("w", "fail", []rawStep{
			{Key: "setup#1", Operation: "CreateBucket", Outcome: "pass"},
			{Key: "task#2", Operation: "PutObject", Outcome: "mismatch", Mismatch: "status"},
		}, s3),
	}
	v3 = append(append([]rawUnit{}, v2[:4]...), check("gone", "pass", s3))
)

func tag(n int) string       { return "v" + string(rune(48+n)) }
func published(n int) string { return "2026-01-0" + string(rune('0'+n)) + "T01:00:00Z" }

func build(versions ...[]rawUnit) *State {
	state := newState()
	for i, units := range versions {
		ingestScores(state, tag(i+1), published(i+1), &rawScores{SchemaVersion: 1, Units: units})
	}
	return state
}

func eq(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestChangePoints(t *testing.T) {
	state := build(v1, v2, v3)
	eq(t, state.Units["a"].T, []Point{{0, "p"}, {1, "f"}})
	eq(t, state.Units["c"].T, []Point{{0, "p"}})
	eq(t, state.Units["gone"].T, []Point{{0, "p"}, {1, "-"}, {2, "p"}})
	eq(t, state.Units["new"].T, []Point{{1, "s"}})
	eq(t, state.Units["w"].T, []Point{{1, "f"}, {2, "-"}})
}

func TestTotalsAndChanges(t *testing.T) {
	versions, timelines := derive(build(v1, v2, v3))
	var totals [][3]int
	for _, v := range versions {
		totals = append(totals, [3]int{v.P, v.F, v.S})
	}
	eq(t, totals, [][3]int{{3, 1, 0}, {2, 2, 1}, {3, 1, 1}})
	// fixed, regressed, added, removed
	eq(t, versions[0].Ch, [4]int{0, 0, 0, 0})
	eq(t, versions[1].Ch, [4]int{1, 1, 2, 1})
	eq(t, versions[2].Ch, [4]int{0, 0, 1, 1})
	// A check spanning two services counts in both; a service gets a point
	// whenever one of its checks changed, even if the counts stay the same.
	eq(t, timelines[ddb], [][4]int{{0, 2, 1, 0}, {1, 2, 1, 0}})
	eq(t, timelines[s3], [][4]int{{0, 2, 0, 0}, {1, 1, 1, 1}, {2, 2, 0, 1}})
}

func TestDetailFollowsLatest(t *testing.T) {
	state := build(v1, v2)
	detail := state.Units["w"].Detail
	eq(t, detail.Mismatch, "status")
	eq(t, string(detail.Expected), `{"status":200}`)
	eq(t, detail.Steps[1], []string{"task", "PutObject", "m", "status"})
	if state.Units["b"].Detail != nil {
		t.Fatal("a passing check must not keep a failure detail")
	}

	state = build(v1, v2, v3)
	if state.Units["w"].Detail != nil {
		t.Fatal("detail of a removed check must be dropped")
	}
}

func readAll(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestIncrementalEqualsRebuild(t *testing.T) {
	now := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	incremental := filepath.Join(t.TempDir(), "inc")
	if err := saveState(build(v1, v2), incremental, now); err != nil {
		t.Fatal(err)
	}
	state, err := loadState(incremental)
	if err != nil {
		t.Fatal(err)
	}
	ingestScores(state, tag(3), published(3), &rawScores{SchemaVersion: 1, Units: v3})
	if err := saveState(state, incremental, now); err != nil {
		t.Fatal(err)
	}

	full := filepath.Join(t.TempDir(), "full")
	if err := saveState(build(v1, v2, v3), full, now); err != nil {
		t.Fatal(err)
	}
	got, want := readAll(t, incremental), readAll(t, full)
	eq(t, got, want)

	var names []string
	shards := 0
	found := map[string][]string{}
	for name, content := range got {
		if !strings.HasPrefix(name, "search/") {
			names = append(names, name)
			continue
		}
		if name[len("search/")] < '0' || name[len("search/")] > '9' {
			continue // word files; see TestSearchWordFiles
		}
		shards++
		var doc searchDoc
		if err := json.Unmarshal([]byte(content), &doc); err != nil {
			t.Fatal(err)
		}
		for _, unit := range doc.Units {
			found[unit[0]] = unit[1:]
		}
	}
	// The search index names every check of the latest version once, with its
	// services; "w" was removed in v3 and must not be found.
	eq(t, shards, searchShards)
	eq(t, found, map[string][]string{
		"a": {"dynamodb"}, "b": {"dynamodb"}, "c": {"dynamodb", "s3"},
		"gone": {"s3"}, "new": {"s3"},
	})
	sort.Strings(names)
	eq(t, names, []string{"about/dynamodb.json", "about/s3.json", "base/dynamodb.json", "base/s3.json", "card.png", "cards/v1.png", "cards/v2.png", "cards/v3.png", "details/dynamodb.json", "details/s3.json",
		"history/0.json", "index.json", "pairs/v2.json", "pairs/v3.json",
		"services/dynamodb.json", "services/s3.json",
		"summary.json", "svcpairs/v2.json", "svcpairs/v3.json", "tail/dynamodb.json", "tail/s3.json", "versions.json"})

	// index.json carries the totals of the latest version.
	var index indexDoc
	if err := json.Unmarshal([]byte(got["index.json"]), &index); err != nil {
		t.Fatal(err)
	}
	eq(t, [][3]int{{index.Services[0].P, index.Services[0].F, index.Services[0].S},
		{index.Services[1].P, index.Services[1].F, index.Services[1].S}},
		[][3]int{{2, 1, 0}, {2, 0, 1}})
	eq(t, []int{index.Services[0].M, index.Services[1].M}, []int{3, 3})
}

func TestLacksMost(t *testing.T) {
	dir := t.TempDir()
	if lacksMost(dir) {
		t.Error("no index.json is not an old one")
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"services":[{"slug":"a","p":1,"f":0,"s":0}]}`)
	if !lacksMost(dir) {
		t.Error("an index.json without m was not noticed")
	}
	write(`{"services":[{"slug":"a","p":1,"f":0,"s":0,"m":2}]}`)
	if lacksMost(dir) {
		t.Error("an index.json with m was taken for an old one")
	}
}

func TestMostChecks(t *testing.T) {
	// The most of any version, not the latest: checks were removed since.
	eq(t, mostChecks([][4]int{{0, 2, 0, 0}, {1, 4, 1, 1}, {2, 3, 0, 0}}), 6)
	eq(t, mostChecks(nil), 0)
}

func TestHashesTrackContent(t *testing.T) {
	now := time.Now()
	hashes := func(state *State) map[string][2]string {
		dir := t.TempDir()
		if err := saveState(state, dir, now); err != nil {
			t.Fatal(err)
		}
		var summary summaryDoc
		if err := readJSON(filepath.Join(dir, "summary.json"), &summary); err != nil {
			t.Fatal(err)
		}
		out := map[string][2]string{}
		for _, svc := range summary.Services {
			out[svc.Slug] = [2]string{svc.H, svc.DH}
		}
		return out
	}
	before, after := hashes(build(v1, v2)), hashes(build(v1, v2, v3))
	// Nothing about DynamoDB changed in v3, so its files keep their hashes
	// and browsers keep their cached copies.
	eq(t, after["dynamodb"], before["dynamodb"])
	if after["s3"] == before["s3"] {
		t.Fatal("s3 changed in v3, so its hashes must change")
	}
}

func TestSearchWords(t *testing.T) {
	eq(t, searchWords([]string{"kms__s3.Put-Object_v2-a", "s3", "kms"}),
		[]string{"kms", "s3", "put", "object", "v2"})
}

func TestSearchWordFiles(t *testing.T) {
	dir := t.TempDir()
	var entries [][]string
	// "common" is in enough checks to get its own file; "rare7" is not.
	for i := 0; i < searchHeavy; i++ {
		entries = append(entries, []string{"common-rare" + strings.Repeat("x", i%3) + string(rune('0'+i%10)), "s3"})
	}
	if _, _, err := writeSearch(dir, entries); err != nil {
		t.Fatal(err)
	}
	var dict searchDict
	if err := readJSON(filepath.Join(dir, "search", "dict.json"), &dict); err != nil {
		t.Fatal(err)
	}
	if _, ok := dict.Heavy["common"]; !ok {
		t.Fatal("a word in many checks must get its own file")
	}
	if !strings.Contains("\n"+dict.Words+"\n", fmt.Sprintf("\ncommon %d\n", searchHeavy)) {
		t.Fatalf("word list lacks the count of common: %q", dict.Words)
	}
	var heavy searchDoc
	if err := readJSON(filepath.Join(dir, "search", "t-common.json"), &heavy); err != nil {
		t.Fatal(err)
	}
	eq(t, len(heavy.Units), searchHeavy)

	var bucket searchBucketDoc
	name := fmt.Sprintf("b%d.json", searchBucket("rare7"))
	if err := readJSON(filepath.Join(dir, "search", name), &bucket); err != nil {
		t.Fatal(err)
	}
	// The name is "common-rare7" when i%3 == 0 and i%10 == 7.
	want := 0
	for i := 0; i < searchHeavy; i++ {
		if i%3 == 0 && i%10 == 7 {
			want++
		}
	}
	eq(t, len(bucket.Words["rare7"]), want)
	eq(t, bucket.Words["rare7"][0], []string{"common-rare7", "s3"})
	if dict.Buckets[searchBucket("rare7")] == "" {
		t.Fatal("the word list must carry the hash of every bucket")
	}
}

// rebuild turns the first service's entries in history files back into a timeline.
func rebuild(t *testing.T, dir string, names []string, size int) [][4]int {
	t.Helper()
	var out [][4]int
	for n, name := range names {
		var doc historyDoc
		if err := readJSON(filepath.Join(dir, "history", name), &doc); err != nil {
			t.Fatal(err)
		}
		eq(t, doc.From, n*size)
		// The base of a file is where the previous file ended.
		want := [3]int{}
		if len(out) > 0 {
			last := out[len(out)-1]
			want = [3]int{last[1], last[2], last[3]}
		}
		eq(t, doc.Base[0], want)
		at, counts := doc.From, doc.Base[0]
		for _, d := range doc.D[0] {
			at += d[0]
			counts = [3]int{counts[0] + d[1], counts[1] + d[2], counts[2] + d[3]}
			out = append(out, [4]int{at, counts[0], counts[1], counts[2]})
		}
	}
	return out
}

func TestHistoryRebuildsTimelines(t *testing.T) {
	// Versions of one service whose totals change at irregular steps, and a
	// second service that appears later.
	versions := blockSize + 120
	var timeline [][4]int
	for i := 0; i < versions; i++ {
		if i%7 == 0 || i == 49 || i == 50 || i == 99 || i == blockSize-1 || i == blockSize {
			timeline = append(timeline, [4]int{i, 100 + i, 30 - i%5, i % 3})
		}
	}
	late := [][4]int{{60, 5, 0, 0}, {61, 4, 1, 0}}
	timelines := map[string][][4]int{"a": timeline, "z": late}
	order := serviceOrder(map[string]string{"a": "zz-first-seen", "z": "aa-seen-later"}, timelines)
	eq(t, order, []string{"a", "z"}) // by first appearance, not by name

	dir := t.TempDir()
	small, big, err := writeHistory(dir, versions, order, timelines)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(small), (versions+historyChunk-1)/historyChunk)
	eq(t, len(big), 1)

	var names []string
	for n := range small {
		names = append(names, fmt.Sprintf("%d.json", n))
	}
	eq(t, rebuild(t, dir, names, historyChunk), timeline)

	// The block file covers its versions exactly as the small files do.
	var want [][4]int
	for _, point := range timeline {
		if point[0] < blockSize {
			want = append(want, point)
		}
	}
	eq(t, rebuild(t, dir, []string{"b0.json"}, blockSize), want)

	// A service that does not exist yet is left out; later files list it.
	var first, second historyDoc
	if err := readJSON(filepath.Join(dir, "history", "0.json"), &first); err != nil {
		t.Fatal(err)
	}
	if err := readJSON(filepath.Join(dir, "history", "1.json"), &second); err != nil {
		t.Fatal(err)
	}
	eq(t, len(first.Base), 1)
	eq(t, len(second.Base), 2)
	eq(t, second.D[1], [][4]int{{10, 5, 0, 0}, {1, -1, 1, 0}})
}

func TestVersionsAreSplitIntoBlocks(t *testing.T) {
	var versions []versionOut
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < blockSize+3; i++ {
		versions = append(versions, versionOut{
			Version: Version{
				Tag:         fmt.Sprintf("v%d", i),
				PublishedAt: start.Add(time.Duration(i) * time.Hour).Format(time.RFC3339),
				Commit:      fmt.Sprintf("%040d", i),
			},
			P: 1000 + i, F: 50 - i%3, S: i % 2, Ch: [4]int{i, 1, 2, 3},
		})
	}
	dir := t.TempDir()
	files, tail, err := writeVersions(dir, versions)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(files), 1)
	eq(t, tail.From, blockSize)
	eq(t, tail.Tags, []string{"v500", "v501", "v502"})
	// The first value of a column stands as it is; the rest are differences.
	eq(t, tail.At, []int64{start.Add(blockSize * time.Hour).Unix(), 3600, 3600})
	eq(t, tail.P, []int{1500, 1, 1})
	eq(t, tail.F, []int{48, 2, -1})
	eq(t, tail.C[0], "0000000")
	eq(t, tail.Ch[0], []int{500, 501, 502})

	var block versionCols
	if err := readJSON(filepath.Join(dir, "versions", "0.json"), &block); err != nil {
		t.Fatal(err)
	}
	eq(t, block.From, 0)
	eq(t, len(block.Tags), blockSize)
	total := 0
	for _, d := range block.P {
		total += d
	}
	eq(t, total, 1000+blockSize-1)

	// A block does not change when versions are added after it.
	again, _, err := writeVersions(dir, append(versions, versionOut{Version: Version{Tag: "next"}}))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, again, files)
}

func TestSplitServiceGivesTheOriginalBack(t *testing.T) {
	doc := serviceDoc{Slug: "s3", ID: "com.amazonaws.s3#S3", Name: "S3", Units: []unitOut{
		{ID: "before-only", K: "b", S: []string{"s3"}, T: []Point{{0, "p"}, {40, "f"}}},
		{ID: "both", K: "w", S: []string{"s3"}, T: []Point{{3, "f"}, {49, "p"}, {50, "f"}, {57, "p"}}},
		{ID: "new", K: "b", S: []string{"s3", "sqs"}, T: []Point{{50, "p"}, {52, "-"}}},
		{ID: "removed-before", K: "b", S: []string{"s3"}, T: []Point{{0, "p"}, {10, "-"}}},
		{ID: "changes-later", K: "b", S: []string{"s3"}, T: []Point{{0, "p"}, {55, "f"}}},
	}}
	base, tail := splitService(doc, 50)
	eq(t, tail.From, 50)
	var ids []string
	for _, unit := range base.Units {
		ids = append(ids, unit.ID)
		for _, point := range unit.T {
			if point.Idx >= 50 {
				t.Errorf("base holds a point of version %d", point.Idx)
			}
		}
	}
	eq(t, ids, []string{"before-only", "both", "removed-before", "changes-later"})
	eq(t, tail.C, []tailChange{{1, []Point{{50, "f"}, {57, "p"}}}, {3, []Point{{55, "f"}}}})
	eq(t, len(tail.N), 1)

	// What a reader does: append the tail's points, add the new checks.
	merged := map[string][]Point{}
	for _, unit := range base.Units {
		merged[unit.ID] = append([]Point{}, unit.T...)
	}
	for _, change := range tail.C {
		id := base.Units[change.N].ID
		merged[id] = append(merged[id], change.T...)
	}
	for _, unit := range tail.N {
		merged[unit.ID] = unit.T
	}
	eq(t, len(merged), len(doc.Units))
	for _, unit := range doc.Units {
		eq(t, merged[unit.ID], unit.T)
	}

	// Split at the first version, everything is in the tail and the base is empty.
	base, tail = splitService(doc, 0)
	eq(t, len(base.Units), 0)
	eq(t, len(tail.N), len(doc.Units))
	eq(t, base.Slug, "s3")

	// A base does not change while its block lasts: later points only reach the tail.
	later := doc
	later.Units = append([]unitOut{}, doc.Units...)
	later.Units[0].T = append(append([]Point{}, doc.Units[0].T...), Point{80, "p"})
	again, _ := splitService(later, 50)
	first, _ := splitService(doc, 50)
	eq(t, again, first)
}

func TestSitemap(t *testing.T) {
	state := newState()
	state.Versions = []Version{{Tag: "v1", PublishedAt: "2026-12-01T00:00:00Z"}}
	state.Slugs = map[string]string{"com.amazonaws.s3#S3": "s3", "com.amazonaws.dynamodb#D": "dynamodb"}
	path := filepath.Join(t.TempDir(), "sitemap.xml")
	if err := writeSitemap(path, "https://example.github.io/site", state); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			Lastmod string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var locs []string
	for _, u := range doc.URLs {
		locs = append(locs, u.Loc)
		eq(t, u.Lastmod, "2026-12-01T00:00:00Z")
	}
	eq(t, locs, []string{
		"https://example.github.io/site/",
		"https://example.github.io/site/diff.html",
		"https://example.github.io/site/service.html?s=dynamodb",
		"https://example.github.io/site/service.html?s=s3",
	})
	if err := writeSitemap(path, "http://example.com/", state); err == nil {
		t.Fatal("a site URL without https must be refused")
	}
}

func TestTruncate(t *testing.T) {
	state := build(v1, v2, v3)
	truncate(state, 2)
	eq(t, []string{state.Versions[0].Tag, state.Versions[1].Tag}, []string{"v2", "v3"})
	eq(t, state.Units["a"].T, []Point{{0, "f"}})
	eq(t, state.Units["gone"].T, []Point{{1, "p"}})
	eq(t, state.Units["w"].T, []Point{{0, "f"}, {1, "-"}})
	versions, _ := derive(state)
	eq(t, [][3]int{{versions[0].P, versions[0].F, versions[0].S}, {versions[1].P, versions[1].F, versions[1].S}},
		[][3]int{{2, 2, 1}, {3, 1, 1}})
}

func TestSelectNewWaitsForMissingAsset(t *testing.T) {
	state := build(v1)
	now := time.Date(2026, 1, 3, 2, 0, 0, 0, time.UTC)
	releases := []release{
		{Tag: "v1", PublishedAt: "2026-01-01T01:00:00Z", AssetURL: "u"},
		{Tag: "old-no-asset", PublishedAt: "2026-01-02T01:00:00Z"},
		{Tag: "v2", PublishedAt: "2026-01-02T02:00:00Z", AssetURL: "u"},
		{Tag: "fresh-no-asset", PublishedAt: "2026-01-03T01:00:00Z"},
		{Tag: "v3", PublishedAt: "2026-01-03T01:30:00Z", AssetURL: "u"},
	}
	var tags []string
	for _, rel := range selectNew(releases, state, now) {
		tags = append(tags, rel.Tag)
	}
	eq(t, tags, []string{"v2"})
}

func TestSlugsAreSafeUniqueAndStable(t *testing.T) {
	eq(t, slugBase("com.amazonaws.dynamodb#DynamoDB_20120810"), "dynamodb")
	// A hostile id must not be able to escape the data directory.
	eq(t, slugBase("com.amazonaws.../../Etc/Passwd#X"), "etc-passwd")
	eq(t, slugBase("#"), "service")

	state := build([]rawUnit{check("x", "pass", "com.amazonaws.s3#Other"), check("y", "pass", s3)})
	assignSlugs(state)
	eq(t, state.Slugs, map[string]string{s3: "s3", "com.amazonaws.s3#Other": "s3-2"})
	ingestScores(state, tag(2), published(2),
		&rawScores{SchemaVersion: 1, Units: []rawUnit{check("z", "pass", "com.amazonaws.s3#Aaa")}})
	assignSlugs(state)
	eq(t, state.Slugs[s3], "s3")
	eq(t, state.Slugs["com.amazonaws.s3#Other"], "s3-2")
	eq(t, state.Slugs["com.amazonaws.s3#Aaa"], "s3-3")
}

func TestReadScores(t *testing.T) {
	plain := []byte(`{"schemaVersion":1,"commit":"abc","units":[{"unitId":"a","kind":"wire",` +
		`"outcome":"fail","cause":null,"services":["x#Y"],"detail":{"steps":[]}}]}`)
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	writer.Write(plain)
	writer.Close()
	for _, blob := range [][]byte{plain, packed.Bytes()} {
		scores, err := readScores(blob)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, scores.Units[0].UnitID, "a")
	}
	if _, err := readScores([]byte(`{"schemaVersion":1}`)); err == nil {
		t.Fatal("a score file without units must be rejected")
	}
}

func TestClip(t *testing.T) {
	eq(t, string(clip(json.RawMessage(`{ "a": 1 }`))), `{"a":1}`)
	eq(t, clip(json.RawMessage(`null`)), json.RawMessage(nil))
	long := clip(json.RawMessage(`"` + strings.Repeat("あ", 2000) + `"`))
	var decoded map[string]string
	if err := json.Unmarshal(long, &decoded); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(decoded["truncated"])); n != maxDetailValueChars+1 {
		t.Fatalf("truncated to %d runes", n)
	}
}

func TestHTTPGetRefusesOtherHosts(t *testing.T) {
	for _, url := range []string{"http://github.com/x", "https://example.com/x", "file:///etc/passwd"} {
		if _, err := httpGet(url, "", false); err == nil {
			t.Fatalf("%s must be refused", url)
		}
	}
}
