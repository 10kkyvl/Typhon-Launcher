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
	"slices"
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
	byGame map[string][]int
	byID   map[string]int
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
	s.publishLocked(stored)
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

func (s *assetStore) publishLocked(rows []MediaAsset) {
	s.assets = rows
	s.byGame = nil
	s.byID = nil
}

func (s *assetStore) indexLocked() {
	if s.byGame != nil {
		return
	}
	s.byGame = make(map[string][]int)
	s.byID = make(map[string]int, len(s.assets))
	for i, a := range s.assets {
		s.byGame[a.GameID] = append(s.byGame[a.GameID], i)
		if _, exists := s.byID[a.ID]; !exists {
			s.byID[a.ID] = i
		}
	}
}

func (s *assetStore) listLocked(gameID string) []MediaAsset {
	s.indexLocked()
	positions := s.byGame[gameID]
	if len(positions) == 0 {
		return nil
	}
	out := make([]MediaAsset, len(positions))
	for j, pos := range positions {
		out[j] = withURL(s.assets[pos])
	}
	return out
}

func (s *assetStore) find(assetID string) (MediaAsset, bool) {
	if assetID == "" {
		return MediaAsset{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.indexLocked()
	pos, ok := s.byID[assetID]
	if !ok {
		return MediaAsset{}, false
	}
	return withURL(s.assets[pos]), true
}

type assetChange struct {
	gameID string
	assets []MediaAsset
}

func (s *assetStore) replace(gameID string, next []MediaAsset) ([]MediaAsset, error) {
	previous, err := s.replaceMany([]assetChange{{gameID, next}})
	if err != nil {
		return nil, err
	}
	return previous[0].assets, nil
}

// Return the old rows in input order. Writing a replacement never mutates
// the published slice, which is also used by the startup pruning pass.
func (s *assetStore) replaceMany(changes []assetChange) ([]assetChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := make([]assetChange, len(changes))
	changed := make(map[string]bool, len(changes))
	for i, c := range changes {
		if c.gameID == "" {
			return nil, errStorePath
		}
		old := s.listLocked(c.gameID)
		previous[i] = assetChange{c.gameID, old}
		if !slices.EqualFunc(old, c.assets, func(a, b MediaAsset) bool { a.URL = ""; b.URL = ""; return a == b }) {
			changed[c.gameID] = true
		}
	}
	if len(changed) == 0 {
		return previous, nil
	}
	kept := make([]MediaAsset, 0, len(s.assets)+len(changes))
	for _, a := range s.assets {
		if !changed[a.GameID] {
			kept = append(kept, a)
		}
	}
	for _, c := range changes {
		if !changed[c.gameID] {
			continue
		}
		for _, a := range c.assets {
			a.URL = ""
			kept = append(kept, a)
		}
	}
	if err := storage.Save(s.path, assetsVersion, kept); err != nil {
		return nil, uierr.Wrap("metadata.save_failed", fmt.Errorf("save media assets: %w", err))
	}
	s.publishLocked(kept)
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
