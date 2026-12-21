package typhonapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"typhon/internal/account"

	"typhon/internal/catalog"
	"typhon/internal/metadata"
)

const (
	requestTimeout  = 45 * time.Second
	maxBodyBytes    = 4 << 20
	defaultLimit    = 10
	maxLimit        = 25
	maxResolve      = 50
	providerName    = "igdb"
	maxBrowseGETURL = 6 << 10

	codeSavePathsNotFound = "save_paths_not_found"

	maxAppIDDigits     = 12
	maxAchievements    = 2000
	maxAchievementKey  = 128
	maxAchievementName = 200
	maxAchievementDesc = 1000
	maxAchievementURL  = 512
)

var (
	ErrUpstream   = errors.New("сервер метаданных недоступен")
	ErrBadRequest = errors.New("сервер метаданных отклонил запрос")
	ErrOutdated   = errors.New("лаунчер устарел, нужно обновление")
)

var (
	ErrNoAchievements   = errors.New("у игры нет достижений в Steam")
	ErrSteamUnavailable = errors.New("сервер не смог получить достижения из Steam")
)

type httpStatusError struct {
	status int
	code   string
	err    error
}

func (e *httpStatusError) Error() string { return e.err.Error() }
func (e *httpStatusError) Unwrap() error { return e.err }

type TokenFunc func() (string, error)

type Client struct {
	rejected account.SessionRejector
	baseURL  string
	token    TokenFunc
	http     *http.Client

	rulesVersion atomic.Int64
}

func New(baseURL string, access account.SessionAccess) (*Client, error) {
	base, err := account.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	if access.Token == nil {
		return nil, errors.New("не задан источник токена сессии")
	}
	return &Client{
		baseURL:  base,
		token:    access.Token,
		rejected: access.Rejected,
		http: &http.Client{
			Timeout: requestTimeout,
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
				ExpectContinueTimeout: 5 * time.Second,
				ForceAttemptHTTP2:     true,
				MaxIdleConnsPerHost:   8,
				IdleConnTimeout:       90 * time.Second,
			},
			CheckRedirect: account.CheckRedirect,
		},
	}, nil
}

func (c *Client) Name() string {
	return providerName
}

func (c *Client) Search(ctx context.Context, query string, limit int) ([]metadata.Candidate, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%w: пустой запрос", ErrBadRequest)
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	params := url.Values{}
	params.Set("q", query)
	params.Set("limit", strconv.Itoa(limit))

	var payload searchResponse
	if err := c.get(ctx, account.APIPrefix+"/metadata/search?"+params.Encode(), &payload); err != nil {
		return nil, err
	}

	candidates := make([]metadata.Candidate, 0, len(payload.Candidates))
	for _, c := range payload.Candidates {
		title := strings.TrimSpace(c.Title)
		if c.ProviderID == "" || title == "" {
			continue
		}
		candidates = append(candidates, metadata.Candidate{
			ProviderID:  c.ProviderID,
			Title:       title,
			ReleaseYear: c.ReleaseYear,
			Developer:   strings.TrimSpace(c.Developer),
			ThumbURL:    c.ThumbURL,
			GameType:    strings.TrimSpace(c.GameType),
			ParentID:    strings.TrimSpace(c.ParentID),
		})
	}
	return candidates, nil
}

func (c *Client) Get(ctx context.Context, providerID string) (metadata.GameMetadata, error) {
	providerID = strings.TrimSpace(providerID)
	if !numeric(strings.TrimPrefix(providerID, "steam:")) {
		return metadata.GameMetadata{}, fmt.Errorf("%w: некорректный идентификатор %q", ErrBadRequest, providerID)
	}

	var payload gameResponse
	if err := c.get(ctx, account.APIPrefix+"/metadata/games/"+providerID, &payload); err != nil {
		return metadata.GameMetadata{}, err
	}
	return gameMetadata(payload)
}

