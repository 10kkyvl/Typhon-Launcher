package install

import (
	"context"

	"typhon/internal/platform"
)

// Keep the install API available for existing callers of the file operations.
func CopyDir(ctx context.Context, src, dst string, onProgress func(Progress)) error {
	return platform.CopyDir(ctx, src, dst, onProgress)
}

func CopyDirVerified(ctx context.Context, src, dst string, onProgress func(Progress)) error {
	return platform.CopyDirVerified(ctx, src, dst, onProgress)
}

func MoveDir(ctx context.Context, src, dst string, onProgress func(Progress)) error {
	return platform.MoveDir(ctx, src, dst, onProgress)
}

func MergeDirWithBackup(ctx context.Context, src, dst, backup string, onProgress func(Progress)) error {
	return platform.MergeDirWithBackup(ctx, src, dst, backup, onProgress)
}

func RestoreMergeBackup(dst, backup string) error {
	return platform.RestoreMergeBackup(dst, backup)
}

func DirSize(ctx context.Context, dir string) (int64, error) {
	return platform.DirSize(ctx, dir)
}

func SameVolume(a, b string) bool {
	return platform.SameVolume(a, b)
}

type destStatus = platform.DestinationStatus

const (
	destMissing   = platform.DestinationMissing
	destEmpty     = platform.DestinationEmpty
	destNotEmpty  = platform.DestinationNotEmpty
	destNotFolder = platform.DestinationNotFolder
)

func destState(path string) (destStatus, error) {
	return platform.DestinationState(path)
}
