package accountsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"typhon/internal/account"
	"typhon/internal/settings"
)

const (
	maxSyncResponseBytes = 16 << 20
	syncRequestTimeout   = 30 * time.Second
	syncPath             = account.APIPrefix + "/me/sync"
	featuresHeader       = "X-Typhon-Sync-Features"
	featureHidden        = "hidden"
	featureCompletion    = "completion"
	statusCompleted      = "completed"
	statusMastered       = "mastered"
)

var (
	ErrUnauthorized = account.ErrUnauthorized
	ErrConflict     = errors.New("accountsync: settings revision conflict")
	ErrTooManyGames = errors.New("accountsync: too many games in request")
	ErrDeviceLimit  = errors.New("accountsync: device limit reached")
)

type ValidationError struct {
	Code  string
	Field string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("accountsync: request rejected (%s, field %q)", e.Code, e.Field)
}

type NetworkError struct {
	cause error
}

func (e *NetworkError) Error() string { return fmt.Sprintf("accountsync: network error: %v", e.cause) }
func (e *NetworkError) Unwrap() error { return e.cause }

type ServerError struct {
	Status int
}

func (e *ServerError) Error() string {
	return fmt.Sprintf("accountsync: server error, status %d", e.Status)
}

type wireGame struct {
	IGDBID          int64      `json:"igdbId"`
	Owned           bool       `json:"owned"`
	Favorite        bool       `json:"favorite"`
	FavoriteAt      *time.Time `json:"favoriteAt"`
	Status          string     `json:"status"`
	StatusAt        *time.Time `json:"statusAt"`
	CompletedAt     *time.Time `json:"completedAt,omitempty"`
	Hidden          bool       `json:"hidden,omitempty"`
	HiddenAt        *time.Time `json:"hiddenAt,omitempty"`
	LastPlayedAt    *time.Time `json:"lastPlayedAt"`
	PlaytimeSeconds int64      `json:"playtimeSeconds"`
	Removed         bool       `json:"removed,omitempty"`
	RemovedAt       *time.Time `json:"removedAt,omitempty"`
}

type snapshotBody struct {
	Titles           map[int64]string  `json:"titles,omitempty"`
	Settings         settings.Portable `json:"settings"`
	SettingsRevision int64             `json:"settingsRevision"`
	Games            []wireGame        `json:"games"`
}

type applyBody struct {
	snapshotBody
	Skipped []int64 `json:"skipped"`
}

type putRequest struct {
	DeviceID         string             `json:"deviceId"`
	SettingsRevision int64              `json:"settingsRevision"`
	Settings         *settings.Portable `json:"settings,omitempty"`
	Games            []wireGame         `json:"games"`
}

type errorEnvelope struct {
	Error struct {
		Code  string `json:"code"`
		Field string `json:"field"`
	} `json:"error"`
}

type httpClient struct {
	rejected account.SessionRejector
	baseURL  string
	token    func() (string, error)
	client   *http.Client

	featMu    sync.Mutex
	featToken string
	feats     syncFeatures
}

type syncFeatures struct {
	hidden     bool
	completion bool
}

func (c *httpClient) features() syncFeatures {
	c.featMu.Lock()
	defer c.featMu.Unlock()
	return c.feats
}

func (c *httpClient) noteFeatures(tok string, h http.Header) {
	var feats syncFeatures
	for _, value := range h.Values(featuresHeader) {
		for _, feature := range strings.Split(value, ",") {
			switch strings.ToLower(strings.TrimSpace(feature)) {
			case featureHidden:
				feats.hidden = true
			case featureCompletion:
				feats.completion = true
			}
		}
	}
	c.featMu.Lock()
	c.featToken = tok
	c.feats = feats
	c.featMu.Unlock()
}

func (c *httpClient) forgetFeaturesIfAccountChanged(tok string) {
	c.featMu.Lock()
	if c.featToken != tok {
		c.featToken = tok
		c.feats = syncFeatures{}
	}
	c.featMu.Unlock()
}

func newHTTPClient(baseURL string, token func() (string, error)) (*httpClient, error) {
	base, err := account.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	return &httpClient{
		baseURL: base,
		token:   token,
		client: &http.Client{
			Timeout:       syncRequestTimeout,
			Transport:     account.NewTransport(),
			CheckRedirect: account.CheckRedirect,
		},
	}, nil
}

func (c *httpClient) get(ctx context.Context) (snapshotBody, error) {
	var body snapshotBody
	if err := c.do(ctx, http.MethodGet, nil, &body); err != nil {
		return snapshotBody{}, err
	}
	return body, nil
}

func (c *httpClient) put(ctx context.Context, req putRequest) (applyBody, error) {
	var body applyBody
	if err := c.do(ctx, http.MethodPut, req, &body); err != nil {
		return applyBody{}, err
	}
	return body, nil
}

func (c *httpClient) remove(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, nil, nil)
}

func (c *httpClient) do(ctx context.Context, method string, reqBody, out any) error {
	tok, err := c.resolveToken()
	if pinned, ok := ctx.Value(syncTokenKey{}).(string); ok {
		if err != nil || tok != pinned {
			return ErrUnauthorized
		}
		tok = pinned
	}
	if err != nil {
		return err
	}

	endpoint := c.baseURL + syncPath
	if method == http.MethodGet {
		endpoint += "?titles=1"
	}
	req, err := account.NewJSONRequest(ctx, method, endpoint, tok, reqBody)
	if err != nil {
		return fmt.Errorf("build sync request: %w", err)
	}
	// Keep version reporting off sync requests.
	req.Header.Del("X-Typhon-Version")
	c.forgetFeaturesIfAccountChanged(tok)
	reply := account.JSONResponse{
		Rejected: c.rejected,
		Limit:    maxSyncResponseBytes, DecodeError: decodeSyncError, Out: out,
		OnSuccess: func(h http.Header) { c.noteFeatures(tok, h) },
	}
	err = reply.Do(c.client, req)
	if transport, ok := errors.AsType[*account.TransportError](err); ok {
		return &NetworkError{cause: transport.Unwrap()}
	}
	if err != nil {
		if status, ok := errors.AsType[*account.StatusError](err); ok {
			return status
		}
		return fmt.Errorf("decode sync response: %w", err)
	}
	return nil
}

func (c *httpClient) resolveToken() (string, error) {
	tok, err := c.token()
	if err != nil {
		if errors.Is(err, account.ErrNoCredential) {
			return "", ErrUnauthorized
		}
		return "", fmt.Errorf("resolve sync token: %w", err)
	}
	if tok == "" {
		return "", ErrUnauthorized
	}
	return tok, nil
}

func decodeSyncError(reply *account.StatusError, body io.Reader) error {
	status := reply.Status
	data, err := io.ReadAll(body)
	if err != nil {
		return &ServerError{Status: status}
	}

	var env errorEnvelope
	if err := json.Unmarshal(data, &env); err != nil || env.Error.Code == "" {
		if status == http.StatusUnauthorized {
			return ErrUnauthorized
		}
		return &ServerError{Status: status}
	}

	switch {
	case status == http.StatusConflict && env.Error.Code == "sync_conflict":
		return ErrConflict
	case env.Error.Code == "sync_too_many_games":
		return ErrTooManyGames
	case env.Error.Code == "sync_device_limit":
		return ErrDeviceLimit
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusTooManyRequests || status >= 500:
		return &ServerError{Status: status}
	default:
		return &ValidationError{Code: env.Error.Code, Field: env.Error.Field}
	}
}

type syncTokenKey struct{}
