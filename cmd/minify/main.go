// Command minify writes a copy of the site that is smaller to send: HTML,
// CSS and JavaScript are minified; every other file (the data, above all) is
// linked or copied as it is. The sources in site/ stay readable; only the
// copy is deployed.
//
//	go run ./cmd/minify -src site -out dist -exclude data/services
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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

// assetRef matches a script or style sheet that a page loads from assets/.
var assetRef = regexp.MustCompile(`(src|href)="(assets/[A-Za-z0-9._-]+\.(?:js|css))"`)

// build minifies src into out and returns the bytes of the minified kinds
// before and after. In the pages, every reference to a script or style sheet
// gets the hash of that file's content as ?h=, which makes the URL one whose
// content never changes: the service worker (site/sw.js) keeps those for good.
// cardRef is what -card may name: a card of one version, under data/cards.
var cardRef = regexp.MustCompile(`^data/cards/[A-Za-z0-9][A-Za-z0-9._-]*\.png$`)

func build(src, out string, exclude map[string]bool, card string) (before, after int64, err error) {
	m := newMinifier()
	hashes := map[string]string{} // "assets/x.js" -> hash of the minified file
	var pages []string
	minifyTo := func(path, target, mediaType string, edit func([]byte) ([]byte, error)) ([]byte, error) {
		source, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		before += int64(len(source))
		if edit != nil {
			if source, err = edit(source); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
		small, err := m.Bytes(mediaType, source)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		after += int64(len(small))
		return small, os.WriteFile(target, small, 0o644)
	}
	err = filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(out, rel)
		if exclude[filepath.ToSlash(rel)] {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", path)
		}
		mediaType, ok := mediaTypes[strings.ToLower(filepath.Ext(path))]
		switch {
		case !ok:
			return link(path, target)
		case mediaType == "text/html":
			pages = append(pages, rel) // after the files they refer to
			return nil
		}
		small, err := minifyTo(path, target, mediaType, nil)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(small)
		hashes[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])[:16]
		return nil
	})
	if err != nil {
		return before, after, err
	}
	for _, rel := range pages {
		addHashes := func(source []byte) ([]byte, error) {
			var missing error
			edited := assetRef.ReplaceAllFunc(source, func(match []byte) []byte {
				parts := assetRef.FindSubmatch(match)
				// Pages in a directory would need the path resolved; there are none.
				hash, ok := hashes[string(parts[2])]
				if !ok || strings.Contains(filepath.ToSlash(rel), "/") {
					missing = fmt.Errorf("cannot resolve %s", parts[2])
					return match
				}
				return []byte(fmt.Sprintf(`%s="%s?h=%s"`, parts[1], parts[2], hash))
			})
			if card != "" {
				// The pages point at the latest version's card by an address of
				// its own, which sites that keep pictures have not seen before.
				edited = bytes.ReplaceAll(edited, []byte("data/card.png"), []byte(card))
			}
			return edited, missing
		}
		if _, err := minifyTo(filepath.Join(src, rel), filepath.Join(out, rel), "text/html", addHashes); err != nil {
			return before, after, err
		}
	}
	return before, after, nil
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

func run(src, out, card string, exclude ...string) error {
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
	if card != "" {
		if !cardRef.MatchString(card) {
			return fmt.Errorf("-card %q is not a card under data/cards", card)
		}
		if _, err := os.Stat(filepath.Join(srcAbs, filepath.FromSlash(card))); err != nil {
			return fmt.Errorf("-card: %w", err)
		}
	}
	skip := map[string]bool{}
	for _, name := range exclude {
		if name = strings.Trim(filepath.ToSlash(name), "/"); name != "" {
			skip[name] = true
		}
	}
	before, after, err := build(srcAbs, outAbs, skip, card)
	if err != nil {
		return err
	}
	fmt.Printf("minified HTML, CSS and JavaScript: %d -> %d bytes\n", before, after)
	return nil
}

func main() {
	src := flag.String("src", "site", "directory with the site's sources")
	out := flag.String("out", "", "directory to write the minified copy to (must not exist or be empty)")
	exclude := flag.String("exclude", "", "comma-separated paths under -src to leave out of the copy")
	card := flag.String("card", "", "card the pages show beside links to them, instead of data/card.png (data/cards/<tag>.png)")
	flag.Parse()
	if err := run(*src, *out, *card, strings.Split(*exclude, ",")...); err != nil {
		fmt.Fprintln(os.Stderr, "minify:", err)
		os.Exit(1)
	}
}
