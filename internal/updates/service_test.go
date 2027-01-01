package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"typhon/internal/catalog"
	"typhon/internal/download"
	"typhon/internal/install"
	"typhon/internal/library"
	"typhon/internal/sources"
)

type fakeLibrary struct {
	mu       sync.Mutex
	games    []library.Game
	running  []string
	applied  []library.InstalledUpdate
	saves    string
	savesErr error
	// moving refuses BeginUpdate as the library refuses a game held by a
	// move, running as it refuses a game that runs or starts; held counts
	// the holds not released yet.
	moving map[string]bool
	held   int
}

func (f *fakeLibrary) SetUpdateRecoveryCheck(func(string) bool) {}

func (f *fakeLibrary) BeginUpdate(id string) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.moving[id] {
		return nil, library.ErrGameRelocating
	}
	if slices.Contains(f.running, id) {
		return nil, library.ErrRelocateGameRunning
	}
	f.held++
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.held--
		})
	}, nil
}

func (f *fakeLibrary) holdsLeft() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held
}

func (f *fakeLibrary) GetInstalledGames() []library.Game {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]library.Game(nil), f.games...)
}

func (f *fakeLibrary) GetRunningGames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.running...)
}

func (f *fakeLibrary) ApplyInstalledUpdate(_ context.Context, u library.InstalledUpdate) (library.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applied = append(f.applied, u)
	for i := range f.games {
		if f.games[i].ID != u.ID {
			continue
		}
		if u.InstallDir != "" && filepath.Clean(u.InstallDir) != filepath.Clean(f.games[i].InstallDir) {
			return library.Game{}, library.ErrFolderChanged
		}
		f.games[i].Version = u.Version
		f.games[i].Executable = u.Executable
		f.games[i].ReleaseID = u.ReleaseID
		f.games[i].SourceID = u.SourceID
		f.games[i].DistributionID = u.DistributionID
		return f.games[i], nil
	}
	return library.Game{}, errors.New("not found")
}

func (f *fakeLibrary) BindDistribution(id, sourceID, releaseID, distributionID string, releaseUploadedAt *time.Time) (library.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.games {
		if f.games[i].ID == id && f.games[i].SourceID == sourceID && f.games[i].ReleaseID == releaseID {
			f.games[i].DistributionID = distributionID
			if f.games[i].ReleaseUploadedAt == nil {
				f.games[i].ReleaseUploadedAt = releaseUploadedAt
			}
			return f.games[i], nil
		}
	}
	return library.Game{}, errors.New("not found")
}

func (f *fakeLibrary) LocateSaves(_ context.Context, _ string) (library.SavesResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.savesErr != nil {
		return library.SavesResult{}, f.savesErr
	}
	return library.SavesResult{Path: f.saves}, nil
}

type fakeReleases struct {
	mu   sync.Mutex
	list []sources.Release
}

func (f *fakeReleases) edit(change func(list []sources.Release) []sources.Release) {
	f.mu.Lock()
	f.list = change(f.list)
	f.mu.Unlock()
}

func (f *fakeReleases) ReleasesFor(string, string) []sources.Release {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sources.Release(nil), f.list...)
}

func (f *fakeReleases) FindRelease(id string) (sources.Release, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.list {
		if r.ID == id {
			return r, true
		}
	}
	return sources.Release{}, false
}

type fakeDownloads struct {
	mu        sync.Mutex
	tasks     map[string]*download.Download
	addErr    error
	failTask  bool
	requests  []download.AddRequest
	reuse     download.ReuseReport
	reuseErr  error
	reuseReqs []download.ReuseRequest
}

func newFakeDownloads() *fakeDownloads {
	return &fakeDownloads{
		tasks:    map[string]*download.Download{},
		reuseErr: errors.New("недоступно"),
	}
}

func (f *fakeDownloads) AddTask(_ context.Context, req download.AddRequest) (download.Download, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.addErr != nil {
		return download.Download{}, f.addErr
	}
	f.requests = append(f.requests, req)
	task := &download.Download{
		ID:          "task-" + req.Origin.ReleaseID,
		Name:        req.Name,
		Destination: req.Destination,
		Status:      download.StatusCompleted,
		Progress:    1,
		Origin:      req.Origin,
		Flat:        req.Flat,
		InPlace:     req.InPlace,
	}
	if f.failTask {
		task.Status = download.StatusFailed
		task.Error = "сеть недоступна"
	}
	f.tasks[task.ID] = task
	return *task, nil
}

