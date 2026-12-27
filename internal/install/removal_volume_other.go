//go:build !windows

package install

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type removalVolume unix.Fsid

// On macOS a detached disk leaves its path on the enclosing filesystem.
// A vendor uninstaller can also remove its empty parent. Walk up only for
// missing paths and require the surviving ancestor to be on the same volume.
func removalVolumeAt(dir string) (removalVolume, error) {
	for path := filepath.Dir(dir); ; {
		var stat unix.Statfs_t
		err := unix.Statfs(path, &stat)
		if err == nil {
			return removalVolume(stat.Fsid), nil
		}
		parent := filepath.Dir(path)
		if parent == path || !errors.Is(err, fs.ErrNotExist) {
			return removalVolume{}, fmt.Errorf("%w: statfs %s: %w", errDriveMissing, path, err)
		}
		path = parent
	}
}
