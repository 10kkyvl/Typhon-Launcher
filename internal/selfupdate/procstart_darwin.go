//go:build darwin

package selfupdate

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// processStartTime is the start time of pid in unix nanoseconds, at the
// microsecond the kernel keeps.
func processStartTime(pid int) (int64, error) {
	if pid <= 0 {
		return 0, errNoProcess
	}
	kinfos, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return 0, fmt.Errorf("selfupdate: read process %d: %w", pid, err)
	}
	//nolint:gosec // G115: a pid of this machine fits int32
	if len(kinfos) == 0 || kinfos[0].Proc.P_pid != int32(pid) {
		return 0, errNoProcess
	}
	st := kinfos[0].Proc.P_starttime
	return st.Sec*1_000_000_000 + int64(st.Usec)*1_000, nil
}
