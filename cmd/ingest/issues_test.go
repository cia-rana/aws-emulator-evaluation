package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

func writeIssueFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func sampleIssues(t *testing.T) string {
	root := filepath.Join(t.TempDir(), "issues")
	writeIssueFiles(t, root, map[string]string{
		"things-that-do-not-work/20261201T000000Z-old-open.md": "Issue-Severity: HIGH\n" +
			"Issue-Trace-Ids: a.one b.two\nIssue-Key: a.one|x\n\n# An   old open problem\n\nBody naming c.three.\n",
		"things-that-do-not-work/20261205T000000Z-new-open.md": "Issue-Trace: a.one\nIssue-Trace-Ids: a.one\n\n# New open\n",
		"things-that-now-work/20261210T000000Z-fixed.md":       "Issue-Trace-Ids: b.two\n\n# Fixed <b>later</b>\n",
		// No checks named: left out.
		"things-that-now-work/20261211T000000Z-none.md": "Issue-Severity: LOW\n\n# Nothing\n",
		// Names outside the expected form, and other folders, are not read.
		"things-that-now-work/.hidden.md":                   "Issue-Trace-Ids: a.one\n\n# Hidden\n",
		"things-that-now-work/notes.txt":                    "Issue-Trace-Ids: a.one\n\n# Text\n",
		"elsewhere/20261212T000000Z-elsewhere.md":           "Issue-Trace-Ids: a.one\n\n# Elsewhere\n",
		"things-that-now-work/20261213T000000Z-no-title.md": "Issue-Trace-Ids: c.three\n",
	})
	// A link could point anywhere, so it is not followed.
	secret := filepath.Join(t.TempDir(), "secret.md")
	writeIssueFiles(t, filepath.Dir(secret), map[string]string{"secret.md": "Issue-Trace-Ids: a.one\n\n# Secret\n"})
	if err := os.Symlink(secret, filepath.Join(root, "things-that-now-work", "20261214T000000Z-link.md")); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestReadIssues(t *testing.T) {
	issues, err := readIssues(sampleIssues(t), testCommit)
	if err != nil {
		t.Fatal(err)
	}
	want := []issueRef{
		{true, "20261205T000000Z-new-open", "New open"},
		{true, "20261201T000000Z-old-open", "An old open problem"},
		{false, "20261213T000000Z-no-title", ""},
		{false, "20261210T000000Z-fixed", "Fixed <b>later</b>"},
	}
	if !reflect.DeepEqual(issues.Files, want) {
		t.Fatalf("files:\n got %+v\nwant %+v", issues.Files, want)
	}
	wantUnits := map[string][]int{"a.one": {0, 1}, "b.two": {1, 3}, "c.three": {2}}
	if !reflect.DeepEqual(issues.ByUnit, wantUnits) {
		t.Fatalf("by unit: got %v, want %v", issues.ByUnit, wantUnits)
	}

	doc := issues.forUnits([]string{"b.two", "zz.none"})
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	wantDoc := `{"c":"` + testCommit + `","f":[[1,"20261201T000000Z-old-open","An old open problem"],` +
		`[0,"20261210T000000Z-fixed","Fixed \u003cb\u003elater\u003c/b\u003e"]],"u":{"b.two":[0,1]}}`
	if string(raw) != wantDoc {
		t.Fatalf("doc:\n got %s\nwant %s", raw, wantDoc)
	}

	if _, err := readIssues(t.TempDir(), "main"); err == nil {
		t.Error("a commit that is not a hash was accepted")
	}
}

func TestIssueTitleIsShortened(t *testing.T) {
	long := strings.Repeat("word ", 100)
	got := issueTitle(long)
	if n := len([]rune(got)); n != issueTitleMax || !strings.HasSuffix(got, "…") {
		t.Fatalf("got %d runes: %q", n, got)
	}
	if got := issueTitle("a\tb  c\xff"); got != "a b c" {
		t.Fatalf("got %q", got)
	}
}

func TestFetchIssuesFromARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	writeIssueFiles(t, repo, map[string]string{
		"issues/things-that-do-not-work/20261201T000000Z-open.md": "Issue-Trace-Ids: a.one\n\n# Open\n",
		"services/big.rs": "not fetched\n",
	})
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	git("add", "-A")
	git("commit", "--quiet", "-m", "issues")
	head := git("rev-parse", "HEAD")

	issues, err := fetchIssues(repo)
	if err != nil {
		t.Fatal(err)
	}
	if issues.Commit != head || len(issues.Files) != 1 || issues.Files[0].Title != "Open" {
		t.Fatalf("got %+v", issues)
	}
}

func TestSaveStateWritesIssues(t *testing.T) {
	dir := t.TempDir()
	state := build([]rawUnit{check("a.one", "pass", ddb), check("b.two", "fail", ddb, s3)})
	issues, err := readIssues(sampleIssues(t), testCommit)
	if err != nil {
		t.Fatal(err)
	}
	state.Issues = issues
	if err := saveState(state, dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	var index indexDoc
	if err := readJSON(filepath.Join(dir, "index.json"), &index); err != nil {
		t.Fatal(err)
	}
	for _, svc := range index.Services {
		var doc issueDoc
		if err := readJSON(filepath.Join(dir, "issues", svc.Slug+".json"), &doc); err != nil {
			t.Fatal(err)
		}
		if svc.IH == "" || doc.C != testCommit {
			t.Fatalf("%s: hash %q, commit %q", svc.Slug, svc.IH, doc.C)
		}
		if len(doc.U["b.two"]) != 2 {
			t.Errorf("%s: b.two has %v", svc.Slug, doc.U["b.two"])
		}
	}

	// Without issues the folder goes, and the index names none.
	state.Issues = nil
	if err := saveState(state, dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "issues")); !os.IsNotExist(err) {
		t.Errorf("issues folder kept: %v", err)
	}
}
