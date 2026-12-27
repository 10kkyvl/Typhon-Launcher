//go:build windows

package selfupdate

import (
	"errors"
	"fmt"
	"log/slog"

	"golang.org/x/sys/windows"
)

// processStartTime is the creation time of pid in unix nanoseconds.
func processStartTime(pid int) (int64, error) {
	if pid <= 0 {
		return 0, errNoProcess
	}
	//nolint:gosec // G115: a pid of this machine, read back from our own journal or spec, fits uint32
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return 0, errNoProcess
		}
		return 0, fmt.Errorf("selfupdate: open process %d: %w", pid, err)
	}
	defer func() {
		if cerr := windows.CloseHandle(handle); cerr != nil {
			slog.Warn("selfupdate: close process handle", "pid", pid, "error", cerr)
		}
	}()
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return 0, fmt.Errorf("selfupdate: process %d times: %w", pid, err)
	}
	return creation.Nanoseconds(), nil
}
