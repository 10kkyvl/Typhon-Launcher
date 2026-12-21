package download

import (
	"strings"

	"typhon/internal/download/torrentpath"
)

const PartFileSuffix = torrentpath.PartFileSuffix

func IsPartFile(name string) bool {
	return strings.HasSuffix(name, PartFileSuffix)
}
