package install

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"typhon/internal/history"
	"typhon/internal/platform"
	"typhon/internal/usagestats"
)

func (s *Service) markCancelledLocked(item *Installation) error {
	item.Status = StatusCancelled
	item.Error = ""
	item.Progress = 0
	item.CurrentFile = ""
	if err := s.persistLocked(); err != nil {
		snap, wrapped := s.markPersistFailureLocked(item, err)
		slog.Error("persist cancelled installation", "id", item.ID, "error", err)
		platform.Emit(EventFailed, snap)
		platform.Emit(EventUpdated, snap)
		return wrapped
	}
	snap := snapshotOf(item)
	slog.Info("install cancelled", "id", item.ID, "name", item.Name)
	platform.Emit(EventCancelled, snap)
	platform.Emit(EventUpdated, snap)
	return nil
}

func (s *Service) fail(id string, cause error) {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return
	}
	j := s.jobs[id]
	// errInstallerNotConfirmedStopped переживает и j.cancelled, и s.closing:
	// установщик мог не остановиться именно потому, что пользователь отменил
	// или лаунчер закрывается, и в обоих случаях запись обязана остаться в
	// состоянии "каталог занят", а не превратиться в чистое "отменено, ничего
	// нет" — это и есть тот дефолт, который прячет живой процесс от UI.
	switch {
	case errors.Is(cause, errInstallerNotConfirmedStopped):
		item.Status = StatusFailed
		item.Error = cause.Error()
		if err := s.persistLocked(); err != nil {
			slog.Error("persist failed installation", "id", id, "error", err)
		}
		snap := snapshotOf(item)
		s.mu.Unlock()
		slog.Error("install failed, installer still running", "id", id, "name", snap.Name, "error", cause)
		platform.Emit(EventFailed, snap)
		s.recordUsage(usagestats.Event{
			Type:      usagestats.TypeInstallFailed,
			Timestamp: time.Now(),
			Properties: usagestats.Properties{
				GameID:          snap.Origin.GameID,
				InstallerType:   installerType(snap.Type),
				DurationSeconds: usageDurationSeconds(time.Since(snap.StartedAt)),
				ErrorCode:       usagestats.Classify(cause),
			},
		})
		platform.Emit(EventUpdated, snap)
		s.notifyFinished(snap)
		s.recordInstallFailure(id, snap, cause)
	case j != nil && j.cancelled:
		// пользовательская отмена — не провал, событие install_failed не шлём
		err := s.markCancelledLocked(item)
		snap := snapshotOf(item)
		var release func()
		if err == nil {
			release = s.holdDiscardLocked(item)
		}
		s.mu.Unlock()
		if err != nil {
			slog.Error("persist cancelled installation while failing job", "id", id, "error", err)
		}
		s.notifyFinished(snap)
		s.discardAfter(snap, release)
	case s.closing || errors.Is(cause, context.Canceled):
		// лаунчер закрывается — событие всё равно не успеет улететь
		if err := s.persistLocked(); err != nil {
			slog.Error("persist interrupted installation", "id", id, "error", err)
		}
		s.mu.Unlock()
		slog.Info("install interrupted", "id", id, "name", item.Name)
	default:
		item.Status = StatusFailed
		item.Error = cause.Error()
		if err := s.persistLocked(); err != nil {
			slog.Error("persist failed installation", "id", id, "error", err)
		}
		snap := snapshotOf(item)
		s.mu.Unlock()
		if expectedImageRefusal(cause) {
			slog.Warn("install failed", "id", id, "name", snap.Name, "error", cause)
		} else {
			slog.Error("install failed", "id", id, "name", snap.Name, "error", cause)
		}
		platform.Emit(EventFailed, snap)
		s.recordUsage(usagestats.Event{
			Type:      usagestats.TypeInstallFailed,
			Timestamp: time.Now(),
			Properties: usagestats.Properties{
				GameID:          snap.Origin.GameID,
				InstallerType:   installerType(snap.Type),
				DurationSeconds: usageDurationSeconds(time.Since(snap.StartedAt)),
				ErrorCode:       usagestats.Classify(cause),
			},
		})
		platform.Emit(EventUpdated, snap)
		s.notifyFinished(snap)
		s.recordInstallFailure(id, snap, cause)
	}
}

// recordInstallFailure writes the terminal install_failed entry. fail() runs
// at the end of a background job (or of ConfirmExecutable) with no caller
// left to propagate a journal error to; Record already flipped history into
// Degraded and emitted history:degraded, so the user learns about the
// journal problem from the banner instead of a failed install turning into
// a failed-twice report.
func (s *Service) recordInstallFailure(id string, snap Installation, cause error) {
	if s.historyRecorder == nil {
		return
	}
	if err := s.historyRecorder(history.Record{
		Kind:   history.KindInstallFailed,
		GameID: snap.Origin.GameID,
		Title:  snap.Name,
		Detail: cause.Error(),
		RefID:  id,
	}); err != nil {
		slog.Error("record install history", "id", id, "error", err)
	}
}
