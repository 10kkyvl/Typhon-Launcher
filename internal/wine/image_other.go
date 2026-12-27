//go:build !darwin || !cgo

package wine

import "time"

func wineImage(int, time.Time) (string, string) { return "", "" }
