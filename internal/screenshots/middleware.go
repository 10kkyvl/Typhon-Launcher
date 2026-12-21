package screenshots

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

//wails:ignore
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, URLPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		s.serve(w, r, strings.TrimPrefix(r.URL.Path, URLPrefix))
	})
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request, rel string) {
	gameID, name, ok := strings.Cut(rel, "/")
	if !ok || !validSegment(gameID) || !validShotName(name) {
		http.NotFound(w, r)
		return
	}
	root := s.config().ScreenshotsPath
	if root == "" {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(root, gameID, name)
	info, err := os.Lstat(full) //nolint:gosec // G703: gameID and name passed validSegment/validShotName above (invariant 32): no separators, no "..", fixed .png extension.
	if err != nil || !info.Mode().IsRegular() {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("stat screenshot", "path", full, "error", err)
		}
		http.NotFound(w, r)
		return
	}
	f, err := os.OpenInRoot(root, filepath.Join(gameID, name))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("open screenshot", "error", err)
		}
		http.NotFound(w, r)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			slog.Debug("close screenshot", "error", err)
		}
	}()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if s.preview != nil && r.URL.RawQuery != "" {
		// Preserve the file offset for the full-size fallback on decode failure.
		data, err := s.preview(r.Context(), io.NewSectionReader(f, 0, opened.Size()), r.URL.RawQuery)
		if r.Context().Err() != nil {
			return
		}
		if err != nil {
			slog.Debug("make screenshot preview", "error", err)
		} else if len(data) != 0 {
			w.Header().Set("Cache-Control", "private, no-store")
			http.ServeContent(w, r, name, opened.ModTime(), bytes.NewReader(data))
			return
		}
	}
	http.ServeContent(w, r, name, opened.ModTime(), f)
}
