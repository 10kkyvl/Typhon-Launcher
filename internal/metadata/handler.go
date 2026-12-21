package metadata

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const mediaURLPrefix = "/" + mediaDirName + "/"

//wails:ignore
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, mediaURLPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		s.serveMedia(w, r, strings.TrimPrefix(r.URL.Path, mediaURLPrefix))
	})
}

func (s *Service) serveMedia(w http.ResponseWriter, r *http.Request, rel string) {
	full, err := assetPath(s.store.mediaRoot(), rel)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("open media asset", "path", full, "error", err)
		}
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			slog.Debug("close media asset", "path", full, "error", err)
		}
	}()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	cache := "public, max-age=31536000, immutable"
	if width, ok := variantWidth(r.URL.RawQuery); ok {
		switch s.serveVariant(w, r, full, info, f, width) {
		case variantServed:
			return
		case variantFallback:
			// The copy may be made next time: the URL is not pinned to the original.
			cache = "no-cache"
		case variantNotNeeded:
		}
	}
	w.Header().Set("Content-Type", contentType(full))
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

type variantAnswer int

const (
	// variantServed: the scaled copy was the answer.
	variantServed variantAnswer = iota
	// variantNotNeeded: the original is the answer for good (no wider, or a copy itself).
	variantNotNeeded
	// variantFallback: the copy could not be made now (logged once per file) or the client has gone.
	variantFallback
)

// serveVariant answers with the picture scaled to width when the original is
// wider; otherwise it says why the original is to be served.
func (s *Service) serveVariant(w http.ResponseWriter, r *http.Request, full string, info fs.FileInfo, f *os.File, width int) variantAnswer {
	root, err := filepath.Abs(s.store.mediaRoot())
	if err != nil {
		slog.Warn("resolve media root", "error", err)
		return variantFallback
	}
	relPath, err := filepath.Rel(root, full)
	if err != nil {
		slog.Warn("media path outside its root", "path", full, "error", err)
		return variantFallback
	}
	rel := filepath.ToSlash(relPath)
	if isVariantPath(rel) {
		return variantNotNeeded
	}
	stamp := variantStamp(info)
	base := variantBase(rel, stamp, width)
	// A kept variant is answered without reading the original at all.
	variant, err := s.variants.lookup(base)
	if err != nil {
		s.variants.warnOnce(full, stamp, err)
		return variantFallback
	}
	if variant == "" {
		if s.variants.cannotScale(full, stamp) {
			return variantFallback
		}
		larger, err := wider(f, width)
		if err != nil {
			s.variants.warnOnce(full, stamp, err)
			return variantFallback
		}
		if !larger {
			return variantNotNeeded
		}
		variant, err = s.variants.variant(r.Context(), f, base, width)
		if err != nil {
			if !isCancel(err) {
				s.variants.warnOnce(full, stamp, err)
			}
			return variantFallback
		}
	}
	vf, err := os.Open(variant) //nolint:gosec // G703: variant is a file assetPath resolved under the media root
	if err != nil {
		s.variants.warnOnce(full, stamp, err)
		return variantFallback
	}
	defer func() {
		if err := vf.Close(); err != nil {
			slog.Debug("close media variant", "path", variant, "error", err)
		}
	}()
	vinfo, err := vf.Stat()
	if err != nil {
		s.variants.warnOnce(full, stamp, err)
		return variantFallback
	}
	w.Header().Set("Content-Type", contentType(variant))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, vinfo.Name(), vinfo.ModTime(), vf)
	return variantServed
}

func contentType(full string) string {
	switch strings.ToLower(filepath.Ext(full)) {
	case ".png":
		return "image/png"
	default:
		return "image/jpeg"
	}
}
