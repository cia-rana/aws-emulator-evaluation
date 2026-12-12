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
	// The bar's corners are rounded: its very corner is background.
	if got := img.At(80, 470); got != cardBg {
		t.Fatalf("corner of the bar: %v", got)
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

func TestServicesWithChecksSkipsRemovedOnes(t *testing.T) {
	got := servicesWithChecks(map[string][][4]int{
		"a": {{0, 3, 1, 0}},
		"b": {{0, 2, 0, 0}, {4, 0, 0, 0}}, // all its checks were removed
		"c": {{2, 0, 0, 1}},
		"d": {},
	})
	if got != 2 {
		t.Fatalf("got %d", got)
	}
}
