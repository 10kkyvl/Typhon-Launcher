package heartbeat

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

const requestTimeout = 10 * time.Second

type heartbeatPayload struct {
	SessionID      string  `json:"session_id"`
	InstallationID string  `json:"installation_id"`
	State          string  `json:"state"`
	GameID         *string `json:"game_id"`
	AppVersion     string  `json:"app_version"`
	OS             string  `json:"os"`
	Arch           string  `json:"arch"`
}

type anonymousHeartbeatPayload struct {
	SessionID  string `json:"session_id"`
	State      string `json:"state"`
	AppVersion string `json:"app_version"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
}

// Пустой InstallationID означает анонимный режим: ни installation_id, ни game_id
// в JSON не попадают, даже ключом с null.
func (p heartbeatPayload) MarshalJSON() ([]byte, error) {
	if p.InstallationID == "" {
		return json.Marshal(anonymousHeartbeatPayload{
			SessionID:  p.SessionID,
			State:      p.State,
			AppVersion: p.AppVersion,
			OS:         p.OS,
			Arch:       p.Arch,
		})
	}
	type identified heartbeatPayload
	return json.Marshal(identified(p))
}

type disconnectPayload struct {
	SessionID      string `json:"session_id"`
	InstallationID string `json:"installation_id,omitempty"`
}

type client struct {
	baseURL    string
	httpClient *http.Client
}

func newClient(baseURL string) (*client, error) {
	base, err := account.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("validate presence base url: %w", err)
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

func (c *client) heartbeat(ctx context.Context, payload heartbeatPayload) error {
	return c.post(ctx, account.APIPrefix+"/presence/heartbeat", payload)
}

func (c *client) disconnect(ctx context.Context, payload disconnectPayload) error {
	return c.post(ctx, account.APIPrefix+"/presence/disconnect", payload)
}

func (c *client) post(ctx context.Context, path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s payload: %w", path, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request %s: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")

	telemetrylog.Record(telemetrylog.KindHeartbeat, path, body)
	if err := account.ExpectSuccess(c.httpClient, req); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
