package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"typhon/internal/catalog"
	"typhon/internal/download"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/sources"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeDownloads struct {
	mu      sync.Mutex
	items   map[string]download.Download
	getErr  map[string]error
	deleted []string
	stopped []string
	stopErr error
	markErr error

	deleteErr error
}

func newFakeDownloads() *fakeDownloads {
	return &fakeDownloads{items: map[string]download.Download{}, getErr: map[string]error{}}
}

func (f *fakeDownloads) add(id, name, destination string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id] = download.Download{
		ID:          id,
		Name:        name,
		Destination: destination,
		Status:      download.StatusCompleted,
	}.WithRoot(name)
}

func (f *fakeDownloads) Get(id string) (download.Download, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.getErr[id]; err != nil {
		return download.Download{}, err
	}
	d, ok := f.items[id]
	if !ok {
		return download.Download{}, download.ErrNotFound
	}
	return d, nil
}

func (f *fakeDownloads) List() []download.Download {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]download.Download, 0, len(f.items))
	for _, d := range f.items {
		out = append(out, d)
	}
	return out
}

func (f *fakeDownloads) MarkImageAttempted(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markErr != nil {
		return f.markErr
	}
	d, ok := f.items[id]
	if !ok {
		return download.ErrNotFound
	}
	d.ImageAttempted = true
	f.items[id] = d
	return nil
}

func (f *fakeDownloads) DeleteData(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, id)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.items[id]; !ok {
		return download.ErrNotFound
	}
	delete(f.items, id)
	return nil
}

func (f *fakeDownloads) StopSeeding(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.stopErr; err != nil {
		return err
	}
	d, ok := f.items[id]
	if !ok {
		return download.ErrNotFound
	}
	f.stopped = append(f.stopped, id)
	d.Seeding = false
	f.items[id] = d
	return nil
}

// errFakeNoGame carries the library's code so that callers telling "no such
// game" from a failure treat the fake as they treat the library.
var errFakeNoGame = uierr.New("library.game_not_found", "игра не найдена")

type fakeRegistrar struct {
	mu      sync.Mutex
	games   []library.InstalledGame
	images  []library.InstalledImage
	records map[string]library.Game

	imageErr error

	running map[string]bool
	// updating holds the games an update writes: BeginRemoval refuses them as the library does.
	updating map[string]bool
	removed  []string
	// libraryErr fails RemoveGame and MarkUninstalled, leaving the card as it was.
	libraryErr error

	uninstalled []string
	shortcuts   []string
	shortcutErr error
	next        int
	// onRemove runs as the library is asked to forget a game, before it does.
	onRemove func()
	// onGetGames runs as the library is asked for its games, before it answers.
	onGetGames func()
}

func (f *fakeRegistrar) CreateShortcut(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shortcutErr != nil {
		return f.shortcutErr
	}
	f.shortcuts = append(f.shortcuts, id)
	return nil
}

func (f *fakeRegistrar) RegisterInstalled(ctx context.Context, g library.InstalledGame) (library.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.games = append(f.games, g)
	f.next++
	game := library.Game{
		ID:               fmt.Sprintf("game-%d", f.next),
		Title:            g.Title,
		Executable:       g.Executable,
		InstallDir:       g.InstallDir,
		SourceDownloadID: g.SourceDownloadID,
		InstallType:      g.InstallType,
		Owned:            g.Owned,
		Uninstall:        g.Uninstall,
		UninstallUnknown: g.UninstallUnknown,
	}
	f.putLocked(game)
	return game, nil
}

func (f *fakeRegistrar) RegisterEmulated(ctx context.Context, g library.InstalledImage) (library.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.imageErr != nil {
		return library.Game{}, f.imageErr
	}
	f.images = append(f.images, g)
	f.next++
	game := library.Game{
		ID:               fmt.Sprintf("game-%d", f.next),
		Title:            g.Title,
		Cover:            g.Cover,
		Executable:       g.Image,
		InstallDir:       g.InstallDir,
		SourceDownloadID: g.SourceDownloadID,
		Provenance:       g.Provenance,
		InstallType:      library.InstallTypeImage,
		Owned:            g.Owned,
		Emulation:        &library.Emulation{Platform: g.Platform},
	}
	f.putLocked(game)
	return game, nil
}

