package updates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"typhon/internal/download"
	"typhon/internal/library"
	"typhon/internal/sources"
	"typhon/internal/storage"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

var (
	errRepairUnavailable  = uierr.New("updates.repair_unavailable", "восстановление недоступно для этой установки")
	errVerifyStateUnsaved = uierr.New("updates.verify_state_unsaved", "the result of the file check could not be saved")
)

// emitVerify applies apply to the tracked verify state for gameID and, for
// every event but the transient progress ticks, persists it before emitting.
// A persist failure rolls the entry back (removing it if this call created
// it), marks the service degraded and skips the event entirely: emitting it
// anyway would tell the frontend a step completed when the disk state
// backing it never landed. The end of a run is the exception: it ends as
// endUnsavedLocked says.
func (s *Service) emitVerify(gameID, event string, apply func(*VerifyState)) VerifyState {
	s.mu.Lock()
	state, existed := s.verifications[gameID]
	before := VerifyState{GameID: gameID}
	if existed {
		before = *state
	} else {
		state = &VerifyState{GameID: gameID}
		s.verifications[gameID] = state
	}
	apply(state)
	if event != EventVerifyUpdated && event != EventRepairUpdated {
		if err := s.persistVerifyLocked(); err != nil {
			ended := *state
			if existed {
				*state = before
			} else {
				delete(s.verifications, gameID)
			}
			if runEnds(event) {
				payload := s.endUnsavedLocked(gameID, ended.Error, err)
				s.mu.Unlock()
				slog.Error("persist the end of a check", "game", gameID, "event", event, "runError", ended.Error, "error", err)
				payload = s.shownAfterEnd(payload)
				emit(event, payload)
				return payload
			}
			s.markDegradedLocked(err)
			s.mu.Unlock()
			slog.Error("persist verify state", "game", gameID, "error", err)
			return before
		}
		s.clearDegradedLocked()
	}
	snap := *state
	s.mu.Unlock()
	emit(event, snap)
	return snap
}

func (s *Service) GetVerifyState(gameID string) (VerifyState, error) {
	game, tracked := s.installedGame(gameID)
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.verifications[gameID]
	if !ok {
		return VerifyState{GameID: gameID, Method: MethodPending}, nil
	}
	if state.Running || state.Repairing {
		return *state, nil
	}
	if !tracked || !state.boundTo(game) {
		return VerifyState{GameID: gameID, Method: MethodPending}, nil
	}
	return *state, nil
}

// torrentVerdict reports whether a reuse report is a statement about the
// installed files. A torrent that carries an installer or an archive describes
// what the install was made from, not what it is, and a mapping that found no
// file on disk describes some other directory entirely.
func torrentVerdict(r download.ReuseReport) bool {
	if !r.Applicable {
		return false
	}
	return r.Layout != download.LayoutArchivePackage && r.Layout != download.LayoutInstallerPackage
}

// recordedMapping returns the layout the payload was actually written with,
// which is only meaningful when the download landed in the install directory
// itself rather than being unpacked into it.
func (s *Service) recordedMapping(game library.Game, release sources.Release) *bool {
	if s.downloads == nil || game.SourceDownloadID == "" {
		return nil
	}
	d, err := s.downloads.Get(game.SourceDownloadID)
	if err != nil {
		return nil
	}
	if !strings.EqualFold(d.InfoHash, release.InfoHash) {
		return nil
	}
	if !strings.EqualFold(filepath.Clean(d.Destination), filepath.Clean(game.InstallDir)) {
		return nil
	}
	flat := d.Flat
	return &flat
}

func (s *Service) torrentIdentity(game library.Game) (sources.Release, bool) {
	if s.releases == nil || game.ReleaseID == "" {
		return sources.Release{}, false
	}
	release, ok := s.releases.FindRelease(game.ReleaseID)
	if !ok || release.Kind == sources.KindPatch || release.InfoHash == "" || release.SourceID != game.SourceID ||
		release.DistributionID != game.DistributionID || releaseVersion(release) != game.Version {
		return sources.Release{}, false
	}
	return release, true
}

