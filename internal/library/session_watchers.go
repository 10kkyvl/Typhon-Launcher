package library

import "time"

type SessionStartWatcher interface {
	SessionStarted(game Game)
}

type SessionStopWatcher interface {
	SessionStopped(gameID string)
}

type SessionWatcher interface {
	SessionStartWatcher
	SessionStopWatcher
}

type SessionChangeWatcher interface {
	SessionChanged(game Game, startedAt time.Time)
}

//wails:ignore
func (s *Service) AddSessionWatcher(w SessionStopWatcher) {
	if w == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watchers = append(s.watchers, w)
}

func notifyStarted(watchers []SessionStopWatcher, game Game) {
	for _, w := range watchers {
		if starter, ok := w.(SessionStartWatcher); ok {
			starter.SessionStarted(game)
		}
	}
}
