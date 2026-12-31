package platform

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sync/errgroup"

	"typhon/internal/hashdir"
	"typhon/internal/uierr"
)

// errnoPrivilegeNotHeld is Windows ERROR_PRIVILEGE_NOT_HELD, the error
// os.Symlink returns without Developer Mode or elevation. It is not the
// generic access-denied code, so errors.Is(err, os.ErrPermission) misses it.
const errnoPrivilegeNotHeld = syscall.Errno(1314)

var (
	ErrDestExists       = uierr.New("install.dest_exists", "путь назначения уже существует")
	errNotDir           = uierr.New("install.not_dir", "источник не является папкой")
	ErrCopyVerify       = uierr.New("install.copy_verify_failed", "копирование завершилось с ошибкой проверки")
	ErrNonRegular       = uierr.New("install.non_regular_file", "неподдерживаемый тип файла в источнике")
	errSymlinkPrivilege = uierr.New("install.symlink_privilege", "нет прав на создание символических ссылок")
	errNestedPaths      = uierr.New("install.nested_paths", "источник и назначение не должны быть вложены друг в друга")
)

func CopyDir(ctx context.Context, src, dst string, onProgress func(CopyProgress)) error {
	return copyDirectory(ctx, src, dst, onProgress, nil)
}

// CopySnapshotDir copies an already sized save tree into a private staging
// directory. All writers have stopped before the caller verifies or removes it.
func CopySnapshotDir(ctx context.Context, src, dst string) error {
	group, workerCtx := errgroup.WithContext(ctx)
	jobs := make(chan snapshotFile)
	for range 4 {
		group.Go(func() error {
			buf := make([]byte, 64*1024)
			reporter := NewCopyReporter(nil, 0)
			for file := range jobs {
				if err := workerCtx.Err(); err != nil {
					return err
				}
				if err := CopyFile(workerCtx, file.src, file.dst, file.mode, reporter, buf); err != nil {
					return err
				}
			}
			return nil
		})
	}
	walkErr := copyDirectory(workerCtx, src, dst, nil, jobs)
	close(jobs)
	if err := group.Wait(); err != nil {
		return err
	}
	return walkErr
}

type snapshotFile struct {
	src, dst string
	mode     fs.FileMode
}

func copyDirectory(ctx context.Context, src, dst string, onProgress func(CopyProgress), jobs chan<- snapshotFile) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errNotDir
	}
	if err := checkNotNested(src, dst); err != nil {
		return err
	}
	if !DestinationAvailable(dst) {
		return ErrDestExists
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}

	var rep *CopyReporter
	var buf []byte
	if jobs == nil {
		total, err := DirSize(ctx, src)
		if err != nil {
			return err
		}
		rep = NewCopyReporter(onProgress, total)
		buf = make([]byte, CopyBufferSize)
	}
	walkErr := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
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
			return copySymlink(path, target)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: %s", ErrNonRegular, rel)
		}
		entry, err := d.Info()
		if err != nil {
			return err
		}
		if jobs != nil {
			select {
			case jobs <- snapshotFile{path, target, entry.Mode()}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		rep.SetFile(rel)
		return CopyFile(ctx, path, target, entry.Mode(), rep, buf)
	})
	if walkErr != nil {
		return walkErr
	}
	if rep != nil {
		rep.Flush()
	}
	return nil
}

const (
	mergeTmpSuffix   = ".typhon-tmp"
	mergeAddedList   = "added.list"
	mergeAddedFileMd = 0o644
)

// MergeDirWithBackup applies src on top of dst the way a patch does, but
// never removes a target file before a copy of it (or a record that it did
// not exist) is safely rented aside in backup: RestoreMergeBackup can then
// undo the merge after a crash at any point (invariant 13).
func MergeDirWithBackup(ctx context.Context, src, dst, backup string, onProgress func(CopyProgress)) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errNotDir
	}
	if err := checkNotNested(src, dst); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(backup, 0o755); err != nil {
		return err
	}

	total, err := DirSize(ctx, src)
	if err != nil {
		return err
	}
	rep := NewCopyReporter(onProgress, total)
	buf := make([]byte, CopyBufferSize)
	walkErr := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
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
		if err := backupBeforeReplace(target, backup, rel); err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return copySymlink(path, target)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: %s", ErrNonRegular, rel)
		}
		entry, err := d.Info()
		if err != nil {
			return err
		}
		rep.SetFile(rel)
		tmp := target + mergeTmpSuffix
		if err := CopyFile(ctx, path, tmp, entry.Mode(), rep, buf); err != nil {
			return err
		}
		return os.Rename(tmp, target)
	})
	if walkErr != nil {
		return walkErr
	}
	rep.Flush()
	return nil
}