func (f *fakeDownloads) InspectReuse(_ context.Context, req download.ReuseRequest, _ func(download.VerifyProgress)) (download.ReuseReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reuseReqs = append(f.reuseReqs, req)
	if f.reuseErr != nil {
		return download.ReuseReport{}, f.reuseErr
	}
	return f.reuse, nil
}

func (f *fakeDownloads) PlayThrottle() download.PlayThrottleState {
	return download.PlayThrottleState{}
}

func (f *fakeDownloads) Get(id string) (download.Download, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[id]
	if !ok {
		return download.Download{}, errors.New("not found")
	}
	return *task, nil
}

func (f *fakeDownloads) Cancel(string) error { return nil }

func (f *fakeDownloads) ByOrigin(gameID string, purpose download.Purpose) []download.Download {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []download.Download
	for _, task := range f.tasks {
		if task.Origin.Purpose == purpose && task.Origin.LibraryID == gameID {
			out = append(out, *task)
		}
	}
	return out
}

type fakeInstaller struct {
	service *Service
	files   map[string]string
	fail    bool
}

func (f *fakeInstaller) Start(downloadID string, opts install.StartOptions) (install.Installation, error) {
	item := install.Installation{
		ID:          "install-" + downloadID,
		DownloadID:  downloadID,
		Destination: opts.Destination,
		Status:      install.StatusCompleted,
	}
	if f.fail {
		item.Status = install.StatusFailed
		item.Error = "установка не удалась"
	} else {
		for rel, content := range f.files {
			path := filepath.Join(opts.Destination, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return install.Installation{}, err
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return install.Installation{}, err
			}
		}
		item.Executable = filepath.Join(opts.Destination, "game.exe")
	}
	go f.service.HandleInstallFinished(item)
	return item, nil
}

type harness struct {
	service    *Service
	library    *fakeLibrary
	releases   *fakeReleases
	downloads  *fakeDownloads
	installer  *fakeInstaller
	saves      *fakeSaveBackups
	installDir string
	configDir  string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	previous := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = previous })

	root := t.TempDir()
	installDir := filepath.Join(root, "Games", "Game")
	writeFile(t, installDir, "game.exe", "old executable")
	writeFile(t, installDir, "data/pak0.pak", "old data")
	writeFile(t, installDir, "saves/profile.sav", "player progress")

	game := library.Game{
		ID:              "local-1",
		Title:           "Game",
		CanonicalGameID: canonical,
		InstallDir:      installDir,
		Executable:      filepath.Join(installDir, "game.exe"),
		Provenance:      library.Provenance{ReleaseID: "r1", SourceID: "src", DistributionID: "main"},
		Version:         "1.0",
		VersionSource:   string(VersionSourceRelease),
	}

	h := &harness{
		library:    &fakeLibrary{games: []library.Game{game}},
		releases:   &fakeReleases{list: []sources.Release{release("r1", "1.0", 10<<20), release("r2", "1.1", 12<<20)}},
		downloads:  newFakeDownloads(),
		installDir: installDir,
		configDir:  filepath.Join(root, "config"),
		saves:      &fakeSaveBackups{root: filepath.Join(root, "snapshots")},
	}
	svc, err := newServiceAt(h.configDir, nil)
	if err != nil {
		t.Fatalf("new updates service: %v", err)
	}
	h.service = svc
	h.service.library = h.library
	h.service.releases = h.releases
	h.service.downloads = h.downloads
	h.service.saves = h.saves
	h.installer = &fakeInstaller{
		service: h.service,
		files:   map[string]string{"game.exe": "new executable", "data/pak0.pak": "new data"},
	}
	h.service.installs = h.installer
	h.service.ctx, h.service.cancel = context.WithCancel(context.Background())
	t.Cleanup(func() {
		h.service.cancel()
		h.service.wg.Wait()
	})
	return h
}

// useLibrary puts lib in front of the harness's library, for a probe of what
// the service asks it.
func (h *harness) useLibrary(lib librarySource) {
	h.service.library = lib
}

func (h *harness) plan(t *testing.T) UpdatePlan {
	t.Helper()
	if err := h.service.check(h.library.games[0]); err != nil {
		t.Fatalf("check: %v", err)
	}
	plan, err := h.service.buildPlan(context.Background(), "local-1")
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	h.service.mustMutate(t, "local-1", func(u *Update) { u.Plan = plan })
	return *plan
}