// VerifyGame checks the installed files against the torrent the game came from,
// falling back to a stored manifest whenever the torrent describes something
// other than what sits in the install directory.
func (s *Service) VerifyGame(gameID string) error {
	game, ok := s.installedGame(gameID)
	if !ok {
		return errNotTracked
	}
	if game.InstallDir == "" {
		return errEmptyInstallDir
	}
	if s.running(gameID) {
		return errGameRunning
	}
	if stat, err := os.Stat(game.InstallDir); err != nil || !stat.IsDir() {
		return errNoIdentity
	}
	release, hasTorrent := s.torrentIdentity(game)
	manifest, hasManifest, err := s.store.loadManifest(gameID)
	if err != nil {
		return fmt.Errorf("load manifest %s: %w", gameID, err)
	}
	// Recovery can restore the previous release after the next manifest was saved.
	hasManifest = hasManifest && manifest.GameID == game.ID && manifest.ReleaseID == game.ReleaseID && manifest.Version == game.Version
	ctx, started := s.beginJobOf(gameID, jobVerify)
	if !started {
		return errBusy
	}
	if !hasTorrent && !hasManifest {
		defer s.finishJob(gameID)
		s.emitVerify(gameID, EventVerifyCompleted, func(v *VerifyState) {
			*v = unavailableState(game)
		})
		return errNoIdentity
	}

	go func() {
		defer s.finishJob(gameID)
		s.verify(ctx, game, release, hasTorrent, manifest, hasManifest)
	}()
	return nil
}

func (s *Service) verify(
	ctx context.Context,
	game library.Game,
	release sources.Release,
	hasTorrent bool,
	manifest FileManifest,
	hasManifest bool,
) {
	started := time.Now()
	before := s.verifyBefore(game.ID)
	method := MethodManifest
	if hasTorrent {
		method = MethodTorrent
	}
	s.emitVerify(game.ID, EventVerifyStarted, func(v *VerifyState) {
		*v = VerifyState{GameID: game.ID, Method: method, Running: true}
	})
	s.recordUsage(usagestats.Event{
		Type:       usagestats.TypeVerifyStarted,
		Timestamp:  time.Now(),
		Properties: usagestats.Properties{GameID: game.CanonicalGameID},
	})
	if hasTorrent && s.downloads != nil {
		report, err := s.inspectInstall(ctx, game, release)
		switch {
		case ctx.Err() != nil:
			s.recordVerifyFailure(game.CanonicalGameID, started, terminalCause(ctx, err))
			s.settleStopped(game, EventVerifyCompleted, before)
			return
		case err != nil && !hasManifest:
			s.recordVerifyFailure(game.CanonicalGameID, started, err)
			s.failVerify(ctx, game, MethodTorrent, err)
			return
		case err != nil:
			slog.Warn("torrent verify unavailable", "game", game.ID, "error", err)
		case torrentVerdict(report):
			s.applyReuseReport(game, report, started)
			slog.Info("game verified", "game", game.ID, "matched", report.MatchedBytes,
				"missing", report.MissingBytes, "badPieces", report.BadPieces)
			return
		default:
			slog.Info("torrent does not describe install", "game", game.ID,
				"layout", report.Layout, "present", report.PresentFiles, "files", len(report.Files))
		}
	}
	if hasManifest {
		s.verifyByManifest(ctx, game, manifest, started, before)
		return
	}
	s.emitVerify(game.ID, EventVerifyCompleted, func(v *VerifyState) {
		*v = unavailableState(game)
	})
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeVerifyCompleted,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID:          game.CanonicalGameID,
			DurationSeconds: int64(time.Since(started).Seconds()),
		},
	})
}

func unavailableState(game library.Game) VerifyState {
	return VerifyState{
		GameID:     game.ID,
		Method:     MethodUnavailable,
		ReleaseID:  game.ReleaseID,
		Version:    game.Version,
		InstallDir: game.InstallDir,
	}
}

func (s *Service) inspectInstall(
	ctx context.Context,
	game library.Game,
	release sources.Release,
) (download.ReuseReport, error) {
	source := ""
	if len(release.URIs) > 0 {
		source = release.URIs[0]
	}
	last := time.Time{}
	return s.downloads.InspectReuse(ctx, download.ReuseRequest{
		Source:   source,
		InfoHash: release.InfoHash,
		Path:     game.InstallDir,
		Flat:     s.recordedMapping(game, release),
	}, func(p download.VerifyProgress) {
		now := time.Now()
		if now.Sub(last) < verifyEventEvery && p.ProcessedBytes < p.TotalBytes {
			return
		}
		last = now
		s.emitVerify(game.ID, EventVerifyUpdated, func(v *VerifyState) {
			v.Progress = ratio(p.ProcessedBytes, p.TotalBytes)
			v.ProcessedBytes = p.ProcessedBytes
			v.CurrentFile = p.CurrentFile
			v.TotalBytes = p.TotalBytes
		})
	})
}

