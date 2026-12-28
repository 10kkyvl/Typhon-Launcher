package updates

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"typhon/internal/download"
	"typhon/internal/hashdir"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/sources"
	"typhon/internal/usagestats"
)

func TestVerifyAfterPatchRecoveryIgnoresTheRevertedManifest(t *testing.T) {
	h := newHarness(t)
	game := h.library.GetInstalledGames()[0]
	backup := game.InstallDir + patchBackupSuffix
	if err := h.service.setJournal(SwapJournal{
		GameID: game.ID, Kind: JournalPatch, InstallDir: game.InstallDir,
		Previous: backup, Version: "1.1", Patch: "p1",
	}); err != nil {
		t.Fatal(err)
	}
	patch := t.TempDir()
	writeFile(t, patch, "game.exe", "new executable")
	if err := platform.MergeDirWithBackup(t.Context(), patch, game.InstallDir, backup, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.service.registerVersionAs(t.Context(), game, "1.1", "r2", nil, game.Executable, game.InstallDir); err != nil {
		t.Fatal(err)
	}

	// The new manifest reached disk, but the patch journal was still open.
	fresh := startedService(t, h.configDir, h.library)
	if got := h.library.GetInstalledGames()[0]; got.Version != game.Version || got.ReleaseID != game.ReleaseID {
		t.Fatalf("recovered game = %+v, want the original release", got)
	}
	if data, err := os.ReadFile(game.Executable); err != nil || string(data) != "old executable" {
		t.Fatalf("recovered executable = %q, error = %v", data, err)
	}
	err := fresh.VerifyGame(game.ID)
	(&harness{service: fresh}).awaitJob(t, game.ID)
	state, stateErr := fresh.GetVerifyState(game.ID)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if !errors.Is(err, errNoIdentity) || state.Method != MethodUnavailable || state.CorruptedPieces != 0 {
		t.Fatalf("verification after recovery = %+v, error = %v, want unavailable without the original manifest", state, err)
	}
}

func TestVerifyGameRejectsArchiveFallbackFromAnotherReleaseOrVersion(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(archiveReport())
	manifest, err := BuildManifest(t.Context(), h.installDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest.GameID = "local-1"
	for _, old := range []struct{ release, version string }{{"r1", "0.9"}, {"r0", "1.0"}} {
		manifest.ReleaseID, manifest.Version = old.release, old.version
		if err := h.service.store.saveManifest(manifest); err != nil {
			t.Fatal(err)
		}
		if err := h.service.VerifyGame(manifest.GameID); err != nil {
			t.Fatal(err)
		}
		h.awaitJob(t, manifest.GameID)
		state, err := h.service.GetVerifyState(manifest.GameID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Method != MethodUnavailable {
			t.Errorf("verified r1 1.0 against %s %s using %s", old.release, old.version, state.Method)
		}
	}
}

func (h *harness) awaitJob(t *testing.T, gameID string) {
	t.Helper()
	h.service.mu.Lock()
	j := h.service.jobs[gameID]
	h.service.mu.Unlock()
	if j == nil {
		return
	}
	select {
	case <-j.done:
	case <-time.After(30 * time.Second):
		t.Fatal("проверка не завершилась")
	}
}

func (h *harness) seedManifest(t *testing.T) {
	t.Helper()
	game := h.library.GetInstalledGames()[0]
	manifest, err := BuildManifest(context.Background(), game.InstallDir, nil)
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}
	manifest.GameID = game.ID
	manifest.ReleaseID = game.ReleaseID
	manifest.Version = game.Version
	if err := h.service.store.saveManifest(manifest); err != nil {
		t.Fatalf("save manifest: %v", err)
	}
}

func (h *harness) withTorrent(report download.ReuseReport) {
	h.releases.edit(func(list []sources.Release) []sources.Release { list[0].InfoHash = "hash-r1"; return list })
	h.downloads.reuseErr = nil
	h.downloads.reuse = report
}

func archiveReport() download.ReuseReport {
	return download.ReuseReport{
		InfoHash:     "hash-r1",
		Name:         "Game.v1.0.rar",
		Layout:       download.LayoutArchivePackage,
		Applicable:   false,
		TotalBytes:   157587818,
		MissingBytes: 157587818,
		MissingFiles: 1,
		TotalPieces:  1203,
		BadPieces:    1203,
		Files:        []download.ReuseFile{{Path: "Game.v1.0.rar", Size: 157587818, Missing: true}},
	}
}

// The release is a torrent holding an archive; the installation is what came
// out of that archive. Verifying one against the other reports the whole game
// as destroyed, which is what the stored manifest exists to prevent.
func TestVerifyGameFallsBackToManifestForArchiveRelease(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(archiveReport())
	h.seedManifest(t)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Method != MethodManifest {
		t.Fatalf("method = %q, want %q", state.Method, MethodManifest)
	}
	if state.MissingFiles != 0 || state.CorruptedPieces != 0 {
		t.Fatalf("healthy install reported as damaged: missing=%d corrupted=%d",
			state.MissingFiles, state.CorruptedPieces)
	}
	if state.Repairable {
		t.Fatal("восстановление из архивного торрента писало бы архив в каталог игры")
	}
	if state.Ratio != 1 {
		t.Fatalf("ratio = %v, want 1", state.Ratio)
	}
}

func TestVerifyGameWithoutManifestReportsUnavailable(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(archiveReport())

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Method != MethodUnavailable {
		t.Fatalf("method = %q, want %q", state.Method, MethodUnavailable)
	}
	if state.MissingFiles != 0 || state.CorruptedPieces != 0 || state.Repairable {
		t.Fatalf("unverifiable install reported as damaged: %+v", state)
	}
}

func TestVerifyGameReportsTorrentDamage(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(download.ReuseReport{
		InfoHash:     "hash-r1",
		Layout:       download.LayoutDirectFiles,
		Applicable:   true,
		PresentFiles: 3,
		Flat:         true,
		TotalBytes:   1000,
		MatchedBytes: 700,
		MissingBytes: 300,
		MissingFiles: 1,
		TotalPieces:  10,
		OkPieces:     7,
		BadPieces:    3,
	})

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Method != MethodTorrent {
		t.Fatalf("method = %q, want %q", state.Method, MethodTorrent)
	}
	if state.MissingFiles != 1 || state.CorruptedPieces != 3 || !state.Repairable {
		t.Fatalf("real damage not reported: %+v", state)
	}
	if state.ReleaseID != "r1" || state.Version != "1.0" || state.InstallDir != h.installDir {
		t.Fatalf("result is not bound to the installation: %+v", state)
	}
}

func TestVerifyGameDoesNotUseUpdatedStableRecordForOlderInstall(t *testing.T) {
	h := newHarness(t)
	h.releases.edit(func(list []sources.Release) []sources.Release { list[0].InfoHash = "new-version-hash"; return list })
	h.releases.edit(func(list []sources.Release) []sources.Release { list[0].Version = "2.0"; return list })
	h.seedManifest(t)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatal(err)
	}
	if state.Method != MethodManifest {
		t.Fatalf("updated torrent was used for the older install: %+v", state)
	}
}

func TestVerifyGameRefusesWhileGameRuns(t *testing.T) {
	h := newHarness(t)
	h.seedManifest(t)
	h.library.running = []string{"local-1"}

	if err := h.service.VerifyGame("local-1"); !errors.Is(err, errGameRunning) {
		t.Fatalf("err = %v, want %v", err, errGameRunning)
	}
}

// A result describes one release in one directory. After an update, a move or a
// re-link it says nothing about what is on disk now.
func TestGetVerifyStateDropsResultOfAnotherVersion(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(download.ReuseReport{
		InfoHash:     "hash-r1",
		Layout:       download.LayoutDirectFiles,
		Applicable:   true,
		PresentFiles: 3,
		TotalBytes:   1000,
		MatchedBytes: 700,
		MissingFiles: 1,
		TotalPieces:  10,
		BadPieces:    3,
	})
	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	h.library.mu.Lock()
	h.library.games[0].Version = "1.1"
	h.library.mu.Unlock()

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Method != MethodPending {
		t.Fatalf("method = %q, want %q", state.Method, MethodPending)
	}
	if state.MissingFiles != 0 || state.CorruptedPieces != 0 || state.Repairable {
		t.Fatalf("stale result served as current: %+v", state)
	}
}

// Sizing an update measures the installed files against the release the user
// does not have yet. Those differences are not damage and must never reach the
// integrity result.
func TestPreparePlanLeavesVerifyStateUntouched(t *testing.T) {
	h := newHarness(t)
	h.releases.edit(func(list []sources.Release) []sources.Release { list[1].InfoHash = "hash-r2"; return list })
	h.downloads.reuseErr = nil
	h.downloads.reuse = download.ReuseReport{
		InfoHash:     "hash-r2",
		Layout:       download.LayoutDirectFiles,
		Applicable:   true,
		PresentFiles: 3,
		TotalBytes:   1000,
		MatchedBytes: 400,
		MissingBytes: 600,
		MissingFiles: 12,
		TotalPieces:  10,
		BadPieces:    6,
	}

	if err := h.service.check(h.library.games[0]); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, err := h.service.buildPlan(context.Background(), "local-1"); err != nil {
		t.Fatalf("build plan: %v", err)
	}

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Method != MethodPending {
		t.Fatalf("method = %q, want %q", state.Method, MethodPending)
	}
	if state.MissingFiles != 0 || state.CorruptedPieces != 0 || state.CheckedAt != nil {
		t.Fatalf("update sizing leaked into the integrity result: %+v", state)
	}
}

func TestRepairRefusesWithoutTorrentVerdict(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(archiveReport())
	h.seedManifest(t)
	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	if err := h.service.RepairGame("local-1"); !errors.Is(err, errRepairUnavailable) {
		t.Fatalf("err = %v, want %v", err, errRepairUnavailable)
	}
	h.downloads.mu.Lock()
	defer h.downloads.mu.Unlock()
	if len(h.downloads.requests) != 0 {
		t.Fatalf("repair queued a download into the install directory: %+v", h.downloads.requests)
	}
}

// A manifest saved before launcher files were excluded lists the install
// marker; the launcher then rewrites the marker (a version bump, ownership
// data), and the card used to report "damage found" for an intact game.
func TestVerifyGameIgnoresRewrittenInstallMarker(t *testing.T) {
	h := newHarness(t)
	marker := library.Marker{GameID: "local-1", Title: "Game", Version: "1.0", InstalledAt: time.Unix(1, 0)}
	if err := library.WriteMarker(h.installDir, marker); err != nil {
		t.Fatal(err)
	}
	legacy, err := hashdir.Build(context.Background(), h.installDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	legacy.GameID, legacy.ReleaseID, legacy.Version = "local-1", "r1", "1.0"
	if err := h.service.store.saveManifest(legacy); err != nil {
		t.Fatal(err)
	}
	marker.Owned = true
	marker.InstalledAt = time.Unix(2, 0)
	if err := library.WriteMarker(h.installDir, marker); err != nil {
		t.Fatal(err)
	}

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatal(err)
	}
	if state.CorruptedPieces != 0 || state.MissingFiles != 0 || len(state.Issues) != 0 || len(state.Extra) != 0 {
		t.Fatalf("intact install reported as damaged: %+v", state)
	}
	if state.Ratio != 1 || state.OkBytes != state.TotalBytes {
		t.Fatalf("ratio = %v ok=%d total=%d, want a full match", state.Ratio, state.OkBytes, state.TotalBytes)
	}
}

func TestVerifyFailureSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	h.downloads.reuseErr = errors.New("torrent metadata unavailable")
	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatal(err)
	}
	h.awaitJob(t, "local-1")
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []VerifyState{state, h.restartedState(t)} {
		if firstCode(got.Error) != "updates.verify_failed" || got.Running || got.CheckedAt != nil || got.Repairable {
			t.Errorf("failed verification = %+v, want error without the old damage verdict", got)
		}
	}
	h.withTorrent(damagedTorrentReport())
	if retry := h.verdict(t); retry.Error != "" || !retry.Repairable {
		t.Fatalf("retry = %+v", retry)
	}
}

