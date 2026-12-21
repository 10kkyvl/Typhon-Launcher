package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Only journaled scratch trees use this path. An interrupted sweep leaves
// both the remaining files and the journal entry for the next startup.
func removeStagedTree(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := sweepable(path); err != nil {
		return err
	}
	before, err := stageIdentity(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return removeCheckedStage(ctx, path, before)
}

// On Windows a path-based FileInfo can defer loading its file ID until
// SameFile, after the name has been reused. Root.Lstat records the ID from
// the handle while the directory is still the one we checked.
func stageIdentity(path string) (fs.FileInfo, error) {
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	info, statErr := parent.Lstat(filepath.Base(path))
	if err := errors.Join(statErr, parent.Close()); err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", errUnsafeRemoval, path)
	}
	return info, nil
}

func removeCheckedStage(ctx context.Context, path string, before fs.FileInfo) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	opened, err := root.Stat(".")
	if err != nil {
		return errors.Join(err, root.Close())
	}
	current, err := stageIdentity(path)
	if err != nil {
		return errors.Join(err, root.Close())
	}
	if !os.SameFile(before, opened) || !os.SameFile(before, current) {
		return errors.Join(fmt.Errorf("%w: %s", errUnsafeRemoval, path), root.Close())
	}
	if err := errors.Join(clearStagedDirectory(ctx, root, "."), root.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	after, err := stageIdentity(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) {
		return fmt.Errorf("%w: %s", errUnsafeRemoval, path)
	}
	return os.Remove(path)
}

func clearStagedDirectory(ctx context.Context, root *os.Root, dir string) error {
	// Reopen between batches. Removing entries can change the offsets
	// returned by the next ReadDir on the same handle.
	const batchSize = 128
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := root.Open(dir)
		if err != nil {
			return err
		}
		entries, readErr := f.ReadDir(batchSize)
		if errors.Is(readErr, io.EOF) {
			readErr = nil
		}
		if err := errors.Join(readErr, f.Close()); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				if err := clearStagedDirectory(ctx, root, path); err != nil {
					return err
				}
			}
			if err := root.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		if len(entries) < batchSize {
			return nil
		}
	}
}
