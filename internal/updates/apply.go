package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"typhon/internal/download"
	"typhon/internal/history"
	"typhon/internal/install"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/sources"
	"typhon/internal/storage"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

const (
	carryOverLimit   = 4 << 30
	copyBufferSize   = 1 << 20
	installWaitSlack = 2 * time.Hour
)

var (
	errDownloadFailed   = uierr.New("updates.download_failed", "не удалось скачать данные обновления")
	errDownloadDeleting = uierr.New("updates.download_deleting", "данные загрузки сейчас удаляются")
	errDownloadInUse    = uierr.New("updates.download_in_use", "загрузку сейчас использует обновление или починка")
	errInstallFailed    = uierr.New("updates.install_failed", "не удалось установить обновление")
	errStagingEmpty     = uierr.New("updates.staging_empty", "временная установка пуста")
	errNoLaunchTarget   = uierr.New("updates.no_launch_target", "исполняемый файл не найден после обновления")
	errPutBackFailed    = uierr.New("updates.put_back_failed", "не удалось вернуть прежние файлы игры")
	errSwapFailed       = uierr.New("updates.swap_failed", "не удалось заменить файлы игры")
	errCarryOver        = uierr.New("updates.carry_over_failed", "не удалось перенести пользовательские файлы из предыдущей версии")

	errUnavailablePrefetch = uierr.New("updates.prefetch_unavailable", "предварительная загрузка недоступна для этой стратегии")

	errNoFreeSpaceForBackup = uierr.New("updates.no_free_space_for_backup", "недостаточно места для резервной копии перед обновлением")

	errDownloadStalled = uierr.New("updates.download_stalled", "загрузка остановилась: нет сети или источников, повторите обновление позже")
)

// updateStallTimeout bounds how long an update job waits on a download that
// reports StatusDownloading without making progress. The torrent client keeps
// trying past this point; only the update job gives up, so Busy clears and
// the user is not stuck on a job that will never finish on its own.
var updateStallTimeout = 15 * time.Minute

func (s *Service) StartUpdate(gameID string) error {
	current, ok := s.snapshot(gameID)
	if !ok {
		return errNotTracked
	}
	if current.Plan == nil {
		return errNoPlan
	}
	if s.running(gameID) {
		return errGameRunning
	}
	if s.downloads == nil {
		return errNoDownloads
	}
	if s.library == nil {
		return errNoLibrary
	}
	kind := jobOther
	if current.Plan.Strategy == StrategyTorrentReuse {
		kind = jobInPlaceUpdate
	}
	ctx, started := s.beginJobOf(gameID, kind)
	if !started {
		return errBusy
	}
	release, err := s.holdGameFolder(gameID)
	if err != nil {
		s.finishJob(gameID)
		return err
	}
	if err := s.validatePlan(gameID, *current.Plan); err != nil {
		release()
		s.finishJob(gameID)
		return err
	}

	canonicalID := s.canonicalGameID(gameID)

	plan := *current.Plan
	entry := UpdateHistory{
		ID:            newID(),
		GameID:        gameID,
		FromVersion:   plan.InstalledVersion,
		ToVersion:     plan.TargetVersion,
		Strategy:      string(plan.Strategy),
		DownloadBytes: plan.DownloadBytes,
		StartedAt:     time.Now(),
		Status:        HistoryRunning,
	}
	s.appendHistory(entry)

	snap, _ := s.mutate(gameID, func(u *Update) {
		u.State = StateUpdating
		u.Step = StepDownload
		u.Progress = 0
		u.Error = ""
		u.Message = ""
	})
	emit(EventStarted, snap)
	s.recordUsage(usagestats.Event{
		Type:       usagestats.TypeUpdateStarted,
		Timestamp:  time.Now(),
		Properties: usagestats.Properties{GameID: canonicalID},
	})
	slog.Info("update started", "game", gameID, "strategy", plan.Strategy,
		"from", plan.InstalledVersion, "to", plan.TargetVersion, "bytes", plan.DownloadBytes)

	go func() {
		defer s.finishJob(gameID)
		defer release()
		err := s.runUpdate(ctx, plan)
		moved := err != nil && s.installMovedFrom(plan)
		switch {
		case err == nil:
			s.finishHistory(entry.ID, HistoryCompleted, "")
			done, _ := s.mutate(gameID, func(u *Update) {
				u.State = StateIdle
				u.Step = ""
				u.Progress = 1
				u.Plan = nil
				u.Error = ""
				u.Availability = UpdateAvailability{Kind: KindNone, GameID: gameID, InstalledVersion: plan.TargetVersion}
			})
			emit(EventCompleted, done)
			s.recordUsage(usagestats.Event{
				Type:      usagestats.TypeUpdateCompleted,
				Timestamp: time.Now(),
				Properties: usagestats.Properties{
					GameID:          canonicalID,
					DurationSeconds: int64(time.Since(entry.StartedAt).Seconds()),
				},
			})
			slog.Info("update completed", "game", gameID, "version", plan.TargetVersion)
			s.recheck(gameID)
			s.recordUpdateHistory(history.Record{
				Kind:        history.KindUpdated,
				GameID:      canonicalID,
				Title:       s.gameTitle(gameID),
				FromVersion: plan.InstalledVersion,
				ToVersion:   plan.TargetVersion,
				RefID:       gameID,
			})
		case ctx.Err() != nil:
			// Отмена через CancelUpdate или остановка сервиса. В UI это не
			// «обновление упало», но терминальное событие всё равно нужно:
			// без него update_started никогда не сойдётся с суммой исходов.
			// Отличается по error_code "cancelled".
			s.recordUsage(usagestats.Event{
				Type:      usagestats.TypeUpdateFailed,
				Timestamp: time.Now(),
				Properties: usagestats.Properties{
					GameID:          canonicalID,
					DurationSeconds: int64(time.Since(entry.StartedAt).Seconds()),
					ErrorCode:       usagestats.Classify(ctx.Err()),
				},
			})
			message := interruptedUpdateText
			if moved {
				message = interruptedAt(err)
			}
			s.finishHistory(entry.ID, HistoryFailed, message)
			if moved {
				s.stopAtCommitted(gameID, message)
			} else {
				s.mutate(gameID, func(u *Update) {
					u.State = StateAvailable
					u.Step = ""
					u.Progress = 0
					u.Error = interruptedUpdateText
				})
			}
			s.recordUpdateHistory(history.Record{
				Kind:        history.KindUpdateFailed,
				GameID:      canonicalID,
				Title:       s.gameTitle(gameID),
				FromVersion: plan.InstalledVersion,
				ToVersion:   plan.TargetVersion,
				Detail:      message,
				RefID:       gameID,
			})
		default:
			s.finishHistory(entry.ID, HistoryFailed, err.Error())
			var failed Update
			if moved {
				failed, _ = s.stopAtCommitted(gameID, err.Error())
			} else {
				failed, _ = s.mutate(gameID, func(u *Update) {
					u.State = StateFailed
					u.Step = ""
					u.Progress = 0
					u.Error = err.Error()
				})
			}
			emit(EventFailed, failed)
			s.recordUsage(usagestats.Event{
				Type:      usagestats.TypeUpdateFailed,
				Timestamp: time.Now(),
				Properties: usagestats.Properties{
					GameID:          canonicalID,
					DurationSeconds: int64(time.Since(entry.StartedAt).Seconds()),
					ErrorCode:       usagestats.Classify(err),
				},
			})
			slog.Error("update failed", "game", gameID, "error", err)
			s.recordUpdateHistory(history.Record{
				Kind:        history.KindUpdateFailed,
				GameID:      canonicalID,
				Title:       s.gameTitle(gameID),
				FromVersion: plan.InstalledVersion,
				ToVersion:   plan.TargetVersion,
				Detail:      err.Error(),
				RefID:       gameID,
			})
		}
	}()
	return nil
}