func (f *fakeRegistrar) putLocked(game library.Game) {
	if f.records == nil {
		f.records = map[string]library.Game{}
	}
	f.records[game.ID] = game
}

func (f *fakeRegistrar) put(game library.Game) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.putLocked(game)
}

func (f *fakeRegistrar) Find(id string) (library.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	game, ok := f.records[id]
	if !ok {
		return library.Game{}, errFakeNoGame
	}
	return game, nil
}

func (f *fakeRegistrar) GetGames() []library.Game {
	f.mu.Lock()
	hook := f.onGetGames
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]library.Game, 0, len(f.records))
	for _, game := range f.records {
		out = append(out, game)
	}
	return out
}

func (f *fakeRegistrar) IsRunning(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running[id]
}

func (f *fakeRegistrar) setUpdating(id string, updating bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updating == nil {
		f.updating = map[string]bool{}
	}
	f.updating[id] = updating
}

func (f *fakeRegistrar) setRunning(id string, running bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running == nil {
		f.running = map[string]bool{}
	}
	f.running[id] = running
}

func (f *fakeRegistrar) RemoveGame(id string) error {
	f.mu.Lock()
	hook := f.onRemove
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.libraryErr != nil {
		return f.libraryErr
	}
	if _, ok := f.records[id]; !ok {
		return errFakeNoGame
	}
	delete(f.records, id)
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeRegistrar) MarkUninstalled(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.libraryErr != nil {
		return f.libraryErr
	}
	game, ok := f.records[id]
	if !ok {
		return errFakeNoGame
	}
	game.Uninstalled = true
	game.SizeBytes = 0
	game.Owned = false
	game.InstallType = ""
	game.Uninstall = library.Uninstall{}
	f.records[id] = game
	f.uninstalled = append(f.uninstalled, id)
	return nil
}

// BeginRemoval refuses what library.BeginRemoval refuses for the tests that
// run on this fake: a running game, a card that no longer names dir, and files
// another card's footprint shares.
func (f *fakeRegistrar) BeginRemoval(id, dir string) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	game, ok := f.records[id]
	if !ok {
		return nil, errFakeNoGame
	}
	if f.running[id] {
		return nil, library.ErrRelocateGameRunning
	}
	if f.updating[id] {
		return nil, library.ErrGameUpdating
	}
	if dir != "" {
		if !samePath(game.InstallDir, dir) {
			return nil, library.ErrGameMoving
		}
		if shared := f.neighboursLocked(game); len(shared) > 0 {
			return nil, fmt.Errorf("%w: %s", library.ErrFolderShared, shared[0].Title)
		}
	}
	return func() {}, nil
}

func (f *fakeRegistrar) FolderNeighbours(id string) ([]library.FolderNeighbour, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	game, ok := f.records[id]
	if !ok {
		return nil, errFakeNoGame
	}
	return f.neighboursLocked(game), nil
}

func (f *fakeRegistrar) neighboursLocked(game library.Game) []library.FolderNeighbour {
	var out []library.FolderNeighbour
	for _, other := range f.records {
		if other.ID != game.ID && !other.Uninstalled && sharesFootprint(other, game.InstallDir) {
			out = append(out, library.FolderNeighbour{ID: other.ID, Title: other.Title})
		}
	}
	return out
}

func (f *fakeRegistrar) registered() []library.InstalledGame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]library.InstalledGame(nil), f.games...)
}

type fakeRunner struct {
	mu    sync.Mutex
	code  int
	err   error
	act   func(spec runSpec)
	specs []runSpec
}

func (f *fakeRunner) run(_ context.Context, spec runSpec) (int, error) {
	f.mu.Lock()
	f.specs = append(f.specs, spec)
	act, code, err := f.act, f.code, f.err
	f.mu.Unlock()
	if act != nil {
		act(spec)
	}
	return code, err
}

func (f *fakeRunner) calls() []runSpec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]runSpec(nil), f.specs...)
}

func newTestSettings(t *testing.T) *settings.Service {
	t.Helper()
	svc, err := settings.NewServiceAt(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatalf("new settings service: %v", err)
	}
	if _, err := svc.SetupLibrary(t.TempDir()); err != nil {
		t.Fatalf("setup library: %v", err)
	}
	return svc
}

