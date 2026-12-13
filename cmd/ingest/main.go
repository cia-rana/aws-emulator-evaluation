// Command ingest turns aws-emulator release score files into a compact,
// change-point data set for the static site.
//
// Each release of the emulator ships a scores.json.gz asset (about 24 MB when
// unpacked). Publishing those as they are would exceed the GitHub Pages size
// limits within weeks, so for every check only the versions at which its
// outcome changed are stored:
//
//	data/versions.json          the newest releases, oldest first, with totals, and
//	                            the hashes of data/versions/<n>.json, which hold
//	                            the earlier ones in blocks that never change
//	data/index.json             per-service totals of the latest version
//	data/summary.json           per-service pass/fail/skipped change points
//	data/services/<slug>.json   per-service checks with outcome change points
//	data/details/<slug>.json    failure details and per-operation step counts
//	data/steps/<slug>.json      which steps of which checks call each operation
//	data/base/<slug>.json       the service's checks up to the last complete
//	                            serviceBlock versions; changes once per block
//	data/tail/<slug>.json       what changed since; small, changes with releases
//	data/history/<n>.json       per-service totals of historyChunk versions each
//	data/history/b<n>.json      the same for blockSize versions, once complete
//	data/pairs/<tag>.json       how many checks changed, and how, since each
//	                            earlier version
//	data/svcpairs/<tag>.json    the same per service, fixed and regressed only,
//	                            for the latest versions
//	data/card.png               the picture shown with a link to the site
//	data/cards/<tag>.png        the same for each of the latest versions
//	data/search/                names of all current checks, for the site search:
//	                            a word list (dict.json), the checks containing
//	                            each word (t-<word>.json, b<n>.json), and the
//	                            complete list (<n>.json) as a fallback
//
// Only the standard library is used.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	sourceRepo = "aws/aws-emulator"
	assetName  = "scores.json.gz"
	dataSchema = 3

	// GitHub Pages limits: published site <= 1 GB, single file <= 100 MB.
	siteWarnBytes = 500 << 20
	siteFailBytes = 900 << 20
	fileFailBytes = 90 << 20

	// Release assets come from a repository this project does not control.
	maxDownloadBytes = 256 << 20
	maxUnpackedBytes = 512 << 20

	// A release whose score asset is not attached yet is waited for this long
	// before it is given up on, so that a slow upload is not skipped for good.
	assetGrace = 6 * time.Hour

	// The search index is split so that a release which adds checks to a few
	// services only changes a few of the files a browser has already stored.
	searchShards = 16
	// Versions per history file. A full file never changes again, so readers
	// keep it; only the newest one is fetched anew after a release.
	historyChunk = 50
	// Versions per block of a service's checks: a service is sent as a base,
	// which changes only when a block completes, and a tail of what changed
	// since, so that a release costs a reader the tail and not the whole file.
	serviceBlock = 50
	// Versions per block: the unit in which the list of versions and the
	// long-range history are stored once that many versions are complete.
	// It must be a multiple of historyChunk.
	blockSize = 500
	// Words found in at least this many checks get a file of their own; the
	// rest share searchBuckets files, chosen by a hash of the word.
	searchHeavy   = 150
	searchBuckets = 512

	maxDetailSteps      = 60
	maxDetailValueChars = 600

	absent = "-"
)

var allowedURLPrefixes = []string{"https://api.github.com/", "https://github.com/", "https://raw.githubusercontent.com/", "https://codeload.github.com/"}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// ---------------------------------------------------------------- model

// Point is one change of a check's outcome: from version Idx on, it is Code.
type Point struct {
	Idx  int
	Code string
}

func (p Point) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{p.Idx, p.Code})
}

func (p *Point) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != 2 {
		return fmt.Errorf("change point has %d elements, want 2", len(raw))
	}
	if err := json.Unmarshal(raw[0], &p.Idx); err != nil {
		return err
	}
	return json.Unmarshal(raw[1], &p.Code)
}

// StepRow says which steps of one check call an operation: the check, its
// number of steps, and the 1-based numbers of the passing and failing ones.
type StepRow struct {
	Unit  string
	Total int
	Pass  []int
	Fail  []int
}

func (r StepRow) MarshalJSON() ([]byte, error) {
	pass, fail := r.Pass, r.Fail
	if pass == nil {
		pass = []int{}
	}
	if fail == nil {
		fail = []int{}
	}
	return json.Marshal([]any{r.Unit, r.Total, pass, fail})
}

func (r *StepRow) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != 4 {
		return fmt.Errorf("step row has %d elements, want 4", len(raw))
	}
	for i, into := range []any{&r.Unit, &r.Total, &r.Pass, &r.Fail} {
		if err := json.Unmarshal(raw[i], into); err != nil {
			return err
		}
	}
	return nil
}

// stepsDoc lists, per operation, the checks whose steps call it.
type stepsDoc struct {
	Ops map[string][]StepRow `json:"ops"`
}

// OpCount is the number of passing and failing test steps of one operation.
type OpCount struct {
	Name string
	Pass int
	Fail int
}

func (o OpCount) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{o.Name, o.Pass, o.Fail})
}

func (o *OpCount) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != 3 {
		return fmt.Errorf("operation count has %d elements, want 3", len(raw))
	}
	if err := json.Unmarshal(raw[0], &o.Name); err != nil {
		return err
	}
	if err := json.Unmarshal(raw[1], &o.Pass); err != nil {
		return err
	}
	return json.Unmarshal(raw[2], &o.Fail)
}

// Detail is what a reader needs to understand a failure, and no more.
type Detail struct {
	Cause      string          `json:"cause,omitempty"`
	Op         string          `json:"op,omitempty"`
	Mismatch   string          `json:"mm,omitempty"`
	FailedStep int             `json:"fs,omitempty"`
	TotalSteps int             `json:"ts,omitempty"`
	Expected   json.RawMessage `json:"exp,omitempty"`
	Actual     json.RawMessage `json:"act,omitempty"`
	// Steps rows are [phase, operation, outcome code, mismatch (optional)].
	Steps [][]string `json:"steps,omitempty"`
}

func (d *Detail) empty() bool {
	return d.Cause == "" && d.Op == "" && d.Mismatch == "" && d.FailedStep == 0 &&
		d.TotalSteps == 0 && d.Expected == nil && d.Actual == nil && len(d.Steps) == 0
}

// Unit is one check, with its outcome history.
type Unit struct {
	Kind     string   // "w" (wire) or "b" (behavioral)
	Services []string // service ids
	T        []Point
	Detail   *Detail // for the latest version, when it did not pass
	Path     string  // the check's file in the evaluation suite at State.Suite
	About    *About  // what the suite says the check does, at State.Suite
}

func (u *Unit) lastCode() string {
	if len(u.T) == 0 {
		return absent
	}
	return u.T[len(u.T)-1].Code
}