// holdGameFolder takes the library's hold for a job that writes the game's
// folder (an update, a repair, a rollback), after the job slot: until release no move or
// move recovery of the game is granted, and a game a move holds is refused
// here, in the library's lock, so neither can start between the other's check
// and its start. The library also refuses a game that runs or is starting, in
// the lock that grants the hold; the player reads the same words as for the
// job's own earlier "is it running" check.
func (s *Service) holdGameFolder(gameID string) (func(), error) {
	release, err := s.library.BeginUpdate(gameID)
	if errors.Is(err, library.ErrRelocateGameRunning) {
		return nil, fmt.Errorf("%w: %w", errGameRunning, err)
	}
	if errors.Is(err, library.ErrGameRelocating) {
		return nil, uierr.Wrap("updates.game_moving", fmt.Errorf("%w: %w", errBusy, err))
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errBusy, err)
	}
	// Even between starts the journal can still own this folder. Read it
	// under the game's hold so a move cannot fail between check and use.
	s.mu.Lock()
	pending := s.movePending
	s.mu.Unlock()
	if pending != nil && pending(gameID) {
		release()
		return nil, uierr.Wrap("updates.move_pending", errBusy)
	}
	return release, nil
}

func (s *Service) CancelUpdate(gameID string) error {
	current, ok := s.snapshot(gameID)
	if !ok {
		return errNotTracked
	}
	if current.DownloadID != "" && s.downloads != nil {
		if err := s.downloads.Cancel(current.DownloadID); err != nil {
			slog.Warn("cancel update download", "game", gameID, "error", err)
		}
	}
	s.cancelJob(gameID)
	return nil
}

// installMovedFrom reports that the installation no longer is the one plan was
// built for: a patch chain commits each patch before the next, so a run that
// stops partway leaves the game at an intermediate version.
func (s *Service) installMovedFrom(plan UpdatePlan) bool {
	game, ok := s.installedGame(plan.GameID)
	return ok && (game.Version != plan.InstalledVersion || game.ReleaseID != plan.InstalledReleaseID)
}

// stopAtCommitted records a run that stopped after the installation moved. The
// offer and the plan describe the version the run started from and
// validatePlan refuses both, so the offer is resolved again from what is on
// disk now and the plan is dropped: the player's next PreparePlan builds one
// from the committed version without waiting for a periodic check (invariant 14).
func (s *Service) stopAtCommitted(gameID, message string) (Update, bool) {
	availability := UpdateAvailability{Kind: KindNone, GameID: gameID}
	if game, ok := s.installedGame(gameID); ok {
		availability.InstalledVersion = game.Version
		if s.releases != nil {
			availability = s.resolveAvailability(game)
		}
	}
	return s.mutate(gameID, func(u *Update) {
		u.State = StateFailed
		u.Step = ""
		u.Progress = 0
		u.Message = ""
		u.DownloadID = ""
		u.InstallID = ""
		u.Plan = nil
		u.Error = message
		u.Availability = availability
	})
}

type patchStepError struct {
	from, to string
	err      error
}

func (e *patchStepError) message(cause string) string {
	versions := uierr.New("updates.patch_step", e.from+" → "+e.to)
	return versions.Error() + "\n" + cause
}

func (e *patchStepError) Error() string { return e.message(e.err.Error()) }

func (e *patchStepError) Unwrap() error { return e.err }

func interruptedAt(err error) string {
	var step *patchStepError
	if errors.As(err, &step) {
		return step.message(interruptedUpdateText)
	}
	return interruptedUpdateText
}

func (s *Service) runUpdate(ctx context.Context, plan UpdatePlan) error {
	if err := s.validatePlan(plan.GameID, plan); err != nil {
		return err
	}
	handler := s.strategyFor(plan.Strategy)
	if handler == nil {
		return errUpdateFailed
	}
	if plan.SavesPath != "" {
		s.setStep(plan.GameID, StepBackup, "Снимок сохранений")
	}
	snapshot, err := s.backupSaves(ctx, plan)
	if err != nil {
		return err
	}
	if snapshot != "" {
		slog.Info("saves snapshot taken", "game", plan.GameID, "from", plan.SavesPath, "path", snapshot)
		s.mutate(plan.GameID, func(u *Update) { u.SavesBackup = snapshot })
	}
	return handler.Apply(ctx, plan)
}

func (s *Service) setStep(gameID string, step StepKind, message string) {
	s.mutate(gameID, func(u *Update) {
		u.Step = step
		u.Message = message
	})
}

func (s *Service) downloadRelease(ctx context.Context, plan UpdatePlan, releaseID, destination string, inPlace, flat bool) (download.Download, error) {
	if s.releases == nil {
		return download.Download{}, errNoTarget
	}
	release, ok := s.releases.FindRelease(releaseID)
	if !ok || len(release.URIs) == 0 || !releaseBelongsToPlan(plan, release) {
		return download.Download{}, errNoTarget
	}
	if existing, found := s.existingTask(plan, release, destination, inPlace, flat); found {
		s.mutate(plan.GameID, func(u *Update) { u.DownloadID = existing.ID })
		return existing, nil
	}
	task, err := s.downloads.AddTask(ctx, download.AddRequest{
		Source:      release.URIs[0],
		InfoHash:    release.InfoHash,
		Destination: destination,
		Name:        release.RawTitle,
		Flat:        flat,
		InPlace:     inPlace,
		Verify:      inPlace,
		Origin: download.Origin{
			ReleaseID:         release.ID,
			SourceID:          release.SourceID,
			DistributionID:    release.DistributionID,
			ReleaseUploadedAt: release.UploadedAt,
			GameID:            s.canonicalGameID(plan.GameID),
			Version:           releaseVersion(release),
			Purpose:           download.PurposeUpdate,
			UpdatePlanID:      plan.ID,
			LibraryID:         plan.GameID,
		},
	})
	if err != nil {
		return download.Download{}, err
	}
	s.mutate(plan.GameID, func(u *Update) { u.DownloadID = task.ID })
	return task, nil
}

