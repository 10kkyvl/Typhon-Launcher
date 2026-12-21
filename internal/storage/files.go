package storage

import (
	"errors"
	"io/fs"
	"os"
)

// Exists follows symbolic links. Only a missing or unset path counts as
// absent. Callers making recovery decisions must check the error first.
func Exists(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// RemoveIfExists is Remove for optional files. It keeps the Windows retry
// behavior and only ignores files that are already gone.
func RemoveIfExists(path string) error {
	if err := Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// RemoveTree clears an optional directory, reporting incomplete removals.
func RemoveTree(path string) error {
	if path == "" {
		return nil
	}
	return os.RemoveAll(path)
}