// backupBeforeReplace moves target out of the way before MergeDirWithBackup
// overwrites it, or, when target does not exist yet, records rel in
// added.list so RestoreMergeBackup knows to delete it rather than look for
// a backup that was never made.
func backupBeforeReplace(target, backup, rel string) error {
	if _, err := os.Lstat(target); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return appendAddedList(backup, rel)
		}
		return err
	}
	backupPath := filepath.Join(backup, rel)
	if err := os.MkdirAll(filepath.Dir(backupPath), 0o755); err != nil {
		return err
	}
	return os.Rename(target, backupPath)
}

func appendAddedList(backup, rel string) error {
	f, err := os.OpenFile(filepath.Join(backup, mergeAddedList), os.O_APPEND|os.O_CREATE|os.O_WRONLY, mergeAddedFileMd)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(rel + "\n"); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Sync(); err != nil {
		return errors.Join(err, f.Close())
	}
	return f.Close()
}

// forEachAddedLine читает mergeAddedList по одной строке вместо того, чтобы
// грузить его в память целиком: os.ReadFile плюс конвертация []byte→string
// держали живыми две полные копии списка одновременно (сам буфер чтения и
// копию под string(data), от которой strings.Split берёт подстроки) — на
// патче с десятками тысяч новых файлов это заметный пик памяти на один
// откат ради списка, который в любом случае обрабатывается по одному пути.
func forEachAddedLine(path string, fn func(rel string) error) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			slog.Warn("close added list", "path", path, "error", cerr)
		}
	}()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		rel := scanner.Text()
		if rel == "" {
			continue
		}
		if err := fn(rel); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// RestoreMergeBackup undoes a MergeDirWithBackup call, whether it finished,
// failed partway, or the process crashed mid-copy. It is idempotent: a
// second call on an already-restored (or half-restored) backup completes
// without touching what a prior call already fixed.
func RestoreMergeBackup(dst, backup string) error {
	if _, err := os.Stat(backup); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	addedPath := filepath.Join(backup, mergeAddedList)
	if err := forEachAddedLine(addedPath, func(rel string) error {
		target := filepath.Join(dst, rel)
		if err := removeExisting(target); err != nil {
			return err
		}
		return removeExisting(target + mergeTmpSuffix)
	}); err != nil {
		return err
	}

	walkErr := filepath.WalkDir(backup, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(backup, path)
		if err != nil {
			return err
		}
		if rel == "." || rel == mergeAddedList {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		target := filepath.Join(dst, rel)
		if err := removeExisting(target + mergeTmpSuffix); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		//nolint:gosec // G122: backup is written only by MergeDirWithBackup and read back only here, both on the same install; nothing else can retarget path between the walk's stat and this rename (invariant 13)
		return os.Rename(path, target)
	})
	if walkErr != nil {
		return walkErr
	}
	return os.RemoveAll(backup)
}