func (s *Service) existingTask(plan UpdatePlan, release sources.Release, destination string, inPlace, flat bool) (download.Download, bool) {
	for _, task := range s.downloads.ByOrigin(plan.GameID, download.PurposeUpdate) {
		if task.Origin.ReleaseID != release.ID || task.Origin.SourceID != release.SourceID ||
			(task.Origin.DistributionID != "" && task.Origin.DistributionID != release.DistributionID) || task.Origin.LibraryID != plan.GameID ||
			task.Origin.Version != releaseVersion(release) || !sameDownloadDestination(task.Destination, destination) ||
			task.InPlace != inPlace || task.Flat != flat ||
			(task.Origin.ReleaseUploadedAt != nil && !samePlanTime(task.Origin.ReleaseUploadedAt, release.UploadedAt)) ||
			task.Status == download.StatusFailed {
			continue
		}
		if (task.Origin.DistributionID == "" && release.DistributionID != "") ||
			(task.Origin.ReleaseUploadedAt == nil && release.UploadedAt != nil) {
			// Legacy origins lack provenance fields. Reuse only with proof that
			// this is the same payload, not a replaced revision of the same ID.
			if release.InfoHash == "" || task.InfoHash == "" || !strings.EqualFold(task.InfoHash, release.InfoHash) {
				continue
			}
		}
		return task, true
	}
	return download.Download{}, false
}

func sameDownloadDestination(a, b string) bool {
	return a == b || platform.SamePath(a, b)
}

// PrefetchUpdate downloads the update data without touching the installation.
func (s *Service) PrefetchUpdate(gameID string) error {
	current, ok := s.snapshot(gameID)
	if !ok {
		return errNotTracked
	}
	if current.Plan == nil {
		return errNoPlan
	}
	if current.Plan.Strategy == StrategyTorrentReuse {
		return errUnavailablePrefetch
	}
	if s.downloads == nil {
		return errNoDownloads
	}
	ctx, started := s.beginJob(gameID)
	if !started {
		return errBusy
	}
	if err := s.validatePlan(gameID, *current.Plan); err != nil {
		s.finishJob(gameID)
		return err
	}
	plan := *current.Plan
	s.mutate(gameID, func(u *Update) {
		u.State = StateDownloading
		u.Step = StepDownload
		u.Progress = 0
		u.Error = ""
	})

	go func() {
		defer s.finishJob(gameID)
		err := s.prefetch(ctx, plan)
		s.mutate(gameID, func(u *Update) {
			switch {
			case err == nil:
				u.State = StateReady
				u.Step = ""
				u.Progress = 1
			case ctx.Err() != nil:
				u.State = StateAvailable
				u.Step = ""
				u.Progress = 0
			default:
				u.State = StateAvailable
				u.Step = ""
				u.Progress = 0
				u.Error = err.Error()
			}
		})
	}()
	return nil
}

func (s *Service) prefetch(ctx context.Context, plan UpdatePlan) error {
	targets := []string{plan.TargetReleaseID}
	if plan.Strategy == StrategyPatchChain {
		targets = targets[:0]
		for _, patch := range plan.Patches {
			targets = append(targets, patch.ReleaseID)
		}
	}
	for _, releaseID := range targets {
		task, err := s.downloadRelease(ctx, plan, releaseID, s.config().DownloadsPath, false, false)
		if err != nil {
			return err
		}
		if err := s.waitDownload(ctx, plan.GameID, task.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) waitDownload(ctx context.Context, gameID, downloadID string) error {
	ticks, stop := s.poll()
	defer stop()
	var lastProgress int64
	var lastChange time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks:
		}
		task, err := s.downloads.Get(downloadID)
		if err != nil {
			return errDownloadFailed
		}
		if task.Deleting() {
			return errDownloadDeleting
		}
		s.mutate(gameID, func(u *Update) { u.Progress = task.Progress })
		switch task.Status {
		case download.StatusCompleted:
			return nil
		case download.StatusFailed:
			if task.Error != "" {
				return errors.New(task.Error)
			}
			return errDownloadFailed
		case download.StatusDownloading:
			now := s.now()
			if lastChange.IsZero() || task.Downloaded != lastProgress {
				lastProgress = task.Downloaded
				lastChange = now
				continue
			}
			if now.Sub(lastChange) >= updateStallTimeout {
				return errDownloadStalled
			}
		}
	}
}

func (s *Service) installInto(ctx context.Context, downloadID, destination string) (install.Installation, error) {
	if s.installs == nil {
		return install.Installation{}, errNoInstaller
	}
	waiter := make(chan install.Installation, 1)
	s.mu.Lock()
	s.waiters[downloadID] = waiter
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waiters, downloadID)
		s.mu.Unlock()
	}()

	if _, err := s.installs.Start(downloadID, install.StartOptions{
		Destination:  destination,
		Unattended:   true,
		SkipRegister: true,
	}); err != nil {
		return install.Installation{}, err
	}

	select {
	case <-ctx.Done():
		return install.Installation{}, ctx.Err()
	case <-time.After(installWaitSlack):
		return install.Installation{}, errInstallFailed
	case item := <-waiter:
		if item.Status != install.StatusCompleted {
			if item.Error != "" {
				return item, errors.New(item.Error)
			}
			return item, errInstallFailed
		}
		return item, nil
	}
}

func (s *Service) applyFullRelease(ctx context.Context, plan UpdatePlan) error {
	game, ok := s.installedGame(plan.GameID)
	if !ok {
		return errNotTracked
	}
	staging, err := stagingDir(game.InstallDir, plan.GameID)
	if err != nil {
		return err
	}
	if err := storage.RemoveTree(staging); err != nil {
		return fmt.Errorf("clear update staging: %w", err)
	}
	defer discardTree(staging)

	s.setStep(plan.GameID, StepDownload, "Загрузка релиза")
	task, err := s.downloadRelease(ctx, plan, plan.TargetReleaseID, s.config().DownloadsPath, false, false)
	if err != nil {
		return err
	}
	if err := s.waitDownload(ctx, plan.GameID, task.ID); err != nil {
		return err
	}

	s.setStep(plan.GameID, StepInstall, "Установка во временную папку")
	item, err := s.installInto(ctx, task.ID, staging)
	if err != nil {
		return err
	}
	s.mutate(plan.GameID, func(u *Update) { u.InstallID = item.ID })

	s.setStep(plan.GameID, StepVerify, "Проверка установки")
	if empty, err := isEmptyDir(staging); err != nil || empty {
		return errStagingEmpty
	}
	if s.running(plan.GameID) {
		return errGameRunning
	}

	s.setStep(plan.GameID, StepSwap, "Замена текущей версии")
	previous, err := previousDir(game.InstallDir)
	if err != nil {
		return err
	}
	if err := s.swapDirectories(plan.GameID, game.InstallDir, staging, previous, plan.TargetVersion); err != nil {
		slog.Error("swap install directory", "game", plan.GameID, "error", err)
		if errors.Is(err, errPutBackFailed) {
			return err
		}
		return fmt.Errorf("%w: %w", errSwapFailed, err)
	}

	executable, err := resolveExecutable(ctx, game.InstallDir, relativeExecutable(game.InstallDir, game.Executable), item.Executable, staging)
	if err != nil {
		return undone(err, s.undoSwapAndClear(plan.GameID, game.InstallDir, previous))
	}
	if executable == "" {
		slog.Error("no launch target after update", "game", plan.GameID)
		return undone(errNoLaunchTarget, s.undoSwapAndClear(plan.GameID, game.InstallDir, previous))
	}

	// carryOverExtras failing leaves .previous and the journal alone on
	// purpose: the caller cannot decide here whether to roll back a
	// partially migrated installation, so the journal stays and the next
	// startup finishes the decision (invariant 9).
	carried, err := carryOverExtras(ctx, previous, game.InstallDir)
	if err != nil {
		slog.Error("carry over user files", "game", plan.GameID, "path", previous, "error", err)
		return fmt.Errorf("%w: предыдущая версия сохранена в %s: %w", errCarryOver, previous, err)
	}
	if carried.skipped > 0 {
		slog.Warn("user files not carried over", "game", plan.GameID, "bytes", carried.skipped, "limit", int64(carryOverLimit))
		s.setStep(plan.GameID, StepCleanup, fmt.Sprintf("Не перенесено %d Б пользовательских файлов: превышен лимит", carried.skipped))
	}

	s.setStep(plan.GameID, StepCleanup, "")
	if err := s.registerVersion(ctx, game, plan, executable, game.InstallDir); err != nil {
		return err
	}
	if err := s.registerRollback(game, previous); err != nil {
		return err
	}
	if err := s.clearJournal(plan.GameID); err != nil {
		return err
	}
	s.settlePrevious(game.ID, previous)
	return nil
}

