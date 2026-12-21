package metadata

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"typhon/internal/catalog"
	"typhon/internal/storage"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const variantMadeLog = "media variant made"

// logRecords keeps what the package logs while a test runs: the scaler says
// once per picture it makes that it made one, so the record count is the
// number of scales.
type logRecords struct {
	mu      sync.Mutex
	records []slog.Record
}

func (l *logRecords) Enabled(context.Context, slog.Level) bool { return true }

func (l *logRecords) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, r.Clone())
	return nil
}

func (l *logRecords) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logRecords) WithGroup(string) slog.Handler      { return l }

func (l *logRecords) count(level slog.Level, message string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, r := range l.records {
		if r.Level == level && r.Message == message {
			n++
		}
	}
	return n
}

func (l *logRecords) atLeast(level slog.Level) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, r := range l.records {
		if r.Level >= level {
			n++
		}
	}
	return n
}

func captureLogs(t *testing.T) *logRecords {
	t.Helper()
	logs := &logRecords{}
	previous := slog.Default()
	slog.SetDefault(slog.New(logs))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return logs
}

func gradient(w, h int, alpha bool) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			a := uint8(255)
			if alpha && x < w/4 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: average(x*255, w), G: average(y*255, h), B: 90, A: a})
		}
	}
	return img
}

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, gradient(w, h, false), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func pngOf(t *testing.T, w, h int, alpha bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, gradient(w, h, alpha)); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// putMedia writes a stored picture straight under the media root and gives
// back the URL the page asks for it with.
func putMedia(t *testing.T, dir, rel string, data []byte) string {
	t.Helper()
	full := filepath.Join(dir, mediaDirName, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := storage.WriteAtomic(full, data); err != nil {
		t.Fatalf("write media: %v", err)
	}
	return mediaURLPrefix + rel
}

func mediaHandler(svc *Service) http.Handler {
	return svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
}

func getMedia(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func pictureSize(t *testing.T, body []byte) (int, int, string) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("answer is not a picture: %v", err)
	}
	return cfg.Width, cfg.Height, format
}

// variantFiles lists what the media root holds besides the stored pictures
// and the match candidates: the scaled copies.
func variantFiles(t *testing.T, dir string) []string {
	t.Helper()
	root := filepath.Join(dir, mediaDirName)
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == gamesDirName || rel == candidatesDirName {
				return filepath.SkipDir
			}
			return nil
		}
		out = append(out, rel)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("walk media: %v", err)
	}
	slices.Sort(out)
	return out
}

func TestMediaVariantHasTheListedWidthAndTheOriginalShape(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))

	for _, w := range []int{128, 256, 384, 640, 960} {
		rec := getMedia(t, h, hero+"?w="+strconv.Itoa(w))
		if rec.Code != http.StatusOK {
			t.Fatalf("w=%d: status %d", w, rec.Code)
		}
		gotW, gotH, format := pictureSize(t, rec.Body.Bytes())
		wantH := (1080*w + 960) / 1920
		if gotW != w || gotH != wantH || format != "jpeg" {
			t.Fatalf("w=%d: got %dx%d %s, want %dx%d jpeg", w, gotW, gotH, format, w, wantH)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
			t.Fatalf("w=%d: content type %q", w, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("w=%d: cache control %q", w, cc)
		}
		if rec.Header().Get("Last-Modified") == "" {
			t.Fatalf("w=%d: no validator", w)
		}
	}

	clear := putMedia(t, dir, "games/g1/logo.png", pngOf(t, 1200, 600, true))
	rec := getMedia(t, h, clear+"?w=256")
	gotW, gotH, format := pictureSize(t, rec.Body.Bytes())
	if gotW != 256 || gotH != 128 || format != "png" || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("transparent png: %dx%d %s %q", gotW, gotH, format, rec.Header().Get("Content-Type"))
	}
	decoded, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode png variant: %v", err)
	}
	if _, _, _, a := decoded.At(2, 64).RGBA(); a != 0 {
		t.Fatalf("transparent part became opaque: alpha %d", a)
	}
	if _, _, _, a := decoded.At(200, 64).RGBA(); a != 0xffff {
		t.Fatalf("opaque part lost its alpha: %d", a)
	}

	opaque := putMedia(t, dir, "games/g1/shot.png", pngOf(t, 1600, 900, false))
	rec = getMedia(t, h, opaque+"?w=640")
	if gotW, gotH, format := pictureSize(t, rec.Body.Bytes()); gotW != 640 || gotH != 360 || format != "jpeg" {
		t.Fatalf("opaque png: %dx%d %s, want 640x360 jpeg", gotW, gotH, format)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("opaque png: content type %q", ct)
	}
}

