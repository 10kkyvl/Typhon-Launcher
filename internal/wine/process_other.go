//go:build !darwin

package wine

import "time"

func wineProcessPrefix(int) (string, error) { return "", nil }
func sameWineProcess(int, time.Time) bool   { return false }
