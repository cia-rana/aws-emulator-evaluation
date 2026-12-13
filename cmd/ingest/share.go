package main

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// A page to share per version, v/<tag>/: the sites that show a picture and
// a summary beside a link do not run scripts, and the overview's address
// with ?v=<tag> gives them the same page for every version. This one names
// the version in its address and in its tags, and sends a reader on to the
// overview of that version.

// sharePage writes the page for version idx of versions.
func sharePage(siteURL string, versions []versionOut, timelines map[string][][4]int, idx int) string {
	v := versions[idx]
	total := v.P + v.F + v.S
	rate := "no checks"
	if total > 0 {
		r := cardRate(v.P, total)
		rate = fmt.Sprintf("%d.%03d%% of checks pass", r/1000, r%1000)
	}
	tag := url.PathEscape(v.Tag)
	page := siteURL + "v/" + tag + "/"
	target := "../../?v=" + url.QueryEscape(v.Tag)
	title := fmt.Sprintf("AWS Emulator %s: %s", v.Tag, rate)
	published := v.PublishedAt
	if len(published) >= 10 {
		published = published[:10]
	}
	description := fmt.Sprintf("%s of %s checks pass across %s services in the AWS Emulator %s, released %s.",
		thousands(v.P), thousands(total), thousands(servicesAt(timelines, idx)), v.Tag, published)

	var b strings.Builder
	line := func(format string, args ...any) {
		escaped := make([]any, len(args))
		for i, arg := range args {
			escaped[i] = html.EscapeString(fmt.Sprint(arg))
		}
		fmt.Fprintf(&b, format+"\n", escaped...)
	}
	line(`<!DOCTYPE html>`)
	line(`<html lang="en">`)
	line(`<head>`)
	line(`<meta charset="utf-8">`)
	line(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; base-uri 'none'; form-action 'none'">`)
	line(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	line(`<meta name="robots" content="noindex">`)
	line(`<meta http-equiv="refresh" content="0; url=%s">`, target)
	line(`<title>%s · AWS Emulator Evaluation</title>`, title)
	line(`<meta name="description" content="%s">`, description)
	line(`<meta property="og:url" content="%s">`, page)
	line(`<meta property="og:type" content="website">`)
	line(`<meta property="og:site_name" content="AWS Emulator Evaluation">`)
	line(`<meta property="og:title" content="%s">`, title)
	line(`<meta property="og:description" content="%s">`, description)
	if hasCard(idx, len(versions)) {
		line(`<meta property="og:image" content="%s">`, siteURL+"data/cards/"+tag+".png")
		line(`<meta property="og:image:type" content="image/png">`)
		line(`<meta property="og:image:width" content="%s">`, cardW)
		line(`<meta property="og:image:height" content="%s">`, cardH)
		line(`<meta property="og:image:alt" content="%s">`,
			fmt.Sprintf("The share of checks the AWS Emulator %s passes, as a figure and a ring.", v.Tag))
		line(`<meta name="twitter:card" content="summary_large_image">`)
	} else {
		line(`<meta name="twitter:card" content="summary">`)
	}
	line(`</head>`)
	line(`<body>`)
	line(`<p><a href="%s">%s</a></p>`, target, "Open "+v.Tag+" on AWS Emulator Evaluation")
	line(`</body>`)
	line(`</html>`)
	return b.String()
}

// writeSharePages writes dir/<tag>/index.html for every version.
func writeSharePages(dir, siteURL string, versions []versionOut, timelines map[string][][4]int) error {
	if !strings.HasPrefix(siteURL, "https://") {
		return fmt.Errorf("site URL must start with https://: %q", siteURL)
	}
	siteURL = strings.TrimSuffix(siteURL, "/") + "/"
	for idx, v := range versions {
		// Tags come from another repository and name directories here.
		if !fileSafeTag.MatchString(v.Tag) {
			continue
		}
		path := filepath.Join(dir, v.Tag, "index.html")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(sharePage(siteURL, versions, timelines, idx)), 0o644); err != nil {
			return err
		}
	}
	return nil
}
