package relocate

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"typhon/internal/download"
	"typhon/internal/library"
	"typhon/internal/settings"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// nextStart builds the service of the next launcher start over the journal
// the given one left, as main.go does, and runs its recovery. A nil library
// is an empty one.
func nextStart(t *testing.T, journal []Job, set *settings.Service, lib *library.Service, dl *download.Manager) *Service {
	t.Helper()
	if lib == nil {
		lib = newTestLibrary(t)
	}
	dir := t.TempDir()
	if err := newStore(dir).saveJournal(journal); err != nil {
		t.Fatal(err)
	}
	next, err := NewServiceAt(dir, set, lib, dl, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	next.recoverAll(t.Context())
	return next
}

func journalOf(t *testing.T, s *Service) []Job {
	t.Helper()
	jobs, err := s.st.loadJournal()
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

// failedDownloadsJob is the journal entry a library move leaves when its
// downloads step fails at the repoint (failRepoint).
func failedDownloadsJob(id, source, target string) Job {
	return Job{
		ID: id, Scope: ScopeLibrary, Stage: StageFailed, FailedAt: StageRepoint,
		GameID: itemDownloads, Title: "Загрузки", Source: filepath.Clean(source), Target: target,
		Queue: []string{itemScreenshots, itemSettings},
		Error: "download.repoint_old_root_left: downloads moved, old folder not removed",
	}
}

// wantRetriableDownloads checks that a start whose downloads repoint failed
// again left the library move failed at that repoint, for the following start
// to retry, with the rest of its queue and both downloads folders as they were.
func wantRetriableDownloads(t *testing.T, s *Service, attempts int, folders map[string]map[string]string) {
	t.Helper()
	got := s.soleJob(t)
	if got.Stage != StageFailed || got.FailedAt != StageRepoint || got.GameID != itemDownloads || got.RecoveryAttempts != attempts {
		t.Fatalf("library move after the retry = %s/%q on %s, attempts %d; want failed at %s on %s after %d counted retries (error %q)",
			got.Stage, got.FailedAt, got.GameID, got.RecoveryAttempts, StageRepoint, itemDownloads, attempts, got.Error)
	}
	if want := []string{itemScreenshots, itemSettings}; !slices.Equal(got.Queue, want) {
		t.Fatalf("queue after the retry = %v, want %v", got.Queue, want)
	}
	for dir, want := range folders {
		if after := snapshotTree(t, dir); !reflect.DeepEqual(after, want) {
			t.Fatalf("%s changed by the retry:\nbefore %v\nafter  %v", dir, want, after)
		}
	}
}

// wantEndedUntouched checks that a start ended a stale library move for good,
// listed with the library's own reason (not the words of a game whose card
// moved on), and left the library where it is.
func wantEndedUntouched(t *testing.T, s *Service, id string, set *settings.Service, libraryPath string) {
	t.Helper()
	if got := set.GetSettings().LibraryPath; !samePathT(got, libraryPath) {
		t.Fatalf("libraryPath = %q, want %q", got, libraryPath)
	}
	i := slices.IndexFunc(s.List(), func(j Job) bool { return j.ID == id })
	if i < 0 {
		t.Fatalf("stale move %s is gone from the journal, want it ended and listed", id)
	}
	if j := s.List()[i]; j.Stage != StageFailed || j.FailedAt != "" || !strings.HasPrefix(j.Error, "typhon:relocate.library_moved_on:") {
		t.Fatalf("stale move %s = %s/%q (%q), want ended for good with relocate.library_moved_on", id, j.Stage, j.FailedAt, j.Error)
	}
}

// (b) The downloads step of a library move was refused before any of its
// data moved, and the new library already has a downloads folder. The next
// start retries the step, and the one after it again: no manifest is needed,
// since Repoint proves any copy by hash before it removes anything. A refusal
// spends no attempt.
func TestLibraryMoveDownloadsRefusedIsRetriedAtTheNextStart(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	mustMkdirFile(t, cfg.DownloadsPath, "game.part", "seeded bytes")
	parent := t.TempDir()
	root, err := set.ProposeLibraryPath(parent)
	if err != nil {
		t.Fatal(err)
	}
	newDownloads := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	if err := os.MkdirAll(newDownloads, 0o755); err != nil {
		t.Fatal(err)
	}
	refusing := &download.Manager{}
	lib := newTestLibrary(t)
	s := newTestService(t, set, lib, refusing, nil, nil)
	waitUntil(t, "the startup's recovery to end", func() bool { return !s.WorkRunning() })

	job, err := s.MoveLibrary(parent)
	if err != nil {
		t.Fatalf("MoveLibrary: %v", err)
	}
	if done := s.wait(job.ID); done.Stage != StageFailed || done.FailedAt != StageRepoint || done.GameID != itemDownloads {
		t.Fatalf("live library move = %s/%q on %s, want failed at %s on %s", done.Stage, done.FailedAt, done.GameID, StageRepoint, itemDownloads)
	}
	folders := map[string]map[string]string{
		cfg.DownloadsPath: snapshotTree(t, cfg.DownloadsPath),
		newDownloads:      snapshotTree(t, newDownloads),
	}

	next := nextStart(t, journalOf(t, s), set, lib, refusing)
	wantRetriableDownloads(t, next, 0, folders)

	following := nextStart(t, journalOf(t, next), set, lib, refusing)
	wantRetriableDownloads(t, following, 0, folders)
	if got := set.GetSettings().LibraryPath; !samePathT(got, cfg.LibraryPath) {
		t.Fatalf("libraryPath = %q, want the old library %q until the move finishes", got, cfg.LibraryPath)
	}
}

// (a) Repoint copied the downloads and verified the copy, then could not
// remove the whole old folder (a file held open): the records follow the copy
// and the old folder keeps part of the tree. The next start retries the step,
// which finishes the removal once the leftover proves to be part of the copy.
func TestLibraryMoveDownloadsOldRootLeftIsRetriedAtTheNextStart(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	root, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	newDownloads := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	mustMkdirFile(t, newDownloads, "a.bin", "first")
	mustMkdirFile(t, newDownloads, "b.bin", "second")
	mustMkdirFile(t, cfg.DownloadsPath, "b.bin", "second")
	journal := []Job{failedDownloadsJob("lib", cfg.DownloadsPath, newDownloads)}
	folders := map[string]map[string]string{
		cfg.DownloadsPath: snapshotTree(t, cfg.DownloadsPath),
		newDownloads:      snapshotTree(t, newDownloads),
	}
	refusing := &download.Manager{}

	next := nextStart(t, journal, set, nil, refusing)
	wantRetriableDownloads(t, next, 0, folders)

	following := nextStart(t, journalOf(t, next), set, nil, refusing)
	wantRetriableDownloads(t, following, 0, folders)
}

// A download manager that refuses the repoint (not started yet, shutting
// down, or a download left unfinished at quit) is not the move's failure:
// every start leaves the move for the next one without spending an attempt,
// past the cap of attempts, and the first start without the refusal finishes
// the move.
func TestLibraryMoveDownloadsRefusalSpendsNoAttempt(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	root, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	newDownloads := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	mustMkdirFile(t, newDownloads, "a.bin", "first")
	journal := []Job{failedDownloadsJob("lib", cfg.DownloadsPath, newDownloads)}
	refusing := &download.Manager{}
	for start := range maxRecoveryAttempts + 2 {
		next := nextStart(t, journal, set, nil, refusing)
		got := next.soleJob(t)
		if got.Stage != StageFailed || got.FailedAt != StageRepoint || got.RecoveryAttempts != 0 {
			t.Fatalf("start %d: move = %s/%q, attempts %d (%q); want failed at %s with no attempt spent",
				start+1, got.Stage, got.FailedAt, got.RecoveryAttempts, got.Error, StageRepoint)
		}
		if !strings.HasPrefix(got.Error, "typhon:relocate.downloads_unavailable:") || !strings.Contains(got.Error, "download.unavailable") {
			t.Fatalf("start %d: move error = %q, want the refusal's code", start+1, got.Error)
		}
		journal = journalOf(t, next)
	}

	// The refusal is gone and the downloads went through: the rest runs.
	if err := os.RemoveAll(cfg.DownloadsPath); err != nil {
		t.Fatal(err)
	}
	next := nextStart(t, journal, set, nil, nil)
	if got := next.List(); len(got) != 0 {
		t.Fatalf("journal = %+v, want the move finished", got)
	}
	if got := set.GetSettings().LibraryPath; !samePathT(got, root) {
		t.Fatalf("libraryPath = %q, want %q", got, root)
	}
}

// A repoint that fails for a reason of its own still spends an attempt.
func TestLibraryMoveDownloadsFailureSpendsAnAttempt(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	mustMkdirFile(t, cfg.DownloadsPath, "a.bin", "first")
	// Repoint refuses a move onto the same folder before it asks anything
	// of the manager.
	journal := []Job{failedDownloadsJob("lib", cfg.DownloadsPath, filepath.Clean(cfg.DownloadsPath))}

	for attempt := 1; attempt <= maxRecoveryAttempts; attempt++ {
		next := nextStart(t, journal, set, nil, &download.Manager{})
		got := next.soleJob(t)
		want := StageRepoint
		if attempt == maxRecoveryAttempts {
			want = ""
			if !strings.HasPrefix(got.Error, "typhon:relocate.retries_exhausted:") {
				t.Errorf("no final status: %q", got.Error)
			}
		}
		if got.Stage != StageFailed || got.FailedAt != want || got.RecoveryAttempts != attempt {
			t.Fatalf("move = %s/%q, attempts %d (%q); want failed at %s after attempt %d",
				got.Stage, got.FailedAt, got.RecoveryAttempts, got.Error, want, attempt)
		}
		if strings.Count(got.Error, "typhon:download.repoint_same_path:") != 1 || strings.Contains(got.Error, "old_root_left") {
			t.Errorf("attempt %d lost the current reason: %q", attempt, got.Error)
		}
		journal = journalOf(t, next)
	}
}

// Once the downloads step's retry finds the old downloads folder gone, the
// rest of the library move runs at that start: the screenshots move and the
// library path is written, as the live move would have done.
func TestLibraryMoveDownloadsRetriedContinuesTheQueue(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	mustMkdirFile(t, cfg.ScreenshotsPath, "shot.png", "pixels")
	root, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t)
	addGameAt(t, lib, filepath.Join(root, "Games"), "Moved")
	newDownloads := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	mustMkdirFile(t, newDownloads, "a.bin", "first")
	if err := os.RemoveAll(cfg.DownloadsPath); err != nil {
		t.Fatal(err)
	}
	journal := []Job{failedDownloadsJob("lib", cfg.DownloadsPath, newDownloads)}

	next := nextStart(t, journal, set, lib, nil)

	if got := next.List(); len(got) != 0 {
		t.Fatalf("journal after recovery = %+v, want the library move finished", got)
	}
	if got := set.GetSettings().LibraryPath; !samePathT(got, root) {
		t.Fatalf("libraryPath = %q, want %q", got, root)
	}
	newShots := filepath.Join(root, filepath.Base(cfg.ScreenshotsPath))
	if got := snapshotTree(t, newShots); !reflect.DeepEqual(got, map[string]string{"shot.png": "pixels"}) {
		t.Fatalf("screenshots at the new library = %v", got)
	}
	if present(cfg.ScreenshotsPath) {
		t.Fatalf("old screenshots folder %s is still there", cfg.ScreenshotsPath)
	}
	if got := snapshotTree(t, newDownloads); !reflect.DeepEqual(got, map[string]string{"a.bin": "first"}) {
		t.Fatalf("downloads at the new library = %v", got)
	}
}

// Two library moves failed at their downloads step: the older to L1, the
// newer to L2. The older one is not resumed, even with no game to tell the
// roots apart: the library goes on to L2.
func TestLibraryMoveOlderFailedMoveDoesNotWinOverANewerOne(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	mustMkdirFile(t, cfg.ScreenshotsPath, "shot.png", "pixels")
	l1, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l2, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(cfg.DownloadsPath); err != nil {
		t.Fatal(err)
	}
	base := filepath.Base(cfg.DownloadsPath)
	journal := []Job{
		failedDownloadsJob("older", cfg.DownloadsPath, filepath.Join(l1, base)),
		failedDownloadsJob("newer", cfg.DownloadsPath, filepath.Join(l2, base)),
	}

	next := nextStart(t, journal, set, nil, nil)

	wantEndedUntouched(t, next, "older", set, l2)
	if present(filepath.Join(l1, filepath.Base(cfg.ScreenshotsPath))) {
		t.Fatal("the older move took the screenshots to its root")
	}
}

// The player finished another library move (to L2) after the failed one (to
// L1): settings name L2. The failed move is not resumed.
func TestLibraryMoveFinishedLaterMoveKeepsItsRoot(t *testing.T) {
	set := newTestSettings(t)
	oldDownloads := set.GetSettings().DownloadsPath
	l1, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l2, err := set.SetupLibrary(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mustMkdirFile(t, l2.ScreenshotsPath, "shot.png", "pixels")
	if err := os.RemoveAll(oldDownloads); err != nil {
		t.Fatal(err)
	}
	journal := []Job{failedDownloadsJob("a", oldDownloads, filepath.Join(l1, filepath.Base(oldDownloads)))}

	next := nextStart(t, journal, set, nil, nil)

	wantEndedUntouched(t, next, "a", set, l2.LibraryPath)
	if !present(filepath.Join(l2.ScreenshotsPath, "shot.png")) {
		t.Fatal("screenshots left the later library")
	}
}

// The failed move to L1 stays; the player then moved the library to L2 and
// back to L0, both finished. Settings name L0 again, and the games are in L0.
// The failed move is not resumed: the library stays at L0 with its games.
func TestLibraryMoveFailedMoveDoesNotLeaveTheGamesBehind(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	mustMkdirFile(t, cfg.ScreenshotsPath, "shot.png", "pixels")
	l1, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t)
	addGameAt(t, lib, cfg.GamesPath, "Back")
	if err := os.RemoveAll(cfg.DownloadsPath); err != nil {
		t.Fatal(err)
	}
	journal := []Job{failedDownloadsJob("a", cfg.DownloadsPath, filepath.Join(l1, filepath.Base(cfg.DownloadsPath)))}

	next := nextStart(t, journal, set, lib, nil)

	wantEndedUntouched(t, next, "a", set, cfg.LibraryPath)
	if !present(filepath.Join(cfg.ScreenshotsPath, "shot.png")) {
		t.Fatal("screenshots left the library the games are in")
	}
}

// A new library move ends the library moves before it that wait at a
// repoint, in the journal write that registers it: the next start must not
// resume them over the new one.
func TestLibraryMoveEndsAnEarlierFailedLibraryMove(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	l1, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := newStore(dir).saveJournal([]Job{failedDownloadsJob("a", cfg.DownloadsPath, filepath.Join(l1, filepath.Base(cfg.DownloadsPath)))}); err != nil {
		t.Fatal(err)
	}
	s, err := NewServiceAt(dir, set, newTestLibrary(t), &download.Manager{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("relocate shutdown: %v", err)
		}
	})
	waitUntil(t, "the startup's recovery to end", func() bool { return !s.WorkRunning() })
	if got := s.soleJob(t); got.FailedAt != StageRepoint {
		t.Fatalf("earlier move after the start = %s/%q, want it waiting at %s", got.Stage, got.FailedAt, StageRepoint)
	}

	job, err := s.MoveLibrary(t.TempDir())
	if err != nil {
		t.Fatalf("MoveLibrary: %v", err)
	}
	s.wait(job.ID)

	for _, j := range journalOf(t, s) {
		if j.ID == "a" && (j.Stage != StageFailed || j.FailedAt != "" || !strings.HasPrefix(j.Error, "typhon:relocate.library_moved_on:")) {
			t.Fatalf("saved earlier move = %s/%q (%q), want it ended for good by the new one", j.Stage, j.FailedAt, j.Error)
		}
	}
}

