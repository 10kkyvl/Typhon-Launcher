//go:build !windows && !darwin

package selfupdate

// processStartTime answers 0: this platform does not tell, and the old
// launcher is then known by its pid alone.
func processStartTime(int) (int64, error) { return 0, nil }