// removeExisting clears the way for a fresh write in MergeDir; the caller
// writes the replacement right after, so a missing target is not an error.
func removeExisting(target string) error {
	//nolint:gosec // G703: target is built from a relative path produced by the caller's own WalkDir over the source tree and joined under dst, which MergeDirWithBackup has already checked against nesting (invariant 12)
	if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// copySymlink recreates a symlink instead of silently skipping it: skipping
// followed by a source RemoveAll (MoveDir's fallback path) would otherwise
// delete the link's only record.
func copySymlink(src, dst string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := removeExisting(dst); err != nil {
		return err
	}
	if err := os.Symlink(target, dst); err != nil {
		if runtime.GOOS == "windows" && (errors.Is(err, errnoPrivilegeNotHeld) || errors.Is(err, os.ErrPermission)) {
			return fmt.Errorf("%w: %s: %w", errSymlinkPrivilege, dst, err)
		}
		return err
	}
	return nil
}

func checkNotNested(src, dst string) error {
	if Inside(src, dst) || Inside(dst, src) {
		return fmt.Errorf("%w: %s, %s", errNestedPaths, src, dst)
	}
	return nil
}

// CopyDirVerified copies src into dst and hashes both trees afterward, so a
// caller that is about to do something destructive to src (or trust dst as a
// safety backup) can rely on the copy instead of just on CopyDir returning nil.
func CopyDirVerified(ctx context.Context, src, dst string, onProgress func(CopyProgress)) error {
	if err := CopyDir(ctx, src, dst, onProgress); err != nil {
		return err
	}
	return VerifyCopy(ctx, src, dst)
}

func MoveDir(ctx context.Context, src, dst string, onProgress func(CopyProgress)) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errNotDir
	}
	if err := checkNotNested(src, dst); err != nil {
		return err
	}
	if !DestinationAvailable(dst) {
		return ErrDestExists
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	renameErr := os.Rename(src, dst)
	if renameErr == nil {
		total, err := DirSize(ctx, dst)
		if err != nil {
			return err
		}
		rep := NewCopyReporter(onProgress, total)
		rep.done = total
		rep.Flush()
		return nil
	}
	slog.Info("rename failed, falling back to copy", "src", src, "dst", dst, "error", renameErr)

	if err := CopyDir(ctx, src, dst, onProgress); err != nil {
		return err
	}
	if err := VerifyCopy(ctx, src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func CopyFile(ctx context.Context, src, dst string, mode fs.FileMode, rep *CopyReporter, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer CloseReadOnly(src, in)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, CopyEntryMode(mode))
	if err != nil {
		return err
	}
	if err := CopyStream(ctx, out, in, rep, buf); err != nil {
		if cerr := out.Close(); cerr != nil {
			return fmt.Errorf("%w: close: %w", err, cerr)
		}
		return err
	}
	if err := out.Sync(); err != nil {
		if cerr := out.Close(); cerr != nil {
			return fmt.Errorf("%w: close: %w", err, cerr)
		}
		return err
	}
	return out.Close()
}

// VerifyCopy hashes both trees and compares content, not just size: two
// files of equal length can still differ, and a size-only check would let
// the caller delete the only good copy of the data.
func VerifyCopy(ctx context.Context, src, dst string) error {
	m, err := hashdir.Build(ctx, src, nil)
	if err != nil {
		return err
	}
	result, err := hashdir.Verify(ctx, dst, m, nil)
	if err != nil {
		return err
	}
	if len(result.Issues) > 0 {
		issue := result.Issues[0]
		return fmt.Errorf("%w: %s: %s", ErrCopyVerify, issue.Path, issue.Kind)
	}
	if len(result.Extra) > 0 {
		return fmt.Errorf("%w: unexpected extra file %s", ErrCopyVerify, result.Extra[0])
	}
	return nil
}

func DirSize(ctx context.Context, dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("measure %s: %w", dir, err)
	}
	return total, nil
}

func SameVolume(a, b string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	absA, err := filepath.Abs(a)
	if err != nil {
		return false
	}
	absB, err := filepath.Abs(b)
	if err != nil {
		return false
	}
	volA := filepath.VolumeName(absA)
	volB := filepath.VolumeName(absB)
	if volA == "" || volB == "" {
		return false
	}
	return strings.EqualFold(volA, volB)
}

type DestinationStatus int

const (
	DestinationMissing DestinationStatus = iota
	DestinationEmpty
	DestinationNotEmpty
	DestinationNotFolder
)

// DestinationState различает «нет», «пуста», «занята» и «не удалось узнать»: ошибка
// Stat или ReadDir (права, антивирус) не превращается ни в одно из первых трёх.
// Файл на месте папки — DestinationNotFolder: заменой пустой папке он не годится.
func DestinationState(path string) (DestinationStatus, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return DestinationMissing, nil
	}
	if err != nil {
		return DestinationNotEmpty, fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.IsDir() {
		return DestinationNotFolder, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return DestinationNotEmpty, fmt.Errorf("read dir %s: %w", path, err)
	}
	if len(entries) == 0 {
		return DestinationEmpty, nil
	}
	return DestinationNotEmpty, nil
}

// DestinationAvailable — «можно писать»: только для проверок, которые на любой ошибке
// обязаны отказать, а не объяснять причину (CopyDir, MoveDir).
func DestinationAvailable(path string) bool {
	state, err := DestinationState(path)
	return err == nil && (state == DestinationMissing || state == DestinationEmpty)
}