// An older library move left waiting at its settings write does not write its
// root over a newer move.
func TestLibraryMoveOlderSettingsWriteDoesNotWinOverANewerOne(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	l1, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l2, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(cfg.DownloadsPath); err != nil {
		t.Fatal(err)
	}
	journal := []Job{
		{ID: "older", Scope: ScopeLibrary, Stage: StageFailed, FailedAt: StageRepoint, GameID: itemSettings,
			Title: libraryTitle, Source: cfg.LibraryPath, Target: l1, Error: "settings.library_not_writable: refused"},
		failedDownloadsJob("newer", cfg.DownloadsPath, filepath.Join(l2, filepath.Base(cfg.DownloadsPath))),
	}

	next := nextStart(t, journal, set, nil, nil)

	wantEndedUntouched(t, next, "older", set, l2)
}

// failedSettingsJob is the journal entry a library move leaves when its last
// item, the settings write, fails (failRepoint): Source is the library the
// move started from.
func failedSettingsJob(id, source, target string) Job {
	return Job{
		ID: id, Scope: ScopeLibrary, Stage: StageFailed, FailedAt: StageRepoint, GameID: itemSettings,
		Title: libraryTitle, Source: filepath.Clean(source), Target: target, Error: "settings.save_failed: refused",
	}
}

