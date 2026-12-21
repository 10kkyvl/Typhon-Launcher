package updates

import (
	"log/slog"
	"time"

	"typhon/internal/history"
	"typhon/internal/usagestats"
)

// The journal and state use the local card ID. Usage and history use the
// canonical ID captured before the update can replace the installation.
type updateAttempt struct {
	entry       UpdateHistory
	canonicalID string
}

func (a updateAttempt) usage(cause error) usagestats.Event {
	now := time.Now()
	event := usagestats.Event{
		Type:      usagestats.TypeUpdateCompleted,
		Timestamp: now,
		Properties: usagestats.Properties{
			GameID:          a.canonicalID,
			DurationSeconds: int64(now.Sub(a.entry.StartedAt).Seconds()),
		},
	}
	if cause != nil {
		event.Type = usagestats.TypeUpdateFailed
		event.Properties.ErrorCode = usagestats.Classify(cause)
	}
	return event
}

func (s *Service) recordOutcome(a updateAttempt, kind history.Kind, message string) {
	s.recordUpdateHistory(history.Record{
		Kind:        kind,
		GameID:      a.canonicalID,
		Title:       s.gameTitle(a.entry.GameID),
		FromVersion: a.entry.FromVersion,
		ToVersion:   a.entry.ToVersion,
		Detail:      message,
		RefID:       a.entry.GameID,
	})
}

func (s *Service) finishUpdateOK(a updateAttempt) {
	gameID := a.entry.GameID
	s.finishHistory(a.entry.ID, HistoryCompleted, "")
	done, _ := s.mutate(gameID, func(u *Update) {
		u.State = StateIdle
		u.Step = ""
		u.Progress = 1
		u.Plan = nil
		u.Error = ""
		u.Availability = UpdateAvailability{Kind: KindNone, GameID: gameID, InstalledVersion: a.entry.ToVersion}
	})
	emit(EventCompleted, done)
	s.recordUsage(a.usage(nil))
	slog.Info("update completed", "game", gameID, "version", a.entry.ToVersion)
	s.recheck(gameID)
	s.recordOutcome(a, history.KindUpdated, "")
}

func (s *Service) finishUpdateCancelled(a updateAttempt, moved bool, cause, cancelled error) {
	// Cancellation has a terminal usage code but no failure notification.
	s.recordUsage(a.usage(cancelled))
	message := interruptedUpdateText
	if moved {
		message = interruptedAt(cause)
	}
	s.finishHistory(a.entry.ID, HistoryFailed, message)
	if moved {
		s.stopAtCommitted(a.entry.GameID, message)
	} else {
		s.mutate(a.entry.GameID, func(u *Update) {
			u.State = StateAvailable
			u.Step = ""
			u.Progress = 0
			u.Error = message
		})
	}
	s.recordOutcome(a, history.KindUpdateFailed, message)
}

func (s *Service) finishUpdateFailed(a updateAttempt, moved bool, cause error) {
	gameID, message := a.entry.GameID, cause.Error()
	s.finishHistory(a.entry.ID, HistoryFailed, message)
	var failed Update
	if moved {
		failed, _ = s.stopAtCommitted(gameID, message)
	} else {
		failed, _ = s.mutate(gameID, func(u *Update) {
			u.State = StateFailed
			u.Step = ""
			u.Progress = 0
			u.Error = message
		})
	}
	emit(EventFailed, failed)
	s.recordUsage(a.usage(cause))
	slog.Error("update failed", "game", gameID, "error", cause)
	s.recordOutcome(a, history.KindUpdateFailed, message)
}
