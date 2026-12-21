package install

import (
	"fmt"
	"os"
	"path/filepath"
)

type removalVolume string

// Recheck the drive root or UNC share even if the uninstaller removed the parent.
func removalVolumeAt(dir string) (removalVolume, error) {
	volume := filepath.VolumeName(filepath.Clean(dir))
	root := volume + string(filepath.Separator)
	if _, err := os.Stat(root); err != nil {
		return "", fmt.Errorf("%w: stat %s: %w", errDriveMissing, root, err)
	}
	return removalVolume(volume), nil
}
