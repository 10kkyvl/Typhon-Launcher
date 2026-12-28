package heartbeat

import (
	"net/http"
	"testing"
	"time"

	"typhon/internal/library"
)

func TestSessionStartedIgnoresHiddenGames(t *testing.T) {
	cases := []struct {
		name string
		game library.Game
		want bool
	}{
		{"visible", library.Game{ID: "g1", CanonicalGameID: "42"}, true},
		{"hidden", library.Game{ID: "g1", CanonicalGameID: "42", Hidden: true}, false},
		{"hide presence", library.Game{ID: "g1", CanonicalGameID: "42", HidePresence: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, reqs := newCapturingServer(t, http.StatusNoContent)
			svc := newTestService(t, srv, func(id string) string { return id })
			svc.SessionStarted(tc.game)
			svc.send(t.Context())
			body := takeRequest(t, reqs).body
			m := decodeKeys(t, body)
			if tc.want {
				if string(m["state"]) != `"playing"` || string(m["game_id"]) != `"42"` {
					t.Fatalf("visible session missing from %s", body)
				}
			} else if string(m["state"]) != `"idle"` || string(m["game_id"]) != "null" {
				t.Fatalf("hidden session reported in %s", body)
			}
		})
	}
}

func TestHeartbeatFollowsRunningGameVisibility(t *testing.T) {
	srv, reqs := newCapturingServer(t, http.StatusNoContent)
	svc := newTestService(t, srv, func(id string) string { return id })
	change := func(game library.Game) {
		if watcher, ok := any(svc).(library.SessionChangeWatcher); ok {
			watcher.SessionChanged(game, time.Time{})
		}
	}
	check := func(want string) {
		t.Helper()
		svc.send(t.Context())
		body := takeRequest(t, reqs).body
		m := decodeKeys(t, body)
		state := `"playing"`
		if want == "null" {
			state = `"idle"`
		}
		if string(m["state"]) != state || string(m["game_id"]) != want {
			t.Fatalf("want state %s with game_id %s, got %s", state, want, body)
		}
	}

	first := library.Game{ID: "one", CanonicalGameID: "42"}
	second := library.Game{ID: "two", CanonicalGameID: "43"}
	svc.SessionStarted(first)
	check(`"42"`)
	first.HidePresence = true
	change(first)
	check("null")
	svc.SessionStarted(second)
	first.HidePresence = false
	change(first)
	check(`"43"`)
	second.Hidden = true
	change(second)
	check(`"42"`)
	svc.SessionStopped(first.ID)
	check("null")
	second.Hidden = false
	change(second)
	check(`"43"`)
}