// Version is one ingested release.
type Version struct {
	Tag         string `json:"tag"`
	PublishedAt string `json:"publishedAt"`
	Commit      string `json:"commit"`
	ScoredAt    string `json:"scoredAt"`
}

// State is the in-memory form of the data directory.
type State struct {
	Versions []Version
	Units    map[string]*Unit
	Slugs    map[string]string    // service id -> slug, stable across runs
	Ops      map[string][]OpCount // service id -> operations of the latest version
	// Steps: service id -> operation -> checks calling it, in the latest version.
	Steps map[string]map[string][]StepRow
	// Suite is the commit of the evaluation suite that Unit.Path refers to.
	Suite string
}

func newState() *State {
	return &State{
		Units: map[string]*Unit{},
		Slugs: map[string]string{},
		Ops:   map[string][]OpCount{},
		Steps: map[string]map[string][]StepRow{},
	}
}

// ---------------------------------------------------------------- files

type versionOut struct {
	Version
	P int `json:"p"`
	F int `json:"f"`
	S int `json:"s"`
	// Ch counts checks fixed, regressed, added and removed since the previous version.
	Ch [4]int `json:"ch"`
}

type versionsDoc struct {
	Schema      int    `json:"schema"`
	Source      string `json:"source"`
	GeneratedAt string `json:"generatedAt"`
	Count       int    `json:"count"`
	// Files are the hashes of the complete blocks of Block versions each;
	// Tail holds the versions after them.
	Block int         `json:"block"`
	Files []string    `json:"files"`
	Tail  versionCols `json:"tail"`
}

