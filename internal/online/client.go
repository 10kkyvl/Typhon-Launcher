package online

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"typhon/internal/account"
)

const (
	maxResponseBytes = 8 << 10
	requestTimeout   = 10 * time.Second
)

var (
	ErrSignedOut    = errors.New("online: not signed in")
	ErrUnauthorized = account.ErrUnauthorized
	ErrUnsupported  = errors.New("online: presence not supported by this server")
)

type APIError struct {
	Code   string
	Field  string
	Status int
}

func (e *APIError) Error() string { return e.Code }

type NetworkError struct {
	cause error
}

func (e *NetworkError) Error() string { return fmt.Sprintf("online: network error: %v", e.cause) }

func (e *NetworkError) Unwrap() error { return e.cause }

type ServerError struct {
	Status int
}

func (e *ServerError) Error() string { return fmt.Sprintf("online: server error, status %d", e.Status) }

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"error"`
}

type payload struct {
	Status     string `json:"status"`
	GameID     string `json:"gameId"`
	AppVersion string `json:"appVersion"`
}

type client struct {
	rejected   account.SessionRejector
	baseURL    string
	token      func() (string, error)
	httpClient *http.Client
}

func newClient(baseURL string, token func() (string, error)) (*client, error) {
	base, err := account.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	if token == nil {
		return nil, errors.New("online: token resolver is nil")
	}
	return &client{
		baseURL: base,
		token:   token,
		httpClient: &http.Client{
			Timeout:       requestTimeout,
			Transport:     account.NewTransport(),
			CheckRedirect: account.CheckRedirect,
		},
	}, nil
}

func (c *client) report(ctx context.Context, tok string, p payload) error {
	return c.do(ctx, http.MethodPut, tok, p)
}

func (c *client) clear(ctx context.Context) error {
	tok, err := c.resolveToken()
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, tok, nil)
}

func (c *client) do(ctx context.Context, method, tok string, body any) error {
	req, err := account.NewJSONRequest(ctx, method, c.baseURL+account.APIPrefix+"/me/presence", tok, body)
	if err != nil {
		return fmt.Errorf("build presence request: %w", err)
	}
	reply := account.JSONResponse{Rejected: c.rejected, Limit: maxResponseBytes, DecodeError: decodeError}
	err = reply.Do(c.httpClient, req)
	if transport, ok := errors.AsType[*account.TransportError](err); ok {
		return &NetworkError{cause: transport.Unwrap()}
	}
	return err
}

func (c *client) resolveToken() (string, error) {
	tok, err := c.token()
	if err != nil {
		if errors.Is(err, account.ErrNoCredential) {
			return "", ErrSignedOut
		}
		return "", fmt.Errorf("resolve presence token: %w", err)
	}
	if tok == "" {
		return "", ErrSignedOut
	}
	return tok, nil
}

func decodeError(reply *account.StatusError, body io.Reader) error {
	status := reply.Status
	if status == http.StatusNotFound {
		return ErrUnsupported
	}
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
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status >= 500:
		return &ServerError{Status: status}
	default:
		return &APIError{Code: env.Error.Code, Field: env.Error.Field, Status: status}
	}
}
