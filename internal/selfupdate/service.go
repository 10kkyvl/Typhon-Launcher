package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"typhon/internal/app"
	"typhon/internal/handoffgate"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/uierr"
	"typhon/internal/version"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventStatus       = "launcher:update_status"
	EventProgress     = "launcher:update_progress"
	EventReleaseNotes = "launcher:release_notes"
)

// checkInterval is how often a running launcher asks whether a release went
// out. Someone sitting in the launcher when a version ships should hear
// about it in minutes, not hours; the manifest is a few kilobytes served
// with no-store, so the backend does not notice the difference.
var checkInterval = 15 * time.Minute

// checkRetryBase is the first pause after a failed quiet check, doubling on
// every further failure up to checkInterval. The check at startup fails for
// a boring reason more often than not: the launcher autostarted before the
// network came up. Waiting a whole interval for the next attempt would leave
// the user without the update for as long as they stay in.
var checkRetryBase = 30 * time.Second

var errNoUpdateChecked = uierr.New("selfupdate.check_first", "selfupdate: check for an update before downloading")

// startWorker is a seam for tests: the real one spawns a detached process.
var startWorker = startUpdateWorker

// onCheckJoined lets a test observe a second caller attaching to the check in
// flight, the moment that decides whether it shares one request or starts its own.
var onCheckJoined = func() {}

// onQuietCheckDone lets a test observe a background check finishing, once
// its status is committed and before the schedule decides on the next one.
var onQuietCheckDone = func() {}

// restartGrace is added to the worker's parentExitTimeout before the launcher
// concludes that it was never replaced. The worker counts that timeout from
// its own start, which comes after ours: without the margin the launcher could
// report a miss while the worker is still willing to wait.
var restartGrace = 15 * time.Second

type Service struct {
	mu     sync.Mutex
	dir    string
	client *Client
	store  *Store
	notes  *notesStore
	status Status
	// busy covers download, apply and dismiss. A manifest check is tracked
	// separately in check so a user action can cancel it instead of bouncing off.
	busy           bool
	check          *checkCall
	downloadCancel context.CancelFunc
	restart        *time.Timer
	// onRestartMissed is a test seam on the instance rather than a package
	// variable: the timer that calls it outlives the test that armed it.
	onRestartMissed func()
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup

	portable        bool
	currentVersion  string
	pendingArtifact *Artifact
	pendingVersion  string
	readyPath       string
	readyArtifact   *Artifact
	outcome         Outcome
	notesState      notesState
	skippedVersion  string
	rollbackPending bool

	beta          BetaAccess
	offerArtifact *Artifact
	offerVersion  string

	// Seamless update (see handoff_old.go and handoff_new.go).
	handoffRunning    atomic.Bool
	handoffWindow     *application.WebviewWindow
	handoffBackground func() string
	handoffBlocker    func() bool
	beforeGateOpens   []func(context.Context) error
	handoffSpec       *HandoffSpec // set only in a successor launcher
	handoffFinished   bool
	handoffOldGone    bool // the old process exited; the held-back cleanup may run
	handoffPainting   bool // WebKit is drawing the hidden window
	handoffRevealed   bool // the successor's window is on screen
	handoffSettled    bool // the successor has become an ordinary application
	handoffRevealedAt time.Time
	handoffWaiting    bool // the old process is slow to exit; the update screen says so
	successorQuit     func()
	successorQuitting bool // QuitWaitingSuccessor has asked to quit
	// owedUndo puts the previous launcher back after a failed hand-off whose
	// own undo failed; nil when nothing is owed.
	owedUndo func() error
	// heldLaunch is the last second launch set aside during a hand-over;
	// launchReplay handles it if the hand-over fails.
	heldLaunch   []string
	launchReplay func(args []string)
	renderOnce   sync.Once
	renderErr    error
}

func NewService() (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("selfupdate: resolve config dir: %w", err)
	}
	_, portable, err := settings.PortableDir()
	if err != nil {
		return nil, fmt.Errorf("selfupdate: resolve portable mode: %w", err)
	}
	base, err := manifestBaseURL()
	if err != nil {
		return nil, fmt.Errorf("selfupdate: resolve manifest url: %w", err)
	}
	updatePortable, err := updatesPortable(portable)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: resolve update mode: %w", err)
	}
	client, err := NewClient(base)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: create client: %w", err)
	}
	store, err := NewStore(dir)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: create store: %w", err)
	}
	notes, err := newNotesStore(dir)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: create release notes store: %w", err)
	}
	return &Service{
		dir:            dir,
		client:         client,
		store:          store,
		notes:          notes,
		portable:       updatePortable,
		currentVersion: app.Version,
	}, nil
}

//wails:ignore
func (s *Service) SetBetaAccess(access BetaAccess) {
	s.mu.Lock()
	s.beta = access
	s.mu.Unlock()
}

// Observable in tests without constructing a native application.
var emit = platform.Emit

func deriveState(v stored) State {
	if v.Artifact != nil && v.ReadyPath != "" {
		return StateReady
	}
	if v.AvailableVersion != "" {
		return StateAvailable
	}
	return StateIdle
}