func (c *Client) Resolve(ctx context.Context, titles []string) ([]metadata.Resolved, error) {
	wanted := make([]string, 0, len(titles))
	for _, title := range titles {
		title = strings.TrimSpace(title)
		if title == "" {
			continue
		}
		wanted = append(wanted, title)
		if len(wanted) == maxResolve {
			break
		}
	}
	if len(wanted) == 0 {
		return nil, fmt.Errorf("%w: пустой список названий", ErrBadRequest)
	}

	body, err := json.Marshal(resolveRequest{Titles: wanted})
	if err != nil {
		return nil, fmt.Errorf("собрать запрос метаданных: %w", err)
	}

	var payload resolveResponse
	if err := c.post(ctx, account.APIPrefix+"/metadata/resolve", body, &payload); err != nil {
		return nil, err
	}

	resolved := make([]metadata.Resolved, 0, len(payload.Games))
	for _, entry := range payload.Games {
		title := strings.TrimSpace(entry.Title)
		meta, err := gameMetadata(entry.Game)
		if err != nil {
			// Одна испорченная запись не должна отменять всю пачку: остальные
			// игры применяются, эта попадёт в поштучный поиск позже.
			slog.Warn("пропущена запись пачки метаданных", "title", title, "error", err)
			continue
		}
		if title == "" {
			title = meta.Title
		}
		resolved = append(resolved, metadata.Resolved{Title: title, Meta: meta})
	}
	return resolved, nil
}

func gameMetadata(payload gameResponse) (metadata.GameMetadata, error) {
	title := strings.TrimSpace(payload.Title)
	if payload.ProviderID == "" || title == "" {
		return metadata.GameMetadata{}, fmt.Errorf("%w: неполный ответ", ErrUpstream)
	}

	meta := metadata.GameMetadata{
		ProviderID:  payload.ProviderID,
		Title:       title,
		Summary:     payload.Summary,
		ReleaseDate: payload.ReleaseDate,
		Developer:   strings.TrimSpace(payload.Developer),
		Publisher:   strings.TrimSpace(payload.Publisher),
		Genres:      payload.Genres,
		Themes:      payload.Themes,
		Platforms:   payload.Platforms,
		GameType:    strings.TrimSpace(payload.GameType),
		ParentID:    strings.TrimSpace(payload.ParentID),
		StoreLinks:  catalog.SanitizeStoreLinks(payload.StoreLinks),

		DetailsPending: payload.DetailsPending,
	}
	if payload.SteamAppID > 0 {
		meta.SteamAppID = strconv.FormatInt(payload.SteamAppID, 10)
	}
	if strings.HasPrefix(payload.ProviderID, "steam:") {
		meta.SteamAppID = strings.TrimPrefix(payload.ProviderID, "steam:")
	}
	setLibraryArt(&meta, payload)
	meta.Steam = steamInfo(payload.Steam)
	if payload.Cover != nil && payload.Cover.URL != "" {
		meta.Cover = &metadata.ImageRef{URL: payload.Cover.URL, Width: payload.Cover.Width, Height: payload.Cover.Height}
	}
	meta.Screenshots = imageRefs(payload.Screenshots)
	meta.Artworks = imageRefs(payload.Artworks)
	return meta, nil
}

// These two optional images are Steam-specific. Accept only the app
// the provider matched, including for Steam-only responses.
var steamLibraryHeroURL = regexp.MustCompile(`^https://shared\.akamai\.steamstatic\.com/store_item_assets/steam/apps/([1-9][0-9]*)/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+\.(jpg|jpeg|png)(\?t=[0-9]+)?$`)

func setLibraryArt(meta *metadata.GameMetadata, p gameResponse) {
	app := meta.SteamAppID
	n, err := strconv.ParseUint(app, 10, 32)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != app || (p.SteamAppID != 0 && p.SteamAppID != int64(n)) {
		return
	}
	if a := p.LibraryHero; a != nil && len(a.URL) <= 768 {
		if match := steamLibraryHeroURL.FindStringSubmatch(a.URL); match != nil && match[1] == app {
			meta.LibraryHero = &metadata.ImageRef{URL: a.URL, Width: a.Width, Height: a.Height}
		}
	}
	if a := p.Logo; a != nil && a.URL == "https://cdn.akamai.steamstatic.com/steam/apps/"+app+"/logo.png" {
		meta.Logo = &metadata.ImageRef{URL: a.URL, Width: a.Width, Height: a.Height}
	}
}

