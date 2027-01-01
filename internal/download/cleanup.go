package download

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"typhon/internal/diskreason"
	"typhon/internal/platform"
	"typhon/internal/storage"
	"typhon/internal/uierr"
)

var (
	errCleanupUnknown = uierr.New("download.cleanup_unknown", "такой записи об оставшихся файлах нет")
	errCleanupInUse   = uierr.New("download.cleanup_in_use", "эти файлы теперь принадлежат загрузке")
	errCleanupUnsafe  = uierr.New("download.cleanup_unsafe", "путь является ссылкой, удалять его нельзя")
	errCleanupClaimed = uierr.New("download.cleanup_claimed", "в эту папку сейчас удаляют оставшиеся файлы")

	// errFolderTaken refuses to write into or delete a folder another download
	// owns.
	errFolderTaken = uierr.New("download.folder_taken", "another download owns this folder")
)

// Cleanup is a path whose download record was deleted before its files were.
// It is written to disk before the record goes, so a failed or interrupted
// removal never leaves files nobody knows about.
type Cleanup struct {
	Path       string      `json:"path"`
	At         time.Time   `json:"at"`
	DownloadID string      `json:"downloadId,omitempty"`
	Kind       payloadKind `json:"kind,omitempty"`
}

func (s *store) cleanupPath() string {
	return filepath.Join(s.dir, "cleanup.json")
}

func (s *store) loadCleanups() ([]Cleanup, error) {
	if s.dir == "" {
		return nil, errors.New("downloads path unavailable")
	}
	data, err := os.ReadFile(s.cleanupPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.cleanupPath(), err)
	}
	var list []Cleanup
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.cleanupPath(), err)
	}
	return list, nil
}

