package updates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"typhon/internal/download"
	"typhon/internal/handoffgate"
	"typhon/internal/history"
	"typhon/internal/install"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/savebackup"
	"typhon/internal/settings"
	"typhon/internal/sources"
	"typhon/internal/storage"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventAvailable = "update:available"
	EventStarted   = "update:started"
	EventUpdated   = "update:updated"
	EventCompleted = "update:completed"
	EventFailed    = "update:failed"
	EventRollback  = "update:rollback"
	EventDegraded  = "update:degraded"

	EventVerifyStarted   = "verify:started"
	EventVerifyUpdated   = "verify:updated"
	EventVerifyCompleted = "verify:completed"

	EventRepairStarted   = "repair:started"
	EventRepairUpdated   = "repair:updated"
	EventRepairCompleted = "repair:completed"

	progressPeriodEvents = 300 * time.Millisecond
	minSuccessfulSession = 60 * time.Second
	previousKeepDuration = 24 * time.Hour
	housekeepingInterval = 15 * time.Minute
	stagingDirName       = ".staging"
	previousSuffix       = ".previous"
	replacedSuffix       = ".replaced"
	patchBackupSuffix    = ".patch-backup"
)

var interruptedUpdateText = uierr.New("updates.interrupted", "обновление было прервано").Error()

var pollInterval = time.Second

var (
	errExternalGame = uierr.Wrap("updates.not_tracked", errors.New("игра установлена другим лаунчером: обновляйте её там"))
	errNotTracked   = uierr.New("updates.not_tracked", "для этой игры нет данных об обновлении")

	errEmptyInstallDir    = uierr.New("updates.no_install_dir", "каталог установки не задан")
	errNoPlan             = uierr.New("updates.no_plan", "сначала подготовьте план обновления")
	errGameRunning        = uierr.New("updates.game_running", "игра запущена — закройте её перед обновлением")
	errBusy               = uierr.New("updates.busy", "операция уже выполняется")
	errNoRollback         = uierr.New("updates.no_rollback", "предыдущая версия недоступна")
	errNoIdentity         = uierr.New("updates.no_identity", "проверка недоступна для этой установки")
	errNoDownloads        = uierr.New("updates.no_downloads", "менеджер загрузок недоступен")
	errNoInstaller        = uierr.New("updates.no_installer", "установщик недоступен")
	errNoLibrary          = uierr.New("updates.no_library", "библиотека недоступна")
	errUpdateStateUnsaved = uierr.New("updates.state_unsaved", "the update state could not be saved")
	errUpdateFailed       = uierr.New("updates.update_failed", "не удалось применить обновление")
)

// gateName is this service's name at the hand-over gate.
const gateName = "updates"

// errHeldBack refuses a change while a successor's start is held back.
var errHeldBack = errors.New("updates service is not started")

// DegradedStatus is the update:degraded event payload, the shape of
// download.DegradedStatus: Code is the first uierr code of the failure, empty
// when it has none.
type DegradedStatus = storage.DegradedStatus

type librarySource interface {
	SetUpdateRecoveryCheck(func(string) bool)
	GetInstalledGames() []library.Game
	GetRunningGames() []string
	ApplyInstalledUpdate(ctx context.Context, u library.InstalledUpdate) (library.Game, error)
	BeginUpdate(id string) (func(), error)
	BindDistribution(id, sourceID, releaseID, distributionID string, releaseUploadedAt *time.Time) (library.Game, error)
	LocateSaves(ctx context.Context, id string) (library.SavesResult, error)
}

type releaseSource interface {
	ReleasesFor(canonicalGameID, title string) []sources.Release
	FindRelease(id string) (sources.Release, bool)
}

type downloadSource interface {
	AddTask(ctx context.Context, req download.AddRequest) (download.Download, error)
	InspectReuse(ctx context.Context, req download.ReuseRequest, onProgress func(download.VerifyProgress)) (download.ReuseReport, error)
	Get(id string) (download.Download, error)
	PlayThrottle() download.PlayThrottleState
	Cancel(id string) error
	ByOrigin(gameID string, purpose download.Purpose) []download.Download
}

type installer interface {
	Start(downloadID string, opts install.StartOptions) (install.Installation, error)
}

// jobKind separates a file check or a repair, which CancelVerify stops, from
// the jobs only CancelUpdate and shutdown stop, and marks the jobs that write
// the live installation from their start (WorkRunning).
type jobKind int

const (
	jobOther jobKind = iota
	jobVerify
	jobRepair
	jobInPlaceUpdate
)

type job struct {
	cancel context.CancelFunc
	done   chan struct{}
	kind   jobKind
}

type Service struct {
	checkMu        sync.Mutex
	resolveMu      sync.Mutex
	now            func() time.Time
	poll           func() (<-chan time.Time, func())
	rollbackActive map[string]bool
	movePending    func(string) bool
	mu             sync.Mutex
	settings       *settings.Service
	library        librarySource
	releases       releaseSource
	downloads      downloadSource
	installs       installer
	saves          saveBackups
	store          *store

	updates       map[string]*Update
	verifications map[string]*VerifyState
	rollbacks     map[string]*Rollback
	journals      map[string]*SwapJournal
	history       []UpdateHistory
	status        DegradedStatus

	jobs    map[string]*job
	waiters map[string]chan install.Installation

	usageRecorder   func(usagestats.Event)
	historyRecorder func(history.Record) error

	ctx     context.Context
	cancel  context.CancelFunc
	closing bool
	wg      sync.WaitGroup
}