func imageRefs(images []imagePayload) []metadata.ImageRef {
	var out []metadata.ImageRef
	for _, img := range images {
		if img.URL == "" {
			continue
		}
		out = append(out, metadata.ImageRef{URL: img.URL, Width: img.Width, Height: img.Height})
	}
	return out
}

func steamInfo(p *steamPayload) *metadata.SteamInfo {
	if p == nil {
		return nil
	}
	in := &metadata.SteamInfo{
		AppID:           p.AppID,
		URL:             p.URL,
		Controller:      p.Controller,
		Metacritic:      p.Metacritic,
		Recommendations: p.Recommendations,
	}
	for _, r := range p.Requirements.Minimum {
		in.Requirements.Minimum = append(in.Requirements.Minimum, metadata.Requirement{Label: r.Label, Value: r.Value})
	}
	for _, r := range p.Requirements.Recommended {
		in.Requirements.Recommended = append(in.Requirements.Recommended, metadata.Requirement{Label: r.Label, Value: r.Value})
	}
	for _, d := range p.DLC {
		in.DLC = append(in.DLC, metadata.SteamDLC{AppID: d.AppID, Name: d.Name})
	}
	out, ok := metadata.SanitizeSteamInfo(in)
	if !ok {
		return nil
	}
	return out
}

// SavePaths returns the PCGamingWiki save locations of a game. A game without a
// page is metadata.ErrNoSaveData, which a caller can tell apart from a failure.
func (c *Client) SavePaths(ctx context.Context, providerID string) (metadata.SavePaths, error) {
	providerID = strings.TrimSpace(providerID)
	if !numeric(strings.TrimPrefix(providerID, "steam:")) {
		return metadata.SavePaths{}, fmt.Errorf("%w: некорректный идентификатор %q", ErrBadRequest, providerID)
	}
	var payload savesResponse
	err := c.get(ctx, account.APIPrefix+"/metadata/games/"+providerID+"/saves", &payload)
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) && statusErr.status == http.StatusNotFound {
		// Only the explicit code means "this game has no page". A bare 404 is
		// an old backend without the route and must not be cached as absence.
		if statusErr.code == codeSavePathsNotFound {
			return metadata.SavePaths{}, metadata.ErrNoSaveData
		}
		return metadata.SavePaths{}, fmt.Errorf("%w: маршрут сохранений не найден: %w", ErrUpstream, err)
	}
	if err != nil {
		return metadata.SavePaths{}, err
	}
	return metadata.ValidateSavePaths(metadata.SavePaths{
		PageURL: payload.PageURL,
		Windows: payload.Windows,
		Source:  payload.Source,
		License: payload.License,
		Via:     payload.Via,
	})
}