// terminalCause reports the cause a terminal usage event should carry. A
// cancelled ctx wins over whatever error the aborted step happened to return,
// so cancellation lands as error_code "cancelled" instead of being dropped:
// every *_started needs a terminal event, or started counts stop adding up.
func terminalCause(ctx context.Context, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return cause
}

// recordVerifyFailure emits usagestats.TypeVerifyFailed. Cancellation is
// reported too, with error_code "cancelled", so it stays distinguishable from
// a real failure without leaving verify_started unanswered.
func (s *Service) recordVerifyFailure(canonicalID string, started time.Time, cause error) {
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeVerifyFailed,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID:          canonicalID,
			DurationSeconds: int64(time.Since(started).Seconds()),
			ErrorCode:       usagestats.Classify(cause),
		},
	})
}

func (s *Service) failVerify(ctx context.Context, game library.Game, method VerifyMethod, cause error) {
	s.emitVerify(game.ID, EventVerifyCompleted, func(v *VerifyState) {
		*v = VerifyState{
			GameID: game.ID, Method: method,
			ReleaseID: game.ReleaseID, Version: game.Version, InstallDir: game.InstallDir,
		}
		if ctx.Err() == nil && cause != nil {
			if uierr.Code(cause) == "" {
				cause = uierr.Wrap("updates.verify_failed", cause)
			}
			v.Error = cause.Error()
		}
	})
}

func (s *Service) applyReuseReport(game library.Game, report download.ReuseReport, started time.Time) {
	now := time.Now()
	damaged := report.MissingFiles > 0 || report.BadPieces > 0
	s.emitVerify(game.ID, EventVerifyCompleted, func(v *VerifyState) {
		*v = VerifyState{
			GameID:          game.ID,
			Method:          MethodTorrent,
			Progress:        1,
			ProcessedBytes:  report.TotalBytes,
			Ratio:           ratio(report.MatchedBytes, report.TotalBytes),
			TotalBytes:      report.TotalBytes,
			OkBytes:         report.MatchedBytes,
			MissingFiles:    report.MissingFiles,
			CorruptedPieces: report.BadPieces,
			Repairable:      damaged,
			Flat:            report.Flat,
			Layout:          string(report.Layout),
			InfoHash:        report.InfoHash,
			ReleaseID:       game.ReleaseID,
			Version:         game.Version,
			InstallDir:      game.InstallDir,
			CheckedAt:       &now,
		}
	})
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeVerifyCompleted,
		Timestamp: now,
		Properties: usagestats.Properties{
			GameID:          game.CanonicalGameID,
			DurationSeconds: int64(now.Sub(started).Seconds()),
		},
	})
}

func (s *Service) verifyByManifest(
	ctx context.Context,
	game library.Game,
	manifest FileManifest,
	started time.Time,
	before verifyBefore,
) {
	s.emitVerify(game.ID, EventVerifyUpdated, func(v *VerifyState) {
		v.Method = MethodManifest
		v.Running = true
		v.Progress = 0
		v.CurrentFile = ""
		v.Issues = nil
		v.Extra = nil
		v.Error = ""
	})
	last := time.Time{}
	result, err := VerifyManifest(ctx, game.InstallDir, manifest, func(p Progress) {
		now := time.Now()
		if now.Sub(last) < verifyEventEvery && p.ProcessedBytes < p.TotalBytes {
			return
		}
		last = now
		s.emitVerify(game.ID, EventVerifyUpdated, func(v *VerifyState) {
			v.Progress = ratio(p.ProcessedBytes, p.TotalBytes)
			v.ProcessedBytes = p.ProcessedBytes
			v.CurrentFile = p.CurrentFile
			v.TotalBytes = p.TotalBytes
		})
	})
	if err != nil {
		s.recordVerifyFailure(game.CanonicalGameID, started, terminalCause(ctx, err))
		if ctx.Err() != nil {
			s.settleStopped(game, EventVerifyCompleted, before)
			return
		}
		s.failVerify(ctx, game, MethodManifest, err)
		return
	}
	now := time.Now()
	s.emitVerify(game.ID, EventVerifyCompleted, func(v *VerifyState) {
		*v = VerifyState{
			GameID:          game.ID,
			Method:          MethodManifest,
			Progress:        1,
			ProcessedBytes:  result.TotalBytes,
			Ratio:           result.Ratio(),
			TotalBytes:      result.TotalBytes,
			OkBytes:         result.OkBytes,
			MissingFiles:    result.Count(IssueMissing),
			CorruptedPieces: result.Count(IssueCorrupted, IssueSize),
			UnreadableFiles: result.Count(IssueUnreadable),
			Issues:          result.Issues,
			Extra:           result.Extra,
			ReleaseID:       game.ReleaseID,
			Version:         game.Version,
			InstallDir:      game.InstallDir,
			CheckedAt:       &now,
		}
	})
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeVerifyCompleted,
		Timestamp: now,
		Properties: usagestats.Properties{
			GameID:          game.CanonicalGameID,
			DurationSeconds: int64(now.Sub(started).Seconds()),
		},
	})
	slog.Info("game verified against manifest", "game", game.ID,
		"ok", result.OkFiles, "issues", len(result.Issues), "extra", len(result.Extra))
}

