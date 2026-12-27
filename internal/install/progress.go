package install

import "typhon/internal/platform"

type reporter = platform.CopyReporter

func newReporter(fn func(Progress), total int64) *reporter {
	return platform.NewCopyReporter(fn, total)
}
