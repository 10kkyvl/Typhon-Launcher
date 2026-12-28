package accountsync

import (
	"errors"
	"net/http"
	"os"
	"testing"

	"typhon/internal/settings"
)

func losePutReply(t *testing.T, h *harness) putRequest {
	t.Helper()
	accepted := make(chan putRequest, 1)
	h.server.mu.Lock()
	h.server.put = func(_ http.ResponseWriter, req putRequest) {
		accepted <- req
		panic(http.ErrAbortHandler)
	}
	h.server.mu.Unlock()
	var network *NetworkError
	if err := h.service.Sync(t.Context()); !errors.As(err, &network) {
		t.Fatalf("lost PUT reply: %v", err)
	}
	h.server.mu.Lock()
	h.server.put = echoPut(http.StatusOK)
	h.server.mu.Unlock()
	select {
	case req := <-accepted:
		return req
	default:
		t.Fatal("PUT did not reach the server")
		return putRequest{}
	}
}

func TestSyncLostFirstReplyKeepsDeviceAndNewPlaytime(t *testing.T) {
	h := newHarness(t)
	h.catalog.link("game-42", "42")
	h.library.setLocal("game-42", 100)
	serveCard(h, wireGame{IGDBID: 42, PlaytimeSeconds: 60})
	accepted := losePutReply(t, h)
	if g, ok := pushedFor(accepted, 42); !ok || g.PlaytimeSeconds != 40 {
		t.Fatalf("initial upload = %+v", g)
	}

	// The other device played 80s while this one played another 20s.
	h.reopen()
	h.library.setLocal("game-42", 120)
	serveCard(h, wireGame{IGDBID: 42, PlaytimeSeconds: 180})
	putsAfterSync(t, h)
	retry := h.server.putBodies[len(h.server.putBodies)-1]
	g, ok := pushedFor(retry, 42)
	if retry.DeviceID != accepted.DeviceID || !ok || g.PlaytimeSeconds != 60 {
		t.Fatalf("same device=%v, retried %ds, want 40+20s", retry.DeviceID == accepted.DeviceID, g.PlaytimeSeconds)
	}
}

func TestSyncLostFirstReplyAtGateway(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h := newHarness(t)
			h.catalog.link("game-42", "42")
			h.library.setLocal("game-42", 100)
			serveCard(h)
			h.server.put = func(w http.ResponseWriter, _ putRequest) { w.WriteHeader(status) }
			var failure *ServerError
			if err := h.service.Sync(t.Context()); !errors.As(err, &failure) || failure.Status != status {
				t.Fatalf("gateway error = %v", err)
			}
			first := h.server.putBodies[0]
			h.reopen()
			h.server.put = echoPut(http.StatusOK)
			serveCard(h, wireGame{IGDBID: 42, PlaytimeSeconds: 100})
			if n := putsAfterSync(t, h); n != 1 {
				t.Fatalf("retry sent %d PUTs, want one", n)
			}
			retry := h.server.putBodies[len(h.server.putBodies)-1]
			g, ok := pushedFor(retry, 42)
			if retry.DeviceID != first.DeviceID || !ok || g.PlaytimeSeconds != 100 {
				t.Fatalf("same device=%v, retried %ds", retry.DeviceID == first.DeviceID, g.PlaytimeSeconds)
			}
		})
	}
}