func (s *store) saveCleanups(list []Cleanup) error {
	if s.dir == "" {
		return errors.New("downloads path unavailable")
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return storage.WriteAtomic(s.cleanupPath(), data)
}

func cleanupPaths(destination, root string, flat, singleFile bool, files []FileState) []string {
	if destination == "" {
		return nil
	}
	if !flat {
		base := filepath.Join(destination, root)
		if singleFile {
			return []string{base, base + PartFileSuffix}
		}
		return []string{base}
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		if isSafeTorrentPath(f.Path) {
			out = append(out, filepath.Join(destination, filepath.FromSlash(f.Path)))
		}
	}
	return out
}

func (m *Manager) saveCleanupsLocked() error {
	if err := m.store.saveCleanups(m.cleanups); err != nil {
		return fmt.Errorf("persist cleanup list: %w", err)
	}
	return nil
}

func (m *Manager) addCleanupLocked(downloadID string, paths []string, kind payloadKind) error {
	if m.cleanupErr != nil {
		return fmt.Errorf("список оставшихся файлов не прочитан: %w", m.cleanupErr)
	}
	previous := slices.Clone(m.cleanups)
	now := time.Now()
	for _, p := range paths {
		m.cleanups = append(m.cleanups, Cleanup{Path: p, At: now, DownloadID: downloadID, Kind: kind})
	}
	if err := m.saveCleanupsLocked(); err != nil {
		m.cleanups = previous
		return err
	}
	return nil
}

func (m *Manager) removeCleanupLocked(paths []string) error {
	previous := slices.Clone(m.cleanups)
	m.cleanups = slices.DeleteFunc(m.cleanups, func(c Cleanup) bool {
		return slices.ContainsFunc(paths, func(p string) bool { return platform.SamePath(p, c.Path) })
	})
	if len(m.cleanups) == len(previous) {
		return nil
	}
	if err := m.saveCleanupsLocked(); err != nil {
		m.cleanups = previous
		return err
	}
	return nil
}

// pruneCleanupIDLocked forgets what a download was going to leave behind: the
// download is being removed with its files kept, so they are not leftovers.
func (m *Manager) pruneCleanupIDLocked(downloadID string) error {
	previous := slices.Clone(m.cleanups)
	m.cleanups = slices.DeleteFunc(m.cleanups, func(c Cleanup) bool { return c.DownloadID == downloadID })
	if len(m.cleanups) == len(previous) {
		return nil
	}
	if err := m.saveCleanupsLocked(); err != nil {
		m.cleanups = previous
		return err
	}
	return nil
}

func (m *Manager) dropCleanup(paths []string) error {
	m.lockQueue()
	defer m.mu.Unlock()
	return m.removeCleanupLocked(paths)
}

// PendingCleanups lists the files that a deleted download left on disk.
//
//wails:ignore
func (m *Manager) PendingCleanups() []Cleanup {
	m.lockQueue()
	defer m.mu.Unlock()
	return slices.Clone(m.cleanups)
}

func overlaps(a, b string) bool {
	return platform.SamePath(a, b) || platform.Inside(a, b) || platform.Inside(b, a)
}

// areaOf is the part of the disk a download writes into. A download whose
// folder is not known yet, a flat one without a file list and an in-place one
// are answerable only for their whole destination.
func areaOf(d *Download) (string, bool) {
	if d.Destination == "" {
		return "", false
	}
	if root, ok := d.DataRoot(); ok {
		return root, true
	}
	return d.Destination, true
}

// coveredLocked reports whether a current record claims the path or something
// inside or around it.
func (m *Manager) coveredLocked(path string) bool {
	for _, d := range m.items {
		if d.Flat && len(d.Files) > 0 && d.Destination != "" {
			for _, f := range d.Files {
				if isSafeTorrentPath(f.Path) && overlaps(filepath.Join(d.Destination, filepath.FromSlash(f.Path)), path) {
					return true
				}
			}
			continue
		}
		area, ok := areaOf(d)
		if !ok {
			continue
		}
		if overlaps(area, path) || platform.SamePath(area+PartFileSuffix, path) {
			return true
		}
	}
	return false
}

// folderTakenLocked reports whether a current record other than except writes
// into, around or at the .part twin of path. Unlike coveredLocked it does not
// count a record whose folder is unknown: that one would bar its whole
// destination, the downloads folder itself, and its data is never deleted.
func (m *Manager) folderTakenLocked(path, except string) bool {
	if m.folderRetiringLocked(path, except) {
		return true
	}
	return m.folderOwnedLocked(path, func(d *Download) bool { return d.ID == except })
}

func (m *Manager) folderRetiringLocked(path, except string) bool {
	for id, drop := range m.teardowns {
		if id == except || drop.area == "" {
			continue
		}
		if overlaps(drop.area, path) || overlaps(drop.area+PartFileSuffix, path) || overlaps(drop.area, path+PartFileSuffix) {
			return true
		}
	}
	return false
}

// folderOwnedLocked is folderTakenLocked over every record but those skip
// lets write next to the caller.
func (m *Manager) folderOwnedLocked(path string, skip func(*Download) bool) bool {
	for _, d := range m.items {
		if skip(d) || d.Destination == "" {
			continue
		}
		var areas []string
		switch {
		case d.Flat:
			for _, f := range d.Files {
				if isSafeTorrentPath(f.Path) {
					areas = append(areas, filepath.Join(d.Destination, filepath.FromSlash(f.Path)))
				}
			}
		case d.InPlace:
			areas = []string{d.Destination}
		default:
			if root, ok := d.DataRoot(); ok {
				areas = []string{root}
			}
		}
		for _, area := range areas {
			if overlaps(area, path) || platform.SamePath(area+PartFileSuffix, path) || platform.SamePath(area, path+PartFileSuffix) {
				return true
			}
		}
	}
	return false
}

func (m *Manager) folderTaken(path string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.folderTakenLocked(path, "")
}

// Repairs and updates may reuse game files, but never while they are
// being removed. Check the same area before attaching and before publishing.
func (m *Manager) folderTakenForTaskLocked(path string, req AddRequest) bool {
	if m.folderRetiringLocked(path, "") {
		return true
	}
	if req.Flat || req.InPlace {
		return false
	}
	return m.folderOwnedLocked(path, func(d *Download) bool { return m.replacedByUpdateLocked(d, req.Origin) })
}

func (m *Manager) folderTakenForTask(path string, req AddRequest) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.folderTakenForTaskLocked(path, req)
}

// replacedByUpdateLocked tells a download an update of origin may write over:
// a finished one nothing writes or seeds from, of the same game. The game is
// the same by the library card both updates were for, or by the catalog game
// and the distribution an update shares with the release it replaces (I-8);
// another game, another distribution or a record without them keeps its
// folder.
func (m *Manager) replacedByUpdateLocked(d *Download, origin Origin) bool {
	if origin.Purpose != PurposeUpdate || d.Status != StatusCompleted || d.Seeding || m.engines[d.ID] != nil || m.jobs[d.ID] != nil {
		return false
	}
	earlier := d.Origin
	if origin.LibraryID != "" && earlier.LibraryID == origin.LibraryID {
		return true
	}
	return origin.GameID != "" && origin.SourceID != "" && origin.DistributionID != "" &&
		earlier.GameID == origin.GameID && earlier.SourceID == origin.SourceID && earlier.DistributionID == origin.DistributionID
}