func NewService(
	settingsService *settings.Service,
	lib *library.Service,
	releases *sources.Service,
	downloads *download.Manager,
	installs *install.Service,
	saves *savebackup.Service,
) (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	s, err := newServiceAt(dir, settingsService)
	if err != nil {
		return nil, err
	}
	if lib != nil {
		s.library = lib
	}
	if releases != nil {
		s.releases = releases
	}
	if downloads != nil {
		s.downloads = downloads
	}
	if installs != nil {
		s.installs = installs
	}
	if saves != nil {
		s.saves = saves
	}
	return s, nil
}

func newServiceAt(dir string, settingsService *settings.Service) (*Service, error) {
	if dir == "" {
		return nil, errors.New("updates path unavailable")
	}
	return &Service{
		now:           time.Now,
		poll:          realPoll,
		settings:      settingsService,
		store:         newStore(dir),
		updates:       map[string]*Update{},
		verifications: map[string]*VerifyState{},
		rollbacks:     map[string]*Rollback{},
		journals:      map[string]*SwapJournal{},
		jobs:          map[string]*job{},
		waiters:       map[string]chan install.Installation{},
	}, nil
}

func realPoll() (<-chan time.Time, func()) {
	ticker := time.NewTicker(pollInterval)
	return ticker.C, ticker.Stop
}

//wails:ignore
func (s *Service) SetMoveRecoveryCheck(pending func(string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.movePending = pending
}

func (s *Service) config() settings.Settings {
	if s.settings == nil {
		return settings.Defaults()
	}
	return s.settings.GetSettings()
}

// emit is a var, as in the download package, so a test can record what the
// window is sent: application.Get() is nil outside a live wails app.
var emit = platform.Emit

// markDegradedLocked records a persist failure and notifies the frontend.
// The caller must hold s.mu.
func (s *Service) markDegradedLocked(err error) {
	s.status.Mark(err)
	emit(EventDegraded, s.status)
}

func (s *Service) clearDegradedLocked() {
	if s.status.Clear() {
		emit(EventDegraded, s.status)
	}
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	if s.library != nil {
		s.library.SetUpdateRecoveryCheck(s.recoveryPending)
	}
	return handoffgate.Startup(ctx, gateName, func() error { return s.startService(ctx, opts) })
}

// Until the store loads we don't know which games are safe. After that,
// only unfinished file transactions block play. Cleanup only removes an
// older backup and can safely finish later.
func (s *Service) recoveryPending(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.journals[id]
	return s.ctx == nil || s.closing || (j != nil && j.Kind != JournalCleanup)
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	startupCtx, cancel := context.WithCancel(ctx)
	stored, err := s.store.loadAll()
	if err != nil {
		s.store.block(err)
		s.ctx, s.cancel = nil, nil
		s.mu.Unlock()
		cancel()
		return err
	}
	s.store.block(nil)
	s.ctx, s.cancel = startupCtx, cancel
	for _, u := range stored.updates {
		item := u
		if item.State == StateUpdating || item.State == StateDownloading {
			item.State = StateFailed
			item.Error = interruptedUpdateText
			item.Step = ""
			item.Progress = 0
		}
		item.Planning = false
		item.Plan = nil
		// Availability and plans are derived from mutable source data. Never
		// expose a persisted offer before it has passed the current provenance
		// checks in this process.
		item.Availability = UpdateAvailability{Kind: KindNone, GameID: item.GameID}
		if item.State == StateAvailable || item.State == StateReady {
			item.State = StateIdle
		}
		s.updates[item.GameID] = &item
	}
	for _, v := range stored.verifications {
		state := v
		state.Running = false
		state.Repairing = false
		s.verifications[state.GameID] = &state
	}
	for _, r := range stored.rollbacks {
		entry := r
		s.rollbacks[entry.GameID] = &entry
	}
	for _, j := range stored.journals {
		entry := j
		s.journals[entry.GameID] = &entry
	}
	s.history = stored.history
	interrupted := make([]string, 0, len(s.updates))
	for _, u := range s.updates {
		if u.State == StateFailed {
			interrupted = append(interrupted, u.GameID)
		}
	}
	s.mu.Unlock()

	s.recoverJournals(startupCtx)

	// The rollback record and its offer are saved separately. Recovery may
	// have consumed a backup before the offer was updated.
	s.mu.Lock()
	for id, u := range s.updates {
		u.CanRollback = s.rollbacks[id] != nil
	}
	s.mu.Unlock()

	for _, gameID := range interrupted {
		// A failed recovery can still need staging as its only intact copy.
		s.mu.Lock()
		pending := s.journals[gameID] != nil
		s.mu.Unlock()
		if pending {
			continue
		}
		if game, ok := s.installedGame(gameID); ok {
			staging, err := stagingDir(game.InstallDir, gameID)
			if err != nil {
				slog.Error("resolve staging dir", "game", gameID, "err", err)
				continue
			}
			discardTree(staging)
		}
	}

	s.wg.Add(1)
	go s.housekeeping(startupCtx)

	if s.config().UpdateCheckAutomatically {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.checkAll(startupCtx)
		}()
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping(gateName) {
		return nil
	}
	s.mu.Lock()
	s.closing = true
	cancel := s.cancel
	for _, j := range s.jobs {
		j.cancel()
	}
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()

	s.mu.Lock()
	var err error
	// A refused start, and a service that never started, loaded nothing:
	// saving the empty picture would replace the file. Only a start that read
	// the file sets ctx.
	if s.ctx != nil && s.store.writable() == nil {
		err = s.persistLocked()
	}
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("persist updates on shutdown: %w", err)
	}
	return nil
}

