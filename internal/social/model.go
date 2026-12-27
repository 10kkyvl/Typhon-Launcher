package social

import (
	"encoding/json"
	"time"
	"typhon/internal/account"
)

type UserCard struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl"`
	// Card is nil when the backend predates player cards.
	Card *PlayerCardStyle `json:"card,omitempty"`
}

type PlayerCardStyle struct {
	Accent      string              `json:"accent"`
	AvatarFrame string              `json:"avatarFrame"`
	NameStyle   string              `json:"nameStyle"`
	StatusEmoji string              `json:"statusEmoji,omitempty"`
	StatusText  string              `json:"statusText,omitempty"`
	Theme       string              `json:"theme,omitempty"`
	CustomFrom  string              `json:"customFrom,omitempty"`
	CustomTo    string              `json:"customTo,omitempty"`
	CustomAngle *int                `json:"customAngle,omitempty"`
	CoverURL    string              `json:"coverUrl,omitempty"`
	NameColor   string              `json:"nameColor,omitempty"`
	FrameColor  string              `json:"frameColor,omitempty"`
	FrameImage  *account.FrameImage `json:"frameImage,omitempty"`
	CustomPure  bool                `json:"customPure,omitempty"`
	Pinned      *GameCard           `json:"pinned,omitempty"`
}

// UnmarshalJSON drops a frame picture that fails validation instead of failing the whole card.
func (p *PlayerCardStyle) UnmarshalJSON(data []byte) error {
	type plain PlayerCardStyle
	var v plain
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	v.FrameImage = account.SanitizeFrameImage(v.FrameImage)
	*p = PlayerCardStyle(v)
	return nil
}

type PublicBlock struct {
	account.LayoutBlock
	// Data is passed through untouched: its shape depends on the block type and the backend version.
	Data json.RawMessage `json:"data,omitempty"`
}

type PublicLayout struct {
	Version int           `json:"version"`
	Blocks  []PublicBlock `json:"blocks"`
}

type GameCard struct {
	IGDBID int64  `json:"igdbId"`
	Title  string `json:"title"`
	// CoverURL — портретная обложка, HeroURL — горизонтальный кадр под широкий
	// слот. HeroURL пуст, если у игры такого кадра нет или бэкенд старый.
	CoverURL string `json:"coverUrl"`
	HeroURL  string `json:"heroUrl"`
}

type PlayedGame struct {
	GameCard
	PlaytimeSeconds *int64     `json:"playtimeSeconds,omitempty"`
	Status          string     `json:"status"`
	Favorite        bool       `json:"favorite"`
	LastPlayedAt    *time.Time `json:"lastPlayedAt"`
}

type StatsView struct {
	Games     int  `json:"games"`
	Completed int  `json:"completed"`
	Hours     *int `json:"hours,omitempty"`
}

type CommonGame struct {
	GameCard
	ViewerOwned           bool       `json:"viewerOwned"`
	TargetOwned           bool       `json:"targetOwned"`
	ViewerPlaytimeSeconds *int64     `json:"viewerPlaytimeSeconds,omitempty"`
	TargetPlaytimeSeconds *int64     `json:"targetPlaytimeSeconds,omitempty"`
	ViewerLastPlayedAt    *time.Time `json:"viewerLastPlayedAt,omitempty"`
	TargetLastPlayedAt    *time.Time `json:"targetLastPlayedAt,omitempty"`
}

type CommonGames struct {
	Count int          `json:"count"`
	Games []CommonGame `json:"games"`
}

type ShowcaseBlock struct {
	Kind  string     `json:"kind"`
	Games []GameCard `json:"games"`
}

type PresenceView struct {
	Status     string     `json:"status"`
	GameID     *int64     `json:"gameId,omitempty"`
	GameTitle  string     `json:"gameTitle,omitempty"`
	Since      *time.Time `json:"since,omitempty"`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
}

