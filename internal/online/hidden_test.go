package online

import (
	"net/http"
	"testing"
	"time"

	"typhon/internal/library"
)

func TestHiddenGameIsNotReported(t *testing.T) {
	resolve := func(id string) string {
		if id == "game-a" {
			return "111"
		}
		return "999"
	}
	h := newHarness(t, staticToken("tok"), http.StatusNoContent, resolve)
	h.start()
	h.awaitSend()
	h.nextRequest()

	h.svc.SessionStarted(library.Game{ID: "secret", CanonicalGameID: "game-secret", Hidden: true})
	h.svc.SessionStarted(library.Game{ID: "a", CanonicalGameID: "game-a"})
	h.awaitSend()
	if p := decodeBody(t, h.nextRequest()); p.GameID != "111" {
		t.Fatalf("gameId = %q, want 111: a hidden game must not be reported", p.GameID)
	}
}

func TestHidePresenceGameIsNotReported(t *testing.T) {
	resolve := func(id string) string {
		if id == "game-a" {
			return "111"
		}
		return "999"
	}
	h := newHarness(t, staticToken("tok"), http.StatusNoContent, resolve)
	h.start()
	h.awaitSend()
	h.nextRequest()

	h.svc.SessionStarted(library.Game{ID: "a", CanonicalGameID: "game-a"})
	h.awaitSend()
	h.nextRequest()
	h.svc.SessionStarted(library.Game{ID: "secret", CanonicalGameID: "game-secret", HidePresence: true})
	h.svc.Kick()
	h.awaitSend()
	if p := decodeBody(t, h.nextRequest()); p.GameID != "111" {
		t.Fatalf("gameId = %q, want 111: a hide-presence game must not be reported", p.GameID)
	}
}

func TestHidingRunningGameDropsItFromReport(t *testing.T) {
	resolve := func(id string) string {
		if id == "game-a" {
			return "111"
		}
		return "222"
	}
	h := newHarness(t, staticToken("tok"), http.StatusNoContent, resolve)
	h.start()
	h.awaitSend()
	h.nextRequest()

	h.svc.SessionStarted(library.Game{ID: "a", CanonicalGameID: "game-a"})
	h.awaitSend()
	if p := decodeBody(t, h.nextRequest()); p.GameID != "111" {
		t.Fatalf("gameId = %q, want 111", p.GameID)
	}

	h.svc.SessionChanged(library.Game{ID: "a", CanonicalGameID: "game-a", Hidden: true}, time.Time{})
	h.awaitSend()
	if p := decodeBody(t, h.nextRequest()); p.GameID != "" {
		t.Fatalf("gameId = %q, want empty: a game hidden mid-session must leave the report", p.GameID)
	}
}

func TestLibraryUpdateKeepsVisibleRunningGame(t *testing.T) {
	h := newHarness(t, staticToken("tok"), http.StatusNoContent, func(string) string { return "111" })
	h.start()
	h.awaitSend()
	h.nextRequest()
	h.svc.SessionStarted(library.Game{ID: "a", CanonicalGameID: "game-a"})
	h.awaitSend()
	h.nextRequest()

	h.svc.SessionChanged(library.Game{ID: "a", CanonicalGameID: "game-a", Favorite: true}, time.Time{})
	h.svc.mu.Lock()
	_, running := h.svc.running["a"]
	h.svc.mu.Unlock()
	if !running {
		t.Fatal("a visible running game must stay in the report")
	}
}

func TestVisibilityReturnsInOriginalSessionOrder(t *testing.T) {
	h := newHarness(t, staticToken("tok"), http.StatusNoContent, func(id string) string { return id })
	a := library.Game{ID: "first", CanonicalGameID: "111", Hidden: true}
	b := library.Game{ID: "second", CanonicalGameID: "222"}
	h.svc.SessionStarted(a)
	h.svc.SessionStarted(b)
	check := func(want string) {
		t.Helper()
		h.svc.send(t.Context(), true)
		if got := decodeBody(t, h.nextRequest()).GameID; got != want {
			t.Fatalf("reported game = %q, want %q", got, want)
		}
	}
	a.Hidden = false
	h.svc.SessionChanged(a, time.Time{})
	check("222")
	b.HidePresence = true
	h.svc.SessionChanged(b, time.Time{})
	check("111")
	b.HidePresence = false
	h.svc.SessionChanged(b, time.Time{})
	check("222")
	h.svc.SessionStopped(b.ID)
	h.svc.SessionChanged(b, time.Time{})
	check("111")
}

func TestPresenceChecksPrivacyAfterCredentialRead(t *testing.T) {
	for _, action := range []string{"opt out", "hide", "stop"} {
		t.Run(action, func(t *testing.T) {
			var h *harness
			game := library.Game{ID: "a", CanonicalGameID: "111"}
			h = newHarness(t, func() (string, error) {
				switch action {
				case "opt out":
					h.setSync(false)
				case "hide":
					game.Hidden = true
					h.svc.SessionChanged(game, time.Time{})
				case "stop":
					h.svc.SessionStopped(game.ID)
				}
				return "tok", nil
			}, http.StatusNoContent, func(id string) string { return id })
			h.svc.SessionStarted(game)
			h.svc.send(t.Context(), true)
			if action == "opt out" {
				h.noRequest()
				return
			}
			if got := decodeBody(t, h.nextRequest()).GameID; got != "" {
				t.Fatalf("reported a game after %s: %q", action, got)
			}
		})
	}
}