func (s *Service) persistLocked() error {
	list := make([]Update, 0, len(s.updates))
	for _, u := range s.updates {
		list = append(list, *u)
	}
	sortUpdates(list)
	if err := s.store.saveUpdates(list); err != nil {
		return fmt.Errorf("save updates: %w", err)
	}
	return nil
}

func (s *Service) persistVerifyLocked() error {
	list := make([]VerifyState, 0, len(s.verifications))
	for _, v := range s.verifications {
		list = append(list, *v)
	}
	if err := s.store.saveVerifications(list); err != nil {
		return fmt.Errorf("save verifications: %w", err)
	}
	return nil
}

func (s *Service) persistRollbacksLocked() error {
	list := make([]Rollback, 0, len(s.rollbacks))
	for _, r := range s.rollbacks {
		list = append(list, *r)
	}
	if err := s.store.saveRollbacks(list); err != nil {
		return fmt.Errorf("save rollbacks: %w", err)
	}
	return nil
}

func (s *Service) persistJournalsLocked() error {
	list := make([]SwapJournal, 0, len(s.journals))
	for _, j := range s.journals {
		list = append(list, *j)
	}
	return s.store.saveJournals(list)
}

// setJournal persists a swap journal before the caller's first destructive
// filesystem step. A persist failure must not leave a journal in memory that
// disk recovery cannot see, so it is rolled back on error (invariant I.4).
func (s *Service) setJournal(j SwapJournal) error {
	if g, ok := s.installedGame(j.GameID); ok {
		j.Original = &library.InstalledUpdate{
			ID: g.ID, Executable: g.Executable, InstallDir: g.InstallDir,
			Version: g.Version, VersionSource: g.VersionSource, Provenance: g.Provenance,
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// An unfinished transaction owns its recovery paths until it is cleared.
	// Replacing its journal would lose the only record of those files.
	if s.journals[j.GameID] != nil {
		return errBusy
	}
	if j.Kind == JournalSwap && s.rollbacks[j.GameID] != nil {
		copyEntry := *s.rollbacks[j.GameID]
		j.PreviousRollback = &copyEntry
	}
	entry := j
	s.journals[j.GameID] = &entry
	if err := s.persistJournalsLocked(); err != nil {
		delete(s.journals, j.GameID)
		return err
	}
	return nil
}

func (s *Service) clearJournal(gameID string) error {
	s.mu.Lock()
	previous, ok := s.journals[gameID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	if previous.RetainedPrevious != "" && previous.Kind != JournalCleanup {
		// The install is committed. Persist a cleanup-only phase before removing
		// the retained backup: recovery must never undo the new install after
		// some (or all) of that older backup has already been deleted.
		cleanup := *previous
		cleanup.Kind = JournalCleanup
		s.journals[gameID] = &cleanup
		if err := s.persistJournalsLocked(); err != nil {
			s.journals[gameID] = previous
			s.mu.Unlock()
			return err
		}
		previous = &cleanup
	}
	s.mu.Unlock()
	if previous.RetainedPrevious != "" {
		if err := previous.checkCleanupTarget(); err != nil {
			return err
		}
		if err := storage.RemoveTree(previous.RetainedPrevious); err != nil {
			slog.Warn("retained update backup cleanup deferred", "gameId", gameID, "error", err)
			return nil
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journals[gameID] == nil {
		return nil
	}
	if s.journals[gameID] != previous {
		return errBusy
	}
	delete(s.journals, gameID)
	if err := s.persistJournalsLocked(); err != nil {
		s.journals[gameID] = previous
		if previous.Kind == JournalCleanup {
			slog.Warn("update cleanup journal removal deferred", "gameId", gameID, "error", err)
			return nil
		}
		return err
	}
	return nil
}

func sortUpdates(list []Update) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].GameID < list[j-1].GameID; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func (s *Service) snapshot(gameID string) (Update, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.updates[gameID]
	if !ok {
		return Update{}, false
	}
	return *u, true
}

// mutate publishes a change only once it has reached disk. A refused
// start must release its job slot without starting any background work.
func (s *Service) mutate(gameID string, apply func(*Update)) (Update, error) {
	return s.saveChange(gameID, apply, false)
}

// endUpdate is for a job that has already ended. A failed write must not
// put a finished operation back into a running state.
func (s *Service) endUpdate(gameID string, apply func(*Update)) (Update, error) {
	return s.saveChange(gameID, apply, true)
}

func (s *Service) saveChange(gameID string, apply func(*Update), ending bool) (Update, error) {
	s.mu.Lock()
	u := s.updates[gameID]
	if u == nil {
		s.mu.Unlock()
		return Update{}, errNotTracked
	}
	err := s.persistChangeLocked(u, apply, ending)
	snap := *u
	s.mu.Unlock()
	if err == nil || ending {
		emit(EventUpdated, snap)
	}
	return snap, err
}

func (s *Service) persistChangeLocked(u *Update, apply func(*Update), ending bool) error {
	before := *u
	apply(u)
	if err := s.persistLocked(); err != nil {
		attempted := *u
		*u = before
		if ending {
			// As on startup, release transient flags and never offer a
			// plan for a version that was already installed or rolled back.
			u.Planning = false
			u.Step, u.Message, u.Progress = "", "", 0
			if before.State == StateUpdating || before.State == StateDownloading {
				u.State = StateAvailable
			}
			if attempted.State == StateIdle || attempted.State == StateFailed {
				u.State = attempted.State
			}
			if attempted.Plan == nil {
				u.Plan, u.InstallID, u.DownloadID = nil, "", ""
				u.Availability = attempted.Availability
				u.CanRollback = s.rollbacks[u.GameID] != nil
			}
			u.Error = errUpdateStateUnsaved.Error()
			if attempted.Error != "" {
				u.Error = attempted.Error + "\n" + u.Error
			}
		}
		s.markDegradedLocked(err)
		return fmt.Errorf("%w: %w", errUpdateStateUnsaved, err)
	}
	s.clearDegradedLocked()
	return nil
}

// Progress and task links are advisory. Their write failure must not
// abandon a running transfer or prevent its rollback. The swap journal
// guards the actual file operations independently.
func (s *Service) updateProgress(gameID string, apply func(*Update)) {
	if _, err := s.mutate(gameID, apply); err != nil {
		slog.Warn("persist update progress", "game", gameID, "error", err)
	}
}

// Startup recovery has no caller waiting for an event and must continue
// through the other games even when one state cannot be saved.
func (s *Service) updateFieldsBestEffort(gameID string, apply func(*Update)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.updates[gameID]; u != nil {
		if err := s.persistChangeLocked(u, apply, false); err != nil {
			slog.Error("persist recovered update", "game", gameID, "error", err)
		}
	}
}

// forgetRollbackBestEffort removes gameID's kept-previous-version record and
// persists it, rolling back and marking the service degraded on failure. See
// updateFieldsBestEffort for why this stays a logged best effort rather than
// a propagated error. It reports whether the record is gone, so a caller that
// deletes the copy the record points at can tell when it must not.
func (s *Service) forgetRollbackBestEffort(gameID string) bool {
	s.mu.Lock()
	entry, ok := s.rollbacks[gameID]
	if !ok {
		s.mu.Unlock()
		return true
	}
	delete(s.rollbacks, gameID)
	if err := s.persistRollbacksLocked(); err != nil {
		s.rollbacks[gameID] = entry
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist rollbacks", "game", gameID, "error", err)
		return false
	}
	s.clearDegradedLocked()
	s.mu.Unlock()
	return true
}

// planProgress reports progress of a long planning step without persisting it:
// the numbers are transient and a disk write every tick would be pointless.
func (s *Service) planProgress(gameID string, apply func(*Update)) {
	s.mu.Lock()
	u, ok := s.updates[gameID]
	if !ok {
		s.mu.Unlock()
		return
	}
	apply(u)
	snap := *u
	s.mu.Unlock()
	emit(EventUpdated, snap)
}

func (s *Service) GetUpdates() []Update {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]Update, 0, len(s.updates))
	for _, u := range s.updates {
		list = append(list, *u)
	}
	sortUpdates(list)
	return list
}

// WorkRunning reports whether a game update, a repair or a rollback writes a
// game's files now: a repair, a rollback (it swaps the game's folder with the
// previous version), a torrent-reuse update (its download writes into the
// installation), or another job of StartUpdate past its download (unpacking,
// applying a patch, backing up, swapping, cleaning up). The self-update asks
// it before it quits the launcher, whose shutdown cancels the job and puts the
// files back; an in-place download is not resumed after a restart. A job that
// waits on a download into the downloads folder is not counted: that download
// resumes after a restart.
//
//wails:ignore
func (s *Service) WorkRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, active := range s.rollbackActive {
		if active {
			return true
		}
	}
	for gameID, j := range s.jobs {
		if j.kind == jobRepair || j.kind == jobInPlaceUpdate {
			return true
		}
		u := s.updates[gameID]
		if u != nil && u.State == StateUpdating && u.Step != "" && u.Step != StepDownload {
			return true
		}
	}
	return false
}

//wails:ignore
func (s *Service) Busy(gameID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[gameID] != nil || s.rollbackActive[gameID]
}

func (s *Service) GetUpdate(gameID string) (Update, error) {
	u, ok := s.snapshot(gameID)
	if !ok {
		return Update{}, errNotTracked
	}
	return u, nil
}

func (s *Service) GetHistory(gameID string) []UpdateHistory {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]UpdateHistory, 0, len(s.history))
	for i := len(s.history) - 1; i >= 0; i-- {
		if gameID == "" || s.history[i].GameID == gameID {
			out = append(out, s.history[i])
		}
	}
	return out
}

