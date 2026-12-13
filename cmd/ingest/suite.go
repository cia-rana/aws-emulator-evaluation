package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode"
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
func fetchManifest(repo, sha string) (map[string]string, map[string][]string, error) {
	if !suiteRepoPattern.MatchString(repo) || !suiteCommit.MatchString(sha) {
		return nil, nil, fmt.Errorf("unexpected repository %q or commit %q", repo, sha)
	}
	body, err := httpGet("https://raw.githubusercontent.com/"+repo+"/"+sha+"/manifest.jsonl", "", false)
	if err != nil {
		return nil, nil, err
	}
	return readManifest(body)
}

// suiteOp is an operation as the manifest names it: "dynamodb:Query".
var suiteOp = regexp.MustCompile(`^[a-z0-9-]{1,60}:[A-Za-z0-9_.-]{1,100}$`)

const maxCheckOps = 200 // operations kept of one check

// readManifest maps each check id to its file, and to the operations it
// calls. Rows with a path outside the expected form are left out, so that no
// link leads anywhere else, and so are operations of an unexpected form.
func readManifest(body []byte) (map[string]string, map[string][]string, error) {
	paths := map[string]string{}
	ops := map[string][]string{}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for n := 1; scanner.Scan(); n++ {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var row struct {
			ID         string   `json:"id"`
			Path       string   `json:"path"`
			Operations []string `json:"operations"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, nil, fmt.Errorf("manifest line %d: %w", n, err)
		}
		if row.ID == "" || !suitePath.MatchString(row.Path) || strings.Contains(row.Path, "..") {
			continue
		}
		paths[row.ID] = row.Path
		seen := map[string]bool{}
		for _, op := range row.Operations {
			if len(ops[row.ID]) == maxCheckOps {
				break
			}
			if suiteOp.MatchString(op) && !seen[op] {
				seen[op] = true
				ops[row.ID] = append(ops[row.ID], op)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("the manifest names no checks")
	}
	return paths, ops, nil
}

// applySuite points every check at its file in the suite at commit sha, and
// gives it the operations it calls; a check the manifest does not name gets
// no file and no operations.
func applySuite(state *State, sha string, paths map[string]string, ops map[string][]string) {
	state.Suite = sha
	for id, unit := range state.Units {
		unit.Path = shortPath(id, paths[id])
		unit.Ops = ops[id]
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

// About is what the suite says a check does: the sentence that states its
// scenario (the task of a wire check, the docstring of a behavioral check's
// run function) and, for a wire check, its steps in order, each as a phase
// code (s: setup, t: task, d: teardown, o: other) followed by the operation,
// which is "<service>:<operation>" when the step calls another service than
// the check's own.
type About struct {
	Text  string
	Steps []string
}

// aboutDoc is data/about/<slug>.json: for each check of the service, what
// the suite says it does and the operations it calls. The operations are
// named once, in Ops, and referred to by their place there.
type aboutDoc struct {
	Ops []string            `json:"ops"`
	C   map[string]aboutOut `json:"c"`
	at  map[string]int
}

// aboutOut is one check in an aboutDoc. X is absent when the suite has not
// been read for the check; empty when its file says nothing.
type aboutOut struct {
	X *string  `json:"x,omitempty"`
	S []string `json:"s,omitempty"`
	O []int    `json:"o,omitempty"`
}

func newAboutDoc() *aboutDoc {
	return &aboutDoc{Ops: []string{}, C: map[string]aboutOut{}, at: map[string]int{}}
}

func (doc *aboutDoc) add(id string, unit *Unit) {
	if unit.About == nil && len(unit.Ops) == 0 {
		return
	}
	var out aboutOut
	if unit.About != nil {
		text := unit.About.Text
		out.X, out.S = &text, unit.About.Steps
	}
	for _, op := range unit.Ops {
		n, ok := doc.at[op]
		if !ok {
			n = len(doc.Ops)
			doc.at[op] = n
			doc.Ops = append(doc.Ops, op)
		}
		out.O = append(out.O, n)
	}
	doc.C[id] = out
}

// done orders the operations by name, so that the file does not depend on
// the order the checks were added in.
func (doc *aboutDoc) done() *aboutDoc {
	sorted := append([]string(nil), doc.Ops...)
	sort.Strings(sorted)
	renumber := make([]int, len(doc.Ops))
	for n, op := range sorted {
		renumber[doc.at[op]] = n
	}
	for id, out := range doc.C {
		o := make([]int, len(out.O))
		for i, n := range out.O {
			o[i] = renumber[n]
		}
		sort.Ints(o)
		out.O = o
		doc.C[id] = out
	}
	doc.Ops = sorted
	return doc
}

// read is the check's scenario and operations, from a file's operation names.
func (out aboutOut) read(names []string) (*About, []string) {
	var about *About
	if out.X != nil {
		about = &About{Text: *out.X, Steps: out.S}
	}
	var ops []string
	for _, n := range out.O {
		if n >= 0 && n < len(names) {
			ops = append(ops, names[n])
		}
	}
	return about, ops
}

const (
	maxAboutText  = 1500     // characters of a scenario kept
	maxSuiteFile  = 16 << 20 // bytes read of one file of the suite
	maxAboutSteps = 400      // steps kept of one wire check
)

var suiteOperation = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

// fetchAbout reads the scenarios of the checks in paths (id to file) from an
// archive of the suite at a commit. Nothing of the archive is written to disk.
func fetchAbout(repo, sha string, paths map[string]string) (map[string]*About, error) {
	if !suiteRepoPattern.MatchString(repo) || !suiteCommit.MatchString(sha) {
		return nil, fmt.Errorf("unexpected repository %q or commit %q", repo, sha)
	}
	body, err := httpGet("https://codeload.github.com/"+repo+"/tar.gz/"+sha, "", false)
	if err != nil {
		return nil, err
	}
	return readAbout(body, paths)
}

func readAbout(archive []byte, paths map[string]string) (map[string]*About, error) {
	ids := map[string][]string{}
	for id, path := range paths {
		ids[path] = append(ids[path], id)
	}
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	out := map[string]*About{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		// Every name starts with the archive's own folder.
		_, rel, ok := strings.Cut(hdr.Name, "/")
		if !ok || len(ids[rel]) == 0 {
			continue
		}
		content, err := io.ReadAll(io.LimitReader(tr, maxSuiteFile))
		if err != nil {
			return nil, err
		}
		var about *About
		if strings.HasSuffix(rel, ".json") {
			about = wireAbout(content)
		} else {
			about = behavioralAbout(content)
		}
		if about == nil {
			continue
		}
		for _, id := range ids[rel] {
			out[id] = about
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the suite's archive describes no checks")
	}
	return out, nil
}

func wireAbout(content []byte) *About {
	var doc struct {
		Task     string `json:"task"`
		Metadata struct {
			Service string `json:"service"`
		} `json:"metadata"`
		Steps []struct {
			Phase     string `json:"phase"`
			Service   string `json:"service"`
			Operation string `json:"operation"`
		} `json:"steps"`
	}
	if json.Unmarshal(content, &doc) != nil {
		return nil
	}
	about := &About{Text: cleanText(doc.Task)}
	for _, step := range doc.Steps {
		if len(about.Steps) == maxAboutSteps {
			break
		}
		if !suiteOperation.MatchString(step.Operation) {
			continue
		}
		code := "o"
		switch step.Phase {
		case "setup":
			code = "s"
		case "task":
			code = "t"
		case "teardown":
			code = "d"
		}
		op := step.Operation
		if step.Service != "" && step.Service != doc.Metadata.Service && suiteOperation.MatchString(step.Service) {
			op = step.Service + ":" + op
		}
		about.Steps = append(about.Steps, code+op)
	}
	if about.Text == "" && len(about.Steps) == 0 {
		return nil
	}
	return about
}

// behavioralAbout takes the docstring of the check's run function: the
// file's own docstring is only the check's name.
func behavioralAbout(content []byte) *About {
	src := string(content)
	start := strings.Index(src, "\ndef run(")
	if start < 0 {
		return nil
	}
	src = src[start:]
	// The docstring is the first statement of the body, after the signature.
	colon := strings.Index(src, ":\n")
	if colon < 0 {
		return nil
	}
	body := strings.TrimLeft(src[colon+2:], " \t\r\n")
	for _, quote := range []string{`"""`, `'''`} {
		if rest, ok := strings.CutPrefix(body, quote); ok {
			if text, _, ok := strings.Cut(rest, quote); ok {
				if text = cleanText(text); text != "" {
					return &About{Text: text}
				}
			}
		}
	}
	return nil
}

// cleanText puts a text on one line, without control characters, and cuts
// it short when it is very long.
func cleanText(text string) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if runes := []rune(text); len(runes) > maxAboutText {
		text = strings.TrimSpace(string(runes[:maxAboutText-1])) + "…"
	}
	return text
}

// applyAbout gives every check the scenario read for it. A check whose file
// says nothing gets an empty one, so that its file is not read again until
// the suite changes; a check without a file gets none.
func applyAbout(state *State, about map[string]*About) {
	for id, unit := range state.Units {
		unit.About = about[id]
		if unit.About == nil && unit.Path != "-" {
			unit.About = &About{}
		}
	}
}

// needsAbout is whether a check named in the suite lacks its scenario, as
// when the suite gained checks since its archive was read.
func needsAbout(state *State) bool {
	for _, unit := range state.Units {
		if unit.About == nil && unit.Path != "-" && unit.lastCode() != absent {
			return true
		}
	}
	return false
}
