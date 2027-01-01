package relocate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"typhon/internal/dialogtext"
	"typhon/internal/download"
	"typhon/internal/handoffgate"
	"typhon/internal/hashdir"
	"typhon/internal/history"

	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/storage"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventStarted   = "move:started"
	EventProgress  = "move:progress"
	EventCompleted = "move:completed"
	EventFailed    = "move:failed"
	EventCancelled = "move:cancelled"
	EventDegraded  = "move:degraded"

	progressThrottle = 250 * time.Millisecond
)

// DegradedStatus is the move:degraded event payload, the shape of
// download.DegradedStatus: Code is the first uierr code of the failure, empty
// when it has none.
type DegradedStatus = storage.DegradedStatus

// busyChecker matches internal/install.Service.Busy and
// internal/updates.Service.Busy.
type busyChecker interface{ Busy(gameID string) bool }

type installGuard interface {
	busyChecker
	ReserveMove(...string) (func(), error)
}

type libraryOps interface {
	Find(id string) (library.Game, error)
	GetGames() []library.Game
	GetInstalledGames() []library.Game
	IsRunning(id string) bool
	CheckRelocatable(id string) error
	FolderNeighbours(id string) ([]library.FolderNeighbour, error)
	BeginMove(id string, copies ...string) (func(), error)
	BeginRecovery(id, source string, copies ...string) (func(), error)
	BeginCopyRemoval(id, live, spare string) (func(), error)
	Relocate(id, newInstallDir string) (library.Game, error)
}

type downloadOps interface {
	ByOrigin(gameID string, purpose download.Purpose) []download.Download
	ReserveMoveFolders(copyDir, liveDir string) (func(), error)
	ReserveLibraryMove(recovering bool) (func(), error)
	Repoint(ctx context.Context, oldRoot, newRoot string) error
}

type settingsOps interface {
	GetSettings() settings.Settings
	ProposeLibraryPath(parent string) (string, error)
	Update(func(*settings.Settings) error) (settings.Settings, error)
}

type Service struct {
	mu      sync.Mutex
	st      *store
	jobs    []Job
	running map[string]context.CancelFunc
	done    map[string]chan struct{}
	lastTx  map[string]time.Time

	settings settingsOps
	lib      libraryOps
	dl       downloadOps
	inst     installGuard
	upd      busyChecker

	historyRecord func(history.Record) error

	status DegradedStatus

	// afterItem is a test-only hook, invoked synchronously right after a
	// library-move queue item settles, so tests can call Cancel exactly
	// between two items without a sleep-based poll.
	afterItem func(Job)

	ctx     context.Context
	cancel  context.CancelFunc
	closing bool
	wg      sync.WaitGroup
	// recovering is set while the startup's recoverJobs runs.
	recovering bool

	// reservedStaging holds the staging folders that are being deleted from
	// outside; a move may not copy into one of them.
	reservedStaging map[string]int
	copyRemovals    int
}

const stagingSuffix = ".staging"

func NewService(set settingsOps, lib libraryOps, dl downloadOps, inst installGuard, upd busyChecker) (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	return NewServiceAt(dir, set, lib, dl, inst, upd)
}

//wails:ignore
func NewServiceAt(dir string, set settingsOps, lib libraryOps, dl downloadOps, inst installGuard, upd busyChecker) (*Service, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("moves state dir unavailable")
	}
	st := newStore(dir)
	jobs, err := st.loadJournal()
	if err != nil {
		return nil, err
	}
	return &Service{
		st:       st,
		jobs:     jobs,
		running:  map[string]context.CancelFunc{},
		done:     map[string]chan struct{}{},
		lastTx:   map[string]time.Time{},
		settings: platform.OptionalService(set),
		lib:      platform.OptionalService(lib),
		dl:       platform.OptionalService(dl),
		inst:     inst,
		upd:      upd,
	}, nil
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "relocate", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.recovering = true
	// Snapshot before opening the service to moves from this session.
	jobs := cloneJobs(s.jobs)
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			s.recovering = false
			s.mu.Unlock()
		}()
		s.recoverJobs(s.ctx, jobs)
	}()
	return nil
}

// WorkRunning reports whether a move runs now: one started by MoveGame or
// MoveLibrary that has not reached a terminal stage, or the startup's
// recovery of interrupted moves. The self-update asks it before it quits the
// launcher, whose shutdown cancels a move and waits for it to stop. A move
// left in the journal for a later start is not running.
//
//wails:ignore
func (s *Service) WorkRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.running) > 0 || s.recovering || s.copyRemovals > 0
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("relocate") {
		return nil
	}
	s.mu.Lock()
	s.closing = true
	cancel := s.cancel
	for _, c := range s.running {
		c()
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	return nil
}

//wails:ignore
func (s *Service) SetHistoryRecorder(fn func(history.Record) error) {
	s.mu.Lock()
	s.historyRecord = fn
	s.mu.Unlock()
}

func (s *Service) List() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j.clone())
	}
	return out
}

func (s *Service) SelectTargetFolder(language string) (string, error) {
	labels := dialogtext.For(language)
	app := application.Get()
	if app == nil {
		return "", uierr.New("relocate.dialog_unavailable", "диалог недоступен")
	}
	dialog := app.Dialog.OpenFile().
		SetTitle(labels.TargetFolder).
		SetMessage(labels.TargetFolder).
		CanChooseDirectories(true).
		CanChooseFiles(false)
	path, err := dialogtext.Selection(dialog.PromptForSingleSelection())
	if err != nil {
		slog.Warn("select target folder", "error", err)
		return "", err
	}
	return path, nil
}

func (s *Service) Cancel(jobID string) error {
	s.mu.Lock()
	cancel, ok := s.running[jobID]
	s.mu.Unlock()
	if !ok {
		return ErrJobNotFound
	}
	cancel()
	return nil
}

// context returns the service's running context, or an error once the
// service has not started yet or is shutting down. There is no fallback to
// context.Background: a caller before ServiceStartup or after
// ServiceShutdown is a programming error, not a state to paper over.
func (s *Service) context() (context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return nil, uierr.New("relocate.shutting_down", "операция переноса недоступна: сервис завершает работу")
	}
	if s.ctx == nil {
		return nil, uierr.New("relocate.not_ready", "операция переноса недоступна: сервис ещё не запущен")
	}
	return s.ctx, nil
}

func newID() string {
	return storage.NewID("m")
}

// --- journal bookkeeping -----------------------------------------------

func (s *Service) findJobLocked(id string) *Job {
	for i := range s.jobs {
		if s.jobs[i].ID == id {
			return &s.jobs[i]
		}
	}
	return nil
}

func (s *Service) persistJournalLocked() error {
	return s.st.saveJournal(s.jobs)
}

func (s *Service) jobSnapshot(id string) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.findJobLocked(id)
	if job == nil {
		return Job{}, ErrJobNotFound
	}
	return job.clone(), nil
}