func TestSyncLostReplyProtectionRequiresDurableDevice(t *testing.T) {
	h := newHarness(t)
	h.service.SetAccountID(func(string) string { return "qa" })
	path := (&store{dir: h.dir, owner: "qa"}).path()
	h.catalog.link("game-42", "42")
	h.library.setLocal("game-42", 100)
	h.server.get = func(w http.ResponseWriter) {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Error(err)
		}
		writeJSON(w, http.StatusOK, snapshotBody{})
	}
	h.server.put = echoPut(http.StatusOK)
	if err := h.service.Sync(t.Context()); err == nil || h.server.putCalls != 0 {
		t.Fatalf("sent an unrecoverable PUT: %d calls, err=%v", h.server.putCalls, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	serveCard(h, wireGame{IGDBID: 42, PlaytimeSeconds: 110})
	putsAfterSync(t, h)
	if g, ok := pushedFor(h.server.putBodies[0], 42); !ok || g.PlaytimeSeconds != 0 {
		t.Fatalf("failed save left counters in memory: %+v", g)
	}
}

func TestSyncLostReplyRespectsLaterRemoteRevert(t *testing.T) {
	h, games := idleHarness(t)
	base := h.settings.Get()
	if _, err := h.settings.Update(func(s *settings.Settings) error {
		s.MinimizeToTray = !base.MinimizeToTray
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	losePutReply(t, h)
	h.reopen()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 3, Settings: settings.PortableOf(base), Games: *games})
	}
	if n := putsAfterSync(t, h); n != 0 || h.settings.Get().MinimizeToTray != base.MinimizeToTray {
		t.Fatal("replayed an older setting over another device's revert")
	}
}

func TestSyncLostSettingsReplyKeepsNewerLocalEdit(t *testing.T) {
	h, games := idleHarness(t)
	edit := func(theme string) {
		t.Helper()
		if _, err := h.settings.Update(func(s *settings.Settings) error {
			s.Theme = theme
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	edit("light")
	accepted := losePutReply(t, h)
	if accepted.Settings == nil || accepted.Settings.Theme == nil || *accepted.Settings.Theme != "light" {
		t.Fatal("missing theme update")
	}
	edit("system")
	h.reopen()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{SettingsRevision: 2, Settings: *accepted.Settings, Games: *games})
	}
	if n := putsAfterSync(t, h); n != 1 || h.settings.Get().Theme != "system" {
		t.Fatalf("own lost reply overwrote later edit: theme=%q, uploads=%d", h.settings.Get().Theme, n)
	}
	sent := h.server.putBodies[len(h.server.putBodies)-1]
	if sent.SettingsRevision != 2 || sent.Settings == nil || sent.Settings.Theme == nil || *sent.Settings.Theme != "system" {
		t.Fatal("new theme was not published against the accepted revision")
	}
}

func TestSyncLostRemovalReplyKeepsLocalReadd(t *testing.T) {
	h, _ := idleHarness(t)
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	accepted := losePutReply(t, h)
	removed, ok := pushedFor(accepted, 42)
	if !ok || !removed.Removed || removed.RemovedAt == nil {
		t.Fatal("missing removal")
	}
	h.reopen()
	h.library.setLocal("game-42", 15)
	h.server.get = func(w http.ResponseWriter) { panic(http.ErrAbortHandler) }
	var network *NetworkError
	if err := h.service.Sync(t.Context()); !errors.As(err, &network) {
		t.Fatalf("offline GET: %v", err)
	}
	h.reopen()
	removed.PlaytimeSeconds = 180
	serveCard(h, removed)
	putsAfterSync(t, h)
	got, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || got.Removed || got.RemovedAt == nil || !got.RemovedAt.After(*removed.RemovedAt) || got.PlaytimeSeconds != 115 || h.library.gameOf("game-42").CanonicalGameID == "" {
		t.Fatalf("lost restore after retry: present=%v, upload=%+v", h.library.gameOf("game-42").CanonicalGameID != "", got)
	}
}

func TestSyncLostReplyForNewGameRespectsLocalRemoval(t *testing.T) {
	h, games := idleHarness(t)
	h.catalog.link("game-7", "7")
	h.library.setLocal("game-7", 15)
	added, ok := pushedFor(losePutReply(t, h), 7)
	if !ok || added.PlaytimeSeconds != 15 {
		t.Fatalf("new game upload = %+v", added)
	}

	*games = append(*games, added)
	h.reopen()
	if err := h.library.Remove("game-7"); err != nil {
		t.Fatal(err)
	}
	putsAfterSync(t, h)
	g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 7)
	if !ok || !g.Removed || g.RemovedAt == nil || h.library.gameOf("game-7").CanonicalGameID != "" {
		t.Fatalf("lost reply resurrected a game removed locally: %+v", g)
	}
}