// applyTorrentReuse writes new torrent pieces directly into the live install
// (invariant 15), so it takes a verified full copy of the installation before
// the first byte is written, journaled so a crash mid-download can restore it.
func (s *Service) applyTorrentReuse(ctx context.Context, plan UpdatePlan) error {
	game, ok := s.installedGame(plan.GameID)
	if !ok {
		return errNotTracked
	}
	s.setStep(plan.GameID, StepRecheck, "Проверка существующих файлов")
	previous, err := s.backupInPlace(ctx, plan.GameID, game.InstallDir, plan.TargetVersion)
	if err != nil {
		return err
	}

	task, err := s.downloadRelease(ctx, plan, plan.TargetReleaseID, game.InstallDir, true, plan.ReuseFlat)
	if err != nil {
		return undone(err, s.undoSwapAndClear(plan.GameID, game.InstallDir, previous))
	}
	s.setStep(plan.GameID, StepDownload, "Загрузка изменившихся данных")
	if err := s.waitDownload(ctx, plan.GameID, task.ID); err != nil {
		if stopErr := s.stopRepairDownload(task.ID); stopErr != nil {
			return errors.Join(err, stopErr)
		}
		return undone(err, s.undoSwapAndClear(plan.GameID, game.InstallDir, previous))
	}

	s.setStep(plan.GameID, StepVerify, "Проверка установки")
	executable, err := resolveExecutable(ctx, game.InstallDir, relativeExecutable(game.InstallDir, game.Executable), "", "")
	if err != nil {
		return undone(err, s.undoSwapAndClear(plan.GameID, game.InstallDir, previous))
	}
	if executable == "" {
		return undone(errNoLaunchTarget, s.undoSwapAndClear(plan.GameID, game.InstallDir, previous))
	}

	if err := s.registerVersion(ctx, game, plan, executable, game.InstallDir); err != nil {
		return err
	}
	if err := s.registerRollback(game, previous); err != nil {
		return err
	}
	if err := s.clearJournal(plan.GameID); err != nil {
		return err
	}
	s.settlePrevious(game.ID, previous)
	return nil
}

// backupInPlace takes a verified full copy of installDir before the caller's
// first destructive write, and only then journals the operation: a crash
// during the copy itself leaves installDir untouched, so nothing needs
// recovering, while a crash after the journal is written is guaranteed a
// complete, hashed backup to restore from (invariant 15).
func (s *Service) backupInPlace(ctx context.Context, gameID, installDir, version string) (string, error) {
	return s.backupInPlaceSuffix(ctx, gameID, installDir, version, "")
}
func (s *Service) backupInPlaceSuffix(ctx context.Context, gameID, installDir, version, suffix string) (string, error) {
	previous, err := s.copyInstallAside(ctx, gameID, installDir, suffix)
	if err != nil {
		return "", err
	}
	if err := s.setJournal(SwapJournal{
		GameID:     gameID,
		Kind:       JournalInplace,
		InstallDir: installDir,
		Previous:   previous,
		Version:    version,
		StartedAt:  time.Now(),
	}); err != nil {
		discardTree(previous)
		return "", err
	}
	return previous, nil
}

// copyInstallAside takes the verified full copy every in-place strategy needs
// before its first destructive write. A crash during the copy itself leaves
// installDir untouched, so the copy is safe to redo from scratch on the next
// attempt (invariant 15).
func (s *Service) copyInstallAside(ctx context.Context, gameID, installDir, suffix string) (string, error) {
	previous, err := previousDir(installDir)
	if err != nil {
		return "", err
	}
	previous += suffix
	total, err := install.DirSize(ctx, installDir)
	if err != nil {
		return "", err
	}
	if err := checkBackupFreeSpace(installDir, total); err != nil {
		return "", err
	}
	if err := s.releaseBackupSlot(gameID, previous); err != nil {
		return "", err
	}
	if err := storage.RemoveTree(previous); err != nil {
		return "", fmt.Errorf("clear previous version before backup: %w", err)
	}
	if err := install.CopyDirVerified(ctx, installDir, previous, nil); err != nil {
		discardTree(previous)
		return "", err
	}
	return previous, nil
}

// releaseBackupSlot drops the rollback record that names path before the copy
// that overwrites path starts. A record outliving the directory it names
// offers Rollback whatever a crash or a cancel left there, which is a partial
// copy (invariant 9). When the removal cannot be saved the old copy is left
// alone and the update stops.
func (s *Service) releaseBackupSlot(gameID, path string) error {
	s.mu.Lock()
	entry, ok := s.rollbacks[gameID]
	named := ok && platform.SamePath(entry.Path, path)
	s.mu.Unlock()
	if !named {
		return nil
	}
	if !s.forgetPrevious(gameID) {
		return fmt.Errorf("%w: запись о прежней версии не удалось сохранить, резервная копия не тронута", errUpdateFailed)
	}
	return nil
}

// undoSwapAndClear rolls a swap or in-place write back to previous and only
// then clears the journal, so a crash between the two still leaves the
// journal for ServiceStartup to finish. A restore that fails is returned as
// errPutBackFailed with its cause; the caller joins it to the failure it was
// undoing (undone). A clear that fails after a good restore is only logged:
// the files are back, and the next start clears the journal it finds with the
// copy already gone.
func (s *Service) undoSwapAndClear(gameID, installDir, previous string) error {
	s.mu.Lock()
	entry := s.journals[gameID]
	var journal SwapJournal
	if entry != nil {
		journal = *entry
	} else {
		journal = SwapJournal{InstallDir: installDir, Previous: previous}
	}
	s.mu.Unlock()
	if _, err := restoreSwapFiles(journal); err != nil {
		slog.Error("restore previous version", "game", gameID, "error", err)
		return fmt.Errorf("%w: %w", errPutBackFailed, err)
	}

	if err := s.clearJournal(gameID); err != nil {
		slog.Error("clear swap journal", "game", gameID, "error", err)
	}
	return nil
}