func (s *Service) installedGame(gameID string) (library.Game, bool) {
	if s.library == nil {
		return library.Game{}, false
	}
	for _, g := range s.library.GetInstalledGames() {
		if g.ID == gameID && g.External == nil {
			return g, true
		}
	}
	return library.Game{}, false
}

func (s *Service) isExternal(gameID string) bool {
	if s.library == nil {
		return false
	}
	for _, g := range s.library.GetInstalledGames() {
		if g.ID == gameID {
			return g.External != nil
		}
	}
	return false
}

func (s *Service) running(gameID string) bool {
	if s.library == nil {
		return false
	}
	for _, id := range s.library.GetRunningGames() {
		if id == gameID {
			return true
		}
	}
	return false
}

func installedOf(g library.Game) InstalledGame {
	return InstalledGame{
		InstalledAt:       g.InstalledAt,
		GameID:            g.ID,
		CanonicalGameID:   g.CanonicalGameID,
		Title:             g.Title,
		InstallDir:        g.InstallDir,
		Executable:        g.Executable,
		ReleaseID:         g.ReleaseID,
		SourceID:          g.SourceID,
		DistributionID:    g.DistributionID,
		ReleaseUploadedAt: g.ReleaseUploadedAt,
		Version:           g.Version,
		VersionSource:     versionSourceOf(g.VersionSource),
		SizeBytes:         g.SizeBytes,
	}
}

