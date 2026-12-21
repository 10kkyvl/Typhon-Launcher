package titles

import "sort"

const (
	CatalogAutoThreshold  = 0.93
	CatalogAmbiguityDelta = 0.04
)

// MatchProfile controls scoring after the caller has established which
// candidates can compete. Catalog IDs and overrides bypass title scoring.
type MatchProfile struct {
	threshold, gap         float64
	yearBonus, yearPenalty float64
	tolerance              int
}

// CatalogProfile ranks exact, alias and capped fuzzy scores. An adjacent
// release year can distinguish two catalog entries with identical titles.
func CatalogProfile() MatchProfile {
	return MatchProfile{threshold: CatalogAutoThreshold, gap: CatalogAmbiguityDelta,
		yearBonus: 0.03, yearPenalty: 0.08}
}

// ProviderProfile compares titles by similarity. Release dates from
// different providers can straddle New Year, while a wider gap is strong
// evidence for a different game bearing the same name.
func ProviderProfile() MatchProfile {
	return MatchProfile{threshold: 0.90, gap: 0.05,
		yearBonus: 0.05, yearPenalty: 0.25, tolerance: 1}
}

// Adjust adds any corroborating evidence before bounding the final
// score. A nil candidate year means that the date is unknown.
func (p MatchProfile) Adjust(score float64, year int, candidateYear *int, bonus float64) float64 {
	if year > 0 && candidateYear != nil {
		delta := *candidateYear - year
		switch {
		case delta == 0:
			score += p.yearBonus
		case delta < -p.tolerance || delta > p.tolerance:
			score -= p.yearPenalty
		}
	}
	return min(1, max(0, score+bonus))
}

// ProviderConfidence scores a result against the same normalized query
// as the other candidates. Providers use zero for an unknown year.
func ProviderConfidence(normalized string, year int, title string, releaseYear int) float64 {
	if normalized == "" {
		return 0
	}
	score := Similarity(normalized, Normalize(title))
	if releaseYear <= 0 {
		return score
	}
	return ProviderProfile().Adjust(score, year, &releaseYear, 0)
}

// CanPick tests the best comparable rival. Pass a negative score if none
// is eligible, for example when validating a single batch response.
func (p MatchProfile) CanPick(top, rival float64) bool {
	return top >= p.threshold && (rival < 0 || top-rival >= p.gap)
}

// RankByConfidence preserves input order for tied titles from a provider.
func RankByConfidence[T any](items []T, fields func(*T) (float64, string)) {
	sort.SliceStable(items, func(i, j int) bool {
		a, at := fields(&items[i])
		b, bt := fields(&items[j])
		if a != b {
			return a > b
		}
		return at < bt
	})
}
