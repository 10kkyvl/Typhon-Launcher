package metadata

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
)

// Measure display width, which for a quarter turn is the original height.
func variantSize(src io.ReadSeeker, width int) (variantDisplay, bool, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return variantDisplay{}, false, fmt.Errorf("rewind media original: %w", err)
	}
	cfg, format, err := image.DecodeConfig(src)
	if err != nil {
		return variantDisplay{}, false, fmt.Errorf("%w: %w", errVariantSource, err)
	}
	if format != "jpeg" && format != "png" {
		return variantDisplay{}, false, fmt.Errorf("%w: format %q", errVariantSource, format)
	}
	limit := maxVariantPixels
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model:
		limit /= 2
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxVariantEdge || cfg.Height > maxVariantEdge ||
		cfg.Width*cfg.Height > limit {
		return variantDisplay{}, false, fmt.Errorf("%w: %dx%d", errVariantSource, cfg.Width, cfg.Height)
	}
	// If neither axis needs shrinking, metadata cannot change the answer.
	if cfg.Width <= width && cfg.Height <= width {
		return variantDisplay{}, false, nil
	}
	display, err := readDisplay(src, format)
	if err != nil {
		return variantDisplay{}, false, err
	}
	// The encoder writes RGB. A CMYK or grayscale JPEG profile would
	// describe the wrong channels on a new copy.
	if format == "jpeg" && len(display.color) != 0 && (cfg.ColorModel == color.GrayModel || cfg.ColorModel == color.CMYKModel) {
		return variantDisplay{}, false, nil
	}
	if display.orientation >= 5 {
		cfg.Width, cfg.Height = cfg.Height, cfg.Width
	}
	if cfg.Width <= width {
		return variantDisplay{}, false, nil
	}
	if width*variantHeight(cfg.Width, cfg.Height, width) > maxVariantOutput {
		return variantDisplay{}, false, fmt.Errorf("%w: %w (%d)", errVariantSource, errVariantTooTall, width)
	}
	return display, true, nil
}

func variantHeight(sw, sh, width int) int {
	return max(1, (sh*width+sw/2)/sw)
}

// scaleBox shrinks src to width, keeping its aspect ratio, by averaging the
// source pixels each target pixel covers. The averages run on premultiplied
// RGBA, so a transparent pixel brings no colour into its neighbours.
func scaleBox(src image.Image, width, orientation int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	height := variantHeight(sw, sh, width)
	size := image.Pt(width, height)
	if orientation >= 5 {
		width, height = variantHeight(sh, sw, width), width
		size = image.Pt(height, width)
	}
	out := image.NewRGBA(image.Rectangle{Max: size})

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
			o := orientedOffset(out, x, y, orientation)
			for c := range sum {
				out.Pix[o+c] = average(sum[c], y1-y0)
			}
		}
	}
	return out
}

// Write each reduced pixel at its final position. This avoids rotating
// either the original or a second copy of the output buffer.
func orientedOffset(out *image.RGBA, x, y, orientation int) int {
	if orientation >= 5 {
		x, y = y, x
	}
	switch orientation {
	case 2, 3, 6, 7:
		x = out.Rect.Max.X - x - 1
	}
	switch orientation {
	case 3, 4, 7, 8:
		y = out.Rect.Max.Y - y - 1
	}
	return y*out.Stride + x*4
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
