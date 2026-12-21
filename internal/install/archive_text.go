package install

import (
	"strconv"

	"typhon/internal/platform"
)

const entryLabelRunes = 96

func entryLabel(name string) string {
	return strconv.Quote(platform.SanitizeDisplayText(name, entryLabelRunes))
}
