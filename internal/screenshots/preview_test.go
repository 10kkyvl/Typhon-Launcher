package screenshots

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/catalog"
	"typhon/internal/metadata"
	"typhon/internal/settings"
)

func TestScreenshotGalleryPreview(t *testing.T) {
	dir := t.TempDir()
	cat, err := catalog.NewServiceAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	art, err := metadata.NewServiceAt(dir, cat, nil)
	if err != nil || art == nil {
		t.Fatalf("art service: %v", err)
	}
	root := filepath.Join(dir, "Screenshots")
	svc, err := NewService(func() settings.Settings {
		return settings.Settings{ScreenshotsPath: root}
	}, fakeGames{}, art.ScreenshotPreview)
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Middleware(http.NotFoundHandler())
	folder := filepath.Join(root, "g1")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "a.png")
	var original bytes.Buffer
	// A captured screen is opaque. Media thumbnails normally encode one as
	// JPEG, while a private preview still has to be served as a PNG.
	capture := image.NewRGBA(image.Rect(0, 0, 768, 432))
	for i := 3; i < len(capture.Pix); i += 4 {
		capture.Pix[i] = 255
	}
	if err := png.Encode(&original, capture); err != nil {
		t.Fatal(err)
	}
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(original.Bytes())
	get := func(method, query string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/screenshots/g1/a.png"+query, nil))
		return rec
	}
	for _, query := range []string{"", "?w=130", "?w=384&w=128", "?w=960"} {
		if got := get(http.MethodGet, query); got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), original.Bytes()) {
			t.Fatalf("%q: status %d, %d bytes", query, got.Code, got.Body.Len())
		}
	}
	got := get(http.MethodGet, "?w=384")
	cfg, err := png.DecodeConfig(got.Body)
	if err != nil || cfg.Width != 384 || cfg.Height != 216 || got.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("preview %dx%d, %v: %v", cfg.Width, cfg.Height, got.Header(), err)
	}
	head := get(http.MethodHead, "?w=384")
	if got.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("preview cache policy: %v", got.Header())
	}
	if head.Body.Len() != 0 || head.Header().Get("Content-Length") != got.Header().Get("Content-Length") {
		t.Fatalf("preview HEAD: %v", head.Header())
	}
	if got := get(http.MethodGet, ""); !bytes.Equal(got.Body.Bytes(), original.Bytes()) {
		t.Fatal("opening the original returned the preview")
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 1 {
		t.Fatalf("capture directory after preview: %v, %v", entries, err)
	}
	write([]byte("short png"))
	if got := get(http.MethodGet, "?w=384"); got.Body.String() != "short png" {
		t.Fatalf("failed preview returned %q", got.Body.String())
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got := get(http.MethodGet, "?w=384"); got.Code != http.StatusNotFound {
		t.Fatalf("deleted capture: %d", got.Code)
	}
}