func TestMediaVariantValidatorsAreItsOwn(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, mediaDirName, "games/g1/hero.jpg"), old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	first := getMedia(t, h, hero+"?w=640")
	modified := first.Header().Get("Last-Modified")
	if modified == "" || modified == old.Format(http.TimeFormat) {
		t.Fatalf("variant Last-Modified %q is the original's", modified)
	}
	req := httptest.NewRequest(http.MethodGet, hero+"?w=640", nil)
	req.Header.Set("If-Modified-Since", modified)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("revalidation: status %d, want 304", rec.Code)
	}
}

func TestMediaWithoutAListedWidthIsTodaysAnswer(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))
	want := getMedia(t, h, hero)

	for _, query := range []string{
		"", "?", "?w=", "?w=300", "?w=0", "?w=-256", "?w=0256", "?w=+256", "?w=256.0", "?w=1e3",
		"?w=abc", "?w=256&w=640", "?W=256", "?width=256", "?w=99999999999999999999",
		"?w=../../media_assets.json", "?w=%2e%2e%2fcatalog.json", "?w=256%00",
	} {
		rec := getMedia(t, h, hero+query)
		if rec.Code != want.Code || !bytes.Equal(rec.Body.Bytes(), want.Body.Bytes()) {
			t.Fatalf("%q: status %d, %d bytes; want today's %d, %d bytes", query, rec.Code, rec.Body.Len(), want.Code, want.Body.Len())
		}
		for _, name := range []string{"Content-Type", "Cache-Control", "Last-Modified", "Content-Length", "Accept-Ranges"} {
			if rec.Header().Get(name) != want.Header().Get(name) {
				t.Fatalf("%q: %s = %q, want %q", query, name, rec.Header().Get(name), want.Header().Get(name))
			}
		}
	}
	if files := variantFiles(t, dir); len(files) != 0 {
		t.Fatalf("an unlisted width wrote %v", files)
	}
}

func TestMediaVariantNeverUpscales(t *testing.T) {
	logs := captureLogs(t)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	small := jpegOf(t, 200, 300)
	cover := putMedia(t, dir, "games/g1/cover.jpg", small)
	exact := jpegOf(t, 256, 341)
	edge := putMedia(t, dir, "games/g1/edge.jpg", exact)

	for target, body := range map[string][]byte{cover + "?w=256": small, cover + "?w=960": small, edge + "?w=256": exact} {
		rec := getMedia(t, h, target)
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
			t.Fatalf("%s: got %d bytes (status %d), want the original %d bytes", target, rec.Body.Len(), rec.Code, len(body))
		}
	}
	if files := variantFiles(t, dir); len(files) != 0 {
		t.Fatalf("a picture no wider than the width was copied: %v", files)
	}
	if n := logs.count(slog.LevelDebug, variantMadeLog); n != 0 {
		t.Fatalf("scaled %d times", n)
	}
}

func TestMediaVariantIsKeptAndScaledOnce(t *testing.T) {
	logs := captureLogs(t)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))

	first := getMedia(t, h, hero+"?w=640")
	if w, _, _ := pictureSize(t, first.Body.Bytes()); w != 640 {
		t.Fatalf("first answer is %d wide", w)
	}
	files := variantFiles(t, dir)
	if len(files) != 1 {
		t.Fatalf("kept %v, want one variant", files)
	}
	// The kept file is answered as it is: a marker put in its place comes back.
	marker := jpegOf(t, 640, 10)
	if err := storage.WriteAtomic(filepath.Join(dir, mediaDirName, filepath.FromSlash(files[0])), marker); err != nil {
		t.Fatalf("plant marker: %v", err)
	}
	second := getMedia(t, h, hero+"?w=640")
	if !bytes.Equal(second.Body.Bytes(), marker) {
		t.Fatal("second request did not read the kept variant")
	}
	if n := logs.count(slog.LevelDebug, variantMadeLog); n != 1 {
		t.Fatalf("scaled %d times, want 1", n)
	}

	// The variant's own URL is a plain file: no copy of a copy.
	own := getMedia(t, h, mediaURLPrefix+files[0]+"?w=256")
	if !bytes.Equal(own.Body.Bytes(), marker) {
		t.Fatalf("the variant's own URL answered %d bytes, want the file as it is", own.Body.Len())
	}
	if after := variantFiles(t, dir); !slices.Equal(after, files) {
		t.Fatalf("a variant was scaled again: %v", after)
	}
}