func (h *harness) waitState(t *testing.T, want State) Update {
	t.Helper()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	timeout := time.After(5 * time.Second)
	for {
		if u, ok := h.service.snapshot("local-1"); ok && u.State == want && !h.service.Busy("local-1") {
			return u
		}
		select {
		case <-ticker.C:
		case <-timeout:
			u, _ := h.service.snapshot("local-1")
			t.Fatalf("state = %q (%s), want %q", u.State, u.Error, want)
			return Update{}
		}
	}
}

func TestCheckReportsAvailableUpdate(t *testing.T) {
	h := newHarness(t)
	if err := h.service.check(h.library.games[0]); err != nil {
		t.Fatalf("check: %v", err)
	}
	u, ok := h.service.snapshot("local-1")
	if !ok || u.State != StateAvailable {
		t.Fatalf("update = %+v", u)
	}
	if u.Availability.Kind != KindUpdate || u.Availability.TargetVersion != "1.1" {
		t.Fatalf("availability = %+v", u.Availability)
	}
}

func TestStartUpdateRefusesRunningGame(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	h.library.running = []string{"local-1"}
	if err := h.service.StartUpdate("local-1"); !errors.Is(err, errGameRunning) {
		t.Fatalf("err = %v, want %v", err, errGameRunning)
	}
	if data, err := os.ReadFile(filepath.Join(h.installDir, "game.exe")); err != nil || string(data) != "old executable" {
		t.Fatalf("installation touched: %q %v", data, err)
	}
}

func TestFullReleaseUpdateSwapsAndKeepsUserFiles(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(t)
	if plan.Strategy != StrategyFullRelease {
		t.Fatalf("strategy = %q", plan.Strategy)
	}
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)

	data, err := os.ReadFile(filepath.Join(h.installDir, "game.exe"))
	if err != nil || string(data) != "new executable" {
		t.Fatalf("executable = %q %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(h.installDir, "saves", "profile.sav")); err != nil || string(data) != "player progress" {
		t.Fatalf("user file not carried over: %q %v", data, err)
	}
	if _, err := os.Stat(h.installDir + previousSuffix); err != nil {
		t.Fatalf("previous version not kept: %v", err)
	}
	if len(h.library.applied) != 1 || h.library.applied[0].Version != "1.1" {
		t.Fatalf("library update = %+v", h.library.applied)
	}
	if len(h.downloads.requests) != 1 || h.downloads.requests[0].Origin.Purpose != download.PurposeUpdate {
		t.Fatalf("download requests = %+v", h.downloads.requests)
	}
}

func TestUpdateFailureBeforeSwapKeepsInstallation(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	h.downloads.failTask = true
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	u := h.waitState(t, StateFailed)
	if u.Error == "" {
		t.Fatal("expected a failure message")
	}
	if data, err := os.ReadFile(filepath.Join(h.installDir, "game.exe")); err != nil || string(data) != "old executable" {
		t.Fatalf("installation damaged: %q %v", data, err)
	}
	if _, err := os.Stat(h.installDir + previousSuffix); err == nil {
		t.Fatal("no previous version should exist after a failed download")
	}
}

func TestRollbackRestoresPreviousVersion(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)

	if err := h.service.Rollback(t.Context(), "local-1"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(h.installDir, "game.exe"))
	if err != nil || string(data) != "old executable" {
		t.Fatalf("executable = %q %v", data, err)
	}
	if _, err := os.Stat(h.installDir + previousSuffix); err == nil {
		t.Fatal("previous version should be consumed by the rollback")
	}
	last := h.library.applied[len(h.library.applied)-1]
	if last.Version != "1.0" || last.ReleaseID != "r1" {
		t.Fatalf("library rollback = %+v", last)
	}
	if err := h.service.Rollback(t.Context(), "local-1"); !errors.Is(err, errNoRollback) {
		t.Fatalf("second rollback = %v", err)
	}
}

func TestPreviousVersionDroppedAfterSuccessfulLaunch(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)

	h.service.HandleSessionEnded("local-1", 5)
	if _, err := os.Stat(h.installDir + previousSuffix); err != nil {
		t.Fatal("a short session must not drop the previous version")
	}
	h.service.HandleSessionEnded("local-1", 600)
	if _, err := os.Stat(h.installDir + previousSuffix); err == nil {
		t.Fatal("previous version was not removed after a successful launch")
	}
}

