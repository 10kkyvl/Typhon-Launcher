package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
)

const (
	recommendationVersion = 1
	maxDiscoveryItems     = 5
	discoveryPageSize     = 24
	discoveryMaxPages     = 2
)

// RecommendationConfig keeps the first ranking policy explicit and tunable.
// TYPHON_RECOMMENDATION_CONFIG accepts a JSON object with these fields; an
// invalid object or an out-of-range value uses all defaults. The environment
// is read once when the process starts, so one catalog query cannot change
// ranking semantics halfway through a session.
type RecommendationConfig struct {
	MinMeaningfulSeconds           int64   `json:"minMeaningfulSeconds"`
	MeaningfulSessions             int     `json:"meaningfulSessions"`
	PersonalizationMinGames        int     `json:"personalizationMinGames"`
	PersonalizationMinPlaytimeSecs int64   `json:"personalizationMinPlaytimeSeconds"`
	ReturnDays                     int     `json:"returnDays"`
	InstalledBoost                 float64 `json:"installedBoost"`
	FavoriteBoost                  float64 `json:"favoriteBoost"`
	GenreWeight                    float64 `json:"genreWeight"`
	ThemeWeight                    float64 `json:"themeWeight"`
}

func defaultRecommendationConfig() RecommendationConfig {
	return RecommendationConfig{
		MinMeaningfulSeconds:           30 * 60,
		MeaningfulSessions:             2,
		PersonalizationMinGames:        3,
		PersonalizationMinPlaytimeSecs: 3 * 60 * 60,
		ReturnDays:                     90,
		InstalledBoost:                 0.05,
		FavoriteBoost:                  0.15,
		GenreWeight:                    0.55,
		ThemeWeight:                    0.15,
	}
}

func parseRecommendationConfig(raw string) (RecommendationConfig, error) {
	config := defaultRecommendationConfig()
	if strings.TrimSpace(raw) == "" {
		return config, nil
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return defaultRecommendationConfig(), err
	}
	if config.MinMeaningfulSeconds < 60 || config.MinMeaningfulSeconds > 24*60*60 ||
		config.MeaningfulSessions < 2 || config.MeaningfulSessions > 20 ||
		config.PersonalizationMinGames < 1 || config.PersonalizationMinGames > 100 ||
		config.PersonalizationMinPlaytimeSecs < 60 || config.PersonalizationMinPlaytimeSecs > 30*24*60*60 ||
		config.ReturnDays < 1 || config.ReturnDays > 3650 ||
		config.InstalledBoost < 0 || config.InstalledBoost > 1 ||
		config.FavoriteBoost < 0 || config.FavoriteBoost > 1 ||
		config.GenreWeight < 0 || config.GenreWeight > 1 ||
		config.ThemeWeight < 0 || config.ThemeWeight > 1 {
		return defaultRecommendationConfig(), errors.New("recommendation config value out of range")
	}
	return config, nil
}

var recommendationConfig = func() RecommendationConfig {
	config, err := parseRecommendationConfig(os.Getenv("TYPHON_RECOMMENDATION_CONFIG"))
	if err != nil {
		return defaultRecommendationConfig()
	}
	return config
}()
