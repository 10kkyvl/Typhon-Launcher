package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"typhon/internal/handoffgate"
	"typhon/internal/storage"
	"typhon/internal/windowhandoff"
)

// EventHandoffDone tells the update screen that the old launcher is gone and
// this one owns the installation.
const EventHandoffDone = "launcher:handoff_done"

// Seams for tests: painting, revealing and becoming an ordinary application.
var (
	paintHandoffWindow = windowhandoff.DrawHidden
	revealWindow       = windowhandoff.Reveal
	settleWindow       = windowhandoff.Settle
)

// handoffSettleTimeout bounds the wait for held-back services to start.
const handoffSettleTimeout = 30 * time.Second

// EventHandoffWaiting tells the update screen that the old launcher is still
// shutting down handoffSlowAfter after this window was revealed.
const EventHandoffWaiting = "launcher:handoff_waiting"

// handoffSlowAfter is how long after the reveal an old launcher still
// shutting down is shown as a wait. A variable for the tests only.
var handoffSlowAfter = 10 * time.Second

var errNoHandoffWindow = errors.New("selfupdate: no window to reveal")

// SetHandoff marks this launcher as the successor in a seamless update.
//
//wails:ignore
func (s *Service) SetHandoff(spec HandoffSpec) {
	s.mu.Lock()
	s.handoffSpec = &spec
	s.mu.Unlock()
}

// HandoffInfo is polled by the update screen. In a normal launcher, and in a
// successor once it has taken over, Active is false.
func (s *Service) HandoffInfo() HandoffInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	spec := s.handoffSpec
	if spec == nil {
		return HandoffInfo{}
	}
	bg := spec.Background
	if !ValidBackground(bg) {
		bg = defaultHandoffBackground
	}
	return HandoffInfo{Active: !s.handoffFinished, PhaseStart: spec.PhaseStart, Version: spec.Version, Background: bg, Waiting: s.handoffWaiting}
}

// LaunchServices can start the successor after the old launcher has given
// up and restored its bundle. Only the matching, still-swapped update may
// reveal this window or transfer ownership, even if the parent has exited.
func (s *Service) checkWorkspaceLaunch(spec *HandoffSpec) error {
	if !spec.RequireJournal {
		return nil
	}
	j, err := loadJournal(s.dir)
	if err != nil {
		return fmt.Errorf("selfupdate: check the pending bundle update: %w", err)
	}
	if j.Method != methodBundle || j.Nonce != spec.Nonce ||
		j.ParentPID != spec.ParentPID || j.ParentStarted != spec.ParentStarted ||
		(j.Stage != stageSwapped && j.Stage != stageReady) ||
		!sameVersion(j.Version, spec.Version) || !sameVersion(j.Version, s.currentVersion) {
		return errors.New("selfupdate: the pending bundle update no longer matches this launch")
	}
	return nil
}

// PaintHiddenHandoff asks a hidden successor to paint if the webview has
// stopped delivering animation frames. It cannot reveal the window or tell
// the old launcher to exit. Only HandoffRendered may do that.
func (s *Service) PaintHiddenHandoff(ctx context.Context) bool {
	s.mu.Lock()
	spec, window := s.handoffSpec, s.handoffWindow
	if spec == nil || window == nil || s.handoffFinished || s.handoffRevealed || s.handoffPainting || ctx.Err() != nil {
		s.mu.Unlock()
		return false
	}
	s.handoffPainting = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.handoffPainting = false
		s.mu.Unlock()
	}()
	if err := s.checkWorkspaceLaunch(spec); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return paintHandoffWindow(ctx, window) && ctx.Err() == nil
}

// HandoffRendered is called once by the update screen after it has really
// painted (two frames or a WebKit draw). It shows the prepared window in
// the old one's place and only then tells the old process it may close, so a
// window that failed to appear never costs the user the old launcher.
func (s *Service) HandoffRendered() error {
	s.renderOnce.Do(func() { s.renderErr = s.reveal() })
	return s.renderErr
}

func (s *Service) reveal() error {
	s.mu.Lock()
	spec, window := s.handoffSpec, s.handoffWindow
	s.mu.Unlock()
	if spec == nil {
		return errors.New("selfupdate: this launcher was not started by a hand-off")
	}
	if window == nil {
		return errNoHandoffWindow
	}
	if err := s.checkWorkspaceLaunch(spec); err != nil {
		return err
	}
	if err := revealWindow(window, spec.Geometry.Focused); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(spec.ReadyPath), cacheDirMode); err != nil {
		return fmt.Errorf("selfupdate: create the hand-off marker dir: %w", err)
	}
	if err := storage.WriteAtomicInExistingDir(spec.ReadyPath, []byte(spec.Nonce)); err != nil {
		return fmt.Errorf("selfupdate: tell the old launcher the window is up: %w", err)
	}
	s.mu.Lock()
	s.handoffRevealed = true
	s.handoffRevealedAt = time.Now()
	s.mu.Unlock()
	s.settleIfDue()
	return nil
}

