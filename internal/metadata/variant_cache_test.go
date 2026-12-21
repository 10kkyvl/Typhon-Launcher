package metadata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var (
	brokenDecoder sync.Once
	brokenReads   atomic.Int32
)

func TestVariantRemembersBrokenContentAcrossWidths(t *testing.T) {
	const signature = "typhon-invalid-variant-probe"
	brokenDecoder.Do(func() {
		image.RegisterFormat("invalid-variant-test", signature, func(io.Reader) (image.Image, error) {
			return nil, image.ErrFormat
		}, func(io.Reader) (image.Config, error) {
			brokenReads.Add(1)
			return image.Config{}, image.ErrFormat
		})
	})
	brokenReads.Store(0)
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	const rel = "games/g1/broken.jpg"
	target := putMedia(t, dir, rel, []byte(signature))
	for _, width := range []string{"256", "640", "256"} {
		rec := getMedia(t, h, target+"?w="+width)
		if !bytes.Equal(rec.Body.Bytes(), []byte(signature)) || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Fatal("a failed variant must fall back without pinning the response")
		}
	}
	if n := brokenReads.Load(); n != 1 {
		t.Errorf("read a broken original %d times", n)
	}
	putMedia(t, dir, rel, jpegOf(t, 800, 400))
	if w, _, _ := pictureSize(t, getMedia(t, h, target+"?w=256").Body.Bytes()); w != 256 {
		t.Fatalf("replacement width = %d", w)
	}
}

func TestVariantSweepLeavesStartupFree(t *testing.T) {
	_, cat, _ := newTestService(t, nil)
	svc, err := NewServiceAt(t.TempDir(), cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(svc.store.mediaRoot(), variantsDirName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// With no games directory, only the variant sweep asks for knownPaths.
	svc.store.mu.Lock()
	started := make(chan error, 1)
	go func() { started <- svc.ServiceStartup(context.Background(), application.ServiceOptions{}) }()
	select {
	case err := <-started:
		svc.store.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		svc.store.mu.Unlock()
		if err := <-started; err != nil {
			t.Fatal(err)
		}
		t.Error("startup waited for the thumbnail sweep")
	}
	if err := svc.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
}

func TestVariantRetryIsScopedToContentFailures(t *testing.T) {
	cache := newVariantCache(t.TempDir())
	const file, stamp = "poster.png", "one"
	for _, err := range []error{
		os.ErrPermission,
		fmt.Errorf("%w: %w", errVariantSource, errVariantTooTall),
		fmt.Errorf("%w: %w", errVariantSource, &os.PathError{Op: "read", Path: file, Err: os.ErrPermission}),
	} {
		cache.warnOnce(file, stamp, err)
		if cache.cannotScale(file, stamp) {
			t.Fatalf("refused retry after %v", err)
		}
	}
	cache.warnOnce(file, stamp, errVariantSource)
	if !cache.cannotScale(file, stamp) || cache.cannotScale(file, "two") {
		t.Fatal("failure was not confined to this version")
	}
}

func TestVariantWriterCanCancelDuringSweep(t *testing.T) {
	cache := newVariantCache(t.TempDir())
	done := make(chan struct{})
	cache.swept = done
	defer close(done)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cache.variant(ctx, bytes.NewReader(nil), "sized/example", 128); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel during sweep: %v", err)
	}
}
