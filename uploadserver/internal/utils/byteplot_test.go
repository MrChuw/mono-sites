package utils

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestBytePlotImage(t *testing.T) {
	empty := bytePlotImage(nil)
	if empty.Bounds().Dx() != 1 || empty.Bounds().Dy() != 1 {
		t.Fatalf("empty plot bounds = %v, want 1x1", empty.Bounds())
	}
	if empty.At(0, 0) != bytePlotPad {
		t.Fatalf("empty plot should be the pad color: %v", empty.At(0, 0))
	}

	data := []byte{0x00, 0x20, 0xFF, 0x01}
	img := bytePlotImage(data)
	if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 2 {
		t.Fatalf("plot bounds = %v, want 2x2", img.Bounds())
	}
	for i, b := range data {
		if got := img.At(i%2, i/2); got != bytePlotPalette[b] {
			t.Errorf("byte %02x: color = %v, want %v", b, got, bytePlotPalette[b])
		}
	}

	// Unused cells are padded, not filled with the first palette color.
	img = bytePlotImage([]byte{0x00, 0xFF, 0x20})
	if got := img.At(1, 1); got != bytePlotPad {
		t.Fatalf("padding cell = %v, want %v", got, bytePlotPad)
	}
}

func TestBytePlotPaletteSpecialBytes(t *testing.T) {
	cases := []struct {
		b    byte
		want color.RGBA
	}{
		{0x00, color.RGBA{R: 0, G: 0, B: 0, A: 255}},
		{0x20, color.RGBA{R: 30, G: 41, B: 59, A: 255}},
		{0x0A, color.RGBA{R: 30, G: 41, B: 59, A: 255}},
		{0xFF, color.RGBA{R: 255, G: 255, B: 255, A: 255}},
		{0x01, color.RGBA{R: 124, G: 58, B: 237, A: 255}},
		{0x7F, color.RGBA{R: 124, G: 58, B: 237, A: 255}},
	}
	for _, tc := range cases {
		if got := bytePlotPalette[tc.b]; got != tc.want {
			t.Errorf("palette[%02x] = %v, want %v", tc.b, got, tc.want)
		}
	}
}

func TestHSVToRGBA(t *testing.T) {
	cases := []struct {
		h, s, v float64
		want    color.RGBA
	}{
		{0, 1, 1, color.RGBA{R: 255, G: 0, B: 0, A: 255}},
		{120, 1, 1, color.RGBA{R: 0, G: 255, B: 0, A: 255}},
		{240, 1, 1, color.RGBA{R: 0, G: 0, B: 255, A: 255}},
		{0, 0, 0, color.RGBA{R: 0, G: 0, B: 0, A: 255}},
		{360, 1, 1, color.RGBA{R: 255, G: 0, B: 0, A: 255}},
	}
	for _, tc := range cases {
		if got := hsvToRGBA(tc.h, tc.s, tc.v); got != tc.want {
			t.Errorf("hsvToRGBA(%v,%v,%v) = %v, want %v", tc.h, tc.s, tc.v, got, tc.want)
		}
	}
}

func TestSampleFileBytes(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.bin")
	smallData := []byte("0123456789")
	if err := os.WriteFile(small, smallData, 0644); err != nil {
		t.Fatal(err)
	}
	got, err := sampleFileBytes(small, int64(len(smallData)))
	if err != nil || !bytes.Equal(got, smallData) {
		t.Fatalf("small file = %q, err = %v", got, err)
	}

	large := filepath.Join(dir, "large.bin")
	largeData := make([]byte, 200000)
	for i := range largeData {
		largeData[i] = byte(i % 251)
	}
	if err := os.WriteFile(large, largeData, 0644); err != nil {
		t.Fatal(err)
	}
	got, err = sampleFileBytes(large, int64(len(largeData)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != bytePlotMaxSide*bytePlotMaxSide {
		t.Fatalf("sampled %d bytes, want %d", len(got), bytePlotMaxSide*bytePlotMaxSide)
	}
	if !bytes.Equal(got[:bytePlotMaxSide], largeData[:bytePlotMaxSide]) {
		t.Fatal("first stripe should come from the start of the file")
	}
	tail := got[len(got)-bytePlotMaxSide:]
	if !bytes.Equal(tail, largeData[len(largeData)-bytePlotMaxSide:]) {
		t.Fatal("last stripe should come from the end of the file")
	}
}
