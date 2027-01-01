package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"typhon/internal/storage"
	"typhon/internal/uierr"
)

// Writers remain serialized even while a page save lets readers use the
// last committed index. All other operations use the ordinary RWMutex API.
type catalogMutex struct {
	sync.RWMutex
	writers sync.Mutex
}

func (m *catalogMutex) Lock()   { m.writers.Lock(); m.RWMutex.Lock() }
func (m *catalogMutex) Unlock() { m.RWMutex.Unlock(); m.writers.Unlock() }

// Only page merges change existing rows without moving them. Bound the
// rewrite cost and fold changes into the next full catalog on any other edit.
const maxPageChanges = 512

type pageChanges struct {
	Revision string       `json:"revision"`
	Rows     map[int]Game `json:"rows"`
}

func changesPath(path string) string {
	return filepath.Join(filepath.Dir(path), "catalog-changes.json")
}

// ReadStoredGames returns durable games, including page edits, for offline
// operations such as migration planning. It never sanitizes or writes files.
func ReadStoredGames(dir string) ([]Game, error) {
	games, _, err := readSnapshot(filepath.Join(dir, "catalog.json"))
	return games, err
}

func readSnapshot(path string) ([]Game, pageChanges, error) {
	var games []Game
	revision, err := storage.LoadSnapshot(path, gamesVersion, &games)
	if errors.Is(err, fs.ErrNotExist) {
		// Only a directory missing both files is an empty catalog.
		if _, sideErr := os.Stat(changesPath(path)); !errors.Is(sideErr, fs.ErrNotExist) {
			if sideErr != nil {
				return nil, pageChanges{}, fmt.Errorf("inspect catalog changes: %w", sideErr)
			}
			return nil, pageChanges{}, errors.New("catalog changes have no base snapshot")
		}
	}
	if err != nil {
		return nil, pageChanges{}, err
	}
	var changes pageChanges
	err = storage.Load(changesPath(path), 1, nil, &changes)
	if errors.Is(err, fs.ErrNotExist) {
		return games, pageChanges{Revision: revision}, nil
	}
	if err != nil {
		return nil, pageChanges{}, fmt.Errorf("load catalog changes: %w", err)
	}
	if changes.Revision == "" || len(changes.Rows) == 0 {
		return nil, pageChanges{}, errors.New("incomplete catalog changes")
	}
	if changes.Revision != revision {
		// A crash after replacing the base but before removing the old changes
		// must never replay those edits on the new catalog.
		return games, pageChanges{Revision: revision}, nil
	}
	for pos, g := range changes.Rows {
		if pos < 0 || pos >= len(games) || games[pos].ID != g.ID {
			return nil, pageChanges{}, fmt.Errorf("catalog changes: invalid row %d", pos)
		}
		games[pos] = g
	}
	return games, changes, nil
}

func (s *Service) persistGamesLocked() error {
	if s.gamesPath == "" {
		return errors.New("catalog path unavailable")
	}
	revision, err := s.writeSnapshot(nil)
	if err != nil {
		return uierr.Wrap("catalog.save_failed", err)
	}
	s.changes = pageChanges{Revision: revision}
	return nil
}

func (s *Service) writeSnapshot(rows map[int]Game) (string, error) {
	revision, err := storage.SaveListSnapshot(s.gamesPath, gamesVersion, s.games, rows)
	if err != nil {
		return "", err
	}
	if len(s.changes.Rows) != 0 {
		if err := storage.Remove(changesPath(s.gamesPath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("remove obsolete catalog changes", "error", err)
		}
	}
	return revision, nil
}

// Swap only touched rows. The same map is the undo log on entry and
// contains the staged edits on return, ready for publication after sync.
func (s *Service) swapRowsLocked(rows map[int]Game, epoch uint64) {
	for pos, g := range rows {
		rows[pos], s.games[pos] = s.games[pos], g
		s.updateIndexAtLocked(pos, rows[pos])
	}
	s.epoch = epoch
}

// persistPageLocked enters and leaves with the write lock held. During I/O
// writers stay serialized, readers see the last committed games and epoch.
func (s *Service) persistPageLocked(before map[int]Game, oldEpoch uint64) error {
	newEpoch := s.epoch
	s.swapRowsLocked(before, oldEpoch)
	s.mu.RWMutex.Unlock()
	next, err := s.writePage(before)
	s.mu.RWMutex.Lock()
	if err != nil {
		return uierr.Wrap("catalog.save_failed", err)
	}
	s.swapRowsLocked(before, newEpoch)
	s.changes = next
	return nil
}

func (s *Service) writePage(rows map[int]Game) (pageChanges, error) {
	next := pageChanges{Revision: s.changes.Revision, Rows: maps.Clone(s.changes.Rows)}
	if next.Rows == nil {
		next.Rows = maps.Clone(rows)
	} else {
		maps.Copy(next.Rows, rows)
	}
	info, err := os.Stat(s.gamesPath)
	if next.Revision == "" || len(next.Rows) > maxPageChanges || err != nil || !info.Mode().IsRegular() {
		revision, err := s.writeSnapshot(rows)
		return pageChanges{Revision: revision}, err
	}
	return next, storage.Save(changesPath(s.gamesPath), 1, next)
}