func TestSyncRepeatedLostRepliesKeepPlaytimeThroughReadd(t *testing.T) {
	h, games := idleHarness(t)
	h.library.setLocal("game-42", 120)
	first := losePutReply(t, h)
	h.reopen()
	// The first upload landed and another device played 80s.
	(*games)[0].PlaytimeSeconds = 200
	h.library.setLocal("game-42", 135)
	second := losePutReply(t, h)
	if g, ok := pushedFor(second, 42); !ok || g.PlaytimeSeconds != 135 || second.DeviceID != first.DeviceID {
		t.Fatalf("second upload = %+v, want 135s on the same device", g)
	}
	h.reopen()
	(*games)[0].PlaytimeSeconds = 215
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	putsAfterSync(t, h)
	g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || !g.Removed || g.RemovedAt == nil {
		t.Fatalf("missing removal: %+v", g)
	}

	h.reopen()
	(*games)[0].Removed, (*games)[0].RemovedAt = true, g.RemovedAt
	h.library.setLocal("game-42", 15)
	putsAfterSync(t, h)
	req := h.server.putBodies[len(h.server.putBodies)-1]
	got, ok := pushedFor(req, 42)
	if !ok || got.Removed || got.PlaytimeSeconds != 150 || req.DeviceID != first.DeviceID {
		t.Fatalf("re-add = %+v, want 135+15s from this device", got)
	}
}

func TestSyncLostRestoreReplyRespectsSecondLocalRemoval(t *testing.T) {
	h, games := idleHarness(t)
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	putsAfterSync(t, h)
	removed, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || !removed.Removed || removed.RemovedAt == nil {
		t.Fatalf("missing first removal: %+v", removed)
	}
	(*games)[0].Removed, (*games)[0].RemovedAt = true, removed.RemovedAt
	h.library.setLocal("game-42", 0)
	restored, ok := pushedFor(losePutReply(t, h), 42)
	if !ok || restored.Removed || restored.RemovedAt == nil {
		t.Fatalf("missing restore: %+v", restored)
	}
	h.reopen()
	(*games)[0].Removed, (*games)[0].RemovedAt = false, nil
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	putsAfterSync(t, h)
	g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || !g.Removed || g.RemovedAt == nil || h.library.gameOf("game-42").CanonicalGameID != "" {
		t.Fatalf("lost restore reply erased second removal: %+v", g)
	}
	(*games)[0].Removed, (*games)[0].RemovedAt = true, g.RemovedAt
	h.reopen()
	if n := putsAfterSync(t, h); n != 0 {
		t.Fatal("acknowledged removal did not settle")
	}
}

func TestSyncFirstSettingsConflictKeepsInitialDeviceTime(t *testing.T) {
	h := newHarness(t)
	h.catalog.link("game-42", "42")
	h.library.setLocal("game-42", 100)
	other := h.settings.Get()
	other.MinimizeToTray = !other.MinimizeToTray
	h.server.get = func(w http.ResponseWriter) {
		if h.server.putCalls == 0 {
			writeJSON(w, http.StatusOK, snapshotBody{})
			return
		}
		writeJSON(w, http.StatusOK, snapshotBody{
			SettingsRevision: 1, Settings: settings.PortableOf(other),
			Games: []wireGame{{IGDBID: 42, PlaytimeSeconds: 180}},
		})
	}
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		if req.SettingsRevision == 0 {
			writeSyncError(w, http.StatusConflict, "sync_conflict", "settingsRevision")
			return
		}
		echoPut(http.StatusOK)(w, req)
	}
	if n := putsAfterSync(t, h); n != 2 {
		t.Fatalf("conflict made %d uploads, want 2", n)
	}
	for _, req := range h.server.putBodies {
		if g, ok := pushedFor(req, 42); !ok || g.PlaytimeSeconds != 100 {
			t.Fatalf("device time at revision %d = %ds, want 100s", req.SettingsRevision, g.PlaytimeSeconds)
		}
	}
	if h.settings.Get().MinimizeToTray != other.MinimizeToTray {
		t.Fatal("lost the independent remote setting")
	}
}
