package relocate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"typhon/internal/library"
	"typhon/internal/platform"
)

var errCopyUnsafe = errors.New("cannot confirm the move copy is redundant")

// CopyRemovalAvailable is a cheap eligibility check for the disk report.
// Reading game data waits until the player confirms the exact path.
//
//wails:ignore
func (s *Service) CopyRemovalAvailable(c OrphanedCopy) bool {
	_, err := s.copyOwner(c)
	return err == nil
}

func (s *Service) copyOwner(c OrphanedCopy) (string, error) {
	if s.lib == nil || c.JobID == "" || !gameItem(c.GameID) || !c.MovedOn || c.HoldsGame || c.OnlyCopy {
		return "", errCopyUnsafe
	}
	j, err := s.jobSnapshot(c.JobID)
	if err != nil || j.GameID != c.GameID || !terminal(j.Stage) || j.FailedAt != "" ||
		!validCopyRoots(j) || (c.Kind == CopyStaging && (!j.Orphaned || !platform.SamePath(j.Staging, j.Target+stagingSuffix))) {
		return "", errCopyUnsafe
	}
	games := s.lib.GetGames()
	copies, err := heldCopies(j, games)
	if err != nil {
		return "", err
	}
	for _, current := range copies {
		if current.Kind != c.Kind || !platform.SamePath(current.Path, c.Path) || !current.MovedOn || current.HoldsGame || current.OnlyCopy {
			continue
		}
		for _, game := range games {
			if game.ID == c.GameID && !game.Uninstalled && game.External == nil {
				return checkLiveCopy(c.Path, game)
			}
		}
	}
	return "", errCopyUnsafe
}

func validCopyRoots(j Job) bool {
	for _, path := range []string{j.Source, j.Target} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || isVolumeRoot(path) {
			return false
		}
	}
	return filepath.Base(j.Source) == filepath.Base(j.Target) && !pathsConflict(j.Source, "", j.Target, "")
}

func checkLiveCopy(spare string, game library.Game) (string, error) {
	live := game.InstallDir
	if !filepath.IsAbs(live) || isVolumeRoot(live) || !platform.Inside(live, game.Executable) {
		return "", errCopyUnsafe
	}
	if info, err := os.Lstat(game.Executable); err != nil || !info.Mode().IsRegular() {
		return "", errCopyUnsafe
	}
	for _, path := range []string{spare, live} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", errCopyUnsafe
		}
	}
	from, err := filepath.EvalSymlinks(spare)
	if err != nil {
		return "", err
	}
	to, err := filepath.EvalSymlinks(live)
	if err != nil {
		return "", err
	}
	if pathsConflict(from, "", to, "") {
		return "", errCopyUnsafe
	}
	return live, nil
}

// RemoveOrphanedCopy never accepts an arbitrary directory from the UI.
// Recheck the journal and ownership under all the writers' reservations.
//
//wails:ignore
func (s *Service) RemoveOrphanedCopy(ctx context.Context, c OrphanedCopy) error {
	s.mu.Lock()
	if s.closing || s.recovering {
		s.mu.Unlock()
		return errCopyUnsafe
	}
	s.copyRemovals++
	s.wg.Add(1)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.copyRemovals--
		s.mu.Unlock()
		s.wg.Done()
	}()
	live, err := s.copyOwner(c)
	if err != nil {
		return err
	}
	release, err := s.lib.BeginCopyRemoval(c.GameID, live, c.Path)
	if err != nil {
		return err
	}
	defer release()
	releaseInstalls, err := s.reserveInstalls(c.Path, live)
	if err != nil {
		return err
	}
	defer releaseInstalls()
	if s.dl != nil {
		releaseDownloads, err := s.dl.ReserveMoveFolders(c.Path, live)
		if err != nil {
			return err
		}
		defer releaseDownloads()
	}
	if upd, ok := s.upd.(interface{ PathInUse(string) bool }); ok && (upd.PathInUse(c.Path) || upd.PathInUse(live)) {
		return ErrUpdateBusy
	}
	if again, err := s.copyOwner(c); err != nil || !platform.SamePath(again, live) {
		return errCopyUnsafe
	}
	if err := removeVerifiedCopy(ctx, c.Path, live); err != nil {
		return err
	}
	if job, err := s.jobSnapshot(c.JobID); err == nil && !s.holdsCopies(job) {
		return s.removeJob(job.ID)
	}
	return nil
}

