package remote

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"typhon/internal/account"
)

func TestWakeDropsCommandsFromThePreviousSession(t *testing.T) {
	var second atomic.Bool
	var answers atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			answers.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get("Authorization") == "Bearer first" {
			second.Store(true)
		}
		if _, err := fmt.Fprint(w, `{"commands":[{"id":"c-1","action":"pause","target":"a1"}]}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	api, err := account.NewClient(srv.URL, account.SessionAccess{Token: func() (string, error) {
		if second.Load() {
			return "second", nil
		}
		return "first", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	dl := queue()
	s, err := New(t.Context(), Deps{
		API: api, Downloads: dl, InstallationID: "test-device",
		Enabled: func() bool { return true }, Running: func() []string { return nil },
		Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Wake()
	s.Wait()
	if !second.Load() || len(dl.calls) != 0 || answers.Load() != 0 {
		t.Fatalf("old command after account switch: calls %v, answers %d", dl.calls, answers.Load())
	}
	s.Wake()
	s.Wait()
	if len(dl.calls) != 1 || dl.calls[0] != "pause:a1" || answers.Load() != 1 {
		t.Fatalf("new session: calls %v, answers %d", dl.calls, answers.Load())
	}
}

func TestRemoteAddDropsPendingMetadataAfterAccountSwitch(t *testing.T) {
	e := newAddEnv(t)
	var second atomic.Bool
	api, err := account.NewClient("https://example.test", account.SessionAccess{Token: func() (string, error) {
		if second.Load() {
			return "second", nil
		}
		return "first", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.d.API = api
	e.starter.gate = make(chan struct{})
	if a := e.svc.Run(account.RemoteCommand{Action: actionAdd, Target: "rel-1"}); a.Status != "done" {
		t.Fatalf("add %+v", a)
	}
	second.Store(true)
	close(e.starter.gate)
	e.svc.Wait()
	if len(e.starter.started) != 0 || len(e.starter.discarded) != 1 || len(e.messages()) != 0 {
		t.Fatalf("started %v, discarded %v, messages %v", e.starter.started, e.starter.discarded, e.messages())
	}
}

func TestRemoteAnswerAndNotificationStayWithTheFetchingAccount(t *testing.T) {
	var posted atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posted.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	token := "first"
	api, err := account.NewClient(srv.URL, account.SessionAccess{Token: func() (string, error) { return token, nil }})
	if err != nil {
		t.Fatal(err)
	}
	session := api.RemoteSession()
	token = "second"
	if err := api.FinishRemoteCommand(session.Bind(t.Context()), "test-device", "c-1", account.RemoteAnswer{Status: "done"}); err == nil {
		t.Error("accepted a stale answer")
	}
	n, err := NewNotifier(t.Context(), NotifierDeps{API: api, InstallationID: "test-device", Enabled: func() bool { return true }, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	n.SendFor(session, KindAddStarted, "Title", "")
	n.Wait()
	if posted.Load() != 0 {
		t.Fatal("sent old activity under the replacement account")
	}
	n.Send(KindDownloadCompleted, "New", "")
	n.Wait()
	if posted.Load() != 1 {
		t.Fatal("discarded the new account's own notification")
	}
}