func statusFromStored(v stored, currentVersion string) Status {
	return Status{
		State:            deriveState(v),
		CurrentVersion:   currentVersion,
		AvailableVersion: v.AvailableVersion,
		Notes:            v.Notes,
		PublishedAt:      v.PublishedAt,
		CheckedAt:        v.CheckedAt,
	}
}

func errorStatus(current Status, code string, cause error) Status {
	next := current
	next.Error = cause.Error()
	next.ErrorCode = code
	return next
}

func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	startupCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.ctx, s.cancel = startupCtx, cancel
	v, err := s.store.Load()
	if err != nil {
		s.cancel = nil
		s.mu.Unlock()
		cancel()
		return fmt.Errorf("selfupdate: load state: %w", err)
	}
	s.skippedVersion = v.SkippedVersion
	s.mu.Unlock()

	// A release-notes file this launcher cannot read costs the user a
	// changelog, not the ability to update: the store switches to read-only
	// and every later save reports why.
	notes, notesErr := s.notes.Load()
	if notesErr != nil {
		slog.Warn("selfupdate: load release notes", "error", notesErr)
	}
	s.mu.Lock()
	s.notesState = notes
	s.mu.Unlock()

	// Best effort on purpose: this only tells a future installer run where the
	// launcher lives, and a registry it cannot write is no reason to refuse to
	// start. Updates still carry the directory on the installer command line.
	if s.portable {
		if err := s.recoverPortable(); err != nil {
			s.mu.Lock()
			s.cancel = nil
			s.mu.Unlock()
			cancel()
			return err
		}
	} else if err := recordInstallDir(); err != nil {
		slog.Warn("record install dir", "error", err)
	}

	s.recoverRollback()

	if err := s.takeOutcome(); err != nil {
		return err
	}
	if err := s.dropStaleWorker(); err != nil {
		return err
	}

	// currentVersion moves only when an update is actually installed, so a
	// record kept from before the restart still claims the version this build
	// already is. Left alone it shows up as "update available" for the running
	// version and keeps its installer alive in the cache forever.
	stale, err := s.staleForCurrent(v)
	if err != nil {
		return err
	}
	successor := s.successorPending()
	if stale {
		v = stored{CheckedAt: v.CheckedAt, SkippedVersion: v.SkippedVersion}
		// A successor of a seamless update keeps the record on disk until the
		// old launcher is gone: if the hand-off is rolled back, the old one
		// still needs the downloaded update it offers again.
		if !successor {
			if serr := s.store.Save(v); serr != nil {
				return fmt.Errorf("selfupdate: persist cleared state: %w", serr)
			}
		}
	}

	if v.ReadyPath != "" && v.Artifact != nil {
		v, err = s.vetReady(startupCtx, v)
		if err != nil {
			return err
		}
	}

	s.mu.Lock()
	s.status = statusFromStored(v, s.currentVersion)
	if s.status.State == StateReady {
		s.readyPath = v.ReadyPath
		s.readyArtifact = v.Artifact
	}
	keepVersion := ""
	if s.status.State == StateReady || s.status.State == StateAvailable {
		keepVersion = s.status.AvailableVersion
	}
	s.mu.Unlock()

	if !successor {
		if err := s.cleanupCache(startupCtx, keepVersion); err != nil {
			if ctxErr := startupCtx.Err(); ctxErr != nil {
				return fmt.Errorf("selfupdate: clean cache: %w", ctxErr)
			}
			// The cache is disposable and the state it must not lose is already
			// loaded: a scanner holding a file without FILE_SHARE_DELETE is no
			// reason to refuse to start, and the next start sweeps again.
			slog.Warn("selfupdate: clean cache", "error", err)
		}
	}

	s.wg.Add(1)
	go s.periodicCheck()
	return nil
}

func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	cancel := s.cancel
	download := s.downloadCancel
	restart := s.restart
	s.restart = nil
	s.mu.Unlock()
	if download != nil {
		download()
	}
	if cancel != nil {
		cancel()
	}
	if restart != nil && restart.Stop() {
		s.wg.Done()
	}
	s.wg.Wait()
	// The last chance in this process: a launcher left parked with its name
	// empty cannot be started again to recover itself.
	if err := s.payOwedUndo(); err != nil {
		slog.Error("selfupdate: the previous launcher is still parked, the next start puts it back", "error", err)
	}
	return nil
}

// vetReady decides whether the installer state.json calls ready can still be
// trusted. A path that is not <cache>/<version>/<name> is dropped from the
// record and the file behind it is left alone; a file that fails verification
// is deleted, but the record goes either way so that nothing later offers or
// installs an artifact that failed to be removed.
func (s *Service) vetReady(ctx context.Context, v stored) (stored, error) {
	_, _, pathErr := artifactRel(s.dir, v.ReadyPath)
	var verifyErr error
	if pathErr == nil {
		verifyErr = VerifyFile(ctx, v.ReadyPath, *v.Artifact)
	}
	if pathErr == nil && verifyErr == nil {
		return v, nil
	}

	if pathErr != nil {
		slog.Warn("selfupdate: ready artifact is not inside the cache, dropping the record and leaving the file", "path", v.ReadyPath, "error", pathErr)
	} else if rerr := removeCached(s.dir, v.ReadyPath); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		slog.Warn("selfupdate: remove invalid ready artifact", "path", v.ReadyPath, "verify", verifyErr, "error", rerr)
	}
	v.Artifact = nil
	v.ReadyPath = ""
	if serr := s.store.Save(v); serr != nil {
		return v, fmt.Errorf("selfupdate: persist cleared ready state: %w", serr)
	}
	return v, nil
}