// The settings write of a library move failed; before the next start the
// player chose another library folder in Settings, with no move. The retry
// does not write the move's root over that choice: settings no longer name
// the library the move started from.
func TestLibraryMoveSettingsRetryKeepsALibraryChosenSince(t *testing.T) {
	set := newTestSettings(t)
	oldRoot := set.GetSettings().LibraryPath
	l1, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	chosen, err := set.SetupLibrary(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	journal := []Job{failedSettingsJob("a", oldRoot, l1)}

	next := nextStart(t, journal, set, nil, nil)

	wantEndedUntouched(t, next, "a", set, chosen.LibraryPath)
}

// The settings still name the library the move started from, or already its
// new root: the retry finishes the move there.
func TestLibraryMoveSettingsRetryFinishesOverTheLibraryItLeft(t *testing.T) {
	for _, tc := range []struct {
		name  string
		named func(oldRoot, root string) string
	}{
		{"old library", func(oldRoot, _ string) string { return oldRoot }},
		{"new library", func(_, root string) string { return root }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := newTestSettings(t)
			oldRoot := set.GetSettings().LibraryPath
			root, err := set.ProposeLibraryPath(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := set.Update(func(next *settings.Settings) error {
				next.LibraryPath = tc.named(oldRoot, root)
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			next := nextStart(t, []Job{failedSettingsJob("a", oldRoot, root)}, set, nil, nil)

			if got := next.List(); len(got) != 0 {
				t.Fatalf("journal = %+v, want the move finished", got)
			}
			if got := set.GetSettings().LibraryPath; !samePathT(got, root) {
				t.Fatalf("libraryPath = %q, want %q", got, root)
			}
		})
	}
}

func TestLibraryMoveExcludesNewDownloadsUntilItFinishes(t *testing.T) {
	set, lib := newTestSettings(t), newTestLibrary(t)
	addGameAt(t, lib, set.GetSettings().GamesPath, "Game")
	dl := &download.Manager{}
	s := newTestService(t, set, lib, dl, nil, nil)
	waitUntil(t, "startup recovery", func() bool { return !s.WorkRunning() })
	var calls int
	s.afterItem = func(job Job) {
		calls++
		dest := set.GetSettings().DownloadsPath
		_, err := dl.StartDownload("pending", dest, nil)
		if uierr.Code(err) != "download.library_moving" {
			t.Errorf("StartDownload during move = %v", err)
		}
		_, err = dl.AddTask(t.Context(), download.AddRequest{Destination: dest})
		if uierr.Code(err) != "download.library_moving" {
			t.Errorf("AddTask during move = %v", err)
		}
		if err := s.Cancel(job.ID); err != nil {
			t.Error(err)
		}
	}
	job, err := s.MoveLibrary(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if done := s.wait(job.ID); done.Stage != StageCancelled || calls != 1 {
		t.Fatalf("finished at %s, afterItem calls = %d", done.Stage, calls)
	}
	if _, err := dl.StartDownload("pending", t.TempDir(), nil); uierr.Code(err) == "download.library_moving" {
		t.Fatal("cancellation kept downloads locked")
	}
}
