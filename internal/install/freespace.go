package install

import "typhon/internal/platform"

var ErrNotEnoughSpace = platform.ErrNotEnoughSpace

func CheckFreeSpace(path string, needed int64) error {
	return platform.CheckFreeSpace(path, needed)
}
