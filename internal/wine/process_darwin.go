package wine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// Unlike ps e, KERN_PROCARGS2 keeps arguments and environment entries
// separate. An argument containing WINEPREFIX= must not authorize a kill.
func wineProcessPrefix(pid int) (string, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		if errors.Is(err, unix.ESRCH) {
			return "", nil
		}
		return "", err
	}
	if len(raw) < 4 {
		return "", nil
	}
	argc := binary.NativeEndian.Uint32(raw)
	_, raw, _ = bytes.Cut(raw[4:], []byte{0}) // executable name and alignment padding
	raw = bytes.TrimLeft(raw, "\x00")
	for ; argc > 0 && len(raw) > 0; argc-- {
		_, raw, _ = bytes.Cut(raw, []byte{0})
	}
	for len(raw) > 0 {
		field, rest, ok := bytes.Cut(raw, []byte{0})
		if !ok || len(field) == 0 {
			break
		}
		if prefix, ok := bytes.CutPrefix(field, []byte("WINEPREFIX=")); ok {
			return string(prefix), nil
		}
		raw = rest
	}
	return "", nil
}

func sameWineProcess(pid int, started time.Time) bool {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	return err == nil && info.Proc.P_starttime.Sec == started.Unix()
}
