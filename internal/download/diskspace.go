package download

import (
	"fmt"
	"log/slog"
	"math"

	"typhon/internal/platform"
)

func requiredBytes(files []FileState) (int64, error) {
	var total int64
	for _, f := range files {
		if !f.Selected {
			continue
		}
		if f.Size < 0 || total > math.MaxInt64-f.Size {
			return 0, errBadSizes
		}
		total += f.Size
	}
	return total, nil
}

func checkFreeSpace(destination string, needed int64) error {
	if needed < 0 {
		return errBadSizes
	}
	st, err := platform.GetStorageInfo(destination)
	if err != nil {
		slog.Error("storage info", "path", destination, "error", err)
		return fmt.Errorf("%w: %w", errNoFreeSpace, err)
	}
	//nolint:gosec // G115: needed >= 0 проверено выше, конверсия int64 -> uint64 точная
	if st.FreeBytes >= uint64(needed) {
		return nil
	}
	//nolint:gosec // G115: в этой ветке FreeBytes < needed <= MaxInt64
	return fmt.Errorf("%w: нужно %s, свободно %s",
		errNotEnoughSpace, humanSize(needed), humanSize(int64(st.FreeBytes)))
}

func humanSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f ГБ", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f КБ", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d Б", bytes)
	}
}
