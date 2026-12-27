package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/download"
	"typhon/internal/library"
	"typhon/internal/uierr"
)

// An update of a game being moved would read the folder the move deletes and
// register its version over it: it is refused before anything is downloaded,
// with the code the update card words, and the job slot is free again.
func TestStartUpdateRefusesAGameBeingMoved(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	h.library.moving = map[string]bool{"local-1": true}

	err := h.service.StartUpdate("local-1")

	if !errors.Is(err, errBusy) || !errors.Is(err, library.ErrGameRelocating) || uierr.Code(err) != "updates.game_moving" {
		t.Fatalf("StartUpdate during a move = %v, want updates.game_moving with the move as its cause", err)
	}
	if len(h.downloads.requests) != 0 {
		t.Fatalf("downloads started: %+v", h.downloads.requests)
	}
	if u, _ := h.service.snapshot("local-1"); u.State == StateUpdating || h.service.Busy("local-1") {
		t.Fatalf("update = %+v, busy = %v; want nothing started", u, h.service.Busy("local-1"))
	}
	if left := h.library.holdsLeft(); left != 0 {
		t.Fatalf("%d library holds left", left)
	}
}

// A repair writes the game's folder in place, as an update does.
func TestRepairRefusesAGameBeingMoved(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatal(err)
	}
	h.awaitJob(t, "local-1")
	h.library.moving = map[string]bool{"local-1": true}

	err := h.service.RepairGame("local-1")

	if !errors.Is(err, errBusy) || !errors.Is(err, library.ErrGameRelocating) || uierr.Code(err) != "updates.game_moving" {
		t.Fatalf("RepairGame during a move = %v, want updates.game_moving with the move as its cause", err)
	}
	if h.service.Busy("local-1") || len(h.downloads.requests) != 0 {
		t.Fatalf("repair started: busy = %v, downloads %+v", h.service.Busy("local-1"), h.downloads.requests)
	}
}

// launchesBeforeTheHold starts the game after the updates service asked
// whether it runs and before the library is asked for the hold: the launch the
// two separate checks used to let through.
type launchesBeforeTheHold struct {
	*fakeLibrary
	asked int
	// skip is the number of holds granted before the launches start.
	skip int
}

func (l *launchesBeforeTheHold) BeginUpdate(id string) (func(), error) {
	l.mu.Lock()
	l.asked++
	if l.asked > l.skip {
		l.running = append(l.running, id)
	}
	l.mu.Unlock()
	return l.fakeLibrary.BeginUpdate(id)
}

// A launch that lands between the job's own "is it running" and the hold is
// refused by the hold with the words of the job's own check, and the refused
// job leaves no hold, no journal and no download behind. A check only reads
// and asks for no hold.
func TestUpdateAndRepairRefuseAGameLaunchedBeforeTheHold(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, h *harness)
		start func(h *harness) error
	}{
		{"update", func(t *testing.T, h *harness) { h.plan(t) }, func(h *harness) error { return h.service.StartUpdate("local-1") }},
		{"repair", func(t *testing.T, h *harness) {
			h.withTorrent(damagedTorrentReport())
			if err := h.service.VerifyGame("local-1"); err != nil {
				t.Fatal(err)
			}
			h.awaitJob(t, "local-1")
		}, func(h *harness) error { return h.service.RepairGame("local-1") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			launcher := &launchesBeforeTheHold{fakeLibrary: h.library}
			h.service.library = launcher
			tc.setup(t, h)
			if launcher.asked != 0 {
				t.Fatalf("a check asked the library for %d hold(s)", launcher.asked)
			}

			err := tc.start(h)

			if launcher.asked != 1 {
				t.Fatalf("library asked for %d hold(s), want the job's one", launcher.asked)
			}
			if !errors.Is(err, errGameRunning) || uierr.Code(err) != "updates.game_running" {
				t.Fatalf("%s of a game launched before the hold = %v, want updates.game_running", tc.name, err)
			}
			if left := h.library.holdsLeft(); left != 0 {
				t.Fatalf("%d library holds left", left)
			}
			noJournal(t, h)
			if len(h.downloads.requests) != 0 {
				t.Fatalf("downloads started: %+v", h.downloads.requests)
			}
			if h.service.Busy("local-1") {
				t.Fatal("the refused job left the game busy")
			}
		})
	}
}

type registrationWatcher struct {
	*fakeLibrary
	heldAtRegistration int
}

func (w *registrationWatcher) ApplyInstalledUpdate(ctx context.Context, u library.InstalledUpdate) (library.Game, error) {
	w.heldAtRegistration = w.holdsLeft()
	return w.fakeLibrary.ApplyInstalledUpdate(ctx, u)
}

