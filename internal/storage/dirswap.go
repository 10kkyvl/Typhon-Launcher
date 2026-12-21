package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// DirectorySwap names the live directory, the verified incoming copy and
// the slot for the old directory. The caller owns the journal, exclusive
// access and any later cleanup. Staging can be empty for an in-place undo.
type DirectorySwap struct {
	Current  string
	Staging  string
	Previous string
}

// SwapState is valid under the caller's reservation until the next rename.
type SwapState struct {
	paths                      DirectorySwap
	Current, Staging, Previous bool
}

// Inspect fails closed on files, links and unreadable paths. In particular,
// a dangling link must never make a backup slot look free.
func (s DirectorySwap) Inspect() (SwapState, error) {
	if s.Current == "" || s.Previous == "" {
		return SwapState{}, fs.ErrInvalid
	}
	state := SwapState{paths: s}
	names := [...]string{s.Current, s.Staging, s.Previous}
	flags := [...]*bool{&state.Current, &state.Staging, &state.Previous}
	for i, path := range names {
		if path == "" {
			continue
		}
		found, err := inspectDirectory(path, names[:i]...)
		if err != nil {
			return SwapState{}, err
		}
		*flags[i] = found
	}
	return state, nil
}

// InspectAside checks an extra slot used for a displaced version against
// the same path and directory rules as the three main slots.
func (s DirectorySwap) InspectAside(path string) (bool, error) {
	return inspectDirectory(path, s.Current, s.Staging, s.Previous)
}

func inspectDirectory(path string, reserved ...string) (bool, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path {
		return false, fmt.Errorf("swap path %q: %w", path, fs.ErrInvalid)
	}
	for _, other := range reserved {
		if other != "" && overlappingSwapPaths(path, other) {
			return false, fmt.Errorf("overlapping swap paths %q and %q: %w", path, other, fs.ErrInvalid)
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("swap directory %q: %w", path, fs.ErrInvalid)
	}
	return true, nil
}

func overlappingSwapPaths(a, b string) bool {
	ab, err := filepath.Rel(a, b)
	if err != nil {
		return true
	}
	ba, err := filepath.Rel(b, a)
	return err != nil || filepath.IsLocal(ab) || filepath.IsLocal(ba)
}

// Install moves the current tree aside if necessary. A recovery pass can
// also complete the second rename when only staging and previous exist.
func (s SwapState) Install() error {
	if !s.Staging {
		return fmt.Errorf("staging %q: %w", s.paths.Staging, fs.ErrNotExist)
	}
	if s.Current && s.Previous {
		return fmt.Errorf("swap slot %q: %w", s.paths.Previous, fs.ErrExist)
	}
	return s.replace(s.paths.Staging, s.paths.Previous)
}

// Restore puts back the old tree, or promotes staging when it is the only
// surviving copy and the caller has established that it is complete.
// A displaced live tree must have an explicit empty slot. No tree is deleted.
func (s SwapState) Restore(displaced string) (promoted bool, err error) {
	switch {
	case s.Previous:
		if s.Current {
			if _, err := s.paths.InspectAside(displaced); err != nil {
				return false, err
			}
		}
		return false, s.replace(s.paths.Previous, displaced)
	case !s.Current && s.Staging:
		if err := s.Install(); err != nil {
			return false, err
		}
		return true, nil
	default:
		return false, nil
	}
}

func (s SwapState) replace(incoming, aside string) error {
	if s.Current {
		if aside == "" {
			return fs.ErrInvalid
		}
		if _, err := os.Lstat(aside); err == nil {
			return fmt.Errorf("swap slot %q: %w", aside, fs.ErrExist)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Rename(s.paths.Current, aside); err != nil {
			return err
		}
	}
	return os.Rename(incoming, s.paths.Current)
}