// registerJob appends job to the journal and persists it. The conflict
// check against every other active job happens inside the same critical
// section as the append: checkBusy (external systems) and this check
// (relocate's own in-flight jobs) run at different times relative to the
// caller, but nothing can observe "no conflict" here and then have a
// second registerJob call slip a colliding job in before this one's append
// — that gap is exactly the TOCTOU invariant 17 forbids.
func (s *Service) registerJob(job Job) error {
	s.mu.Lock()
	ended, err := s.registerLocked(job)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	emitRegistered(job, ended)
	return nil
}

// registerLocked is registerJob's check and append, under s.mu. It returns
// the jobs the new one ended, for emitRegistered.
func (s *Service) registerLocked(job Job) ([]Job, error) {
	if s.closing {
		return nil, uierr.New("relocate.shutting_down", "операция переноса недоступна: сервис завершает работу")
	}
	if err := s.conflictsLocked(job.Scope, job.GameID, job.Source, job.Target); err != nil {
		return nil, err
	}
	if job.Scope == ScopeLibrary {
		if err := s.libraryConflictLocked(); err != nil {
			return nil, err
		}
	}
	previous := cloneJobs(s.jobs)
	ended := s.supersedeLocked(job.GameID, job.ID, job.Source)
	if job.Scope == ScopeLibrary {
		ended = append(ended, s.supersedeLibraryLocked(job.ID)...)
	}
	s.jobs = append(s.jobs, job)
	if err := s.persistJournalLocked(); err != nil {
		s.jobs = previous
		return nil, err
	}
	return ended, nil
}

func emitRegistered(job Job, ended []Job) {
	for _, old := range ended {
		platform.Emit(EventFailed, old)
	}
	platform.Emit(EventStarted, job.clone())
}

// supersedeLocked ends every resumable failed move of gameID but keep, as a
// recovery ends a move whose card moved on: a new move of the game starts
// from source, the folder its card names, and the old move must never resume
// over it. The caller writes the journal with the new move in the same
// persist and restores the jobs it saved before this call when that fails.
// It returns the ended jobs for their events.
func (s *Service) supersedeLocked(gameID, keep, source string) []Job {
	switch gameID {
	case "", itemDownloads, itemScreenshots, itemSettings:
		return nil
	}
	var ended []Job
	for i := range s.jobs {
		j := &s.jobs[i]
		if j.ID == keep || j.GameID != gameID || j.Orphaned || j.Stage != StageFailed || !resumable(j.FailedAt) {
			continue
		}
		endForCard(j, j.FailedAt == StageCleanup || platform.SamePath(source, j.Target), ErrMovedOn)
		j.UpdatedAt = time.Now()
		ended = append(ended, j.clone())
	}
	return ended
}

// supersedeLibraryLocked ends, for good, every failed library move whose
// downloads, screenshots or settings item waits to be resumed when a new
// library move starts: resumed after it, the old move would take the library back to its
// own root. Nothing is deleted. A game item is the game's own (supersedeLocked
// when the new move reaches the game). Same journal write as registerLocked.
func (s *Service) supersedeLibraryLocked(keep string) []Job {
	var ended []Job
	for i := range s.jobs {
		j := &s.jobs[i]
		if j.ID == keep || j.Scope != ScopeLibrary || gameItem(j.GameID) || j.Orphaned || j.Stage != StageFailed || !resumable(j.FailedAt) {
			continue
		}
		j.Error = fmt.Errorf("%w: a later library move replaced this one", ErrLibraryMovedOn).Error()
		j.FailedAt = ""
		j.UpdatedAt = time.Now()
		ended = append(ended, j.clone())
	}
	return ended
}

// startGameItem makes a game the current item of a library move, as mutate
// says, and ends that game's resumable failed moves in the same journal write
// (see supersedeLocked).
func (s *Service) startGameItem(jobID string, mutate func(*Job)) error {
	s.mu.Lock()
	job := s.findJobLocked(jobID)
	if job == nil {
		s.mu.Unlock()
		return ErrJobNotFound
	}
	previous := cloneJobs(s.jobs)
	mutate(job)
	job.Stage = StagePrepare
	job.UpdatedAt = time.Now()
	snap := job.clone()
	ended := s.supersedeLocked(snap.GameID, jobID, snap.Source)
	if err := s.persistJournalLocked(); err != nil {
		s.jobs = previous
		s.status.Mark(err)
		status := s.status
		s.mu.Unlock()
		platform.Emit(EventDegraded, status)
		return fmt.Errorf("persist move transition: %w", err)
	}
	s.status.Clear()
	s.mu.Unlock()
	for _, old := range ended {
		platform.Emit(EventFailed, old)
	}
	platform.Emit(EventProgress, snap)
	return nil
}

func jobActiveStage(stage Stage) bool {
	return stage != StageFailed && stage != StageCancelled
}

// pathsConflict reports whether the two (source, target) pairs overlap in
// either direction: same path, or one nested inside the other. Two
// different games racing onto the same destination folder is exactly as
// dangerous as the same game racing against itself.
func pathsConflict(aSource, aTarget, bSource, bTarget string) bool {
	pairs := [4][2]string{
		{aSource, bSource}, {aSource, bTarget},
		{aTarget, bSource}, {aTarget, bTarget},
	}
	for _, p := range pairs {
		if p[0] == "" || p[1] == "" {
			continue
		}
		if platform.SamePath(p[0], p[1]) || platform.Inside(p[0], p[1]) || platform.Inside(p[1], p[0]) {
			return true
		}
	}
	return false
}

func (s *Service) conflictsLocked(scope Scope, gameID, source, target string) error {
	for _, j := range s.jobs {
		if !jobActiveStage(j.Stage) {
			if scope == ScopeLibrary && redoneByLibraryMove(j) {
				continue
			}
			if target != "" && keepsCopy(j) && pathsConflict(target, target+stagingSuffix, j.Target, j.Staging) {
				return fmt.Errorf("%s: %w", target, ErrTargetNotEmpty)
			}
			continue
		}
		if gameID != "" && j.GameID == gameID {
			return fmt.Errorf("%s: %w", gameID, ErrMoveInProgress)
		}
		if pathsConflict(source, target, j.Source, j.Target) {
			return fmt.Errorf("%s: %w", target, ErrMoveInProgress)
		}
	}
	return nil
}

// redoneByLibraryMove tells a library move left at the repoint of its
// downloads or settings step. A new library move redoes that step itself
// (Repoint proves a copy it finds in the new folder and never writes over it;
// the settings write is the same write) and ends the old move in the journal
// write that registers it (supersedeLibraryLocked), so the folder the old one
// waits on is no conflict for it: the player's retry of the same move
// finishes it instead of being refused for its own copy.
func redoneByLibraryMove(j Job) bool {
	return j.Scope == ScopeLibrary && !j.Orphaned && j.Stage == StageFailed && j.FailedAt == StageRepoint &&
		(j.GameID == itemDownloads || j.GameID == itemSettings)
}

// keepsCopy tells a finished job that still holds a copy at its target or
// staging folder: an orphan's, whose game left the library, and a failed
// repoint's or cleanup's, which the next start resumes. Another move must not
// copy into those folders, nor delete them on its error path.
func keepsCopy(j Job) bool {
	return j.Orphaned || j.FailedAt != ""
}

