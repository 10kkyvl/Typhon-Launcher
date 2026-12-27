package catalog

import (
	"math"
	"sort"
	"strings"
	"time"
)

type rankedRecommendation struct {
	RecommendationItem
	score float64
	genre string
}

func rankGames(games []Game, profile RecommendationProfile, library []RecommendationLibraryItem, p RecommendationPreferences, includeLibrary bool, blocked map[string]bool, q GameQuery, references ...[]Game) []rankedRecommendation {
	byID := map[string]RecommendationLibraryItem{}
	for _, item := range library {
		id := item.CanonicalGameID
		if id == "" {
			id = item.LibraryID
		}
		if id != "" {
			byID[id] = item
		}
	}
	genreScores := map[string]float64{}
	for _, facet := range profile.Genres {
		genreScores[strings.ToLower(canonicalGenre(facet.Value))] += facet.Score
	}
	themeScores := map[string]float64{}
	for _, facet := range profile.Themes {
		themeScores[strings.ToLower(facet.Value)] = facet.Score
	}
	result := make([]rankedRecommendation, 0, len(games))
	for _, game := range games {
		if blocked[game.ID] || !contentKindMatches(q.Kind, game.GameType) {
			continue
		}
		if q.Genre != "" && !genreMatches(game.Genres, q.Genre) {
			continue
		}
		if q.Platform != "" && !containsFold(game.Platforms, q.Platform) {
			continue
		}
		item, inLibrary := byID[game.ID]
		if !includeLibrary && inLibrary {
			continue
		}
		if includeLibrary && !inLibrary {
			continue
		}
		if item.Hidden || item.ContinuePlaying {
			continue
		}
		if includeLibrary && item.LastPlayed != nil && time.Since(*item.LastPlayed) > time.Duration(recommendationConfig.ReturnDays)*24*time.Hour && !hasReturnSignal(game, item, genreScores, themeScores) {
			// A short, abandoned launch is not enough evidence to ask the
			// user to return. Keep stale games only when history or affinity
			// gives us a concrete reason.
			continue
		}
		score, reason, title, reasonGenre := scoreRecommendation(game, profile, item, inLibrary, genreScores, themeScores)
		if reason == "" {
			continue
		}
		if reason == "similar" {
			referenceGames := games
			if len(references) > 0 {
				referenceGames = references[0]
			}
			title = similarReference(game, referenceGames, library)
			if title == "" {
				continue
			}
		}
		result = append(result, rankedRecommendation{RecommendationItem: RecommendationItem{Game: game, LibraryID: item.LibraryID, Reason: reason, ReasonTitle: title, ReasonGenre: reasonGenre}, score: score, genre: recommendationPrimaryGenre(game, reasonGenre)})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].score != result[j].score {
			return result[i].score > result[j].score
		}
		return lessByTitle(result[i].Game, result[j].Game)
	})
	return result
}

func similarReference(candidate Game, games []Game, library []RecommendationLibraryItem) string {
	byID := make(map[string]RecommendationLibraryItem, len(library))
	for _, item := range library {
		id := item.CanonicalGameID
		if id == "" {
			id = item.LibraryID
		}
		byID[id] = item
	}
	for _, game := range games {
		if game.ID == candidate.ID {
			continue
		}
		item, ok := byID[game.ID]
		if !ok || item.Hidden || (!item.Favorite && (item.Sessions < recommendationConfig.MeaningfulSessions || item.PlaytimeSeconds < recommendationConfig.MinMeaningfulSeconds)) {
			continue
		}
		if shareValue(canonicalGenres(candidate.Genres), canonicalGenres(game.Genres)) || shareValue(candidate.Themes, game.Themes) {
			return game.Title
		}
	}
	return ""
}

func shareValue(left, right []string) bool {
	for _, a := range left {
		for _, b := range right {
			if strings.EqualFold(a, b) {
				return true
			}
		}
	}
	return false
}