// claimedLocked reports whether a leftover removal is under way in or around
// the area.
func (m *Manager) claimedLocked(area string) bool {
	return slices.ContainsFunc(m.claims, func(claim string) bool { return overlaps(claim, area) })
}

// CleanupVerdict says whether the leftover at path may be removed now. A
// leftover whose download still has a record is never removable: the record
// is the proof the files are in use, whatever the list says.
//
//wails:ignore
func (m *Manager) CleanupVerdict(path string) (ok bool, code, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cleanupVerdictLocked(path)
}

func (m *Manager) cleanupVerdictLocked(path string) (ok bool, code, reason string) {
	var kind payloadKind
	for _, c := range m.cleanups {
		if !platform.SamePath(c.Path, path) {
			continue
		}
		if c.DownloadID != "" && m.findLocked(c.DownloadID) != nil {
			return false, diskreason.OwnedByDownload, "запись загрузки ещё существует"
		}
		// Older journals listed both a root and its alleged .part even
		// for a folder torrent. Neither entry proves ownership of a tree.
		if !c.Kind.known() || (kind != "" && c.Kind != kind) {
			return false, diskreason.Unknown, "неизвестен тип данных загрузки"
		}
		kind = c.Kind
	}
	if kind == "" {
		return false, diskreason.NoRecord, "нет записи об оставшихся файлах"
	}
	if m.coveredLocked(path) {
		return false, diskreason.OwnedByDownload, "файлы принадлежат текущей загрузке"
	}
	return true, "", ""
}

// ReserveCleanup checks the leftover and, in the same step, bars every new
// download from writing into or around it until release is called.
//
//wails:ignore
func (m *Manager) ReserveCleanup(path string) (func(), error) {
	m.lockQueue()
	defer m.mu.Unlock()
	if m.movingLocked() {
		return nil, errLibraryMoving
	}
	if ok, code, _ := m.cleanupVerdictLocked(path); !ok {
		if code == diskreason.NoRecord {
			return nil, errCleanupUnknown
		}
		return nil, errCleanupInUse
	}
	if m.admitting != 0 {
		return nil, errCleanupInUse
	}
	return m.holdFoldersLocked(path), nil
}

// ReserveMoveFolders protects the two trees being compared for deletion
// from download admission, teardown, pending cleanup and a root change.
//
//wails:ignore
func (m *Manager) ReserveMoveFolders(copyDir, liveDir string) (func(), error) {
	m.lockQueue()
	defer m.mu.Unlock()
	if m.closing || m.loadErr != nil || m.cleanupErr != nil || m.movingLocked() || m.admitting != 0 || len(m.teardowns) != 0 {
		return nil, errCleanupInUse
	}
	for _, path := range []string{copyDir, liveDir} {
		if path == "" || m.coveredLocked(path) || m.claimedLocked(path) || slices.ContainsFunc(m.cleanups, func(c Cleanup) bool { return overlaps(c.Path, path) }) {
			return nil, errCleanupInUse
		}
	}
	return m.holdFoldersLocked(copyDir, liveDir), nil
}

func (m *Manager) holdFoldersLocked(paths ...string) func() {
	m.claims = append(m.claims, paths...)
	return sync.OnceFunc(func() {
		m.lockQueue()
		defer m.mu.Unlock()
		for _, path := range paths {
			if i := slices.Index(m.claims, path); i >= 0 {
				m.claims = slices.Delete(m.claims, i, i+1)
			}
		}
	})
}

// RemoveCleanup deletes the leftover and its entry. Nothing here runs by
// itself: the user asks for it from the disk screen, after the owners of the
// surrounding folders have been asked.
//
//wails:ignore
func (m *Manager) RemoveCleanup(path string) error {
	release, err := m.ReserveCleanup(path)
	if err != nil {
		return err
	}
	defer release()
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return m.dropCleanup([]string{path})
	case err != nil:
		return fmt.Errorf("stat %s: %w", path, err)
	case info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0:
		return errCleanupUnsafe
	}
	// A second cleanup may have completed while the directory entry
	// was being read. Never fall back to a tree removal without a record.
	pending := m.PendingCleanups()
	idx := slices.IndexFunc(pending, func(c Cleanup) bool { return platform.SamePath(c.Path, path) })
	if idx < 0 {
		return errCleanupUnknown
	}
	remove := removeAll
	switch {
	case pending[idx].Kind == payloadFile && info.Mode().IsRegular():
		remove = storage.RemoveIfExists
	case pending[idx].Kind == payloadDirectory && info.IsDir():
	default:
		return errCleanupUnsafe
	}
	if err := remove(path); err != nil {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return m.dropCleanup([]string{path})
}