// settleIfDue makes the successor an ordinary application, once, when both its
// window is on screen and the old launcher is gone, whichever comes last.
// Before the reveal there is nothing to activate, and the launch-time
// activation policy is still being applied by the window toolkit.
func (s *Service) settleIfDue() {
	s.mu.Lock()
	due := s.handoffRevealed && s.handoffOldGone && !s.handoffSettled
	if due {
		s.handoffSettled = true
	}
	spec, window := s.handoffSpec, s.handoffWindow
	s.mu.Unlock()
	if !due || spec == nil || window == nil {
		return
	}
	if err := settleWindow(window, spec.Geometry.Focused); err != nil {
		slog.Warn("selfupdate: make the launcher an ordinary application after the hand-off", "error", err)
	}
}

// CompleteHandoff runs in the successor once its window is up or coming. It
// waits for the old process to exit, takes over the single-instance role
// through takeover, lets the held-back services start, shows its window if
// the page has not, becomes an ordinary application (settleIfDue), settles
// the journal and removes the parked old launcher.
//
//wails:ignore
func (s *Service) CompleteHandoff(ctx context.Context, takeover func() error) error {
	s.mu.Lock()
	spec := s.handoffSpec
	s.mu.Unlock()
	if spec == nil {
		return errors.New("selfupdate: this launcher was not started by a hand-off")
	}
	if err := s.checkWorkspaceLaunch(spec); err != nil {
		return err
	}
	if err := s.waitForOldLauncher(ctx, spec.ParentPID, spec.ParentStarted); err != nil {
		return err
	}
	s.mu.Lock()
	quitting := s.successorQuitting
	s.mu.Unlock()
	if quitting {
		// The player closed this launcher while it waited: it is on its way
		// out and takes nothing over; the next start settles the journal.
		// Nil, not an error: the caller would ask a quitting app to quit.
		slog.Info("selfupdate: the old launcher left after the successor was closed; the next start settles the hand-over")
		return nil
	}
	if err := s.checkWorkspaceLaunch(spec); err != nil {
		return err
	}
	if err := takeover(); err != nil {
		return fmt.Errorf("selfupdate: take over the single instance: %w", err)
	}
	s.runBeforeGateOpens(ctx)
	handoffgate.Open()
	s.mu.Lock()
	s.handoffOldGone = true
	s.handoffWaiting = false
	s.mu.Unlock()
	// Normally the window is up already: the old launcher left only after its
	// ready marker. One that died before it leaves this window hidden, and a
	// page that never reports its first frame would keep it so; nothing can
	// show through any more, so it is revealed now, once, as HandoffRendered
	// would, and settles there. A late HandoffRendered is then a no-op.
	if err := s.HandoffRendered(); err != nil {
		slog.Warn("selfupdate: show the window after the old launcher left", "error", err)
	}
	s.settleIfDue()

	s.finishHandoff(ctx)
	// The held-back services start in their own goroutines; the update screen
	// is told the launcher is ready only once they have.
	settleCtx, settleCancel := context.WithTimeout(ctx, handoffSettleTimeout)
	if err := handoffgate.Settled(settleCtx); err != nil {
		slog.Warn("selfupdate: services still starting after the hand-off", "error", err)
	}
	settleCancel()
	s.mu.Lock()
	s.handoffFinished = true
	s.mu.Unlock()
	emit(EventHandoffDone, s.HandoffInfo())
	return nil
}

// SetBeforeGateOpens gives the successor the work that must be done after the
// old launcher has exited and before any held-back start runs: the gate lets
// them all go at once, and one may save state another reads again at its own
// start (the library), or that the old launcher wrote after this one read it
// (the play log, the history). The works run in the order given; their
// context ends when this launcher shuts down.
//
//wails:ignore
func (s *Service) SetBeforeGateOpens(works ...func(context.Context) error) {
	s.mu.Lock()
	s.beforeGateOpens = append([]func(context.Context) error(nil), works...)
	s.mu.Unlock()
}

// runBeforeGateOpens runs the SetBeforeGateOpens work. A failure is logged,
// the next work still runs and the gate opens anyway: the launcher must come
// up, and each work's owner keeps its own state safe (the library refuses to
// save what it could not read).
func (s *Service) runBeforeGateOpens(ctx context.Context) {
	s.mu.Lock()
	works := s.beforeGateOpens
	s.mu.Unlock()
	for _, work := range works {
		if err := work(ctx); err != nil {
			slog.Error("selfupdate: prepare the held-back services after the hand-over", "error", err)
		}
	}
}