func testSettingsService(t *testing.T, s *Service) *settings.Service {
	t.Helper()
	set, ok := s.settings.(*settings.Service)
	if !ok || set == nil {
		t.Fatalf("test needs writable settings, got %T", s.settings)
	}
	return set
}

func setCleanupPolicy(t *testing.T, s *Service, policy string) {
	t.Helper()
	cfg := s.settings.GetSettings()
	cfg.InstallCleanupPolicy = policy
	if err := testSettingsService(t, s).SaveSettings(cfg); err != nil {
		t.Fatalf("save settings: %v", err)
	}
}

func newTestService(t *testing.T) (*Service, *fakeDownloads, *fakeRegistrar) {
	t.Helper()
	s := mustServiceAt(t, t.TempDir())
	s.settings = newTestSettings(t)
	downloads := newFakeDownloads()
	registrar := &fakeRegistrar{}
	s.downloads = downloads
	s.library = registrar
	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return s, downloads, registrar
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ticker.C:
			if cond() {
				return
			}
		case <-timeout.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// waitJobDone ждёт, пока горутина установки не снимет свою запись из s.jobs.
// waitStatus для этого недостаточно: терминальный статус публикуется внутри
// run, а endJob выполняется отложенно уже после его возврата, поэтому тест,
// который сразу за статусом дёргает Retry или Start, попадает в это окно и
// получает errUnavailable.
func (s *Service) waitJobDone(t *testing.T, id string) {
	t.Helper()
	waitFor(t, "install job to be released", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.jobs[id] == nil
	})
}

func (s *Service) waitStatus(t *testing.T, id string, want Status) Installation {
	t.Helper()
	var last Installation
	defer func() {
		if t.Failed() {
			t.Logf("last installation status for %s: %s, error %q", id, last.Status, last.Error)
		}
	}()
	waitFor(t, string(want)+" status", func() bool {
		item, ok := s.snapshot(id)
		if !ok {
			return false
		}
		last = item
		return item.Status == want
	})
	return last
}

func portableSource(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	mkFile(t, filepath.Join(dir, name+".exe"), 256<<10)
	mkFile(t, filepath.Join(dir, "data", "content.pak"), 4096)
	return dir
}

func mustServiceAt(t testing.TB, dir string) *Service {
	t.Helper()
	s, err := newServiceAt(dir, nil)
	if err != nil {
		t.Fatalf("new install service at %s: %v", dir, err)
	}
	// Настоящая подготовка окружения на macOS заводит бутыль CrossOver:
	// секунды и сотни мегабайт на каждую установку. Тестам этого не нужно, а
	// оставлять после прогона настоящие бутыли на машине разработчика нельзя.
	s.prepareRuntime = func(context.Context, string, string) error { return nil }
	s.releaseRuntime = func(string) error { return nil }
	return s
}

func TestNewServiceAtWiresRunner(t *testing.T) {
	s := mustServiceAt(t, t.TempDir())
	if s.runner == nil {
		t.Fatal("runner = nil, want a wired runner")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	completed := time.Now().Truncate(time.Second)
	items := []Installation{{
		ID:          "a",
		DownloadID:  "d1",
		Name:        "Game",
		Type:        TypePortable,
		Status:      StatusCompleted,
		Mode:        ModeCopy,
		Destination: filepath.Join(dir, "Game"),
		Executable:  filepath.Join(dir, "Game", "Game.exe"),
		Candidates:  []Candidate{{Path: "a.exe", Score: 42}},
		StartedAt:   completed,
		CompletedAt: &completed,
	}}

	st := newStore(dir)
	if err := st.save(items); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := st.load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("loaded %d items", len(loaded))
	}
	got := loaded[0]
	if got.ID != "a" || got.Type != TypePortable || got.Mode != ModeCopy {
		t.Fatalf("got %+v", got)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].Score != 42 {
		t.Fatalf("candidates = %+v", got.Candidates)
	}
	if got.CompletedAt == nil || !got.CompletedAt.Equal(completed) {
		t.Fatalf("completedAt = %v", got.CompletedAt)
	}
}