// gameConflict is conflictsLocked's pre-check, taken with gameID alone before
// any filesystem probing, and with the paths again before the library hold,
// whose refusal of a folder another move writes would otherwise come first
// with another code. registerJob holds the atomic check.
func (s *Service) gameConflict(gameID, source, target string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conflictsLocked(ScopeGame, gameID, source, target)
}

// libraryConflictLocked refuses a second concurrent MoveLibrary: it would
// walk the same games/downloads/screenshots as the first and race it
// end to end, not just on one path.
func (s *Service) libraryConflictLocked() error {
	for _, j := range s.jobs {
		if jobActiveStage(j.Stage) && j.Scope == ScopeLibrary {
			return ErrMoveInProgress
		}
	}
	return nil
}

func cloneJobs(jobs []Job) []Job {
	out := make([]Job, len(jobs))
	for i, j := range jobs {
		out[i] = j.clone()
	}
	return out
}

// removeJob drops id from the journal. On a persist failure the in-memory
// jobs are rolled back to their state before the call and the service enters
// a degraded state (surfaced by move:degraded): a completed job that a
// failed persist leaves behind in the on-disk journal is picked back up by
// recoverJobs on the next startup (see recover.go), which is why the removal
// itself must not be allowed to silently drift from disk.
func (s *Service) removeJob(id string) error {
	s.mu.Lock()
	previous := cloneJobs(s.jobs)
	for i := range s.jobs {
		if s.jobs[i].ID == id {
			s.jobs = append(s.jobs[:i:i], s.jobs[i+1:]...)
			break
		}
	}
	if err := s.persistJournalLocked(); err != nil {
		s.jobs = previous
		s.status.Mark(err)
		status := s.status
		s.mu.Unlock()
		slog.Error("persist moves journal after cleanup", "job", id, "error", err)
		platform.Emit(EventDegraded, status)
		return fmt.Errorf("persist moves journal after cleanup: %w", err)
	}
	s.status.Clear()
	delete(s.lastTx, id)
	removed := len(s.jobs) < len(previous) && s.findJobLocked(id) == nil
	s.mu.Unlock()
	if removed {
		s.discardManifest(id)
	}
	return nil
}

// transition mutates a job, stamps UpdatedAt, persists the whole journal
// and emits the event matching the new stage. Every stage change goes
// through here so the on-disk journal never lags behind what a crash needs
// to see (invariant 9): progress-only updates use setProgress instead,
// which does not hit disk. job is a pointer into s.jobs, so a failed persist
// is undone by restoring the pre-mutation snapshot on that same pointer: a
// bare return would leave memory ahead of what made it to disk.
func (s *Service) transition(id string, stage Stage, mutate func(*Job)) (Job, error) {
	return s.guardedTransition(id, stage, nil, mutate)
}

// guardedTransition is transition with a check made under the same lock as
// the change: the check and the state it protects cannot be separated by
// another caller.
func (s *Service) guardedTransition(id string, stage Stage, guard func() error, mutate func(*Job)) (Job, error) {
	s.mu.Lock()
	job := s.findJobLocked(id)
	if job == nil {
		s.mu.Unlock()
		return Job{}, ErrJobNotFound
	}
	if guard != nil {
		if err := guard(); err != nil {
			s.mu.Unlock()
			return Job{}, err
		}
	}
	previous := job.clone()
	if mutate != nil {
		mutate(job)
	}
	job.Stage = stage
	job.UpdatedAt = time.Now()
	snap := job.clone()
	if err := s.persistJournalLocked(); err != nil {
		*job = previous
		s.status.Mark(err)
		status := s.status
		s.mu.Unlock()
		platform.Emit(EventDegraded, status)
		return Job{}, fmt.Errorf("persist move transition: %w", err)
	}
	s.status.Clear()
	s.mu.Unlock()
	platform.Emit(eventForStage(stage), snap)
	return snap, nil
}

func eventForStage(stage Stage) string {
	switch stage {
	case StageDone:
		return EventCompleted
	case StageFailed:
		return EventFailed
	case StageCancelled:
		return EventCancelled
	default:
		return EventProgress
	}
}

func (s *Service) setProgress(id string, copied int64, currentFile string) {
	s.mu.Lock()
	job := s.findJobLocked(id)
	if job == nil {
		s.mu.Unlock()
		return
	}
	job.CopiedBytes = copied
	job.CurrentFile = currentFile
	job.UpdatedAt = time.Now()
	now := time.Now()
	shouldEmit := now.Sub(s.lastTx[id]) >= progressThrottle
	var snap Job
	if shouldEmit {
		s.lastTx[id] = now
		snap = job.clone()
	}
	s.mu.Unlock()
	if shouldEmit {
		platform.Emit(EventProgress, snap)
	}
}

// --- job lifecycle: spawn / cancel / wait -------------------------------

// startJob registers job and runs it in a goroutine of the service. The
// closing check, the journal append and the WaitGroup count are one hold of
// s.mu (I-6): a shutdown either refuses the job or waits for run to return.
func (s *Service) startJob(job Job, run func(context.Context)) error {
	s.mu.Lock()
	ended, err := s.registerLocked(job)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	jobCtx, cancel := context.WithCancel(s.ctx)
	s.running[job.ID] = cancel
	if _, ok := s.done[job.ID]; !ok {
		s.done[job.ID] = make(chan struct{})
	}
	s.wg.Add(1)
	s.mu.Unlock()
	emitRegistered(job, ended)
	go func() {
		defer s.wg.Done()
		run(jobCtx)
	}()
	return nil
}

func (s *Service) finishJob(id string) {
	s.mu.Lock()
	if cancel, ok := s.running[id]; ok {
		cancel()
		delete(s.running, id)
	}
	ch := s.done[id]
	s.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// wait blocks until the job identified by id reaches a terminal stage. It
// exists for tests, which must not poll with time.Sleep: they synchronize
// on this channel instead.
func (s *Service) wait(id string) Job {
	s.mu.Lock()
	ch := s.done[id]
	s.mu.Unlock()
	if ch != nil {
		<-ch
	}
	job, err := s.jobSnapshot(id)
	if err != nil {
		return Job{}
	}
	return job
}

// --- shared validation ---------------------------------------------------

func downloadUnfinished(status download.Status) bool {
	return status != download.StatusCompleted && status != download.StatusFailed
}

func (s *Service) checkBusy(gameID string) error {
	if s.lib != nil && s.lib.IsRunning(gameID) {
		return fmt.Errorf("%s: %w", gameID, ErrGameRunning)
	}
	if keeper, ok := s.upd.(interface{ HasRollback(string) bool }); ok && keeper.HasRollback(gameID) {
		return fmt.Errorf("%s: %w", gameID, ErrRollbackAvailable)
	}
	if s.upd != nil && s.upd.Busy(gameID) {
		return fmt.Errorf("%s: %w", gameID, ErrUpdateBusy)
	}
	if s.inst != nil && s.inst.Busy(gameID) {
		return fmt.Errorf("%s: %w", gameID, ErrInstallBusy)
	}
	if s.dl != nil {
		purposes := []download.Purpose{download.PurposeRelease, download.PurposeUpdate, download.PurposeRepair}
		for _, purpose := range purposes {
			for _, d := range s.dl.ByOrigin(gameID, purpose) {
				if downloadUnfinished(d.Status) {
					return fmt.Errorf("%s: %w", gameID, ErrDownloadBusy)
				}
			}
		}
	}
	return nil
}

func (s *Service) reserveInstalls(paths ...string) (func(), error) {
	if s.inst == nil {
		return func() {}, nil
	}
	release, err := s.inst.ReserveMove(paths...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInstallBusy, err)
	}
	return release, nil
}

