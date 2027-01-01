package accountsync

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"typhon/internal/settings"
)

func setSyncEnabled(t *testing.T, h *harness, enabled bool) {
	t.Helper()
	if _, err := h.settings.Update(func(next *settings.Settings) error {
		next.AccountSync = enabled
		return nil
	}); err != nil {
		t.Error(err)
	}
}

type disablingLibrary struct {
	*fakeLibrary
	disable func()
}

func (l disablingLibrary) Remove(id string) error {
	err := l.fakeLibrary.Remove(id)
	l.disable()
	return err
}

func TestOptOutStopsRemainingRemovalsAndRetainsFirstAcknowledgement(t *testing.T) {
	h := newHarness(t)
	for _, id := range []string{"1", "2"} {
		h.catalog.link("game-"+id, id)
		h.library.setLocal("game-"+id, 10)
	}
	serveCard(h)
	h.server.put = echoPut(http.StatusOK)
	putsAfterSync(t, h)
	h.service.library = disablingLibrary{h.library, func() { setSyncEnabled(t, h, false) }}
	at := time.Now().UTC().Add(-time.Hour)
	serveCard(h, wireGame{IGDBID: 1, Removed: true, RemovedAt: &at}, wireGame{IGDBID: 2, Removed: true, RemovedAt: &at})
	if err := h.service.Sync(t.Context()); !errors.Is(err, context.Canceled) || h.library.playtimeOf("game-2") != 10 || h.library.gameOf("game-1").CanonicalGameID != "" {
		t.Fatalf("opt-out after first removal: err=%v removed=%v", err, h.library.removeCalls)
	}

	h.reopen()
	setSyncEnabled(t, h, true)
	serveCard(h, wireGame{IGDBID: 1, PlaytimeSeconds: 20}, wireGame{IGDBID: 2, PlaytimeSeconds: 10})
	putsAfterSync(t, h)
	if h.library.playtimeOf("game-1") != 20 {
		t.Fatal("interrupted removal was echoed back as a new deletion after restart")
	}
}

type disablingCatalog struct {
	*fakeCatalog
	disable func()
}

func (c disablingCatalog) EnsureByIGDB(id, title string) (string, error) {
	canonical, err := c.fakeCatalog.EnsureByIGDB(id, title)
	c.disable()
	return canonical, err
}

func TestOptOutDuringCatalogWriteStopsLibraryRestore(t *testing.T) {
	h := newHarness(t)
	h.service.catalog = disablingCatalog{h.catalog, func() { setSyncEnabled(t, h, false) }}
	serveCard(h, wireGame{IGDBID: 1, PlaytimeSeconds: 30})
	if err := h.service.Sync(t.Context()); !errors.Is(err, context.Canceled) || len(h.library.addCalls) != 0 || h.server.putCalls != 0 {
		t.Fatalf("opt-out while preparing game: err=%v additions=%v pushes=%d", err, h.library.addCalls, h.server.putCalls)
	}
}

func TestOptOutDuringFinalUploadLeavesLibraryUntouched(t *testing.T) {
	h, games := idleHarness(t)
	(*games)[0].PlaytimeSeconds = 200
	h.library.setLocal("game-42", 120)
	h.server.put = func(w http.ResponseWriter, req putRequest) {
		setSyncEnabled(t, h, false)
		echoPut(http.StatusOK)(w, req)
	}
	if err := h.service.Sync(t.Context()); !errors.Is(err, context.Canceled) || h.library.playtimeOf("game-42") != 120 {
		t.Fatalf("opt-out during PUT: err=%v playtime=%d", err, h.library.playtimeOf("game-42"))
	}
	h.reopen()
	setSyncEnabled(t, h, true)
	h.server.put = echoPut(http.StatusOK)
	h.library.setLocal("game-42", 140)
	putsAfterSync(t, h)
	g, ok := pushedFor(h.server.putBodies[len(h.server.putBodies)-1], 42)
	if !ok || g.PlaytimeSeconds != 140 || h.library.playtimeOf("game-42") != 200 {
		t.Fatalf("retry lost device time: upload=%+v local=%d", g, h.library.playtimeOf("game-42"))
	}
}
