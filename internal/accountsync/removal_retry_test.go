package accountsync

import (
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func serveCard(h *harness, games ...wireGame) {
	h.server.mu.Lock()
	defer h.server.mu.Unlock()
	h.server.get = func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, snapshotBody{Games: games})
	}
}

func TestSyncDoesNotResurrectASecondRemoval(t *testing.T) {
	h := newHarness(t)
	h.server.put = echoPut(http.StatusOK)
	at := time.Now().UTC().Add(-time.Hour)
	later := at.Add(time.Minute)
	serveCard(h, wireGame{IGDBID: 1, Removed: true, RemovedAt: &at})
	putsAfterSync(t, h)
	serveCard(h, wireGame{IGDBID: 1})
	putsAfterSync(t, h)
	h.reopen()
	serveCard(h, wireGame{IGDBID: 1, Removed: true, RemovedAt: &later})
	putsAfterSync(t, h)
	if h.library.gameOf("game-1").CanonicalGameID != "" {
		t.Fatal("old removal acknowledgement turned a later deletion into a restore")
	}
}

func TestSyncDoesNotDeleteRemoteRestoreAfterFailedPush(t *testing.T) {
	h, _ := idleHarness(t)
	at := time.Now().UTC().Add(-time.Minute)
	serveCard(h, wireGame{IGDBID: 42, Removed: true, RemovedAt: &at})
	h.server.put = func(w http.ResponseWriter, _ putRequest) { w.WriteHeader(http.StatusServiceUnavailable) }
	if err := h.service.Sync(t.Context()); err == nil {
		t.Fatal("failed push reported success")
	}
	h.reopen()
	serveCard(h, wireGame{IGDBID: 42, PlaytimeSeconds: 100})
	h.server.put = echoPut(http.StatusOK)
	putsAfterSync(t, h)
	if h.library.playtimeOf("game-42") != 100 {
		t.Fatal("retry mistook an applied remote removal for a fresh local deletion")
	}
	if g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42); !ok || g.Removed || g.PlaytimeSeconds != 100 {
		t.Fatalf("retry lost the restored device time or removed the game: %+v", g)
	}
}

func TestSyncReaddedGameKeepsOnlyThisDevicesTime(t *testing.T) {
	h, _ := idleHarness(t)
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	putsAfterSync(t, h)
	g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || !g.Removed || g.RemovedAt == nil {
		t.Fatal("missing removal")
	}
	h.reopen()
	h.library.setLocal("game-42", 15)
	stamp := g.RemovedAt.Truncate(time.Microsecond)
	serveCard(h, wireGame{IGDBID: 42, Removed: true, RemovedAt: &stamp, PlaytimeSeconds: 180})
	putsAfterSync(t, h)
	got, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || got.RemovedAt == nil || got.Removed || got.PlaytimeSeconds != 115 {
		t.Fatalf("restore = %+v, want 100s from this device plus 15s since re-adding", got)
	}
}

func TestSyncRetainedInstallationStaysLocalAfterSweep(t *testing.T) {
	h, _ := idleHarness(t)
	h.service.library = retainedInstallationLibrary{h.library}
	at := time.Now().UTC().Add(-time.Hour)
	serveCard(h, wireGame{IGDBID: 42, Removed: true, RemovedAt: &at})
	putsAfterSync(t, h)
	h.reopen()
	serveCard(h)
	putsAfterSync(t, h)
	if _, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42); ok {
		t.Fatal("a retained installation resurrected the cloud entry after tombstone cleanup")
	}
	if h.library.playtimeOf("game-42") != 100 {
		t.Fatal("retained installation was changed locally")
	}
}

func TestSyncRetriesSkippedRestoreWithoutRemovingLocalCard(t *testing.T) {
	h := newHarness(t)
	h.server.put = echoPut(http.StatusOK)
	at := time.Now().UTC().Add(-time.Hour)
	serveCard(h, wireGame{IGDBID: 1, Removed: true, RemovedAt: &at})
	putsAfterSync(t, h)
	h.catalog.link("game-1", "1")
	h.library.setLocal("game-1", 10)
	h.server.put = func(w http.ResponseWriter, _ putRequest) {
		writeJSON(w, http.StatusOK, applyBody{Skipped: []int64{1}})
	}
	putsAfterSync(t, h)
	h.reopen()
	h.server.put = echoPut(http.StatusOK)
	putsAfterSync(t, h)
	got, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 1)
	if !ok || got.RemovedAt == nil || got.Removed || h.library.playtimeOf("game-1") != 10 {
		t.Fatalf("catalog skip lost the local game or its restore intent: %+v", got)
	}
}

func TestSyncRetriesSkippedPlaytimeAfterRestart(t *testing.T) {
	h, _ := idleHarness(t)
	h.library.setLocalGame(Game{CanonicalGameID: "game-42", Owned: true, PlaytimeSeconds: 120})
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		writeJSON(w, http.StatusOK, applyBody{Skipped: []int64{42}})
	}
	putsAfterSync(t, h)
	h.reopen()
	h.server.put = echoPut(http.StatusOK)
	if n := putsAfterSync(t, h); n != 1 {
		t.Fatalf("after the catalog recovered, got %d retries of the skipped 20 seconds", n)
	}
	got, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || got.PlaytimeSeconds != 120 {
		t.Fatalf("retried playtime = %+v, want 120s", got)
	}
	if n := putsAfterSync(t, h); n != 0 {
		t.Fatal("successful retry did not settle")
	}
}