// A card hold excludes play and updates. The install service also knows
// about writers that have no game ID yet.
func (s *Service) reserveGame(gameID, source, target string) (func(), error) {
	release, err := s.lib.BeginMove(gameID, target, target+stagingSuffix)
	switch {
	case err == nil:
		// Measuring the source can outlast another move. BeginMove holds
		// the card's current folder, which may no longer be the one we read.
		game, current, err := s.gameSource(gameID)
		if err != nil {
			release()
			return nil, err
		}
		if game.Uninstalled || !platform.SamePath(current, source) {
			release()
			return nil, fmt.Errorf("%w: %s", ErrMovedOn, gameID)
		}
		releaseInstalls, err := s.reserveInstalls(source, target, target+stagingSuffix)
		if err != nil {
			release()
			return nil, err
		}
		return func() { releaseInstalls(); release() }, nil
	case errors.Is(err, library.ErrRelocateGameRunning):
		return nil, fmt.Errorf("%s: %w", gameID, ErrGameRunning)
	case errors.Is(err, library.ErrGameUpdating):
		return nil, fmt.Errorf("%s: %w", gameID, ErrUpdateBusy)
	case errors.Is(err, library.ErrGameRelocating):
		return nil, fmt.Errorf("%s: %w", gameID, ErrMoveInProgress)
	case errors.Is(err, library.ErrGameRemoving):
		return nil, fmt.Errorf("%w: %w", ErrGameRemoving, err)
	case errors.Is(err, library.ErrFolderShared):
		return nil, fmt.Errorf("%w: %w", ErrFolderShared, err)
	default:
		return nil, fmt.Errorf("%s: %w", gameID, err)
	}
}

// checkRelocatable refuses, before the folder is measured, a game that
// Relocate would reject or whose folder holds another library game.
func (s *Service) checkRelocatable(gameID string) error {
	if err := s.lib.CheckRelocatable(gameID); err != nil {
		return err
	}
	neighbours, err := s.lib.FolderNeighbours(gameID)
	if err != nil {
		return err
	}
	if len(neighbours) > 0 {
		return fmt.Errorf("%w: %s", ErrFolderShared, neighbours[0].Title)
	}
	return nil
}

func gameTarget(source, parent string) (string, error) {
	parent = strings.TrimSpace(parent)
	if parent == "" {
		return "", ErrEmptyTarget
	}
	if !filepath.IsAbs(parent) {
		return "", fmt.Errorf("%w: %s", ErrRelativeTarget, parent)
	}
	parent = filepath.Clean(parent)
	target := filepath.Join(parent, filepath.Base(source))
	if isVolumeRoot(target) {
		return "", fmt.Errorf("%w: %s", ErrTargetIsRoot, target)
	}
	if platform.SamePath(source, target) {
		return "", ErrSameLocation
	}
	if platform.Inside(source, target) {
		return "", ErrTargetInsideSource
	}
	if platform.Inside(target, source) {
		return "", ErrSourceInsideTarget
	}
	if !targetAvailable(target) {
		return "", ErrTargetNotEmpty
	}
	return target, nil
}

func isVolumeRoot(path string) bool {
	vol := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, vol)
	return rest == string(filepath.Separator) || rest == ""
}

func targetAvailable(path string) bool {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) == 0
}

func checkFreeSpace(target string, needed int64) error {
	info, err := platform.GetStorageInfo(filepath.Dir(target))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrFreeSpaceUnknown, err)
	}
	if needed < 0 {
		needed = 0
	}
	required := uint64(needed) + uint64(needed)*spaceMarginPercent/100
	if info.FreeBytes < required {
		return fmt.Errorf("%w: нужно %d байт, доступно %d", ErrNotEnoughSpace, required, info.FreeBytes)
	}
	return nil
}

func rebase(oldRoot, newRoot, path string) string {
	rel, err := filepath.Rel(oldRoot, path)
	if err != nil || !filepath.IsLocal(rel) {
		return filepath.Join(newRoot, filepath.Base(path))
	}
	return filepath.Join(newRoot, rel)
}

func removeStaging(path string) {
	if err := os.RemoveAll(path); err != nil {
		slog.Warn("remove move staging", "path", path, "error", err)
	}
}

func describeVerify(r hashdir.Result) string {
	if len(r.Issues) > 0 {
		return fmt.Sprintf("%s: %s", r.Issues[0].Path, r.Issues[0].Kind)
	}
	if len(r.Extra) > 0 {
		return fmt.Sprintf("лишний файл: %s", r.Extra[0])
	}
	return ""
}

// --- MoveGame -------------------------------------------------------------

func (s *Service) gameSource(gameID string) (library.Game, string, error) {
	game, err := s.lib.Find(gameID)
	if err != nil {
		return library.Game{}, "", fmt.Errorf("%s: %w", gameID, ErrGameNotFound)
	}
	if game.External != nil {
		return library.Game{}, "", fmt.Errorf("%s: %w", gameID, ErrExternalGame)
	}
	source := strings.TrimSpace(game.InstallDir)
	if source == "" {
		return library.Game{}, "", fmt.Errorf("%s: %w", gameID, ErrEmptyInstallDir)
	}
	return game, filepath.Clean(source), nil
}

// MoveGameTarget returns the folder MoveGame would move the game into for
// the chosen parent, after the same validation MoveGame runs.
func (s *Service) MoveGameTarget(gameID, parent string) (string, error) {
	_, source, err := s.gameSource(gameID)
	if err != nil {
		return "", err
	}
	return gameTarget(source, parent)
}

