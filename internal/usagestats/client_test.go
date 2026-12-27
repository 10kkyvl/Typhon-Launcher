package usagestats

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

func TestClientSendPostsExpectedRequest(t *testing.T) {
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

	payload := batchPayload{
		InstallationID: "install-1",
		SessionID:      "session-1",
		AppVersion:     "0.2.2",
		OS:             "windows",
		Arch:           "amd64",
		Events: []eventPayload{
			{Type: TypeGameStarted, Timestamp: time.Now(), Properties: Properties{GameID: "123"}},
		},
	}
	if err := cl.send(context.Background(), payload); err != nil {
		t.Fatalf("send: %v", err)
	}

	if gotPath != "/v1/telemetry/events" {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	if gotHeader.Get("Authorization") != "" {
		t.Fatalf("unexpected Authorization header: %q", gotHeader.Get("Authorization"))
	}
	if gotHeader.Get("Content-Type") != "application/json" {
		t.Fatalf("unexpected content type: %q", gotHeader.Get("Content-Type"))
	}

	var decoded batchPayload
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded.InstallationID != "install-1" || decoded.SessionID != "session-1" {
		t.Fatalf("unexpected payload: %+v", decoded)
	}
	if len(decoded.Events) != 1 || decoded.Events[0].Properties.GameID != "123" {
		t.Fatalf("unexpected events: %+v", decoded.Events)
	}
}

func TestClientSendServerError(t *testing.T) {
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
			err = cl.send(t.Context(), batchPayload{})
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

func TestClientSendUnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	cl, err := newClient(url)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	if err := cl.send(context.Background(), batchPayload{}); err == nil {
		t.Fatal("expected error for unreachable server")
	}
}

func TestClientSendRecordsTelemetryLog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cl, err := newClient(srv.URL)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}

	marker := "usage-marker-" + time.Now().Format(time.RFC3339Nano)
	payload := batchPayload{InstallationID: marker}
	if err := cl.send(context.Background(), payload); err != nil {
		t.Fatalf("send: %v", err)
	}

	found := false
	for _, e := range telemetrylog.Entries() {
		if e.Kind == telemetrylog.KindUsageStats && e.Endpoint == "/v1/telemetry/events" && bytes.Contains(e.Payload, []byte(marker)) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected send to record an entry in the telemetry log")
	}
}
