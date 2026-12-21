package metadata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"typhon/internal/storage"
)

// A page that draws a stored picture small asks for it `?w=<N>` wide. The
// widths are the drawn sizes of the launcher's screens at device pixel ratio 1
// and 2, so a screen gets at most one step more than it draws: row thumbnails
// and the backdrop's read (128), the installed list's hero and dense tiles
// (256), covers in a slide or a modal (384), the recent row's wide card (640)
// and the widest cards (960).
var variantWidths = [...]int{128, 256, 384, 640, 960}

const (
	variantsDirName = "sized"
	// Decoding a 12 MB original takes tens of megabytes; this many at once.
	variantSlots = 2
	// Check before decoding. A 16-bit RGBA PNG alone can occupy eight
	// bytes per pixel. Bound the conversion row and the encoded result's
	// dimensions too, even when the source is extremely tall or wide.
	maxVariantPixels = 4096 * 4096
	maxVariantEdge   = 16384
	maxVariantOutput = 2048 * 2048
	variantQuality   = 85
	maxVariantWarned = 1024
)

var (
	errVariantSource  = errors.New("media variant source cannot be scaled")
	errVariantTooTall = errors.New("output too tall for this width")
)

// variantWidth is the listed width a query asks for; anything else, a second
// value or a query that does not parse included, keeps today's answer.
func variantWidth(query string) (int, bool) {
	values, err := url.ParseQuery(query)
	if err != nil || len(values["w"]) != 1 {
		return 0, false
	}
	return listedWidth(values["w"][0])
}

func listedWidth(raw string) (int, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil || strconv.Itoa(n) != raw {
		return 0, false
	}
	for _, w := range variantWidths {
		if w == n {
			return n, true
		}
	}
	return 0, false
}

// variantStamp names the original's content: a replaced file (same path, new
// bytes through WriteAtomic) has a new modification time.
func variantStamp(info fs.FileInfo) string {
	return strconv.FormatInt(info.Size(), 36) + "-" + strconv.FormatInt(info.ModTime().UnixNano(), 36)
}

// variantBase is the variant's path under the media root without its
// extension, which the scaler picks (PNG keeps transparency, JPEG otherwise):
// sized/<rel>.<stamp>.w<N>.
func variantBase(rel, stamp string, width int) string {
	return path.Join(variantsDirName, rel) + "." + stamp + ".w" + strconv.Itoa(width)
}

// variantOrigin reads a variant's path back into the original's path under
// the media root, the stamp and the width; ok is false for anything else.
func variantOrigin(rel string) (origin, stamp string, width int, ok bool) {
	rest, found := strings.CutPrefix(rel, variantsDirName+"/")
	if !found {
		return "", "", 0, false
	}
	ext := path.Ext(rest)
	if ext != ".jpg" && ext != ".png" {
		return "", "", 0, false
	}
	rest = strings.TrimSuffix(rest, ext)
	cut := strings.LastIndex(rest, ".w")
	if cut < 0 {
		return "", "", 0, false
	}
	width, listed := listedWidth(rest[cut+2:])
	if !listed {
		return "", "", 0, false
	}
	rest = rest[:cut]
	cut = strings.LastIndex(rest, ".")
	if cut <= 0 || cut == len(rest)-1 || strings.Contains(rest[cut:], "/") {
		return "", "", 0, false
	}
	return rest[:cut], rest[cut+1:], width, true
}

func isVariantPath(rel string) bool {
	return rel == variantsDirName || strings.HasPrefix(rel, variantsDirName+"/")
}

type variantFlight struct {
	done chan struct{}
	full string
	err  error
}

// variantCache makes the scaled copies: one scale per variant however many
// requests ask (check-and-act under mu, the work outside it), at most
// variantSlots at once, in the goroutine of the request that asked first.
type variantCache struct {
	root    string
	gate    chan struct{}
	mu      sync.Mutex
	flights map[string]*variantFlight
	swept   <-chan struct{}
	// Presence suppresses duplicate warnings. True additionally means
	// that the content itself cannot be decoded at any width.
	warned map[string]bool
}