type copyEntry struct {
	path        string
	spare, live fs.FileInfo
}

func (e copyEntry) unchanged(spare, live *os.Root) bool {
	check := func(root *os.Root, before fs.FileInfo) bool {
		now, err := root.Lstat(e.path)
		return err == nil && os.SameFile(before, now) && before.Mode() == now.Mode() &&
			(before.IsDir() || before.Size() == now.Size() && before.ModTime().Equal(now.ModTime()))
	}
	return check(spare, e.spare) && check(live, e.live)
}

// OpenRoot can prevent removing its directory on Windows. Close both
// handles before unlinking the empty spare, then check its identity again.
func removeVerifiedCopy(ctx context.Context, path, liveDir string) error {
	expected, err := emptyVerifiedCopy(ctx, path, liveDir)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || !os.SameFile(expected, info) {
		return errCopyUnsafe
	}
	return os.Remove(path)
}

func closeCopyInput(c io.Closer, result *error) {
	if err := c.Close(); err != nil {
		*result = errors.Join(*result, err)
	}
}

// Compare every byte before deleting the first file. Remove only the names
// checked, bottom up: a new save that appears late must survive.
func emptyVerifiedCopy(ctx context.Context, path, liveDir string) (expected fs.FileInfo, err error) {
	spare, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer closeCopyInput(spare, &err)
	live, err := os.OpenRoot(liveDir)
	if err != nil {
		return nil, err
	}
	defer closeCopyInput(live, &err)
	sameRoot := func(path string, root *os.Root) bool {
		entry, err := os.Lstat(path)
		if err != nil || !entry.IsDir() {
			return false
		}
		opened, err := root.Stat(".")
		return err == nil && os.SameFile(entry, opened)
	}
	if !sameRoot(path, spare) || !sameRoot(liveDir, live) {
		return nil, errCopyUnsafe
	}
	var entries []copyEntry
	a, b := make([]byte, 128<<10), make([]byte, 128<<10)
	err = fs.WalkDir(spare.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.FromSlash(rel)
		// Capture both IDs from handles before comparing bytes. A
		// Windows directory entry may look up its ID only on recheck.
		one, err := spare.Lstat(name)
		if err != nil {
			return err
		}
		two, err := live.Lstat(name)
		if err != nil || d.IsDir() != one.IsDir() || one.IsDir() != two.IsDir() || (one.Mode()|two.Mode())&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return errCopyUnsafe
		}
		if !one.IsDir() {
			if !one.Mode().IsRegular() || !two.Mode().IsRegular() || one.Size() != two.Size() {
				return errCopyUnsafe
			}
			if err := compareCopyFile(ctx, spare, live, name, a, b); err != nil {
				return err
			}
		} else if os.SameFile(one, two) {
			return errCopyUnsafe
		}
		entries = append(entries, copyEntry{name, one, two})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !sameRoot(path, spare) || !sameRoot(liveDir, live) {
		return nil, errCopyUnsafe
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.unchanged(spare, live) {
			return nil, errCopyUnsafe
		}
	}
	for i := len(entries) - 1; i > 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e := entries[i]
		if !sameRoot(liveDir, live) || !e.unchanged(spare, live) {
			return nil, errCopyUnsafe
		}
		if err := spare.Remove(e.path); err != nil {
			return nil, fmt.Errorf("remove verified duplicate: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errCopyUnsafe
	}
	return entries[0].spare, nil
}

func compareCopyFile(ctx context.Context, spare, live *os.Root, name string, a, b []byte) (err error) {
	first, err := spare.Open(name)
	if err != nil {
		return err
	}
	defer closeCopyInput(first, &err)
	second, err := live.Open(name)
	if err != nil {
		return err
	}
	defer closeCopyInput(second, &err)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(first, a)
		m, other := io.ReadFull(second, b)
		if n != m || !bytes.Equal(a[:n], b[:m]) {
			return errCopyUnsafe
		}
		if err == io.EOF && other == io.EOF || err == io.ErrUnexpectedEOF && other == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil || other != nil {
			return errCopyUnsafe
		}
	}
}
