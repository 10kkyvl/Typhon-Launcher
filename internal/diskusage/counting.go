package diskusage

import (
	"path/filepath"

	"typhon/internal/platform"
)

// countedAt is where a row's measured bytes lie on disk, for the totals to
// count each byte once; empty when they lie behind a link, where no walk of a
// folder around the link counted them.
func countedAt(path string, m measured) string {
	if m.rootLink || m.missing {
		return ""
	}
	return path
}

// Row ranks: of two rows at the same folder, the lower rank holds the bytes.
const (
	rankGame = iota
	rankLeftover
	rankDownload
)

type countedRow struct {
	path string
	rank int
	size int64
}

// ownBytes is, for every row, its size less the rows directly within it: the
// bytes the totals count for it. A row's own size stays what its folder
// holds; only the sums drop what an inner row already counts. A game installed
// inside its download's folder is counted as the game, and the download adds
// only what lies around it. Each row is taken off only the innermost row
// around it, which already holds the rest of the chain.
func ownBytes(rows []countedRow) []int64 {
	// A slot contains the first row at this path and rank, plus one.
	positions := make(map[string][rankDownload + 1]int, len(rows))
	keys := make([]string, len(rows))
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.size
		if r.path == "" {
			continue
		}
		key, err := platform.PathKey(r.path)
		if err != nil {
			continue
		}
		keys[i] = key
		slots := positions[key]
		if slots[r.rank] == 0 {
			slots[r.rank] = i + 1
			positions[key] = slots
		}
	}
	for i, r := range rows {
		if parent := nearestContainer(positions, keys[i], r.rank); parent >= 0 {
			out[parent] -= r.size
		}
	}
	for i := range out {
		out[i] = max(out[i], 0)
	}
	return out
}

func nearestContainer(positions map[string][rankDownload + 1]int, key string, rank int) int {
	// Only a higher rank can contain the same path. In a parent
	// directory, prefer the lowest rank at the nearest level.
	first := rank + 1
	for key != "" {
		slots := positions[key]
		for i := first; i < len(slots); i++ {
			if slots[i] != 0 {
				return slots[i] - 1
			}
		}
		parent := filepath.Dir(key)
		if parent == key {
			break
		}
		key, first = parent, rankGame
	}
	return -1
}