type PublicProfile struct {
	UserCard
	BadgeDetails     account.BadgeDetails       `json:"badgeDetails,omitempty"`
	Badges           []string                   `json:"badges,omitempty"`
	Appearance       *account.ProfileAppearance `json:"appearance,omitempty"`
	AvatarFrameImage *account.FrameImage        `json:"avatarFrameImage,omitempty"`
	StatusEmoji      string                     `json:"statusEmoji,omitempty"`
	StatusText       string                     `json:"statusText,omitempty"`
	Layout           *PublicLayout              `json:"layout,omitempty"`
	AutoGame         *GameCard                  `json:"autoGame,omitempty"`
	Bio              string                     `json:"bio"`
	Relation         string                     `json:"relation"`
	Visibility       string                     `json:"visibility"`
	Stats            *StatsView                 `json:"stats"`
	Favorites        []GameCard                 `json:"favorites"`
	Showcase         []ShowcaseBlock            `json:"showcase"`
	RecentlyPlayed   []PlayedGame               `json:"recentlyPlayed"`
	RecentActivity   []ActivityView             `json:"recentActivity"`
	Common           *CommonGames               `json:"common"`
	MutualFriends    []UserCard                 `json:"mutualFriends"`
	MutualCount      int                        `json:"mutualCount"`
	CreatedAt        time.Time                  `json:"createdAt"`
	Presence         *PresenceView              `json:"presence,omitempty"`
}

type ActivityView struct {
	ID           int64             `json:"id"`
	Kind         string            `json:"kind"`
	Game         GameCard          `json:"game"`
	CreatedAt    time.Time         `json:"createdAt"`
	Seconds      int64             `json:"seconds,omitempty"`
	Achievements []FeedAchievement `json:"achievements,omitempty"`
	Review       *FeedReview       `json:"review,omitempty"`
}

type Event struct {
	ID           int64             `json:"id"`
	User         UserCard          `json:"user"`
	Kind         string            `json:"kind"`
	Game         GameCard          `json:"game"`
	CreatedAt    time.Time         `json:"createdAt"`
	Reactions    []ReactionCount   `json:"reactions"`
	Mine         []string          `json:"mine"`
	Note         string            `json:"note"`
	Seconds      int64             `json:"seconds,omitempty"`
	Achievements []FeedAchievement `json:"achievements,omitempty"`
	Review       *FeedReview       `json:"review,omitempty"`
}

type FeedAchievement struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	IconURL string `json:"iconUrl"`
}

type FeedReview struct {
	ID          int64 `json:"id"`
	Recommended bool  `json:"recommended"`
}

type ReactionCount struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
}

type FeedPage struct {
	Events []Event `json:"events"`
	Next   int64   `json:"next"`
}

type FriendView struct {
	UserCard
	Since    time.Time     `json:"since"`
	Presence *PresenceView `json:"presence,omitempty"`
}

type RequestView struct {
	UserCard
	CreatedAt   time.Time `json:"createdAt"`
	MutualCount int       `json:"mutualCount"`
	CommonCount int       `json:"commonCount"`
}

type FriendsPage struct {
	Friends  []FriendView  `json:"friends"`
	Incoming []RequestView `json:"incoming"`
	Outgoing []RequestView `json:"outgoing"`
}

type GameFriend struct {
	UserCard
	PlaytimeSeconds *int64 `json:"playtimeSeconds,omitempty"`
	Status          string `json:"status"`
}

type GameFriends struct {
	Played     []GameFriend `json:"played"`
	PlayingNow []UserCard   `json:"playingNow"`
}

type GamesPage struct {
	Games []PlayedGame `json:"games"`
	Next  string       `json:"next"`
}

type CommonPage struct {
	Games []CommonGame `json:"games"`
	Next  string       `json:"next"`
}

type SendResult struct {
	Request  RequestView `json:"request"`
	Accepted bool        `json:"accepted"`
}

type RequestsSignal struct {
	Incoming int `json:"incoming"`
}
