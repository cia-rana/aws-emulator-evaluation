package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The picture that social networks show beside a link to the site: the
// latest version's pass rate, as a figure and as a ring. Their crawlers do
// not run scripts, so it is drawn here and not by the pages.
const (
	cardW = 1200
	cardH = 630

	// The ring, on the right.
	ringX, ringY         = 942, 315
	ringOuter, ringInner = 178, 124
)

// The card is set in Inter (SIL Open Font License, see fonts/LICENSE.txt).
// The fonts are only used to draw the picture; the site does not serve them.
var (
	//go:embed fonts/Inter-ExtraBold.ttf
	cardBold []byte
	//go:embed fonts/Inter-Regular.ttf
	cardRegular []byte
)

// The colours of the light theme of the pages.
var (
	cardBg    = color.RGBA{0xff, 0xff, 0xff, 0xff}
	cardText  = color.RGBA{0x19, 0x19, 0x19, 0xff}
	cardMuted = color.RGBA{0x59, 0x59, 0x59, 0xff}
	cardPass  = color.RGBA{0x00, 0x9e, 0x73, 0xff}
	cardFail  = color.RGBA{0xd5, 0x5e, 0x00, 0xff}
	cardSkip  = color.RGBA{0x8d, 0x93, 0x9b, 0xff}
	cardHatch = color.RGBA{0xa0, 0x4b, 0x07, 0xff} // the failed colour under 28% of #191919, as on the pages
)

func cardFace(ttf []byte, size float64) (font.Face, error) {
	f, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}

// thousands writes n with commas: 58463 -> "58,463".
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// cardPNG draws the card for one version.
func cardPNG(v versionOut, services int) ([]byte, error) {
	return cardWith(v, services, cardBold, cardRegular)
}

// cardWith draws the card with the given fonts, for headings and for the rest.
func cardWith(v versionOut, services int, bold, regular []byte) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
	draw.Draw(img, img.Bounds(), image.NewUniform(cardBg), image.Point{}, draw.Src)

	text := func(ttf []byte, size float64, c color.Color, x, y int, s string) (int, error) {
		face, err := cardFace(ttf, size)
		if err != nil {
			return 0, err
		}
		defer face.Close()
		d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
		d.DrawString(s)
		return d.Dot.X.Round(), nil
	}

	const left = 80
	total := v.P + v.F + v.S
	// The rate as on the pages: the whole part large, the decimals smaller
	// on the same baseline.
	whole, decimals := "–", ""
	if total > 0 {
		r := cardRate(v.P, total)
		whole, decimals = fmt.Sprint(r/1000), fmt.Sprintf(".%03d%%", r%1000)
	}
	end, err := text(bold, 170, cardText, left-6, 376, whole)
	if err != nil {
		return nil, err
	}
	if _, err := text(bold, 102, cardText, end+4, 376, decimals); err != nil {
		return nil, err
	}
	steps := []struct {
		ttf  []byte
		size float64
		c    color.Color
		x, y int
		s    string
	}{
		{bold, 44, cardText, left, 134, "AWS Emulator Evaluation"},
		{regular, 30, cardMuted, left, 186, "Support status of every AWS service"},
		{regular, 34, cardMuted, left, 434, fmt.Sprintf("%s of %s checks pass", thousands(v.P), thousands(total))},
		{regular, 28, cardMuted, left, 540, fmt.Sprintf("%s  ·  %s services", v.Tag, thousands(services))},
	}
	for _, s := range steps {
		if _, err := text(s.ttf, s.size, s.c, s.x, s.y, s.s); err != nil {
			return nil, err
		}
	}

	// The ring: passed, failed, skipped, clockwise from the top, with a gap
	// between the parts. Angles are counted in hundredths of a degree.
	const full, gap = 36000, 150
	parts := []struct {
		n int
		c color.RGBA
	}{{v.P, cardPass}, {v.F, cardFail}, {v.S, cardSkip}}
	// A very small part still gets a width that can be seen; what the small
	// parts gain, the widest one gives up.
	const minW = 350 + gap
	widths := make([]int, len(parts))
	widest, sum := 0, 0
	for i, p := range parts {
		if p.n == 0 || total == 0 {
			continue
		}
		widths[i] = max(full*p.n/total, minW)
		sum += widths[i]
		if widths[i] > widths[widest] {
			widest = i
		}
	}
	if sum > 0 {
		widths[widest] += full - sum
	}
	var arcs []arc
	at := 0
	for i, p := range parts {
		if widths[i] == 0 {
			continue
		}
		end := at + widths[i] - gap
		if widths[i] == full {
			end = full // one part alone is a closed ring
		}
		arcs = append(arcs, arc{from: at, to: end, c: p.c, hatched: i == 1})
		at += widths[i]
	}
	ring(img, ringX, ringY, ringOuter, ringInner, arcs)

	// Stored with the few colours it is drawn in, a third of the size of
	// full colour and not to be told apart from it.
	small := image.NewPaletted(img.Bounds(), cardPalette())
	draw.Draw(small, small.Bounds(), img, image.Point{}, draw.Src)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, small); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// cardSteps is how many shades the smoothed edges get between a colour and