// Achievements returns the Steam achievement list of an app in the language
// the context carries (metadata.WithLanguage). An app without achievements is
// ErrNoAchievements and a server that cannot reach Steam is
// ErrSteamUnavailable, so a caller never mistakes a failure for an empty list.
func (c *Client) Achievements(ctx context.Context, appID string) (AchievementSet, error) {
	appID = strings.TrimSpace(appID)
	if !numeric(appID) || len(appID) > maxAppIDDigits {
		return AchievementSet{}, fmt.Errorf("%w: некорректный Steam AppID %q", ErrBadRequest, appID)
	}
	var payload achievementsResponse
	err := c.get(ctx, account.APIPrefix+"/steam/apps/"+appID+"/achievements", &payload)
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.status {
		case http.StatusNotFound:
			return AchievementSet{}, fmt.Errorf("%w: HTTP %d", ErrNoAchievements, statusErr.status)
		case http.StatusServiceUnavailable, http.StatusBadGateway:
			return AchievementSet{}, fmt.Errorf("%w: HTTP %d %s", ErrSteamUnavailable, statusErr.status, statusErr.code)
		}
	}
	if err != nil {
		return AchievementSet{}, err
	}
	if strconv.FormatInt(payload.AppID, 10) != appID {
		return AchievementSet{}, fmt.Errorf("%w: ответ про другое приложение: %d вместо %s", ErrUpstream, payload.AppID, appID)
	}
	if len(payload.Items) > maxAchievements {
		return AchievementSet{}, fmt.Errorf("%w: слишком много достижений: %d", ErrUpstream, len(payload.Items))
	}
	set := AchievementSet{AppID: appID, Items: make([]Achievement, 0, len(payload.Items))}
	seen := make(map[string]struct{}, len(payload.Items))
	for _, it := range payload.Items {
		if !validAchievementKey(it.Key) {
			slog.Warn("пропущено достижение с некорректным ключом", "appId", appID)
			continue
		}
		if _, dup := seen[it.Key]; dup {
			continue
		}
		seen[it.Key] = struct{}{}
		set.Items = append(set.Items, Achievement{
			Key:         it.Key,
			Name:        clipRunes(strings.TrimSpace(it.Name), maxAchievementName),
			Description: clipRunes(strings.TrimSpace(it.Description), maxAchievementDesc),
			Hidden:      it.Hidden,
			Icon:        httpsURL(it.Icon),
			IconGray:    httpsURL(it.IconGray),
		})
	}
	return set, nil
}

func validAchievementKey(key string) bool {
	if key == "" || len(key) > maxAchievementKey || strings.Contains(key, "..") {
		return false
	}
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
		default:
			return false
		}
	}
	return true
}

func clipRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}

func httpsURL(raw string) string {
	if len(raw) > maxAchievementURL {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return raw
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.send(ctx, http.MethodGet, path, nil, out)
}

func (c *Client) post(ctx context.Context, path string, body []byte, out any) error {
	return c.send(ctx, http.MethodPost, path, body, out)
}

func (c *Client) send(ctx context.Context, method, path string, body []byte, out any) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	//nolint:gosec // G704: baseURL is validated in New; private callers build fixed routes with encoded query values.
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("собрать запрос метаданных: %w", err)
	}
	token, err := c.token()
	if err != nil {
		return fmt.Errorf("получить токен сессии: %w", err)
	}
	contentType := ""
	if body != nil {
		contentType = "application/json"
	}
	account.SetAPIHeaders(req, token, contentType)
	req.Header.Set("X-Typhon-Steam-Metadata", "1")
	req.Header.Set("X-Typhon-Metadata-Language", metadata.Language(ctx))
	req.Header.Set("Accept", "application/json")
	reply := account.JSONResponse{Rejected: c.rejected, Limit: maxBodyBytes, Out: out, RequireBody: true, DecodeError: statusError}
	err = reply.Do(c.http, req)
	if transport, ok := errors.AsType[*account.TransportError](err); ok {
		return fmt.Errorf("%w: %w", ErrUpstream, transport.Unwrap())
	}
	if err != nil {
		if status, ok := errors.AsType[*account.StatusError](err); ok {
			return status
		}
		return fmt.Errorf("%w: разбор ответа: %w", ErrUpstream, err)
	}
	return nil
}

func statusError(reply *account.StatusError, body io.Reader) error {
	status := reply.Status
	code := decodeCode(body)
	var err error
	switch {
	case status == http.StatusServiceUnavailable && code == "metadata_unavailable":
		err = fmt.Errorf("%w: провайдер не настроен на сервере", metadata.ErrNotConfigured)
	case status == http.StatusConflict && code == "catalog_changed":
		err = catalog.ErrCatalogChanged
	case status == http.StatusNotFound:
		err = fmt.Errorf("%w: %d", metadata.ErrNoMatch, status)
	case status == http.StatusTooManyRequests:
		err = &metadata.RateLimitError{RetryAfter: reply.RetryAfter}
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		err = fmt.Errorf("%w: %d %s", ErrBadRequest, status, code)
	case status == http.StatusUpgradeRequired:
		err = fmt.Errorf("%w: %d %s", ErrOutdated, status, code)
	default:
		err = fmt.Errorf("%w: %d %s", ErrUpstream, status, code)
	}
	return &httpStatusError{status: status, code: code, err: err}
}

