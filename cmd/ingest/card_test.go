package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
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
	// The ring starts at the top with the passed part, and is empty inside.
	mid := (ringOuter + ringInner) / 2
	if got := img.At(ringX+12, ringY-mid); got != cardPass {
		t.Fatalf("top of the ring: %v", got)
	}
	if got := img.At(ringX, ringY); got != cardBg {
		t.Fatalf("centre of the ring: %v", got)
	}
	// It is stored with few colours, which keeps it small; the colours of
	// the pages are among them as they are.
	if _, ok := img.(*image.Paletted); !ok {
		t.Fatalf("stored as %T", img)
	}
	if len(data) > 25000 {
		t.Fatalf("%d bytes", len(data))
	}
	for _, c := range []color.RGBA{cardBg, cardText, cardMuted, cardPass, cardFail, cardSkip, cardHatch} {
		if !slices.Contains(cardPalette(), color.Color(c)) {
			t.Fatalf("%v is not in the palette", c)
		}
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

func TestCardRateRoundsButKeepsHundredForAllPassing(t *testing.T) {
	for _, c := range []struct{ passed, total, want int }{
		{48546, 58463, 83037},    // 83.0371…
		{7528, 10000, 75280},     // exact
		{75286, 100000, 75286},   // exact to the last digit
		{752865, 1000000, 75287}, // 75.2865 rounds up
		{199999, 200000, 99999},  // 99.9995 would round to 100
		{200000, 200000, 100000},
		{0, 10, 0},
	} {
		if got := cardRate(c.passed, c.total); got != c.want {
			t.Errorf("cardRate(%d, %d) = %d, want %d", c.passed, c.total, got, c.want)
		}
	}
}