// MoveGame moves the game into a folder named like its current one inside
// parent. parent may hold other things; the resulting folder must not.
func (s *Service) MoveGame(gameID, parent string) (Job, error) {
	ctx, err := s.context()
	if err != nil {
		return Job{}, err
	}
	game, source, err := s.gameSource(gameID)
	if err != nil {
		return Job{}, err
	}

	if err := s.checkRelocatable(gameID); err != nil {
		return Job{}, err
	}
	if err := s.checkBusy(gameID); err != nil {
		return Job{}, err
	}
	// Cheap pre-check before the filesystem work below: a second MoveGame
	// for a game already being moved would otherwise race DirSize (and
	// hashdir.Build/CopyDir inside the first job's pipeline) against files
	// the first job already has open, surfacing a confusing OS-level I/O
	// error instead of a clean ErrMoveInProgress. registerJob still holds
	// the atomic guarantee (invariant 17); this only makes the common case
	// fail fast and legibly.
	if err := s.gameConflict(gameID, "", ""); err != nil {
		return Job{}, err
	}
	cleanTarget, err := gameTarget(source, parent)
	if err != nil {
		return Job{}, err
	}

	total, err := platform.DirSize(ctx, source)
	if err != nil {
		return Job{}, fmt.Errorf("measure %s: %w", source, err)
	}
	if err := checkFreeSpace(cleanTarget, total); err != nil {
		return Job{}, err
	}

	job := Job{
		ID:         newID(),
		Scope:      ScopeGame,
		Stage:      StagePrepare,
		GameID:     gameID,
		Title:      game.Title,
		Source:     source,
		Target:     cleanTarget,
		TotalBytes: total,
		StartedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := s.gameConflict(gameID, source, cleanTarget); err != nil {
		return Job{}, err
	}
	release, err := s.reserveGame(gameID, source, cleanTarget)
	if err != nil {
		return Job{}, err
	}
	if err := s.startJob(job, func(jobCtx context.Context) {
		defer s.finishJob(job.ID)
		defer release()
		s.runGameJob(jobCtx, job.ID, source, cleanTarget)
	}); err != nil {
		release()
		return Job{}, err
	}
	return job.clone(), nil
}

func (s *Service) runGameJob(ctx context.Context, jobID, source, target string) {
	if err := s.runPipeline(ctx, jobID, source, target, s.repointGame); err != nil {
		return
	}
	job, err := s.jobSnapshot(jobID)
	if err != nil {
		return
	}
	s.recordHistory(job)
	s.completeJob(jobID)
}

// completeJob emits move:completed once and drops the journal entry: a
// finished move needs no more crash-recovery tracking (per the per-item
// algorithm's own "снять запись журнала, done" ordering), unlike a failed
// or cancelled job, which stays listed so a UI that missed the event can
// still see the error via List().
func (s *Service) completeJob(jobID string) {
	job, err := s.jobSnapshot(jobID)
	if err != nil {
		return
	}
	job.Stage = StageDone
	job.UpdatedAt = time.Now()
	platform.Emit(EventCompleted, job.clone())
	if err := s.removeJob(jobID); err != nil {
		// Logged and surfaced via move:degraded inside removeJob already;
		// completeJob runs at the tail of a background goroutine with no
		// synchronous caller left to hand the error to.
		return
	}
}

func (s *Service) repointGame(_ context.Context, job Job) error {
	if game, err := s.lib.Find(job.GameID); err == nil && game.Uninstalled {
		return fmt.Errorf("%s: %w", job.GameID, ErrGameRemoved)
	}
	if _, err := s.lib.Relocate(job.GameID, job.Target); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: relocate %s: %w", ErrVerifyFailed, job.GameID, err)
		}
		return fmt.Errorf("relocate %s: %w", job.GameID, err)
	}
	return nil
}

func repointNoop(context.Context, Job) error { return nil }

func (s *Service) recordHistory(job Job) {
	s.mu.Lock()
	rec := s.historyRecord
	s.mu.Unlock()
	if rec == nil {
		return
	}
	if err := rec(history.Record{
		Kind:       history.KindMoved,
		GameID:     job.GameID,
		Title:      job.Title,
		Bytes:      job.TotalBytes,
		BytesKnown: true,
		Detail:     fmt.Sprintf("%s → %s", job.Source, job.Target),
	}); err != nil {
		slog.Error("record history", "kind", history.KindMoved, "job", job.ID, "error", err)
	}
}

// --- shared move pipeline --------------------------------------------------

// runPipeline moves source to target through the staged
// commit-fast/copy/verify/commit/repoint/cleanup pipeline. The caller has
// already persisted the job at StagePrepare with GameID/Title/Source/
// Target/TotalBytes set for this item. On success the job is left at
// whatever state cleanup produced (source removed); it does not set
// StageDone, since a library move still has more queue items to process —
// the caller decides when the whole job is finished.
func (s *Service) runPipeline(ctx context.Context, jobID, source, target string, repoint func(context.Context, Job) error) error {
	if err := ctx.Err(); err != nil {
		return s.cancelJob(jobID)
	}

	if err := removeEmptyTarget(target); err != nil {
		return s.failOrCancel(jobID, err)
	}
	created, err := mkdirParents(filepath.Dir(target))
	if err != nil {
		return s.failOrCancel(jobID, fmt.Errorf("create %s: %w", filepath.Dir(target), err))
	}
	renameErr := renameDir(source, target)
	switch {
	case renameErr == nil:
		if _, err := s.transition(jobID, StageRepoint, func(j *Job) {
			j.Renamed = true
			j.CopiedBytes = j.TotalBytes
		}); err != nil {
			return err
		}
	case isCrossDevice(renameErr):
		if err := s.copyAndVerify(ctx, jobID, source, target); err != nil {
			removeDirs(created)
			return err
		}
	default:
		removeDirs(created)
		return s.failOrCancel(jobID, fmt.Errorf("rename %s -> %s: %w", source, target, renameErr))
	}

	current, err := s.jobSnapshot(jobID)
	if err != nil {
		return err
	}
	if err := repoint(ctx, current); err != nil {
		// The bytes already live at Target. The job is failed with FailedAt =
		// StageRepoint, which tells the next startup's recovery to retry this
		// call instead of abandoning already-moved data.
		return s.failOrCancel(jobID, err)
	}
	return s.cleanupItem(jobID, source)
}

var (
	renameDir  = os.Rename
	removeTree = storage.RemoveTree
)

// afterCopyBeforeVerify is a test-only seam: tests use it to corrupt a file
// in staging between the copy and verify steps — the same window a real
// crash could land in — so TestMoveGameVerifyFailureKeepsSource can prove
// the source survives a verify failure without needing an actual crash.
// Nil in production.
var afterCopyBeforeVerify func(staging string)

func (s *Service) copyAndVerify(ctx context.Context, jobID, source, target string) error {
	staging := target + stagingSuffix
	if !targetAvailable(staging) {
		if err := s.takeOverStaging(jobID, target, staging); err != nil {
			return s.failOrCancel(jobID, err)
		}
	}
	guard := func() error {
		if s.stagingReservedLocked(staging) {
			return errStagingReserved
		}
		return nil
	}
	if _, err := s.guardedTransition(jobID, StageCopy, guard, func(j *Job) {
		j.Staging = staging
		j.Phase = phaseCopying
		j.CopiedBytes = 0
		j.CurrentFile = ""
	}); err != nil {
		if errors.Is(err, errStagingReserved) {
			return s.failOrCancel(jobID, err)
		}
		return err
	}

	discardCopy := func() {
		// If the source volume vanished, staging may be the only copy.
		if info, err := os.Lstat(source); err == nil && info.IsDir() {
			removeStaging(staging)
		}
	}
	if err := platform.CopyDir(ctx, source, staging, s.copyProgress(jobID)); err != nil {
		discardCopy()
		return s.failOrCancel(jobID, err)
	}
	if afterCopyBeforeVerify != nil {
		afterCopyBeforeVerify(staging)
	}

	if _, err := s.transition(jobID, StageVerify, func(j *Job) {
		j.Phase = phaseVerifying
		j.CopiedBytes = 0
		j.CurrentFile = ""
	}); err != nil {
		return err
	}
	// Hash the staged copy first. A save written to the source while
	// copying or reading the destination must prevent the switch.
	manifest, err := hashdir.Build(ctx, staging, s.hashProgress(jobID, 0))
	if err != nil {
		discardCopy()
		return s.failOrCancel(jobID, err)
	}
	manifest.Root = source
	if err := s.st.saveManifest(jobID, manifest); err != nil {
		discardCopy()
		return s.failOrCancel(jobID, err)
	}
	result, err := hashdir.Verify(ctx, source, manifest, s.hashProgress(jobID, manifest.TotalSize))
	if err != nil {
		discardCopy()
		return s.failOrCancel(jobID, err)
	}
	if len(result.Issues) > 0 || len(result.Extra) > 0 {
		discardCopy()
		return s.failOrCancel(jobID, fmt.Errorf("%w: %s", ErrVerifyFailed, describeVerify(result)))
	}

	if _, err := s.transition(jobID, StageCommit, nil); err != nil {
		return err
	}
	if err := removeEmptyTarget(target); err != nil {
		discardCopy()
		return s.failOrCancel(jobID, err)
	}
	if err := os.Rename(staging, target); err != nil {
		discardCopy()
		return s.failOrCancel(jobID, err)
	}
	// The manifest stays on disk past this point: a crash recovery resuming
	// at StageCleanup needs it to re-verify Target before it may delete
	// Source (invariant 10). cleanupItem removes it once cleanup finishes.
	if _, err := s.transition(jobID, StageRepoint, func(j *Job) {
		j.Staging = ""
		j.CopiedBytes = j.TotalBytes
	}); err != nil {
		return err
	}
	return nil
}

