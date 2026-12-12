// Command minify writes a copy of the site that is smaller to send: HTML,
// CSS and JavaScript are minified; every other file (the data, above all) is
// linked or copied as it is. The sources in site/ stay readable; only the
// copy is deployed.
//
//	go run ./cmd/minify -src site -out dist
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tdewolff/minify/v2"
	"github.com/tdewolff/minify/v2/css"
	"github.com/tdewolff/minify/v2/html"
	"github.com/tdewolff/minify/v2/js"
)

// mediaTypes maps the extensions that are minified to their minifier.
var mediaTypes = map[string]string{
	".html": "text/html",
	".css":  "text/css",
	".js":   "application/javascript",
}

func newMinifier() *minify.M {
	m := minify.New()
	// Keep <html>, <head> and <body> and all closing tags: the pages rely on
	// nothing unusual, but a predictable tree is worth a few bytes.
	m.Add("text/html", &html.Minifier{KeepDocumentTags: true, KeepEndTags: true, KeepQuotes: true})
	m.Add("text/css", &css.Minifier{})
	m.Add("application/javascript", &js.Minifier{})
	return m
}

// build minifies src into out and returns the bytes of the minified kinds
// before and after.
func build(src, out string) (before, after int64, err error) {
	m := newMinifier()
	err = filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(out, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", path)
		}
		mediaType, ok := mediaTypes[strings.ToLower(filepath.Ext(path))]
		if !ok {
			return link(path, target)
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		small, err := m.Bytes(mediaType, source)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		before += int64(len(source))
		after += int64(len(small))
		return os.WriteFile(target, small, 0o644)
	})
	return before, after, err
}

// link makes target the same file as path, without copying where the file
// system allows it: the data is tens of megabytes in thousands of files.
func link(path, target string) error {
	if err := os.Link(path, target); err == nil {
		return nil
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func run(src, out string) error {
	if out == "" {
		return errors.New("-out is required")
	}
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	outAbs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	// Writing into the sources, or a directory around them, would destroy them.
	if outAbs == srcAbs || strings.HasPrefix(outAbs, srcAbs+string(filepath.Separator)) ||
		strings.HasPrefix(srcAbs, outAbs+string(filepath.Separator)) {
		return fmt.Errorf("-out %s must be outside -src %s and not contain it", out, src)
	}
	if entries, err := os.ReadDir(outAbs); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s exists and is not empty; remove it first", out)
	}
	before, after, err := build(srcAbs, outAbs)
	if err != nil {
		return err
	}
	fmt.Printf("minified HTML, CSS and JavaScript: %d -> %d bytes\n", before, after)
	return nil
}

func main() {
	src := flag.String("src", "site", "directory with the site's sources")
	out := flag.String("out", "", "directory to write the minified copy to (must not exist or be empty)")
	flag.Parse()
	if err := run(*src, *out); err != nil {
		fmt.Fprintln(os.Stderr, "minify:", err)
		os.Exit(1)
	}
}
