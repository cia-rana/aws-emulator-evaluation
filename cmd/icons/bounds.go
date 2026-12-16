package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// centred moves a viewBox, keeping its size, so that the figure's bounds sit
// in its middle. The figures in the package are not all in the middle of
// their square: some sit high, some to one side, and beside a line of text
// that shows.
func centred(viewBox string, shapes []shape) (string, error) {
	var vb [4]float64
	if _, err := fmt.Sscanf(viewBox, "%g %g %g %g", &vb[0], &vb[1], &vb[2], &vb[3]); err != nil {
		return "", fmt.Errorf("viewBox %q: %w", viewBox, err)
	}
	b := newBox()
	for _, s := range shapes {
		if s.Tag != "path" {
			return "", fmt.Errorf("cannot find the bounds of <%s>", s.Tag)
		}
		tx, ty, err := translation(s.Attrs["transform"])
		if err != nil {
			return "", err
		}
		pb, err := pathBounds(s.Attrs["d"])
		if err != nil {
			return "", err
		}
		b.add(pb.x0+tx, pb.y0+ty)
		b.add(pb.x1+tx, pb.y1+ty)
	}
	if b.empty() {
		return "", fmt.Errorf("the figure has no bounds")
	}
	x := (b.x0+b.x1)/2 - vb[2]/2
	y := (b.y0+b.y1)/2 - vb[3]/2
	return strings.Join([]string{num2(x), num2(y), num2(vb[2]), num2(vb[3])}, " "), nil
}

func num2(v float64) string {
	r := strconv.FormatFloat(v, 'f', 2, 64)
	r = strings.TrimRight(strings.TrimRight(r, "0"), ".")
	if r == "-0" {
		r = "0"
	}
	return r
}

var translate = regexp.MustCompile(`^translate\(\s*([-+.\de]+)(?:[\s,]+([-+.\de]+))?\s*\)$`)

// translation adds up the translations of a transform; it accepts no other
// kind of transform.
func translation(t string) (x, y float64, err error) {
	for _, part := range strings.Split(strings.ReplaceAll(t, ") ", ")\x00"), "\x00") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		m := translate.FindStringSubmatch(part)
		if m == nil {
			return 0, 0, fmt.Errorf("cannot handle transform %q", part)
		}
		dx, _ := strconv.ParseFloat(m[1], 64)
		dy := 0.0
		if m[2] != "" {
			dy, _ = strconv.ParseFloat(m[2], 64)
		}
		x, y = x+dx, y+dy
	}
	return x, y, nil
}

type box struct{ x0, y0, x1, y1 float64 }

func newBox() box { return box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)} }

func (b *box) add(x, y float64) {
	b.x0, b.y0 = math.Min(b.x0, x), math.Min(b.y0, y)
	b.x1, b.y1 = math.Max(b.x1, x), math.Max(b.y1, y)
}

func (b box) empty() bool { return b.x0 > b.x1 }

var pathToken = regexp.MustCompile(`[MmLlHhVvCcSsQqTtAaZz]|[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)

// pathBounds finds the exact bounds of path data made of moves, lines and
// cubic curves (the commands the icons use), curves by their extremes.
func pathBounds(d string) (box, error) {
	toks := pathToken.FindAllString(d, -1)
	b := newBox()
	var cmd byte
	var x, y, sx, sy float64 // current point, start of the subpath
	var cx2, cy2 float64     // last control point, for S
	prevCubic := false
	i := 0
	nums := func(n int) ([]float64, error) {
		if i+n > len(toks) {
			return nil, fmt.Errorf("path data ends early: %q", d)
		}
		out := make([]float64, n)
		for k := 0; k < n; k++ {
			v, err := strconv.ParseFloat(toks[i+k], 64)
			if err != nil {
				return nil, fmt.Errorf("path data %q: %w", d, err)
			}
			out[k] = v
		}
		i += n
		return out, nil
	}
	for i < len(toks) {
		if c := toks[i][0]; strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", c) >= 0 {
			cmd = c
			i++
		} else if cmd == 0 {
			return b, fmt.Errorf("path data starts with a number: %q", d)
		}
		rel := cmd >= 'a'
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = x, y
		}
		cubic := false
		switch cmd | 0x20 {
		case 'm':
			v, err := nums(2)
			if err != nil {
				return b, err
			}
			x, y = ox+v[0], oy+v[1]
			sx, sy = x, y
			b.add(x, y)
			// Further pairs after a move are lines.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'l':
			v, err := nums(2)
			if err != nil {
				return b, err
			}
			x, y = ox+v[0], oy+v[1]
			b.add(x, y)
		case 'h':
			v, err := nums(1)
			if err != nil {
				return b, err
			}
			x = ox + v[0]
			b.add(x, y)
		case 'v':
			v, err := nums(1)
			if err != nil {
				return b, err
			}
			y = oy + v[0]
			b.add(x, y)
		case 'c', 's':
			var x1, y1, x2, y2, ex, ey float64
			if cmd|0x20 == 'c' {
				v, err := nums(6)
				if err != nil {
					return b, err
				}
				x1, y1, x2, y2, ex, ey = ox+v[0], oy+v[1], ox+v[2], oy+v[3], ox+v[4], oy+v[5]
			} else {
				v, err := nums(4)
				if err != nil {
					return b, err
				}
				x1, y1 = x, y
				if prevCubic {
					x1, y1 = 2*x-cx2, 2*y-cy2
				}
				x2, y2, ex, ey = ox+v[0], oy+v[1], ox+v[2], oy+v[3]
			}
			cubicBounds(&b, x, y, x1, y1, x2, y2, ex, ey)
			cx2, cy2 = x2, y2
			x, y = ex, ey
			cubic = true
		case 'z':
			x, y = sx, sy
		default:
			return b, fmt.Errorf("path command %c is not handled", cmd)
		}
		prevCubic = cubic
	}
	return b, nil
}

// cubicBounds adds the ends of a cubic curve and the points where it turns.
func cubicBounds(b *box, x0, y0, x1, y1, x2, y2, x3, y3 float64) {
	b.add(x0, y0)
	b.add(x3, y3)
	at := func(t, p0, p1, p2, p3 float64) float64 {
		u := 1 - t
		return u*u*u*p0 + 3*u*u*t*p1 + 3*u*t*t*p2 + t*t*t*p3
	}
	for _, t := range append(turns(x0, x1, x2, x3), turns(y0, y1, y2, y3)...) {
		b.add(at(t, x0, x1, x2, x3), at(t, y0, y1, y2, y3))
	}
}

// turns returns the t in (0, 1) where a cubic's derivative is zero.
func turns(p0, p1, p2, p3 float64) []float64 {
	a := -p0 + 3*p1 - 3*p2 + p3
	bb := 2 * (p0 - 2*p1 + p2)
	c := p1 - p0
	var ts []float64
	keep := func(t float64) {
		if t > 0 && t < 1 {
			ts = append(ts, t)
		}
	}
	if math.Abs(a) < 1e-12 {
		if math.Abs(bb) > 1e-12 {
			keep(-c / bb)
		}
		return ts
	}
	disc := bb*bb - 4*a*c
	if disc < 0 {
		return ts
	}
	r := math.Sqrt(disc)
	keep((-bb + r) / (2 * a))
	keep((-bb - r) / (2 * a))
	return ts
}
