package accountsync

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"

	"typhon/internal/settings"
)

func TestSyncMergesIndependentSettingsAfterConflictAndRestart(t *testing.T) {
	h, games := idleHarness(t)
	h.reopen()
	base := h.settings.Get()
	remote := base
	remote.Theme = "light"
	remote.MinimizeToTray = !base.MinimizeToTray
	if _, err := h.settings.Update(func(s *settings.Settings) error {
		s.Theme = "system"
		s.AnimationsEnabled = !base.AnimationsEnabled
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	changed := false
	h.server.get = func(w http.ResponseWriter) {
		if !changed {
			writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 1, Settings: settings.PortableOf(base), Games: *games})
			return
		}
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 2, Settings: settings.PortableOf(remote), Games: *games})
	}
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		if req.SettingsRevision == 1 {
			changed = true
			writeSyncError(w, http.StatusConflict, "sync_conflict", "settingsRevision")
			return
		}
		echoPut(http.StatusOK)(w, req)
	}
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := h.settings.Get()
	if got.Theme != remote.Theme || got.MinimizeToTray != remote.MinimizeToTray || got.AnimationsEnabled == base.AnimationsEnabled {
		t.Fatalf("lost edits after conflict: theme=%q tray=%v animations=%v", got.Theme, got.MinimizeToTray, got.AnimationsEnabled)
	}
	last := h.server.putBodies[len(h.server.putBodies)-1]
	if last.SettingsRevision != 2 || last.Settings == nil || last.Settings.AnimationsEnabled == nil || *last.Settings.AnimationsEnabled != got.AnimationsEnabled {
		t.Fatal("merged settings did not reach the server")
	}
}

func TestSyncIgnoresUnappliedRevisionFromGameChunk(t *testing.T) {
	h := newHarness(t)
	for i := 1; i <= maxGamesPerRequest+1; i++ {
		id := strconv.Itoa(i)
		h.catalog.link("game-"+id, id)
		h.library.setLocal("game-"+id, 1)
	}
	h.server.get = func(w http.ResponseWriter) { writeJSON(w, http.StatusOK, snapshotBody{}) }
	other := h.settings.Get()
	other.MinimizeToTray = !other.MinimizeToTray
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		reply := snapshotBody{SettingsRevision: 2, Settings: settings.PortableOf(other)}
		if req.Settings != nil {
			reply.SettingsRevision = 1
			reply.Settings = *req.Settings
		}
		writeJSON(w, http.StatusOK, reply)
	}
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.reopen()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 2, Settings: settings.PortableOf(other)})
	}
	h.server.put = echoPut(http.StatusOK)
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.settings.Get().MinimizeToTray != other.MinimizeToTray {
		t.Fatal("a game-only response acknowledged unseen settings and replaced the newer edit")
	}
}

func TestSyncGameChangeDoesNotRewriteUnchangedSettings(t *testing.T) {
	h, _ := idleHarness(t)
	h.library.setLocal("game-42", 135)
	if n := putsAfterSync(t, h); n != 1 {
		t.Fatalf("got %d game updates, want one", n)
	}
	if h.server.putBodies[len(h.server.putBodies)-1].Settings != nil {
		t.Fatal("game-only push needlessly advances the settings revision")
	}
}

func TestSyncKeepsRemoteRevertAfterFailedPush(t *testing.T) {
	h, games := idleHarness(t)
	base := h.settings.Get()
	remote := base
	remote.MinimizeToTray = !base.MinimizeToTray
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 2, Settings: settings.PortableOf(remote), Games: *games})
	}
	h.library.setLocal("game-42", 110)
	h.server.put = func(w http.ResponseWriter, _ putRequest) { w.WriteHeader(http.StatusServiceUnavailable) }
	if err := h.service.Sync(t.Context()); err == nil {
		t.Fatal("failed push reported success")
	}
	h.reopen()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 3, Settings: settings.PortableOf(base), Games: *games})
	}
	h.server.put = echoPut(http.StatusOK)
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.settings.Get().MinimizeToTray != base.MinimizeToTray {
		t.Fatal("retry published a previously downloaded setting over its remote revert")
	}
}

func TestSyncKeepsRemoteRevertAfterSecondBatchFails(t *testing.T) {
	h, games := idleHarness(t)
	base := h.settings.Get()
	for i := 1000; i < 1000+maxGamesPerRequest; i++ {
		id := strconv.Itoa(i)
		h.catalog.link("game-"+id, id)
		h.library.setLocal("game-"+id, 2)
	}
	if _, err := h.settings.Update(func(s *settings.Settings) error {
		s.MinimizeToTray = !base.MinimizeToTray
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		if req.Settings != nil {
			writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 2, Settings: *req.Settings})
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	if err := h.service.Sync(t.Context()); err == nil || h.server.putCalls != 3 {
		t.Fatalf("expected second batch failure, got %v in %d total requests", err, h.server.putCalls)
	}
	h.reopen()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 3, Settings: settings.PortableOf(base), Games: *games})
	}
	h.server.put = echoPut(http.StatusOK)
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.settings.Get().MinimizeToTray != base.MinimizeToTray {
		t.Fatal("retried a committed setting over a newer remote revert")
	}
}

func TestSyncStopsWhenDisabledDuringFetch(t *testing.T) {
	h, games := idleHarness(t)
	base := h.settings.Get()
	remote := base
	remote.MinimizeToTray = !base.MinimizeToTray
	h.library.setLocal("game-42", 130)
	h.server.get = func(w http.ResponseWriter) {
		if _, err := h.settings.Update(func(s *settings.Settings) error {
			s.AccountSync = false
			return nil
		}); err != nil {
			t.Error(err)
		}
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 2, Settings: settings.PortableOf(remote), Games: *games})
	}
	before := h.server.putCalls
	err := h.service.Sync(t.Context())
	if !errors.Is(err, context.Canceled) || h.server.putCalls != before || h.settings.Get().MinimizeToTray != base.MinimizeToTray {
		t.Fatalf("after opt-out: err=%v additional uploads=%d remote applied=%v", err, h.server.putCalls-before, h.settings.Get().MinimizeToTray != base.MinimizeToTray)
	}
}

func TestSyncStopsBetweenBatchesWhenDisabled(t *testing.T) {
	h := newHarness(t)
	for i := 1; i <= maxGamesPerRequest+1; i++ {
		id := strconv.Itoa(i)
		h.catalog.link("game-"+id, id)
		h.library.setLocal("game-"+id, 1)
	}
	h.server.get = func(w http.ResponseWriter) { writeJSON(w, http.StatusOK, snapshotBody{}) }
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		if _, err := h.settings.Update(func(s *settings.Settings) error { s.AccountSync = false; return nil }); err != nil {
			t.Error(err)
		}
		echoPut(http.StatusOK)(w, req)
	}
	if err := h.service.Sync(t.Context()); !errors.Is(err, context.Canceled) || h.server.putCalls != 1 {
		t.Fatalf("opt-out during first PUT: err=%v uploads=%d", err, h.server.putCalls)
	}
	accepted := h.server.putBodies[0].DeviceID
	h.reopen()
	h.server.put = echoPut(http.StatusOK)
	if _, err := h.settings.Update(func(s *settings.Settings) error { s.AccountSync = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(h.server.putBodies) != 3 || h.server.putBodies[1].DeviceID != accepted {
		t.Fatal("lost the registered device on resume")
	}
}