// takeOverStaging lets a move reuse the staging folder an earlier attempt of
// the same game from the same folder into the same target left behind: that
// attempt is finished and its folder holds a part copy of a source that is
// still there, so the retry deletes it and starts again, and the old entry
// goes with it. Any other staging folder with something in it may be the only
// copy another move left: it is neither copied into nor deleted, and the job
// does not name it. A failed delete of the retry's own folder carries the
// cause as a failed delete of the move's old folder does (cleanupItem).
func (s *Service) takeOverStaging(jobID, target, staging string) error {
	s.mu.Lock()
	owner := s.stagingOwnerLocked(jobID, target, staging)
	reserved := s.stagingReservedLocked(staging)
	s.mu.Unlock()
	if owner == "" {
		return fmt.Errorf("%s: %w", staging, ErrStagingLeft)
	}
	if reserved {
		return errStagingReserved
	}
	if err := removeTree(staging); err != nil {
		return fmt.Errorf("remove left %s: %w", staging, err)
	}
	return s.removeJob(owner)
}

// stagingOwnerLocked names the finished job of the same game, source and
// target whose staging folder is staging, or "" when there is none. A job
// that keeps a copy (an orphan's, a failed repoint's or cleanup's) never is.
func (s *Service) stagingOwnerLocked(jobID, target, staging string) string {
	current := s.findJobLocked(jobID)
	if current == nil || current.GameID == "" {
		return ""
	}
	for _, j := range s.jobs {
		if j.ID == jobID || j.GameID != current.GameID || !terminal(j.Stage) || keepsCopy(j) {
			continue
		}
		if platform.SamePath(j.Staging, staging) && platform.SamePath(j.Target, target) && platform.SamePath(j.Source, current.Source) {
			return j.ID
		}
	}
	return ""
}

// cleanupItem removes source once its data is safely at Target and Target
// has been repointed to. It does not re-verify Target: the copy path just
// verified it by hash before the commit rename a moment ago, and re-hashing
// gigabytes of data again here would be the exact repeated expensive
// operation invariant 35 forbids. A crash-recovery resume at StageCleanup
// is different — it cannot trust that the pre-crash verify actually
// finished — and re-verifies itself in recover.go before calling this.
func (s *Service) cleanupItem(jobID, source string) error {
	job, err := s.transition(jobID, StageCleanup, nil)
	if err != nil {
		return err
	}
	// A rename or download.Repoint already removed the old tree. Anything
	// at that path now belongs to a different writer.
	if !job.Renamed && job.GameID != itemDownloads {
		if err := removeTree(source); err != nil {
			return s.failOrCancel(jobID, fmt.Errorf("remove old %s: %w", source, err))
		}
	}
	s.discardManifest(jobID)
	return nil
}

func (s *Service) discardManifest(jobID string) {
	if err := s.st.removeManifest(jobID); err != nil {
		slog.Warn("remove move manifest", "job", jobID, "error", err)
	}
}

func (s *Service) hashProgress(jobID string, offset int64) func(hashdir.Progress) {
	return func(p hashdir.Progress) {
		s.setProgress(jobID, (offset+p.ProcessedBytes)/2, p.CurrentFile)
	}
}

func (s *Service) copyProgress(jobID string) func(platform.CopyProgress) {
	return func(p platform.CopyProgress) {
		s.setProgress(jobID, p.BytesDone, p.CurrentFile)
	}
}

func (s *Service) failOrCancel(jobID string, err error) error {
	stage := StageFailed
	if errors.Is(err, context.Canceled) {
		stage = StageCancelled
	}
	// These failures precede the rename. Once the bytes reach Target,
	// recovery needs the manifest to prove that Source can be removed.
	var preRename bool
	if _, tErr := s.transition(jobID, stage, func(j *Job) {
		preRename = j.Stage == StageCopy || j.Stage == StageVerify || j.Stage == StageCommit
		j.Error = err.Error()
		j.FailedAt = ""
		if stage == StageFailed {
			j.FailedAt = retryableStage(j.Stage)
		}
	}); tErr != nil {
		return tErr
	}
	if preRename {
		s.discardManifest(jobID)
	}
	return err
}

// refuseItem ends a library move whose next item was refused before anything
// of it started. The job still carries the item moved before it, at its
// cleanup: failOrCancel would leave that stage on it, so the next start would
// finish that item again and a retry would meet its target as a copy kept.
// The job fails for good with the refused item's error and names the library
// again, as it did before its first item.
func (s *Service) refuseItem(jobID, oldRoot, root string, err error) error {
	stage := StageFailed
	if errors.Is(err, context.Canceled) {
		stage = StageCancelled
	}
	if _, tErr := s.transition(jobID, stage, func(j *Job) {
		j.GameID = ""
		j.Title = libraryTitle
		j.Source = oldRoot
		j.Target = root
		j.Renamed = false
		j.Staging = ""
		j.TotalBytes = 0
		j.CopiedBytes = 0
		j.CurrentFile = ""
		j.Phase = ""
		j.Error = err.Error()
		j.FailedAt = ""
	}); tErr != nil {
		return tErr
	}
	return err
}

// retryableStage names the stage a failed job can be resumed from: once the
// bytes are at Target, a repoint or cleanup failure is retried on startup
// rather than abandoned.
func retryableStage(stage Stage) Stage {
	if stage == StageRepoint || stage == StageCleanup {
		return stage
	}
	return ""
}

func (s *Service) cancelJob(jobID string) error {
	if _, err := s.transition(jobID, StageCancelled, func(j *Job) {
		j.Error = context.Canceled.Error()
	}); err != nil {
		return err
	}
	return context.Canceled
}

