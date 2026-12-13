package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// The checks are the fidelity tests of aws/aws-emulator-evaluation-suite: a
// behavioral one is a Python file that drives a workflow through the AWS SDK,
// a wire one a JSON file of recorded steps. Its manifest.jsonl names the file
// of each check by the check's id, which is the unitId in the scores. The site
// links every check to its file, at the suite commit the manifest was read at.

const suiteRepoName = "aws/aws-emulator-evaluation-suite"

var (
	suiteRepoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	suiteCommit      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	suitePath        = regexp.MustCompile(`^(behavioral|wire)(/[A-Za-z0-9_][A-Za-z0-9_.-]*)+\.(py|json)$`)
)

// suiteHead is the newest commit of the suite's default branch.
func suiteHead(repo string) (string, error) {
	if !suiteRepoPattern.MatchString(repo) {
		return "", fmt.Errorf("unexpected repository %q", repo)
	}
	body, err := httpGet("https://api.github.com/repos/"+repo+"/commits/HEAD", "application/vnd.github.sha", true)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(body))
	if !suiteCommit.MatchString(sha) {
		return "", fmt.Errorf("unexpected commit %q", sha)
	}
	return sha, nil
}

// fetchManifest reads the suite's manifest at a commit. GitHub sends it
// compressed, so the 38 MB file takes about 3 MB to download.
func fetchManifest(repo, sha string) (map[string]string, error) {
	if !suiteRepoPattern.MatchString(repo) || !suiteCommit.MatchString(sha) {
		return nil, fmt.Errorf("unexpected repository %q or commit %q", repo, sha)
	}
	body, err := httpGet("https://raw.githubusercontent.com/"+repo+"/"+sha+"/manifest.jsonl", "", false)
	if err != nil {
		return nil, err
	}
	return readManifest(body)
}

// readManifest maps each check id to its file. Rows with a path outside the
// expected form are left out, so that no link leads anywhere else.
func readManifest(body []byte) (map[string]string, error) {
	paths := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for n := 1; scanner.Scan(); n++ {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var row struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, fmt.Errorf("manifest line %d: %w", n, err)
		}
		if row.ID == "" || !suitePath.MatchString(row.Path) || strings.Contains(row.Path, "..") {
			continue
		}
		paths[row.ID] = row.Path
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("the manifest names no checks")
	}
	return paths, nil
}

// applySuite points every check at its file in the suite at commit sha;
// a check the manifest does not name gets no file.
func applySuite(state *State, sha string, paths map[string]string) {
	state.Suite = sha
	for id, unit := range state.Units {
		unit.Path = shortPath(id, paths[id])
	}
}

// Most files are named after their check, so the pages get the path in short
// (suitePath in site/assets/common.js reads it back):
//
//   - nothing, for behavioral/<a>/check_<b>.py of check a.b, with b's
//     hyphens as underscores
//   - "<dir>:<n>", for wire/<dir>/<the check's id without its first n
//     characters>.json
//   - the path itself otherwise; it always has a slash
//   - "-" when the check has no file.
func shortPath(id, path string) string {
	if path == "" {
		return "-"
	}
	if service, name, ok := strings.Cut(id, "."); ok &&
		path == "behavioral/"+service+"/check_"+strings.ReplaceAll(name, "-", "_")+".py" {
		return ""
	}
	if rest, ok := strings.CutPrefix(path, "wire/"); ok {
		if dir, file, ok := strings.Cut(strings.TrimSuffix(rest, ".json"), "/"); ok &&
			!strings.Contains(file, "/") && strings.HasSuffix(id, file) && file != "" {
			cut := len(id) - len(file)
			if cut == 0 || id[cut-1] == '-' {
				return fmt.Sprintf("%s:%d", dir, cut)
			}
		}
	}
	return path
}

// longPath undoes shortPath; the tests check that the two agree.
func longPath(id, kind, short string) string {
	switch {
	case strings.Contains(short, "/"):
		return short
	case short == "" && kind == "b":
		service, name, ok := strings.Cut(id, ".")
		if !ok {
			return ""
		}
		return "behavioral/" + service + "/check_" + strings.ReplaceAll(name, "-", "_") + ".py"
	case short == "" || short == "-":
		return ""
	}
	dir, n, _ := strings.Cut(short, ":")
	cut := 0
	fmt.Sscan(n, &cut)
	if cut > len(id) {
		return ""
	}
	return "wire/" + dir + "/" + id[cut:] + ".json"
}