// RepairGame downloads only the pieces that no longer match the release torrent.
func (s *Service) RepairGame(gameID string) error {
	game, ok := s.installedGame(gameID)
	if !ok {
		return errNotTracked
	}
	if s.running(gameID) {
		return errGameRunning
	}
	if s.downloads == nil {
		return errNoDownloads
	}
	release, hasTorrent := s.torrentIdentity(game)
	if !hasTorrent {
		return errRepairUnavailable
	}
	state, err := s.GetVerifyState(gameID)
	if err != nil {
		return err
	}
	if state.Method != MethodTorrent || !state.Repairable {
		return errRepairUnavailable
	}
	if !strings.EqualFold(state.InfoHash, release.InfoHash) {
		return errRepairUnavailable
	}
	if state.Layout == string(download.LayoutArchivePackage) || state.Layout == string(download.LayoutInstallerPackage) {
		return errRepairUnavailable
	}

	ctx, started := s.beginJobOf(gameID, jobRepair)
	if !started {
		return errBusy
	}
	releaseFolder, err := s.holdGameFolder(gameID)
	if err != nil {
		s.finishJob(gameID)
		return err
	}
	go func() {
		defer s.finishJob(gameID)
		defer releaseFolder()
		s.repair(ctx, game, release, state.Flat)
	}()
	return nil
}

// repair writes corrected torrent pieces directly into the live install, the
// same as applyTorrentReuse, so it takes the same journaled full backup
// first (invariant 15). Unlike an update, a successful repair does not
// change the installed version, so the backup is only a crash safety net:
// on success it is discarded rather than remembered as a rollback target,
// which would otherwise silently replace a real prior-version rollback the
// user could still want.
func (s *Service) repair(ctx context.Context, game library.Game, release sources.Release, flat bool) {
	started := time.Now()
	before := s.verifyBefore(game.ID)
	s.emitVerify(game.ID, EventRepairStarted, func(v *VerifyState) {
		v.Repairing = true
		v.Progress = 0
		v.Error = ""
	})
	s.recordUsage(usagestats.Event{
		Type:       usagestats.TypeRepairStarted,
		Timestamp:  time.Now(),
		Properties: usagestats.Properties{GameID: game.CanonicalGameID},
	})

	previous, err := s.backupInPlaceSuffix(ctx, game.ID, game.InstallDir, game.Version, ".repair")
	if err != nil {
		s.recordRepairFailure(game.CanonicalGameID, started, terminalCause(ctx, err))
		if ctx.Err() != nil {
			// The copy is removed and no journal written: the game folder is
			// as it was.
			s.settleStopped(game, EventRepairCompleted, before)
			return
		}
		s.failRepair(game.ID, err)
		return
	}

	source := ""
	if len(release.URIs) > 0 {
		source = release.URIs[0]
	}
	task, err := s.downloads.AddTask(ctx, download.AddRequest{
		Source:      source,
		InfoHash:    release.InfoHash,
		Destination: game.InstallDir,
		Name:        game.Title,
		Flat:        flat,
		InPlace:     true,
		Verify:      true,
		Origin: download.Origin{
			ReleaseID:         release.ID,
			SourceID:          release.SourceID,
			DistributionID:    release.DistributionID,
			ReleaseUploadedAt: release.UploadedAt,
			GameID:            game.CanonicalGameID,
			Version:           releaseVersion(release),
			Purpose:           download.PurposeRepair,
			LibraryID:         game.ID,
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			s.stopRepair(ctx, game, before, started, "", previous)
			return
		}
		undo := s.undoSwapAndClear(game.ID, game.InstallDir, previous)
		s.recordRepairFailure(game.CanonicalGameID, started, err)
		s.failRepair(game.ID, undone(err, undo))
		return
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.stopRepair(ctx, game, before, started, task.ID, previous)
			return
		case <-ticker.C:
		}
		current, err := s.downloads.Get(task.ID)
		if err == nil && current.Deleting() {
			err = errDownloadDeleting
		}
		if err != nil {
			s.failActiveRepair(ctx, game, started, task.ID, previous, errDownloadFailed)
			return
		}
		s.emitVerify(game.ID, EventRepairUpdated, func(v *VerifyState) {
			v.Progress = current.Progress
			v.CurrentFile = ""
		})
		switch current.Status {
		case download.StatusCompleted:
			s.finishRepairOK(game, started, release.ID, previous)
			return
		case download.StatusFailed:
			s.failActiveRepair(ctx, game, started, task.ID, previous, errors.New(current.Error))
			return
		}
	}
}

