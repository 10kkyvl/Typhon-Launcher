package updates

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
)

const (
	carryOverLimit = 4 << 30
	copyBufferSize = 1 << 20
)

// Game binaries and packed data are never carried over: a file the new release
// dropped must stay dropped, otherwise the installation ends up mixing builds.
var engineExtensions = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".sys": true, ".drv": true,
	".pdb": true, ".pak": true, ".pck": true, ".assets": true, ".bundle": true,
	".bank": true, ".arc": true, ".vpk": true, ".rpf": true, ".cab": true, ".msi": true,
	".bin": true, ".dat": true, ".wad": true, ".sga": true, ".big": true, ".unity3d": true,
}

type carryReport struct {
	carried int64
	skipped int64
}

// carryOverExtras keeps user files that the new installation does not provide,
// so configs, saves and mods survive a full replacement. Прервавшийся перенос —
// ошибка: после неё вызывающий обязан оставить .previous нетронутым.
func carryOverExtras(ctx context.Context, previous, current string) (carryReport, error) {
	return carryOverLimited(ctx, previous, current, carryOverLimit)
}

func carryOverLimited(ctx context.Context, previous, current string, limit int64) (carryReport, error) {
	if previous == "" || current == "" {
		return carryReport{}, errEmptyInstallDir
	}
	var report carryReport
	buf := make([]byte, copyBufferSize)
	err := filepath.WalkDir(previous, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(previous, path)
		if err != nil {
			return fmt.Errorf("relative path %s: %w", path, err)
		}
		target := filepath.Join(current, rel)
		if _, err := os.Lstat(target); err == nil {
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", target, err)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return carrySymlink(path, target)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: нерегулярный файл (%s)", rel, d.Type())
		}
		if engineExtensions[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		if report.carried+info.Size() > limit {
			report.skipped += info.Size()
			slog.Warn("carry over limit reached", "file", rel, "bytes", info.Size(), "limit", limit)
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, target, buf); err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		report.carried += info.Size()
		return nil
	})
	if err != nil {
		return report, fmt.Errorf("scan previous install %s: %w", previous, err)
	}
	if report.carried > 0 {
		slog.Info("user files carried over", "bytes", report.carried, "path", current)
	}
	return report, nil
}

func carrySymlink(path, target string) error {
	dest, err := os.Readlink(path)
	if err != nil {
		return fmt.Errorf("readlink %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(dest, target); err != nil {
		return fmt.Errorf("symlink %s: %w", target, err)
	}
	return nil
}

func copyFile(src, dst string, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() {
		if err := in.Close(); err != nil {
			slog.Warn("close source file", "path", src, "error", err)
		}
	}()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.CopyBuffer(out, in, buf); err != nil {
		return errors.Join(err, out.Close(), removeFailedCopy(dst))
	}
	// .previous удаляется сразу после переноса, поэтому данные должны лежать
	// на диске, а не в кеше записи.
	if err := out.Sync(); err != nil {
		return errors.Join(err, out.Close(), removeFailedCopy(dst))
	}
	return out.Close()
}

func removeFailedCopy(dst string) error {
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove partial copy %s: %w", dst, err)
	}
	return nil
}