// The hold lasts the whole job: the version is registered under it, and it is
// let go when the job ends, whether it succeeded or failed.
func TestUpdateHoldsItsGameUntilTheJobEnds(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	watcher := &registrationWatcher{fakeLibrary: h.library}
	h.service.library = watcher

	h.downloads.mu.Lock()
	h.downloads.failTask = true
	h.downloads.mu.Unlock()
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateFailed)
	if left := h.library.holdsLeft(); left != 0 {
		t.Fatalf("%d library holds left after a failed update", left)
	}

	h.downloads.mu.Lock()
	h.downloads.failTask = false
	h.downloads.tasks = map[string]*download.Download{}
	h.downloads.mu.Unlock()
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)
	if watcher.heldAtRegistration != 1 {
		t.Fatalf("library holds at the registration = %d, want the update's own", watcher.heldAtRegistration)
	}
	if left := h.library.holdsLeft(); left != 0 {
		t.Fatalf("%d library holds left after the update", left)
	}
}

// The same on the real library: a move's hold refuses the update, and an
// update that ended (here refused by its plan) leaves the game free to move.
func TestUpdateAndMoveExcludeEachOtherOnTheRealLibrary(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "Game")
	mkTree(t, current, "v1")
	lib, err := library.NewServiceAt(filepath.Join(root, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lib.ServiceShutdown(); err != nil {
			t.Errorf("library shutdown: %v", err)
		}
	})
	game, err := lib.RegisterInstalled(t.Context(), library.InstalledGame{
		Title: "Game", InstallDir: current,
		Executable: filepath.Join(current, "marker.txt"),
		Version:    "1",
		Provenance: library.Provenance{ReleaseID: "r1", SourceID: "s", DistributionID: "d"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := newServiceAt(filepath.Join(root, "updates"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.library = lib
	s.ctx = t.Context()
	downloads := newFakeDownloads()
	s.downloads = downloads
	s.updates[game.ID] = &Update{GameID: game.ID, Plan: &UpdatePlan{GameID: game.ID}}

	releaseMove, err := lib.BeginMove(game.ID, filepath.Join(t.TempDir(), "Game"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartUpdate(game.ID); !errors.Is(err, errBusy) || !errors.Is(err, library.ErrGameRelocating) {
		t.Fatalf("StartUpdate during the move = %v, want updates.busy", err)
	}
	releaseMove()

	if err := s.StartUpdate(game.ID); err == nil || errors.Is(err, library.ErrGameRelocating) {
		t.Fatalf("StartUpdate after the move = %v, want the plan's own refusal", err)
	}
	release, err := lib.BeginMove(game.ID, filepath.Join(t.TempDir(), "Game"))
	if err != nil {
		t.Fatalf("BeginMove after the update ended = %v", err)
	}
	release()
	if len(downloads.requests) != 0 {
		t.Fatalf("downloads started: %+v", downloads.requests)
	}
	if _, err := os.Stat(filepath.Join(current, "marker.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestDeferredMoveStopsWritersUntilRecovery(t *testing.T) {
	for _, op := range []string{"update", "repair", "rollback"} {
		t.Run(op, func(t *testing.T) {
			h := newHarness(t)
			id := "local-1"
			var start func() error
			switch op {
			case "update":
				h.plan(t)
				start = func() error { return h.service.StartUpdate(id) }
			case "repair":
				h.withTorrent(damagedTorrentReport())
				if err := h.service.VerifyGame(id); err != nil {
					t.Fatal(err)
				}
				h.awaitJob(t, id)
				start = func() error { return h.service.RepairGame(id) }
			case "rollback":
				h.plan(t)
				if err := h.service.StartUpdate(id); err != nil {
					t.Fatal(err)
				}
				h.waitState(t, StateIdle)
				start = func() error { return h.service.Rollback(t.Context(), id) }
			}
			before := len(h.downloads.requests)
			h.service.SetMoveRecoveryCheck(func(game string) bool {
				if h.library.holdsLeft() != 1 || game != id {
					t.Fatal("move journal must be checked with the game's folder held")
				}
				return true
			})
			if err := start(); uierr.Code(err) != "updates.move_pending" || !errors.Is(err, errBusy) {
				t.Fatalf("deferred move allowed %s: %v", op, err)
			}
			if h.library.holdsLeft() != 0 || h.service.Busy(id) || len(h.downloads.requests) != before {
				t.Fatal("held a game or started a download")
			}
			noJournal(t, h)
			if op == "rollback" && !h.service.HasRollback(id) {
				t.Fatal("discarded the previous version")
			}
			h.service.SetMoveRecoveryCheck(func(string) bool { return false })
			if err := start(); err != nil {
				t.Fatalf("after recovery: %v", err)
			}
			h.awaitJob(t, id)
		})
	}
}
