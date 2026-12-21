package metadata

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"typhon/internal/storage"
	"typhon/internal/uierr"
)

const (
	assetsVersion     = 1
	assetsFileName    = "media_assets.json"
	mediaDirName      = "media"
	gamesDirName      = "games"
	candidatesDirName = "candidates"
)

var errStorePath = errors.New("каталог медиаданных недоступен")

type assetStore struct {
	mu     sync.Mutex
	path   string
	root   string
	assets []MediaAsset
}

func newAssetStore(dir string) (*assetStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errStorePath
	}
	s := &assetStore{
		path: filepath.Join(dir, assetsFileName),
		root: filepath.Join(dir, mediaDirName),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *assetStore) load() error {
	var stored []MediaAsset
	err := storage.Load(s.path, assetsVersion, nil, &stored)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load media assets: %w", err)
	}
	s.assets = stored
	return nil
}

func (s *assetStore) mediaRoot() string {
	return s.root
}

func (s *assetStore) candidatesRoot() string {
	return filepath.Join(s.root, candidatesDirName)
}

func (s *assetStore) list(gameID string) []MediaAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked(gameID)
}

func (s *assetStore) listLocked(gameID string) []MediaAsset {
	var out []MediaAsset
	for _, a := range s.assets {
		if a.GameID != gameID {
			continue
		}
		out = append(out, withURL(a))
	}
	return out
}

func (s *assetStore) find(assetID string) (MediaAsset, bool) {
	if assetID == "" {
		return MediaAsset{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.assets {
		if a.ID == assetID {
			return withURL(a), true
		}
	}
	return MediaAsset{}, false
}

func (s *assetStore) replace(gameID string, next []MediaAsset) ([]MediaAsset, error) {
	if gameID == "" {
		return nil, errStorePath
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	previous := s.listLocked(gameID)
	before := s.assets
	kept := make([]MediaAsset, 0, len(s.assets)+len(next))
	for _, a := range s.assets {
		if a.GameID == gameID {
			continue
		}
		kept = append(kept, a)
	}
	for _, a := range next {
		a.URL = ""
		kept = append(kept, a)
	}
	s.assets = kept
	if err := storage.Save(s.path, assetsVersion, s.assets); err != nil {
		s.assets = before
		return nil, uierr.Wrap("metadata.save_failed", fmt.Errorf("save media assets: %w", err))
	}
	return previous, nil
}

// Cleanup trusts only files named by writeAsset. A stale index is never
// authority to remove another game's file or follow a directory link.
func storedImagePath(rel string) (game, id string, ok bool) {
	folder, file := path.Split(rel)
	ext := path.Ext(file)
	if ext != ".jpg" && ext != ".png" {
		return "", "", false
	}
	game, ok = strings.CutPrefix(strings.TrimSuffix(folder, "/"), gamesDirName+"/")
	id = strings.TrimSuffix(file, ext)
	return game, id, ok && assetNamePattern.MatchString(game) && assetNamePattern.MatchString(id)
}

func (s *assetStore) cleanupRoot() (*os.Root, error) {
	info, err := os.Lstat(s.root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errAssetPath
	}
	return os.OpenRoot(s.root)
}

func checkMediaFolder(root *os.Root, dir string) error {
	for ; dir != "."; dir = path.Dir(dir) {
		info, err := root.Lstat(filepath.FromSlash(dir))
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errAssetPath
		}
	}
	return nil
}

func closeMediaRoot(root *os.Root) {
	if err := root.Close(); err != nil {
		slog.Warn("close media directory", "error", err)
	}
}

func (s *assetStore) removeFiles(assets []MediaAsset) {
	if len(assets) == 0 {
		return
	}
	root, err := s.cleanupRoot()
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("open media directory for cleanup", "error", err)
		}
		return
	}
	defer closeMediaRoot(root)
	for _, a := range assets {
		game, id, ok := storedImagePath(a.Path)
		if !ok || game != a.GameID || id != a.ID {
			slog.Warn("unexpected media asset path", "asset", a.ID)
			continue
		}
		if err := removeMediaFile(root, a.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("remove media asset", "asset", a.ID, "error", err)
			continue
		}
		removeVariants(root, a.Path)
	}
}

func removeMediaFile(root *os.Root, rel string) error {
	if err := checkMediaFolder(root, path.Dir(rel)); err != nil {
		return err
	}
	name := filepath.FromSlash(rel)
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errAssetPath
	}
	return root.Remove(name)
}

func (s *assetStore) sweep(ctx context.Context) error {
	root, err := s.cleanupRoot()
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errAssetPath) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open media root: %w", err)
	}
	defer closeMediaRoot(root)
	if err := checkMediaFolder(root, gamesDirName); errors.Is(err, fs.ErrNotExist) || errors.Is(err, errAssetPath) {
		return nil
	} else if err != nil {
		return err
	}
	known := s.knownPaths()
	var orphans []string
	walkErr := fs.WalkDir(root.FS(), gamesDirName, func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if d.Type().IsRegular() && !known[rel] {
			if _, _, ok := storedImagePath(rel); ok {
				orphans = append(orphans, rel)
			}
		}
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("scan media root: %w", walkErr)
	}
	for _, rel := range orphans {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := removeMediaFile(root, rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove orphan media file %s: %w", rel, err)
		}
	}
	return nil
}

func (s *assetStore) knownPaths() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := make(map[string]bool, len(s.assets))
	for _, a := range s.assets {
		known[path.Clean(a.Path)] = true
	}
	return known
}

func (s *assetStore) clearCandidates() error {
	if err := os.RemoveAll(s.candidatesRoot()); err != nil {
		return fmt.Errorf("clear candidate cache: %w", err)
	}
	return nil
}

func withURL(a MediaAsset) MediaAsset {
	a.URL = "/" + path.Join(mediaDirName, a.Path)
	return a
}

func newAssetID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate asset id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