func versionSourceOf(raw string) VersionSource {
	switch raw {
	case string(VersionSourceRelease):
		return VersionSourceRelease
	case "pe_metadata", string(VersionSourceExecutable), "version_file":
		return VersionSourceExecutable
	case string(VersionSourceManifest):
		return VersionSourceManifest
	case string(VersionSourceManual):
		return VersionSourceManual
	default:
		return VersionSourceUnknown
	}
}

// CheckUpdates recomputes availability for every installed game. When the
// service has not completed ServiceStartup yet there is no context to run
// the check under, so it is skipped rather than run with a substitute
// context (invariant 20): the caller still gets whatever was already known.
func (s *Service) CheckUpdates() []Update {
	s.mu.Lock()
	ctx := s.ctx
	s.mu.Unlock()
	if ctx != nil {
		s.checkAll(ctx)
	}
	return s.GetUpdates()
}

func (s *Service) CheckGame(gameID string) (Update, error) {
	if handoffgate.HeldBack(gateName) {
		return Update{}, fmt.Errorf("%w: %w", errStoreUnloaded, errHeldBack)
	}
	if s.isExternal(gameID) {
		return Update{}, errExternalGame
	}
	game, ok := s.installedGame(gameID)
	if !ok {
		return Update{}, errNotTracked
	}
	if err := s.check(game); err != nil {
		return Update{}, err
	}
	u, ok := s.snapshot(gameID)
	if !ok {
		return Update{}, errNotTracked
	}
	return u, nil
}

