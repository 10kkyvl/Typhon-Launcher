package metadata

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
)

// wider reports whether the original is wider than width, from its header.
func wider(src io.ReadSeeker, width int) (bool, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return false, fmt.Errorf("rewind media original: %w", err)
	}
	cfg, format, err := image.DecodeConfig(src)
	if err != nil {
		return false, fmt.Errorf("%w: %w", errVariantSource, err)
	}
	if format != "jpeg" && format != "png" {
		return false, fmt.Errorf("%w: format %q", errVariantSource, format)
	}
	limit := maxVariantPixels
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model:
		limit /= 2
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxVariantEdge || cfg.Height > maxVariantEdge ||
		cfg.Width*cfg.Height > limit {
		return false, fmt.Errorf("%w: %dx%d", errVariantSource, cfg.Width, cfg.Height)
	}
	if cfg.Width <= width {
		return false, nil
	}
	if width*variantHeight(cfg.Width, cfg.Height, width) > maxVariantOutput {
		return false, fmt.Errorf("%w: %w (%d)", errVariantSource, errVariantTooTall, width)
	}
	return true, nil
}

func variantHeight(sw, sh, width int) int {
	return max(1, (sh*width+sw/2)/sw)
}

// scaleBox shrinks src to width, keeping its aspect ratio, by averaging the
// source pixels each target pixel covers. The averages run on premultiplied
// RGBA, so a transparent pixel brings no colour into its neighbours.
func scaleBox(src image.Image, width int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	height := variantHeight(sw, sh, width)
	out := image.NewRGBA(image.Rect(0, 0, width, height))

	// Source rows belong to exactly one output row. Convert just one to
	// premultiplied RGBA at a time, then add its horizontal means to this
	// row's sums. No full-size RGBA copy or width-by-sh scratch image.
	row := image.NewRGBA(image.Rect(0, 0, sw, 1))
	sums := make([][4]int, width)
	for y := range height {
		clear(sums)
		y0, y1 := y*sh/height, (y+1)*sh/height
		for sy := y0; sy < y1; sy++ {
			draw.Draw(row, row.Rect, src, b.Min.Add(image.Pt(0, sy)), draw.Src)
			for x := range width {
				x0, x1 := x*sw/width, (x+1)*sw/width
				var sum [4]int
				for sx := x0; sx < x1; sx++ {
					for c := range sum {
						sum[c] += int(row.Pix[sx*4+c])
					}
				}
				for c := range sum {
					sums[x][c] += int(average(sum[c], x1-x0))
				}
			}
		}
		for x, sum := range sums {
			o := y*out.Stride + x*4
			for c := range sum {
				out.Pix[o+c] = average(sum[c], y1-y0)
			}
		}
	}
	return out
}

// average is the rounded mean of n channel values; the scale only shrinks, so
// every target pixel covers at least one source pixel.
func average(sum, n int) uint8 {
	v := (sum + n/2) / max(n, 1)
	if v < 0 || v > math.MaxUint8 {
		return math.MaxUint8
	}
	return uint8(v)
}