// undone is the failure cause with the failure of its undo, the undo first:
// the player reads that the files were not put back, and both stay reachable
// through errors.Is.
func undone(cause, undo error) error {
	if undo == nil {
		return cause
	}
	return errors.Join(undo, cause)
}

func checkBackupFreeSpace(path string, needed int64) error {
	if err := install.CheckFreeSpace(path, needed); err != nil {
		return fmt.Errorf("%w: %w", errNoFreeSpaceForBackup, err)
	}
	return nil
}

// applyPatchChain commits one patch at a time: each successfully merged patch
// registers its own intermediate version before the next patch starts, so a
// chain interrupted partway through never reports a version it did not fully
// apply (invariant 14), and a retry after a crash resumes from the last
// registered version instead of redoing the whole chain.
//
// Every patch merges into the live installation, so the chain takes the same
// full copy the in-place strategies take (invariant 15). Unlike them it keeps
// it as a rollback entry from the first patch on: a chain that stops halfway
// leaves the game at an intermediate version nobody asked for, and the way
// back to the version the player started with is that copy.
func (s *Service) applyPatchChain(ctx context.Context, plan UpdatePlan) error {
	game, ok := s.installedGame(plan.GameID)
	if !ok {
		return errNotTracked
	}
	staging, err := stagingDir(game.InstallDir, plan.GameID)
	if err != nil {
		return err
	}
	defer discardTree(staging)

	s.setStep(plan.GameID, StepBackup, "Резервная копия установки")
	previous, err := s.copyInstallAside(ctx, plan.GameID, game.InstallDir, "")
	if err != nil {
		return err
	}
	if err := s.registerRollback(game, previous); err != nil {
		return err
	}

	touched, err := s.runPatchChain(ctx, plan, game, staging)
	if err != nil {
		if !touched && s.forgetPrevious(plan.GameID) {
			discardTree(previous)
		}
		return err
	}
	s.settlePrevious(plan.GameID, previous)
	return nil
}

// runPatchChain reports whether the installation still differs from the copy
// taken before the chain, so a chain that failed without leaving anything
// behind can drop that copy instead of offering the player a rollback to the
// version they are already on.
func (s *Service) runPatchChain(ctx context.Context, plan UpdatePlan, game library.Game, staging string) (touched bool, err error) {
	backup := game.InstallDir + patchBackupSuffix
	applied := 0
	stopped := Patch{}

	// A chain that dies halfway leaves the game on a version nobody asked
	// for, so the failure has to say which patch it stopped on: the code the
	// interface translates travels inside the message and survives the
	// prefix (invariant 24).
	defer func() {
		if err != nil && stopped.ID != "" {
			err = &patchStepError{from: stopped.FromVersion, to: stopped.ToVersion, err: err}
		}
	}()

	for _, patch := range plan.Patches {
		stopped = patch
		if err := ctx.Err(); err != nil {
			return applied > 0, err
		}
		if s.running(plan.GameID) {
			return applied > 0, errGameRunning
		}
		s.setStep(plan.GameID, StepDownload, "Загрузка патча "+patch.FromVersion+" → "+patch.ToVersion)
		task, err := s.downloadRelease(ctx, plan, patch.ReleaseID, s.config().DownloadsPath, false, false)
		if err != nil {
			return applied > 0, err
		}
		if err := s.waitDownload(ctx, plan.GameID, task.ID); err != nil {
			return applied > 0, err
		}

		if err := storage.RemoveTree(staging); err != nil {
			return applied > 0, fmt.Errorf("clear patch staging: %w", err)
		}
		s.setStep(plan.GameID, StepExtract, "Распаковка патча "+patch.ToVersion)
		if _, err := s.installInto(ctx, task.ID, staging); err != nil {
			return applied > 0, err
		}

		s.setStep(plan.GameID, StepApplyPatch, "Применение патча "+patch.ToVersion)
		// A journal would make recovery treat leftover files as the backup
		// of this patch and merge them into the live installation.
		if err := storage.RemoveTree(backup); err != nil {
			return applied > 0, fmt.Errorf("clear patch backup: %w", err)
		}
		if err := s.setJournal(SwapJournal{
			GameID:     plan.GameID,
			Kind:       JournalPatch,
			InstallDir: game.InstallDir,
			Previous:   backup,
			Version:    patch.ToVersion,
			Patch:      patch.ID,
			StartedAt:  time.Now(),
		}); err != nil {
			return applied > 0, err
		}
		if err := install.MergeDirWithBackup(ctx, staging, game.InstallDir, backup, nil); err != nil {
			slog.Error("apply patch", "game", plan.GameID, "patch", patch.ID, "error", err)
			restored := s.undoPatch(plan.GameID, patch.ID, game.InstallDir, backup)
			return applied > 0 || !restored, errUpdateFailed
		}
		discardTree(staging)

		executable, err := resolveExecutable(ctx, game.InstallDir, relativeExecutable(game.InstallDir, game.Executable), "", "")
		if err != nil {
			restored := s.undoPatch(plan.GameID, patch.ID, game.InstallDir, backup)
			return applied > 0 || !restored, err
		}
		if executable == "" {
			restored := s.undoPatch(plan.GameID, patch.ID, game.InstallDir, backup)
			return applied > 0 || !restored, errNoLaunchTarget
		}

		releaseID := patch.ReleaseID
		releaseUploadedAt := patch.UploadedAt
		if patch.ToVersion == plan.TargetVersion {
			releaseID = plan.TargetReleaseID
			releaseUploadedAt = plan.TargetReleaseUploadedAt
		}
		if err := s.registerVersionAs(ctx, game, patch.ToVersion, releaseID, releaseUploadedAt, executable, game.InstallDir); err != nil {
			return true, err
		}
		updated, ok := s.installedGame(plan.GameID)
		if !ok {
			return true, errNotTracked
		}
		game = updated
		if err := s.clearJournal(plan.GameID); err != nil {
			return true, err
		}
		discardTree(backup)
		applied++
		slog.Info("patch applied", "game", plan.GameID, "from", patch.FromVersion, "to", patch.ToVersion)
	}

	return applied > 0, nil
}

// undoPatch rolls the interrupted patch back and reports whether the
// installation is back to its pre-patch state. A restore that itself failed
// leaves files from the patch behind, and the copy taken before the chain is
// then the only way back.
func (s *Service) undoPatch(gameID, patchID, installDir, backup string) bool {
	if err := install.RestoreMergeBackup(installDir, backup); err != nil {
		slog.Error("restore patch backup", "game", gameID, "patch", patchID, "error", err)
		return false
	}
	if err := s.clearJournal(gameID); err != nil {
		slog.Error("clear patch journal", "game", gameID, "error", err)
	}
	return true
}

