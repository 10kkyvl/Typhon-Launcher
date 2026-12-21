package install

import (
	"strings"
	"sync"

	"typhon/internal/library"
)

// Busy reports whether gameID has an installation in a non-terminal status.
// Used by internal/relocate to refuse moving a game while it is still being
// installed, extracted, or waiting on the user.
//
//wails:ignore
func (s *Service) Busy(gameID string) bool {
	if gameID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.items {
		if item.GameID == gameID && active(item.Status) {
			return true
		}
	}
	return false
}

// WorkRunning reports whether an install or a removal is running now: the
// work the launcher's shutdown would wait for or cut short. The self-update
// asks it before it quits the launcher. A pre-elevated broker counts only
// while it runs an installer, and then through that install's job: an idle
// one waits out a whole download and stops within seconds at shutdown.
//
//wails:ignore
func (s *Service) WorkRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.jobs) > 0 || s.removing > 0 {
		return true
	}
	for _, item := range s.items {
		if transient(item.Status) {
			return true
		}
	}
	return false
}

func installTouches(item *Installation, path string) bool {
	if path == "" || (external(item.Type) && item.Destination == "") {
		return true
	}
	return hasInstallPath(item, path)
}

func hasInstallPath(item *Installation, path string) bool {
	for _, p := range []string{item.Destination, item.SourcePath, item.ContentRoot, partialPath(item)} {
		if sharesPath(path, p) {
			return true
		}
	}
	return false
}

func (s *Service) moveBlocksLocked(item *Installation) bool {
	for path := range s.movePaths {
		if installTouches(item, path) {
			return true
		}
	}
	return false
}

// A plan may reclaim a destination before the installation record exists.
// A startup sweep may also write files without a running installation.
func (s *Service) holdWork(item Installation) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.moveBlocksLocked(&item) {
		return nil, library.ErrGameMoving
	}
	if s.fileWork == nil {
		s.fileWork = make(map[*Installation]struct{})
	}
	s.fileWork[&item] = struct{}{}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.fileWork, &item)
	}, nil
}

func (s *Service) pathInUseLocked(path string) bool {
	for _, item := range s.items {
		if (active(item.Status) || s.jobs[item.ID] != nil) && installTouches(item, path) {
			return true
		}
	}
	for item := range s.fileWork {
		if installTouches(item, path) {
			return true
		}
	}
	for key := range s.reservedPartials {
		if path == "" || sharesPath(path, key) || sharesPath(path, strings.TrimSuffix(key, partialSuffix)) {
			return true
		}
	}
	return false
}

// ReserveMove excludes installs from a move's paths, including nested
// folders. A library move without paths freezes admission across its queue.
//
//wails:ignore
func (s *Service) ReserveMove(paths ...string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(paths) == 0 {
		paths = []string{""}
	} else {
		filtered := make([]string, 0, len(paths))
		for _, path := range paths {
			if path != "" {
				filtered = append(filtered, path)
			}
		}
		paths = filtered
	}
	for _, path := range paths {
		if s.pathInUseLocked(path) || (path == "" && s.removing > 0) {
			return nil, errBusy
		}
	}
	if s.movePaths == nil {
		s.movePaths = make(map[string]int)
	}
	for _, path := range paths {
		s.movePaths[path]++
	}
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, path := range paths {
			s.movePaths[path]--
			if s.movePaths[path] == 0 {
				delete(s.movePaths, path)
			}
		}
	}), nil
}
