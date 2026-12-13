package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMinifiesTextAndKeepsTheRest(t *testing.T) {
	root := t.TempDir()
	src, out := filepath.Join(root, "site"), filepath.Join(root, "dist")
	page := "<!doctype html>\n<html lang=\"en\">\n  <head>\n    <!-- a comment -->\n    <title>T</title>\n    <link rel=\"stylesheet\" href=\"assets/style.css\">\n    <script defer src=\"assets/app.js\"></script>\n  </head>\n  <body>\n    <p class=\"a b\">Hello,   world</p>\n  </body>\n</html>\n"
	script := "(function () {\n  \"use strict\";\n  // comment\n  const longName = 1 + 2;\n  window.result = longName;\n})();\n"
	data := "{ \"keep\":   \"as is\" }\n"
	write(t, filepath.Join(src, "index.html"), page)
	write(t, filepath.Join(src, "assets", "app.js"), script)
	write(t, filepath.Join(src, "assets", "style.css"), "a {\n  color: #ff0000;\n}\n")
	write(t, filepath.Join(src, "data", "x.json"), data)

	if err := run(src, out, ""); err != nil {
		t.Fatal(err)
	}
	html := read(t, filepath.Join(out, "index.html"))
	if strings.Contains(html, "a comment") || strings.Contains(html, "\n  ") {
		t.Errorf("HTML not minified: %q", html)
	}
	for _, want := range []string{"<html lang=\"en\">", "</body>", "</html>", "class=\"a b\"", "Hello, world"} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML lost %q: %q", want, html)
		}
	}
	// Scripts and styles are referred to by the hash of what was written.
	for _, name := range []string{"assets/app.js", "assets/style.css"} {
		sum := sha256.Sum256([]byte(read(t, filepath.Join(out, filepath.FromSlash(name)))))
		want := name + "?h=" + hex.EncodeToString(sum[:])[:16] + "\""
		if !strings.Contains(html, want) {
			t.Errorf("HTML lacks %q: %q", want, html)
		}
	}
	js := read(t, filepath.Join(out, "assets", "app.js"))
	if strings.Contains(js, "comment") || strings.Contains(js, "longName") || !strings.Contains(js, "window.result") {
		t.Errorf("JavaScript not minified as expected: %q", js)
	}
	if css := read(t, filepath.Join(out, "assets", "style.css")); css != "a{color:red}" {
		t.Errorf("CSS: %q", css)
	}
	if got := read(t, filepath.Join(out, "data", "x.json")); got != data {
		t.Errorf("data changed: %q", got)
	}
	if got := read(t, filepath.Join(src, "assets", "app.js")); got != script {
		t.Errorf("source changed: %q", got)
	}
}

func TestExcludeLeavesPathsOut(t *testing.T) {
	root := t.TempDir()
	src, out := filepath.Join(root, "site"), filepath.Join(root, "dist")
	write(t, filepath.Join(src, "index.html"), "<p>x</p>")
	write(t, filepath.Join(src, "data", "services", "s3.json"), "{}")
	write(t, filepath.Join(src, "data", "base", "s3.json"), "{}")
	write(t, filepath.Join(src, "data", "summary.json"), "{}")
	if err := run(src, out, "", "data/services/", "data/summary.json"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"index.html": true, "data/base/s3.json": true,
		"data/services": false, "data/services/s3.json": false, "data/summary.json": false,
	} {
		_, err := os.Stat(filepath.Join(out, filepath.FromSlash(name)))
		if (err == nil) != want {
			t.Errorf("%s: present=%v, want %v", name, err == nil, want)
		}
	}
}

func TestUnknownAssetIsAnError(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "site")
	write(t, filepath.Join(src, "index.html"), "<script src=\"assets/missing.js\"></script>")
	if err := run(src, filepath.Join(root, "dist"), ""); err == nil || !strings.Contains(err.Error(), "assets/missing.js") {
		t.Errorf("want an error naming the file, got %v", err)
	}
}

func TestRefusesToOverwrite(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "site")
	write(t, filepath.Join(src, "index.html"), "<p>x</p>")
	for _, out := range []string{"", src, filepath.Join(src, "dist"), root} {
		if err := run(src, out, ""); err == nil {
			t.Errorf("out=%q: want an error", out)
		}
	}
	full := filepath.Join(root, "full")
	write(t, filepath.Join(full, "keep.txt"), "x")
	if err := run(src, full, ""); err == nil {
		t.Error("non-empty output directory: want an error")
	}
	if got := read(t, filepath.Join(src, "index.html")); got != "<p>x</p>" {
		t.Errorf("source changed: %q", got)
	}
}

func TestCardPointsPagesAtTheLatestCard(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "site")
	write(t, filepath.Join(src, "index.html"),
		"<!doctype html><html lang=\"en\"><head><title>T</title>"+
			"<meta property=\"og:image\" content=\"https://example.test/data/card.png\"></head><body></body></html>\n")
	write(t, filepath.Join(src, "data", "card.png"), "png")
	write(t, filepath.Join(src, "data", "cards", "v1.2.png"), "png")

	out := filepath.Join(root, "dist")
	if err := run(src, out, "data/cards/v1.2.png"); err != nil {
		t.Fatal(err)
	}
	if html := read(t, filepath.Join(out, "index.html")); !strings.Contains(html, "https://example.test/data/cards/v1.2.png") {
		t.Errorf("card not replaced: %q", html)
	}
	// Only a card that is there, under data/cards, is accepted.
	for i, card := range []string{"data/cards/v9.png", "data/card.png", "data/cards/../card.png", "data/cards/a\"b.png"} {
		if err := run(src, filepath.Join(root, fmt.Sprint("bad", i)), card); err == nil {
			t.Errorf("%q accepted", card)
		}
	}
}
