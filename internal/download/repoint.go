package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"typhon/internal/hashdir"
	"typhon/internal/platform"
	"typhon/internal/uierr"
)

// Repoint runs inside a library move: the move's words for these codes live
// in frontend/src/lib/relocate/moveMessages.ts.
var (
	errRepointEmptyPath    = uierr.New("download.repoint_no_path", "downloads move path is empty")
	errRepointSamePath     = uierr.New("download.repoint_same_path", "new downloads path is the old one")
	errRepointNested       = uierr.New("download.repoint_nested", "old and new downloads paths are nested")
	errDownloadsActive     = uierr.New("download.repoint_active", "a download is not settled")
	errRepointVerifyFailed = uierr.New("download.repoint_verify_failed", "moved downloads failed verification")
	errRepointNotDir       = uierr.New("download.repoint_not_dir", "downloads path is not a directory")
	errRepointNonRegular   = uierr.New("download.repoint_non_regular", "unsupported file type in the downloads folder")
	errRepointOldRootStuck = uierr.New("download.repoint_old_root_left", "downloads moved, old folder not removed")
	errRepointTargetNotDir = uierr.New("download.repoint_target_not_dir", "new downloads path is a file")
)

// RepointRefused tells a Repoint the manager refused before it touched
// anything (a download not settled, the manager not started or shutting
// down) from one that failed: the same call may be asked again later.
func RepointRefused(err error) bool {
	switch uierr.Code(err) {
	case uierr.Code(errDownloadsActive), uierr.Code(errUnavailable):
		return true
	}
	return false
}

var errLibraryMoving = uierr.New("download.library_moving", "the library is moving")

func (m *Manager) movingLocked() bool { return m.libraryMoving || m.repointing }

// A download can open its destination well before the new record is listed.
func (m *Manager) beginAdmission(destination string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return m.noClientLocked()
	}
	if m.movingLocked() {
		return errLibraryMoving
	}
	if m.claimedLocked(strings.TrimSpace(destination)) {
		return errCleanupClaimed
	}
	m.admitting++
	m.wg.Add(1)
	return nil
}

func (m *Manager) endAdmission() {
	m.mu.Lock()
	m.admitting--
	m.mu.Unlock()
	m.wg.Done()
}

func (m *Manager) canRepointLocked(allowPaused bool) error {
	if m.closing || m.loadErr != nil {
		return errUnavailable
	}
	if m.repointing || m.admitting != 0 || len(m.jobs) != 0 || len(m.teardowns) != 0 || len(m.claims) != 0 {
		return errDownloadsActive
	}
	for _, d := range m.items {
		if d.deleting || !downloadSettled(d.Status) || (!allowPaused && d.Status == StatusPaused) {
			return fmt.Errorf("%s: %w", d.Name, errDownloadsActive)
		}
	}
	return nil
}

// ReserveLibraryMove keeps new writers out until the library root has been
// saved. Recovery can rebase a paused record without starting its download.
//
//wails:ignore
func (m *Manager) ReserveLibraryMove(recovering bool) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.libraryMoving {
		return nil, errDownloadsActive
	}
	if err := m.canRepointLocked(recovering); err != nil {
		return nil, err
	}
	m.libraryMoving = true
	return sync.OnceFunc(func() {
		m.mu.Lock()
		m.libraryMoving = false
		m.mu.Unlock()
	}), nil
}