// takeOutcome picks up what the update worker left behind. The install runs
// with no UI on screen, so this record is the only way a failed update reaches
// the user instead of looking like a launcher that restarted for no reason.
func (s *Service) takeOutcome() error {
	path, err := OutcomePath(s.dir)
	if err != nil {
		return err
	}
	o, readErr := readOutcome(path)
	switch {
	case errors.Is(readErr, fs.ErrNotExist):
		return nil
	case readErr != nil:
		o = Outcome{OK: false, Error: readErr.Error(), FinishedAt: time.Now()}
	case time.Since(o.FinishedAt) > outcomeMaxAge:
		o = Outcome{}
	}

	s.mu.Lock()
	s.outcome = o
	s.mu.Unlock()

	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// Already read and kept in memory: a scanner holding the record open is
		// no reason to refuse to start. At worst it is reported once more, and
		// outcomeMaxAge ends that.
		slog.Warn("selfupdate: remove update outcome", "path", path, "error", err)
	}
	return nil
}

// dropStaleWorker removes the copy of the launcher the worker ran from. The
// copy is the process that relaunched us and may still be exiting, and Windows
// keeps a running image locked, so a failure here is expected and retried on
// the next start rather than blocking it.
func (s *Service) dropStaleWorker() error {
	dir, err := WorkerDir(s.dir)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		slog.Warn("remove selfupdate worker copy", "dir", dir, "error", err)
	}
	return nil
}

func (s *Service) recoverPortable() error {
	exe, err := portableExecutable()
	if err != nil {
		return fmt.Errorf("selfupdate: resolve executable: %w", err)
	}
	return recoverPortableSwap(exe)
}

// recoverRollback finishes what a swap, an update or a rollback that died left
// behind. A swap is one rename, so all it can leave is a temp file beside the
// launcher; an interrupted rollback or snapshot promotion is settled by
// RecoverInterrupted (main runs it before any service loads its state, this
// repeats it, which costs nothing when there is nothing to do); a rollback
// that got as far as the swap but not as far as dropping its snapshot leaves a
// record for the version that is running now, which would offer to "go back"
// to itself. None of it blocks the start: all of it is retried on the next one.
func (s *Service) recoverRollback() {
	if s.successorPending() {
		return // the old launcher is still settling the snapshot; finishHandoff repeats this
	}
	if exe, err := currentExecutable(); err != nil {
		slog.Warn("selfupdate: resolve executable for swap recovery", "error", err)
	} else {
		recoverSwap(exe)
	}
	if err := RecoverInterrupted(s.dir, s.currentVersion); err != nil {
		slog.Warn("selfupdate: settle an interrupted update", "error", err)
	}
	rec, err := loadPrevious(s.dir)
	if err != nil {
		if !errors.Is(err, ErrNoPrevious) {
			slog.Warn("selfupdate: rollback snapshot is unusable", "error", err)
		}
		return
	}
	if sameVersion(rec.Version, s.currentVersion) {
		if err := dropPrevious(s.dir); err != nil {
			slog.Warn("selfupdate: remove the rollback snapshot of the running version", "error", err)
		}
	}
}

func (s *Service) skipped() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skippedVersion
}

func (s *Service) staleForCurrent(v stored) (bool, error) {
	if v.AvailableVersion == "" {
		return false, nil
	}
	newer, err := IsNewer(v.AvailableVersion, s.currentVersion)
	if err != nil {
		return false, fmt.Errorf("selfupdate: compare stored version %q: %w", v.AvailableVersion, err)
	}
	return !newer, nil
}

// stageWorker names the copy after this process so a leftover copy from an
// earlier attempt, which Windows may still hold open, cannot block a new one.
func (s *Service) stageWorker(exe string) (string, error) {
	return stageWorkerCopy(s.dir, exe)
}

func stageWorkerCopy(configDir, exe string) (string, error) {
	dir, err := WorkerDir(configDir)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("typhon-update-%d.exe", os.Getpid()))
	if err := copyExecutable(exe, path); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Service) GetOutcome() Outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outcome
}

