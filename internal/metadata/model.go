package metadata

import "time"

type AssetType string

const (
	AssetLibraryHero AssetType = "libraryHero"
	AssetLogo        AssetType = "logo"
	AssetCover       AssetType = "cover"
	AssetScreenshot  AssetType = "screenshot"
	AssetArtwork     AssetType = "artwork"
)

type MediaAsset struct {
	ID        string    `json:"id"`
	GameID    string    `json:"gameId"`
	Type      AssetType `json:"type"`
	SourceURL string    `json:"sourceUrl"`
	Path      string    `json:"path"`
	URL       string    `json:"url,omitempty"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	CreatedAt time.Time `json:"createdAt"`
}

type ImageRef struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Candidate struct {
	ProviderID  string  `json:"providerId"`
	Title       string  `json:"title"`
	ReleaseYear int     `json:"releaseYear,omitempty"`
	Developer   string  `json:"developer,omitempty"`
	ThumbURL    string  `json:"-"`
	Thumb       string  `json:"thumb,omitempty"`
	Confidence  float64 `json:"confidence"`
	GameType    string  `json:"gameType,omitempty"`
	ParentID    string  `json:"parentId,omitempty"`
}

type GameMetadata struct {
	SteamAppID  string            `json:"steamAppId,omitempty"`
	ProviderID  string            `json:"providerId"`
	Title       string            `json:"title"`
	Summary     string            `json:"summary"`
	ReleaseDate *time.Time        `json:"releaseDate,omitempty"`
	Developer   string            `json:"developer"`
	Publisher   string            `json:"publisher"`
	Genres      []string          `json:"genres,omitempty"`
	Themes      []string          `json:"themes,omitempty"`
	Platforms   []string          `json:"platforms,omitempty"`
	GameType    string            `json:"gameType,omitempty"`
	ParentID    string            `json:"parentId,omitempty"`
	StoreLinks  map[string]string `json:"storeLinks,omitempty"`
	Cover       *ImageRef         `json:"cover,omitempty"`
	LibraryHero *ImageRef         `json:"libraryHero,omitempty"`
	Logo        *ImageRef         `json:"logo,omitempty"`
	Screenshots []ImageRef        `json:"screenshots,omitempty"`
	Artworks    []ImageRef        `json:"artworks,omitempty"`
	Steam       *SteamInfo        `json:"steam,omitempty"`
	// DetailsPending marks an answer the server will complete shortly; it is
	// stored as partial so that the next open of the game asks again instead
	// of keeping it for the whole metadata lifetime.
	DetailsPending bool `json:"detailsPending,omitempty"`
}