func TestMediaVariantConcurrentRequestsScaleOnce(t *testing.T) {
	logs := captureLogs(t)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))

	const requests = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	widths := make([]int, requests)
	for i := range requests {
		wg.Go(func() {
			<-start
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, hero+"?w=640", nil))
			cfg, _, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
			if err != nil {
				t.Errorf("request %d: %v", i, err)
				return
			}
			widths[i] = cfg.Width
		})
	}
	close(start)
	wg.Wait()
	for i, w := range widths {
		if w != 640 {
			t.Fatalf("request %d got %d wide", i, w)
		}
	}
	if n := logs.count(slog.LevelDebug, variantMadeLog); n != 1 {
		t.Fatalf("%d concurrent requests scaled %d times, want 1", requests, n)
	}
	if files := variantFiles(t, dir); len(files) != 1 {
		t.Fatalf("kept %v, want one variant", files)
	}
}

func TestMediaVariantFollowsAReplacedOriginal(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))
	if _, height, _ := pictureSize(t, getMedia(t, h, hero+"?w=640").Body.Bytes()); height != 360 {
		t.Fatalf("first variant is %d high", height)
	}

	putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1280, 960))
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(dir, mediaDirName, "games/g1/hero.jpg"), later, later); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if width, height, _ := pictureSize(t, getMedia(t, h, hero+"?w=640").Body.Bytes()); width != 640 || height != 480 {
		t.Fatalf("replaced original answered %dx%d, want 640x480 of the new picture", width, height)
	}
	if files := variantFiles(t, dir); len(files) != 1 {
		t.Fatalf("the old variant stayed beside the new one: %v", files)
	}
}

func TestMediaVariantOfABrokenOriginalIsTheOriginal(t *testing.T) {
	logs := captureLogs(t)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	garbage := []byte("<html>not a picture</html>")
	whole := jpegOf(t, 1920, 1080)
	truncated := whole[:len(whole)/3]

	for i, body := range [][]byte{garbage, truncated} {
		target := putMedia(t, dir, "games/g1/broken"+strconv.Itoa(i)+".jpg", body)
		want := getMedia(t, h, target)
		for range 2 {
			rec := getMedia(t, h, target+"?w=640")
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
				t.Fatalf("broken %d: status %d, %d bytes; want the original %d bytes", i, rec.Code, rec.Body.Len(), len(body))
			}
			if rec.Header().Get("Content-Type") != want.Header().Get("Content-Type") {
				t.Fatalf("broken %d: content type %q", i, rec.Header().Get("Content-Type"))
			}
		}
	}
	if n := logs.atLeast(slog.LevelWarn); n != 2 {
		t.Fatalf("two broken pictures asked twice each logged %d warnings, want one per file", n)
	}
	if files := variantFiles(t, dir); len(files) != 0 {
		t.Fatalf("a broken picture left %v", files)
	}
}

func TestMediaVariantRefusesTraversal(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))
	outside := filepath.Join(dir, "outside.jpg")
	if err := storage.WriteAtomic(outside, jpegOf(t, 1920, 1080)); err != nil {
		t.Fatalf("write outside: %v", err)
	}

	for _, target := range []string{
		"/media/../outside.jpg?w=640",
		"/media/games/../../outside.jpg?w=640",
		"/media/games/g1/../../../outside.jpg?w=640",
		"/media//" + filepath.ToSlash(outside) + "?w=640",
		"/media/games/nope/nope.jpg?w=640",
	} {
		if rec := getMedia(t, h, target); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", target, rec.Code)
		}
	}
	if files := variantFiles(t, dir); len(files) != 0 {
		t.Fatalf("a refused path left %v", files)
	}
	var stray []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.Contains(filepath.Base(p), "outside") && p != outside {
			stray = append(stray, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if len(stray) != 0 {
		t.Fatalf("a copy of a file outside the media root was made: %v", stray)
	}
}

func TestMediaVariantOfACancelledRequestIsNotLeftHalfway(t *testing.T) {
	logs := captureLogs(t)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	hero := putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, hero+"?w=640", nil).WithContext(ctx))
	if n := logs.count(slog.LevelDebug, variantMadeLog); n != 0 {
		t.Fatalf("a request the client had already left was scaled %d times", n)
	}
	if n := logs.atLeast(slog.LevelWarn); n != 0 {
		t.Fatalf("a left request was logged as a failure %d times", n)
	}

	live := getMedia(t, h, hero+"?w=640")
	if w, _, _ := pictureSize(t, live.Body.Bytes()); w != 640 {
		t.Fatalf("the next request got %d wide: the cancelled one held the work", w)
	}
	if files := variantFiles(t, dir); len(files) != 1 {
		t.Fatalf("kept %v, want one variant", files)
	}
}