// --- MoveLibrary ------------------------------------------------------------

const libraryTitle = "Библиотека"

// MoveLibrary moves the whole library (every installed game, the downloads
// tree and the screenshots tree) to a new root and switches settings over
// to it. settings.derivePaths ties GamesPath/DownloadsPath/ScreenshotsPath
// to one LibraryPath, so this is the only way to relocate downloads too —
// there is no separate "move downloads" setting to drive independently.
func (s *Service) MoveLibrary(parent string) (Job, error) {
	if _, err := s.context(); err != nil {
		return Job{}, err
	}
	root, err := s.settings.ProposeLibraryPath(parent)
	if err != nil {
		return Job{}, err
	}
	releaseInstalls, err := s.reserveInstalls()
	if err != nil {
		return Job{}, err
	}
	started := false
	defer func() {
		if !started {
			releaseInstalls()
		}
	}()
	cfg := s.settings.GetSettings()
	oldRoot := strings.TrimSpace(cfg.LibraryPath)
	if oldRoot == "" {
		return Job{}, settings.ErrLibraryNotConfigured
	}
	oldRoot = filepath.Clean(oldRoot)
	if platform.SamePath(oldRoot, root) {
		return Job{}, ErrTargetInsideSource
	}
	if platform.Inside(oldRoot, root) {
		return Job{}, ErrTargetInsideSource
	}
	if platform.Inside(root, oldRoot) {
		return Job{}, ErrSourceInsideTarget
	}

	games := s.lib.GetInstalledGames()
	for _, g := range games {
		if strings.TrimSpace(g.InstallDir) == "" || g.External != nil {
			continue
		}
		if err := s.checkRelocatable(g.ID); err != nil {
			return Job{}, err
		}
		if err := s.checkBusy(g.ID); err != nil {
			return Job{}, err
		}
	}
	release, err := s.reserveDownloads(false)
	if err != nil {
		return Job{}, err
	}

	queue := make([]string, 0, len(games)+3)
	for _, g := range games {
		if strings.TrimSpace(g.InstallDir) == "" || g.External != nil {
			continue
		}
		queue = append(queue, g.ID)
	}
	queue = append(queue, itemDownloads, itemScreenshots, itemSettings)

	job := Job{
		ID:        newID(),
		Scope:     ScopeLibrary,
		Stage:     StagePrepare,
		Title:     libraryTitle,
		Source:    oldRoot,
		Target:    root,
		Queue:     queue,
		StartedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := s.startJob(job, func(jobCtx context.Context) {
		defer s.finishJob(job.ID)
		defer releaseInstalls()
		defer release()
		if s.processLibraryQueue(jobCtx, job.ID, cfg, oldRoot, root) {
			s.completeJob(job.ID)
		}
	}); err != nil {
		release()
		return Job{}, err
	}
	started = true
	return job.clone(), nil
}

func (s *Service) reserveDownloads(recovering bool) (func(), error) {
	if s.dl == nil {
		return func() {}, nil
	}
	release, err := s.dl.ReserveLibraryMove(recovering)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownloadBusy, err)
	}
	return release, nil
}

// processLibraryQueue drains Queue one item at a time. It returns true only
// once every item — including the trailing "@settings" item that saves the
// new LibraryPath — has finished without error or cancellation.
func (s *Service) processLibraryQueue(ctx context.Context, jobID string, cfg settings.Settings, oldRoot, root string) bool {
	for {
		job, err := s.jobSnapshot(jobID)
		if err != nil {
			return false
		}
		if len(job.Queue) == 0 {
			return true
		}
		if err := ctx.Err(); err != nil {
			if cerr := s.cancelJob(jobID); cerr != nil && !errors.Is(cerr, context.Canceled) {
				slog.Error("mark library move cancelled", "job", jobID, "error", cerr)
			}
			return false
		}
		item := job.Queue[0]
		rest := append([]string(nil), job.Queue[1:]...)
		if err := s.runLibraryItem(ctx, jobID, item, rest, cfg, oldRoot, root); err != nil {
			return false
		}
		if s.afterItem != nil {
			if snap, err := s.jobSnapshot(jobID); err == nil {
				s.afterItem(snap)
			}
		}
	}
}

func (s *Service) runLibraryItem(ctx context.Context, jobID, item string, rest []string, cfg settings.Settings, oldRoot, root string) error {
	switch item {
	case itemDownloads:
		return s.runDownloadsItem(ctx, jobID, rest, cfg, oldRoot, root)
	case itemScreenshots:
		newPath := rebase(oldRoot, root, cfg.ScreenshotsPath)
		return s.runDirItem(ctx, jobID, itemScreenshots, "Скриншоты", cfg.ScreenshotsPath, newPath, rest, oldRoot, root)
	case itemSettings:
		return s.runSettingsItem(jobID, rest, oldRoot, root)
	default:
		return s.runGameLibraryItem(ctx, jobID, item, rest, oldRoot, root)
	}
}

func (s *Service) runGameLibraryItem(ctx context.Context, jobID, gameID string, rest []string, oldRoot, root string) error {
	game, err := s.lib.Find(gameID)
	if err != nil {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("%s: %w", gameID, ErrGameNotFound))
	}
	if game.External != nil {
		_, err := s.transition(jobID, StagePrepare, func(j *Job) { j.Queue = rest })
		return err
	}
	source := strings.TrimSpace(game.InstallDir)
	if source == "" {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("%s: %w", gameID, ErrEmptyInstallDir))
	}
	source = filepath.Clean(source)
	if platform.Inside(root, source) {
		_, err := s.transition(jobID, StagePrepare, func(j *Job) { j.Queue = rest })
		return err
	}
	if err := s.checkRelocatable(gameID); err != nil {
		return s.refuseItem(jobID, oldRoot, root, err)
	}
	if err := s.checkBusy(gameID); err != nil {
		return s.refuseItem(jobID, oldRoot, root, err)
	}
	target := rebase(oldRoot, root, source)
	if !targetAvailable(target) {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("%s: %w", target, ErrTargetNotEmpty))
	}
	release, err := s.reserveGame(gameID, source, target)
	if err != nil {
		return s.refuseItem(jobID, oldRoot, root, err)
	}
	defer release()
	total, err := platform.DirSize(ctx, source)
	if err != nil {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("measure %s: %w", source, err))
	}
	if err := checkFreeSpace(target, total); err != nil {
		return s.refuseItem(jobID, oldRoot, root, err)
	}

	if err := s.startGameItem(jobID, func(j *Job) {
		j.GameID = gameID
		j.Title = game.Title
		j.Source = source
		j.Target = target
		j.TotalBytes = total
		j.Renamed = false
		j.Staging = ""
		j.CopiedBytes = 0
		j.CurrentFile = ""
		j.Phase = ""
		j.Error = ""
		j.Queue = rest
	}); err != nil {
		return err
	}

	if err := s.runPipeline(ctx, jobID, source, target, s.repointGame); err != nil {
		return err
	}
	if current, err := s.jobSnapshot(jobID); err == nil {
		s.recordHistory(current)
	}
	return nil
}

