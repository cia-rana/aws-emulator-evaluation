package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testSuite = "0123456789abcdef0123456789abcdef01234567"

func TestReadManifest(t *testing.T) {
	body := strings.Join([]string{
		`{"id": "dynamodb.a", "kind": "behavioral", "path": "behavioral/dynamodb/check_a.py",` +
			` "operations": ["dynamodb:Query", "iam:CreateRole", "dynamodb:Query", "bad op", "x:<y>"]}`,
		`{"id": "w-one", "kind": "wire", "path": "wire/dynamodb/one.json", "labels": ["x"]}`,
		``,
		// Paths outside the suite's two folders, or climbing out of them, are dropped.
		`{"id": "up", "path": "behavioral/../../etc/passwd.py"}`,
		`{"id": "abs", "path": "/behavioral/x.py"}`,
		`{"id": "other", "path": "src/runner.py"}`,
		`{"id": "url", "path": "behavioral/x.py?raw=1"}`,
		`{"id": "", "path": "behavioral/x/check_y.py"}`,
	}, "\n")
	paths, ops, err := readManifest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"dynamodb.a": "behavioral/dynamodb/check_a.py", "w-one": "wire/dynamodb/one.json"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("got %v, want %v", paths, want)
	}
	// Each operation once, and none of an unexpected form.
	if want := map[string][]string{"dynamodb.a": {"dynamodb:Query", "iam:CreateRole"}}; !reflect.DeepEqual(ops, want) {
		t.Errorf("operations: got %v, want %v", ops, want)
	}
	if _, _, err := readManifest([]byte("{not json\n")); err == nil {
		t.Error("a broken line was accepted")
	}
	if _, _, err := readManifest([]byte(`{"id": "x", "path": "elsewhere/x.py"}`)); err == nil {
		t.Error("a manifest naming no checks was accepted")
	}
}

func TestSuitePathsAreStoredAndKept(t *testing.T) {
	dir := t.TempDir()
	// A folder an earlier version wrote goes.
	if err := os.MkdirAll(filepath.Join(dir, "issues"), 0o755); err != nil {
		t.Fatal(err)
	}
	state := build([]rawUnit{check("dynamodb.a", "pass", ddb), check("gone", "fail", ddb, s3)})
	applySuite(state, testSuite, map[string]string{"dynamodb.a": "behavioral/dynamodb/check_a.py"}, nil)
	if err := saveState(state, dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "issues")); !os.IsNotExist(err) {
		t.Errorf("the issues folder was kept: %v", err)
	}
	var index indexDoc
	if err := readJSON(filepath.Join(dir, "index.json"), &index); err != nil {
		t.Fatal(err)
	}
	if index.Suite != testSuite {
		t.Errorf("index names suite %q", index.Suite)
	}
	var base serviceDoc
	if err := readJSON(filepath.Join(dir, "base", "dynamodb.json"), &base); err != nil {
		t.Fatal(err)
	}
	var tail serviceTail
	if err := readJSON(filepath.Join(dir, "tail", "dynamodb.json"), &tail); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, unit := range append(base.Units, tail.N...) {
		got[unit.ID] = unit.P
	}
	if want := map[string]string{"dynamodb.a": "", "gone": "-"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paths in the page data: got %v, want %v", got, want)
	}

	loaded, err := loadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Suite != testSuite || loaded.Units["dynamodb.a"].Path != "" ||
		loaded.Units["gone"].Path != "-" {
		t.Errorf("read back suite %q, paths %q and %q", loaded.Suite,
			loaded.Units["dynamodb.a"].Path, loaded.Units["gone"].Path)
	}
}

// Cases from the suite's manifest: each kind of name, and the ones that
// follow no rule.
func TestShortPathsReadBack(t *testing.T) {
	cases := []struct{ id, kind, path, short string }{
		{"accessanalyzer.archive-rule-lifecycle-crud", "b",
			"behavioral/accessanalyzer/check_archive_rule_lifecycle_crud.py", ""},
		{"acm.op-contract-delete-certificate", "b",
			"behavioral/acm/check_delete_certificate_contract.py", "behavioral/acm/check_delete_certificate_contract.py"},
		{"apigateway-catalog-get-sdk-type", "w", "wire/apigateway/get-sdk-type.json", "apigateway:19"},
		{"attribute-names-are-case-sensitive", "w", "wire/dynamodb/attribute-names-are-case-sensitive.json", "dynamodb:0"},
		{"asg-filter-name-xml-character-range", "w",
			"wire/autoscaling/describe-groups-filter-name-outside-xml-character-range-refused.json",
			"wire/autoscaling/describe-groups-filter-name-outside-xml-character-range-refused.json"},
		// A file whose name ends the id, but not at a hyphen.
		{"x-abc", "w", "wire/x/bc.json", "wire/x/bc.json"},
		{"retired.check", "b", "", "-"},
		{"retired-wire", "w", "", "-"},
	}
	for _, c := range cases {
		short := shortPath(c.id, c.path)
		if short != c.short {
			t.Errorf("%s: short %q, want %q", c.id, short, c.short)
		}
		if back := longPath(c.id, c.kind, short); back != c.path {
			t.Errorf("%s: read back %q, want %q", c.id, back, c.path)
		}
	}
}
