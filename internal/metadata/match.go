package metadata

import "typhon/internal/titles"

func rank(title string, year int, candidates []Candidate) []Candidate {
	normalized := titles.Normalize(title)
	ranked := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		c.Confidence = confidence(normalized, year, c)
		ranked = append(ranked, c)
	}
	titles.RankByConfidence(ranked, func(c *Candidate) (float64, string) {
		return c.Confidence, c.Title
	})
	return ranked
}

func confidence(normalized string, year int, c Candidate) float64 {
	return titles.ProviderConfidence(normalized, year, c.Title, c.ReleaseYear)
}

func pick(title string, year int, candidates []Candidate) (Candidate, error) {
	ranked := rank(title, year, candidates)
	if len(ranked) == 0 {
		return Candidate{}, ErrNoMatch
	}
	top := ranked[0]
	rival := -1.0
	if len(ranked) > 1 {
		rival = ranked[1].Confidence
	}
	if !titles.ProviderProfile().CanPick(top.Confidence, rival) {
		return Candidate{}, ErrAmbiguous
	}
	return top, nil
}
