package usagestats

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"typhon/internal/account"
	"typhon/internal/telemetrylog"
)

const requestTimeout = 15 * time.Second

type eventPayload struct {
	Type       string     `json:"type"`
	Timestamp  time.Time  `json:"timestamp"`
	Properties Properties `json:"properties"`
}

type batchPayload struct {
	InstallationID string         `json:"installation_id"`
	SessionID      string         `json:"session_id"`
	AppVersion     string         `json:"app_version"`
	OS             string         `json:"os"`
	Arch           string         `json:"arch"`
	Events         []eventPayload `json:"events"`
}

type client struct {
	baseURL    string
	httpClient *http.Client
}

func newClient(baseURL string) (*client, error) {
	base, err := account.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("validate telemetry base url: %w", err)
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

func (c *client) send(ctx context.Context, payload batchPayload) error {
	path := account.APIPrefix + "/telemetry/events"
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s payload: %w", path, err)
	}
	telemetrylog.Record(telemetrylog.KindUsageStats, path, body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request %s: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")

	if err := account.ExpectSuccess(c.httpClient, req); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