type summaryService struct {
	Slug string `json:"slug"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// H, DH, SH and AH are content hashes of the service, detail, step and
	// scenario files. The site puts them in the URL, so an unchanged file is
	// never downloaded twice.
	H  string   `json:"h"`
	DH string   `json:"dh"`
	SH string   `json:"sh"`
	AH string   `json:"ah,omitempty"`
	T  [][4]int `json:"t"`
}

// summaryDoc is the index of the stored data, read back by loadState. The
// site does not fetch it.
type summaryDoc struct {
	Schema   int              `json:"schema"`
	Versions []Version        `json:"versions"`
	Services []summaryService `json:"services"`
	Suite    string           `json:"suite,omitempty"`
}

// indexDoc is all that the overview and a service page need to start: the
// latest totals and the file hashes. It stays small however many versions
// there are, unlike summary.json, which is loaded only for older versions
// and comparisons.
type indexService struct {
	Slug string `json:"slug"`
	ID   string `json:"id"`
	Name string `json:"name"`
	H    string `json:"h"`
	DH   string `json:"dh"`
	SH   string `json:"sh"`
	AH   string `json:"ah,omitempty"`
	// BH and TH are the hashes of the base and tail (see splitService), which
	// together hold what the file named by H holds.
	BH string `json:"bh"`
	TH string `json:"th"`
	// N is the service's number in the history files.
	N int `json:"n"`
	P int `json:"p"`
	F int `json:"f"`
	S int `json:"s"`
}

type indexDoc struct {
	Schema   int            `json:"schema"`
	Services []indexService `json:"services"`
	// Search holds the content hash of each file of the complete search list,
	// and SearchDict that of the word list.
	Search     []string `json:"search"`
	SearchDict string   `json:"searchDict"`
	// History holds the content hash of each history file, in order, and
	// HistoryChunk the number of versions each of them covers.
	History      []string `json:"history"`
	HistoryChunk int      `json:"historyChunk"`
	// HistoryBig is the same for the files of HistoryBlock versions.
	HistoryBig   []string `json:"historyBig"`
	HistoryBlock int      `json:"historyBlock"`
	// Suite is the commit of the evaluation suite that the checks' files are at.
	Suite string `json:"suite,omitempty"`
}

// searchDoc lists checks as [name, service slug, more service slugs...].
// Outcomes are left out on purpose: they change with almost every release,
// and the names do not.
type searchDoc struct {
	Units [][]string `json:"units"`
}

func fnv32(text string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(text))
	return h.Sum32()
}

func searchShard(slug string) int { return int(fnv32(slug) % searchShards) }

// searchBucket must stay in step with the same function in site/assets/search.js.
func searchBucket(word string) int { return int(fnv32(word) % searchBuckets) }

// searchDict lets the site fetch only the checks that can match a query:
// it lists every word with the number of checks containing it, and the
// content hashes of the files that hold those checks.
type searchDict struct {
	// Words is "word count" per line, sorted by word.
	Words   string            `json:"words"`
	Buckets []string          `json:"buckets"`
	Heavy   map[string]string `json:"heavy"`
}

// searchBucketDoc maps each word of a bucket to the checks containing it.
type searchBucketDoc struct {
	Words map[string][][]string `json:"words"`
}

var wordSplit = regexp.MustCompile(`[^a-z0-9]+`)

// searchWords returns the distinct words of a check: runs of letters and
// digits, two characters or longer, from its name and its service slugs.
func searchWords(entry []string) []string {
	seen := map[string]bool{}
	var words []string
	for _, text := range entry {
		for _, word := range wordSplit.Split(strings.ToLower(text), -1) {
			if len(word) >= 2 && !seen[word] {
				seen[word] = true
				words = append(words, word)
			}
		}
	}
	return words
}

// historyDoc is the totals of every service over the versions From to
// From+size-1. Services are numbered in the order they first appeared (see
// serviceOrder), so a file needs no names and a full file never changes.
// Base is [passed, failed, skipped] just before From; D lists the changes as
// [versions since the previous entry (or since From), change in passed, in
// failed, in skipped]. Differences are small numbers, which compress far
// better than the totals themselves.
type historyDoc struct {
	From int        `json:"from"`
	Base [][3]int   `json:"base"`
	D    [][][4]int `json:"d"`
}

// serviceOrder numbers the services by the version they first appeared in,
// then by slug. Later releases only ever add to the end of it.
func serviceOrder(slugs map[string]string, timelines map[string][][4]int) []string {
	sids := make([]string, 0, len(timelines))
	for sid := range timelines {
		sids = append(sids, sid)
	}
	first := func(sid string) int {
		if len(timelines[sid]) == 0 {
			return int(^uint(0) >> 1)
		}
		return timelines[sid][0][0]
	}
	sort.Slice(sids, func(i, j int) bool {
		if a, b := first(sids[i]), first(sids[j]); a != b {
			return a < b
		}
		return slugs[sids[i]] < slugs[sids[j]]
	})
	return sids
}

func historyFile(order []string, timelines map[string][][4]int, from, size int) historyDoc {
	doc := historyDoc{From: from, Base: [][3]int{}, D: [][][4]int{}}
	for _, sid := range order {
		points := timelines[sid]
		if len(points) == 0 || points[0][0] >= from+size {
			break // this service and all after it appear in a later file
		}
		var base [3]int
		deltas := [][4]int{}
		prev, at := [3]int{}, from
		for _, point := range points {
			counts := [3]int{point[1], point[2], point[3]}
			switch {
			case point[0] < from:
				base, prev = counts, counts
			case point[0] < from+size:
				deltas = append(deltas, [4]int{point[0] - at, counts[0] - prev[0], counts[1] - prev[1], counts[2] - prev[2]})
				prev, at = counts, point[0]
			}
		}
		doc.Base = append(doc.Base, base)
		doc.D = append(doc.D, deltas)
	}
	return doc
}

// writeHistory writes the history twice: in files of historyChunk versions,
// for looking at one version, and, once blockSize versions are complete, in
// files of blockSize versions, for walking through a long period in few requests.
func writeHistory(dataDir string, versions int, order []string, timelines map[string][][4]int) (small, big []string, err error) {
	dir := filepath.Join(dataDir, "history")
	wanted := map[string]bool{}
	write := func(name string, from, size int) (string, error) {
		wanted[name] = true
		return writeJSON(filepath.Join(dir, name), historyFile(order, timelines, from, size))
	}
	for from := 0; from < versions; from += historyChunk {
		hash, err := write(fmt.Sprintf("%d.json", from/historyChunk), from, historyChunk)
		if err != nil {
			return nil, nil, err
		}
		small = append(small, hash)
	}
	for from := 0; from+blockSize <= versions; from += blockSize {
		hash, err := write(fmt.Sprintf("b%d.json", from/blockSize), from, blockSize)
		if err != nil {
			return nil, nil, err
		}
		big = append(big, hash)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	return small, big, removeStale(dir, wanted)
}

// versionCols holds versions column by column. At (seconds since 1970), P, F
// and S give their first value as it is and every later one as the difference
// from the one before; C is the first seven characters of the commit.
type versionCols struct {
	From int      `json:"from"`
	Tags []string `json:"tags"`
	At   []int64  `json:"at"`
	C    []string `json:"c"`
	P    []int    `json:"p"`
	F    []int    `json:"f"`
	S    []int    `json:"s"`
	Ch   [4][]int `json:"ch"`
}

func versionColumns(from int, versions []versionOut) versionCols {
	cols := versionCols{From: from, Tags: []string{}, At: []int64{}, C: []string{}, P: []int{}, F: []int{}, S: []int{}}
	for i := range cols.Ch {
		cols.Ch[i] = []int{}
	}
	var prevAt int64
	var prev [3]int
	for _, v := range versions {
		var at int64
		if t, err := time.Parse(time.RFC3339, v.PublishedAt); err == nil {
			at = t.Unix()
		}
		commit := v.Commit
		if len(commit) > 7 {
			commit = commit[:7]
		}
		cols.Tags = append(cols.Tags, v.Tag)
		cols.At = append(cols.At, at-prevAt)
		cols.C = append(cols.C, commit)
		cols.P = append(cols.P, v.P-prev[0])
		cols.F = append(cols.F, v.F-prev[1])
		cols.S = append(cols.S, v.S-prev[2])
		for i := range cols.Ch {
			cols.Ch[i] = append(cols.Ch[i], v.Ch[i])
		}
		prevAt, prev = at, [3]int{v.P, v.F, v.S}
	}
	return cols
}

// writeVersions writes the complete blocks of versions as files of their own,
// which never change again, and returns their hashes with the remaining
// newest versions, which go into versions.json itself.
func writeVersions(dataDir string, versions []versionOut) ([]string, versionCols, error) {
	dir := filepath.Join(dataDir, "versions")
	wanted := map[string]bool{}
	hashes := []string{}
	from := 0
	for ; from+blockSize <= len(versions); from += blockSize {
		name := fmt.Sprintf("%d.json", from/blockSize)
		wanted[name] = true
		hash, err := writeJSON(filepath.Join(dir, name), versionColumns(from, versions[from:from+blockSize]))
		if err != nil {
			return nil, versionCols{}, err
		}
		hashes = append(hashes, hash)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, versionCols{}, err
	}
	return hashes, versionColumns(from, versions[from:]), removeStale(dir, wanted)
}

// writeSearch writes the search files and returns the hashes for index.json.
func writeSearch(dataDir string, entries [][]string) (shardHashes []string, dictHash string, err error) {
	dir := filepath.Join(dataDir, "search")
	wanted := map[string]bool{"dict.json": true}
	write := func(name string, doc any) (string, error) {
		wanted[name] = true
		return writeJSON(filepath.Join(dir, name), doc)
	}

	// The complete list, for queries too broad to narrow down.
	shards := make([]searchDoc, searchShards)
	for i := range shards {
		shards[i].Units = [][]string{}
	}
	postings := map[string][][]string{}
	for _, entry := range entries {
		shard := &shards[searchShard(entry[1])]
		shard.Units = append(shard.Units, entry)
		for _, word := range searchWords(entry) {
			postings[word] = append(postings[word], entry)
		}
	}
	for i := range shards {
		hash, err := write(fmt.Sprintf("%d.json", i), shards[i])
		if err != nil {
			return nil, "", err
		}
		shardHashes = append(shardHashes, hash)
	}

	words := make([]string, 0, len(postings))
	for word := range postings {
		words = append(words, word)
	}
	sort.Strings(words)

	dict := searchDict{Buckets: make([]string, searchBuckets), Heavy: map[string]string{}}
	buckets := make([]searchBucketDoc, searchBuckets)
	for i := range buckets {
		buckets[i].Words = map[string][][]string{}
	}
	var lines strings.Builder
	for i, word := range words {
		if i > 0 {
			lines.WriteByte('\n')
		}
		fmt.Fprintf(&lines, "%s %d", word, len(postings[word]))
		if len(postings[word]) >= searchHeavy {
			hash, err := write("t-"+word+".json", searchDoc{Units: postings[word]})
			if err != nil {
				return nil, "", err
			}
			dict.Heavy[word] = hash
		} else {
			buckets[searchBucket(word)].Words[word] = postings[word]
		}
	}
	dict.Words = lines.String()
	for i := range buckets {
		hash, err := write(fmt.Sprintf("b%d.json", i), buckets[i])
		if err != nil {
			return nil, "", err
		}
		dict.Buckets[i] = hash
	}
	if dictHash, err = writeJSON(filepath.Join(dir, "dict.json"), dict); err != nil {
		return nil, "", err
	}
	return shardHashes, dictHash, removeStale(dir, wanted)
}

type unitOut struct {
	ID string   `json:"id"`
	K  string   `json:"k"`
	S  []string `json:"s"`
	T  []Point  `json:"t"`
	// P is the check's file in the evaluation suite, at indexDoc.Suite.
	P string `json:"p,omitempty"`
}

type serviceDoc struct {
	Slug  string    `json:"slug"`
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Units []unitOut `json:"units"`
}

// tailChange is the change points of one check of the base since From,
// written as [number of the check in the base, points].
type tailChange struct {
	N int
	T []Point
}

func (c tailChange) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{c.N, c.T})
}

// serviceTail is what happened to a service's checks from version From on:
// C for checks that are in the base, N for checks that appeared since.
type serviceTail struct {
	From int          `json:"from"`
	C    []tailChange `json:"c"`
	N    []unitOut    `json:"n"`
}

// splitService divides a service's checks at version from: the base holds
// every check as it stood before that version, the tail what changed from it
// on. Putting the tail's points after the base's gives the original back.
func splitService(doc serviceDoc, from int) (serviceDoc, serviceTail) {
	base := serviceDoc{Slug: doc.Slug, ID: doc.ID, Name: doc.Name, Units: []unitOut{}}
	tail := serviceTail{From: from, C: []tailChange{}, N: []unitOut{}}
	for _, unit := range doc.Units {
		cut := sort.Search(len(unit.T), func(i int) bool { return unit.T[i].Idx >= from })
		switch {
		case cut == 0:
			tail.N = append(tail.N, unit)
		case cut < len(unit.T):
			tail.C = append(tail.C, tailChange{N: len(base.Units), T: unit.T[cut:]})
			fallthrough
		default:
			before := unit
			before.T = unit.T[:cut]
			base.Units = append(base.Units, before)
		}
	}
	return base, tail
}

type detailDoc struct {
	Ops []OpCount          `json:"ops"`
	D   map[string]*Detail `json:"d"`
}

var slugUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

// slugBase derives a file-name-safe slug from a service id such as
// "com.amazonaws.dynamodb#DynamoDB_20120810".
func slugBase(serviceID string) string {
	namespace, _, _ := strings.Cut(serviceID, "#")
	if i := strings.LastIndex(namespace, "."); i >= 0 {
		namespace = namespace[i+1:]
	}
	slug := strings.Trim(slugUnsafe.ReplaceAllString(strings.ToLower(namespace), "-"), "-")
	if slug == "" {
		return "service"
	}
	return slug
}

func serviceName(serviceID string) string {
	if _, name, ok := strings.Cut(serviceID, "#"); ok {
		return name
	}
	return serviceID
}

// assignSlugs gives every known service a unique slug, keeping existing ones.
func assignSlugs(state *State) {
	used := map[string]bool{}
	for _, slug := range state.Slugs {
		used[slug] = true
	}
	var missing []string
	seen := map[string]bool{}
	for _, unit := range state.Units {
		for _, sid := range unit.Services {
			if _, ok := state.Slugs[sid]; !ok && !seen[sid] {
				seen[sid] = true
				missing = append(missing, sid)
			}
		}
	}
	sort.Strings(missing)
	for _, sid := range missing {
		base := slugBase(sid)
		slug := base
		for n := 2; used[slug]; n++ {
			slug = fmt.Sprintf("%s-%d", base, n)
		}
		state.Slugs[sid] = slug
		used[slug] = true
	}
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func loadState(dataDir string) (*State, error) {
	state := newState()
	var summary summaryDoc
	err := readJSON(filepath.Join(dataDir, "summary.json"), &summary)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	if summary.Schema != dataSchema {
		// Every release is still available upstream, so start over.
		logf("stored data has schema %d, want %d; rebuilding from the releases", summary.Schema, dataSchema)
		return state, nil
	}
	state.Versions = summary.Versions
	state.Suite = summary.Suite
	slugToID := map[string]string{}
	for _, svc := range summary.Services {
		state.Slugs[svc.ID] = svc.Slug
		slugToID[svc.Slug] = svc.ID
	}
	for _, svc := range summary.Services {
		var doc serviceDoc
		if err := readJSON(filepath.Join(dataDir, "services", svc.Slug+".json"), &doc); err != nil {
			return nil, err
		}
		var details detailDoc
		if err := readJSON(filepath.Join(dataDir, "details", svc.Slug+".json"), &details); err != nil {
			return nil, err
		}
		if len(details.Ops) > 0 {
			state.Ops[svc.ID] = details.Ops
		}
		// Data stored before step files existed has none; the next release fills them in.
		var steps stepsDoc
		err := readJSON(filepath.Join(dataDir, "steps", svc.Slug+".json"), &steps)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if len(steps.Ops) > 0 {
			state.Steps[svc.ID] = steps.Ops
		}
		var about map[string]aboutOut
		err = readJSON(filepath.Join(dataDir, "about", svc.Slug+".json"), &about)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, u := range doc.Units {
			if _, ok := state.Units[u.ID]; ok {
				continue
			}
			unit := &Unit{Kind: u.K, T: u.T, Detail: details.D[u.ID], Path: u.P}
			if a, ok := about[u.ID]; ok {
				unit.About = &About{Text: a.X, Steps: a.S}
			}
			for _, slug := range u.S {
				sid, ok := slugToID[slug]
				if !ok {
					return nil, fmt.Errorf("%s: unknown service slug %q", svc.Slug, slug)
				}
				unit.Services = append(unit.Services, sid)
			}
			state.Units[u.ID] = unit
		}
	}
	return state, nil
}

func column(code string) int {
	switch code {
	case "p":
		return 0
	case "f":
		return 1
	default:
		return 2
	}
}

// derive recomputes per-version totals and per-service timelines from the
// check timelines, so the stored numbers can never drift apart.
func derive(state *State) ([]versionOut, map[string][][4]int) {
	n := len(state.Versions)
	changes := make([][4]int, n)
	totalDelta := make([][3]int, n)
	deltas := map[string]map[int]*[3]int{}

	for _, unit := range state.Units {
		prev := absent
		for _, point := range unit.T {
			idx, code := point.Idx, point.Code
			switch {
			case prev == absent:
				changes[idx][2]++
			case code == absent:
				changes[idx][3]++
			case prev == "f" && code == "p":
				changes[idx][0]++
			case prev == "p" && code == "f":
				changes[idx][1]++
			}
			apply := func(d *[3]int) {
				if prev != absent {
					d[column(prev)]--
				}
				if code != absent {
					d[column(code)]++
				}
			}
			apply(&totalDelta[idx])
			for _, sid := range unit.Services {
				byIdx := deltas[sid]
				if byIdx == nil {
					byIdx = map[int]*[3]int{}
					deltas[sid] = byIdx
				}
				if byIdx[idx] == nil {
					byIdx[idx] = &[3]int{}
				}
				apply(byIdx[idx])
			}
			prev = code
		}
	}

	versions := make([]versionOut, n)
	var running [3]int
	for idx, v := range state.Versions {
		for i := range running {
			running[i] += totalDelta[idx][i]
		}
		versions[idx] = versionOut{Version: v, P: running[0], F: running[1], S: running[2]}
		if idx > 0 { // the first version has nothing to be compared with
			versions[idx].Ch = changes[idx]
		}
	}

	timelines := map[string][][4]int{}
	for sid, byIdx := range deltas {
		indexes := make([]int, 0, len(byIdx))
		for idx := range byIdx {
			indexes = append(indexes, idx)
		}
		sort.Ints(indexes)
		var counts [3]int
		points := make([][4]int, 0, len(indexes))
		for _, idx := range indexes {
			for i := range counts {
				counts[i] += byIdx[idx][i]
			}
			points = append(points, [4]int{idx, counts[0], counts[1], counts[2]})
		}
		timelines[sid] = points
	}
	return versions, timelines
}

// writeJSON writes doc compactly and returns a short hash of the content.
func writeJSON(path string, doc any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	data := bytes.TrimRight(buf.Bytes(), "\n")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6]), nil
}

func removeStale(dir string, wanted map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !wanted[entry.Name()] {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func saveState(state *State, dataDir string, now time.Time) error {
	assignSlugs(state)
	versions, timelines := derive(state)

	ids := make([]string, 0, len(state.Units))
	for id := range state.Units {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	services := map[string]*serviceDoc{}
	details := map[string]*detailDoc{}
	abouts := map[string]map[string]aboutOut{}
	for sid := range timelines {
		head := serviceDoc{Slug: state.Slugs[sid], ID: sid, Name: serviceName(sid), Units: []unitOut{}}
		services[sid] = &head
		ops := state.Ops[sid]
		if ops == nil {
			ops = []OpCount{}
		}
		details[sid] = &detailDoc{Ops: ops, D: map[string]*Detail{}}
		abouts[sid] = map[string]aboutOut{}
	}
	var searchEntries [][]string
	for _, id := range ids {
		unit := state.Units[id]
		out := unitOut{ID: id, K: unit.Kind, T: unit.T, S: make([]string, len(unit.Services)), P: unit.Path}
		for i, sid := range unit.Services {
			out.S[i] = state.Slugs[sid]
		}
		if unit.lastCode() != absent && len(out.S) > 0 {
			searchEntries = append(searchEntries, append([]string{id}, out.S...))
		}
		for _, sid := range unit.Services {
			services[sid].Units = append(services[sid].Units, out)
			if unit.Detail != nil {
				details[sid].D[id] = unit.Detail
			}
			if unit.About != nil {
				abouts[sid][id] = aboutOut{X: unit.About.Text, S: unit.About.Steps}
			}
		}
	}

	sids := make([]string, 0, len(services))
	for sid := range services {
		sids = append(sids, sid)
	}
	sort.Slice(sids, func(i, j int) bool { return state.Slugs[sids[i]] < state.Slugs[sids[j]] })

	summary := summaryDoc{Schema: dataSchema, Versions: state.Versions, Services: []summaryService{}, Suite: state.Suite}
	if summary.Versions == nil {
		summary.Versions = []Version{}
	}
	order := serviceOrder(state.Slugs, timelines)
	number := map[string]int{}
	for n, sid := range order {
		number[sid] = n
	}
	index := indexDoc{Schema: dataSchema, Services: []indexService{}, Suite: state.Suite}
	wanted := map[string]bool{}
	// The start of the block the latest version is in.
	splitAt := 0
	if n := len(state.Versions); n > 0 {
		splitAt = (n - 1) / serviceBlock * serviceBlock
	}
	for _, sid := range sids {
		doc := services[sid]
		name := doc.Slug + ".json"
		wanted[name] = true
		hash, err := writeJSON(filepath.Join(dataDir, "services", name), doc)
		if err != nil {
			return err
		}
		base, tail := splitService(*doc, splitAt)
		baseHash, err := writeJSON(filepath.Join(dataDir, "base", name), base)
		if err != nil {
			return err
		}
		tailHash, err := writeJSON(filepath.Join(dataDir, "tail", name), tail)
		if err != nil {
			return err
		}
		detailHash, err := writeJSON(filepath.Join(dataDir, "details", name), details[sid])
		if err != nil {
			return err
		}
		steps := state.Steps[sid]
		if steps == nil {
			steps = map[string][]StepRow{}
		}
		stepHash, err := writeJSON(filepath.Join(dataDir, "steps", name), stepsDoc{Ops: steps})
		if err != nil {
			return err
		}
		aboutHash, err := writeJSON(filepath.Join(dataDir, "about", name), abouts[sid])
		if err != nil {
			return err
		}
		summary.Services = append(summary.Services, summaryService{
			Slug: doc.Slug, ID: sid, Name: doc.Name, H: hash, DH: detailHash, SH: stepHash, AH: aboutHash,
			T: timelines[sid],
		})
		last := timelines[sid][len(timelines[sid])-1]
		index.Services = append(index.Services, indexService{
			Slug: doc.Slug, ID: sid, Name: doc.Name, H: hash, DH: detailHash, SH: stepHash, AH: aboutHash,
			BH: baseHash, TH: tailHash, N: number[sid],
			P: last[1], F: last[2], S: last[3],
		})
	}
	// Folders that earlier versions of this command wrote.
	for _, dir := range []string{"issues"} {
		if err := os.RemoveAll(filepath.Join(dataDir, dir)); err != nil {
			return err
		}
	}
	for _, dir := range []string{"services", "base", "tail", "details", "steps", "about"} {
		if err := os.MkdirAll(filepath.Join(dataDir, dir), 0o755); err != nil {
			return err
		}
		if err := removeStale(filepath.Join(dataDir, dir), wanted); err != nil {
			return err
		}
	}
	var err error
	if index.Search, index.SearchDict, err = writeSearch(dataDir, searchEntries); err != nil {
		return err
	}
	index.HistoryChunk, index.HistoryBlock = historyChunk, blockSize
	if index.History, index.HistoryBig, err = writeHistory(dataDir, len(state.Versions), order, timelines); err != nil {
		return err
	}
	if index.HistoryBig == nil {
		index.HistoryBig = []string{}
	}
	if err := writePairs(dataDir, state); err != nil {
		return err
	}
	if err := writeCards(filepath.Join(dataDir, "cards"), versions, timelines); err != nil {
		return err
	}
	if err := writeCard(filepath.Join(dataDir, "card.png"), filepath.Join(dataDir, "cards"),
		versions, servicesWithChecks(timelines)); err != nil {
		return err
	}
	if _, err := writeJSON(filepath.Join(dataDir, "summary.json"), summary); err != nil {
		return err
	}
	if _, err := writeJSON(filepath.Join(dataDir, "index.json"), index); err != nil {
		return err
	}
	files, tail, err := writeVersions(dataDir, versions)
	if err != nil {
		return err
	}
	_, err = writeJSON(filepath.Join(dataDir, "versions.json"), versionsDoc{
		Schema:      dataSchema,
		Source:      sourceRepo,
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Count:       len(versions),
		Block:       blockSize,
		Files:       files,
		Tail:        tail,
	})
	return err
}

// ---------------------------------------------------------------- score files

type rawStep struct {
	Key       string `json:"key"`
	Operation string `json:"operation"`
	Outcome   string `json:"outcome"`
	Mismatch  string `json:"mismatch"`
}

type rawDetail struct {
	Operation  string          `json:"operation"`
	Mismatch   string          `json:"mismatch"`
	FailedStep int             `json:"failedStep"`
	TotalSteps int             `json:"totalSteps"`
	Expected   json.RawMessage `json:"expected"`
	Actual     json.RawMessage `json:"actual"`
	Steps      []rawStep       `json:"steps"`
}

type rawUnit struct {
	UnitID   string    `json:"unitId"`
	Kind     string    `json:"kind"`
	Outcome  string    `json:"outcome"`
	Cause    string    `json:"cause"`
	Services []string  `json:"services"`
	Detail   rawDetail `json:"detail"`
}

type rawScores struct {
	SchemaVersion int       `json:"schemaVersion"`
	Commit        string    `json:"commit"`
	ScoredAt      string    `json:"scoredAt"`
	Units         []rawUnit `json:"units"`
}

// readScores parses a score file, gzip-compressed or not.
func readScores(blob []byte) (*rawScores, error) {
	if len(blob) >= 2 && blob[0] == 0x1f && blob[1] == 0x8b {
		reader, err := gzip.NewReader(bytes.NewReader(blob))
		if err != nil {
			return nil, err
		}
		// Bounded read, so that a crafted archive cannot exhaust memory.
		unpacked, err := io.ReadAll(io.LimitReader(reader, maxUnpackedBytes+1))
		if err != nil {
			return nil, err
		}
		if len(unpacked) > maxUnpackedBytes {
			return nil, fmt.Errorf("score file unpacks to more than %d bytes", maxUnpackedBytes)
		}
		blob = unpacked
	}
	var scores rawScores
	if err := json.Unmarshal(blob, &scores); err != nil {
		return nil, err
	}
	if scores.Units == nil {
		return nil, errors.New("score file has no units")
	}
	return &scores, nil
}

// clip keeps a JSON value as it is when it is short, and a prefix otherwise.
func clip(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil
	}
	if buf.Len() <= maxDetailValueChars {
		return buf.Bytes()
	}
	runes := []rune(buf.String())
	if len(runes) > maxDetailValueChars {
		runes = runes[:maxDetailValueChars]
	}
	out, _ := json.Marshal(map[string]string{"truncated": string(runes) + "…"})
	return out
}

func stepCode(outcome string) string {
	switch outcome {
	case "pass":
		return "p"
	case "mismatch":
		return "m"
	case "blocked":
		return "b"
	default:
		return "e"
	}
}

func compactDetail(raw *rawUnit) *Detail {
	d := &Detail{Cause: raw.Cause}
	if raw.Kind == "wire" {
		d.Op = raw.Detail.Operation
		d.Mismatch = raw.Detail.Mismatch
		d.FailedStep = raw.Detail.FailedStep
		d.TotalSteps = raw.Detail.TotalSteps
		d.Expected = clip(raw.Detail.Expected)
		d.Actual = clip(raw.Detail.Actual)
		steps := raw.Detail.Steps
		if len(steps) > maxDetailSteps {
			steps = steps[:maxDetailSteps]
		}
		for _, step := range steps {
			phase, _, _ := strings.Cut(step.Key, "#")
			row := []string{phase, step.Operation, stepCode(step.Outcome)}
			if step.Mismatch != "" {
				row = append(row, step.Mismatch)
			}
			d.Steps = append(d.Steps, row)
		}
	}
	if d.empty() {
		return nil
	}
	return d
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// ingestScores appends one release, which must be newer than all ingested ones.
func ingestScores(state *State, tag, publishedAt string, scores *rawScores) {
	if scores.SchemaVersion != 1 {
		logf("  warning: %s has schemaVersion %d", tag, scores.SchemaVersion)
	}
	idx := len(state.Versions)
	state.Versions = append(state.Versions, Version{
		Tag: tag, PublishedAt: publishedAt, Commit: scores.Commit, ScoredAt: scores.ScoredAt,
	})

	for _, unit := range state.Units {
		unit.Detail = nil
	}
	seen := map[string]bool{}
	ops := map[string]map[string]*OpCount{}
	steps := map[string]map[string][]StepRow{}

	for i := range scores.Units {
		raw := &scores.Units[i]
		if raw.UnitID == "" {
			logf("  warning: a unit without an id in %s was ignored", tag)
			continue
		}
		if seen[raw.UnitID] {
			logf("  warning: duplicate unit id %q in %s", raw.UnitID, tag)
			continue
		}
		seen[raw.UnitID] = true

		var code string
		switch raw.Outcome {
		case "pass":
			code = "p"
		case "fail":
			code = "f"
		case "skipped":
			code = "s"
		default:
			logf("  warning: unknown outcome %q for %q; counted as skipped", raw.Outcome, raw.UnitID)
			code = "s"
		}
		kind := "b"
		if raw.Kind == "wire" {
			kind = "w"
		}
		services := dedupe(raw.Services)

		unit := state.Units[raw.UnitID]
		if unit == nil {
			unit = &Unit{Services: services}
			state.Units[raw.UnitID] = unit
		} else if len(services) > 0 {
			unit.Services = services
		}
		unit.Kind = kind
		if unit.lastCode() != code {
			unit.T = append(unit.T, Point{idx, code})
		}
		if code != "p" {
			unit.Detail = compactDetail(raw)
		}

		// Step counts can only be attributed when one service is involved.
		if kind == "w" && len(services) == 1 {
			byOp := map[string]*StepRow{}
			for n, step := range raw.Detail.Steps {
				name := step.Operation
				if name == "" {
					name = "?"
				}
				row := byOp[name]
				if row == nil {
					row = &StepRow{Unit: raw.UnitID, Total: len(raw.Detail.Steps)}
					byOp[name] = row
				}
				if step.Outcome == "pass" {
					row.Pass = append(row.Pass, n+1)
				} else {
					row.Fail = append(row.Fail, n+1)
				}
			}
			if len(byOp) > 0 && steps[services[0]] == nil {
				steps[services[0]] = map[string][]StepRow{}
			}
			for name, row := range byOp {
				steps[services[0]][name] = append(steps[services[0]][name], *row)
			}

			bucket := ops[services[0]]
			if bucket == nil {
				bucket = map[string]*OpCount{}
				ops[services[0]] = bucket
			}
			for _, step := range raw.Detail.Steps {
				name := step.Operation
				if name == "" {
					name = "?"
				}
				count := bucket[name]
				if count == nil {
					count = &OpCount{Name: name}
					bucket[name] = count
				}
				if step.Outcome == "pass" {
					count.Pass++
				} else {
					count.Fail++
				}
			}
		}
	}

	for id, unit := range state.Units {
		if !seen[id] && unit.lastCode() != absent {
			unit.T = append(unit.T, Point{idx, absent})
		}
	}

	for _, byOp := range steps {
		for _, rows := range byOp {
			sort.Slice(rows, func(i, j int) bool { return rows[i].Unit < rows[j].Unit })
		}
	}
	state.Steps = steps
	state.Ops = map[string][]OpCount{}
	for sid, bucket := range ops {
		list := make([]OpCount, 0, len(bucket))
		for _, count := range bucket {
			list = append(list, *count)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		state.Ops[sid] = list
	}
}

// truncate drops the oldest versions so that at most keep remain.
func truncate(state *State, keep int) {
	drop := len(state.Versions) - keep
	if keep <= 0 || drop <= 0 {
		return
	}
	for id, unit := range state.Units {
		start := absent
		var rest []Point
		for _, point := range unit.T {
			if point.Idx <= drop {
				start = point.Code
			} else {
				rest = append(rest, Point{point.Idx - drop, point.Code})
			}
		}
		var timeline []Point
		if start != absent {
			timeline = append(timeline, Point{0, start})
		}
		timeline = append(timeline, rest...)
		if len(timeline) == 0 {
			delete(state.Units, id)
		} else {
			unit.T = timeline
		}
	}
	state.Versions = state.Versions[drop:]
	logf("dropped the %d oldest version(s) (max-versions=%d)", drop, keep)
}

// ---------------------------------------------------------------- GitHub

type release struct {
	Tag         string
	PublishedAt string
	AssetURL    string // empty when the score file is not attached
	Path        string // local file, when read from a directory
}

var httpClient = &http.Client{Timeout: 3 * time.Minute}

// httpGet fetches a GitHub URL. The token is only ever sent to the API host;
// Go drops the header when a redirect leaves that host.
func httpGet(url, accept string, api bool) ([]byte, error) {
	allowed := false
	for _, prefix := range allowedURLPrefixes {
		allowed = allowed || strings.HasPrefix(url, prefix)
	}
	if !allowed {
		return nil, fmt.Errorf("refusing to fetch %q: not a GitHub https URL", url)
	}
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "aws-emulator-evaluation-ingest")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if api {
			token := os.Getenv("GH_TOKEN")
			if token == "" {
				token = os.Getenv("GITHUB_TOKEN")
			}
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes+1))
		resp.Body.Close()
		switch {
		case err != nil:
			lastErr = err
		case resp.StatusCode >= 500:
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		case resp.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
		case len(body) > maxDownloadBytes:
			return nil, fmt.Errorf("%s is larger than %d bytes", url, maxDownloadBytes)
		default:
			return body, nil
		}
	}
	return nil, fmt.Errorf("%s: %w", url, lastErr)
}

func listReleases(repo string) ([]release, error) {
	var releases []release
	for page := 1; ; page++ {
		body, err := httpGet(
			fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=100&page=%d", repo, page),
			"application/vnd.github+json", true)
		if err != nil {
			return nil, err
		}
		var batch []struct {
			TagName     string `json:"tag_name"`
			PublishedAt string `json:"published_at"`
			Draft       bool   `json:"draft"`
			Assets      []struct {
				Name string `json:"name"`
				URL  string `json:"browser_download_url"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, rel := range batch {
			if rel.Draft || rel.PublishedAt == "" {
				continue
			}
			entry := release{Tag: rel.TagName, PublishedAt: rel.PublishedAt}
			for _, asset := range rel.Assets {
				if asset.Name == assetName {
					entry.AssetURL = asset.URL
				}
			}
			releases = append(releases, entry)
		}
	}
	sort.SliceStable(releases, func(i, j int) bool {
		return releases[i].PublishedAt < releases[j].PublishedAt
	})
	return releases, nil
}