func (s *Service) checkAll(ctx context.Context) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if s.library == nil {
		return
	}
	games := s.library.GetInstalledGames()
	known := make(map[string]bool, len(games))
	var installed []library.Game
	for _, game := range games {
		if game.External == nil && !known[game.ID] {
			known[game.ID] = true
			installed = append(installed, game)
		}
	}
	if err := s.checkGames(ctx, installed); err != nil {
		if ctx.Err() == nil {
			slog.Error("check updates", "error", err)
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	s.prune(known)
}

// prune drops tracked updates and verifications for games no longer
// installed. A persist failure rolls the deleted entries back into memory
// instead of leaving them removed only in RAM (invariant I.4), marks the
// service degraded and logs: prune runs from checkAll in the background, so
// there is no caller left to hand the error to.
func (s *Service) prune(known map[string]bool) {
	s.mu.Lock()
	removedUpdates := map[string]*Update{}
	removedVerifications := map[string]*VerifyState{}
	for id := range s.updates {
		if known[id] {
			continue
		}
		removedUpdates[id] = s.updates[id]
		if v, ok := s.verifications[id]; ok {
			removedVerifications[id] = v
		}
	}
	if len(removedUpdates) == 0 {
		s.mu.Unlock()
		return
	}
	for id := range removedUpdates {
		delete(s.updates, id)
		delete(s.verifications, id)
	}
	restore := func() {
		for id, u := range removedUpdates {
			s.updates[id] = u
		}
		for id, v := range removedVerifications {
			s.verifications[id] = v
		}
	}
	if err := s.persistLocked(); err != nil {
		restore()
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist pruned updates", "error", err)
		return
	}
	if err := s.persistVerifyLocked(); err != nil {
		restore()
		if persistErr := s.persistLocked(); persistErr != nil {
			slog.Error("restore updates on disk after failed verification prune", "error", persistErr)
		}
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist pruned verifications", "error", err)
		return
	}
	s.clearDegradedLocked()
	s.mu.Unlock()
}

func (s *Service) resolveAvailability(game library.Game) UpdateAvailability {
	list := s.releases.ReleasesFor(game.CanonicalGameID, game.Title)
	return s.resolveList(game, list)
}

func (s *Service) resolveList(game library.Game, list []sources.Release) UpdateAvailability {
	game = s.bindLegacyDistribution(game, list)
	availability := ResolveUpdate(installedOf(game), list, PatchesFrom(list))
	availability.GameID = game.ID
	return availability
}

func (s *Service) check(game library.Game) error {
	if s.releases == nil {
		return nil
	}
	s.resolveMu.Lock()
	defer s.resolveMu.Unlock()
	result := checkResult{game.ID, game.Title, s.resolveAvailability(game)}
	return s.publishChecks([]checkResult{result})
}

type checkResult struct {
	gameID, title string
	availability  UpdateAvailability
}

func (s *Service) checkGames(ctx context.Context, games []library.Game) error {
	if s.releases == nil || len(games) == 0 {
		return nil
	}
	s.resolveMu.Lock()
	defer s.resolveMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	var lists [][]sources.Release
	if batch, ok := s.releases.(interface {
		ReleasesForGames(context.Context, []sources.ReleaseTarget) [][]sources.Release
	}); ok && len(games) > 1 {
		targets := make([]sources.ReleaseTarget, len(games))
		for i, game := range games {
			targets[i] = sources.ReleaseTarget{ID: game.CanonicalGameID, Title: game.Title}
		}
		lists = batch.ReleasesForGames(ctx, targets)
	}
	results := make([]checkResult, 0, len(games))
	for i, game := range games {
		if err := ctx.Err(); err != nil {
			return err
		}
		var availability UpdateAvailability
		if lists != nil {
			availability = s.resolveList(game, lists[i])
		} else {
			availability = s.resolveAvailability(game)
		}
		results = append(results, checkResult{game.ID, game.Title, availability})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.publishChecks(results)
}

func (s *Service) applyCheckLocked(current *Update, result checkResult) bool {
	availability := result.availability
	busy := current.State == StateDownloading || current.State == StateUpdating
	previous := current.Availability
	changed := availabilityChanged(previous, availability)
	current.Title = result.title
	current.CheckedAt = time.Now()
	current.CanRollback = s.rollbacks[result.gameID] != nil
	if !busy {
		current.Availability = availability
		if changed {
			current.Plan = nil
			current.DownloadID = ""
			current.Error = ""
		}
		switch {
		case availability.Available && (current.State != StateReady || changed):
			current.State = StateAvailable
		case !availability.Available:
			current.State = StateIdle
			current.Plan = nil
		}
	}
	return !busy && availability.Available && changed
}

// Only replace entries under the lock after all resolution has finished.
// Keep their old pointers for a full rollback if the single save fails.
func (s *Service) publishChecks(results []checkResult) error {
	previous := make(map[string]*Update, len(results))
	snapshots := make([]Update, len(results))
	notify := make([]bool, len(results))
	s.mu.Lock()
	// A synchronous single-game lookup can run before the service starts.
	// Once started, shutdown cancels both single and background publication.
	if s.ctx != nil && s.ctx.Err() != nil {
		err := s.ctx.Err()
		s.mu.Unlock()
		return err
	}
	for i, result := range results {
		id := result.gameID
		old := s.updates[id]
		previous[id] = old
		current := &Update{GameID: id}
		if old != nil {
			*current = *old
		}
		notify[i] = s.applyCheckLocked(current, result)
		s.updates[id] = current
		snapshots[i] = *current
	}
	if err := s.persistLocked(); err != nil {
		for id, old := range previous {
			if old == nil {
				delete(s.updates, id)
			} else {
				s.updates[id] = old
			}
		}
		s.markDegradedLocked(err)
		s.mu.Unlock()
		return fmt.Errorf("persist update checks: %w", err)
	}
	s.clearDegradedLocked()
	s.mu.Unlock()
	for i, snap := range snapshots {
		emit(EventUpdated, snap)
		if notify[i] {
			availability := snap.Availability
			slog.Info("update available", "game", snap.GameID, "kind", availability.Kind,
				"from", availability.InstalledVersion, "to", availability.TargetVersion,
				"strategy", availability.Strategy, "confidence", availability.Confidence)
			emit(EventAvailable, snap)
		}
	}
	return nil
}

func availabilityChanged(a, b UpdateAvailability) bool {
	return a.Available != b.Available || a.Kind != b.Kind ||
		a.InstalledReleaseID != b.InstalledReleaseID || a.InstalledVersion != b.InstalledVersion ||
		a.TargetReleaseID != b.TargetReleaseID || a.TargetVersion != b.TargetVersion ||
		a.SourceID != b.SourceID || a.DistributionID != b.DistributionID ||
		!samePlanTime(a.InstalledReleaseUploadedAt, b.InstalledReleaseUploadedAt) ||
		!samePlanTime(a.TargetReleaseUploadedAt, b.TargetReleaseUploadedAt)
}

func (s *Service) bindLegacyDistribution(game library.Game, releases []sources.Release) library.Game {
	if game.SourceID == "" || game.ReleaseID == "" || s.library == nil ||
		(game.DistributionID != "" && game.ReleaseUploadedAt != nil) {
		return game
	}
	var match *sources.Release
	for i := range releases {
		r := &releases[i]
		if r.ID != game.ReleaseID || r.SourceID != game.SourceID || r.DistributionID == "" ||
			(game.DistributionID != "" && r.DistributionID != game.DistributionID) {
			continue
		}
		if match != nil {
			return game
		}
		match = r
	}
	if match == nil {
		return game
	}
	var releaseUploadedAt *time.Time
	if game.ReleaseUploadedAt == nil && game.Version == releaseVersion(*match) &&
		(game.InstalledAt.IsZero() || match.UploadedAt == nil || !match.UploadedAt.After(game.InstalledAt)) {
		releaseUploadedAt = match.UploadedAt
	}
	if game.DistributionID != "" && releaseUploadedAt == nil {
		return game
	}
	bound, err := s.library.BindDistribution(game.ID, game.SourceID, game.ReleaseID, match.DistributionID, releaseUploadedAt)
	if err != nil {
		slog.Warn("bind legacy installation to distribution", "game", game.ID, "error", err)
		return game
	}
	return bound
}

// HandleSourcesRefreshed re-resolves availability once new releases arrive.
// The recheck runs in its own goroutine because it walks every installed
// game, but that goroutine is counted in s.wg and refuses to start once the
// service is closing or has no context yet, so ServiceShutdown never races a
// check still writing state after it returns (invariant 19).
//
//wails:ignore
func (s *Service) HandleSourcesRefreshed() {
	if !s.config().UpdateCheckAutomatically {
		return
	}
	s.mu.Lock()
	if s.closing || s.ctx == nil {
		s.mu.Unlock()
		return
	}
	ctx := s.ctx
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		s.checkAll(ctx)
	}()
}

// HandleInstallFinished routes installer results back to a waiting update job.
// An install nobody waits for is a fresh installation: it gets a manifest right
// away, while the files are still exactly what the installer produced.
//
//wails:ignore
func (s *Service) HandleInstallFinished(item install.Installation) {
	s.mu.Lock()
	waiter, ok := s.waiters[item.DownloadID]
	if ok {
		delete(s.waiters, item.DownloadID)
	}
	s.mu.Unlock()
	if ok {
		waiter <- item
		close(waiter)
		return
	}
	// An image is outside updates, so it has nothing to build a manifest for.
	if item.Status != install.StatusCompleted || item.GameID == "" || item.Type == install.TypeImage {
		return
	}
	if err := s.BuildManifest(item.GameID); err != nil {
		slog.Warn("manifest after install", "game", item.GameID, "install", item.ID, "error", err)
	}
}

// HandleSessionEnded drops the kept previous version after a real play session.
//
//wails:ignore
func (s *Service) HandleSessionEnded(gameID string, seconds int64) {
	if time.Duration(seconds)*time.Second < minSuccessfulSession {
		return
	}
	s.mu.Lock()
	entry, ok := s.rollbacks[gameID]
	if !ok || !entry.AwaitLaunch || s.rollbackActive[gameID] || s.journals[gameID] != nil || s.jobs[gameID] != nil {
		s.mu.Unlock()
		return
	}
	path := entry.Path
	delete(s.rollbacks, gameID)
	if err := s.persistRollbacksLocked(); err != nil {
		s.rollbacks[gameID] = entry
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist rollbacks after session end", "game", gameID, "error", err)
		return
	}
	var beforeUpdate *Update
	if u, tracked := s.updates[gameID]; tracked {
		before := *u
		beforeUpdate = &before
		u.CanRollback = false
	}
	if err := s.persistLocked(); err != nil {
		// rollbacks.json already committed the removal above; restoring the
		// in-memory entry here would only put memory out of sync with disk
		// again, so only the update flag is rolled back (invariant I.4).
		if beforeUpdate != nil {
			*s.updates[gameID] = *beforeUpdate
		}
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist updates after session end", "game", gameID, "error", err)
		return
	}
	s.clearDegradedLocked()
	s.mu.Unlock()

	slog.Info("previous version removed after a successful launch", "game", gameID, "path", path)
	discardTree(path)
}

func (s *Service) housekeeping(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(housekeepingInterval)
	defer ticker.Stop()
	s.sweepPrevious()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweepPrevious()
		}
	}
}