// runDirItem moves one directory that carries no per-entry bookkeeping of
// its own (screenshots today). A missing source is not an error: it means
// the folder was never created, so there is nothing to move.
func (s *Service) runDirItem(ctx context.Context, jobID, itemID, title, source, target string, rest []string, oldRoot, root string) error {
	source = filepath.Clean(strings.TrimSpace(source))
	target = filepath.Clean(strings.TrimSpace(target))
	if source == "" {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("%s: %w", itemID, ErrEmptySource))
	}
	if target == "" {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("%s: %w", itemID, ErrEmptyTarget))
	}

	if _, err := os.Stat(source); errors.Is(err, fs.ErrNotExist) {
		_, err := s.transition(jobID, StagePrepare, func(j *Job) {
			j.GameID = itemID
			j.Title = title
			j.Source = source
			j.Target = target
			j.TotalBytes = 0
			j.CopiedBytes = 0
			j.Staging = ""
			j.Renamed = false
			j.CurrentFile = ""
			j.Phase = ""
			j.Error = ""
			j.Queue = rest
		})
		return err
	}

	total, err := platform.DirSize(ctx, source)
	if err != nil {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("measure %s: %w", source, err))
	}
	if _, err := s.transition(jobID, StagePrepare, func(j *Job) {
		j.GameID = itemID
		j.Title = title
		j.Source = source
		j.Target = target
		j.TotalBytes = total
		j.Renamed = false
		j.Staging = ""
		j.CopiedBytes = 0
		j.CurrentFile = ""
		j.Phase = ""
		j.Error = ""
		j.Queue = rest
	}); err != nil {
		return err
	}
	return s.runPipeline(ctx, jobID, source, target, repointNoop)
}

// runDownloadsItem hands the downloads tree to download.Manager.Repoint
// instead of the generic pipeline: only that package can stop the live
// torrent engines holding its files open, and it owns the Destination
// bookkeeping that has to change together with the move.
func (s *Service) runDownloadsItem(ctx context.Context, jobID string, rest []string, cfg settings.Settings, oldRoot, root string) error {
	oldDownloads := strings.TrimSpace(cfg.DownloadsPath)
	if oldDownloads == "" {
		return s.refuseItem(jobID, oldRoot, root, fmt.Errorf("%s: %w", itemDownloads, ErrEmptySource))
	}
	oldDownloads = filepath.Clean(oldDownloads)
	newDownloads := rebase(oldRoot, root, oldDownloads)

	// No download.Manager wired up (a degraded configuration, or a test that
	// does not need one): there is nothing to repoint, so just record that
	// this item was seen and move on rather than dereference a nil pointer.
	if s.dl == nil {
		_, err := s.transition(jobID, StagePrepare, func(j *Job) {
			j.GameID = itemDownloads
			j.Title = "Загрузки"
			j.Source = oldDownloads
			j.Target = newDownloads
			j.Queue = rest
		})
		return err
	}

	if _, err := s.transition(jobID, StagePrepare, func(j *Job) {
		j.GameID = itemDownloads
		j.Title = "Загрузки"
		j.Source = oldDownloads
		j.Target = newDownloads
		j.TotalBytes = 0
		j.CopiedBytes = 0
		j.Staging = ""
		j.Renamed = false
		j.CurrentFile = ""
		j.Phase = ""
		j.Error = ""
		j.Queue = rest
	}); err != nil {
		return err
	}
	if _, err := s.transition(jobID, StageRepoint, nil); err != nil {
		return err
	}
	if err := s.dl.Repoint(ctx, oldDownloads, newDownloads); err != nil {
		// Same reasoning as repointGame: the tree may already be at
		// newDownloads by the time Repoint fails on its own bookkeeping, so
		// the job fails at StageRepoint, which the next start retries.
		return s.failRepoint(jobID, downloadsMoveError(err))
	}
	return s.cleanupItem(jobID, oldDownloads)
}

func downloadsMoveError(err error) error {
	if uierr.Code(err) == "download.unavailable" {
		return uierr.Wrap("relocate.downloads_unavailable", err)
	}
	return err
}

// runSettingsItem is the queue's last item: once every directory has moved,
// it points settings.LibraryPath at the new root. Recording it as an
// ordinary queue item (rather than a step taken after the loop) means its
// own Source/Target land in the journal exactly like any other item, so
// recoverJobs can find them after a crash without having to remember the
// operation's original arguments.
func (s *Service) runSettingsItem(jobID string, rest []string, oldRoot, root string) error {
	if _, err := s.transition(jobID, StagePrepare, func(j *Job) {
		j.GameID = itemSettings
		j.Title = libraryTitle
		j.Source = oldRoot
		j.Target = root
		j.Staging = ""
		j.Renamed = false
		j.CopiedBytes = 0
		j.TotalBytes = 0
		j.CurrentFile = ""
		j.Phase = ""
		j.Error = ""
		j.Queue = rest
	}); err != nil {
		return err
	}
	return s.applyLibrarySettings(jobID)
}

func (s *Service) applyLibrarySettings(jobID string) error {
	job, err := s.transition(jobID, StageRepoint, nil)
	if err != nil {
		return err
	}
	if err := s.writeLibraryPath(job); err != nil {
		return s.failRepoint(jobID, err)
	}
	return nil
}

// Update can retry after another save. Check the library on each snapshot
// so a move finishing in the background cannot undo a newer folder choice.
func (s *Service) writeLibraryPath(job Job) error {
	_, err := s.settings.Update(func(next *settings.Settings) error {
		if job.Scope == ScopeLibrary {
			if s.laterLibraryMove(job) {
				return fmt.Errorf("%w: a later library move replaced this one", ErrLibraryMovedOn)
			}
			if !platform.SamePath(next.LibraryPath, job.Source) && !platform.SamePath(next.LibraryPath, job.Target) {
				return fmt.Errorf("%w: the library is at %s now", ErrLibraryMovedOn, next.LibraryPath)
			}
		}
		next.LibraryPath = job.Target
		return nil
	})
	return err
}

// failRepoint ends a library move whose downloads or settings step failed.
// The step runs after the item's data moved, so a cancel or a shutdown that
// stopped it does not cancel the move: the job fails at StageRepoint, which
// the next start retries unless a newer choice superseded the move.
func (s *Service) failRepoint(jobID string, err error) error {
	if _, tErr := s.transition(jobID, StageFailed, func(j *Job) {
		j.Error = err.Error()
		j.FailedAt = StageRepoint
		if errors.Is(err, ErrLibraryMovedOn) {
			j.FailedAt = ""
		}
	}); tErr != nil {
		return tErr
	}
	return err
}

// mkdirParents creates dir and reports the levels it created itself, deepest
// first, so a failed move can take back exactly those.
func mkdirParents(dir string) ([]string, error) {
	var missing []string
	for p := dir; ; {
		_, err := os.Stat(p)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		missing = append(missing, p)
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		removeDirs(missing)
		return nil, err
	}
	return missing, nil
}

func removeDirs(dirs []string) {
	for _, dir := range dirs {
		if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Debug("keep move parent directory", "path", dir, "error", err)
		}
	}
}

func removeEmptyTarget(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrTargetNotEmpty
	}
	return os.Remove(path)
}
