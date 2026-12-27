package download

import (
	"typhon/internal/usagestats"
)

//wails:ignore
func (m *Manager) SetUsageRecorder(rec func(usagestats.Event)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usageRecorder = rec
}

// recordUsage assumes the caller already holds m.mu, same as the other
// *Locked helpers; every call site below records the event before
// releasing the lock it took for the surrounding state change.
func (m *Manager) recordUsage(ev usagestats.Event) {
	if m.usageRecorder == nil {
		return
	}
	m.usageRecorder(ev)
}