func (s *Service) finishRepairOK(game library.Game, started time.Time, releaseID, previous string) {
	if err := s.clearJournal(game.ID); err != nil {
		s.recordRepairFailure(game.CanonicalGameID, started, err)
		s.failRepair(game.ID, err)
		return
	}
	discardTree(previous)
	now := time.Now()
	s.emitVerify(game.ID, EventRepairCompleted, func(v *VerifyState) {
		v.Repairing = false
		v.Repairable = false
		v.Progress = 1
		v.Ratio = 1
		v.OkBytes = v.TotalBytes
		v.MissingFiles = 0
		v.CorruptedPieces = 0
		v.Issues = nil
		v.Error = ""
		v.CheckedAt = &now
	})
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeRepairCompleted,
		Timestamp: now,
		Properties: usagestats.Properties{
			GameID:          game.CanonicalGameID,
			DurationSeconds: int64(now.Sub(started).Seconds()),
		},
	})
	slog.Info("game repaired", "game", game.ID, "release", releaseID)
}

// The engine must stop writing before its files can be replaced. A failed
// stop leaves the journal and copy in place for the next startup.
func (s *Service) failActiveRepair(ctx context.Context, game library.Game, started time.Time, taskID, previous string, cause error) {
	if err := s.stopRepairDownload(taskID); err != nil {
		s.recordRepairFailure(game.CanonicalGameID, started, err)
		s.failRepair(game.ID, err)
		return
	}
	undo := s.undoSwapAndClear(game.ID, game.InstallDir, previous)
	s.recordRepairFailure(game.CanonicalGameID, started, terminalCause(ctx, cause))
	s.failRepair(game.ID, undone(cause, undo))
}

// recordRepairFailure emits usagestats.TypeRepairFailed. Cancellation is
// reported too, with error_code "cancelled", so it stays distinguishable from
// a real failure without leaving repair_started unanswered.
func (s *Service) recordRepairFailure(canonicalID string, started time.Time, cause error) {
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeRepairFailed,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID:          canonicalID,
			DurationSeconds: int64(time.Since(started).Seconds()),
			ErrorCode:       usagestats.Classify(cause),
		},
	})
}

// failRepair ends a repair that failed. A stopped one ends through
// settleStopped instead, so the cause is always written: an empty error here
// would read as a finished repair.
func (s *Service) failRepair(gameID string, cause error) {
	s.emitVerify(gameID, EventRepairCompleted, func(v *VerifyState) {
		v.Repairing = false
		v.Progress = 0
		if cause != nil {
			v.Error = cause.Error()
		}
	})
}