func TestMediaVariantsAreCleaned(t *testing.T) {
	svc, cat, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	game := addGame(t, cat, catalog.Game{Title: "Prey"})

	asset := func(id string, kind AssetType) MediaAsset {
		return MediaAsset{ID: id, GameID: game.ID, Type: kind, Path: "games/" + game.ID + "/" + id + ".jpg", Width: 1920, Height: 1080}
	}
	kept, dropped, replaced := asset("kept", AssetArtwork), asset("dropped", AssetScreenshot), asset("replaced", AssetScreenshot)
	assets := []MediaAsset{kept, dropped, replaced}
	for _, a := range assets {
		putMedia(t, dir, a.Path, jpegOf(t, 1920, 1080))
	}
	if _, err := svc.store.replace(game.ID, assets); err != nil {
		t.Fatalf("register assets: %v", err)
	}
	for _, a := range assets {
		for _, w := range []string{"256", "640"} {
			if rec := getMedia(t, h, mediaURLPrefix+a.Path+"?w="+w); rec.Code != http.StatusOK {
				t.Fatalf("%s w=%s: %d", a.ID, w, rec.Code)
			}
		}
	}
	if files := variantFiles(t, dir); len(files) != 6 {
		t.Fatalf("made %v, want six variants", files)
	}
	named := func(files []string, id string) []string {
		var out []string
		for _, f := range files {
			if strings.HasPrefix(filepath.Base(f), id+".") {
				out = append(out, f)
			}
		}
		return out
	}

	// An asset the service removes takes its variants with it.
	svc.store.removeFiles([]MediaAsset{dropped})
	afterRemove := variantFiles(t, dir)
	if len(afterRemove) != 4 || len(named(afterRemove, dropped.ID)) != 0 {
		t.Fatalf("removing an asset left %v", afterRemove)
	}
	want := named(afterRemove, kept.ID)
	if len(want) != 2 {
		t.Fatalf("variants of the kept asset: %v", want)
	}

	// Unknown, stale and half-written files go at the next start; the live
	// variants of a known asset stay.
	orphan := putMedia(t, dir, "games/"+game.ID+"/orphan.jpg", jpegOf(t, 1920, 1080))
	if rec := getMedia(t, h, orphan+"?w=640"); rec.Code != http.StatusOK {
		t.Fatalf("orphan: %d", rec.Code)
	}
	candidate := putMedia(t, dir, candidatesDirName+"/thumb.jpg", jpegOf(t, 1200, 1600))
	if rec := getMedia(t, h, candidate+"?w=128"); rec.Code != http.StatusOK {
		t.Fatalf("candidate: %d", rec.Code)
	}
	putMedia(t, dir, replaced.Path, jpegOf(t, 1280, 960))
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(dir, mediaDirName, filepath.FromSlash(replaced.Path)), later, later); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if live := variantFiles(t, dir); len(live) != 6 {
		t.Fatalf("made %v, want two kept, two stale, an orphan's and a candidate's", live)
	}
	junk := filepath.Join(filepath.Dir(filepath.Join(dir, mediaDirName, filepath.FromSlash(want[0]))), ".tmp-123456")
	if err := storage.WriteAtomic(junk, []byte("half")); err != nil {
		t.Fatalf("write junk: %v", err)
	}

	again, err := NewServiceAt(dir, cat, nil)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if err := again.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("restart startup: %v", err)
	}
	t.Cleanup(func() {
		if err := again.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	if err := again.variants.waitSweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := variantFiles(t, dir); !slices.Equal(got, want) {
		t.Fatalf("after the start the variants are %v, want only %v", got, want)
	}
}

func grayPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// A picture of more pixels than the cap is served as it is: a real, decodable
// one, so that without the cap it would be scaled.
func TestMediaVariantOfAPictureOverTheCapIsTheOriginal(t *testing.T) {
	logs := captureLogs(t)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	body := grayPNG(t, 4097, 4097)
	huge := putMedia(t, dir, "games/g1/huge.png", body)

	rec := getMedia(t, h, huge+"?w=640")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatalf("status %d, %d bytes; want the original %d bytes", rec.Code, rec.Body.Len(), len(body))
	}
	if files := variantFiles(t, dir); len(files) != 0 {
		t.Fatalf("a picture over the cap was scaled: %v", files)
	}
	if n := logs.count(slog.LevelDebug, variantMadeLog); n != 0 {
		t.Fatalf("scaled %d times", n)
	}
}

