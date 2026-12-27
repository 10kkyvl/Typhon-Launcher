package library

import "regexp"

// ConsolesFolder holds console images under a games root.
const ConsolesFolder = "Consoles"

var removalStagingName = regexp.MustCompile(`\.removing(-\d+)?$`)

// IsRemovalStagingName checks the exact suffix produced by the installer.
// Discovery folds case to skip lookalikes. Recovery must match the original
// case and separately validate the journal and directory before deletion.
func IsRemovalStagingName(name string) bool {
	return removalStagingName.MatchString(name)
}