func (s *Service) registerVersion(ctx context.Context, game library.Game, plan UpdatePlan, executable, installDir string) error {
	return s.registerVersionAs(ctx, game, plan.TargetVersion, plan.TargetReleaseID, plan.TargetReleaseUploadedAt, executable, installDir)
}

func (s *Service) registerVersionAs(ctx context.Context, game library.Game, version, releaseID string, releaseUploadedAt *time.Time, executable, installDir string) error {
	if s.library == nil {
		return errNoLibrary
	}
	sourceID := game.SourceID
	distributionID := game.DistributionID
	if s.releases != nil {
		if release, ok := s.releases.FindRelease(releaseID); ok {
			sourceID = release.SourceID
			distributionID = release.DistributionID
		}
	}
	updated, err := s.library.ApplyInstalledUpdate(ctx, library.InstalledUpdate{
		ID:                game.ID,
		Executable:        executable,
		InstallDir:        installDir,
		Version:           version,
		VersionSource:     string(VersionSourceRelease),
		ReleaseID:         releaseID,
		SourceID:          sourceID,
		DistributionID:    distributionID,
		ReleaseUploadedAt: releaseUploadedAt,
	})
	if err != nil {
		return err
	}
	s.store.removeManifest(game.ID)
	s.runManifest(ctx, updated)
	return nil
}

func (s *Service) rememberPrevious(game library.Game, path string) {
	if s.config().KeepPreviousVersion == settings.KeepPreviousOff {
		discardTree(path)
		return
	}
	if err := s.registerRollback(game, path); err != nil {
		slog.Error("register rollback", "game", game.ID, "error", err)
	}
}

// registerRollback records the rollback entry whatever KeepPreviousVersion
// says. A strategy writing into the live installation needs the copy for the
// whole operation, so the policy decides only what happens to it once the
// operation is over — that is settlePrevious, not this.
func (s *Service) registerRollback(game library.Game, path string) error {
	policy := s.config().KeepPreviousVersion
	entry := &Rollback{
		GameID:            game.ID,
		Path:              path,
		InstallDir:        game.InstallDir,
		Executable:        game.Executable,
		Version:           game.Version,
		ReleaseID:         game.ReleaseID,
		SourceID:          game.SourceID,
		DistributionID:    game.DistributionID,
		ReleaseUploadedAt: game.ReleaseUploadedAt,
		CreatedAt:         time.Now(),
	}
	if policy == settings.KeepPreviousDay {
		until := entry.CreatedAt.Add(previousKeepDuration)
		entry.KeepUntil = &until
	} else {
		entry.AwaitLaunch = true
	}

	s.mu.Lock()
	previous, had := s.rollbacks[game.ID]
	s.rollbacks[game.ID] = entry
	if err := s.persistRollbacksLocked(); err != nil {
		if had {
			s.rollbacks[game.ID] = previous
		} else {
			delete(s.rollbacks, game.ID)
		}
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist rollbacks", "game", game.ID, "error", err)
		return err
	}
	var beforeUpdate *Update
	if u, ok := s.updates[game.ID]; ok {
		before := *u
		beforeUpdate = &before
		u.CanRollback = true
	}
	if err := s.persistLocked(); err != nil {
		if beforeUpdate != nil {
			*s.updates[game.ID] = *beforeUpdate
		}
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist update", "game", game.ID, "error", err)
		return err
	}
	s.clearDegradedLocked()
	s.mu.Unlock()
	return nil
}

// settlePrevious applies KeepPreviousVersion to a copy that had to survive
// the whole operation, once that operation is over.
func (s *Service) settlePrevious(gameID, path string) {
	if s.config().KeepPreviousVersion != settings.KeepPreviousOff {
		return
	}
	if s.forgetPrevious(gameID) {
		discardTree(path)
	}
}

func (s *Service) Rollback(ctx context.Context, gameID string) error {
	s.mu.Lock()
	entry, ok := s.rollbacks[gameID]
	if !ok {
		s.mu.Unlock()
		return errNoRollback
	}
	if s.closing || s.jobs[gameID] != nil || s.rollbackActive[gameID] || s.journals[gameID] != nil {
		s.mu.Unlock()
		return errBusy
	}
	copyEntry := *entry
	entry = &copyEntry
	if s.rollbackActive == nil {
		s.rollbackActive = map[string]bool{}
	}
	s.rollbackActive[gameID] = true
	s.wg.Add(1)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.rollbackActive, gameID); s.mu.Unlock(); s.wg.Done() }()
	if s.running(gameID) {
		return errGameRunning
	}
	if entry.InstallDir == "" {
		return errEmptyInstallDir
	}
	if s.library == nil {
		return errNoLibrary
	}
	// The renames below swap the game's folder: the library refuses a launch,
	// a move or a removal of the game until the rollback is over.
	releaseFolder, err := s.holdGameFolder(gameID)
	if err != nil {
		return err
	}
	defer releaseFolder()
	current, found := s.installedGame(gameID)
	if !found || filepath.Clean(current.InstallDir) != filepath.Clean(entry.InstallDir) {
		return fmt.Errorf("%w: installation location changed", errSwapFailed)
	}
	stat, err := os.Stat(entry.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %w", errNoRollback, err)
	}
	if err != nil || !stat.IsDir() {
		return errNoRollback
	}
	j := SwapJournal{GameID: gameID, Kind: JournalRollback, InstallDir: entry.InstallDir, Staging: entry.Path, Previous: entry.InstallDir + replacedSuffix, Rollback: entry, StartedAt: time.Now()}
	if replaced, err := storage.Exists(j.Previous); err != nil {
		return err
	} else if replaced {
		return fmt.Errorf("%w: previous rollback recovery is required", errSwapFailed)
	}
	if err := s.setJournal(j); err != nil {
		return err
	}
	if err := s.finishRollback(ctx, j); err != nil {
		return err
	}
	// The manifest below only reads the restored files, as a check does.
	releaseFolder()
	s.store.removeManifest(gameID)
	s.mu.Lock()
	started := s.ctx != nil
	s.mu.Unlock()
	if game, ok := s.installedGame(gameID); ok && started {
		s.runManifest(ctx, game)
	}

	snap, _ := s.mutate(gameID, func(u *Update) {
		u.State = StateIdle
		u.Step = ""
		u.Progress = 0
		u.Error = ""
		u.Plan = nil
		u.CanRollback = false
	})
	slog.Info("update rolled back", "game", gameID, "version", entry.Version)
	emit(EventRollback, snap)
	s.recheck(gameID)
	// Откат уже выполнен и зафиксирован. Ошибка журнала не должна превращать
	// успешный откат в неуспешный: о сбое журнала сообщает он сам.
	if s.historyRecorder != nil {
		if err := s.historyRecorder(history.Record{
			Kind:        history.KindRolledBack,
			GameID:      s.canonicalGameID(gameID),
			Title:       s.gameTitle(gameID),
			FromVersion: current.Version,
			ToVersion:   entry.Version,
			RefID:       gameID,
		}); err != nil {
			slog.Error("record history", "kind", history.KindRolledBack, "game", gameID, "error", err)
		}
	}
	return nil
}

