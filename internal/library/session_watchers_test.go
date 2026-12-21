package library

import "testing"

type onlyStops chan string

func (w onlyStops) SessionStopped(id string) { w <- id }

func TestWatcherCanSubscribeToStopsOnly(t *testing.T) {
	s, g, _ := profileGame(t)
	captureLaunches(s)
	w := make(onlyStops, 2)
	s.AddSessionWatcher(w)
	if err := s.PlayGame(g.ID); err != nil {
		t.Fatal(err)
	}
	if len(w) != 0 {
		t.Fatal("stop before process exit")
	}
	stopAndWait(t, s, g.ID)
	if len(w) != 1 || <-w != g.ID {
		t.Fatal("missing or duplicate stop")
	}
}
