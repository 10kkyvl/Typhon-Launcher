package metadata

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// Only the IHDR dimensions differ. The budget decision must not depend on
// decompressing a large test image first.
func TestVariantBudgetFromHeader(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  image.Image
		w, h int
		want bool
	}{
		{"normal", image.NewNRGBA64(image.Rect(0, 0, 1, 1)), 1600, 900, true},
		{"16 bit RGBA", image.NewNRGBA64(image.Rect(0, 0, 1, 1)), 4096, 4096, false},
		{"long row", image.NewGray(image.Rect(0, 0, 1, 1)), 1 << 20, 4, false},
		{"tall output", image.NewGray(image.Rect(0, 0, 1, 1)), 961, 15000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw bytes.Buffer
			if err := png.Encode(&raw, tc.src); err != nil {
				t.Fatal(err)
			}
			data := raw.Bytes()
			binary.BigEndian.PutUint32(data[16:], uint32(tc.w))
			binary.BigEndian.PutUint32(data[20:], uint32(tc.h))
			binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
			_, got, err := variantSize(bytes.NewReader(data), 960)
			if got != tc.want || (tc.want && err != nil) || (!tc.want && !errors.Is(err, errVariantSource)) {
				t.Fatalf("wider = %v, %v", got, err)
			}
		})
	}
}

func TestVariantScalesPremultipliedRowsFromAnOffset(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(7, 9, 11, 13))
	for y := 9; y < 13; y++ {
		for x := 7; x < 11; x++ {
			c := color.NRGBA64{R: 65535, A: 65535}
			if y >= 11 {
				c = color.NRGBA64{B: 65535, A: 65535}
			}
			if x == 7 {
				c = color.NRGBA64{G: 65535}
			}
			src.SetNRGBA64(x, y, c)
		}
	}
	got := scaleBox(src, 2, 1)
	want := []byte{128, 0, 0, 128, 255, 0, 0, 255, 0, 0, 128, 128, 0, 0, 255, 255}
	if !bytes.Equal(got.Pix, want) {
		t.Fatalf("pixels = %v", got.Pix)
	}
}

func BenchmarkVariantScale16Bit(b *testing.B) {
	src := image.NewNRGBA64(image.Rect(0, 0, 2048, 2048))
	b.ReportAllocs()
	for b.Loop() {
		scaleBox(src, 384, 1)
	}
}