var scoreFileName = regexp.MustCompile(`^(.+?)\.json(\.gz)?$`)

// localReleases reads <tag>.json or <tag>.json.gz files from a directory,
// for checks on a developer machine.
func localReleases(dir string) ([]release, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var releases []release
	for _, entry := range entries {
		match := scoreFileName.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		blob, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		scores, err := readScores(blob)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		releases = append(releases, release{Tag: match[1], PublishedAt: scores.ScoredAt, Path: path})
	}
	sort.SliceStable(releases, func(i, j int) bool {
		return releases[i].PublishedAt < releases[j].PublishedAt
	})
	return releases, nil
}

// selectNew returns the releases to append, oldest first. It stops at a
// recent release that is still waiting for its score file.
func selectNew(releases []release, state *State, now time.Time) []release {
	known := map[string]bool{}
	newest := ""
	for _, v := range state.Versions {
		known[v.Tag] = true
		newest = v.PublishedAt
	}
	var selected []release
	for _, rel := range releases {
		if known[rel.Tag] || rel.PublishedAt <= newest {
			continue
		}
		if rel.AssetURL == "" && rel.Path == "" {
			published, err := time.Parse(time.RFC3339, rel.PublishedAt)
			if err == nil && now.Sub(published) < assetGrace {
				logf("%s: no %s yet; waiting for it", rel.Tag, assetName)
				break
			}
			continue
		}
		selected = append(selected, rel)
	}
	return selected
}

