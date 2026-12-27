package messaging

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"typhon/internal/account"
)

func (s *Service) newRequest(ctx context.Context, r *session, method, path string, body any) (*http.Request, error) {
	return account.NewJSONRequest(ctx, method, s.base+path, r.token, body)
}

func (s *Service) request(r *session, method, path string, body, out any) error {
	if err := s.sessionError(r); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.ctx, 25*time.Second)
	defer cancel()
	req, err := s.newRequest(ctx, r, method, path, body)
	if err != nil {
		return err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("messaging request: %w", err)
	}
	defer closeResponseBody(resp.Body)
	s.rejected.Observe(resp)
	if !s.valid(r) {
		return errSignedOut
	}
	reply := account.JSONResponse{Limit: 2 << 20, Out: out, RequireBody: true, DecodeError: decodeChatError}
	if err := reply.Read(resp); err != nil {
		if status, ok := errors.AsType[*account.StatusError](err); ok {
			return status
		}
		return fmt.Errorf("decode chat response: %w", err)
	}
	if out != nil && !s.valid(r) {
		return errSignedOut
	}
	return nil
}

type responseFailure struct {
	status int
	code   string
}

func (e *responseFailure) Error() string { return e.code }

func responseError(resp *http.Response) error {
	return decodeChatError(&account.StatusError{Status: resp.StatusCode}, resp.Body)
}

func decodeChatError(reply *account.StatusError, body io.Reader) error {
	status := reply.Status
	if status == http.StatusUnauthorized {
		return errSignedOut
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&envelope) == nil && envelope.Error.Code != "" {
		return &responseFailure{status: status, code: envelope.Error.Code}
	}
	return &responseFailure{status: status, code: fmt.Sprintf("chat_server_error_%d", status)}
}

func (s *Service) loop(r *session) {
	defer s.disconnect(r)
	// Credential changes and consent withdrawal also stop an idle connection;
	// they do not depend on the webview delivering its Stop call.
	done := make(chan struct{})
	watcherDone := make(chan struct{})
	defer func() { close(done); <-watcherDone }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	go func() {
		defer close(watcherDone)
		s.watchSession(r, tick.C, done)
	}()
	delay := time.Second
	for s.valid(r) {
		started := time.Now()
		err := s.stream(r)
		// Only invalid credentials end the session. Edge/WAF 4xx responses can
		// be transient and must not disable the independent POST operations.
		if errors.Is(err, errSignedOut) {
			// The deferred disconnect also reports a token cleared by Observe.
			return
		}
		s.publish(r, Event{Kind: "connection", Connected: false})
		if time.Since(started) > 30*time.Second {
			delay = time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-r.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, 30*time.Second)
	}
}

// watchSession accepts ticks separately so tests can drive an idle credential
// check without relying on the scheduler or waiting for wall-clock time.
func (s *Service) watchSession(r *session, ticks <-chan time.Time, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-r.ctx.Done():
			return
		case <-ticks:
			if !s.valid(r) {
				s.disconnect(r)
				return
			}
		}
	}
}

func (s *Service) stream(r *session) error {
	req, err := s.newRequest(r.ctx, r, http.MethodGet, prefix+"/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer closeResponseBody(resp.Body)
	s.rejected.Observe(resp)
	if resp.StatusCode != http.StatusOK {
		// The stream has no overall deadline. A stalled error body must not
		// block reconnect when the status already determines the retry policy.
		return &account.StatusError{Status: resp.StatusCode}
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return errors.New("chat_invalid_stream")
	}
	s.publish(r, Event{Kind: "connection", Connected: true})
	s.wakeRemote()
	// A black-holed connection must reconnect even if the TCP socket stays open.
	idle := time.AfterFunc(75*time.Second, func() { closeResponseBody(resp.Body) })
	defer idle.Stop()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 256<<10)
	var data strings.Builder
	for scanner.Scan() {
		idle.Reset(75 * time.Second)
		line := scanner.Text()
		if line == "" {
			if data.Len() > 0 {
				var event Event
				if err := json.Unmarshal([]byte(data.String()), &event); err != nil {
					return errors.New("chat_invalid_event")
				}
				switch event.Kind {
				case "sync", "message", "updated", "read", "typing":
					s.publish(r, event)
				case "remote":
					// Not for the chat UI: a Discord command waits for this
					// account's launchers.
					s.wakeRemote()
				}
				data.Reset()
			}
		} else if strings.HasPrefix(line, "data:") {
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			if data.Len() > 256<<10 {
				return errors.New("chat_event_too_large")
			}
		}
	}
	return scanner.Err()
}

func closeResponseBody(body io.Closer) {
	if err := body.Close(); err != nil {
		slog.Debug("close chat response", "error", err)
	}
}