// Removal goes through an os.Root scoped to the cache directory: absolute
// paths handed to os.Remove race with anything swapping a directory entry
// between the walk's stat and the removal (gosec G122).
func (s *Service) cleanupCache(ctx context.Context, keepVersion string) error {
	cacheDir, err := CacheDir(s.dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(cacheDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			slog.Warn("close selfupdate cache root", "error", cerr)
		}
	}()

	// One entry another process holds open must not stop the sweep of the
	// rest: failures are collected and reported together.
	var failed []error
	remove := func(relPath string, rm func(string) error) {
		if err := rm(relPath); err != nil {
			failed = append(failed, fmt.Errorf("remove %s: %w", relPath, err))
		}
	}
	walkErr := fs.WalkDir(root.FS(), ".", func(relPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if relPath == "." {
			return nil
		}
		depth := strings.Count(relPath, "/") + 1
		switch {
		case depth == 1 && d.IsDir():
			// dropStaleWorker owns the worker directory: it holds a running
			// image right after a restart, and a failed removal there must not
			// abort the cache sweep.
			if d.Name() == workerDirName {
				return fs.SkipDir
			}
			if d.Name() == previousDirName || d.Name() == stagingDirName || d.Name() == handoffDirName {
				return fs.SkipDir
			}
			if keepVersion != "" && d.Name() == keepVersion {
				return nil
			}
			remove(relPath, root.RemoveAll)
			return fs.SkipDir
		case depth == 1:
			if d.Name() == "state.json" || d.Name() == outcomeName || d.Name() == notesName || d.Name() == previousRecordName || d.Name() == stagingRecordName || d.Name() == snapshotFailedName || d.Name() == startupMarkerName || d.Name() == handoffJournalName {
				return nil
			}
			remove(relPath, root.Remove)
		case depth == 2 && !d.IsDir() && strings.HasPrefix(d.Name(), "."):
			remove(relPath, root.Remove)
		}
		return nil
	})
	return errors.Join(append(failed, walkErr)...)
}

// nextCheckDelay is the pause before the next quiet check after failures
// consecutive failed ones: the regular interval after a success, exponential
// backoff from checkRetryBase capped at that interval otherwise.
func nextCheckDelay(failures int) time.Duration {
	if failures <= 0 {
		return checkInterval
	}
	delay := checkRetryBase
	for i := 1; i < failures && delay < checkInterval; i++ {
		delay *= 2
	}
	if delay > checkInterval {
		return checkInterval
	}
	return delay
}

func (s *Service) periodicCheck() {
	defer s.wg.Done()
	if !handoffgate.Wait(s.ctx) {
		return
	}
	failures := 0
	for {
		if s.checkQuiet() {
			failures = 0
		} else {
			failures++
		}
		onQuietCheckDone()
		timer := time.NewTimer(nextCheckDelay(failures))
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// checkQuiet runs one background check and reports whether it got an
// answer. A cancelled check counts as no answer too: the user preempted it
// with a download or a dismiss, and the schedule simply asks again.
func (s *Service) checkQuiet() bool {
	if _, err := s.runCheck(s.ctx, false); err != nil {
		slog.Debug("periodic selfupdate check", "error", err)
		return false
	}
	return true
}

func (s *Service) GetStatus() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) commitStatus(status Status) {
	s.mu.Lock()
	s.status = status
	s.mu.Unlock()
	emit(EventStatus, status)
}

func (s *Service) setError(code string, cause error) Status {
	status := errorStatus(s.GetStatus(), code, cause)
	s.commitStatus(status)
	return status
}

// currentVersion stays put until the update is actually applied, so a
// periodic check keeps reporting the ready version as "newer": the ready
// artifact and path must survive it, or state.json loses them and the
// downloaded installer gets deleted by the next cleanupCache.
func (s *Service) buildCheckStatus(current Status, readyPath string, readyArtifact *Artifact, m Manifest, art Artifact, artErr error, newer bool, newerErr error) (Status, stored, error) {
	switch {
	case artErr != nil:
		return errorStatus(current, "artifact", artErr), stored{}, artErr
	case newerErr != nil:
		return errorStatus(current, "version", newerErr), stored{}, newerErr
	}

	if newer && current.State == StateReady && current.AvailableVersion == m.Version &&
		readyMatches(readyArtifact, art) {
		st := stored{
			AvailableVersion: m.Version,
			Notes:            m.Notes,
			PublishedAt:      m.PublishedAt,
			CheckedAt:        time.Now(),
			Artifact:         readyArtifact,
			ReadyPath:        readyPath,
		}
		status := Status{
			State:            StateReady,
			CurrentVersion:   s.currentVersion,
			AvailableVersion: st.AvailableVersion,
			Notes:            st.Notes,
			PublishedAt:      st.PublishedAt,
			CheckedAt:        st.CheckedAt,
			TotalBytes:       art.Size,
			DownloadedBytes:  art.Size,
		}
		if readyArtifact.Kind == KindExe {
			status.TotalBytes, status.DownloadedBytes, status.Delta = current.TotalBytes, current.DownloadedBytes, current.Delta
		}
		return status, st, nil
	}

	// A version that is not newer is not an update: recording it makes the
	// next start derive StateAvailable for the build already running.
	st := stored{CheckedAt: time.Now()}
	state := StateIdle
	if newer {
		st.AvailableVersion = m.Version
		st.Notes = m.Notes
		st.PublishedAt = m.PublishedAt
		state = StateAvailable
	}
	status := Status{
		State:            state,
		CurrentVersion:   s.currentVersion,
		AvailableVersion: st.AvailableVersion,
		Notes:            st.Notes,
		PublishedAt:      st.PublishedAt,
		CheckedAt:        st.CheckedAt,
	}
	return status, st, nil
}

// checkCall is one manifest check in flight. Every caller that arrives
// while it runs joins it instead of starting a second request, and a user
// action that needs the service cancels it rather than waiting it out.
type checkCall struct {
	done   chan struct{}
	cancel context.CancelFunc
	loud   bool
	status Status
	err    error
}

func clearError(status Status) Status {
	status.Error = ""
	status.ErrorCode = ""
	return status
}

func (s *Service) CheckForUpdate(ctx context.Context) (Status, error) {
	return s.runCheck(ctx, true)
}

// runCheck serialises manifest checks. The periodic check is quiet: nobody
// asked for it, so a blocked network must not paint the banner red and hide
// an update that is already downloaded. A loud caller joining a quiet check
// turns it loud, since that caller is now waiting for the answer.
func (s *Service) runCheck(ctx context.Context, loud bool) (Status, error) {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return Status{}, ErrBusy
	}
	if call := s.check; call != nil {
		if loud {
			call.loud = true
		}
		s.mu.Unlock()
		onCheckJoined()
		select {
		case <-call.done:
			return call.status, call.err
		case <-ctx.Done():
			return s.GetStatus(), ctx.Err()
		}
	}
	checkCtx, cancel := context.WithCancel(ctx)
	call := &checkCall{done: make(chan struct{}), cancel: cancel, loud: loud}
	s.check = call
	s.mu.Unlock()

	status, err := s.doCheck(checkCtx, call)
	cancel()

	s.mu.Lock()
	call.status, call.err = status, err
	s.check = nil
	s.mu.Unlock()
	close(call.done)
	return status, err
}

