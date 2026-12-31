package titles

import (
	"sort"
	"strings"
)

const maxLevInput = 256

func TokenSet(normalized string) []string {
	fields := strings.Fields(normalized)
	if len(fields) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		set[f] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func Similarity(a, b string) float64 {
	na := Normalize(a)
	nb := Normalize(b)
	if na == nb {
		return 1
	}

	return NormalizedSimilarity(na, nb, TokenSet(na), TokenSet(nb))
}

// NormalizedSimilarity expects normalized titles and their sorted TokenSet values.
func NormalizedSimilarity(a, b string, tokensA, tokensB []string) float64 {
	if a == b {
		return 1
	}
	return 0.5*overlapCoefficient(tokensA, tokensB) + 0.5*levenshteinSimilarity(a, b)
}

func overlapCoefficient(a, b []string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			i++
			j++
			inter++
		}
	}
	return float64(inter) / float64(min(len(a), len(b)))
}

// Limit decoding as well as the distance calculation. A title may contain
// multi-byte runes or invalid UTF-8, so a byte prefix is not equivalent.
func distancePrefix(s string, dst *[maxLevInput]rune) []rune {
	n := 0
	for _, r := range s {
		dst[n] = r
		n++
		if n == len(dst) {
			break
		}
	}
	return dst[:n]
}

func levenshteinSimilarity(a, b string) float64 {
	// Short conversions already fit the Go runtime's stack buffer.
	if len(a) <= 32 && len(b) <= 32 {
		return distanceScore([]rune(a), []rune(b))
	}
	var left, right [maxLevInput]rune
	return distanceScore(distancePrefix(a, &left), distancePrefix(b, &right))
}

func distanceScore(ra, rb []rune) float64 {
	dist := levenshtein(ra, rb)
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 1
	}
	return 1 - float64(dist)/float64(maxLen)
}

func levenshtein(a, b []rune) int {
	// Both inputs have already been capped. Reuse one row of distances.
	var row [maxLevInput + 1]int
	for j := 0; j <= len(b); j++ {
		row[j] = j
	}
	for i, x := range a {
		diagonal := i
		row[0] = i + 1
		for j, y := range b {
			up := row[j+1]
			cost := 0
			if x != y {
				cost = 1
			}
			row[j+1] = min(min(row[j], up)+1, diagonal+cost)
			diagonal = up
		}
	}
	return row[len(b)]
}
