//go:build !darwin || devmock

package shortcut

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Формат Windows: его используют и настоящий Windows, и devmock-сборка, где
// ярлык подменён JSON-сайдкаром, но имя на диске остаётся привычным.
const shortcutExt = ".lnk"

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

func checkFile(path string, link Link, info fs.FileInfo) error {
	if !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(path), shortcutExt) {
		return ErrOccupied
	}
	if err := matchFile(path, link); err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return ErrOccupied
	}
	return nil
}

func removeExisting(path string, link Link, info fs.FileInfo) error {
	if err := checkFile(path, link, info); err != nil {
		return err
	}
	return os.Remove(path)
}