// what is next to it; more cost size and are not seen.
const cardSteps = 8

// cardPalette holds the card's colours and, for its smoothed edges, the
// shades between each of them and the background, and between the failed
// colour and its stripes.
func cardPalette() color.Palette {
	pal := color.Palette{cardBg}
	shades := func(a, b color.RGBA) {
		mix := func(x, y uint8, k int) uint8 {
			return uint8((int(x)*(cardSteps-k) + int(y)*k + cardSteps/2) / cardSteps)
		}
		for k := 1; k <= cardSteps; k++ {
			pal = append(pal, color.RGBA{mix(a.R, b.R, k), mix(a.G, b.G, k), mix(a.B, b.B, k), 0xff})
		}
	}
	for _, c := range []color.RGBA{cardText, cardMuted, cardPass, cardFail, cardSkip, cardHatch} {
		shades(cardBg, c)
	}
	shades(cardFail, cardHatch)
	return pal
}

// cardRate gives the pass rate in thousandths of a percent, as the pages
// show it: rounded, except that only a rate of exactly 100% reads as 100%.
func cardRate(passed, total int) int {
	r := (2*passed*100000 + total) / (2 * total)
	if r >= 100000 && passed < total {
		r = 99999
	}
	return r
}

// arc is one part of the ring, between two angles in hundredths of a
// degree, clockwise from the top.
type arc struct {
	from, to int
	c        color.RGBA
	hatched  bool
}

// ring draws the arcs between two radii around (cx, cy), with smoothed
// edges. A hatched arc carries the diagonal stripes that mark the failed
// part on the pages, so that it is told apart without relying on colour;
// the stripes are three times the pages' size, as the card's ring is.
func ring(img *image.RGBA, cx, cy, outer, inner int, arcs []arc) {
	const sub = 4 // samples per pixel and axis
	const period, stripe = 18.0, 6.0
	for y := cy - outer; y < cy+outer; y++ {
		for x := cx - outer; x < cx+outer; x++ {
			var r, g, b, n int
			for sy := 0; sy < sub; sy++ {
				for sx := 0; sx < sub; sx++ {
					dx := float64(x-cx) + (float64(sx)+0.5)/sub
					dy := float64(y-cy) + (float64(sy)+0.5)/sub
					d := math.Hypot(dx, dy)
					if d > float64(outer) || d < float64(inner) {
						continue
					}
					angle := math.Atan2(dx, -dy) * 18000 / math.Pi
					if angle < 0 {
						angle += 36000
					}
					// Stripes rising to the right, as on the pages, placed so that
					// one of them touches the inner circle on its upper left.
					u := math.Mod(dx+dy+float64(inner)*math.Sqrt2+1000*period, period)
					for _, a := range arcs {
						if angle < float64(a.from) || angle >= float64(a.to) {
							continue
						}
						c := a.c
						if a.hatched && u >= period-stripe {
							c = cardHatch
						}
						r, g, b, n = r+int(c.R), g+int(c.G), b+int(c.B), n+1
						break
					}
				}
			}
			if n == 0 {
				continue
			}
			rest := sub*sub - n
			old := img.RGBAAt(x, y)
			img.SetRGBA(x, y, color.RGBA{
				uint8((r + int(old.R)*rest) / (sub * sub)),
				uint8((g + int(old.G)*rest) / (sub * sub)),
				uint8((b + int(old.B)*rest) / (sub * sub)),
				0xff,
			})
		}
	}
}