// acquire claims the service for a download, apply or dismiss. A manifest
// check still in flight is cancelled and waited out: it only reads, and the
// user's click matters more than a request that may be hanging on a blocked
// network for the next half minute.
func (s *Service) acquire() error {
	for {
		s.mu.Lock()
		if s.busy {
			s.mu.Unlock()
			return ErrBusy
		}
		call := s.check
		if call == nil {
			s.busy = true
			s.mu.Unlock()
			return nil
		}
		s.mu.Unlock()
		call.cancel()
		<-call.done
	}
}

func (s *Service) release() {
	s.mu.Lock()
	s.busy = false
	s.mu.Unlock()
}

func (s *Service) doCheck(ctx context.Context, call *checkCall) (Status, error) {
	// A cancelled check was preempted by the user or by shutdown: nobody is
	// waiting for a failure, and a quiet failure belongs in the log only.
	fail := func(code string, err error) (Status, error) {
		if ctx.Err() != nil {
			return s.GetStatus(), err
		}
		s.mu.Lock()
		loud := call.loud
		s.mu.Unlock()
		if !loud {
			return s.GetStatus(), err
		}
		return s.setError(code, err), err
	}

	s.mu.Lock()
	access := s.beta
	s.mu.Unlock()
	m, channel, err := s.client.fetchManifest(ctx, access)
	if err != nil {
		return fail("manifest", err)
	}

	var art Artifact
	var artErr error
	if s.portable {
		art, artErr = m.PortableArtifactFor(runtime.GOOS, runtime.GOARCH)
	} else {
		art, artErr = m.ArtifactFor(runtime.GOOS, runtime.GOARCH)
	}
	var newer bool
	var newerErr error
	if artErr == nil {
		newer, newerErr = IsNewer(m.Version, s.currentVersion)
	}

	s.mu.Lock()
	current := s.status
	readyPath := s.readyPath
	readyArtifact := s.readyArtifact
	skipped := s.skippedVersion
	s.mu.Unlock()

	if artErr == nil && newerErr == nil && newer && skipped != "" {
		newer, newerErr = IsNewer(m.Version, skipped)
	}

	status, newStored, buildErr := s.buildCheckStatus(current, readyPath, readyArtifact, m, art, artErr, newer, newerErr)
	if buildErr != nil {
		return fail(status.ErrorCode, buildErr)
	}
	status.Channel = channel

	var offer *Artifact
	if artErr == nil && newerErr == nil && !newer && version.IsPrerelease(version.Parse(s.currentVersion)) &&
		!version.IsPrerelease(version.Parse(m.Version)) {
		older, cmpErr := IsNewer(s.currentVersion, m.Version)
		if cmpErr != nil {
			return fail("version", cmpErr)
		}
		if older {
			offered := art
			offered.Deltas = nil
			offer = &offered
			status.StableOffer = m.Version
		}
	}
	newStored.SkippedVersion = skipped

	if err := s.store.Save(newStored); err != nil {
		return Status{}, err
	}

	s.mu.Lock()
	s.status = status
	s.offerArtifact = offer
	s.offerVersion = status.StableOffer
	if newer {
		s.pendingArtifact = &art
		s.pendingVersion = m.Version
	} else {
		s.pendingArtifact = nil
		s.pendingVersion = ""
	}
	if newStored.Artifact == nil && (s.readyPath != "" || s.readyArtifact != nil) {
		// This check did not confirm the previously ready artifact (different
		// version, different bytes, or no update at all anymore): the freshly
		// saved stored record no longer carries it, so the in-memory pointers
		// must not keep pointing at it either.
		s.readyPath = ""
		s.readyArtifact = nil
	}
	s.mu.Unlock()
	emit(EventStatus, status)

	if err := s.storeReleaseNotes(m.Releases); err != nil {
		return status, err
	}
	return status, nil
}

func (s *Service) DownloadUpdate(ctx context.Context) (Status, error) {
	if err := s.acquire(); err != nil {
		return Status{}, err
	}
	defer s.release()
	return s.downloadPending(ctx)
}