func TestPortableInstallCompletes(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	source := portableSource(t, root, "Game")
	downloads.add("d1", "Game", root)

	info, err := s.InspectDownload("d1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Plan.Type != TypePortable {
		t.Fatalf("type = %s", info.Plan.Type)
	}
	if info.RequiredBytes <= 0 {
		t.Fatal("required bytes not estimated")
	}

	dest := filepath.Join(t.TempDir(), "Games", "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	done := s.waitStatus(t, item.ID, StatusCompleted)
	if done.Executable != filepath.Join(dest, "Game.exe") {
		t.Fatalf("executable = %q", done.Executable)
	}
	if done.GameID != "game-1" {
		t.Fatalf("game id = %q", done.GameID)
	}
	if !exists(filepath.Join(dest, "data", "content.pak")) {
		t.Fatal("payload not installed")
	}
	if !exists(filepath.Join(source, "Game.exe")) {
		t.Fatal("copy mode removed the source")
	}
	if exists(dest + partialSuffix) {
		t.Fatal("partial dir left behind")
	}
	games := registrar.registered()
	if len(games) != 1 || games[0].InstallDir != dest || games[0].SourceDownloadID != "d1" {
		t.Fatalf("registered = %+v", games)
	}
}

func TestInstallUsesParsedTitle(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	portableSource(t, root, "Startup Company")
	downloads.add("d1", "Startup Company v11.04.2023.rar", root)

	info, err := s.InspectDownload("d1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if filepath.Base(info.Plan.Destination) != "Startup Company" {
		t.Fatalf("destination = %q", info.Plan.Destination)
	}

	item, err := s.Start("d1", StartOptions{Destination: info.Plan.Destination, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if item.Name != "Startup Company" {
		t.Fatalf("name = %q", item.Name)
	}
	s.waitStatus(t, item.ID, StatusCompleted)
	games := registrar.registered()
	if len(games) != 1 || games[0].Title != "Startup Company" {
		t.Fatalf("registered = %+v", games)
	}
}

func TestInstallPrefersCatalogTitle(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	portableSource(t, root, "DRIVERally")
	downloads.add("d1", "setup drive rally 1.5 1 (93251)", root)
	downloads.mu.Lock()
	d := downloads.items["d1"]
	d.Origin = download.Origin{ReleaseID: "rel-1", SourceID: "src-1", GameID: "canon-1"}
	downloads.items["d1"] = d
	downloads.mu.Unlock()

	s.SetTitleResolver(func(origin download.Origin) string {
		if origin.GameID != "canon-1" {
			return ""
		}
		return "#DRIVE Rally"
	})

	info, err := s.InspectDownload("d1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Name != "#DRIVE Rally" {
		t.Fatalf("plan name = %q", info.Name)
	}
	if filepath.Base(info.Plan.Destination) != "#DRIVE Rally" {
		t.Fatalf("destination = %q", info.Plan.Destination)
	}

	item, err := s.Start("d1", StartOptions{Destination: info.Plan.Destination, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if item.Name != "#DRIVE Rally" {
		t.Fatalf("name = %q", item.Name)
	}
	s.waitStatus(t, item.ID, StatusCompleted)
	games := registrar.registered()
	if len(games) != 1 || games[0].Title != "#DRIVE Rally" {
		t.Fatalf("registered = %+v, want the catalog title", games)
	}
}

func TestInstallFallsBackToDownloadNameWithoutResolver(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	portableSource(t, root, "Game")
	downloads.add("d1", "Game", root)
	s.SetTitleResolver(func(download.Origin) string { return "   " })

	dest := filepath.Join(t.TempDir(), "Games", "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if item.Name != "Game" {
		t.Fatalf("name = %q", item.Name)
	}
	s.waitStatus(t, item.ID, StatusCompleted)
	games := registrar.registered()
	if len(games) != 1 || games[0].Title != "Game" {
		t.Fatalf("registered = %+v, want the parsed download name", games)
	}
}

func TestGameTitle(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"Startup Company v11.04.2023.rar", "Startup Company"},
		{"Startup.Company.v1.10-CODEX.zip", "Startup Company"},
		{"Game", "Game"},
		{"v1.2.3", "v1.2.3"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := gameTitle(tc.raw); got != tc.want {
			t.Fatalf("gameTitle(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestInstallDeletesDownloadDataByDefault(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	portableSource(t, root, "Game")
	downloads.add("d1", "Game", root)

	dest := filepath.Join(t.TempDir(), "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	s.waitStatus(t, item.ID, StatusCompleted)
	waitFor(t, "download data removed", func() bool {
		return len(downloads.deletedIDs()) == 1
	})
	if got := downloads.deletedIDs()[0]; got != "d1" {
		t.Fatalf("removed = %q", got)
	}
}

func TestApplyCleanupPolicy(t *testing.T) {
	cases := []struct {
		name    string
		policy  string
		seeding bool
		want    bool
	}{
		{name: "delete removes data", policy: settings.CleanupDelete, want: true},
		{name: "delete keeps seeding data", policy: settings.CleanupDelete, seeding: true},
		{name: "keep leaves data", policy: settings.CleanupKeep},
		{name: "ask leaves data", policy: settings.CleanupAsk},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, downloads, _ := newTestService(t)
			downloads.add("d1", "Game", t.TempDir())
			if tc.seeding {
				downloads.setSeeding("d1", true)
			}
			s.applyCleanup(settings.Settings{InstallCleanupPolicy: tc.policy}, "d1")
			if got := len(downloads.deletedIDs()) == 1; got != tc.want {
				t.Fatalf("removed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestInstallKeepsDownloadProvenance(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	portableSource(t, root, "Game")
	cat, err := catalog.NewServiceAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cat.AddGame(catalog.Game{ID: "canon-1", Title: "Game", ExternalIDs: catalog.ExternalIDs{IGDB: "20"}}); err != nil {
		t.Fatal(err)
	}
	src, err := sources.NewServiceAt(t.TempDir(), cat)
	if err != nil {
		t.Fatal(err)
	}
	if err = src.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := src.ServiceShutdown(); err != nil {
			t.Error(err)
		}
	})
	feedPath := filepath.Join(t.TempDir(), "feed.json")
	if err = os.WriteFile(feedPath, []byte(`{"version":1,"name":"Install flow fixture","downloads":[{"title":"Game v1.0 [Папка игры]","distributionId":"game-fitgirl","uploadDate":"2026-09-09T12:00:00Z","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	added, err := src.AddSourceFile(feedPath)
	if err != nil {
		t.Fatal(err)
	}
	groups := src.GetReleasesForGame("canon-1")
	if len(groups) != 1 {
		t.Fatalf("catalog release groups %+v", groups)
	}
	request, err := src.PrepareDownload(groups[0].Release.ID)
	if err != nil {
		t.Fatal(err)
	}
	if request.SourceID != added.ID {
		t.Fatal("selected source lost")
	}
	s.SetTitleResolver(func(origin download.Origin) string { return cat.TitleOf(origin.GameID) })
	downloads.add("d1", "Game", root)
	downloads.mu.Lock()
	d := downloads.items["d1"]
	uploadedAt := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	d.Origin = download.Origin{ReleaseID: request.ReleaseID, SourceID: request.SourceID, DistributionID: request.DistributionID, ReleaseUploadedAt: request.ReleaseUploadedAt, GameID: request.GameID, Version: request.Version}
	downloads.items["d1"] = d
	downloads.mu.Unlock()

	dest := filepath.Join(t.TempDir(), "Games", "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if item.Origin.ReleaseID != request.ReleaseID {
		t.Fatalf("installation origin = %+v", item.Origin)
	}

	s.waitStatus(t, item.ID, StatusCompleted)
	games := registrar.registered()
	if len(games) != 1 {
		t.Fatalf("registered = %+v", games)
	}
	if games[0].ReleaseID != request.ReleaseID || games[0].SourceID != request.SourceID || games[0].DistributionID != "game-fitgirl" ||
		games[0].ReleaseUploadedAt == nil || !games[0].ReleaseUploadedAt.Equal(uploadedAt) || games[0].CanonicalGameID != "canon-1" || games[0].Version != request.Version {
		t.Fatalf("registered game = %+v, want provenance from the download", games[0])
	}
}

func TestPortableMoveIsForcedToCopyWhileSeeding(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	source := portableSource(t, root, "Game")
	downloads.add("d1", "Game", root)
	downloads.mu.Lock()
	d := downloads.items["d1"]
	d.Seeding = true
	downloads.items["d1"] = d
	downloads.mu.Unlock()

	dest := filepath.Join(t.TempDir(), "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeMove})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if item.Mode != ModeCopy {
		t.Fatalf("mode = %q, want copy", item.Mode)
	}
	s.waitStatus(t, item.ID, StatusCompleted)
	if !exists(filepath.Join(source, "Game.exe")) {
		t.Fatal("seeding source was moved away")
	}
}

func TestArchiveInstallCompletes(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := strings.Repeat("g", 200<<10)
	writeZip(t, filepath.Join(dir, "game.zip"), []zipEntry{
		{name: "Game/Game.exe", data: []byte(payload)},
		{name: "Game/data/content.pak", data: []byte("assets")},
	})
	downloads.add("d1", "Game", root)

	info, err := s.InspectDownload("d1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Plan.Type != TypeArchiveZip {
		t.Fatalf("type = %s", info.Plan.Type)
	}

	dest := filepath.Join(t.TempDir(), "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	done := s.waitStatus(t, item.ID, StatusCompleted)
	if done.Executable != filepath.Join(dest, "Game.exe") {
		t.Fatalf("executable = %q", done.Executable)
	}
	if exists(dest + partialSuffix) {
		t.Fatal("partial dir left behind")
	}
	if len(registrar.registered()) != 1 {
		t.Fatalf("registered = %+v", registrar.registered())
	}
}

func TestArchiveInstallDropsWrapperDir(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Startup.Company.v1.10-RELEASE")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := strings.Repeat("g", 200<<10)
	writeZip(t, filepath.Join(dir, "Startup.Company.v1.10-RELEASE.zip"), []zipEntry{
		{name: "release.nfo", data: []byte("scene")},
		{name: "Startup Company/Startup Company.exe", data: []byte(payload)},
		{name: "Startup Company/data/content.pak", data: []byte("assets")},
	})
	downloads.add("d1", "Startup.Company.v1.10-RELEASE", root)

	dest := filepath.Join(t.TempDir(), "Startup Company")
	item, err := s.Start("d1", StartOptions{Destination: dest})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	done := s.waitStatus(t, item.ID, StatusCompleted)
	if done.Executable != filepath.Join(dest, "Startup Company.exe") {
		t.Fatalf("executable = %q", done.Executable)
	}
	if !exists(filepath.Join(dest, "data", "content.pak")) {
		t.Fatal("payload not installed at the destination root")
	}
	if exists(filepath.Join(dest, "Startup Company")) {
		t.Fatal("wrapper dir kept")
	}
	if exists(dest + partialSuffix) {
		t.Fatal("partial dir left behind")
	}
}

func TestCancelDuringExtractionKeepsDestination(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	chunk := []byte(strings.Repeat("z", 512<<10))
	entries := make([]zipEntry, 0, 120)
	for i := 0; i < 120; i++ {
		entries = append(entries, zipEntry{name: "Game/part" + strconv.Itoa(i) + ".bin", data: chunk})
	}
	writeZip(t, filepath.Join(dir, "game.zip"), entries)
	downloads.add("d1", "Game", root)

	dest := filepath.Join(t.TempDir(), "Game")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	item, err := s.Start("d1", StartOptions{Destination: dest})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waitFor(t, "extraction to start", func() bool {
		got, ok := s.snapshot(item.ID)
		return ok && got.Status == StatusExtracting && exists(dest+partialSuffix)
	})
	if err := s.Cancel(item.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	s.waitStatus(t, item.ID, StatusCancelled)
	waitFor(t, "partial dir removal", func() bool { return !exists(dest + partialSuffix) })
	if !exists(dest) {
		t.Fatal("pre-existing destination was removed")
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 0 {
		t.Fatalf("destination contents = %v (%v)", entries, err)
	}
}

func TestStartRefusesWithoutDiskSpace(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	portableSource(t, root, "Game")
	downloads.add("d1", "Game", root)
	s.freeSpace = func(string) (platform.StorageInfo, error) {
		return platform.StorageInfo{FreeBytes: 1024}, nil
	}

	dest := filepath.Join(t.TempDir(), "Game")
	if _, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy}); err == nil {
		t.Fatal("expected disk space error")
	} else if !strings.Contains(err.Error(), "недостаточно места") {
		t.Fatalf("error = %v", err)
	}
	if got := s.List(); len(got) != 0 {
		t.Fatalf("installations = %+v", got)
	}
	if exists(dest) {
		t.Fatal("destination created despite refusal")
	}
}

func TestStartRejectsUnknownType(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	mkText(t, filepath.Join(dir, "readme.txt"), "nothing useful")
	downloads.add("d1", "Game", root)

	if _, err := s.Start("d1", StartOptions{Destination: filepath.Join(t.TempDir(), "Game")}); !errors.Is(err, errUnknownType) {
		t.Fatalf("error = %v, want %v", err, errUnknownType)
	}
}

func TestTransientRecordsBecomeInterrupted(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(t.TempDir(), "Game")
	partial := dest + partialSuffix
	mkFile(t, filepath.Join(partial, "chunk.bin"), 16)

	st := newStore(dir)
	if err := st.save([]Installation{
		{ID: "a", Name: "Game", Type: TypeArchiveZip, Status: StatusExtracting, Destination: dest},
		{ID: "b", Name: "Other", Type: TypeExeInstaller, Status: StatusWaitingForUser},
	}); err != nil {
		t.Fatal(err)
	}

	s := mustServiceAt(t, dir)
	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	defer func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	}()

	items := s.List()
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Status != StatusInterrupted || items[0].Error != errInterrupted.Error() {
		t.Fatalf("first = %+v", items[0])
	}
	if items[1].Status != StatusWaitingForUser {
		t.Fatalf("second = %+v", items[1])
	}
	waitFor(t, "partial sweep", func() bool { return !exists(partial) })
}

func TestExeInstallerWaitsForConfirmation(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	mkFile(t, filepath.Join(dir, "setup.exe"), 4096)
	downloads.add("d1", "Game", root)

	programs := t.TempDir()
	installed := filepath.Join(programs, "MyGame")
	s.roots = []string{programs}
	s.runner = &fakeRunner{act: func(runSpec) {
		mkFile(t, filepath.Join(installed, "MyGame.exe"), 512<<10)
		mkFile(t, filepath.Join(installed, "data", "content.pak"), 2048)
	}}

	item, err := s.Start("d1", StartOptions{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waiting := s.waitStatus(t, item.ID, StatusWaitingForUser)
	if len(waiting.Candidates) == 0 {
		t.Fatal("no candidates detected")
	}
	if waiting.Destination != installed {
		t.Fatalf("destination = %q, want %q", waiting.Destination, installed)
	}

	exe := filepath.Join(installed, "MyGame.exe")
	if err := s.ConfirmExecutable(item.ID, exe); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	done, _ := s.snapshot(item.ID)
	if done.Status != StatusCompleted || done.Executable != exe {
		t.Fatalf("installation = %+v", done)
	}
	games := registrar.registered()
	if len(games) != 1 || games[0].Executable != exe {
		t.Fatalf("registered = %+v", games)
	}
	runner, ok := s.runner.(*fakeRunner)
	if !ok {
		t.Fatalf("runner = %T, want *fakeRunner", s.runner)
	}
	calls := runner.calls()
	if len(calls) != 1 || calls[0].Path != filepath.Join(dir, "setup.exe") {
		t.Fatalf("runner calls = %+v", calls)
	}
}

func TestExeInstallerFailsOnExitCode(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	mkFile(t, filepath.Join(dir, "setup.exe"), 4096)
	downloads.add("d1", "Game", root)

	s.roots = []string{t.TempDir()}
	s.runner = &fakeRunner{code: 1}

	item, err := s.Start("d1", StartOptions{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	failed := s.waitStatus(t, item.ID, StatusFailed)
	if !strings.HasPrefix(failed.Error, errInstallerFail.Error()+": код 1") {
		t.Fatalf("error = %q", failed.Error)
	}
}

func TestCancelRefusedWhileInstallerRuns(t *testing.T) {
	s, downloads, _ := newTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	mkFile(t, filepath.Join(dir, "setup.exe"), 4096)
	downloads.add("d1", "Game", root)

	release := make(chan struct{})
	entered := make(chan struct{})
	s.roots = []string{t.TempDir()}
	s.runner = &fakeRunner{act: func(runSpec) {
		close(entered)
		<-release
	}}

	item, err := s.Start("d1", StartOptions{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	<-entered
	err = s.Cancel(item.ID)
	close(release)
	if !errors.Is(err, errExternalRuns) {
		t.Fatalf("error = %v, want %v", err, errExternalRuns)
	}
	s.waitStatus(t, item.ID, StatusWaitingForUser)
}

func TestRetryAfterFailure(t *testing.T) {
	s, downloads, _ := newTestService(t)
	setCleanupPolicy(t, s, settings.CleanupKeep)
	root := t.TempDir()
	source := portableSource(t, root, "Game")
	downloads.add("d1", "Game", root)

	dest := filepath.Join(t.TempDir(), "Game")
	item, err := s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	s.waitStatus(t, item.ID, StatusCompleted)
	s.waitJobDone(t, item.ID)

	s.mu.Lock()
	stored := s.findLocked(item.ID)
	stored.Status = StatusFailed
	stored.Error = "boom"
	stored.Executable = ""
	s.mu.Unlock()
	if err := os.RemoveAll(dest); err != nil {
		t.Fatal(err)
	}

	if err := s.Retry(item.ID); err != nil {
		t.Fatalf("retry: %v", err)
	}
	again := s.waitStatus(t, item.ID, StatusCompleted)
	if again.Error != "" {
		t.Fatalf("error = %q", again.Error)
	}
	if !exists(filepath.Join(source, "Game.exe")) {
		t.Fatal("source lost on retry")
	}
}

func TestDismissRemovesRecordAndPartial(t *testing.T) {
	s, _, _ := newTestService(t)
	dest := filepath.Join(t.TempDir(), "Game")
	partial := dest + partialSuffix
	mkFile(t, filepath.Join(partial, "chunk.bin"), 8)
	mkFile(t, filepath.Join(dest, "keep.txt"), 8)

	s.mu.Lock()
	s.items = append(s.items, &Installation{
		ID:          "a",
		Name:        "Game",
		Type:        TypeArchiveZip,
		Status:      StatusFailed,
		Destination: dest,
	})
	s.mu.Unlock()

	if err := s.Dismiss("a"); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	if got := s.List(); len(got) != 0 {
		t.Fatalf("items = %+v", got)
	}
	waitFor(t, "partial removal", func() bool { return !exists(partial) })
	if !exists(filepath.Join(dest, "keep.txt")) {
		t.Fatal("destination contents removed")
	}
}

func TestDismissRejectsActiveInstall(t *testing.T) {
	s, _, _ := newTestService(t)
	s.mu.Lock()
	s.items = append(s.items, &Installation{ID: "a", Name: "Game", Status: StatusWaitingForUser})
	s.mu.Unlock()
	if err := s.Dismiss("a"); !errors.Is(err, errUnavailable) {
		t.Fatalf("error = %v, want %v", err, errUnavailable)
	}
}

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{
		`Game: The/Best*Edition`: "Game The Best Edition",
		"  spaced   out  ":       "spaced out",
		`???`:                    "Game",
		"trailing.":              "trailing",
	}
	for input, want := range cases {
		if got := sanitizeName(input); got != want {
			t.Fatalf("sanitizeName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestProposeDestinationAvoidsCollision(t *testing.T) {
	s := mustServiceAt(t, t.TempDir())
	games := t.TempDir()
	mkFile(t, filepath.Join(games, "Game", "taken.txt"), 4)

	got, err := s.proposeDestination(games, "Game")
	if err != nil || got != filepath.Join(games, "Game (2)") {
		t.Fatalf("destination = %q, %v", got, err)
	}
}

// Подготовка окружения обязана быть подменяемой: иначе прогон тестов на
// macOS создаёт настоящие бутыли CrossOver. Проверяем, что поле вообще есть
// и по умолчанию заполнено.
func TestNewServiceAtWiresRuntimePreparation(t *testing.T) {
	s, err := newServiceAt(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("new install service: %v", err)
	}
	if s.prepareRuntime == nil {
		t.Fatal("prepareRuntime = nil, want a wired preparation step")
	}
}