// forgetPrevious drops the rollback record together with the flag that offers
// it and reports whether the record is gone. When the removal could not be
// saved the record stays, so the flag stays and the copy it points at must be
// left alone; the service is degraded until a later save succeeds.
func (s *Service) forgetPrevious(gameID string) bool {
	if !s.forgetRollbackBestEffort(gameID) {
		return false
	}
	s.updateFieldsBestEffort(gameID, func(u *Update) { u.CanRollback = false })
	return true
}

// swapDirectories journals before any rename and retains an older rollback
// until the new installation and its rollback metadata are committed.
func (s *Service) swapDirectories(gameID, current, staging, previous, version string) error {
	j := SwapJournal{GameID: gameID, Kind: JournalSwap, InstallDir: current, Staging: staging, Previous: previous, Version: version, StartedAt: time.Now()}
	if _, err := os.Stat(previous); err == nil {
		j.RetainedPrevious = previous + ".retained"
		if retained, err := storage.Exists(j.RetainedPrevious); err != nil {
			return err
		} else if retained {
			// Older builds cleared the journal before best-effort cleanup.
			// Reclaim an orphan only after reserving it in a cleanup journal;
			// any unfinished transaction prevents this reservation.
			if err := s.setJournal(SwapJournal{GameID: gameID, Kind: JournalCleanup, RetainedPrevious: j.RetainedPrevious}); err != nil {
				return err
			}
			if err := s.clearJournal(gameID); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.setJournal(j); err != nil {
		return err
	}
	undo := func(cause error) error {
		if _, err := restoreSwapFiles(j); err != nil {
			return undone(fmt.Errorf("%w: %w", errSwapFailed, cause), fmt.Errorf("%w: %w", errPutBackFailed, err))
		}
		if err := s.clearJournal(gameID); err != nil {
			return errors.Join(cause, err)
		}
		return cause
	}
	if j.RetainedPrevious != "" {
		if err := os.Rename(previous, j.RetainedPrevious); err != nil {
			return undo(err)
		}
	}
	if _, err := os.Stat(current); err == nil {
		if err := os.Rename(current, previous); err != nil {
			return undo(err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return undo(err)
	}
	if err := os.Rename(staging, current); err != nil {
		return undo(err)
	}
	return nil
}

// An older rollback is retained until the replacement has been registered.
// Presence of retained distinguishes the old .previous from the current
// version renamed aside by this transaction.
// The result reports whether staging was the only remaining installation.
func restoreSwapFiles(j SwapJournal) (bool, error) {
	promoted := false
	shifted, err := storage.Exists(j.RetainedPrevious)
	if err != nil {
		return false, err
	}
	if j.RetainedPrevious == "" || shifted {
		previous, err := storage.Exists(j.Previous)
		if err != nil {
			return false, err
		}
		if previous {
			if err := restoreDirectories(j.InstallDir, j.Previous); err != nil {
				return false, err
			}
		} else {
			installed, err := storage.Exists(j.InstallDir)
			if err != nil {
				return false, err
			}
			staged := false
			if !installed {
				if staged, err = storage.Exists(j.Staging); err != nil {
					return false, err
				}
			}
			if staged {
				if err := os.Rename(j.Staging, j.InstallDir); err != nil {
					return false, err
				}
				promoted = true
			}
		}
	}
	if shifted {
		if err := os.Rename(j.RetainedPrevious, j.Previous); err != nil {
			return false, err
		}
	}
	return promoted, nil
}

func restoreDirectories(current, previous string) error {
	if _, err := os.Stat(previous); err != nil {
		return err
	}
	installed, err := storage.Exists(current)
	if err != nil {
		return err
	}
	broken := current + replacedSuffix
	if installed {
		if err := storage.RemoveTree(broken); err != nil {
			return fmt.Errorf("clear replaced version before restore: %w", err)
		}
		if err := os.Rename(current, broken); err != nil {
			return err
		}
	}
	if err := os.Rename(previous, current); err != nil {
		return err
	}
	discardTree(broken)
	return nil
}

var journalMissingRenameText = uierr.New("updates.registration_pending", "файлы новой версии на месте, повторите обновление, чтобы зарегистрировать её").Error()

// recoverJournals finishes or rolls back every multi-rename operation left in
// flight by a crash. It runs once from ServiceStartup, before any new job
// can register another journal for the same game.
func (s *Service) recoverJournals(ctx context.Context) {
	s.mu.Lock()
	journals := make([]SwapJournal, 0, len(s.journals))
	for _, j := range s.journals {
		journals = append(journals, *j)
	}
	s.mu.Unlock()

	for _, j := range journals {
		if j.Kind == JournalInplace && s.downloads != nil {
			stopped := true
			for _, purpose := range []download.Purpose{download.PurposeRepair, download.PurposeUpdate} {
				for _, task := range s.downloads.ByOrigin(j.GameID, purpose) {
					if task.InPlace {
						if err := s.stopRepairDownload(task.ID); err != nil {
							s.failJournalRecovery(j, err)
							stopped = false
							break
						}
					}
				}
			}
			if !stopped {
				continue
			}
		}
		switch j.Kind {
		case JournalCleanup:
			if err := s.clearJournal(j.GameID); err != nil {
				s.failJournalRecovery(j, err)
			}
		case JournalRollback:
			if err := s.finishRollback(ctx, j); err != nil {
				s.failJournalRecovery(j, err)
			}
		case JournalSwap:
			s.recoverSwapJournal(ctx, j)
		case JournalPatch:
			s.recoverPatchJournal(ctx, j)
		case JournalInplace:
			s.recoverInplaceJournal(ctx, j)
		default:
			slog.Error("unknown swap journal kind", "game", j.GameID, "kind", j.Kind)
		}
	}
}

func (s *Service) recoverPatchJournal(ctx context.Context, j SwapJournal) {
	if err := install.RestoreMergeBackup(j.InstallDir, j.Previous); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	if err := s.restoreJournalMetadata(ctx, j); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	if err := s.clearJournal(j.GameID); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	msg := uierr.New("updates.patch_interrupted", j.Version).Error()
	s.updateFieldsBestEffort(j.GameID, func(u *Update) {
		u.State = StateFailed
		u.Error = msg
		u.Step = ""
		u.Progress = 0
	})
}

func (s *Service) recoverInplaceJournal(ctx context.Context, j SwapJournal) {
	previous, err := storage.Exists(j.Previous)
	if err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	if previous {
		if err := restoreDirectories(j.InstallDir, j.Previous); err != nil {
			s.failJournalRecovery(j, err)
			return
		}
		if !strings.HasSuffix(j.Previous, ".repair") {
			s.forgetRollbackBestEffort(j.GameID)
		}
	}
	if err := s.restoreJournalMetadata(ctx, j); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	if err := s.clearJournal(j.GameID); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	s.updateFieldsBestEffort(j.GameID, func(u *Update) {
		u.State = StateFailed
		u.Error = interruptedUpdateText
		u.Step = ""
		u.Progress = 0
	})
}

func (s *Service) recoverSwapJournal(ctx context.Context, j SwapJournal) {
	promoted, err := restoreSwapFiles(j)
	if err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	msg := interruptedUpdateText
	if promoted {
		msg = journalMissingRenameText
	}
	if err := s.restoreSwapRollbackMetadata(j); err != nil {
		s.failJournalRecovery(j, err)
		return
	}

	discardTree(j.Staging)
	if err := s.restoreJournalMetadata(ctx, j); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	if err := s.clearJournal(j.GameID); err != nil {
		s.failJournalRecovery(j, err)
		return
	}
	s.updateFieldsBestEffort(j.GameID, func(u *Update) {
		u.State = StateFailed
		u.Error = msg
		u.Step = ""
		u.Progress = 0
	})
}

// failJournalRecovery logs and surfaces the error without clearing the
// journal: the journal is the only record that this operation is unfinished,
// so a recovery step that itself fails must leave it for the next start.
func (s *Service) failJournalRecovery(j SwapJournal, err error) {
	slog.Error("recover swap journal", "game", j.GameID, "kind", j.Kind, "error", err)
	s.updateFieldsBestEffort(j.GameID, func(u *Update) { u.Error = err.Error() })
}

// Only a missing path means a copy is gone. An unreadable directory
// must leave recovery pending until the copy can be inspected.
func resolveExecutable(ctx context.Context, installDir, relative, installed, staging string) (string, error) {
	if installDir == "" {
		return "", errEmptyInstallDir
	}
	if relative != "" {
		candidate := filepath.Join(installDir, relative)
		stat, err := os.Stat(candidate)
		switch {
		case err == nil && !stat.IsDir():
			return candidate, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("stat %s: %w", candidate, err)
		}
	}
	if installed != "" && staging != "" {
		rel, err := filepath.Rel(staging, installed)
		if err != nil {
			return "", fmt.Errorf("relative path %s: %w", installed, err)
		}
		candidate := filepath.Join(installDir, rel)
		stat, err := os.Stat(candidate)
		switch {
		case err == nil && !stat.IsDir():
			return candidate, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("stat %s: %w", candidate, err)
		}
	}
	candidates, err := install.FindExecutables(ctx, installDir, filepath.Base(installDir))
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		return "", nil
	}
	return candidates[0].Path, nil
}

// Game binaries and packed data are never carried over: a file the new release
// dropped must stay dropped, otherwise the installation ends up mixing builds.
var engineExtensions = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".sys": true, ".drv": true,
	".pdb": true, ".pak": true, ".pck": true, ".assets": true, ".bundle": true,
	".bank": true, ".arc": true, ".vpk": true, ".rpf": true, ".cab": true, ".msi": true,
	".bin": true, ".dat": true, ".wad": true, ".sga": true, ".big": true, ".unity3d": true,
}

type carryReport struct {
	carried int64
	skipped int64
}

// carryOverExtras keeps user files that the new installation does not provide,
// so configs, saves and mods survive a full replacement. Прервавшийся перенос —
// ошибка: после неё вызывающий обязан оставить .previous нетронутым.
func carryOverExtras(ctx context.Context, previous, current string) (carryReport, error) {
	return carryOverLimited(ctx, previous, current, carryOverLimit)
}

func carryOverLimited(ctx context.Context, previous, current string, limit int64) (carryReport, error) {
	if previous == "" || current == "" {
		return carryReport{}, errEmptyInstallDir
	}
	var report carryReport
	buf := make([]byte, copyBufferSize)
	err := filepath.WalkDir(previous, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(previous, path)
		if err != nil {
			return fmt.Errorf("relative path %s: %w", path, err)
		}
		target := filepath.Join(current, rel)
		if _, err := os.Lstat(target); err == nil {
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", target, err)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return carrySymlink(path, target)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: нерегулярный файл (%s)", rel, d.Type())
		}
		if engineExtensions[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		if report.carried+info.Size() > limit {
			report.skipped += info.Size()
			slog.Warn("carry over limit reached", "file", rel, "bytes", info.Size(), "limit", limit)
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, target, buf); err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		report.carried += info.Size()
		return nil
	})
	if err != nil {
		return report, fmt.Errorf("scan previous install %s: %w", previous, err)
	}
	if report.carried > 0 {
		slog.Info("user files carried over", "bytes", report.carried, "path", current)
	}
	return report, nil
}

func carrySymlink(path, target string) error {
	dest, err := os.Readlink(path)
	if err != nil {
		return fmt.Errorf("readlink %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(dest, target); err != nil {
		return fmt.Errorf("symlink %s: %w", target, err)
	}
	return nil
}

func copyFile(src, dst string, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() {
		if err := in.Close(); err != nil {
			slog.Warn("close source file", "path", src, "error", err)
		}
	}()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.CopyBuffer(out, in, buf); err != nil {
		return errors.Join(err, out.Close(), removeFailedCopy(dst))
	}
	// .previous удаляется сразу после переноса, поэтому данные должны лежать
	// на диске, а не в кеше записи.
	if err := out.Sync(); err != nil {
		return errors.Join(err, out.Close(), removeFailedCopy(dst))
	}
	return out.Close()
}

func removeFailedCopy(dst string) error {
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove partial copy %s: %w", dst, err)
	}
	return nil
}

func isEmptyDir(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return true, err
	}
	return len(entries) == 0, nil
}