func newVariantCache(root string) *variantCache {
	return &variantCache{
		root:    root,
		gate:    make(chan struct{}, variantSlots),
		flights: map[string]*variantFlight{},
		warned:  map[string]bool{},
	}
}

// lookup gives the kept variant's file, or "".
func (c *variantCache) lookup(base string) (string, error) {
	for _, ext := range []string{".jpg", ".png"} {
		full, err := assetPath(c.root, base+ext)
		if err != nil {
			return "", err
		}
		_, err = os.Stat(full)
		if err == nil {
			return full, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("stat media variant: %w", err)
		}
	}
	return "", nil
}

// A startup sweep can see a writer's temporary file as an orphan. Only
// writers have to wait for it. Kept copies and originals can be read now.
func (c *variantCache) waitSweep(ctx context.Context) error {
	c.mu.Lock()
	done := c.swept
	c.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// variant gives the file of src's variant `width` wide, making it when it is
// missing. src is the open original, read only by the request that makes the
// variant; base comes from variantBase.
func (c *variantCache) variant(ctx context.Context, src io.ReadSeeker, base string, width int) (string, error) {
	for {
		if full, err := c.lookup(base); err != nil || full != "" {
			return full, err
		}
		if err := c.waitSweep(ctx); err != nil {
			return "", err
		}
		c.mu.Lock()
		if flight, ok := c.flights[base]; ok {
			c.mu.Unlock()
			select {
			case <-flight.done:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			if isCancel(flight.err) {
				continue
			}
			return flight.full, flight.err
		}
		flight := &variantFlight{done: make(chan struct{})}
		c.flights[base] = flight
		c.mu.Unlock()

		flight.full, flight.err = c.make(ctx, src, base, width)

		c.mu.Lock()
		delete(c.flights, base)
		c.mu.Unlock()
		close(flight.done)
		return flight.full, flight.err
	}
}

func isCancel(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (c *variantCache) make(ctx context.Context, src io.ReadSeeker, base string, width int) (full string, err error) {
	// Wails serves a request in a goroutine with no recover: a decoder fault on
	// one stored file would end the launcher on every start that draws it.
	defer func() {
		if r := recover(); r != nil {
			full, err = "", fmt.Errorf("%w: scale panicked: %v", errVariantSource, r)
		}
	}()
	// A request that lost the race to a finished flight finds the file here.
	if full, err := c.lookup(base); err != nil || full != "" {
		return full, err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-c.gate }()
	if err := ctx.Err(); err != nil {
		return "", err
	}

	started := time.Now()
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("rewind media original: %w", err)
	}
	decoded, _, err := image.Decode(src)
	if err != nil {
		return "", fmt.Errorf("%w: decode: %w", errVariantSource, err)
	}
	scaled := scaleBox(decoded, width)

	var buf bytes.Buffer
	ext := ".jpg"
	if opaque, ok := decoded.(interface{ Opaque() bool }); ok && !opaque.Opaque() {
		ext = ".png"
		err = png.Encode(&buf, scaled)
	} else {
		err = jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: variantQuality})
	}
	if err != nil {
		return "", fmt.Errorf("encode media variant: %w", err)
	}

	full, err = assetPath(c.root, base+ext)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil { //nolint:gosec // G703: full is a path assetPath resolved under the media root
		return "", fmt.Errorf("create media variant folder: %w", err)
	}
	if err := storage.WriteAtomic(full, buf.Bytes()); err != nil {
		return "", fmt.Errorf("write media variant: %w", err)
	}
	c.dropStale(full, base+ext)
	slog.Debug("media variant made", "path", full, "width", width, "bytes", buf.Len(), "took", time.Since(started))
	return full, nil
}