// servicesWithChecks counts the services that have checks in the latest
// version, which is what the overview lists: a service whose checks were
// all removed keeps its history but is no longer counted.
func servicesWithChecks(timelines map[string][][4]int) int {
	n := 0
	for _, t := range timelines {
		if len(t) == 0 {
			continue
		}
		if last := t[len(t)-1]; last[1]+last[2]+last[3] > 0 {
			n++
		}
	}
	return n
}

// servicesAt counts the services with checks in version idx, as
// servicesWithChecks does for the latest one.
func servicesAt(timelines map[string][][4]int, idx int) int {
	n := 0
	for _, t := range timelines {
		var last *[4]int
		for i := range t {
			if t[i][0] > idx {
				break
			}
			last = &t[i]
		}
		if last != nil && last[1]+last[2]+last[3] > 0 {
			n++
		}
	}
	return n
}

// cardKeep is for how many of the latest versions a card of their own is
// kept, at about 18 KB each; a page shared for an older version goes
// without a picture.
var cardKeep = 300 // a variable for the tests

// hasCard says whether version idx of n has a card in data/cards.
func hasCard(idx, n int) bool { return idx >= n-cardKeep }

// writeCards writes data/cards/<tag>.png for the latest versions. A card
// names its version in its address, so a site that keeps pictures by
// address never shows an older one for a newer version. A card there
// already is left alone: it is final.
func writeCards(dir string, versions []versionOut, timelines map[string][][4]int) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	wanted := map[string]bool{}
	var fresh []string
	for idx := range versions {
		tag := versions[idx].Tag
		if !hasCard(idx, len(versions)) || !fileSafeTag.MatchString(tag) {
			continue
		}
		name := tag + ".png"
		wanted[name] = true
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		data, err := cardPNG(versions[idx], servicesAt(timelines, idx))
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		fresh = append(fresh, path)
	}
	if err := optimizePNG(fresh); err != nil {
		return err
	}
	return removeStale(dir, wanted)
}

// pngOptimizer names oxipng (-png-optimizer), which stores a picture in
// fewer bytes without changing a pixel of it. Without it the cards are
// as Go writes them, a sixth larger.
var pngOptimizer string

// optimizePNG runs the optimizer once on the given pictures; it works on
// several at a time.
func optimizePNG(paths []string) error {
	if pngOptimizer == "" || len(paths) == 0 {
		return nil
	}
	// Level 2 with zopfli: as small as the highest level here, at a
	// twelfth of the time.
	args := append([]string{"--quiet", "--opt", "2", "--zopfli", "--strip", "safe", "--"}, paths...)
	cmd := exec.Command(pngOptimizer, args...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", pngOptimizer, err)
	}
	return nil
}

// writeCard writes the card of the latest version: a copy of its card in
// cards, when there is one.
func writeCard(path, cards string, versions []versionOut, services int) error {
	if len(versions) == 0 {
		return nil
	}
	latest := versions[len(versions)-1]
	if fileSafeTag.MatchString(latest.Tag) {
		if data, err := os.ReadFile(filepath.Join(cards, latest.Tag+".png")); err == nil {
			return os.WriteFile(path, data, 0o644)
		}
	}
	data, err := cardPNG(latest, services)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	return optimizePNG([]string{path})
}