// discardTree is for cleanup where a leftover cannot affect the result.
func discardTree(path string) {
	if err := storage.RemoveTree(path); err != nil {
		slog.Warn("remove directory", "path", path, "error", err)
	}
}

// canonicalGameID resolves the catalog id usagestats expects. It returns ""
// when the game is not (or no longer) installed, which usagestats accepts as
// "no game id" rather than rejecting the event.
func (s *Service) canonicalGameID(gameID string) string {
	game, ok := s.installedGame(gameID)
	if !ok {
		return ""
	}
	return game.CanonicalGameID
}

// SetUsageRecorder wires the usage-stats sink. Nil clears it.
//
//wails:ignore
func (s *Service) SetUsageRecorder(rec func(usagestats.Event)) {
	s.mu.Lock()
	s.usageRecorder = rec
	s.mu.Unlock()
}

// recordUsage is nil-safe and never blocks the caller: usagestats.Record
// already validates and enqueues without blocking, so this only forwards.
func (s *Service) recordUsage(ev usagestats.Event) {
	s.mu.Lock()
	rec := s.usageRecorder
	s.mu.Unlock()
	if rec == nil {
		return
	}
	rec(ev)
}

// restoreJournalMetadata gives the card back the version it had when the
// journal was written. A card that names another folder since has nothing of
// that folder's to restore: it is left as it is, the files of the journal's
// folder are put back all the same, and the journal is done.
func (s *Service) restoreJournalMetadata(ctx context.Context, j SwapJournal) error {
	if j.Original == nil || s.library == nil {
		return nil
	}
	_, err := s.library.ApplyInstalledUpdate(ctx, *j.Original)
	if errors.Is(err, library.ErrFolderChanged) {
		slog.Warn("recover swap journal: the card names another folder, left as it is", "game", j.GameID, "kind", j.Kind, "folder", j.InstallDir, "error", err)
		return nil
	}
	return err
}