func TestVerifyUnavailableWithoutIdentity(t *testing.T) {
	h := newHarness(t)
	h.releases.edit(func(list []sources.Release) []sources.Release { return nil })
	if err := h.service.VerifyGame("local-1"); !errors.Is(err, errNoIdentity) {
		t.Fatalf("err = %v, want %v", err, errNoIdentity)
	}
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("get verify state: %v", err)
	}
	if state.Method != MethodUnavailable {
		t.Fatalf("method = %q", state.Method)
	}
	if err := h.service.RepairGame("local-1"); err == nil {
		t.Fatal("repair must be refused without a torrent identity")
	}
}

func TestSwapAndRestoreDirectories(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "game")
	staging := filepath.Join(root, "staging")
	previous := current + previousSuffix
	writeFile(t, current, "marker", "old")
	writeFile(t, staging, "marker", "new")

	svc, err := newServiceAt(filepath.Join(root, "config"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.swapDirectories("g1", current, staging, previous, "2.0"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(current, "marker")); err != nil || string(data) != "new" {
		t.Fatalf("marker = %q %v", data, err)
	}
	if err := restoreDirectories(current, previous); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(current, "marker")); err != nil || string(data) != "old" {
		t.Fatalf("restored marker = %q %v", data, err)
	}
	if _, err := os.Stat(current + replacedSuffix); err == nil {
		t.Fatal("the failed installation should be cleaned up")
	}
}

func TestPatchesFromReleasesFeedIntoPlan(t *testing.T) {
	h := newHarness(t)
	gameID := canonical
	h.releases.edit(func(list []sources.Release) []sources.Release {
		return append(list, sources.Release{
			ID:              "p1",
			SourceID:        "src",
			DistributionID:  "main",
			Kind:            sources.KindPatch,
			CanonicalGameID: &gameID,
			FromVersion:     "1.0",
			ToVersion:       "1.1",
			Size:            1 << 20,
			URIs:            []string{"magnet:?xt=urn:btih:p1"},
			MatchStatus:     catalog.StatusMatched,
			MatchConfidence: 1,
			Availability:    sources.AvailabilityAvailable,
		})
	})
	if err := h.service.check(h.library.games[0]); err != nil {
		t.Fatalf("check: %v", err)
	}
	plan, err := h.service.buildPlan(context.Background(), "local-1")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Strategy != StrategyPatchChain || len(plan.Patches) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.DownloadBytes != 1<<20 {
		t.Fatalf("download bytes = %d", plan.DownloadBytes)
	}
}

func TestManifestBuiltAfterInstall(t *testing.T) {
	cases := []struct {
		name string
		item install.Installation
		want bool
	}{
		{
			name: "registered install",
			item: install.Installation{ID: "i1", DownloadID: "d1", GameID: "local-1", Status: install.StatusCompleted},
			want: true,
		},
		{
			name: "failed install",
			item: install.Installation{ID: "i2", DownloadID: "d2", GameID: "local-1", Status: install.StatusFailed},
		},
		{
			name: "cancelled install",
			item: install.Installation{ID: "i3", DownloadID: "d3", GameID: "local-1", Status: install.StatusCancelled},
		},
		{
			name: "install without registration",
			item: install.Installation{ID: "i4", DownloadID: "d4", Status: install.StatusCompleted},
		},
		{
			name: "console image",
			item: install.Installation{ID: "i6", DownloadID: "d6", GameID: "local-1", Type: install.TypeImage, Status: install.StatusCompleted},
		},
		{
			name: "unknown game",
			item: install.Installation{ID: "i5", DownloadID: "d5", GameID: "other", Status: install.StatusCompleted},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.service.HandleInstallFinished(tc.item)
			h.service.wg.Wait()

			manifest, ok, err := h.service.store.loadManifest("local-1")
			if err != nil {
				t.Fatalf("load manifest: %v", err)
			}
			if ok != tc.want {
				t.Fatalf("manifest present = %v, want %v", ok, tc.want)
			}
			if !tc.want {
				return
			}
			if manifest.GameID != "local-1" || manifest.ReleaseID != "r1" || manifest.Version != "1.0" {
				t.Fatalf("manifest identity = %+v", manifest)
			}
			paths := make([]string, 0, len(manifest.Entries))
			for _, entry := range manifest.Entries {
				if entry.Hash == "" || entry.Size == 0 {
					t.Fatalf("entry = %+v", entry)
				}
				paths = append(paths, entry.Path)
			}
			want := []string{"data/pak0.pak", "game.exe", "saves/profile.sav"}
			if !slices.Equal(paths, want) {
				t.Fatalf("entries = %v, want %v", paths, want)
			}
		})
	}
}

