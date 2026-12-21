package library

import (
	"log/slog"

	"typhon/internal/history"
)

// SetHistoryRecorder wires the persistent action journal. Nil clears it, and
// every call site checks for nil since the service can be constructed
// without one in tests.
//
//wails:ignore
func (s *Service) SetHistoryRecorder(fn func(history.Record) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.historyRecord = fn
}

func (s *Service) queueHistoryLocked(kind history.Kind, game Game) {
	record := s.historyRecord
	if record == nil {
		return
	}
	ev := history.Record{Kind: kind, GameID: game.ID, Title: game.Title, Bytes: game.SizeBytes, BytesKnown: !game.SizeUnknown}
	s.queueNoticeLocked(func() {
		if err := record(ev); err != nil {
			slog.Error("record history", "kind", kind, "id", ev.GameID, "error", err)
		}
	})
}
