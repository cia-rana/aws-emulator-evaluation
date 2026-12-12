package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestCardIsAPictureOfTheRightSize(t *testing.T) {
	v := versionOut{Version: Version{Tag: "v1.0.7"}, P: 48311, F: 10081, S: 71}
	data, err := cardPNG(v, 363)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != cardW || b.Dy() != cardH {
		t.Fatalf("size %dx%d", b.Dx(), b.Dy())
	}
	// The bar starts with the passed part and ends with the skipped one.
	if got := img.At(100, 480); got != cardPass {
		t.Fatalf("left of the bar: %v", got)
	}
	// The same input gives the same bytes, so an unchanged release changes nothing.
	again, _ := cardPNG(v, 363)
	if !bytes.Equal(data, again) {
		t.Fatal("not deterministic")
	}
	// No checks at all must not divide by zero.
	if _, err := cardPNG(versionOut{}, 0); err != nil {
		t.Fatal(err)
	}
}

func TestThousands(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 58463: "58,463", 1234567: "1,234,567"} {
		if got := thousands(n); got != want {
			t.Fatalf("%d: %q", n, got)
		}
	}
}