func TestManifestNotBuiltWhileGameRuns(t *testing.T) {
	h := newHarness(t)
	h.library.running = []string{"local-1"}
	h.service.HandleInstallFinished(install.Installation{
		ID: "i1", DownloadID: "d1", GameID: "local-1", Status: install.StatusCompleted,
	})
	h.service.wg.Wait()

	if _, ok, err := h.service.store.loadManifest("local-1"); ok || err != nil {
		t.Fatalf("manifest present = %v, err = %v", ok, err)
	}
}

func TestInstallFinishedStillFeedsUpdateWaiter(t *testing.T) {
	h := newHarness(t)
	waiter := make(chan install.Installation, 1)
	h.service.mu.Lock()
	h.service.waiters["d1"] = waiter
	h.service.mu.Unlock()

	item := install.Installation{ID: "i1", DownloadID: "d1", GameID: "local-1", Status: install.StatusCompleted}
	h.service.HandleInstallFinished(item)
	h.service.wg.Wait()

	got, ok := <-waiter
	if !ok || got.ID != item.ID {
		t.Fatalf("waiter got %+v (%v)", got, ok)
	}
	if _, ok, err := h.service.store.loadManifest("local-1"); ok || err != nil {
		t.Fatalf("manifest present = %v, err = %v", ok, err)
	}
}

func TestManifestRebuiltAfterUpdate(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)
	h.service.wg.Wait()

	manifest, ok, err := h.service.store.loadManifest("local-1")
	if err != nil || !ok {
		t.Fatalf("manifest present = %v, err = %v", ok, err)
	}
	if manifest.ReleaseID != "r2" || manifest.Version != "1.1" {
		t.Fatalf("manifest identity = %q %q", manifest.ReleaseID, manifest.Version)
	}
	result, err := VerifyManifest(context.Background(), h.installDir, manifest, nil)
	if err != nil {
		t.Fatalf("verify manifest: %v", err)
	}
	if len(result.Issues) != 0 || len(result.Extra) != 0 || result.Ratio() != 1 {
		t.Fatalf("manifest does not describe the updated install: %+v", result)
	}
}

func TestManifestRebuiltAfterRollback(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)
	if err := h.service.Rollback(t.Context(), "local-1"); err != nil {
		t.Fatal(err)
	}
	h.service.wg.Wait()

	manifest, ok, err := h.service.store.loadManifest("local-1")
	if err != nil || !ok {
		t.Fatalf("manifest present = %v, err = %v", ok, err)
	}
	if manifest.ReleaseID != "r1" || manifest.Version != "1.0" {
		t.Fatalf("manifest identity = %q %q", manifest.ReleaseID, manifest.Version)
	}
	result, err := VerifyManifest(context.Background(), h.installDir, manifest, nil)
	if err != nil {
		t.Fatalf("verify manifest: %v", err)
	}
	if len(result.Issues) != 0 || len(result.Extra) != 0 || result.Ratio() != 1 {
		t.Fatalf("manifest does not describe the restored install: %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(h.installDir, "game.exe"))
	if err != nil || string(data) != "old executable" {
		t.Fatalf("executable = %q %v", data, err)
	}
}

func TestRunManifestReportsFailure(t *testing.T) {
	cases := []struct {
		name       string
		installDir string
	}{
		{name: "empty install dir"},
		{name: "missing install dir", installDir: filepath.Join(t.TempDir(), "gone")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			game := h.library.games[0]
			game.InstallDir = tc.installDir
			h.service.runManifest(context.Background(), game)

			if _, ok, err := h.service.store.loadManifest("local-1"); ok || err != nil {
				t.Fatalf("manifest present = %v, err = %v", ok, err)
			}
			h.service.mu.Lock()
			state, tracked := h.service.verifications["local-1"]
			var snap VerifyState
			if tracked {
				snap = *state
			}
			h.service.mu.Unlock()
			if !tracked || snap.Error == "" || snap.Running {
				t.Fatalf("verify state = %+v (tracked %v)", snap, tracked)
			}
		})
	}
}

func (s *Service) mustMutate(t *testing.T, gameID string, apply func(*Update)) {
	t.Helper()
	if _, err := s.mutate(gameID, apply); err != nil {
		t.Fatal(err)
	}
}