// Repoint moves the whole downloads tree from oldRoot to newRoot and makes
// every stored Destination agree with the new location. It is used when the
// library root moves: settings derives DownloadsPath from LibraryPath, so
// there is no separate "move downloads" setting, only this operation.
//
// Repoint is self-contained: it validates, stops live torrents, moves the
// tree and rewrites bookkeeping in one call. It does not checkpoint through
// internal/relocate's journal (that package cannot reach into m.engines),
// so a process crash during the rare cross-volume copy fallback is not
// resumable — see the caller's risk notes.
//
//wails:ignore
func (m *Manager) Repoint(ctx context.Context, oldRoot, newRoot string) error {
	oldRoot = strings.TrimSpace(oldRoot)
	newRoot = strings.TrimSpace(newRoot)
	if oldRoot == "" || newRoot == "" {
		return errRepointEmptyPath
	}
	oldRoot = filepath.Clean(oldRoot)
	newRoot = filepath.Clean(newRoot)
	if platform.SamePath(oldRoot, newRoot) {
		return errRepointSamePath
	}
	if platform.Inside(oldRoot, newRoot) || platform.Inside(newRoot, oldRoot) {
		return errRepointNested
	}

	m.mu.Lock()
	if m.closing || m.ctx == nil {
		// A restore spawned behind ServiceShutdown's wait would race it; and
		// before the start the list is unread, so no record would follow the
		// files.
		m.mu.Unlock()
		return errUnavailable
	}
	if err := m.canRepointLocked(true); err != nil {
		m.mu.Unlock()
		return err
	}
	m.repointing = true
	restore := false
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.repointing = false
		if restore {
			m.spawnTrackedLocked(m.restoreNow)
		}
	}()
	dropIDs := make([]string, 0, len(m.engines))
	for id := range m.engines {
		dropIDs = append(dropIDs, id)
	}
	m.mu.Unlock()

	for _, id := range dropIDs {
		m.mu.Lock()
		eng := m.engines[id]
		delete(m.engines, id)
		m.mu.Unlock()
		if eng != nil {
			eng.drop()
		}
	}

	// errRepointOldRootStuck means the verified copy is complete under newRoot
	// and the removal of oldRoot stopped part way: the records follow the copy
	// and the leftover is still reported for the caller's retry, which finds
	// no record left under oldRoot and only finishes the removal.
	moveErr := moveTreeIfPresent(ctx, oldRoot, newRoot)
	if moveErr != nil && !errors.Is(moveErr, errRepointOldRootStuck) {
		// The files are still under oldRoot and the records still point there:
		// bring the engines back so seeding does not stop until a restart.
		restore = true
		return moveErr
	}

	m.mu.Lock()
	type moved struct {
		item *Download
		was  string
	}
	changed := make([]moved, 0, len(m.items))
	for _, d := range m.items {
		if !platform.Inside(oldRoot, d.Destination) {
			continue
		}
		rel, err := filepath.Rel(oldRoot, d.Destination)
		if err != nil {
			for _, c := range changed {
				c.item.Destination = c.was
			}
			m.mu.Unlock()
			return fmt.Errorf("rebase destination %s: %w", d.Destination, err)
		}
		changed = append(changed, moved{item: d, was: d.Destination})
		d.Destination = filepath.Join(newRoot, rel)
	}
	if len(changed) > 0 {
		if err := m.persistLocked(); err != nil {
			if moveErr != nil {
				// The old records stay what is saved. The engines stay down:
				// part of their files is gone from oldRoot, and the retry
				// of the move rebases the records and restores them.
				for _, c := range changed {
					c.item.Destination = c.was
				}
				m.mu.Unlock()
				return fmt.Errorf("persist downloads: %w; %w", err, moveErr)
			}
			m.mu.Unlock()
			// The files already live under newRoot. Memory may only be rolled
			// back if the files come back too; otherwise the records keep
			// describing the disk and the next successful persist saves them.
			if backErr := moveTreeIfPresent(ctx, newRoot, oldRoot); backErr == nil {
				m.mu.Lock()
				for _, c := range changed {
					c.item.Destination = c.was
				}
				m.mu.Unlock()
			} else {
				slog.Error("repoint: downloads moved but the state could not be saved and the move back failed",
					"old", oldRoot, "new", newRoot, "error", backErr)
			}
			restore = true
			return fmt.Errorf("persist downloads: %w", err)
		}
	}
	m.mu.Unlock()
	restore = true
	return moveErr
}

func downloadSettled(s Status) bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusPaused
}

