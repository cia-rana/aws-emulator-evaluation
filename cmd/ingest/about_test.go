package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// suiteArchive is a tar.gz of files under one folder, as GitHub serves a
// repository at a commit.
func suiteArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{Name: "suite-abc/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		hdr := &tar.Header{Name: "suite-abc/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const behavioralFile = `"""the-check."""
from x import y

CHECK = "the-check"


@tags("axis:happy-path")
def run(ctx) -> None:
    """Deleting an item
    makes it unreadable.
    """
    ctx.client("dynamodb")
`

const wireFile = `{
  "task": "Names differ\nonly in case.",
  "metadata": {"service": "dynamodb"},
  "steps": [
    {"phase": "setup", "service": "dynamodb", "operation": "CreateTable"},
    {"phase": "task", "service": "dynamodb", "operation": "PutItem"},
    {"phase": "task", "service": "sts", "operation": "GetCallerIdentity"},
    {"phase": "task", "service": "dynamodb", "operation": "<script>"},
    {"phase": "teardown", "service": "dynamodb", "operation": "DeleteTable"},
    {"phase": "cleanup", "service": "dynamodb", "operation": "DescribeTable"}
  ]
}`

func TestReadAbout(t *testing.T) {
	archive := suiteArchive(t, map[string]string{
		"behavioral/dynamodb/check_the_check.py": behavioralFile,
		"behavioral/dynamodb/check_no_doc.py":    "def run(ctx):\n    pass\n",
		"wire/dynamodb/names.json":               wireFile,
		"wire/dynamodb/broken.json":              "{",
		"README.md":                              "not a check",
	})
	got, err := readAbout(archive, map[string]string{
		"dynamodb.the-check": "behavioral/dynamodb/check_the_check.py",
		"dynamodb.no-doc":    "behavioral/dynamodb/check_no_doc.py",
		"dynamodb-names":     "wire/dynamodb/names.json",
		"dynamodb-broken":    "wire/dynamodb/broken.json",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]*About{
		"dynamodb.the-check": {Text: "Deleting an item makes it unreadable."},
		"dynamodb-names": {Text: "Names differ only in case.", Steps: []string{
			"sCreateTable", "tPutItem", "tsts:GetCallerIdentity", "dDeleteTable", "oDescribeTable"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if _, err := readAbout(suiteArchive(t, map[string]string{"README.md": "x"}),
		map[string]string{"a": "wire/a/b.json"}); err == nil {
		t.Error("an archive that describes no check was accepted")
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText(" a\tb\n\n c\x00d "); got != "a b c d" {
		t.Errorf("got %q", got)
	}
	long := cleanText(strings.Repeat("é", maxAboutText+10))
	if runes := []rune(long); len(runes) != maxAboutText || !strings.HasSuffix(long, "…") {
		t.Errorf("a long text is %d characters: %q…", len(runes), string(runes[:5]))
	}
}

func TestAboutIsStoredAndKept(t *testing.T) {
	dir := t.TempDir()
	state := build([]rawUnit{check("dynamodb.a", "pass", ddb), check("b", "fail", ddb, s3), check("gone", "fail", ddb)})
	applySuite(state, testSuite, map[string]string{
		"dynamodb.a": "behavioral/dynamodb/check_a.py", "b": "wire/dynamodb/b.json"},
		map[string][]string{"b": {"s3:PutObject", "dynamodb:PutItem"}, "dynamodb.a": {"dynamodb:PutItem"}})
	applyAbout(state, map[string]*About{"b": {Text: "B does it.", Steps: []string{"tPutItem"}}})
	if needsAbout(state) {
		t.Error("a check whose file says nothing is read again")
	}
	if state.Units["gone"].About != nil || state.Units["dynamodb.a"].About == nil {
		t.Error("a check without a file got a scenario, or one with a file none")
	}
	if err := saveState(state, dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	var about aboutDoc
	if err := readJSON(filepath.Join(dir, "about", "s3.json"), &about); err != nil {
		t.Fatal(err)
	}
	text := "B does it."
	want := aboutDoc{Ops: []string{"dynamodb:PutItem", "s3:PutObject"},
		C: map[string]aboutOut{"b": {X: &text, S: []string{"tPutItem"}, O: []int{0, 1}}}}
	if !reflect.DeepEqual(about, want) {
		t.Errorf("s3's scenarios: got %+v, want %+v", about, want)
	}
	// In dynamodb's file, the operations are numbered by its own list.
	var ddbAbout aboutDoc
	if err := readJSON(filepath.Join(dir, "about", "dynamodb.json"), &ddbAbout); err != nil {
		t.Fatal(err)
	}
	if got := ddbAbout.C["dynamodb.a"]; got.X == nil || *got.X != "" || !reflect.DeepEqual(got.O, []int{0}) {
		t.Errorf("dynamodb.a: got %+v", got)
	}
	var index indexDoc
	if err := readJSON(filepath.Join(dir, "index.json"), &index); err != nil {
		t.Fatal(err)
	}
	for _, svc := range index.Services {
		if svc.AH == "" {
			t.Errorf("%s has no scenario hash", svc.Slug)
		}
	}

	loaded, err := loadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Units["b"].About; got == nil || got.Text != "B does it." || !reflect.DeepEqual(got.Steps, []string{"tPutItem"}) {
		t.Errorf("read back %+v", got)
	}
	if got := loaded.Units["b"].Ops; !reflect.DeepEqual(got, []string{"dynamodb:PutItem", "s3:PutObject"}) {
		t.Errorf("read back operations %v", got)
	}
	if loaded.Units["dynamodb.a"].About == nil || needsAbout(loaded) {
		t.Error("the empty scenario was not kept, so the suite would be read again")
	}

	// Data from before scenarios were stored asks for them.
	if err := os.RemoveAll(filepath.Join(dir, "about")); err != nil {
		t.Fatal(err)
	}
	older, err := loadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !needsAbout(older) {
		t.Error("checks without scenarios do not ask for them")
	}
}