// sweepPrevious removes kept-previous-version directories past their
// KeepUntil deadline. A persist failure rolls the removed rollback entries
// (and the update flags they cleared) back into memory and skips deleting
// their directories, so a state file the disk refused to write never causes
// a backup to be deleted while memory still thinks it exists.
func (s *Service) sweepPrevious() {
	now := time.Now()
	var stale []string
	s.mu.Lock()
	removedRollbacks := map[string]*Rollback{}
	changedUpdates := map[string]Update{}
	for id, entry := range s.rollbacks {
		// A job's backup copy lands in this very .previous before it is journaled.
		if s.rollbackActive[id] || s.journals[id] != nil || s.jobs[id] != nil {
			continue
		}
		if entry.KeepUntil == nil || now.Before(*entry.KeepUntil) {
			continue
		}
		stale = append(stale, entry.Path)
		removedRollbacks[id] = entry
		delete(s.rollbacks, id)
		if u, ok := s.updates[id]; ok {
			changedUpdates[id] = *u
			u.CanRollback = false
		}
	}
	if len(stale) == 0 {
		s.mu.Unlock()
		return
	}
	restore := func() {
		for id, entry := range removedRollbacks {
			s.rollbacks[id] = entry
		}
		for id, before := range changedUpdates {
			if u, ok := s.updates[id]; ok {
				*u = before
			}
		}
	}
	if err := s.persistRollbacksLocked(); err != nil {
		restore()
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist rollbacks during sweep", "error", err)
		return
	}
	if err := s.persistLocked(); err != nil {
		restore()
		if persistErr := s.persistRollbacksLocked(); persistErr != nil {
			slog.Error("restore rollbacks on disk after failed sweep persist", "error", persistErr)
		}
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist updates during sweep", "error", err)
		return
	}
	s.clearDegradedLocked()
	s.mu.Unlock()

	for _, path := range stale {
		slog.Info("previous version expired", "path", path)
		discardTree(path)
	}
}

