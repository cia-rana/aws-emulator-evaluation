package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The picture that social networks show beside a link to the site: the
// latest version's pass rate, as a figure and as a bar. Their crawlers do
// not run scripts, so it is drawn here and not by the pages.
const (
	cardW = 1200
	cardH = 630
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
	// The rate, cut and not rounded, as on the pages: the whole part large,
	// the decimals smaller on the same baseline.
	whole, decimals := "–", ""
	if total > 0 {
		r := v.P * 100000 / total
		whole, decimals = fmt.Sprint(r/1000), fmt.Sprintf(".%03d%%", r%1000)
	}
	end, err := text(bold, 170, cardText, left-6, 372, whole)
	if err != nil {
		return nil, err
	}
	if _, err := text(bold, 102, cardText, end+4, 372, decimals); err != nil {
		return nil, err
	}
	steps := []struct {
		ttf  []byte
		size float64
		c    color.Color
		x, y int
		s    string
	}{
		{bold, 44, cardText, left, 120, "AWS Emulator Evaluation"},
		{regular, 30, cardMuted, left, 172, "Support status of every AWS service"},
		{regular, 34, cardMuted, left, 430, fmt.Sprintf("%s of %s checks pass", thousands(v.P), thousands(total))},
		{regular, 28, cardMuted, left, 572, fmt.Sprintf("%s  ·  %s services", v.Tag, thousands(services))},
	}
	for _, s := range steps {
		if _, err := text(s.ttf, s.size, s.c, s.x, s.y, s.s); err != nil {
			return nil, err
		}
	}

	// The bar: passed, failed, skipped, with a gap between the parts.
	const barY, barH, gap = 470, 36, 4
	barW := cardW - 2*left
	parts := []struct {
		n int
		c color.Color
	}{{v.P, cardPass}, {v.F, cardFail}, {v.S, cardSkip}}
	// A part is at least as wide as the rounding of the bar's ends, so that
	// a very small one at an end is rounded too and not cut away. What the
	// small parts gain, the widest one gives up.
	const minW = 10 + gap
	widths := make([]int, len(parts))
	widest, sum := 0, 0
	for i, p := range parts {
		if p.n == 0 || total == 0 {
			continue
		}
		widths[i] = max(barW*p.n/total, minW)
		sum += widths[i]
		if widths[i] > widths[widest] {
			widest = i
		}
	}
	widths[widest] += barW - sum
	x := left
	for i, p := range parts {
		if widths[i] == 0 {
			continue
		}
		rect := image.Rect(x, barY, x+widths[i]-gap, barY+barH)
		draw.Draw(img, rect, image.NewUniform(p.c), image.Point{}, draw.Src)
		if i == 1 {
			hatch(img, rect)
		}
		x += widths[i]
	}

	roundCorners(img, image.Rect(left, barY, left+barW-gap, barY+barH), 8)

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// hatch draws the diagonal stripes that mark the failed part on the pages,
// so that it is told apart without relying on colour. The stripes are
// three times the pages' size, as the card's bar is.
func hatch(img *image.RGBA, rect image.Rectangle) {
	const period, width = 18, 6
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if ((x+y)%period+period)%period >= period-width {
				img.SetRGBA(x, y, cardHatch)
			}
		}
	}
}

// roundCorners gives rect rounded corners of radius r by painting what
// lies outside them in the background colour, with smoothed edges.
func roundCorners(img *image.RGBA, rect image.Rectangle, r int) {
	const sub = 4 // samples per pixel and axis
	for _, c := range []struct{ x0, y0, cx, cy int }{
		{rect.Min.X, rect.Min.Y, rect.Min.X + r, rect.Min.Y + r},
		{rect.Max.X - r, rect.Min.Y, rect.Max.X - r, rect.Min.Y + r},
		{rect.Min.X, rect.Max.Y - r, rect.Min.X + r, rect.Max.Y - r},
		{rect.Max.X - r, rect.Max.Y - r, rect.Max.X - r, rect.Max.Y - r},
	} {
		for y := c.y0; y < c.y0+r; y++ {
			for x := c.x0; x < c.x0+r; x++ {
				outside := 0
				for sy := 0; sy < sub; sy++ {
					for sx := 0; sx < sub; sx++ {
						dx := float64(x) + (float64(sx)+0.5)/sub - float64(c.cx)
						dy := float64(y) + (float64(sy)+0.5)/sub - float64(c.cy)
						if dx*dx+dy*dy > float64(r*r) {
							outside++
						}
					}
				}
				if outside == 0 {
					continue
				}
				old := img.RGBAAt(x, y)
				mix := func(from, to uint8) uint8 {
					return uint8((int(from)*(sub*sub-outside) + int(to)*outside) / (sub * sub))
				}
				img.SetRGBA(x, y, color.RGBA{mix(old.R, cardBg.R), mix(old.G, cardBg.G), mix(old.B, cardBg.B), 0xff})
			}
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

// writeCard writes the card of the latest version.
func writeCard(path string, versions []versionOut, services int) error {
	if len(versions) == 0 {
		return nil
	}
	data, err := cardPNG(versions[len(versions)-1], services)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
