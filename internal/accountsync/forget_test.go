package accountsync

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"typhon/internal/settings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func startedHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	if err := h.service.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	t.Cleanup(func() {
		if err := h.service.ServiceShutdown(); err != nil {
			t.Fatalf("ServiceShutdown: %v", err)
		}
	})
	return h
}

func seedState(t *testing.T, h *harness) syncState {
	t.Helper()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{Games: []wireGame{}})
	}
	h.server.put = echoPut(http.StatusOK)
	if err := h.service.Sync(context.Background()); err != nil {
		t.Fatalf("seed Sync: %v", err)
	}
	st := h.readState()
	if st.DeviceID == "" {
		t.Fatal("seed produced no device id")
	}
	return st
}

func TestForgetRemoteWipesServerStateAndToggle(t *testing.T) {
	h := startedHarness(t)
	seedState(t, h)

	if err := h.service.ForgetRemote(); err != nil {
		t.Fatalf("ForgetRemote: %v", err)
	}

	if h.server.delCalls != 1 {
		t.Fatalf("expected exactly one DELETE, got %d", h.server.delCalls)
	}
	after := h.readState()
	if after.DeviceID != "" || after.SettingsRevision != 0 || len(after.Games) != 0 {
		t.Fatalf("state survived the wipe: %+v", after)
	}
	if h.settings.value.AccountSync {
		t.Error("синхронизация осталась включённой после удаления данных: следующий цикл зальёт всё обратно")
	}
}

func TestForgetRemoteKeepsStateWhenServerFails(t *testing.T) {
	h := startedHarness(t)
	before := seedState(t, h)
	h.server.del = func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) }

	err := h.service.ForgetRemote()
	if err == nil {
		t.Fatal("expected an error when the server refuses to delete")
	}
	var serverErr *ServerError
	if !errors.As(err, &serverErr) {
		t.Fatalf("expected a server error, got %v", err)
	}

	after := h.readState()
	if !stateEqual(before, after) {
		t.Errorf("состояние изменилось при неудачном удалении: было %+v, стало %+v", before, after)
	}
	if !h.settings.value.AccountSync {
		t.Error("синхронизация выключена, хотя данные на сервере остались")
	}
}

func TestForgetRemoteBeforeStartup(t *testing.T) {
	h := newHarness(t)
	if err := h.service.ForgetRemote(); !errors.Is(err, errNotStarted) {
		t.Fatalf("expected errNotStarted, got %v", err)
	}
	if h.server.delCalls != 0 {
		t.Fatalf("expected no DELETE before startup, got %d", h.server.delCalls)
	}
}

func TestForgetRemoteDoesNotDeleteIfDisableFails(t *testing.T) {
	h := startedHarness(t)
	before := seedState(t, h)
	diskFull := errors.New("disk full")
	h.settings.mu.Lock()
	h.settings.saveErr = diskFull
	h.settings.mu.Unlock()
	if err := h.service.ForgetRemote(); !errors.Is(err, diskFull) {
		t.Fatalf("forget: %v", err)
	}
	if h.server.delCalls != 0 || !stateEqual(h.readState(), before) {
		t.Fatal("deleted data before persisting opt-out")
	}
	h.settings.mu.Lock()
	h.settings.saveErr = nil
	h.settings.mu.Unlock()
	if err := h.service.ForgetRemote(); err != nil {
		t.Fatal(err)
	}
	if h.server.delCalls != 1 || h.settings.Get().AccountSync {
		t.Fatal("retry did not disable and delete exactly once")
	}
}

func TestForgetRemoteStopsReuploadAfterLostReply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	open := func() liveSettings {
		t.Helper()
		svc, err := settings.NewServiceAt(path)
		if err != nil {
			t.Fatal(err)
		}
		return liveSettings{svc}
	}
	live := open()
	if _, err := live.Update(func(s *settings.Settings) error { s.AccountSync = true; return nil }); err != nil {
		t.Fatal(err)
	}
	h := startedHarnessWith(t, live)
	before := seedState(t, h)
	h.server.del = func(w http.ResponseWriter) {
		if live.Get().AccountSync {
			t.Error("uploads still enabled when the server received DELETE")
		}
		panic(http.ErrAbortHandler)
	}
	var netErr *NetworkError
	if err := h.service.ForgetRemote(); !errors.As(err, &netErr) {
		t.Fatalf("expected transport failure, got %v", err)
	}
	if !stateEqual(before, h.readState()) {
		t.Fatal("reset state without acknowledgement")
	}
	if open().Get().AccountSync {
		t.Fatal("uncertain deletion will be undone after a restart")
	}
	h.server.mu.Lock()
	h.server.del = nil
	h.server.mu.Unlock()
	if err := h.service.ForgetRemote(); err != nil {
		t.Fatal(err)
	}
	if h.readState().DeviceID != "" {
		t.Fatal("acknowledged retry didn't reset sync state")
	}
}

func TestForgetRemoteKeepsSyncOffOnResetFailure(t *testing.T) {
	h := startedHarness(t)
	seedState(t, h)
	h.service.store.dir = ""
	if err := h.service.ForgetRemote(); err == nil {
		t.Fatal("reset succeeded on missing state path")
	}
	before := h.server.getCalls
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.server.getCalls != before || h.settings.Get().AccountSync {
		t.Fatal("next poll attempted to put deleted data back")
	}
}

func TestForgetRemoteKeepsUploadsOffAfterGatewayFailure(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h := startedHarness(t)
			before := seedState(t, h)
			h.server.del = func(w http.ResponseWriter) { w.WriteHeader(status) }
			var gateway *ServerError
			if err := h.service.ForgetRemote(); !errors.As(err, &gateway) || gateway.Status != status {
				t.Fatalf("DELETE error = %v", err)
			}
			h.catalog.link("game-42", "42")
			h.library.setLocal("game-42", 60)
			gets, puts := h.server.getCalls, h.server.putCalls
			if err := h.service.Sync(t.Context()); err != nil {
				t.Fatal(err)
			}
			if h.settings.Get().AccountSync || h.server.getCalls != gets || h.server.putCalls != puts {
				t.Fatalf("after DELETE: sync=%v, GETs=%d, PUTs=%d", h.settings.Get().AccountSync, h.server.getCalls-gets, h.server.putCalls-puts)
			}
			if !stateEqual(before, h.readState()) {
				t.Fatal("cleared the ledger before confirmation")
			}
			h.server.mu.Lock()
			h.server.del = nil
			h.server.mu.Unlock()
			if err := h.service.ForgetRemote(); err != nil {
				t.Fatal(err)
			}
			if h.readState().DeviceID != "" || h.settings.Get().AccountSync {
				t.Fatal("retry left the old ledger or enabled uploads")
			}
		})
	}
}
