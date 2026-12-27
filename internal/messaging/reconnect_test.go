package messaging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"typhon/internal/account"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestStreamStopsOnPermanentHTTPFailure(t *testing.T) {
	const status = http.StatusUnauthorized
	for _, clearCredential := range []bool{false, true} {
		t.Run(fmt.Sprintf("%d/clearCredential=%t", status, clearCredential), func(t *testing.T) {
			var requests, rejected atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/me" {
					if _, err := fmt.Fprint(w, `{"id":"a"}`); err != nil {
						t.Errorf("write chat response: %v", err)
					}
					return
				}
				requests.Add(1)
				w.WriteHeader(status)
				if _, err := fmt.Fprint(w, `{"error":{"code":"chat_disabled"}}`); err != nil {
					t.Errorf("write chat response: %v", err)
				}
			}))
			defer server.Close()
			s, err := NewService(server.URL, account.SessionAccess{
				Token: func() (string, error) {
					// The account service clears the credential inside Rejected.
					if clearCredential && rejected.Load() > 0 {
						return "", nil
					}
					return "token", nil
				},
				Rejected: func(token string) {
					if token == "token" {
						rejected.Add(1)
					}
				},
			}, func() bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := s.ServiceShutdown(); err != nil {
					t.Errorf("shutdown chat service: %v", err)
				}
			}()
			events := make(chan Event, 32)
			s.emit = func(e Event) { events <- e }
			if err = s.Start(); err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			ctx := s.run.ctx
			s.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("permanent failure kept retrying")
			}
			s.wg.Wait()
			if rejected.Load() != 1 {
				t.Fatalf("rejected sessions = %d, want one", rejected.Load())
			}
			if requests.Load() != 1 {
				t.Fatalf("requests = %d", requests.Load())
			}
			if len(events) != 1 {
				t.Fatalf("got %d events after rejection, want one disconnect", len(events))
			}
			if e := <-events; e.Kind != "connection" || e.Connected || e.OwnerID != "a" {
				t.Fatalf("missing disconnected status: %+v", e)
			}
		})
	}
}

func TestStreamReconnectsAfterTransientHTTPFailure(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					w.WriteHeader(http.StatusCreated)
					if _, err := fmt.Fprint(w, `{"id":"1","clientId":"client","text":"while reconnecting"}`); err != nil {
						t.Errorf("write chat response: %v", err)
					}
					return
				}
				if r.URL.Path == "/v1/me" {
					if _, err := fmt.Fprint(w, `{"id":"a"}`); err != nil {
						t.Errorf("write chat response: %v", err)
					}
					return
				}
				if requests.Add(1) == 1 {
					w.WriteHeader(status)
					if status == http.StatusServiceUnavailable {
						// An intermediary may stall after sending the status line.
						if err := http.NewResponseController(w).Flush(); err != nil {
							t.Errorf("flush failure status: %v", err)
							return
						}
						<-r.Context().Done()
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if _, err := fmt.Fprint(w, "data: {\"kind\":\"sync\"}\n\n"); err != nil {
					t.Errorf("write chat response: %v", err)
				}
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Errorf("flush chat stream: %v", err)
					return
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			s, err := NewService(server.URL, account.SessionAccess{Token: func() (string, error) { return "token", nil }}, func() bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := s.ServiceShutdown(); err != nil {
					t.Errorf("shutdown chat service: %v", err)
				}
			}()
			events := make(chan Event, 32)
			s.emit = func(e Event) { events <- e }
			if err = s.Start(); err != nil {
				t.Fatal(err)
			}
			if e := awaitKind(t, events, "connection"); e.Connected {
				t.Fatal("initial failure did not disconnect")
			}
			if m, err := s.Send("peer", "client", "while reconnecting", nil); err != nil || m.ID != "1" {
				t.Fatalf("sending during stream retry: %+v, %v", m, err)
			}
			awaitKind(t, events, "sync")
			if requests.Load() != 2 {
				t.Fatalf("requests = %d", requests.Load())
			}
		})
	}
}

func TestSendPreservesRetryAfter(t *testing.T) {
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "37")
		w.WriteHeader(http.StatusTooManyRequests)
		if _, err := io.WriteString(w, `{"error":{"code":"chat_rate_limited"}}`); err != nil {
			t.Error(err)
		}
	})
	_, err := h.svc.Send("peer", "client", "hello", nil)
	var status *account.StatusError
	var failure *responseFailure
	if !errors.As(err, &status) || status.Status != http.StatusTooManyRequests || status.RetryAfter != 37*time.Second || !errors.As(err, &failure) || failure.code != "chat_rate_limited" {
		t.Fatalf("lost chat cooldown or code: %v", err)
	}
}

func TestResponseErrorPreservesCodeAndStatus(t *testing.T) {
	for _, body := range []string{`{"error":{"code":"chat_disabled"}}`, "not JSON"} {
		err := responseError(&http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(body))})
		want := "chat_server_error_403"
		if strings.HasPrefix(body, "{") {
			want = "chat_disabled"
		}
		var failure *responseFailure
		if err.Error() != want || !errors.As(err, &failure) || failure.status != http.StatusForbidden {
			t.Fatalf("response error = %v", err)
		}
	}
}

// A "remote" event wakes Discord remote control instead of reaching the chat
// UI, and so does every connect, which covers a command sent while the stream
// was down.
func TestRemoteEventsWakeRemoteControlOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me" {
			if _, err := fmt.Fprint(w, `{"id":"a"}`); err != nil {
				t.Errorf("write identity: %v", err)
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if _, err := fmt.Fprint(w, "data: {\"kind\":\"remote\",\"peerId\":\"a\"}\n\ndata: {\"kind\":\"sync\"}\n\n"); err != nil {
			t.Errorf("write chat stream: %v", err)
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("flush chat stream: %v", err)
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	s, err := NewService(server.URL, account.SessionAccess{Token: func() (string, error) { return "token", nil }}, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("shutdown chat service: %v", err)
		}
	}()
	var wakes atomic.Int32
	s.SetRemoteWake(func() { wakes.Add(1) })
	events := make(chan Event, 32)
	s.emit = func(e Event) { events <- e }
	if err = s.Start(); err != nil {
		t.Fatal(err)
	}
	awaitKind(t, events, "sync")
	if n := wakes.Load(); n != 2 {
		t.Fatalf("wakes = %d, want one for the connect and one for the event", n)
	}
	for len(events) > 0 {
		if e := <-events; e.Kind == "remote" {
			t.Fatal("a remote event reached the chat UI")
		}
	}
}