// InstallStable is the explicit way off a beta, and only the user's click
// starts it. When the saved rollback snapshot is exactly the offered stable
// build, the rollback restores it together with the data it ran on. Otherwise
// the offered release is downloaded, verified like any update and installed
// over the beta, and the beta is not saved as a snapshot.
func (s *Service) InstallStable(ctx context.Context, language string) (Status, error) {
	if err := s.acquire(); err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	offer, offered := s.offerArtifact, s.offerVersion
	s.mu.Unlock()
	if offer == nil {
		s.release()
		return s.GetStatus(), ErrNoStableOffer
	}
	// Asked before the download: applyReady would refuse only after the whole
	// release came down, and backToOffer would then show it as a failed install.
	if err := s.askHandoffBlocker(); err != nil {
		s.release()
		return s.GetStatus(), err
	}

	if rec, err := checkRollback(s.dir, s.currentVersion); err == nil &&
		!version.IsPrerelease(version.Parse(rec.Version)) && sameVersion(rec.Version, offered) {
		if err := s.startRollback(language); err != nil {
			return s.GetStatus(), err
		}
		return s.GetStatus(), nil
	}

	s.mu.Lock()
	art := *offer
	s.pendingArtifact = &art
	s.pendingVersion = offered
	s.readyPath = ""
	s.readyArtifact = nil
	s.status = clearError(s.status)
	s.status.State = StateAvailable
	s.status.AvailableVersion = offered
	s.status.Notes = ""
	s.status.PublishedAt = time.Time{}
	s.mu.Unlock()

	status, err := s.downloadPending(ctx)
	if err == nil {
		err = s.applyReady(language, true)
	}
	if err != nil {
		return s.backToOffer(err), err
	}
	return status, nil
}

// backToOffer undoes the staging InstallStable did, so a failed attempt leaves
// the status where the check put it: a stable build on offer, nothing pending
// that the ordinary update button could take.
func (s *Service) backToOffer(cause error) Status {
	s.mu.Lock()
	s.busy = false
	s.pendingArtifact = nil
	s.pendingVersion = ""
	s.readyPath = ""
	s.readyArtifact = nil
	s.status.State = StateIdle
	s.status.AvailableVersion = ""
	s.status.Notes = ""
	s.status.PublishedAt = time.Time{}
	s.status.TotalBytes, s.status.DownloadedBytes, s.status.Delta = 0, 0, false
	if s.status.Error == "" && !errors.Is(cause, context.Canceled) && !errors.Is(cause, ErrWorkRunning) {
		s.status = errorStatus(s.status, "install", cause)
	}
	status := s.status
	s.mu.Unlock()
	emit(EventStatus, status)
	return status
}

func (s *Service) downloadPending(ctx context.Context) (Status, error) {
	s.mu.Lock()
	if s.status.State == StateReady {
		// The installer is already on disk: whatever went wrong before this
		// click is over, and an error left in the status would keep the UI on
		// the failure banner with no way to install.
		status := clearError(s.status)
		changed := status != s.status
		s.status = status
		s.mu.Unlock()
		if changed {
			emit(EventStatus, status)
		}
		return status, nil
	}
	if s.pendingArtifact == nil {
		status := errorStatus(s.status, "not-checked", errNoUpdateChecked)
		s.status = status
		s.mu.Unlock()
		emit(EventStatus, status)
		return status, errNoUpdateChecked
	}
	art := *s.pendingArtifact
	version := s.pendingVersion
	base := clearError(s.status)
	base.State = StateAvailable
	base.TotalBytes = 0
	base.DownloadedBytes = 0
	downloading := base
	downloading.State = StateDownloading
	downloading.TotalBytes = art.Size
	s.status = downloading
	dlCtx, cancel := context.WithCancel(ctx)
	s.downloadCancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.downloadCancel = nil
		s.mu.Unlock()
	}()

	plan, planErr := planDelta(dlCtx, art, s.currentVersion)
	switch {
	case planErr == nil:
		downloading.TotalBytes = plan.delta.Size
		downloading.Delta = true
		s.mu.Lock()
		s.status = downloading
		s.mu.Unlock()
	case errors.Is(planErr, errNoDelta):
		slog.Debug("selfupdate: downloading the full file", "reason", planErr)
	case dlCtx.Err() == nil:
		slog.Info("selfupdate: downloading the full file instead of a patch", "reason", planErr)
	}
	emit(EventStatus, downloading)

	failed := func(err error) (Status, error) {
		// Cancelled by the user, by shutdown or by the caller going away:
		// not a failure anyone needs to see.
		if dlCtx.Err() != nil {
			s.commitStatus(base)
			return base, err
		}
		status := errorStatus(base, "download", err)
		s.commitStatus(status)
		return status, err
	}

	destDir, err := VersionDir(s.dir, version)
	if err == nil {
		err = os.MkdirAll(destDir, cacheDirMode)
	}
	if err != nil {
		return failed(err)
	}

	progressFor := func(total int64) func(int64) {
		return func(downloaded int64) {
			emit(EventProgress, Progress{Version: version, TotalBytes: total, DownloadedBytes: downloaded})
		}
	}

	readyArt := art
	readyArt.Deltas = nil
	path, fetched, viaDelta := "", art.Size, false
	if planErr == nil {
		exePath, exeArt, derr := s.client.downloadViaDelta(dlCtx, plan, art, destDir, progressFor(plan.delta.Size))
		switch {
		case derr == nil:
			path, readyArt, fetched, viaDelta = exePath, exeArt, plan.delta.Size, true
		case dlCtx.Err() != nil:
			return failed(derr)
		default:
			slog.Warn("selfupdate: the patch did not work out, downloading the full file", "from", plan.delta.From, "error", derr)
			downloading.TotalBytes, downloading.DownloadedBytes, downloading.Delta = art.Size, 0, false
			s.mu.Lock()
			s.status = downloading
			s.mu.Unlock()
			emit(EventStatus, downloading)
		}
	}
	plan.base = nil
	if !viaDelta {
		path, err = s.client.Download(dlCtx, art, destDir, progressFor(art.Size))
		if err != nil {
			return failed(err)
		}
	}

	newStored := stored{
		AvailableVersion: base.AvailableVersion,
		Notes:            base.Notes,
		PublishedAt:      base.PublishedAt,
		CheckedAt:        base.CheckedAt,
		Artifact:         &readyArt,
		ReadyPath:        path,
		SkippedVersion:   s.skipped(),
	}
	if err := s.store.Save(newStored); err != nil {
		return failed(err)
	}

	ready := base
	ready.State = StateReady
	ready.TotalBytes = fetched
	ready.DownloadedBytes = fetched
	ready.Delta = viaDelta
	s.mu.Lock()
	s.status = ready
	s.readyPath = path
	s.readyArtifact = &readyArt
	s.mu.Unlock()
	emit(EventStatus, ready)
	return ready, nil
}

