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

	"typhon/internal/hashdir"
	"typhon/internal/platform"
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

func carryOverLimited(ctx context.Context, previous, current string, limit int64) (report carryReport, err error) {
	if previous == "" || current == "" {
		return report, errEmptyInstallDir
	}
	from, err := openCarryDir(previous)
	if err != nil {
		return report, err
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	to, err := openCarryDir(current)
	if err != nil {
		return report, err
	}
	defer func() { err = errors.Join(err, to.Close()) }()

	buf := make([]byte, copyBufferSize)
	var copies []carriedFile
	err = fs.WalkDir(from.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		if _, err := to.Lstat(rel); err == nil {
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", rel, err)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return carrySymlink(from, to, rel)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: нерегулярный файл (%s)", rel, d.Type())
		}
		if engineExtensions[strings.ToLower(filepath.Ext(rel))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", rel, err)
		}
		if info.Size() > limit-report.carried {
			report.skipped += info.Size()
			slog.Warn("carry over limit reached", "file", rel, "bytes", info.Size(), "limit", limit)
			return nil
		}
		file := carriedFile{rel: rel, size: info.Size()}
		if err := file.copy(ctx, from, to, buf); err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		copies = append(copies, file)
		report.carried += file.size
		return nil
	})
	if err != nil {
		return report, fmt.Errorf("scan previous install %s: %w", previous, err)
	}
	// Reopen both trees after the copy pass. A same-size error in an
	// earlier save must prevent the rollback copy from being retired.
	for _, file := range copies {
		if err := file.verify(ctx, from, to, buf); err != nil {
			return report, fmt.Errorf("verify %s: %w", file.rel, err)
		}
	}
	if report.carried > 0 {
		slog.Info("user files carried over", "bytes", report.carried, "path", current)
	}
	return report, ctx.Err()
}

func openCarryDir(dir string) (*os.Root, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: %w", dir, errEmptyInstallDir)
	}
	return os.OpenRoot(dir)
}

func carrySymlink(from, to *os.Root, rel string) error {
	dest, err := from.Readlink(rel)
	if err != nil {
		return fmt.Errorf("readlink %s: %w", rel, err)
	}
	if err := to.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return err
	}
	if err := to.Symlink(dest, rel); err != nil {
		return fmt.Errorf("symlink %s: %w", rel, err)
	}
	return nil
}

type carriedFile struct {
	rel  string
	size int64
}

func (f carriedFile) copy(ctx context.Context, from, to *os.Root, buf []byte) (err error) {
	in, err := from.Open(f.rel)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	if err := to.MkdirAll(filepath.Dir(f.rel), 0o755); err != nil {
		return err
	}
	out, err := to.OpenFile(f.rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// Limit a growing source to the bytes charged against the budget.
	err = platform.CopyStream(ctx, out, io.LimitReader(in, f.size), platform.NewCopyReporter(nil, f.size), buf)
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		if removeErr := to.Remove(f.rel); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return errors.Join(err, fmt.Errorf("remove partial copy %s: %w", f.rel, removeErr))
		}
	}
	return err
}

func (f carriedFile) hash(ctx context.Context, root *os.Root, buf []byte) (string, error) {
	info, err := root.Lstat(f.rel)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != f.size {
		return "", platform.ErrCopyVerify
	}
	file, err := root.Open(f.rel)
	if err != nil {
		return "", err
	}
	hash, size, err := hashdir.HashOpenFile(ctx, file, buf)
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if size != f.size {
		return "", platform.ErrCopyVerify
	}
	return hash, nil
}

func (f carriedFile) verify(ctx context.Context, from, to *os.Root, buf []byte) error {
	original, err := f.hash(ctx, from, buf)
	if err != nil {
		return err
	}
	copied, err := f.hash(ctx, to, buf)
	if err != nil {
		return err
	}
	if copied != original {
		return platform.ErrCopyVerify
	}
	return nil
}