// parked counts the goroutines blocked in a select inside fn and, when
// without is set, not inside it.
func parked(fn, without string) int {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	count := 0
	for _, block := range strings.Split(string(buf), "\n\n") {
		header, _, _ := strings.Cut(block, "\n")
		if !strings.Contains(header, "[select") || !strings.Contains(block, fn) {
			continue
		}
		if without != "" && strings.Contains(block, without) {
			continue
		}
		count++
	}
	return count
}

func waitParked(t *testing.T, want int, fn, without string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for parked(fn, without) < want {
		if time.Now().After(deadline) {
			t.Fatalf("no goroutine parked in %s", fn)
		}
		runtime.Gosched()
	}
}

func openFile(t *testing.T, p string) *os.File {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	return f
}

// The request that started a scale leaves before it gets a slot: the request
// waiting on it takes the work over instead of failing with the other's
// cancellation.
func TestMediaVariantWaiterTakesOverFromACancelledLeader(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	putMedia(t, dir, "games/g1/hero.jpg", jpegOf(t, 1920, 1080))
	original := filepath.Join(dir, mediaDirName, "games", "g1", "hero.jpg")
	info, err := os.Stat(original)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	c := newVariantCache(filepath.Join(dir, mediaDirName))
	base := variantBase("games/g1/hero.jpg", variantStamp(info), 640)
	// The test holds both slots, as two slow scales of other pictures would.
	for range variantSlots {
		c.gate <- struct{}{}
	}

	leaderFile, waiterFile := openFile(t, original), openFile(t, original)
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	leaderDone := make(chan error, 1)
	go func() {
		_, err := c.variant(leaderCtx, leaderFile, base, 640)
		leaderDone <- err
	}()
	waitParked(t, 1, "(*variantCache).make(", "")

	type answer struct {
		full string
		err  error
	}
	waiterDone := make(chan answer, 1)
	go func() {
		full, err := c.variant(context.Background(), waiterFile, base, 640)
		waiterDone <- answer{full, err}
	}()
	waitParked(t, 1, "(*variantCache).variant(", "(*variantCache).make(")

	cancelLeader()
	if err := <-leaderDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("leader: %v, want its cancellation", err)
	}
	for range variantSlots {
		<-c.gate
	}
	got := <-waiterDone
	if got.err != nil {
		t.Fatalf("waiter: %v", got.err)
	}
	data, err := os.ReadFile(got.full)
	if err != nil {
		t.Fatalf("read variant: %v", err)
	}
	if w, _, _ := pictureSize(t, data); w != 640 {
		t.Fatalf("waiter got %d wide", w)
	}
	if n := logs.count(slog.LevelDebug, variantMadeLog); n != 1 {
		t.Fatalf("scaled %d times, want 1", n)
	}
}

type panickingPicture struct{}

func (panickingPicture) Read([]byte) (int, error)       { panic("decoder fault") }
func (panickingPicture) Seek(int64, int) (int64, error) { return 0, nil }