func decodeCode(body io.Reader) string {
	var payload errorResponse
	if err := json.NewDecoder(body).Decode(&payload); err != nil {
		return ""
	}
	return payload.Error.Code
}

func numeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (c *Client) Browse(ctx context.Context, q catalog.GameQuery) (catalog.GamePage, error) {
	getPath := browseGETPath(q)
	personal := q.Profile != "" || q.ExcludeLibrary != "" || q.ExcludeNotInterested != ""
	if personal {
		body, err := json.Marshal(newBrowseRequest(q))
		if err != nil {
			return catalog.GamePage{}, fmt.Errorf("собрать запрос каталога: %w", err)
		}
		var page catalog.GamePage
		err = c.post(ctx, account.APIPrefix+"/catalog/games", body, &page)
		if err == nil {
			return validateBrowseProtocol(q, page)
		}
		var statusErr *httpStatusError
		if !errors.As(err, &statusErr) || (statusErr.status != http.StatusNotFound && statusErr.status != http.StatusMethodNotAllowed) || len(c.baseURL+getPath) > maxBrowseGETURL {
			return catalog.GamePage{}, err
		}
	}
	var page catalog.GamePage
	if err := c.get(ctx, getPath, &page); err != nil {
		return catalog.GamePage{}, err
	}
	return validateBrowseProtocol(q, page)
}

func validateBrowseProtocol(q catalog.GameQuery, page catalog.GamePage) (catalog.GamePage, error) {
	needsRanking := q.Sort == "popular" || q.Sort == "rating" || q.Sort == "for-you" || q.Sort == "auto"
	if page.ProtocolVersion < 1 && (needsRanking || q.Kind == "game" || q.Profile != "" || q.ExcludeLibrary != "" || q.ExcludeNotInterested != "") {
		return catalog.GamePage{}, catalog.ErrBackendOutdated
	}
	return page, nil
}

type browseRequest struct {
	Compat               string `json:"compat"`
	Search               string `json:"search"`
	Genre                string `json:"genre"`
	Platform             string `json:"platform"`
	Kind                 string `json:"kind"`
	Sort                 string `json:"sort"`
	Page                 int    `json:"page"`
	PageSize             int    `json:"pageSize"`
	Revision             int64  `json:"revision"`
	Profile              string `json:"profile,omitempty"`
	ExcludeLibrary       string `json:"excludeLibrary,omitempty"`
	ExcludeNotInterested string `json:"excludeNotInterested,omitempty"`
}

func newBrowseRequest(q catalog.GameQuery) browseRequest {
	return browseRequest{Compat: q.Compat, Search: q.Search, Genre: q.Genre, Platform: q.Platform, Kind: q.Kind, Sort: q.Sort, Page: q.Page, PageSize: q.PageSize, Revision: q.Revision, Profile: q.Profile, ExcludeLibrary: q.ExcludeLibrary, ExcludeNotInterested: q.ExcludeNotInterested}
}

func browseGETPath(q catalog.GameQuery) string {
	params := url.Values{"compat": {q.Compat}, "search": {q.Search}, "genre": {q.Genre}, "platform": {q.Platform}, "kind": {q.Kind}, "sort": {q.Sort}}
	if q.Profile != "" {
		params.Set("profile", q.Profile)
	}
	if q.ExcludeLibrary != "" {
		params.Set("excludeLibrary", q.ExcludeLibrary)
	}
	if q.ExcludeNotInterested != "" {
		params.Set("excludeNotInterested", q.ExcludeNotInterested)
	}
	if q.Page > 0 {
		params.Set("page", strconv.Itoa(q.Page))
	}
	if q.PageSize > 0 {
		params.Set("pageSize", strconv.Itoa(q.PageSize))
	}
	if q.Revision > 0 {
		params.Set("revision", strconv.FormatInt(q.Revision, 10))
	}
	return account.APIPrefix + "/catalog/games?" + params.Encode()
}
