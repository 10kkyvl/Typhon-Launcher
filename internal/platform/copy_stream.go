package platform

import (
	"context"
	"io"
	"io/fs"
)

const CopyBufferSize = 256 * 1024

func CopyEntryMode(mode fs.FileMode) fs.FileMode {
	if mode.Perm()&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

func CopyStream(ctx context.Context, dst io.Writer, src io.Reader, rep *CopyReporter, buf []byte) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, err := dst.Write(buf[:n]); err != nil {
				return err
			}
			rep.Add(int64(n))
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
