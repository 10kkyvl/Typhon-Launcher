package catalog

import (
	"strings"
)

func libraryGameIDs(items []RecommendationLibraryItem) map[string]bool {
	ids := map[string]bool{}
	for _, item := range items {
		if item.CanonicalGameID != "" {
			ids[item.CanonicalGameID] = true
		}
		if item.LibraryID != "" {
			ids[item.LibraryID] = true
		}
	}
	return ids
}

func isAddonType(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "dlc", "dlc / addon", "demo", "soundtrack", "music", "expansion", "addon", "add-on", "bundle", "edition":
		return true
	default:
		return false
	}
}

// contentKindMatches mirrors the backend catalog groups. Empty and "game"
// hide known non-game/add-on types while retaining records with an unknown
// type. "all" includes known add-ons, but still omits software-like records
// which are not game catalog content.
func contentKindMatches(filter, gameType string) bool {
	filter = strings.ToLower(strings.TrimSpace(filter))
	kind := strings.ToLower(strings.TrimSpace(gameType))
	switch filter {
	case "", "game":
		return !isKnownCatalogExcludedType(kind)
	case "all":
		return !isNonGameType(kind)
	case "dlc":
		return kind == "dlc" || kind == "dlc / addon" || kind == "expansion"
	case "demo":
		return kind == "demo"
	case "soundtrack":
		return kind == "soundtrack" || kind == "music"
	case "bundle":
		return kind == "bundle"
	case "edition":
		return kind == "edition"
	default:
		return kind == filter
	}
}

func isKnownCatalogExcludedType(kind string) bool {
	return isAddonType(kind) || isNonGameType(kind)
}

func isNonGameType(kind string) bool {
	switch kind {
	case "software", "application", "video", "hardware", "tool", "mod":
		return true
	default:
		return false
	}
}

func mergeIDs(groups ...[]string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, group := range groups {
		for _, id := range group {
			id = strings.TrimSpace(id)
			if id != "" && !seen[id] {
				seen[id] = true
				result = append(result, id)
			}
		}
	}
	return result
}

func cloneBoolMap(values map[string]bool) map[string]bool {
	clone := make(map[string]bool, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func recommendationPrimaryGenre(game Game, preferred string) string {
	if preferred != "" {
		return preferred
	}
	if len(game.Genres) > 0 {
		return game.Genres[0]
	}
	return ""
}
