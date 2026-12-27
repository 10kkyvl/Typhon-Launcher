package account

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
	"strconv"
	"strings"
	"time"
)

const (
	maxResponseBodySize = 1 << 20
	maxAvatarSize       = 10 << 20
	maxCoverSize        = 8 << 20
	maxRedirects        = 5
)

type CurrentUser struct {
	BadgeDetails BadgeDetails    `json:"badgeDetails,omitempty"`
	Badges       []string        `json:"badges,omitempty"`
	ID           string          `json:"id"`
	Username     string          `json:"username"`
	DisplayName  string          `json:"displayName"`
	Email        string          `json:"email"`
	AvatarURL    string          `json:"avatarUrl"`
	Bio          string          `json:"bio"`
	Profile      ProfileSettings `json:"profile"`
	Frames       []OwnedFrame    `json:"frames"`
	CreatedAt    time.Time       `json:"createdAt"`
	Tester       bool            `json:"tester"`

	TermsAccepted *TermsAcceptance `json:"termsAccepted"`
}

type TermsAcceptance struct {
	Version    string    `json:"version"`
	AcceptedAt time.Time `json:"acceptedAt"`
}

type CoverUpload struct {
	CoverURL string `json:"coverUrl"`
}

type Patch struct {
	Username    *string          `json:"username,omitempty"`
	DisplayName *string          `json:"displayName,omitempty"`
	Bio         *string          `json:"bio,omitempty"`
	Profile     *ProfileSettings `json:"profile,omitempty"`
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"error"`
}

type Client struct {
	baseURL    string
	token      func() (string, error)
	rejected   SessionRejector
	httpClient *http.Client
	uploadHTTP *http.Client
	// transferHTTP carries save archives, whose duration depends on the size and
	// the link: it has no overall timeout and the caller bounds each transfer
	// with a context deadline.
	transferHTTP *http.Client
}

// NewTransport returns an independent transport for a Typhon API client.
// Callers may adjust timeouts before the first request.
func NewTransport() *http.Transport {
	return &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: 10 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: 5 * time.Second,
	}
}

func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if err := checkURLScheme(req.URL); err != nil {
		return err
	}
	prev := via[len(via)-1].URL
	if req.URL.Scheme != prev.Scheme || req.URL.Host != prev.Host {
		req.Header.Del("Authorization")
	}
	return nil
}

func NewClient(baseURL string, access SessionAccess) (*Client, error) {
	base, err := ValidateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	return &Client{
		baseURL:  base,
		token:    access.Token,
		rejected: access.Rejected,
		httpClient: &http.Client{
			Timeout:       30 * time.Second,
			Transport:     NewTransport(),
			CheckRedirect: CheckRedirect,
		},
		uploadHTTP: &http.Client{
			Timeout:       120 * time.Second,
			Transport:     NewTransport(),
			CheckRedirect: CheckRedirect,
		},
		transferHTTP: &http.Client{
			Transport:     NewTransport(),
			CheckRedirect: CheckRedirect,
		},
	}, nil
}

func (c *Client) Me(ctx context.Context) (CurrentUser, error) {
	return c.doUser(ctx, http.MethodGet, APIPrefix+"/me", nil, "", c.httpClient)
}

func (c *Client) AcceptTerms(ctx context.Context, version string) (CurrentUser, error) {
	body, err := json.Marshal(map[string]string{"termsVersion": version})
	if err != nil {
		return CurrentUser{}, fmt.Errorf("encode terms acceptance: %w", err)
	}
	return c.doUser(ctx, http.MethodPost, APIPrefix+"/me/terms", bytes.NewReader(body), "application/json", c.httpClient)
}

func (c *Client) UpdateProfile(ctx context.Context, patch Patch) (CurrentUser, error) {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	// Escaping < > & would rewrite the raw config of layout blocks this launcher does not know.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(patch); err != nil {
		return CurrentUser{}, fmt.Errorf("encode profile patch: %w", err)
	}
	return c.doUser(ctx, http.MethodPatch, APIPrefix+"/me", &body, "application/json", c.httpClient)
}

func (c *Client) UploadAvatar(ctx context.Context, data []byte, crop AvatarCrop) (CurrentUser, error) {
	if len(data) == 0 {
		return CurrentUser{}, &Error{Code: CodeInvalidAvatar}
	}
	if len(data) > maxAvatarSize {
		return CurrentUser{}, &Error{Code: CodeAvatarTooLarge}
	}

	path := APIPrefix + "/me/avatar"
	if crop.Size > 0 {
		query := url.Values{}
		query.Set("x", strconv.Itoa(crop.X))
		query.Set("y", strconv.Itoa(crop.Y))
		query.Set("size", strconv.Itoa(crop.Size))
		path += "?" + query.Encode()
	}
	return c.doUser(ctx, http.MethodPut, path, bytes.NewReader(data), "application/octet-stream", c.uploadHTTP)
}

func (c *Client) UploadCover(ctx context.Context, data []byte) (CoverUpload, error) {
	if len(data) == 0 {
		return CoverUpload{}, &Error{Code: CodeInvalidCover}
	}
	if len(data) > maxCoverSize {
		return CoverUpload{}, &Error{Code: CodeCoverTooLarge}
	}
	return c.doCover(ctx, http.MethodPut, APIPrefix+"/me/cover", bytes.NewReader(data), "application/octet-stream", c.uploadHTTP)
}

func (c *Client) doCover(ctx context.Context, method, path string, body io.Reader, contentType string, hc *http.Client) (CoverUpload, error) {
	tok, err := c.resolveToken()
	if err != nil {
		return CoverUpload{}, err
	}
	resp, err := c.do(ctx, method, path, body, contentType, hc, tok)
	if err != nil {
		return CoverUpload{}, err
	}
	defer closeBody(resp)
	var result CoverUpload
	if err := readAccountJSON(resp, &result); err != nil {
		return CoverUpload{}, err
	}
	if result.CoverURL == "" {
		return CoverUpload{}, &Error{Code: CodeServer, Status: resp.StatusCode, cause: errors.New("empty cover url")}
	}
	return result, nil
}

func (c *Client) RemoveAvatar(ctx context.Context) (CurrentUser, error) {
	return c.doUser(ctx, http.MethodDelete, APIPrefix+"/me/avatar", nil, "", c.httpClient)
}

func (c *Client) FetchAvatar(ctx context.Context, rawURL string) (AvatarImage, error) {
	if rawURL == "" {
		return AvatarImage{}, &Error{Code: CodeBadRequest, cause: errors.New("empty avatar url")}
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return AvatarImage{}, &Error{Code: CodeBadRequest, cause: fmt.Errorf("parse avatar url: %w", err)}
	}
	if err := checkURLScheme(parsed); err != nil {
		return AvatarImage{}, &Error{Code: CodeBadRequest, cause: err}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return AvatarImage{}, fmt.Errorf("build avatar request: %w", err)
	}
	SetAPIHeaders(req, "", "")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		slog.Debug("fetch avatar failed", "url", rawURL, "error", err)
		return AvatarImage{}, &Error{Code: CodeNetwork, cause: err}
	}
	defer closeBody(resp)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return AvatarImage{}, &Error{Code: CodeServer, Status: resp.StatusCode, cause: fmt.Errorf("fetch avatar: unexpected status %d", resp.StatusCode)}
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatarSize+1))
	if err != nil {
		return AvatarImage{}, fmt.Errorf("read avatar body: %w", err)
	}
	if len(data) > maxAvatarSize {
		return AvatarImage{}, &Error{Code: CodeAvatarTooLarge}
	}
	return avatarImage(data)
}

func readAccountJSON(resp *http.Response, out any) error {
	reply := JSONResponse{
		Limit: maxResponseBodySize, Out: out, RequireBody: true,
		DecodeError: func(reply *StatusError, body io.Reader) error { return decodeError(reply.Status, body) },
	}
	if err := reply.Read(resp); err != nil {
		if status, ok := errors.AsType[*StatusError](err); ok {
			return status
		}
		return &Error{Code: CodeServer, Status: resp.StatusCode, cause: fmt.Errorf("decode response body: %w", err)}
	}
	return nil
}

func (c *Client) doUser(
	ctx context.Context,
	method, path string,
	body io.Reader,
	contentType string,
	hc *http.Client,
) (CurrentUser, error) {
	tok, err := c.resolveToken()
	if err != nil {
		return CurrentUser{}, err
	}

	resp, err := c.do(ctx, method, path, body, contentType, hc, tok)
	if err != nil {
		return CurrentUser{}, err
	}
	defer closeBody(resp)
	var user CurrentUser
	if err := readAccountJSON(resp, &user); err != nil {
		return CurrentUser{}, err
	}
	if user.ID == "" {
		return CurrentUser{}, &Error{Code: CodeServer, Status: resp.StatusCode, cause: errors.New("user reply has no id")}
	}
	user.Frames = sanitizeFrames(user.Frames)
	if user.Frames == nil {
		user.Frames = []OwnedFrame{}
	}
	return withProfileDefaults(user), nil
}

func (c *Client) resolveToken() (string, error) {
	tok, err := c.token()
	if err != nil {
		if errors.Is(err, ErrNoCredential) {
			return "", &Error{Code: CodeUnauthenticated, Status: http.StatusUnauthorized}
		}
		slog.Error("resolve api token", "error", err)
		return "", &Error{Code: CodeVaultError, cause: err}
	}
	return tok, nil
}

func (c *Client) do(
	ctx context.Context,
	method, path string,
	body io.Reader,
	contentType string,
	hc *http.Client,
	token string,
) (*http.Response, error) {
	return c.doWith(ctx, method, path, body, contentType, hc, token, nil)
}

func (c *Client) doWith(
	ctx context.Context,
	method, path string,
	body io.Reader,
	contentType string,
	hc *http.Client,
	token string,
	adjust func(*http.Request),
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	SetAPIHeaders(req, token, contentType)
	if adjust != nil {
		adjust(req)
	}

	resp, err := hc.Do(req)
	if err != nil {
		slog.Debug("account api request failed", "method", method, "path", path, "error", err)
		return nil, &Error{Code: CodeNetwork, cause: err}
	}
	// Deleting an account also returns 401 for a wrong password. Only
	// the API's session failure can invalidate a stored credential.
	if resp.StatusCode == http.StatusUnauthorized && token != "" && path != APIPrefix+"/auth/logout" {
		defer closeBody(resp)
		problem := decodeError(resp.StatusCode, io.LimitReader(resp.Body, maxResponseBodySize))
		if errors.Is(problem, ErrUnauthorized) {
			if rejectedToken(resp) != token {
				return nil, &Error{Code: CodeBlocked, Status: resp.StatusCode}
			}
			if c.rejected != nil {
				c.rejected(token)
			}
		}
		return nil, problem
	}
	return resp, nil
}

func snippet(data []byte) string {
	const max = 120
	s := strings.TrimSpace(string(data))
	if len(s) > max {
		return s[:max]
	}
	return s
}

func decodeError(status int, body io.Reader) error {
	data, readErr := io.ReadAll(body)
	if readErr != nil {
		return &Error{Code: CodeServer, Status: status, cause: fmt.Errorf("read error body: %w", readErr)}
	}

	code := CodeServer
	field := ""
	message := ""

	var env errorEnvelope
	if err := json.Unmarshal(data, &env); err == nil && env.Error.Code != "" {
		code = env.Error.Code
		field = env.Error.Field
		message = env.Error.Message
	} else {
		// A reply without our envelope never reached the API: it comes from
		// whatever sits in front of it, and only the status says what happened.
		// The edge answers a rate limit or a restarting API this way by design;
		// those are logged without an error report, anything else is a fault.
		logReply := slog.Error
		if edgeStatus(status) {
			logReply = slog.Warn
		}
		logReply("account api replied outside the error contract",
			"status", status, "bytes", len(data), "body", snippet(data))
	}

	if code == CodeServer && status == http.StatusUnauthorized {
		code = CodeUnauthenticated
	}

	if code == CodeServer && status == http.StatusTooManyRequests {
		code = CodeRateLimited
	}

	if code == CodeServer && status == http.StatusForbidden {
		code = CodeBlocked
	}

	if code == CodeServer && status == http.StatusUpgradeRequired {
		code = CodeOutdated
	}

	return &Error{Code: code, Field: field, Status: status, Message: message}
}

// edgeStatus lists the replies the reverse proxy sends on its own: its rate
// limit, and the gateway errors while the API restarts during a deploy.
func edgeStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}
