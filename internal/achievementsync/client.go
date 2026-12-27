package achievementsync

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
	maxResponseBytes = 1 << 16
	requestTimeout   = 30 * time.Second
)

type client struct {
	rejected   account.SessionRejector
	baseURL    string
	httpClient *http.Client
}

func newClient(baseURL string) (*client, error) {
	base, err := account.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	return &client{
		baseURL: base,
		httpClient: &http.Client{
			Timeout:       requestTimeout,
			Transport:     account.NewTransport(),
			CheckRedirect: account.CheckRedirect,
		},
	}, nil
}

// report sends one batch. A nil result means the server accepted it; every
// HTTP failure wraps a *PermanentError or *RetryableError.
func (c *client) report(ctx context.Context, tok string, req request) error {
	if tok == "" {
		return ErrNotSignedIn
	}
	httpReq, err := account.NewJSONRequest(ctx, http.MethodPost, c.baseURL+account.APIPrefix+"/me/achievements", tok, req)
	if err != nil {
		return fmt.Errorf("build achievements request: %w", err)
	}
	reply := account.JSONResponse{Rejected: c.rejected, Limit: maxResponseBytes, DecodeError: decodeReportError}
	err = reply.Do(c.httpClient, httpReq)
	if transport, ok := errors.AsType[*account.TransportError](err); ok {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return &RetryableError{cause: transport.Unwrap(), Stop: true}
	}
	return err
}

func decodeReportError(reply *account.StatusError, body io.Reader) error {
	status := reply.Status
	code := errorCode(body)
	switch {
	case status == http.StatusUnauthorized, status == http.StatusRequestTimeout, status == http.StatusTooManyRequests:
		return &RetryableError{Status: status, Code: code, Stop: true}
	case status >= 500:
		return &RetryableError{Status: status, Code: code}
	}
	return &PermanentError{Status: status, Code: code}
}

func errorCode(body io.Reader) string {
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(body).Decode(&env); err != nil {
		return ""
	}
	return env.Error.Code
}