func TestSuccessfulRepairConsumesDamageVerdict(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatal(err)
	}
	h.awaitJob(t, "local-1")
	if got := h.restartedState(t); got.Repairable || got.Ratio != 1 || got.MissingFiles != 0 || got.CorruptedPieces != 0 {
		t.Errorf("repaired verdict after restart = %+v", got)
	}
	if err := h.service.RepairGame("local-1"); !errors.Is(err, errRepairUnavailable) {
		t.Errorf("duplicate repair = %v, want repair unavailable", err)
	}
}

func TestVerifyWithoutMetadataDoesNotInterruptRepair(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	events := recordEmits(t, h)
	repeated := make(chan error, 1)
	h.service.SetUsageRecorder(func(ev usagestats.Event) {
		if ev.Type == usagestats.TypeRepairStarted {
			h.releases.edit(func([]sources.Release) []sources.Release { return nil })
			repeated <- h.service.VerifyGame("local-1")
		}
	})
	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatal(err)
	}
	h.awaitJob(t, "local-1")
	select {
	case err := <-repeated:
		if !errors.Is(err, errBusy) {
			t.Errorf("verify while repairing = %v, want busy", err)
		}
	default:
		t.Fatal("the repair never reached the second check")
	}
	if got := events.named(EventVerifyCompleted); len(got) != 0 {
		t.Errorf("a second check overwrote the active repair: %+v", got)
	}
	if got := events.last(t, EventRepairCompleted); got.Method != MethodTorrent || got.Ratio != 1 || got.Error != "" {
		t.Errorf("completed repair = %+v", got)
	}
}