func scoreRecommendation(game Game, profile RecommendationProfile, item RecommendationLibraryItem, inLibrary bool, genres, themes map[string]float64) (float64, string, string, string) {
	genreScore, bestGenre := 0.0, ""
	for _, genre := range canonicalGenres(game.Genres) {
		if score := genres[strings.ToLower(genre)]; score > genreScore {
			genreScore, bestGenre = score, genre
		}
	}
	themeScore := 0.0
	for _, theme := range game.Themes {
		themeScore = maxFloat(themeScore, themes[strings.ToLower(theme)])
	}
	quality := qualityScore(game)
	popularity := popularityScore(game)
	score := genreScore*recommendationConfig.GenreWeight + themeScore*recommendationConfig.ThemeWeight + quality*0.2 + popularity*0.1
	if profile.DefaultSort == "popular" && profile.Confidence == 0 {
		score = quality*0.6 + popularity*0.4
	}
	if inLibrary {
		if item.Favorite {
			score += recommendationConfig.FavoriteBoost
		}
		if item.Installed {
			score += recommendationConfig.InstalledBoost
		}
		if item.Sessions == 0 && item.PlaytimeSeconds == 0 && item.LastPlayed == nil {
			return score + 0.08, "unplayed", "", bestGenre
		}
		if item.LastPlayed != nil && time.Since(*item.LastPlayed) > time.Duration(recommendationConfig.ReturnDays)*24*time.Hour && hasReturnSignal(game, item, genres, themes) {
			return score + 0.04, "return", "", bestGenre
		}
		if item.Favorite {
			return score, "favorite", "", bestGenre
		}
		return score, "similar", "", bestGenre
	}
	if themeScore > 0 && bestGenre == "" {
		return score, "similar", "", ""
	}
	if bestGenre != "" && genreScore > 0 {
		return score, "genre", "", bestGenre
	}
	if quality > 0 || popularity > 0 {
		return score, "popular", "", ""
	}
	if len(game.Genres) > 0 {
		return score, "category", "", game.Genres[0]
	}
	return score, "", "", ""
}

func hasReturnSignal(game Game, item RecommendationLibraryItem, genres, themes map[string]float64) bool {
	if item.Favorite || (item.Sessions >= recommendationConfig.MeaningfulSessions && item.PlaytimeSeconds >= recommendationConfig.MinMeaningfulSeconds) {
		return true
	}
	for _, genre := range canonicalGenres(game.Genres) {
		if genres[strings.ToLower(genre)] > 0 {
			return true
		}
	}
	for _, theme := range game.Themes {
		if themes[strings.ToLower(theme)] > 0 {
			return true
		}
	}
	return false
}

func diverseRecommendations(candidates []rankedRecommendation, limit int) []RecommendationItem {
	selected := make([]RecommendationItem, 0, minInt(limit, len(candidates)))
	usedGenres := map[string]bool{}
	used := map[string]bool{}
	for pass := 0; pass < 2 && len(selected) < limit; pass++ {
		for _, candidate := range candidates {
			if used[candidate.Game.ID] || (pass == 0 && candidate.genre != "" && usedGenres[strings.ToLower(candidate.genre)]) {
				continue
			}
			used[candidate.Game.ID] = true
			if candidate.genre != "" {
				usedGenres[strings.ToLower(candidate.genre)] = true
			}
			selected = append(selected, candidate.RecommendationItem)
			if len(selected) == limit {
				break
			}
		}
	}
	return selected
}

func qualityScore(game Game) float64 {
	if game.Rating == nil || game.RatingCount == nil || *game.RatingCount <= 0 {
		return 0
	}
	rating := minFloat(100, maxFloat(0, *game.Rating)) / 100
	confidence := float64(*game.RatingCount) / float64(*game.RatingCount+100)
	return rating * confidence
}

func popularityScore(game Game) float64 {
	if game.Rating == nil || game.RatingCount == nil || *game.RatingCount <= 0 {
		return 0
	}
	// Mirror the backend's bounded recommendation signal: use the actual
	// provider rating count, log-scaled, with confidence-adjusted rating.
	raw := math.Log1p(float64(*game.RatingCount)) * qualityScore(game)
	return minFloat(1, maxFloat(0, raw/5))
}
