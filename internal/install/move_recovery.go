package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"typhon/internal/hashdir"
	"typhon/internal/platform"
)

// Older versions consumed the download into .partial before committing it.
// Recheck the record after the disk probes. A retry or dismissal can win
// while the startup sweep is looking for the download.
func (s *Service) recoverMovePartial(ctx context.Context, item Installation, partial string) {
	s.mu.Lock()
	current := s.findLocked(item.ID)
	if current == nil || s.closing || ctx.Err() != nil || s.jobs[item.ID] != nil || current.Status != StatusInterrupted ||
		current.Destination != item.Destination || current.ContentRoot != item.ContentRoot || current.Mode != ModeMove ||
		!takesSource(current.Type, current.ArchivePath) || s.moveBlocksLocked(current) || s.partialReservedLocked(partial) {
		s.mu.Unlock()
		return
	}
	next := *current
	next.Status = StatusVerifying
	next.Error = ""
	if err := s.replaceAndPersistLocked(current, next); err != nil {
		s.mu.Unlock()
		slog.Warn("defer move recovery", "id", item.ID, "error", err)
		return
	}
	jobCtx, cancel := context.WithCancel(ctx)
	s.jobs[item.ID] = &job{cancel: cancel}
	s.wg.Add(1)
	s.mu.Unlock()
	platform.Emit(EventUpdated, next)
	go func() {
		defer s.wg.Done()
		defer s.endJob(item.ID)
		if err := s.finishMovePartial(jobCtx, next, partial); err != nil {
			s.fail(item.ID, err)
			return
		}
		if err := s.finalize(jobCtx, item.ID); err != nil {
			s.fail(item.ID, err)
		}
	}()
}

func (s *Service) finishMovePartial(ctx context.Context, item Installation, partial string) error {
	if item.ContentRoot == "" || item.Destination == "" || partial != item.Destination+partialSuffix {
		return errPartialRefused
	}
	if err := s.checkScratch(item, partial); err != nil {
		return err
	}
	if err := s.checkScratch(item, item.Destination); err != nil {
		return err
	}
	retire, err := s.moveRetirement(ctx, item, partial)
	if err != nil {
		return err
	}
	missing, err := dirMissing(item.ContentRoot)
	if err != nil {
		return err
	}
	if !missing {
		return errPartialRefused
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if retire != "" {
		if err := s.removeInstallDir(retire); err != nil {
			return err
		}
		if retire == partial {
			return nil
		}
	}
	// These are siblings. Keep the only complete tree intact if the rename
	// fails, including any wrapper directories that belong to the player.
	return os.Rename(partial, item.Destination)
}

type moveFiles map[string]fs.FileInfo

func inspectMoveTree(ctx context.Context, root *os.Root) (moveFiles, error) {
	entries := moveFiles{}
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// On Windows directory listings can defer the file ID lookup
		// until SameFile. Capture it while this entry is still present.
		info, err := root.Lstat(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if d.IsDir() != info.IsDir() || !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("%w: %s", errUnsafeRemoval, path)
		}
		entries[path] = info
		return nil
	})
	return entries, err
}

// A half-written directory is safe to retire only when every path and
// every byte in it also exists in .partial. A matching directory count
// tells us nothing about an interrupted write or a newly added save.
func (s *Service) moveRetirement(ctx context.Context, item Installation, partial string) (retire string, err error) {
	destination := item.Destination
	source, err := os.OpenRoot(partial)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	all, err := inspectMoveTree(ctx, source)
	if err != nil {
		return "", err
	}
	if !all.hasFile() {
		return "", errPartialRefused
	}
	var present moveFiles
	target, openErr := os.OpenRoot(destination)
	if openErr == nil {
		defer func() { err = errors.Join(err, target.Close()) }()
		present, err = inspectMoveTree(ctx, target)
		if err != nil {
			return "", err
		}
	} else if !errors.Is(openErr, fs.ErrNotExist) {
		return "", openErr
	}
	complete := len(present) == len(all)
	buf := make([]byte, 128*1024)
	for path, part := range present {
		full, ok := all[path]
		if !ok || full.IsDir() != part.IsDir() {
			return "", errDestNotEmpty
		}
		if part.IsDir() {
			continue
		}
		if part.Size() > full.Size() {
			return "", errDestNotEmpty
		}
		a, err := moveDigest(ctx, source.FS(), path, part.Size(), buf)
		if err != nil {
			return "", err
		}
		b, err := moveDigest(ctx, target.FS(), path, part.Size(), buf)
		if err != nil {
			return "", err
		}
		if a != b {
			return "", errDestNotEmpty
		}
		if full.Size() != part.Size() {
			complete = false
		}
	}
	// The game can be registered or moved while hashing a large tree.
	// Check both names again before retiring either copy.
	if err := s.checkScratch(item, partial); err != nil {
		return "", err
	}
	if err := s.checkScratch(item, destination); err != nil {
		return "", err
	}
	if err := all.recheck(ctx, source, partial); err != nil {
		return "", err
	}
	if target == nil {
		missing, err := dirMissing(destination)
		if err != nil {
			return "", err
		}
		if !missing {
			return "", errDestNotEmpty
		}
		return "", nil
	}
	if err := present.recheck(ctx, target, destination); err != nil {
		return "", err
	}
	if complete {
		return partial, nil
	}
	return destination, nil
}

func (m moveFiles) hasFile() bool {
	for _, info := range m {
		if info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func (m moveFiles) recheck(ctx context.Context, root *os.Root, path string) error {
	current, err := stageIdentity(path)
	if err != nil {
		return err
	}
	if !os.SameFile(m["."], current) {
		return errDestNotEmpty
	}
	now, err := inspectMoveTree(ctx, root)
	if err != nil {
		return err
	}
	if len(now) != len(m) {
		return errDestNotEmpty
	}
	for name, before := range m {
		after := now[name]
		if after == nil || !os.SameFile(before, after) || before.Mode() != after.Mode() ||
			before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return errDestNotEmpty
		}
	}
	return nil
}

func moveDigest(ctx context.Context, root fs.FS, path string, size int64, buf []byte) (string, error) {
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	sum, n, hashErr := hashdir.HashReader(ctx, io.LimitReader(f, size), buf)
	if err := errors.Join(hashErr, f.Close()); err != nil {
		return "", err
	}
	if n != size {
		return "", io.ErrUnexpectedEOF
	}
	return sum, nil
}