func (s *Service) CancelDownload() error {
	s.mu.Lock()
	cancel := s.downloadCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *Service) ApplyUpdate(language string) error {
	if err := s.acquire(); err != nil {
		return err
	}
	return s.applyReady(language, false)
}

// applyReady is ApplyUpdate for a caller that already holds the service.
func (s *Service) applyReady(language string, downgrade bool) error {
	s.mu.Lock()
	if s.status.State != StateReady {
		s.busy = false
		s.mu.Unlock()
		return ErrNotReady
	}
	blocked := s.handoffBlocker
	s.mu.Unlock()
	if err := refuseWhileWorkRuns(blocked); err != nil {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
		return err
	}
	// The worker snapshots whatever sits at the launcher's name as this
	// version; with a hand-over unsettled that may be another build.
	if err := s.refuseUnsettledHandoff(); err != nil {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	if s.status.State != StateReady {
		s.busy = false
		s.mu.Unlock()
		return ErrNotReady
	}
	readyPath := s.readyPath
	readyArtifact := s.readyArtifact
	version := s.status.AvailableVersion
	s.status = clearError(s.status)
	s.status.State = StateApplying
	applying := s.status
	s.mu.Unlock()
	emit(EventStatus, applying)

	rollback := func(cause error) error {
		s.mu.Lock()
		s.busy = false
		s.status.State = StateReady
		status := s.status
		s.mu.Unlock()
		emit(EventStatus, status)
		return cause
	}

	// A portable launcher must never run an installer and an installed one must
	// never unpack a zip over itself: the record has to match the mode.
	isExe := readyArtifact != nil && readyArtifact.Kind == KindExe
	if !isExe && s.portable != (readyArtifact != nil && readyArtifact.Kind == KindPortable) {
		return rollback(ErrNotReady)
	}

	exe, err := os.Executable()
	if err != nil {
		return rollback(err)
	}

	// The installer has to land on the installation this launcher runs from.
	// Left to itself a silent NSIS run uses the directory compiled into it, so
	// anyone who installed elsewhere would get a second copy while the running
	// one stayed on the old build.
	installDir := filepath.Dir(exe)
	if err := validateInstallDir(installDir); err != nil {
		return rollback(err)
	}

	// The worker must not run from the binary the installer replaces: Windows
	// keeps a running image locked, NSIS then skips the file, still exits 0,
	// and the launcher comes back on the version it started from.
	workerPath, err := s.stageWorker(exe)
	if err != nil {
		return rollback(err)
	}

	spec := updateSpec{
		Language:      language,
		InstallerPath: readyPath,
		InstallDir:    installDir,
		ParentPID:     os.Getpid(),
		RelaunchPath:  exe,
		Version:       version,
		FromVersion:   s.currentVersion,
		Portable:      s.portable,
		Downgrade:     downgrade,
	}
	if isExe {
		spec.Kind = specKindExe
	}

	specPath, err := SpecPath(s.dir)
	if err != nil {
		return rollback(err)
	}
	if err := writeUpdateSpec(specPath, spec); err != nil {
		return rollback(err)
	}

	if err := startWorker(workerPath, specPath); err != nil {
		return rollback(err)
	}

	s.watchRestart()
	if a := application.Get(); a != nil {
		a.Quit()
	}
	return nil
}

// watchRestart is the launcher's end of the worker's parentExitTimeout. After
// a successful ApplyUpdate the process is meant to be gone; if it is still
// here once the worker has given up on it (and will not relaunch), the status
// would stay applying with the service busy for good.
func (s *Service) watchRestart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wg.Add(1)
	s.restart = time.AfterFunc(parentExitTimeout+restartGrace, func() {
		defer s.wg.Done()
		s.restartMissed()
	})
}