// A decoder or scaler fault on one stored file is that file's failure, not the
// launcher's: the request falls back, and the next one for it is not stuck.
func TestScreenshotPreviewSharesAndReleasesDecoderSlots(t *testing.T) {
	svc := &Service{variants: newVariantCache(t.TempDir())}
	if _, err := svc.ScreenshotPreview(t.Context(), panickingPicture{}, "w=128"); !errors.Is(err, errVariantSource) {
		t.Fatalf("decoder panic: %v", err)
	}
	if len(svc.variants.gate) != 0 {
		t.Fatal("preview retained decoder slot")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := svc.ScreenshotPreview(ctx, panickingPicture{}, "w=128"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preview: %v", err)
	}
	if data, err := svc.ScreenshotPreview(t.Context(), panickingPicture{}, "w=999"); err != nil || data != nil {
		t.Fatalf("unlisted width: %v, %v", data, err)
	}
}

func TestMediaVariantSurvivesAPanicInTheScale(t *testing.T) {
	dir := t.TempDir()
	c := newVariantCache(filepath.Join(dir, mediaDirName))
	base := variantBase("games/g1/hero.jpg", "s", 640)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := c.variant(ctx, panickingPicture{}, base, 640); !errors.Is(err, errVariantSource) {
		t.Fatalf("err = %v, want errVariantSource", err)
	}
	full, err := c.variant(ctx, bytes.NewReader(jpegOf(t, 1920, 1080)), base, 640)
	if err != nil {
		t.Fatalf("the next request for the picture: %v", err)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("read variant: %v", err)
	}
	if w, _, _ := pictureSize(t, data); w != 640 {
		t.Fatalf("next request got %d wide", w)
	}
}

// The original served for a sized URL because the copy could not be made is
// not pinned for that URL; the original asked without a width, and one no
// wider than the width, still are.
func TestMediaVariantFallbackIsNotCachedForGood(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	broken := putMedia(t, dir, "games/g1/broken.jpg", []byte("<html>not a picture</html>"))
	small := putMedia(t, dir, "games/g1/small.jpg", jpegOf(t, 200, 300))
	const immutable = "public, max-age=31536000, immutable"

	if cc := getMedia(t, h, broken+"?w=640").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("fallback Cache-Control %q, want no-cache", cc)
	}
	if cc := getMedia(t, h, broken).Header().Get("Cache-Control"); cc != immutable {
		t.Fatalf("original Cache-Control %q", cc)
	}
	if cc := getMedia(t, h, small+"?w=640").Header().Get("Cache-Control"); cc != immutable {
		t.Fatalf("a picture no wider than the width: Cache-Control %q", cc)
	}
}

// A stored picture the sweep cannot stat (not "missing") keeps its copies,
// and a copy the sweep cannot remove does not stop it from removing the rest.
func TestMediaVariantSweepKeepsWhatItCannotJudge(t *testing.T) {
	svc, cat, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	game := addGame(t, cat, catalog.Game{Title: "Prey"})
	asset := MediaAsset{ID: "kept", GameID: game.ID, Type: AssetArtwork, Path: "games/" + game.ID + "/kept.jpg", Width: 1920, Height: 1080}
	putMedia(t, dir, asset.Path, jpegOf(t, 1920, 1080))
	if _, err := svc.store.replace(game.ID, []MediaAsset{asset}); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, target := range []string{mediaURLPrefix + asset.Path, putMedia(t, dir, "games/aaa/x.jpg", jpegOf(t, 1920, 1080)), putMedia(t, dir, "games/bbb/y.jpg", jpegOf(t, 1920, 1080))} {
		if rec := getMedia(t, h, target+"?w=640"); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", target, rec.Code)
		}
	}
	if files := variantFiles(t, dir); len(files) != 3 {
		t.Fatalf("made %v", files)
	}

	gameDir := filepath.Join(dir, mediaDirName, gamesDirName, game.ID)
	locked := filepath.Join(dir, mediaDirName, variantsDirName, gamesDirName, "aaa")
	if err := os.Chmod(gameDir, 0); err != nil { //nolint:gosec // G302: the test needs a folder that cannot be searched
		t.Fatalf("chmod: %v", err)
	}
	if err := os.Chmod(locked, 0o555); err != nil { //nolint:gosec // G302: the test needs a folder whose entries cannot be removed
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(gameDir, 0o755); err != nil { //nolint:gosec // G302: the permissions the test took away
			t.Errorf("chmod back: %v", err)
		}
		if err := os.Chmod(locked, 0o755); err != nil { //nolint:gosec // G302: the permissions the test took away
			t.Errorf("chmod back: %v", err)
		}
	})
	if _, err := os.Stat(filepath.Join(gameDir, "kept.jpg")); err == nil || os.IsNotExist(err) {
		t.Skipf("the stored picture is still readable (%v): permissions do not bind here", err)
	}

	if err := svc.store.sweepVariants(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	got := variantFiles(t, dir)
	var kept, aaa, bbb bool
	for _, f := range got {
		switch {
		case strings.Contains(f, "/kept.jpg."):
			kept = true
		case strings.Contains(f, "/aaa/"):
			aaa = true
		case strings.Contains(f, "/bbb/"):
			bbb = true
		}
	}
	if !kept {
		t.Fatalf("the copies of a picture the sweep could not stat were removed: %v", got)
	}
	if !aaa {
		t.Fatalf("the copy in the locked folder is gone: the test proves nothing: %v", got)
	}
	if bbb {
		t.Fatalf("one copy that could not be removed stopped the sweep: %v", got)
	}
}
