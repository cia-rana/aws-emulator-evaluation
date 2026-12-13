package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// The test code behind the checks is not public, but aws/aws-emulator keeps
// a Markdown file for each problem its checks found, under issues/. Each
// file names the checks it is about in an Issue-Trace-Ids (or Issue-Trace)
// header, then has its title on a "# " line. Open problems are in one folder
// and fixed ones in another. The site links every check to these files, so
// that a reader can see what the check does.

// issueDirs are the folders of issues/, and whether their issues are open.
var issueDirs = []struct {
	Name string
	Open bool
}{
	{"things-that-do-not-work", true},
	{"things-that-now-work", false},
}

var (
	issueName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.md$`)
	issueCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

const (
	// Only the start of a file is read: the headers and the title.
	issueHeadBytes = 64 << 10
	issueTitleMax  = 240
)

type issueRef struct {
	Open  bool
	Stem  string // file name without .md
	Title string
}

// Issues are the issue files of one commit of aws/aws-emulator, and for each
// check the files that name it, open ones first and then newest first.
type Issues struct {
	Commit string
	Files  []issueRef
	ByUnit map[string][]int
}

// fetchIssues gets the issues/ folder of a repository at its newest commit:
// a shallow clone without the rest of the files. repo is a URL, or a path
// for tests.
func fetchIssues(repo string) (*Issues, error) {
	dir, err := os.MkdirTemp("", "issues-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	work := filepath.Join(dir, "repo")
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", args...)
		cmd.Stderr = os.Stderr
		// Ignore the user's and the system's git settings.
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
		return cmd.Output()
	}
	steps := [][]string{
		{"clone", "--quiet", "--depth=1", "--filter=blob:none", "--sparse", "--no-checkout", "--", repo, work},
		{"-C", work, "sparse-checkout", "set", "--no-cone", "/issues/"},
		{"-C", work, "checkout", "--quiet"},
	}
	for _, args := range steps {
		if _, err := git(args...); err != nil {
			return nil, fmt.Errorf("git %s: %w", args[0], err)
		}
	}
	head, err := git("-C", work, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("git rev-parse: %w", err)
	}
	return readIssues(filepath.Join(work, "issues"), strings.TrimSpace(string(head)))
}

// readIssues reads the issue files of a checkout's issues/ folder.
func readIssues(root, commit string) (*Issues, error) {
	if !issueCommit.MatchString(commit) {
		return nil, fmt.Errorf("unexpected commit %q", commit)
	}
	type found struct {
		ref   issueRef
		units []string
	}
	var all []found
	for _, d := range issueDirs {
		entries, err := os.ReadDir(filepath.Join(root, d.Name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			// Regular files only: a link could point anywhere.
			if !entry.Type().IsRegular() || !issueName.MatchString(entry.Name()) {
				continue
			}
			title, units, err := readIssue(filepath.Join(root, d.Name, entry.Name()))
			if err != nil {
				return nil, err
			}
			if len(units) == 0 {
				continue
			}
			all = append(all, found{issueRef{d.Open, strings.TrimSuffix(entry.Name(), ".md"), title}, units})
		}
	}
	// Open first, then newest first: names start with the time they were filed.
	sort.Slice(all, func(i, j int) bool {
		if all[i].ref.Open != all[j].ref.Open {
			return all[i].ref.Open
		}
		return all[i].ref.Stem > all[j].ref.Stem
	})
	issues := &Issues{Commit: commit, ByUnit: map[string][]int{}}
	for n, f := range all {
		issues.Files = append(issues.Files, f.ref)
		for _, unit := range f.units {
			issues.ByUnit[unit] = append(issues.ByUnit[unit], n)
		}
	}
	return issues, nil
}

// readIssue returns an issue file's title and the checks it names.
func readIssue(path string) (string, []string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(io.LimitReader(file, issueHeadBytes))
	scanner.Buffer(make([]byte, 0, 4096), issueHeadBytes)
	seen := map[string]bool{}
	var units []string
	title := ""
	for scanner.Scan() {
		line := scanner.Text()
		if rest, ok := strings.CutPrefix(line, "# "); ok {
			title = issueTitle(rest)
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok || (name != "Issue-Trace-Ids" && name != "Issue-Trace") {
			continue
		}
		for _, unit := range strings.Fields(value) {
			if !seen[unit] && utf8.ValidString(unit) {
				seen[unit] = true
				units = append(units, unit)
			}
		}
	}
	// A line longer than the limit ends the scan early; what was read is kept.
	if err := scanner.Err(); err != nil && !errors.Is(err, bufio.ErrTooLong) {
		return "", nil, err
	}
	return title, units, nil
}

func issueTitle(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if utf8.RuneCountInString(s) > issueTitleMax {
		s = string([]rune(s)[:issueTitleMax-1]) + "…"
	}
	return s
}

// issueDoc is data/issues/<slug>.json: the issue files that name the checks
// of one service. F holds [1 if open else 0, file name without .md, title];
// U maps a check to its files, by their place in F.
type issueDoc struct {
	C string           `json:"c"`
	F [][3]any         `json:"f"`
	U map[string][]int `json:"u"`
}

// forUnits picks the issue files of some checks.
func (issues *Issues) forUnits(units []string) issueDoc {
	doc := issueDoc{C: issues.Commit, F: [][3]any{}, U: map[string][]int{}}
	place := map[int]int{}
	var picked []int
	for _, unit := range units {
		for _, n := range issues.ByUnit[unit] {
			if _, ok := place[n]; !ok {
				place[n] = -1
				picked = append(picked, n)
			}
		}
	}
	// Keep the overall order, so a check's files stay open first, newest first.
	sort.Ints(picked)
	for i, n := range picked {
		place[n] = i
		f := issues.Files[n]
		open := 0
		if f.Open {
			open = 1
		}
		doc.F = append(doc.F, [3]any{open, f.Stem, f.Title})
	}
	for _, unit := range units {
		for _, n := range issues.ByUnit[unit] {
			doc.U[unit] = append(doc.U[unit], place[n])
		}
	}
	return doc
}