func (s *Service) restartMissed() {
	s.mu.Lock()
	s.restart = nil
	if s.rollbackPending {
		s.rollbackPending = false
		s.busy = false
		status := errorStatus(s.status, "rollback", errParentStillRunning)
		s.status = status
		hook := s.onRestartMissed
		s.mu.Unlock()
		emit(EventStatus, status)
		if hook != nil {
			hook()
		}
		return
	}
	if s.status.State != StateApplying {
		s.mu.Unlock()
		return
	}
	s.busy = false
	status := errorStatus(s.status, "apply", errParentStillRunning)
	status.State = StateReady
	s.status = status
	hook := s.onRestartMissed
	s.mu.Unlock()
	emit(EventStatus, status)
	if hook != nil {
		hook()
	}
}

func (s *Service) DismissUpdate() error {
	if err := s.acquire(); err != nil {
		return err
	}
	defer s.release()

	s.mu.Lock()
	readyPath := s.readyPath
	if readyPath == "" {
		s.mu.Unlock()
		return ErrNotReady
	}
	current := s.status
	s.mu.Unlock()

	newStored := stored{
		AvailableVersion: current.AvailableVersion,
		Notes:            current.Notes,
		PublishedAt:      current.PublishedAt,
		CheckedAt:        current.CheckedAt,
		SkippedVersion:   s.skipped(),
	}
	if err := s.store.Save(newStored); err != nil {
		return err
	}

	s.mu.Lock()
	s.status = clearError(s.status)
	s.status.TotalBytes = 0
	s.status.DownloadedBytes = 0
	if current.AvailableVersion != "" {
		s.status.State = StateAvailable
	} else {
		s.status.State = StateIdle
	}
	s.readyPath = ""
	s.readyArtifact = nil
	status := s.status
	s.mu.Unlock()
	emit(EventStatus, status)

	err := removeCached(s.dir, readyPath)
	switch {
	case err == nil, errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.Is(err, errNotCached):
		slog.Warn("selfupdate: dismissed ready path is not inside the cache, leaving the file", "path", readyPath)
		return nil
	}
	return err
}

// storeReleaseNotes runs after the status is committed on purpose: a
// changelog that cannot be written must not turn a working update check into
// a failed one, but the caller still hears about it.
func (s *Service) storeReleaseNotes(incoming []ReleaseNote) error {
	s.mu.Lock()
	current := s.notesState
	currentVersion := s.currentVersion
	s.mu.Unlock()

	merged, err := mergeReleaseNotes(current.Releases, incoming)
	if err != nil {
		return fmt.Errorf("selfupdate: merge release notes: %w", err)
	}
	next := notesState{Releases: merged, LastSeenVersion: current.LastSeenVersion}
	// The first successful check is where "everything up to this build has
	// been seen" becomes true. Without it a fresh install has nothing to
	// compare against and the first update would show no changelog at all.
	if next.LastSeenVersion == "" && !version.IsPrerelease(version.Parse(currentVersion)) {
		next.LastSeenVersion = currentVersion
	}
	if reflect.DeepEqual(current, next) {
		return nil
	}
	if err := s.notes.Save(next); err != nil {
		return err
	}

	s.mu.Lock()
	s.notesState = next
	s.mu.Unlock()
	s.emitReleaseNotes()
	return nil
}

func (s *Service) releaseNotesView() (ReleaseNotes, error) {
	s.mu.Lock()
	notes := s.notesState
	currentVersion := s.currentVersion
	s.mu.Unlock()

	unseen, err := unseenReleaseNotes(notes.Releases, notes.LastSeenVersion, currentVersion)
	if err != nil {
		return ReleaseNotes{}, fmt.Errorf("selfupdate: select unseen release notes: %w", err)
	}
	// Both RPC responses and events must encode empty lists as [], not null.
	if unseen == nil {
		unseen = []ReleaseNote{}
	}
	history := notes.Releases
	if history == nil {
		history = []ReleaseNote{}
	}
	return ReleaseNotes{
		CurrentVersion: currentVersion,
		Unseen:         unseen,
		History:        history,
	}, nil
}

func (s *Service) emitReleaseNotes() {
	view, err := s.releaseNotesView()
	if err != nil {
		slog.Warn("selfupdate: release notes event", "error", err)
		return
	}
	emit(EventReleaseNotes, view)
}

func (s *Service) GetReleaseNotes() (ReleaseNotes, error) {
	return s.releaseNotesView()
}

func (s *Service) AcknowledgeReleaseNotes() error {
	// notes.json outlives a beta and is read by the stable launcher, which
	// cannot parse a beta's version; the beta has no changelog entries to mark.
	if version.IsPrerelease(version.Parse(s.currentVersion)) {
		return nil
	}
	s.mu.Lock()
	current := s.notesState
	next := current
	next.LastSeenVersion = s.currentVersion
	s.mu.Unlock()

	if next.LastSeenVersion == current.LastSeenVersion {
		return nil
	}
	if err := s.notes.Save(next); err != nil {
		return err
	}

	s.mu.Lock()
	s.notesState = next
	s.mu.Unlock()
	s.emitReleaseNotes()
	return nil
}