// dropStale removes the variants of the same picture and width made for an
// earlier content of it, so the folder holds one per picture and width. rel
// is the kept variant's path under the media root.
func (c *variantCache) dropStale(kept, rel string) {
	origin, _, width, ok := variantOrigin(rel)
	if !ok {
		return
	}
	dir := filepath.Dir(kept)
	entries, err := os.ReadDir(dir)
	if err != nil {
		slog.Debug("list media variants", "dir", dir, "error", err)
		return
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() || p == kept {
			continue
		}
		if o, _, w, ok := variantOrigin(path.Join(path.Dir(rel), e.Name())); !ok || o != origin || w != width {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // G703: p is an entry of the kept variant's own folder
			slog.Debug("remove stale media variant", "path", p, "error", err)
		}
	}
}

func (c *variantCache) cannotScale(full, stamp string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.warned[full+"\x00"+stamp]
}

// warnOnce logs a picture that cannot be scaled once per content of it; the
// page gets the original meanwhile.
func (c *variantCache) warnOnce(full, stamp string, err error) {
	key := full + "\x00" + stamp
	// I/O failures and output limits can clear without the source changing.
	var pathErr *fs.PathError
	broken := errors.Is(err, errVariantSource) && !errors.Is(err, errVariantTooTall) && !errors.As(err, &pathErr)
	c.mu.Lock()
	prev, logged := c.warned[key]
	if !logged && len(c.warned) >= maxVariantWarned {
		clear(c.warned)
	}
	c.warned[key] = prev || broken
	c.mu.Unlock()
	if logged {
		return
	}
	slog.Warn("media variant failed, serving the original", "path", full, "error", err)
}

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

// removeVariants removes every variant of the stored picture at rel.
func (s *assetStore) removeVariants(rel string) {
	rel = path.Clean(rel)
	folder := filepath.Join(s.root, variantsDirName, filepath.FromSlash(path.Dir(rel)))
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		slog.Warn("list media variants", "dir", folder, "error", err)
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		origin, _, _, ok := variantOrigin(path.Join(variantsDirName, path.Dir(rel), e.Name()))
		if !ok || origin != rel {
			continue
		}
		p := filepath.Join(folder, e.Name())
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("remove media variant", "path", p, "error", err)
		}
	}
}

// sweepVariants keeps only the variants of a stored picture as it is now: a
// variant of a picture the store no longer knows (a candidate's, cleared at
// every start, included), of an earlier content of it, or a file that is not
// a variant (a write cut short) goes, and so do the folders left empty.
func (s *assetStore) sweepVariants(ctx context.Context) error {
	root := filepath.Join(s.root, variantsDirName)
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("stat media variants: %w", err)
	}

	// current holds the stamp of each stored picture; unjudged, the ones that
	// cannot be read now, whose copies stay for a later start to judge.
	current := map[string]string{}
	unjudged := map[string]bool{}
	for p := range s.knownPaths() {
		if err := ctx.Err(); err != nil {
			return err
		}
		full, err := assetPath(s.root, p)
		if err != nil {
			slog.Warn("media asset path refused, its variants go", "path", p, "error", err)
			continue
		}
		info, err := os.Stat(full)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			slog.Warn("stat media asset, keeping its variants", "path", full, "error", err)
			unjudged[p] = true
			continue
		}
		current[p] = variantStamp(info)
	}

	var drop, dirs []string
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if d.IsDir() {
			if p != root {
				dirs = append(dirs, p)
			}
			return nil
		}
		rel, err := filepath.Rel(s.root, p)
		if err != nil {
			return err
		}
		origin, stamp, _, ok := variantOrigin(filepath.ToSlash(rel))
		if ok && unjudged[origin] {
			return nil
		}
		if !ok || current[origin] != stamp {
			drop = append(drop, p)
		}
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("scan media variants: %w", walkErr)
	}
	// One file that cannot go stays for the next start; the rest still go.
	for _, p := range drop {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("remove media variant", "path", p, "error", err)
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := os.ReadDir(dirs[i])
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				slog.Debug("list media variant folder", "dir", dirs[i], "error", err)
			}
			continue
		}
		if len(entries) > 0 {
			continue
		}
		if err := os.Remove(dirs[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Debug("remove empty media variant folder", "dir", dirs[i], "error", err)
		}
	}
	return nil
}