// beginJob claims the job slot for gameID. It refuses instead of starting
// when the service has not completed ServiceStartup yet (s.ctx is nil):
// invariant 20 forbids substituting context.Background() here, so a job that
// cannot be tied to the service's lifecycle simply does not start.
func (s *Service) beginJob(gameID string) (context.Context, bool) {
	return s.beginJobOf(gameID, jobOther)
}

// beginJobOf claims the slot and counts the job in s.wg in the same hold of
// s.mu that checks closing (I-6): ServiceShutdown either refuses the job or
// waits for it, the start before the job's goroutine included. A claimed job
// ends with finishJob on every path, in its goroutine or where its start
// fails.
func (s *Service) beginJobOf(gameID string, kind jobKind) (context.Context, bool) {
	s.mu.Lock()
	pending := s.journals[gameID]
	if s.closing || s.ctx == nil || s.jobs[gameID] != nil || s.rollbackActive[gameID] || (pending != nil && pending.Kind != JournalCleanup) {
		s.mu.Unlock()
		return nil, false
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.jobs[gameID] = &job{cancel: cancel, done: make(chan struct{}), kind: kind}
	s.wg.Add(1)
	s.mu.Unlock()
	if pending != nil {
		// Reserve the job while retrying cleanup so no other transaction can
		// race its files. A released antivirus handle needs no app restart.
		err := s.clearJournal(gameID)
		s.mu.Lock()
		blocked := err != nil || s.journals[gameID] != nil
		s.mu.Unlock()
		if blocked {
			s.finishJob(gameID)
			return nil, false
		}
	}
	return ctx, true
}

// finishJob frees the slot beginJobOf claimed and drops its count in s.wg.
func (s *Service) finishJob(gameID string) {
	s.endJob(gameID)
	s.wg.Done()
}

func (s *Service) endJob(gameID string) {
	s.mu.Lock()
	j := s.jobs[gameID]
	delete(s.jobs, gameID)
	s.mu.Unlock()
	if j == nil {
		return
	}
	j.cancel()
	close(j.done)
}

// CancelVerify stops the file check or the repair running for gameID. It
// returns once the stop is asked; the run ends with verify:completed or
// repair:completed marked Stopped and carrying the verdict from before it.
// Any other job in the slot is refused: an update is stopped by CancelUpdate.
func (s *Service) CancelVerify(gameID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[gameID]
	switch {
	case j == nil && !s.rollbackActive[gameID]:
		return errNotTracked
	case j == nil || (j.kind != jobVerify && j.kind != jobRepair):
		return errBusy
	}
	j.cancel()
	return nil
}

func (s *Service) cancelJob(gameID string) {
	s.mu.Lock()
	j := s.jobs[gameID]
	s.mu.Unlock()
	if j != nil {
		j.cancel()
	}
}

// appendHistory records entry in the update-history journal. A persist
// failure rolls the journal back to its previous contents, marks the
// service degraded and logs: appendHistory runs from the background update
// goroutine, which has nothing more useful to do with the error than log it.
func (s *Service) appendHistory(entry UpdateHistory) {
	s.mu.Lock()
	previous := append([]UpdateHistory(nil), s.history...)
	s.history = append(s.history, entry)
	if len(s.history) > maxHistory {
		s.history = s.history[len(s.history)-maxHistory:]
	}
	list := append([]UpdateHistory(nil), s.history...)
	if err := s.store.saveHistory(list); err != nil {
		s.history = previous
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist update history", "error", err)
		return
	}
	s.clearDegradedLocked()
	s.mu.Unlock()
}

func (s *Service) finishHistory(id, status, message string) {
	now := time.Now()
	s.mu.Lock()
	previous := append([]UpdateHistory(nil), s.history...)
	for i := range s.history {
		if s.history[i].ID != id {
			continue
		}
		s.history[i].Status = status
		s.history[i].Error = message
		s.history[i].CompletedAt = &now
		break
	}
	list := append([]UpdateHistory(nil), s.history...)
	if err := s.store.saveHistory(list); err != nil {
		s.history = previous
		s.markDegradedLocked(err)
		s.mu.Unlock()
		slog.Error("persist update history", "error", err)
		return
	}
	s.clearDegradedLocked()
	s.mu.Unlock()
}

func (s *Service) recheck(gameID string) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if _, err := s.CheckGame(gameID); err != nil {
			slog.Warn("recheck update", "game", gameID, "err", err)
		}
	}()
}

func stagingDir(installDir, gameID string) (string, error) {
	if installDir == "" {
		return "", errEmptyInstallDir
	}
	if gameID == "" {
		return "", errors.New("идентификатор игры не задан")
	}
	if !filepath.IsLocal(gameID) || gameID == "." || filepath.Base(gameID) != gameID {
		return "", fmt.Errorf("%w: invalid staging ID", errSwapFailed)
	}
	return filepath.Join(filepath.Dir(installDir), stagingDirName, gameID), nil
}

func previousDir(installDir string) (string, error) {
	if installDir == "" {
		return "", errEmptyInstallDir
	}
	return installDir + previousSuffix, nil
}

func newID() string {
	return storage.NewID("u")
}

func relativeExecutable(installDir, executable string) string {
	if installDir == "" || executable == "" {
		return ""
	}
	rel, err := filepath.Rel(installDir, executable)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	return rel
}
