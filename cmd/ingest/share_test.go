package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestServicesAtCountsAsForTheLatest(t *testing.T) {
	timelines := map[string][][4]int{
		"a": {{0, 3, 1, 0}},
		"b": {{0, 2, 0, 0}, {4, 0, 0, 0}}, // all its checks removed in version 4
		"c": {{2, 0, 0, 1}},               // checks from version 2 on
	}
	for idx, want := range []int{2, 2, 3, 3, 2, 2} {
		if got := servicesAt(timelines, idx); got != want {
			t.Errorf("version %d: got %d, want %d", idx, got, want)
		}
	}
	if servicesAt(timelines, 5) != servicesWithChecks(timelines) {
		t.Error("the latest version counts differently")
	}
}

func TestSharePages(t *testing.T) {
	defer func(old int) { cardKeep = old }(cardKeep)
	cardKeep = 3
	versions := make([]versionOut, cardKeep+2)
	for i := range versions {
		versions[i] = versionOut{Version: Version{Tag: "v0." + strconv.Itoa(i), PublishedAt: "2026-12-12T06:07:08Z"}, P: 2, F: 1}
	}
	versions[1].Tag = "../escape"
	versions[2].Tag = `v<b>"&`
	last := len(versions) - 1
	versions[last].Tag = "v1.0.9"
	timelines := map[string][][4]int{"s": {{0, 2, 1, 0}}}

	dir := t.TempDir()
	if err := writeSharePages(dir, "https://example.test/site", versions, timelines); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape")); err == nil {
		t.Fatal("a tag wrote outside the directory")
	}
	page, err := os.ReadFile(filepath.Join(dir, "v1.0.9", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<meta property="og:url" content="https://example.test/site/v/v1.0.9/">`,
		`<meta property="og:title" content="AWS Emulator v1.0.9: 66.667% of checks pass">`,
		`<meta property="og:image" content="https://example.test/site/data/cards/v1.0.9.png">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<meta property="og:image:width" content="1200">`,
		`<meta property="og:image:height" content="630">`,
		`<meta http-equiv="refresh" content="0; url=../../?v=v1.0.9">`,
		`2 of 3 checks pass across 1 services in the AWS Emulator v1.0.9, released 2026-12-12.`,
		`<a href="../../?v=v1.0.9">`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("lacks %s", want)
		}
	}
	// The oldest versions have no card of their own: no picture then.
	old, err := os.ReadFile(filepath.Join(dir, versions[0].Tag, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(old), "og:image") || !strings.Contains(string(old), `content="summary"`) {
		t.Errorf("old version: %s", old)
	}
	// Text from the tag is escaped, though such a tag gets no page.
	escaped := sharePage("https://example.test/", versions, timelines, 2)
	if strings.Contains(escaped, "<b>") || !strings.Contains(escaped, "v&lt;b&gt;&#34;&amp;") {
		t.Errorf("not escaped: %s", escaped)
	}
	if _, err := os.Stat(filepath.Join(dir, versions[2].Tag)); err == nil {
		t.Error("an unsafe tag got a page")
	}
	if err := writeSharePages(dir, "http://example.test/", versions, timelines); err == nil {
		t.Error("a site URL without https was accepted")
	}
}

func TestCardsAreKeptForTheLatestVersionsAndCopied(t *testing.T) {
	defer func(old int) { cardKeep = old }(cardKeep)
	cardKeep = 3
	versions := make([]versionOut, cardKeep+1)
	for i := range versions {
		versions[i] = versionOut{Version: Version{Tag: "v" + strconv.Itoa(i)}, P: i, F: 1}
	}
	timelines := map[string][][4]int{"s": {{0, 1, 1, 0}}}
	dir := filepath.Join(t.TempDir(), "cards")
	if err := writeCards(dir, versions, timelines); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != cardKeep {
		t.Fatalf("%d cards", len(files))
	}
	if _, err := os.Stat(filepath.Join(dir, "v0.png")); err == nil {
		t.Error("the oldest version kept a card")
	}
	// card.png is the latest version's card, byte for byte.
	path := filepath.Join(filepath.Dir(dir), "card.png")
	if err := writeCard(path, dir, versions, 1); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(path)
	b, _ := os.ReadFile(filepath.Join(dir, "v"+strconv.Itoa(cardKeep)+".png"))
	if len(a) == 0 || string(a) != string(b) {
		t.Error("card.png is not the latest card")
	}
}

func TestOptimizerFailureIsAnError(t *testing.T) {
	defer func(old string) { pngOptimizer = old }(pngOptimizer)
	pngOptimizer = "false"
	if err := optimizePNG([]string{"x.png"}); err == nil {
		t.Error("a failing optimizer went unnoticed")
	}
	pngOptimizer = ""
	if err := optimizePNG([]string{"x.png"}); err != nil {
		t.Error(err)
	}
}

