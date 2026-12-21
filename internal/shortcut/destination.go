//go:build windows || devmock

package shortcut

import (
	"errors"
	"io/fs"
	"os"
)

func checkDestination(path string, link Link) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return checkFile(path, link, info)
}