// ---------------------------------------------------------------- limits

// writeSitemap lists the pages worth finding from a search engine: the
// overview, the comparison, and one page per service.
func writeSitemap(path, siteURL string, state *State) error {
	if !strings.HasPrefix(siteURL, "https://") {
		return fmt.Errorf("site URL must start with https://: %q", siteURL)
	}
	siteURL = strings.TrimSuffix(siteURL, "/") + "/"
	lastmod := ""
	if len(state.Versions) > 0 {
		lastmod = state.Versions[len(state.Versions)-1].PublishedAt
	}
	slugs := make([]string, 0, len(state.Slugs))
	for _, slug := range state.Slugs {
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)

	var out bytes.Buffer
	out.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	add := func(loc string) {
		out.WriteString("  <url><loc>")
		xml.EscapeText(&out, []byte(siteURL+loc))
		out.WriteString("</loc>")
		if lastmod != "" {
			out.WriteString("<lastmod>")
			xml.EscapeText(&out, []byte(lastmod))
			out.WriteString("</lastmod>")
		}
		out.WriteString("</url>\n")
	}
	add("")
	add("diff.html")
	for _, slug := range slugs {
		add("service.html?s=" + slug)
	}
	out.WriteString("</urlset>\n")
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func checkLimits(root string) error {
	var total int64
	count := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > fileFailBytes {
			return fmt.Errorf("%s is %d MB; GitHub allows 100 MB per file", path, info.Size()>>20)
		}
		total += info.Size()
		count++
		return nil
	})
	if err != nil {
		return err
	}
	logf("%s: %d files, %.1f MB", root, count, float64(total)/1e6)
	if total > siteFailBytes {
		return fmt.Errorf("%s is %d MB, too close to the 1 GB GitHub Pages limit; "+
			"set -max-versions to keep fewer versions", root, total>>20)
	}
	if total > siteWarnBytes {
		fmt.Printf("::warning::%s is %d MB; the GitHub Pages limit is 1 GB. Consider setting MAX_VERSIONS.\n",
			root, total>>20)
	}
	return nil
}

var outputUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func setOutput(name, value string) error {
	target := os.Getenv("GITHUB_OUTPUT")
	if target == "" {
		return nil
	}
	file, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = fmt.Fprintf(file, "%s=%s\n", name, value)
	return err
}

// ---------------------------------------------------------------- entry point

func run() error {
	dataDir := flag.String("data-dir", "site/data", "directory of the generated data")
	repo := flag.String("repo", sourceRepo, "repository whose releases are ingested")
	rebuild := flag.Bool("rebuild", false, "discard existing data")
	maxVersions := flag.Int("max-versions", 0, "keep only the newest N versions (0 = all)")
	limit := flag.Int("limit", 0, "ingest at most N new releases in this run (0 = all)")
	scoresDir := flag.String("scores-dir", "", "read <tag>.json(.gz) files instead of GitHub")
	checkSize := flag.String("check-size", "", "directory to check against the size limits")
	sitemap := flag.String("sitemap", "", "write a sitemap to this file (needs -site-url)")
	siteURL := flag.String("site-url", "", "public URL of the site, for the sitemap and the pages to share")
	flag.StringVar(&pngOptimizer, "png-optimizer", "", "oxipng, to store new pictures in fewer bytes")
	suiteRepo := flag.String("suite-repo", "", "evaluation suite whose files the checks link to, such as "+suiteRepoName)
	shareDir := flag.String("share-dir", "", "write a page to share per version, <tag>/index.html, to this directory (needs -site-url)")
	flag.Parse()

	state := newState()
	if !*rebuild {
		loaded, err := loadState(*dataDir)
		if err != nil {
			return err
		}
		state = loaded
	}
	if len(state.Versions) == 0 {
		// Starting over: these files are otherwise kept as they are.
		for _, name := range []string{"pairs", "svcpairs"} {
			if err := os.RemoveAll(filepath.Join(*dataDir, name)); err != nil {
				return err
			}
		}
	}

	var releases []release
	var err error
	if *scoresDir != "" {
		releases, err = localReleases(*scoresDir)
	} else {
		releases, err = listReleases(*repo)
	}
	if err != nil {
		return err
	}

	fresh := selectNew(releases, state, time.Now())
	if *maxVersions > 0 && len(fresh) > *maxVersions {
		fresh = fresh[len(fresh)-*maxVersions:]
	}
	if *limit > 0 && len(fresh) > *limit {
		fresh = fresh[:*limit]
	}

	logf("%d version(s) ingested, %d new", len(state.Versions), len(fresh))
	for i, rel := range fresh {
		logf("[%d/%d] %s", i+1, len(fresh), rel.Tag)
		var blob []byte
		if rel.Path != "" {
			blob, err = os.ReadFile(rel.Path)
		} else {
			blob, err = httpGet(rel.AssetURL, "", false)
		}
		if err != nil {
			return err
		}
		scores, err := readScores(blob)
		if err != nil {
			return fmt.Errorf("%s: %w", rel.Tag, err)
		}
		ingestScores(state, rel.Tag, rel.PublishedAt, scores)
	}

	before := len(state.Versions)
	truncate(state, *maxVersions)
	changed := len(fresh) > 0 || *rebuild || before != len(state.Versions)
	// Data stored by an older version of this command lacks newer files.
	stored := []string{"versions.json", "index.json", "search/dict.json", "card.png", "steps", "history/0.json", "base", "pairs", "svcpairs", "cards", "about"}
	for _, name := range stored {
		if _, err := os.Stat(filepath.Join(*dataDir, name)); err != nil && len(state.Versions) > 0 {
			changed = true
		}
	}
	// A folder that an earlier version of this command wrote is removed now.
	if _, err := os.Stat(filepath.Join(*dataDir, "issues")); err == nil && len(state.Versions) > 0 {
		changed = true
	}
	// The checks link to their files in the evaluation suite. The manifest is
	// read again when the suite has moved on, or when new checks came in.
	if *suiteRepo != "" && len(state.Versions) > 0 {
		sha, err := suiteHead(*suiteRepo)
		if err != nil {
			return fmt.Errorf("suite: %w", err)
		}
		if sha != state.Suite || changed {
			paths, err := fetchManifest(*suiteRepo, sha)
			if err != nil {
				return fmt.Errorf("suite: %w", err)
			}
			logf("suite %s names %d checks", sha, len(paths))
			moved := sha != state.Suite
			changed = changed || moved
			applySuite(state, sha, paths)
			// The scenarios are in the files themselves, so the whole suite is
			// read (about 75 MB), but only when it has changed.
			if moved || needsAbout(state) {
				about, err := fetchAbout(*suiteRepo, sha, paths)
				if err != nil {
					return fmt.Errorf("suite: %w", err)
				}
				logf("suite %s describes %d checks", sha, len(about))
				applyAbout(state, about)
				changed = true
			}
		}
	}
	_, statErr := os.Stat(filepath.Join(*dataDir, "versions.json"))
	if changed || statErr != nil {
		if err := saveState(state, *dataDir, time.Now()); err != nil {
			return err
		}
	}

	if !changed && statErr == nil && len(state.Versions) > 0 {
		// Nothing new to ingest; card.png is written again in case it is
		// missing. The cards in data/cards are final: a new design shows from
		// the next release on, or for all with -rebuild.
		versions, timelines := derive(state)
		if err := writeCard(filepath.Join(*dataDir, "card.png"), filepath.Join(*dataDir, "cards"),
			versions, servicesWithChecks(timelines)); err != nil {
			return err
		}
	}

	if *sitemap != "" {
		if err := writeSitemap(*sitemap, *siteURL, state); err != nil {
			return err
		}
	}
	if *shareDir != "" && len(state.Versions) > 0 {
		versions, timelines := derive(state)
		if err := writeSharePages(*shareDir, *siteURL, versions, timelines); err != nil {
			return err
		}
	}

	root := *checkSize
	if root == "" {
		root = *dataDir
	}
	if err := checkLimits(root); err != nil {
		return err
	}
	latest := ""
	if len(state.Versions) > 0 {
		latest = state.Versions[len(state.Versions)-1].Tag
	}
	// The tag comes from another repository; keep it harmless in step outputs.
	latest = outputUnsafe.ReplaceAllString(latest, "_")
	if err := setOutput("changed", fmt.Sprint(changed)); err != nil {
		return err
	}
	return setOutput("latest", latest)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ingest:", err)
		os.Exit(1)
	}
}
