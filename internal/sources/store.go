package sources

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"typhon/internal/storage"
)

const (
	sourcesVersion  = 1
	releasesVersion = 1

	matchRulesStateVersion = 1
)

type store struct {
	dir string
}

func newStore(dir string) *store {
	return &store{dir: dir}
}

func (s *store) sourcesPath() string {
	if s.dir == "" {
		return ""
	}
	return filepath.Join(s.dir, "sources.json")
}

func (s *store) releasesPath(sourceID string) string {
	if s.dir == "" || sourceID == "" {
		return ""
	}
	return filepath.Join(s.dir, "releases", sourceID+".json")
}

type matchRulesState struct {
	Version int `json:"version"`
}

func (s *store) matchRulesPath() string {
	if s.dir == "" {
		return ""
	}
	return filepath.Join(s.dir, "match-rules.json")
}

func (s *store) loadMatchRules() (int, error) {
	path := s.matchRulesPath()
	if path == "" {
		return 0, errors.New("match rules path unavailable")
	}
	var state matchRulesState
	err := storage.Load(path, matchRulesStateVersion, nil, &state)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("load match rules: %w", err)
	}
	return state.Version, nil
}

func (s *store) saveMatchRules(version int) error {
	path := s.matchRulesPath()
	if path == "" {
		return errors.New("match rules path unavailable")
	}
	return storage.Save(path, matchRulesStateVersion, matchRulesState{Version: version})
}

// Keep the optional cache validator out of the public Source model.
type sourceRecord struct {
	Source
	TitleDigests []string `json:"titleDigests,omitempty"`
}

func (s *store) loadSources() ([]Source, error) {
	path := s.sourcesPath()
	if path == "" {
		return nil, errors.New("sources path unavailable")
	}
	var stored []sourceRecord
	err := storage.Load(path, sourcesVersion, nil, &stored)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load sources: %w", err)
	}
	list := make([]Source, len(stored))
	for i, item := range stored {
		list[i] = item.Source
		list[i].titleDigests = item.TitleDigests
	}
	return list, nil
}

func (s *store) saveSources(list []Source) error {
	path := s.sourcesPath()
	if path == "" {
		return errors.New("sources path unavailable")
	}
	var stored []sourceRecord
	if list != nil {
		stored = make([]sourceRecord, len(list))
		for i, src := range list {
			stored[i] = sourceRecord{Source: src, TitleDigests: src.titleDigests}
		}
	}
	return storage.Save(path, sourcesVersion, stored)
}

// loadReleases unmarshals straight into []*Release so the JSON decoder
// allocates each Release once. A []Release intermediate would force a
// second, separate copy of every element into the pointer slice callers
// actually keep (s.releases), doubling live memory for as long as both
// slices exist.
func (s *store) loadReleases(sourceID string) ([]*Release, error) {
	path := s.releasesPath(sourceID)
	if path == "" {
		return nil, errors.New("releases path unavailable")
	}
	var list []*Release
	err := storage.Load(path, releasesVersion, nil, &list)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load releases %s: %w", sourceID, err)
	}
	return list, nil
}

func (s *store) saveReleases(sourceID string, list []*Release) error {
	path := s.releasesPath(sourceID)
	if path == "" {
		return errors.New("releases path unavailable")
	}
	if list == nil {
		list = []*Release{}
	}
	return storage.Save(path, releasesVersion, list)
}

func (s *store) removeReleases(sourceID string) error {
	path := s.releasesPath(sourceID)
	if path == "" {
		return errors.New("releases path unavailable")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove releases %s: %w", sourceID, err)
	}
	return nil
}
