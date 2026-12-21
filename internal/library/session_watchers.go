package library

import (
	"slices"
	"time"
)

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

// Enqueue while committing the change. The first caller drains in order
// without the mutex. A callback may re-enter the library and append events
// behind its own batch, without waiting for itself.
type sessionNotices struct {
	pending  []func()
	draining bool
}

func (s *Service) queueNoticeLocked(fn func()) {
	s.notices.pending = append(s.notices.pending, fn)
}

func (s *Service) unlockAndNotify() {
	if s.notices.draining || len(s.notices.pending) == 0 {
		s.mu.Unlock()
		return
	}
	s.notices.draining = true
	if !s.closed {
		s.wg.Add(1)
		defer s.wg.Done()
	}
	for len(s.notices.pending) > 0 {
		batch := s.notices.pending
		s.notices.pending = nil
		s.mu.Unlock()
		for _, send := range batch {
			send()
		}
		s.mu.Lock()
	}
	s.notices.draining = false
	s.mu.Unlock()
}

func (s *Service) queueStartedLocked(game Game) {
	if len(s.watchers) == 0 {
		return
	}
	watchers := slices.Clone(s.watchers)
	snapshot := sessionGame(game)
	s.queueNoticeLocked(func() {
		for _, w := range watchers {
			if starter, ok := w.(SessionStartWatcher); ok {
				starter.SessionStarted(sessionGame(snapshot))
			}
		}
	})
}

func (s *Service) queueStoppedLocked(id string) {
	if len(s.watchers) == 0 {
		return
	}
	watchers := slices.Clone(s.watchers)
	s.queueNoticeLocked(func() {
		for _, w := range watchers {
			w.SessionStopped(id)
		}
	})
}

func (s *Service) queueChangedLocked(game Game, startedAt time.Time) {
	for _, w := range s.watchers {
		if changed, ok := w.(SessionChangeWatcher); ok {
			snapshot := sessionGame(game)
			s.queueNoticeLocked(func() { changed.SessionChanged(snapshot, startedAt) })
		}
	}
}