// stopRepair ends a repair stopped after its copy was set aside: the download
// is stopped, the copy goes back in place of what the download wrote and the
// journal is cleared, and only then is the run reported stopped. A put-back
// that fails is an error and keeps the journal for the next start.
func (s *Service) stopRepair(
	ctx context.Context,
	game library.Game,
	before verifyBefore,
	started time.Time,
	taskID, previous string,
) {
	if err := s.putBackRepair(game.ID, game.InstallDir, taskID, previous); err != nil {
		err = fmt.Errorf("%w: %w", errPutBackFailed, err)
		slog.Error("put a stopped repair back", "game", game.ID, "error", err)
		s.recordRepairFailure(game.CanonicalGameID, started, err)
		s.failRepair(game.ID, err)
		return
	}
	s.recordRepairFailure(game.CanonicalGameID, started, ctx.Err())
	s.settleStopped(game, EventRepairCompleted, before)
}

func (s *Service) putBackRepair(gameID, installDir, taskID, previous string) error {
	if taskID != "" {
		if err := s.stopRepairDownload(taskID); err != nil {
			return fmt.Errorf("stop the repair download: %w", err)
		}
	}
	kept, err := storage.Exists(previous)
	if err != nil {
		return fmt.Errorf("look at the copy set aside: %w", err)
	}
	if !kept {
		return fmt.Errorf("the copy set aside is missing: %s", previous)
	}
	if err := restoreDirectories(installDir, previous); err != nil {
		return fmt.Errorf("move the copy back: %w", err)
	}
	if err := s.clearJournal(gameID); err != nil {
		return fmt.Errorf("clear the repair journal: %w", err)
	}
	return nil
}

// verifyBefore is the verify state a run started from: a stopped run puts it
// back as if it had never started.
type verifyBefore struct {
	state   VerifyState
	existed bool
}

func (s *Service) verifyBefore(gameID string) verifyBefore {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.verifications[gameID]; ok {
		return verifyBefore{state: *v, existed: true}
	}
	return verifyBefore{}
}

// settleStopped ends a stopped check or repair: the verify state goes back to
// what it was before the run, in memory and on disk, and event tells the
// window the run stopped, with that verdict as GetVerifyState would give it.
// A persist failure ends the run as endUnsavedLocked says.
func (s *Service) settleStopped(game library.Game, event string, before verifyBefore) {
	s.mu.Lock()
	current, had := s.verifications[game.ID]
	var during VerifyState
	if had {
		during = *current
	}
	if before.existed {
		restored := before.state
		restored.Running, restored.Repairing = false, false
		s.verifications[game.ID] = &restored
	} else {
		delete(s.verifications, game.ID)
	}
	if err := s.persistVerifyLocked(); err != nil {
		if had {
			s.verifications[game.ID] = &during
		} else {
			delete(s.verifications, game.ID)
		}
		payload := s.endUnsavedLocked(game.ID, "", err)
		s.mu.Unlock()
		slog.Error("persist the end of a stopped check", "game", game.ID, "event", event, "error", err)
		emit(event, s.shownAfterEnd(payload))
		return
	}
	s.clearDegradedLocked()
	payload := VerifyState{GameID: game.ID, Method: MethodPending}
	if before.existed && before.state.boundTo(game) {
		payload = before.state
	}
	payload.Running, payload.Repairing, payload.Stopped = false, false, true
	s.mu.Unlock()
	emit(event, payload)
}

// runEnds says whether event ends a check or a repair: the window hears
// nothing more of the run after it.
func runEnds(event string) bool {
	return event == EventVerifyCompleted || event == EventRepairCompleted
}

// endUnsavedLocked ends a check or a repair whose end could not be saved, and
// returns the payload of the event that tells the window. The run is over, so
// memory cannot keep it running until some later save: the window's Stop would
// stay dead until a restart. The game's entry becomes what the next start reads
// from the state file (the entry saved last, Running and Repairing cleared),
// and the payload is that entry with the run's own error, if it had one,
// joined before errVerifyStateUnsaved, so the player reads why the run failed
// first. This is the
// documented exception to I-1...I-3: memory and disk then differ only by the
// Running or Repairing the file may still hold, which the next start clears
// anyway. The file is read under s.mu, as it is written, so no other save
// lands between the read and the reset. When it cannot be read, the start
// fails on it too, and the entry as it stood before this end stands in.
func (s *Service) endUnsavedLocked(gameID, runError string, cause error) VerifyState {
	s.markDegradedLocked(cause)
	saved, found := VerifyState{}, false
	list, err := s.store.loadVerifications()
	if err != nil {
		slog.Error("read the saved verify state", "game", gameID, "error", err)
		if current, ok := s.verifications[gameID]; ok {
			saved, found = *current, true
		}
	}
	for _, v := range list {
		if v.GameID == gameID {
			saved, found = v, true
			break
		}
	}
	payload := VerifyState{GameID: gameID, Method: MethodPending}
	if found {
		saved.Running, saved.Repairing, saved.Stopped = false, false, false
		s.verifications[gameID] = &saved
		payload = saved
	} else {
		delete(s.verifications, gameID)
	}
	var run error
	if runError != "" {
		run = errors.New(runError)
	}
	payload.Error = errors.Join(run, fmt.Errorf("%w: %w", errVerifyStateUnsaved, cause)).Error()
	return payload
}

