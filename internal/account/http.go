package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"typhon/internal/app"
)

func SetAPIHeaders(req *http.Request, token, contentType string) {
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("X-Typhon-Version", app.Version)
}

// NewJSONRequest expects a route on the caller's validated API base.
func NewJSONRequest(ctx context.Context, method, url, token string, in any) (*http.Request, error) {
	var body io.Reader
	var contentType string
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(data)
		contentType = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	SetAPIHeaders(req, token, contentType)
	return req, nil
}

// StatusError exposes the retry policy without retaining the request, its
// credentials or the response body. The package's domain error stays visible.
type StatusError struct {
	Status     int
	RetryAfter time.Duration
	cause      error
}

func (e *StatusError) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}
func (e *StatusError) Unwrap() error { return e.cause }

func (e *StatusError) Is(target error) bool {
	return target == ErrUnauthorized && e.Status == http.StatusUnauthorized
}

type JSONResponse struct {
	Limit       int64
	Out         any
	RequireBody bool
	OnSuccess   func(http.Header)
	Rejected    SessionRejector
	DecodeError func(*StatusError, io.Reader) error
}

type TransportError struct{ cause error }

func (e *TransportError) Error() string { return e.cause.Error() }
func (e *TransportError) Unwrap() error { return e.cause }

func (r JSONResponse) Do(client *http.Client, req *http.Request) error {
	//nolint:gosec // G704: API clients validate the configured origin, use fixed routes and enforce CheckRedirect.
	resp, err := client.Do(req)
	if err != nil {
		return &TransportError{cause: err}
	}
	defer closeBody(resp)
	return r.Read(resp)
}

// ExpectSuccess keeps only the status and retry hint for a request
// with no response payload. A proxy can return arbitrary error content.
func ExpectSuccess(client *http.Client, req *http.Request) error {
	reply := JSONResponse{DecodeError: func(status *StatusError, _ io.Reader) error {
		return fmt.Errorf("unexpected status %d", status.Status)
	}}
	return reply.Do(client, req)
}

// Read decodes an open response. The caller retains ownership of the body.
func (r JSONResponse) Read(resp *http.Response) error {
	body := io.LimitReader(resp.Body, r.Limit)
	status := resp.StatusCode
	if status < 200 || status >= 300 {
		failure := &StatusError{
			Status:     status,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
		}
		if r.DecodeError != nil {
			failure.cause = r.DecodeError(failure, body)
		}
		r.Rejected.Observe(resp)
		return failure
	}
	if r.OnSuccess != nil {
		r.OnSuccess(resp.Header)
	}
	if r.Out == nil || (status == http.StatusNoContent && !r.RequireBody) {
		return nil
	}
	return json.NewDecoder(body).Decode(r.Out)
}

const maxRetryAfter = 24 * time.Hour

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	secs, err := strconv.ParseInt(value, 10, 64)
	if err == nil || errors.Is(err, strconv.ErrRange) {
		switch {
		case secs <= 0:
			return 0
		case secs >= int64(maxRetryAfter/time.Second):
			return maxRetryAfter
		default:
			return time.Duration(secs) * time.Second
		}
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	wait := when.Sub(now)
	if wait <= 0 {
		return 0
	}
	return min(wait, maxRetryAfter)
}
