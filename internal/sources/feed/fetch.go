package feed

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"typhon/internal/redact"
	"typhon/internal/uierr"
)

var (
	ErrBadScheme      = uierr.New("sources.feed_bad_scheme", "недопустимая схема URL: разрешены только http и https")
	ErrTooLarge       = uierr.New("sources.feed_too_large", "размер ответа превышает допустимый лимит")
	ErrBadContentType = uierr.New("sources.feed_bad_content_type", "недопустимый Content-Type ответа")
	ErrNoHost         = uierr.New("sources.feed_no_host", "URL не содержит хост")
	ErrChallenge      = uierr.New("sources.feed_challenge", "источник закрыт защитой Cloudflare: скачайте файл фида в браузере и добавьте его кнопкой «Выбрать файл фида»")
)

type StatusError struct {
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("сервер вернул статус %d", e.StatusCode)
}

type Conditional struct {
	ETag         string
	LastModified string
}

type Result struct {
	NotModified  bool
	Feed         Feed
	ETag         string
	LastModified string
	Bytes        int64
}

func ValidateURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", uierr.Wrap("sources.feed_invalid_url", fmt.Errorf("некорректный URL: %w", err))
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ErrBadScheme
	}
	if u.Host == "" {
		return "", ErrNoHost
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

func challenged(h http.Header) bool {
	return strings.EqualFold(strings.TrimSpace(h.Get("cf-mitigated")), "challenge")
}

func acceptableContentType(ct string) bool {
	if strings.TrimSpace(ct) == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	}
	mt = strings.ToLower(mt)
	switch mt {
	case "application/json", "text/json", "text/plain",
		"application/octet-stream", "application/binary", "application/x-json":
		return true
	}
	if strings.HasPrefix(mt, "application/") && strings.HasSuffix(mt, "+json") {
		return true
	}
	return false
}

func Fetch(ctx context.Context, client *http.Client, raw string, cond Conditional) (result Result, err error) {
	stage, status := "validate_url", 0
	defer func() {
		if err != nil {
			var timeout time.Duration
			if client != nil {
				timeout = client.Timeout
			}
			err = &operationError{err: err, stage: stage, status: status, timeout: timeout}
		}
	}()
	normalized, err := ValidateURL(raw)
	if err != nil {
		return Result{}, err
	}

	if client == nil {
		client = NewClient()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		return Result{}, fmt.Errorf("не удалось создать запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Typhon/1.0")
	if cond.ETag != "" {
		req.Header.Set("If-None-Match", cond.ETag)
	}
	if cond.LastModified != "" {
		req.Header.Set("If-Modified-Since", cond.LastModified)
	}

	stage = "http_request"
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("ошибка запроса фида: %w", redact.Error(err))
	}
	// Close error is only logged, not returned: by the time it fires the body
	// has already been fully read (or we're bailing out before reading it),
	// so a failed close here doesn't lose any data the caller still needs.
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("feed response body close failed", "host", redact.URL(normalized), "error", closeErr)
		}
	}()

	status = resp.StatusCode
	stage = "http_response"
	etag := resp.Header.Get("ETag")
	lastMod := resp.Header.Get("Last-Modified")

	if resp.StatusCode == http.StatusNotModified && (cond.ETag != "" || cond.LastModified != "") {
		if etag == "" {
			etag = cond.ETag
		}
		if lastMod == "" {
			lastMod = cond.LastModified
		}
		return Result{NotModified: true, ETag: etag, LastModified: lastMod}, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if challenged(resp.Header) {
			slog.Warn("feed blocked by challenge", "host", redact.URL(normalized), "status", resp.StatusCode)
			return Result{}, ErrChallenge
		}
		return Result{}, uierr.Wrap("sources.feed_bad_status", &StatusError{StatusCode: resp.StatusCode})
	}

	if !acceptableContentType(resp.Header.Get("Content-Type")) {
		return Result{}, ErrBadContentType
	}

	if resp.ContentLength > MaxBytes {
		return Result{}, ErrTooLarge
	}

	stage = "read_response"
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return Result{}, fmt.Errorf("ошибка чтения тела ответа: %w", err)
	}
	if int64(len(body)) > MaxBytes {
		return Result{}, ErrTooLarge
	}

	stage = "parse_feed"
	parsed, err := Parse(body)
	if err != nil {
		return Result{}, err
	}

	slog.Info("feed fetched", "host", redact.URL(normalized), "bytes", len(body), "entries", len(parsed.Entries), "invalid", parsed.Invalid)

	return Result{
		Feed:         parsed,
		ETag:         etag,
		LastModified: lastMod,
		Bytes:        int64(len(body)),
	}, nil
}
