package main

import (
	"math"
	"testing"
)

func TestPathBounds(t *testing.T) {
	for _, c := range []struct {
		d    string
		want box
	}{
		{"M1 2H5V7H1z", box{1, 2, 5, 7}},
		{"m1 2h4v5h-4z", box{1, 2, 5, 7}},
		{"M1 2 3 4l1-1", box{1, 2, 4, 4}},
		// A curve that bulges past its ends and control points' line: its
		// top is at y = 0.75 * 4 = 3, not at the control points' 4.
		{"M0 0C0 4 4 4 4 0", box{0, 0, 4, 3}},
		{"M0 0C0 4 4 4 4 0S8-4 8 0", box{0, -3, 8, 3}},
		{"M1.5.5.5 1.5", box{0.5, 0.5, 1.5, 1.5}},
	} {
		got, err := pathBounds(c.d)
		if err != nil {
			t.Fatalf("%q: %v", c.d, err)
		}
		if math.Abs(got.x0-c.want.x0)+math.Abs(got.y0-c.want.y0)+math.Abs(got.x1-c.want.x1)+math.Abs(got.y1-c.want.y1) > 1e-9 {
			t.Errorf("%q: got %+v, want %+v", c.d, got, c.want)
		}
	}
}

func TestCentred(t *testing.T) {
	shapes := []shape{{"path", map[string]string{"d": "M0 0H4V2H0z", "transform": "translate(2, 3)"}}}
	got, err := centred("0 0 24 24", shapes)
	if err != nil {
		t.Fatal(err)
	}
	// The figure spans 2..6 by 3..5: its middle, (4, 4), becomes the box's.
	if want := "-8 -8 24 24"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