// shownAfterEnd is the payload of an unsaved end as GetVerifyState answers
// for the game right after: a verdict for another installation reads as
// pending, and only the error is the event's own. The library is asked outside
// s.mu, as GetVerifyState asks it.
func (s *Service) shownAfterEnd(payload VerifyState) VerifyState {
	game, tracked := s.installedGame(payload.GameID)
	if !tracked || !payload.boundTo(game) {
		return VerifyState{GameID: payload.GameID, Method: MethodPending, Error: payload.Error}
	}
	return payload
}

// BuildManifest records hashes of a controlled installation so that it can be
// verified later even without torrent metadata.
func (s *Service) BuildManifest(gameID string) error {
	game, ok := s.installedGame(gameID)
	if !ok {
		return errNotTracked
	}
	if game.InstallDir == "" {
		return errEmptyInstallDir
	}
	if s.running(gameID) {
		return errGameRunning
	}
	ctx, started := s.beginJob(gameID)
	if !started {
		return errBusy
	}
	go func() {
		defer s.finishJob(gameID)
		s.runManifest(ctx, game)
	}()
	return nil
}

// runManifest hashes an installation and stores the result. A failure leaves
// the game without a manifest and says so in the verify state: the caller keeps
// whatever it was doing, but nothing may claim the installation is described.
func (s *Service) runManifest(ctx context.Context, game library.Game) {
	if game.InstallDir == "" {
		s.failVerify(ctx, game, MethodManifest, errEmptyInstallDir)
		return
	}
	s.emitVerify(game.ID, EventVerifyStarted, func(v *VerifyState) {
		*v = VerifyState{GameID: game.ID, Method: MethodManifest, Running: true}
	})
	last := time.Time{}
	manifest, err := BuildManifest(ctx, game.InstallDir, func(p Progress) {
		now := time.Now()
		if now.Sub(last) < verifyEventEvery && p.ProcessedBytes < p.TotalBytes {
			return
		}
		last = now
		s.emitVerify(game.ID, EventVerifyUpdated, func(v *VerifyState) {
			v.Progress = ratio(p.ProcessedBytes, p.TotalBytes)
			v.CurrentFile = p.CurrentFile
			v.TotalBytes = p.TotalBytes
		})
	})
	if err != nil {
		s.failVerify(ctx, game, MethodManifest, err)
		return
	}
	manifest.GameID = game.ID
	manifest.ReleaseID = game.ReleaseID
	manifest.Version = game.Version
	if err := s.store.saveManifest(manifest); err != nil {
		s.failVerify(ctx, game, MethodManifest, uierr.Wrap("updates.manifest_unsaved", err))
		return
	}
	now := time.Now()
	s.emitVerify(game.ID, EventVerifyCompleted, func(v *VerifyState) {
		*v = VerifyState{
			GameID:         game.ID,
			Method:         MethodManifest,
			Progress:       1,
			ProcessedBytes: manifest.TotalSize,
			Ratio:          1,
			TotalBytes:     manifest.TotalSize,
			OkBytes:        manifest.TotalSize,
			ReleaseID:      game.ReleaseID,
			Version:        game.Version,
			InstallDir:     game.InstallDir,
			CheckedAt:      &now,
		}
	})
	slog.Info("manifest built", "game", game.ID, "files", len(manifest.Entries))
}

func (s *Service) stopRepairDownload(id string) error {
	if stopper, ok := s.downloads.(interface{ StopAndWait(string) error }); ok {
		return stopper.StopAndWait(id)
	}
	return s.downloads.Cancel(id)
}
