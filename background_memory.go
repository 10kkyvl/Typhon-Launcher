package main

import (
	"runtime/debug"
	"sync"
	"time"

	"typhon/internal/library"

	"github.com/wailsapp/wails/v3/pkg/events"
)

// Release idle Go heap pages without evicting the live WebView or its images.
// A game can run with the window visible, minimised or hidden in the tray.
type backgroundMemory struct {
	mu                        sync.Mutex
	games                     map[string]bool
	minimised, hidden, closed bool
	pending                   *time.Timer
	last                      time.Time
}

func (m *backgroundMemory) windowEvent(event events.WindowEventType) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch event {
	case events.Common.WindowMinimise:
		m.minimised = true
	case events.Common.WindowUnMinimise:
		m.minimised = false
	case events.Common.WindowHide:
		m.hidden = true
	case events.Common.WindowShow:
		m.hidden = false
	}
	m.updateLocked(event == events.Common.WindowMinimise || event == events.Common.WindowHide)
}

func (m *backgroundMemory) SessionStarted(game library.Game) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.games == nil {
		m.games = make(map[string]bool)
	}
	m.games[game.ID] = true
	m.updateLocked(true)
}

func (m *backgroundMemory) SessionStopped(gameID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.games, gameID)
	m.updateLocked(false)
}

func (m *backgroundMemory) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.updateLocked(false)
}

func (m *backgroundMemory) updateLocked(entering bool) {
	if m.closed || (!m.minimised && !m.hidden && len(m.games) == 0) {
		if m.pending != nil {
			m.pending.Stop()
			m.pending = nil
		}
		return
	}

	// Coalesce launch + tray hide and skip brief switches and repeated toggles.
	if !entering || m.pending != nil || time.Since(m.last) < 30*time.Second {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(3*time.Second, func() {
		m.mu.Lock()
		// Stop cannot recall a callback already waiting for the lock.
		if m.pending != timer {
			m.mu.Unlock()
			return
		}
		m.pending = nil
		m.last = time.Now()
		m.mu.Unlock()
		debug.FreeOSMemory()
	})
	m.pending = timer
}
