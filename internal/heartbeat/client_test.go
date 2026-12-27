package heartbeat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/telemetrylog"
)

func TestNewClientRejectsInvalidBaseURL(t *testing.T) {
	if _, err := newClient(""); err == nil {
		t.Fatal("expected error for empty base url")
	}
	if _, err := newClient("http://example.com"); err == nil {
		t.Fatal("expected error for plain http on a non-loopback host")
	}
}

func TestClientHeartbeatSendsExpectedRequest(t *testing.T) {
	var gotPath string
	var gotHeader http.Header
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHeader = r.Header.Clone()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		gotBody = body
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cl, err := newClient(srv.URL)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	gameID := "42"
	err = cl.heartbeat(context.Background(), heartbeatPayload{
		SessionID:      "session-1",
		InstallationID: "install-1",
		State:          statePlaying,
		GameID:         &gameID,
		AppVersion:     "0.2.2",
		OS:             "windows",
		Arch:           "amd64",
	})
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}

	if gotPath != "/v1/presence/heartbeat" {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	if gotHeader.Get("Authorization") != "" {
		t.Fatalf("unexpected Authorization header: %q", gotHeader.Get("Authorization"))
	}
	if gotHeader.Get("Content-Type") != "application/json" {
		t.Fatalf("unexpected content type: %q", gotHeader.Get("Content-Type"))
	}

	checkPresenceLog(t, gotPath, gotBody)
	var decoded heartbeatPayload
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded.SessionID != "session-1" || decoded.InstallationID != "install-1" {
		t.Fatalf("unexpected payload: %+v", decoded)
	}
	if decoded.GameID == nil || *decoded.GameID != "42" {
		t.Fatalf("unexpected game id: %+v", decoded.GameID)
	}
}

func TestClientHeartbeatNullGameID(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		gotBody = body
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cl, err := newClient(srv.URL)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	if err := cl.heartbeat(context.Background(), heartbeatPayload{
		SessionID:      "session-1",
		InstallationID: "install-1",
		State:          stateIdle,
	}); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}

	if !strings.Contains(string(gotBody), `"game_id":null`) {
		t.Fatalf("expected game_id to be present and null, got %s", gotBody)
	}
}

func TestClientDisconnectSendsExpectedRequest(t *testing.T) {
	var gotPath string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		gotBody = body
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cl, err := newClient(srv.URL)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	if err := cl.disconnect(context.Background(), disconnectPayload{SessionID: "s1", InstallationID: "i1"}); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if gotPath != "/v1/presence/disconnect" {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	checkPresenceLog(t, gotPath, gotBody)
	var decoded disconnectPayload
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded.SessionID != "s1" || decoded.InstallationID != "i1" {
		t.Fatalf("unexpected payload: %+v", decoded)
	}
}

func TestClientHeartbeatServerError(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "114")
				w.WriteHeader(status)
				if _, err := io.WriteString(w, "private-server-detail"); err != nil {
					t.Errorf("fixture response: %v", err)
				}
			}))
			defer srv.Close()
			cl, err := newClient(srv.URL)
			if err != nil {
				t.Fatalf("newClient: %v", err)
			}
			err = cl.heartbeat(t.Context(), heartbeatPayload{SessionID: "s", InstallationID: "i", State: stateIdle})
			if err == nil || !strings.Contains(err.Error(), "status "+strconv.Itoa(status)) {
				t.Fatalf("error = %v, want HTTP status %d", err, status)
			}
			if strings.Contains(err.Error(), "private-server-detail") {
				t.Error("anonymous client exposed the response body")
			}
			var reply *account.StatusError
			if !errors.As(err, &reply) || reply.Status != status || reply.RetryAfter != 114*time.Second {
				t.Errorf("expected a typed status and Retry-After for %d", status)
			}
		})
	}
}

func TestClientHeartbeatUnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	cl, err := newClient(url)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	if err := cl.heartbeat(context.Background(), heartbeatPayload{SessionID: "s", InstallationID: "i", State: stateIdle}); err == nil {
		t.Fatal("expected error for unreachable server")
	}
}

func checkPresenceLog(t *testing.T, endpoint string, sent []byte) {
	t.Helper()
	entries := telemetrylog.Entries()
	if len(entries) == 0 {
		t.Fatal("missing presence send attempt")
	}
	got := entries[0]
	if got.Kind != "heartbeat" || got.Endpoint != endpoint || !bytes.Equal(got.Payload, sent) {
		t.Errorf("logged %s %s %s, sent %s %s", got.Kind, got.Endpoint, got.Payload, endpoint, sent)
	}
}

func TestAnonymousPresenceLogsOnlyWireFields(t *testing.T) {
	bodies := make(chan []byte, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
		}
		bodies <- body
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	cl, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	game := "not-for-anonymous-presence"
	if err := cl.heartbeat(t.Context(), heartbeatPayload{SessionID: "anon", State: stateIdle, GameID: &game}); err != nil {
		t.Fatal(err)
	}
	checkPresenceLog(t, "/v1/presence/heartbeat", <-bodies)
	if err := cl.disconnect(t.Context(), disconnectPayload{SessionID: "anon"}); err != nil {
		t.Fatal(err)
	}
	checkPresenceLog(t, "/v1/presence/disconnect", <-bodies)
	for _, entry := range telemetrylog.Entries()[:2] {
		for _, omitted := range []string{"installation_id", "game_id", game} {
			if bytes.Contains(entry.Payload, []byte(omitted)) {
				t.Errorf("anonymous %s includes %q", entry.Endpoint, omitted)
			}
		}
	}
}
