package render

import (
	"bytes"
	"testing"
)

func TestQRReedSolomonAndFormat(t *testing.T) {
	// ISO/IEC 18004 Version 1-M known vector ("HELLO WORLD" alphanumeric codewords)
	data := []byte{0x20, 0x5b, 0x0b, 0x78, 0xd1, 0x72, 0xdc, 0x4d, 0x43, 0x40, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11}
	want := []byte{0xc4, 0x23, 0x27, 0x77, 0xeb, 0xd7, 0xe7, 0xe2, 0x5d, 0x17}
	got := rsRemainder(data, 10)
	if !bytes.Equal(got, want) {
		t.Fatalf("rsRemainder = %x, want %x", got, want)
	}
	// Known ISO/IEC 18004 format info strings for ECC Level M (00), masks 0..7
	wantFmt := []int{0x5412, 0x5125, 0x5e7c, 0x5b4b, 0x45f9, 0x40ce, 0x4f97, 0x4aa0}
	for m, w := range wantFmt {
		if f := formatBits(m); f != w {
			t.Errorf("formatBits(%d) = %04x, want %04x", m, f, w)
		}
	}
}

func TestQREncode(t *testing.T) {
	for _, tc := range []struct {
		text string
		size int
	}{
		{"https://fr24.com/AY1337", 25},
		{"https://www.flightradar24.com/AY1337", 29},
		{"https://www.flightradar24.com/data/flights/ay1337#abcdefgh", 33},
	} {
		g := encodeQR(tc.text)
		if g == nil || g.size != tc.size {
			t.Fatalf("encodeQR(%q) = %v, want size %d", tc.text, g, tc.size)
		}
		// Top-left finder corner and dark module must be set
		if !g.at(0, 0) || !g.at(3, 3) || g.at(1, 1) || !g.at(8, g.size-8) {
			t.Fatalf("invalid finder/dark module for %q", tc.text)
		}
	}
}