func TestSyncReusesCommittedDeviceAfterLibraryWriteFails(t *testing.T) {
	h := newHarness(t)
	h.catalog.link("game-42", "42")
	h.library.setLocal("game-42", 100)
	serveCard(h)
	h.server.put = echoPut(http.StatusOK)
	diskFull := errors.New("library disk full")
	h.library.applyErr = diskFull
	if err := h.service.Sync(t.Context()); !errors.Is(err, diskFull) {
		t.Fatalf("library failure = %v", err)
	}
	first := h.server.putBodies[0]
	h.library.applyErr = nil
	serveCard(h, wireGame{IGDBID: 42, PlaytimeSeconds: 100})
	h.library.setLocal("game-42", 120)
	putsAfterSync(t, h)
	retry := h.server.putBodies[len(h.server.putBodies)-1]
	g, ok := pushedFor(retry, 42)
	if retry.DeviceID != first.DeviceID || !ok || g.PlaytimeSeconds != 120 {
		t.Fatalf("retry changed device or lost time: same device=%v game=%+v", retry.DeviceID == first.DeviceID, g)
	}
}

func TestSyncCountsPlaytimeAfterFailedRemoteMerge(t *testing.T) {
	h, games := idleHarness(t)
	(*games)[0].PlaytimeSeconds = 180
	diskFull := errors.New("library disk full")
	h.library.applyErr = diskFull
	if err := h.service.Sync(t.Context()); !errors.Is(err, diskFull) {
		t.Fatalf("library failure = %v", err)
	}
	h.library.applyErr = nil
	h.reopen()
	h.library.setLocalGame(Game{CanonicalGameID: "game-42", PlaytimeSeconds: 120, Owned: true})
	if n := putsAfterSync(t, h); n != 1 {
		t.Fatalf("lost the 20 seconds played before the remote merge recovered, pushes=%d", n)
	}
	g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || g.PlaytimeSeconds != 120 {
		t.Fatalf("device time after retry = %+v, want 120s", g)
	}
}

func TestSyncResumesFirstMultiChunkPushWithSameCounters(t *testing.T) {
	h := newHarness(t)
	var remote []wireGame
	for i := 1; i <= maxGamesPerRequest+1; i++ {
		id := strconv.Itoa(i)
		h.catalog.link("game-"+id, id)
		h.library.setLocal("game-"+id, 100)
		remote = append(remote, wireGame{IGDBID: int64(i), PlaytimeSeconds: 60})
	}
	serveCard(h, remote...)
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		if req.Games[0].IGDBID != 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		echoPut(http.StatusOK)(w, req)
	}
	if err := h.service.Sync(t.Context()); err == nil {
		t.Fatal("last chunk failed but sync reported success")
	}
	first := h.server.putBodies[0]
	for i := range maxGamesPerRequest {
		remote[i].PlaytimeSeconds = 100
	}
	h.reopen()
	h.library.setLocal("game-1", 120)
	h.server.put = echoPut(http.StatusOK)
	if n := putsAfterSync(t, h); n != 2 {
		t.Fatalf("retried %d chunks, want 2", n)
	}
	retry := h.server.putBodies[len(h.server.putBodies)-2:]
	for _, req := range retry {
		for _, g := range req.Games {
			want := int64(40)
			if g.IGDBID == 1 {
				want += 20
			}
			if req.DeviceID != first.DeviceID || g.PlaytimeSeconds != want {
				t.Fatalf("game %d retry: same device=%v, sent %d seconds, want %d", g.IGDBID, req.DeviceID == first.DeviceID, g.PlaytimeSeconds, want)
			}
		}
	}
}

func TestSyncReaddsAfterBothDevicesRemovedTheGame(t *testing.T) {
	h, _ := idleHarness(t)
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	older := time.Now().UTC().Add(-time.Minute)
	serveCard(h, wireGame{IGDBID: 42, Removed: true, RemovedAt: &older})
	putsAfterSync(t, h)
	sent, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || !sent.Removed || sent.RemovedAt == nil || !sent.RemovedAt.After(older) {
		t.Fatalf("missing newer removal: %+v", sent)
	}
	serveCard(h, sent)
	h.reopen()
	h.library.setLocal("game-42", 5)
	putsAfterSync(t, h)
	if h.library.gameOf("game-42").CanonicalGameID == "" {
		t.Fatal("the acknowledged removal was mistaken for a new one and erased a manual re-add")
	}
}

func TestSyncAcknowledgesServerTimeWhenClockWasAhead(t *testing.T) {
	h, _ := idleHarness(t)
	if err := h.library.Remove("game-42"); err != nil {
		t.Fatal(err)
	}
	serverTime := time.Now().UTC().Add(-time.Minute)
	accepted := wireGame{IGDBID: 42, Removed: true, RemovedAt: &serverTime}
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		writeJSON(w, http.StatusOK, snapshotBody{Games: []wireGame{accepted}})
	}
	putsAfterSync(t, h)
	h.reopen()
	serveCard(h, accepted)
	h.server.put = echoPut(http.StatusOK)
	h.library.setLocal("game-42", 5)
	putsAfterSync(t, h)
	if h.library.gameOf("game-42").CanonicalGameID == "" {
		t.Fatal("the server-adjusted removal erased the local re-add")
	}
}