// moveTreeIfPresent moves oldRoot to newRoot. A missing oldRoot is not an
// error: it means there is nothing to move yet, or (on a recovery retry)
// that a previous call already finished the move.
func moveTreeIfPresent(ctx context.Context, oldRoot, newRoot string) error {
	info, err := os.Stat(oldRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", oldRoot, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: %w", oldRoot, errRepointNotDir)
	}
	if err := os.MkdirAll(filepath.Dir(newRoot), 0o755); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Повторный вход после аварии в окне между удавшимся переименованием и
	// неудавшимся удалением старой папки. Данные уже на новом месте: копировать
	// их второй раз нельзя, и переименовать поверх занятого пути тоже нельзя —
	// без этой ветки перенос корня библиотеки застревал бы навсегда.
	populated, err := targetHasEntries(newRoot)
	if err != nil {
		return err
	}
	if populated {
		manifest, err := hashdir.Build(ctx, oldRoot, nil)
		if err != nil {
			return err
		}
		result, err := hashdir.Verify(ctx, newRoot, manifest, nil)
		if err != nil {
			return err
		}
		// Удаление старой папки могло остановиться на полпути: тогда в ней
		// осталась только часть дерева, а в новой лежит всё, так что лишние
		// файлы в новой папке (result.Extra) — ожидаемое состояние, а не
		// расхождение. Старую папку можно снести, когда каждый её файл есть в
		// новой с тем же содержимым; любое отличие остаётся ошибкой.
		if len(result.Issues) != 0 {
			return errRepointVerifyFailed
		}
		if rmErr := os.RemoveAll(oldRoot); rmErr != nil {
			return fmt.Errorf("%w: %s: %w", errRepointOldRootStuck, oldRoot, rmErr)
		}
		return nil
	}
	// Пустой каталог назначения создаётся при настройке библиотеки, а
	// os.Rename на занятый путь на Windows падает.
	if err := os.Remove(newRoot); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("clear empty %s: %w", newRoot, err)
	}
	if err := os.Rename(oldRoot, newRoot); err == nil {
		return nil
	}

	staging := newRoot + ".repoint-staging"
	if err := os.RemoveAll(staging); err != nil {
		return fmt.Errorf("clear staging %s: %w", staging, err)
	}
	manifest, err := hashdir.Build(ctx, oldRoot, nil)
	if err != nil {
		return err
	}
	if err := copyTree(ctx, oldRoot, staging); err != nil {
		removeBestEffort(staging)
		return err
	}
	result, err := hashdir.Verify(ctx, staging, manifest, nil)
	if err != nil {
		removeBestEffort(staging)
		return err
	}
	if len(result.Issues) > 0 || len(result.Extra) > 0 {
		removeBestEffort(staging)
		return fmt.Errorf("%w: %s", errRepointVerifyFailed, staging)
	}
	if err := os.Rename(staging, newRoot); err != nil {
		return err
	}
	if err := os.RemoveAll(oldRoot); err != nil {
		return fmt.Errorf("%w: %s: %w", errRepointOldRootStuck, oldRoot, err)
	}
	return nil
}

// targetHasEntries reports whether path is a directory that already holds
// something. A missing path holds nothing. Anything else that is not a
// directory is somebody's file and must not be cleared out of the way, so it
// is an error; the kind is asked for before the directory is read because
// reading a file as a directory fails differently per OS (Windows reports it
// as a missing path, which would read as "empty" and let the caller delete it).
func targetHasEntries(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s: %w", path, errRepointTargetNotDir)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	return len(entries) > 0, nil
}

func removeBestEffort(path string) {
	if err := os.RemoveAll(path); err != nil {
		slog.Warn("remove repoint staging", "path", path, "error", err)
	}
}

// copyTree is a trimmed copy of internal/install's CopyDir. It cannot be
// reused directly: internal/install imports internal/download, so the
// reverse import would be a cycle.
func copyTree(ctx context.Context, src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return copySymlinkRepoint(path, target)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: %s", errRepointNonRegular, rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFileRepoint(ctx, path, target, info.Mode(), buf)
	})
}

func copySymlinkRepoint(src, dst string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.Symlink(target, dst)
}

func copyFileRepoint(ctx context.Context, src, dst string, mode fs.FileMode, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		closeAndLog(in, src)
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm()|0o600)
	if err != nil {
		closeAndLog(in, src)
		return err
	}
	if err := copyStreamRepoint(ctx, out, in, buf); err != nil {
		closeAndLog(in, src)
		if cerr := out.Close(); cerr != nil {
			return fmt.Errorf("%w: close: %w", err, cerr)
		}
		return err
	}
	closeErr := in.Close()
	if err := out.Sync(); err != nil {
		if cerr := out.Close(); cerr != nil {
			return fmt.Errorf("%w: close: %w", err, cerr)
		}
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return closeErr
}

func closeAndLog(f *os.File, path string) {
	if err := f.Close(); err != nil {
		slog.Warn("close file", "path", path, "error", err)
	}
}

func copyStreamRepoint(ctx context.Context, out *os.File, in *os.File, buf []byte) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}
