package catalog

import "typhon/internal/titles"

func (idx *index) resolve(q Query, overrides map[string]string) Match {
	if !q.ExternalIDs.empty() {
		for _, key := range externalKeys(q.ExternalIDs) {
			pos, ok := idx.byExternal[key]
			if !ok || !idx.entries[pos].matchable {
				continue
			}
			return single(idx.games[pos], scoreExternalID, MethodExternalID)
		}
	}
	if q.Normalized == "" {
		return Match{Status: StatusUnmatched, Method: MethodNone}
	}
	if gameID, ok := overrides[q.Normalized]; ok {
		if game, ok := idx.game(gameID); ok {
			return single(game, scoreOverride, MethodOverride)
		}
	}

	best := map[int]Candidate{}
	consider := func(pos int, score float64, method Method) {
		e := idx.entries[pos]
		if !e.matchable {
			return
		}
		g := idx.games[pos]
		score = adjust(score, q, g)
		if current, ok := best[pos]; ok && current.Score >= score {
			return
		}
		best[pos] = Candidate{
			GameID: g.ID,
			Title:  g.Title,
			Year:   g.ReleaseYear,
			Score:  score,
			Method: method,
		}
	}

	for _, pos := range idx.byTitle[q.Normalized] {
		consider(pos, scoreExactTitle, MethodExactTitle)
	}
	for _, pos := range idx.byAlias[q.Normalized] {
		consider(pos, scoreAlias, MethodAlias)
	}
	tokens := titles.TokenSet(q.Normalized)
	for _, pos := range idx.candidates(tokens) {
		e := idx.entries[pos]
		if !e.matchable {
			continue
		}
		score := titles.NormalizedSimilarity(q.Normalized, e.normalized, tokens, e.tokens)
		for _, alias := range e.aliases {
			score = maxFloat(score, titles.NormalizedSimilarity(q.Normalized, alias, tokens, titles.TokenSet(alias)))
		}
		if score > scoreFuzzyCap {
			score = scoreFuzzyCap
		}
		if score < ReviewThreshold-0.15 {
			continue
		}
		consider(pos, score, MethodFuzzy)
	}

	if len(best) == 0 {
		return Match{Status: StatusUnmatched, Method: MethodNone}
	}
	candidates := make([]Candidate, 0, len(best))
	for _, c := range best {
		candidates = append(candidates, c)
	}
	titles.RankByConfidence(candidates, func(c *Candidate) (float64, string) {
		return c.Score, c.Title
	})
	if len(candidates) > MaxCandidates {
		candidates = candidates[:MaxCandidates]
	}

	top := candidates[0]
	// A fuzzy sibling can score 0.95, within the ambiguity margin of
	// an exact title at 0.98. Only a rival matched the same way can
	// force a literal hit to review.
	rival := -1.0
	for _, c := range candidates[1:] {
		if c.Method == top.Method {
			rival = c.Score
			break
		}
	}
	switch {
	case top.Method != MethodFuzzy && titles.CatalogProfile().CanPick(top.Score, rival):
		return Match{Status: StatusMatched, GameID: top.GameID, Confidence: top.Score, Method: top.Method, Candidates: candidates}
	case top.Score >= ReviewThreshold:
		return Match{Status: StatusReview, Confidence: top.Score, Method: top.Method, Candidates: candidates}
	default:
		return Match{Status: StatusUnmatched, Confidence: top.Score, Method: MethodNone, Candidates: candidates}
	}
}

func single(game Game, score float64, method Method) Match {
	candidate := Candidate{GameID: game.ID, Title: game.Title, Year: game.ReleaseYear, Score: score, Method: method}
	return Match{
		Status:     StatusMatched,
		GameID:     game.ID,
		Confidence: score,
		Method:     method,
		Candidates: []Candidate{candidate},
	}
}

func adjust(score float64, q Query, game Game) float64 {
	var bonus float64
	if q.Developer != "" && game.Developer != "" && titles.Normalize(q.Developer) == titles.Normalize(game.Developer) {
		bonus = developerBonus
	}
	return titles.CatalogProfile().Adjust(score, q.Year, game.ReleaseYear, bonus)
}

// The visited-page cache cannot establish that an official title is unique.
func conservativeMatch(m Match, partial bool) Match {
	if partial && m.Status == StatusMatched && m.Method != MethodExternalID && m.Method != MethodOverride {
		m.Status = StatusReview
		m.GameID = ""
	}
	return m
}