// waitForOldLauncher waits for the old process to exit, for as long as this
// launcher runs. The old one has hidden its window and is stopping its
// services, which flush state and may sit out network timeouts; ending it
// would cut those saves short and stop the installers in its job, and giving
// up here would quit the only window the user sees. Past parentExitTimeout
// the wait is logged; past handoffSlowAfter after the reveal the update
// screen is told (markSlow).
func (s *Service) waitForOldLauncher(ctx context.Context, pid int, started int64) error {
	ticker := time.NewTicker(parentPollInterval)
	defer ticker.Stop()
	logAt := time.Now().Add(parentExitTimeout)
	logged := false
	for {
		alive, err := oldLauncherAlive(pid, started)
		if err != nil {
			return err
		}
		if !alive {
			return nil
		}
		now := time.Now()
		if !logged && !now.Before(logAt) {
			slog.Warn("selfupdate: the old launcher is still shutting down, waiting on", "pid", pid, "after", parentExitTimeout)
			logged = true
		}
		s.markSlow(now)
		select {
		case <-ctx.Done():
			return errParentStillRunning
		case <-ticker.C:
		}
	}
}

// markSlow records, once, that the old launcher is still shutting down
// handoffSlowAfter after this window was revealed, and tells the update
// screen. Before the reveal the old window is the one on screen.
func (s *Service) markSlow(now time.Time) {
	s.mu.Lock()
	due := s.handoffRevealed && !s.handoffWaiting && !s.handoffOldGone && now.Sub(s.handoffRevealedAt) >= handoffSlowAfter
	if due {
		s.handoffWaiting = true
	}
	s.mu.Unlock()
	if due {
		slog.Info("selfupdate: the old launcher is slow to exit, the update screen says so", "after", handoffSlowAfter)
		emit(EventHandoffWaiting, nil)
	}
}

// finishHandoff settles the journal after the old process is gone. Failures
// are logged: the next start sweeps again (RecoverHandoff).
func (s *Service) finishHandoff(ctx context.Context) {
	s.settleAfterHandoff(ctx)

	oldDir := ""
	keepJournal := false
	j, err := loadJournal(s.dir)
	switch {
	case err == nil:
		j.Stage = stageDone
		if serr := saveJournal(s.dir, j); serr != nil {
			slog.Warn("selfupdate: record that the hand-off is done", "error", serr)
		}
		oldDir = filepath.Dir(j.OldPath)
	case errors.Is(err, fs.ErrNotExist):
	case errors.Is(err, errJournalUnparseable):
		if serr := setAsideJournal(s.dir, err); serr != nil {
			// Not deleted either: the next start sets it aside.
			keepJournal = true
			slog.Warn("selfupdate: set aside the hand-off journal", "error", serr)
		}
	default:
		slog.Warn("selfupdate: read the hand-off journal", "error", err)
	}
	if oldDir == "" {
		if exe, eerr := currentExecutable(); eerr == nil {
			oldDir = handoffOldDir(exe)
		}
	}
	sweepOld(oldDir)
	if err := clearReadyMarkers(s.dir); err != nil {
		slog.Warn("selfupdate: remove hand-off markers", "error", err)
	}
	if keepJournal {
		return
	}
	if err := clearJournal(s.dir); err != nil {
		slog.Warn("selfupdate: remove the hand-off journal", "error", err)
	}
}

// SetSuccessorQuit gives the service the call that quits this application,
// for QuitWaitingSuccessor.
//
//wails:ignore
func (s *Service) SetSuccessorQuit(quit func()) {
	s.mu.Lock()
	s.successorQuit = quit
	s.mu.Unlock()
}

// QuitWaitingSuccessor quits this launcher while it is the successor of a
// hand-over whose old launcher has not exited yet: the player gives up
// waiting. The old launcher and the hand-over journal are left as they are,
// for the next start to settle. In any other state it does nothing and
// returns ErrNotWaiting; a second call quits nothing more.
func (s *Service) QuitWaitingSuccessor() error {
	s.mu.Lock()
	if s.handoffSpec == nil || s.handoffOldGone {
		s.mu.Unlock()
		return ErrNotWaiting
	}
	first := !s.successorQuitting
	s.successorQuitting = true
	quit := s.successorQuit
	s.mu.Unlock()
	if !first {
		return nil
	}
	slog.Warn("selfupdate: the player closes the successor before the old launcher exited; the next start settles the hand-over")
	if quit != nil {
		quit()
	}
	return nil
}

// successorPending reports a successor whose old launcher has not exited yet.
func (s *Service) successorPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handoffSpec != nil && !s.handoffOldGone
}

// settleAfterHandoff does what a successor's startup held back: it settles an
// interrupted snapshot, drops the record of the update that was just applied
// and sweeps the cache.
func (s *Service) settleAfterHandoff(ctx context.Context) {
	s.recoverRollback()
	v, err := s.store.Load()
	if err != nil {
		slog.Warn("selfupdate: reload state after the hand-off", "error", err)
		return
	}
	if stale, serr := s.staleForCurrent(v); serr != nil {
		slog.Warn("selfupdate: compare the stored version after the hand-off", "error", serr)
		return
	} else if stale {
		v = stored{CheckedAt: v.CheckedAt, SkippedVersion: v.SkippedVersion}
		if err := s.store.Save(v); err != nil {
			slog.Warn("selfupdate: persist cleared state after the hand-off", "error", err)
			return
		}
	}
	if err := s.cleanupCache(ctx, v.AvailableVersion); err != nil {
		slog.Warn("selfupdate: clean cache after the hand-off", "error", err)
	}
}
