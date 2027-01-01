package download

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"typhon/internal/account"
	"typhon/internal/download/torrentpath"
	"typhon/internal/handoffgate"
	"typhon/internal/platform"
	"typhon/internal/storage"

	// classicio must be initialized before anacrolix storage reads
	// TORRENT_STORAGE_DEFAULT_FILE_IO: mmap file IO never releases mappings,
	// which keeps files locked on Windows.
	_ "typhon/internal/download/classicio"
	"typhon/internal/history"
	"typhon/internal/settings"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"

	"github.com/anacrolix/torrent/metainfo"
	tstorage "github.com/anacrolix/torrent/storage"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventAdded     = "download:added"
	EventUpdated   = "download:updated"
	EventProgress  = "download:progress"
	EventCompleted = "download:completed"
	EventFailed    = "download:failed"
	EventRemoved   = "download:removed"
	EventDegraded  = "download:degraded"
	EventReordered = "download:reordered"

	tickInterval    = 250 * time.Millisecond
	persistInterval = 5 * time.Second
)

// DegradedStatus is the EventDegraded payload, the same shape as the other
// services' degraded events: the frontend learns about a refused or failed
// write of the list only through it. Code is the uierr code the window words
// the notice by; Message is the technical cause.
type DegradedStatus = storage.DegradedStatus

// stallAfter is a var so tests can shrink the grace period instead of
// sleeping for it.
var stallAfter = 2 * time.Minute

var ErrNotFound = uierr.New("download.not_found", "загрузка не найдена")

var (
	errSelectionLost     = uierr.New("download.selection_lost", "выбор файлов потерян: без него нельзя понять, что скачивать")
	errMetainfoNotSaved  = uierr.New("download.metainfo_not_saved", "не удалось сохранить torrent-файл: загрузку нельзя будет восстановить после перезапуска")
	errRootUnknown       = uierr.New("download.root_unknown", "не удалось определить папку загрузки, данные не удалены")
	errNotFound          = ErrNotFound
	errUnavailable       = uierr.New("download.unavailable", "недоступно для этой загрузки")
	errNoClient          = uierr.New("download.no_client", "торрент-клиент недоступен")
	errNoMetadata        = uierr.New("download.no_metadata", "не удалось получить метаданные торрента")
	errNoRestore         = uierr.New("download.restore_failed", restoreFailedMessage)
	errSeeding           = uierr.New("download.seeding", "не удалось остановить раздачу перед удалением")
	errBadSizes          = uierr.New("download.bad_sizes", "недопустимые размеры файлов в торренте")
	errNoFreeSpace       = uierr.New("download.no_free_space", "не удалось определить свободное место на диске")
	errNotEnoughSpace    = uierr.New("download.not_enough_space", "недостаточно места на диске")
	errDiskWriteFailed   = uierr.New("download.disk_write_failed", "ошибка записи на диск")
	errEmptySource       = uierr.New("download.empty_source", "укажите magnet-ссылку или torrent-файл")
	errDuplicateDownload = uierr.New("download.duplicate_download", "эта загрузка уже добавлена")
	errInvalidMagnet     = uierr.New("download.invalid_magnet", "некорректная magnet-ссылка")
	errTorrentReadFailed = uierr.New("download.torrent_read_failed", "не удалось прочитать torrent-файл")
	errMetadataRequired  = uierr.New("download.metadata_required", "сначала получите метаданные торрента")
	errEmptyDestination  = uierr.New("download.empty_destination", "укажите папку назначения")
	errDestPermission    = uierr.New("download.destination_permission", "нет доступа к папке назначения")
	errDestUnavailable   = uierr.New("download.destination_unavailable", "папка назначения недоступна")
	errNoFilesSelected   = uierr.New("download.no_files_selected", "не выбрано ни одного файла")
	errAddTorrentFailed  = uierr.New("download.add_torrent_failed", "не удалось добавить торрент")
	errDeleting          = uierr.New("download.deleting", "данные этой загрузки уже удаляются")
	errDataLeft          = uierr.New("download.data_left", "запись удалена, но файлы остались на диске")
	errSaveFailed        = uierr.New("download.save_failed", "не удалось сохранить список загрузок")
	errStateUnread       = uierr.New("download.state_unread", "список загрузок не прочитан, запись отменена, чтобы не затереть файл")
)

type jobState struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type settingsSource interface {
	GetSettings() settings.Settings
	Subscribe(func(settings.Settings)) func()
}

type Manager struct {
	teardowns map[string]teardown

	// Queue mutations take lockQueue. Plain mu readers can inspect the
	// published items while downloads.json is being written.
	mu              sync.Mutex
	saving          chan struct{}
	settings        settingsSource
	store           *store
	metaDir         string
	pieceCompletion tstorage.PieceCompletion

	// loadErr is the reason the stored list could not be read. While it is set
	// the in-memory list is not the user's list, so nothing may be written over
	// the file: persistLocked refuses, whoever asks, shutdown included.
	loadErr error

	items    []*Download
	engines  map[string]engineTorrent
	rates    map[string]*rateState
	pending  map[string]*pending
	jobs     map[string]*jobState
	reserved map[string]reservation
	fetching map[*fetchEntry]struct{}
	promoter *partPromoter

	client          *client
	max             int
	rateCfg         settings.Settings
	gamesRunning    bool
	playShown       PlayThrottleState
	onCompleted     func(Download)
	onOutcome       func(Download)
	originCheck     func(Origin) error
	onStarted       func(Download)
	onGone          func(string)
	usageRecorder   func(usagestats.Event)
	historyRecorder func(history.Record) error
	deleteGuard     func(Download) error
	cleanups        []Cleanup
	cleanupErr      error
	claims          []string
	libraryMoving   bool
	repointing      bool
	admitting       int

	// scheduleBlocked is true while the download schedule has no open window;
	// scheduleMinute is the minute it was last judged at. clock replaces the
	// tick time in tests.
	scheduleBlocked bool
	scheduleMinute  time.Time
	clock           func() time.Time

	ctx         context.Context
	cancel      context.CancelFunc
	closing     bool
	wg          sync.WaitGroup
	unsubscribe func()
	lastPersist time.Time
	degraded    DegradedStatus

	// netMu serializes the changes of the client; it is taken before mu and
	// never while holding it. Everything below except the hooks is guarded by
	// mu. gen counts the clients the manager has had, so that work started on
	// one client can tell that it is over.
	netMu sync.Mutex
	// saveMu orders the writes of the proxy store and guards typedPass. It is
	// taken before passMu and never under mu: the store is a keychain call.
	saveMu       sync.Mutex
	typedPass    *pendingPass
	passMu       sync.Mutex
	passCache    *proxySecret
	passGen      uint64
	verified     map[string]bool
	netState     NetworkState
	startErr     error
	switching    bool
	netActive    *netPlan
	netKey       netKey
	netKick      chan struct{}
	netInterval  time.Duration
	netEnv       netEnv
	buildClient  clientBuilder
	proxyStore   account.CredentialStore
	resume       *resumeSet
	gen          uint64
	clientCtx    context.Context
	clientCancel context.CancelFunc
}

func NewManager(settingsService settingsSource) (*Manager, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	m, err := newManagerAt(dir, settingsService)
	if err != nil {
		return nil, err
	}
	store, err := account.NewNamedCredentialStore(proxyStoreName)
	if err != nil {
		if cerr := m.closePieceCompletion(); cerr != nil {
			slog.Error("close piece completion db", "error", cerr)
		}
		return nil, fmt.Errorf("open proxy credential store: %w", err)
	}
	m.proxyStore = store
	return m, nil
}

func (m *Manager) closePieceCompletion() error {
	m.mu.Lock()
	pc := m.pieceCompletion
	m.pieceCompletion = nil
	m.mu.Unlock()
	if pc == nil {
		return nil
	}
	return pc.Close()
}

// reopenPieceCompletion reads the record of finished pieces again before any
// torrent client uses it. The constructor opened it, and in a successor of a
// seamless update that was while the old launcher still downloaded and later
// flushed its own record on the way out; the copy read back then would be
// written over that one. Nothing has marked a piece since the constructor (no
// client exists yet), so closing the first copy writes nothing.
func (m *Manager) reopenPieceCompletion() error {
	if err := m.closePieceCompletion(); err != nil {
		return fmt.Errorf("close piece completion db: %w", err)
	}
	completion, err := openPieceCompletion(m.metaDir)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.pieceCompletion = completion
	m.mu.Unlock()
	return nil
}

func newManagerAt(dir string, settingsService settingsSource) (*Manager, error) {
	if dir == "" {
		return nil, errors.New("downloads path unavailable")
	}
	m := &Manager{
		settings: platform.OptionalService(settingsService),
		store:    newStore(dir),
		engines:  map[string]engineTorrent{},
		rates:    map[string]*rateState{},
		pending:  map[string]*pending{},
		jobs:     map[string]*jobState{},
		reserved: map[string]reservation{},
		fetching: map[*fetchEntry]struct{}{},
		promoter: newPartPromoter(),

		netKick:     make(chan struct{}, 1),
		netInterval: netPollInterval,
		netEnv:      systemNetEnv(),
		buildClient: newClient,
	}
	m.metaDir = filepath.Join(dir, "meta")
	completion, err := openPieceCompletion(m.metaDir)
	if err != nil {
		return nil, err
	}
	m.pieceCompletion = completion
	m.rateCfg = m.config()
	m.max = maxActive(m.config())
	return m, nil
}

func (m *Manager) config() settings.Settings {
	if m.settings == nil {
		return settings.Defaults()
	}
	return m.settings.GetSettings()
}

func maxActive(cfg settings.Settings) int {
	if cfg.MaxActiveDownloads < 1 {
		return 1
	}
	if cfg.MaxActiveDownloads > 10 {
		return 10
	}
	return cfg.MaxActiveDownloads
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (m *Manager) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "download", func() error { return m.startService(ctx, opts) })
}

func (m *Manager) startService(ctx context.Context, _ application.ServiceOptions) error {
	if err := m.reopenPieceCompletion(); err != nil {
		return err
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	m.lockQueue()
	m.ctx, m.cancel = runCtx, cancelRun
	cfg := m.config()
	m.max = maxActive(cfg)
	m.rateCfg = cfg
	m.refreshScheduleLocked(m.scheduleTime(time.Now()))
	m.netKey = netKeyOf(cfg)
	// Until the route is checked nothing may start, and a window that asks
	// meanwhile should be told the network is not ready, not that no client
	// exists.
	m.netState = checkingState(cfg.NetworkMode)
	if err := m.loadLocked(); err != nil {
		cancel := m.cancel
		m.cancel = nil
		m.mu.Unlock()
		cancel()
		return err
	}
	known := make(map[string]bool, len(m.items))
	for _, d := range m.items {
		known[strings.ToLower(d.InfoHash)] = true
	}
	m.store.sweepMetainfo(known)
	m.mu.Unlock()

	// The first check is bounded so a proxy that swallows connections cannot
	// hold the launcher's start; the monitor repeats it as soon as it runs.
	startCtx, cancelStart := context.WithTimeout(runCtx, startupNetworkLimit)
	m.reconcileNetwork(startCtx)
	cancelStart()

	m.lockQueue()
	started := m.client != nil
	if !started {
		m.resume = &resumeSet{all: true, ids: map[string]resumeEntry{}}
	}
	m.mu.Unlock()
	if !started {
		m.kickNetwork()
	}

	if m.settings != nil {
		m.unsubscribe = m.settings.Subscribe(m.applySettings)
	}
	if started {
		m.wg.Add(1)
		go m.restore()
	}
	m.wg.Add(2)
	go m.tick()
	go m.netMonitor(runCtx)
	return nil
}

func (m *Manager) ServiceShutdown() error {
	if !handoffgate.Stopping("download") {
		return nil
	}
	m.lockQueue()
	m.closing = true
	cancel := m.cancel
	cancelClient := m.clientCancel
	unsubscribe := m.unsubscribe
	m.mu.Unlock()

	if unsubscribe != nil {
		unsubscribe()
	}
	if cancel != nil {
		cancel()
	}
	// The client's context does not descend from the manager's, so the jobs
	// that run under it have to be told to stop as well, or the wait below
	// would sit out a recheck or a metadata wait.
	if cancelClient != nil {
		cancelClient()
	}
	m.wg.Wait()

	m.lockQueue()
	var persistErr error
	// Without a start the list was never read (startService sets ctx before
	// it loads), and saving the empty one would replace the user's.
	if m.ctx != nil {
		persistErr = m.persistLocked()
	}
	cl := m.client
	m.client = nil
	m.clientCtx, m.clientCancel = nil, nil
	pc := m.pieceCompletion
	m.pieceCompletion = nil
	m.mu.Unlock()

	if cl != nil {
		cl.close()
	}
	if pc != nil {
		if err := pc.Close(); err != nil {
			slog.Error("close piece completion db", "error", err)
		}
	}
	if persistErr != nil {
		return fmt.Errorf("shut down downloads: %w", persistErr)
	}
	return nil
}

func (m *Manager) loadLocked() error {
	records, err := m.store.load()
	if err != nil {
		m.loadErr = err
		return err
	}
	m.loadErr = nil
	cleanups, cleanupErr := m.store.loadCleanups()
	m.cleanups, m.cleanupErr = cleanups, cleanupErr
	if cleanupErr != nil {
		slog.Error("read download cleanup list, deletions of download data are refused", "error", cleanupErr)
	}
	for _, r := range records {
		d := fromRecord(r)
		m.loadFilesLocked(d)
		if occupiesSlot(d.Status) {
			d.Status = StatusQueued
		}
		d.Progress = ratio(d.Downloaded, d.Total)
		m.items = append(m.items, d)
	}
	return nil
}

// loadFilesLocked rebuilds the file list of a stored download from the cached
// torrent. When the cache is missing, unreadable or does not apply the stored
// selection, the list stays empty and the selection is held as recorded: the
// file list and the total are filled in from the torrent by settleRestored
// once its metadata is known, and nothing is widened in the meantime.
func (m *Manager) loadFilesLocked(d *Download) {
	mi, err := m.store.loadMetainfo(d.InfoHash)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("read cached torrent", "download_id", d.ID, "error", err)
		}
		return
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		slog.Warn("read info of cached torrent", "download_id", d.ID, "error", err)
		return
	}
	d.restoreRoot(&info)
	files, err := applySelection(&info, d.heldSelection)
	if err != nil {
		slog.Warn("apply stored selection", "download_id", d.ID, "error", err)
		return
	}
	d.Files = files
	d.Total = selectedTotal(files)
	d.heldSelection = nil
}

// applySelection lays a stored selection over a torrent's files. A nil
// selection names no subset and takes every file; a selection that is empty or
// points outside the torrent cannot be applied and is an error, because the
// only way out of it would be to guess what the user chose.
func applySelection(info *metainfo.Info, selected []int) ([]FileState, error) {
	if selected == nil {
		return fileStates(info, nil), nil
	}
	count := len(info.UpvertedFiles())
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: ни один файл не выбран", errSelectionLost)
	}
	for _, i := range selected {
		if i < 0 || i >= count {
			return nil, fmt.Errorf("%w: файла %d нет в торренте из %d файлов", errSelectionLost, i, count)
		}
	}
	return fileStates(info, selected), nil
}

// lockQueue returns with mu held and no queue write in flight. Writers
// wait without mu and recheck on wakeup, before inspecting any state
// used in a decision. The caller releases mu as usual.
func (m *Manager) lockQueue() {
	m.mu.Lock()
	for m.saving != nil {
		done := m.saving
		m.mu.Unlock()
		<-done
		m.mu.Lock()
	}
}

// The returned function restores the critical section. Waiting writers
// cannot run until the caller has applied the result and released mu.
func (m *Manager) beginQueueSaveLocked() func() {
	m.saving = make(chan struct{})
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		close(m.saving)
		m.saving = nil
	}
}

// Background progress, completed transfers and other irreversible changes
// stay in memory on failure. Reversible operations save a proposed queue
// first, leaving the live items, engine gates and rate samplers untouched.
func (m *Manager) persistLocked() error {
	return m.persistItemsLocked(m.items)
}

func (m *Manager) commitQueueLocked(next []*Download) error {
	if err := m.persistItemsLocked(next); err != nil {
		return err
	}
	m.items = next
	return nil
}

func (m *Manager) appendAndPersistLocked(d *Download) error {
	next := make([]*Download, len(m.items), len(m.items)+1)
	copy(next, m.items)
	return m.commitQueueLocked(append(next, d))
}

func (m *Manager) replaceAndPersistLocked(d *Download, next Download) error {
	i := slices.Index(m.items, d)
	if i < 0 {
		return errNotFound
	}
	items := slices.Clone(m.items)
	items[i] = &next
	if err := m.persistItemsLocked(items); err != nil {
		return err
	}
	*d = next
	return nil
}

// Report even failures without a waiting caller. The next successful
// save clears the degraded state.
func (m *Manager) persistItemsLocked(items []*Download) error {
	if m.ctx == nil {
		// Not started (a successor's start held back): the list was never
		// read, so whatever is in memory is not the user's list.
		return errNoClient
	}
	if m.loadErr != nil {
		m.degraded.MarkAs(m.loadErr, uierr.Code(errStateUnread))
		emit(EventDegraded, m.degraded)
		return fmt.Errorf("%w: %w", errStateUnread, m.loadErr)
	}
	records := make([]record, 0, len(items))
	for _, d := range items {
		records = append(records, toRecord(d))
	}
	finish := m.beginQueueSaveLocked()
	err := m.store.save(records)
	finish()
	if err != nil {
		m.degraded.MarkAs(err, uierr.Code(errSaveFailed))
		emit(EventDegraded, m.degraded)
		return fmt.Errorf("%w: persist downloads: %w", errSaveFailed, err)
	}
	if m.degraded.Clear() {
		emit(EventDegraded, m.degraded)
	}
	return nil
}

// emit is a var, not a plain func, so tests can swap it for a recorder:
// application.Get() returns nil outside a live wails app, which would
// otherwise make every payload the manager sends to the window
// unobservable from a unit test (in particular, that a periodic tick
// never carries Files).
var emit = platform.Emit

func (m *Manager) findLocked(id string) *Download {
	for _, d := range m.items {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (m *Manager) findByHashLocked(infoHash string) *Download {
	for _, d := range m.items {
		if strings.EqualFold(d.InfoHash, infoHash) {
			return d
		}
	}
	return nil
}

func (m *Manager) List() []Download {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Download, 0, len(m.items))
	for _, d := range m.items {
		out = append(out, snapshot(d))
	}
	return out
}

func (m *Manager) Get(id string) (Download, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return Download{}, errNotFound
	}
	return snapshot(d), nil
}

type FilePage struct {
	Total  int         `json:"total"`
	Offset int         `json:"offset"`
	Files  []FileState `json:"files"`
}

// GetFilePage snapshots a bounded range under the same lock as Get.
func (m *Manager) GetFilePage(id string, offset, limit int) (FilePage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return FilePage{}, errNotFound
	}
	total := len(d.Files)
	offset = min(max(offset, 0), total)
	count := min(max(limit, 0), 200, total-offset)
	return FilePage{Total: total, Offset: offset, Files: slices.Clone(d.Files[offset : offset+count])}, nil
}

// spawnTrackedLocked starts fn in a goroutine registered with m.wg, unless
// the manager is already closing (invariant 19): every goroutine
// ServiceShutdown might need to wait for is counted before it starts, never
// after, and none starts at all once Shutdown has begun. The caller must
// hold m.mu for the call itself; fn runs unlocked.
func (m *Manager) spawnTrackedLocked(fn func()) bool {
	if m.closing {
		return false
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		fn()
	}()
	return true
}

func (m *Manager) watchWriteErrors(id string, lt *liveTorrent) {
	lt.t.SetOnWriteChunkError(m.onWriteError(id, lt.gen))
}

func (m *Manager) onWriteError(id string, gen uint64) func(error) {
	return func(err error) {
		// A chunk that arrives after drop is refused by the closed storage; the
		// torrent is gone, so its download has nothing to fail.
		if errors.Is(err, torrentpath.ErrStorageClosed) {
			return
		}
		slog.Error("torrent write error", "download_id", id, "error", err)
		// The engine calls this from its own goroutine at an arbitrary time,
		// including possibly after ServiceShutdown has started, so the
		// spawn decision happens under m.mu (invariant 17/19): a write error
		// is exactly the moment persisting a StatusFailed is most likely to
		// matter, but it must not race Shutdown's wg.Wait.
		m.mu.Lock()
		if gen != m.gen {
			// The client that reported this was replaced; the download it
			// belonged to is queued for the new one and is not failed by it.
			m.mu.Unlock()
			return
		}
		started := m.spawnTrackedLocked(func() {
			m.markFailed(id, errDiskWriteFailed.Error(), err)
		})
		m.mu.Unlock()
		if !started {
			slog.Warn("skipped write-error handling, manager is shutting down", "download_id", id)
		}
	}
}

// mutateAndPersistLocked is for reversible changes to one Download. The
// mutation may replace fields, but must not edit slices or pointers in
// place. Keep success events with the caller so engine gating, scheduling
// and restore jobs still happen in the right order.
func (m *Manager) mutateAndPersistLocked(d *Download, what string, change func(*Download)) error {
	next := *d
	change(&next)
	if err := m.replaceAndPersistLocked(d, next); err != nil {
		emit(EventUpdated, snapshot(d))
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func (m *Manager) Pause(id string) error {
	m.lockQueue()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.Status != StatusDownloading && d.Status != StatusQueued {
		return errUnavailable
	}
	if err := m.mutateAndPersistLocked(d, "поставить загрузку на паузу", func(d *Download) {
		prepareIdle(d, StatusPaused)
	}); err != nil {
		return err
	}
	delete(m.rates, d.ID)
	// Gating the engine only after a successful persist keeps the two in
	// sync: if the write had failed, the download would still be
	// downloading on disk, and nothing here would have told the engine
	// otherwise.
	if eng := m.engines[id]; eng != nil {
		eng.disallowDownload()
		eng.disallowUpload()
	}
	emit(EventUpdated, snapshot(d))
	m.schedule()
	return nil
}

func (m *Manager) Resume(id string) error {
	m.lockQueue()
	defer m.mu.Unlock()
	if m.movingLocked() {
		return errLibraryMoving
	}
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.Status != StatusPaused && d.Status != StatusFailed {
		return errUnavailable
	}
	if m.engines[id] == nil {
		if m.offlineLocked() {
			return m.queueWhileDownLocked(d, "возобновить загрузку", false)
		}
		return m.reattachLocked(d, false)
	}
	if err := m.mutateAndPersistLocked(d, "возобновить загрузку", func(d *Download) {
		d.Status = StatusQueued
		d.Error = ""
	}); err != nil {
		return err
	}
	emit(EventUpdated, snapshot(d))
	m.schedule()
	return nil
}

func (m *Manager) ForceStart(id string) error {
	m.lockQueue()
	defer m.mu.Unlock()
	if m.movingLocked() {
		return errLibraryMoving
	}
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.Status != StatusQueued && d.Status != StatusPaused && d.Status != StatusFailed {
		return errUnavailable
	}
	eng := m.engines[id]
	if eng == nil {
		if m.offlineLocked() {
			return m.queueWhileDownLocked(d, "запустить загрузку", true)
		}
		return m.reattachLocked(d, true)
	}
	// A failed save must leave the engine idle as well as restoring the
	// queue. Otherwise a paused item can silently start transferring.
	if err := m.mutateAndPersistLocked(d, "запустить загрузку", prepareDownload); err != nil {
		return err
	}
	m.activateLocked(d, eng)
	return nil
}

//wails:ignore
func (m *Manager) SetOnCompleted(fn func(Download)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onCompleted = fn
}

//wails:ignore
func (m *Manager) SetOnStarted(fn func(Download)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStarted = fn
}

// SetOriginCheck names who validates an origin before a download starts: what
// is wrong with it would otherwise surface only when the download ends. The
// rules belong to the installer, and install imports this package.
//
//wails:ignore
func (m *Manager) SetOriginCheck(fn func(Origin) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.originCheck = fn
}

func (m *Manager) checkOrigin(origin Origin) error {
	m.mu.Lock()
	check := m.originCheck
	m.mu.Unlock()
	if check == nil {
		return nil
	}
	return check(origin)
}

// MarkImageAttempted records that the install of a console image was tried.
//
//wails:ignore
func (m *Manager) MarkImageAttempted(id string) error {
	m.lockQueue()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.ImageAttempted {
		return nil
	}
	next := *d
	next.ImageAttempted = true
	return m.replaceAndPersistLocked(d, next)
}

// SetOnOutcome reports every download that completed or failed, after its
// state is settled. It is an observer: unlike onCompleted it starts nothing
// and runs for failures too. Downloads failed in bulk because the torrent
// client could not start are not reported one by one.
//
//wails:ignore
func (m *Manager) SetOnOutcome(fn func(Download)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onOutcome = fn
}

// notifyOutcomeLocked требует удержания m.mu вызывающим.
func (m *Manager) notifyOutcomeLocked(d *Download) {
	if m.onOutcome == nil {
		return
	}
	notify, done := m.onOutcome, snapshot(d)
	m.spawnTrackedLocked(func() { notify(done) })
}

// SetOnGone reports a download that will never complete — removed, cancelled
// or failed. Whatever was set up for its completion has to be torn down, and
// onCompleted never fires for it.
//
//wails:ignore
func (m *Manager) SetOnGone(fn func(string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onGone = fn
}

// notifyGoneLocked требует удержания m.mu вызывающим.
func (m *Manager) notifyGoneLocked(id string) {
	if m.onGone == nil {
		return
	}
	notify := m.onGone
	m.spawnTrackedLocked(func() { notify(id) })
}

func (m *Manager) beginJob(ctx context.Context, id string) (context.Context, bool) {
	m.lockQueue()
	defer m.mu.Unlock()
	return m.beginJobLocked(ctx, id)
}

// beginRestoreJob is beginJob for a job made for one client. The check and the
// registration are one step under mu, the same lock teardownClient takes to
// bump the generation and collect the running jobs, so a job either is seen
// and cancelled by the teardown or sees the new generation and never starts.
func (m *Manager) beginRestoreJob(ctx context.Context, j restoreJob) (context.Context, bool) {
	m.lockQueue()
	for m.teardowns[j.id].done != nil {
		done := m.teardowns[j.id].done
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, false
		case <-done:
		}
		m.lockQueue()
	}
	defer m.mu.Unlock()
	d := m.findLocked(j.id)
	if j.gen != m.gen || m.repointing || d == nil || d.Destination != j.dest {
		return nil, false
	}
	// A manual start can overtake the startup pass, even before its own
	// restore goroutine has registered the job.
	if m.engines[j.id] != nil || (j.paused && d.Status != StatusPaused) {
		return nil, false
	}
	return m.beginJobLocked(ctx, j.id)
}

func (m *Manager) beginJobLocked(ctx context.Context, id string) (context.Context, bool) {
	if m.findLocked(id) == nil || m.jobs[id] != nil {
		return nil, false
	}
	jobCtx, cancel := context.WithCancel(ctx)
	m.jobs[id] = &jobState{cancel: cancel, done: make(chan struct{})}
	return jobCtx, true
}

func (m *Manager) endJob(id string) {
	m.lockQueue()
	job := m.jobs[id]
	delete(m.jobs, id)
	m.mu.Unlock()
	if job == nil {
		return
	}
	job.cancel()
	close(job.done)
}

func (m *Manager) MoveUp(id string) error   { return m.move(id, -1) }
func (m *Manager) MoveDown(id string) error { return m.move(id, 1) }

func (m *Manager) move(id string, step int) error {
	m.lockQueue()
	defer m.mu.Unlock()
	index := -1
	for i, d := range m.items {
		if d.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return errNotFound
	}
	if m.items[index].Status != StatusQueued {
		return errUnavailable
	}
	target := index + step
	for target >= 0 && target < len(m.items) && m.items[target].Status != StatusQueued {
		target += step
	}
	if target < 0 || target >= len(m.items) {
		return nil
	}
	next := slices.Clone(m.items)
	next[index], next[target] = next[target], next[index]
	if err := m.commitQueueLocked(next); err != nil {
		return fmt.Errorf("изменить порядок загрузок: %w", err)
	}
	emit(EventUpdated, snapshot(m.items[index]))
	emit(EventUpdated, snapshot(m.items[target]))
	// Under m.mu for the same reason as in MoveTo: the last order event to
	// leave carries the final order.
	emit(EventReordered, m.orderLocked())
	return nil
}

// MoveTo puts a queued download at position among the queued downloads in one
// write. Downloads in other states keep their places in the list: the queue is
// the order of the queued ones among themselves, which MoveUp and MoveDown step
// through as well. A position past either end goes to that end, and a move to
// the place the download already holds writes and emits nothing.
func (m *Manager) MoveTo(id string, position int) error {
	m.lockQueue()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.Status != StatusQueued {
		return errUnavailable
	}
	var slots []int
	var queued []*Download
	from := 0
	for i, item := range m.items {
		if item.Status != StatusQueued {
			continue
		}
		if item == d {
			from = len(queued)
		}
		slots = append(slots, i)
		queued = append(queued, item)
	}
	to := min(max(position, 0), len(queued)-1)
	if to == from {
		return nil
	}
	next := slices.Clone(m.items)
	queued = slices.Insert(slices.Delete(queued, from, from+1), to, d)
	for k, i := range slots {
		next[i] = queued[k]
	}
	if err := m.commitQueueLocked(next); err != nil {
		return fmt.Errorf("изменить порядок загрузок: %w", err)
	}
	// Emitted under m.mu: the hold orders two concurrent reorders, so the last
	// event to leave carries the final order.
	emit(EventReordered, m.orderLocked())
	return nil
}

func (m *Manager) orderLocked() ReorderedEvent {
	ids := make([]string, len(m.items))
	for i, d := range m.items {
		ids[i] = d.ID
	}
	return ReorderedEvent{IDs: ids}
}

func (m *Manager) schedule() {
	active := 0
	for _, d := range m.items {
		// A download held back by the schedule moves no data, so it must not
		// keep a slot from one that may run.
		if occupiesSlot(d.Status) && (d.Status != StatusDownloading || !m.schedulePausedLocked(d)) {
			active++
		}
	}
	for _, d := range m.items {
		if active >= m.max {
			return
		}
		if d.Status != StatusQueued || m.schedulePausedLocked(d) {
			continue
		}
		if m.startLocked(d) {
			active++
		}
	}
}

func (m *Manager) startLocked(d *Download) bool {
	eng := m.engines[d.ID]
	if eng == nil {
		return false
	}
	prepareDownload(d)
	m.activateLocked(d, eng)
	return true
}

func prepareDownload(d *Download) {
	d.Status = StatusDownloading
	d.Error = ""
	d.ETASeconds = -1
	d.Stalled = false
	d.StalledSince = nil
}

func (m *Manager) activateLocked(d *Download, eng engineTorrent) {
	eng.setPriorities(selectionOf(d))
	m.allowDownloadLocked(d, eng)
	m.applyUploadLocked(d, eng, m.config().UploadWhileDownloading)
	m.rates[d.ID] = newRateState()
	slog.Info("download started", "download_id", d.ID, "name", d.Name)
	emit(EventUpdated, snapshot(d))
}

func applyUpload(eng engineTorrent, allow bool) {
	if allow {
		eng.allowUpload()
		return
	}
	eng.disallowUpload()
}

func prepareIdle(d *Download, status Status) {
	d.Status = status
	d.restorePaused = false
	d.DownloadSpeed = 0
	d.UploadSpeed = 0
	d.ETASeconds = -1
	d.Stalled = false
	d.StalledSince = nil
}

func (m *Manager) idleLocked(d *Download, status Status) {
	prepareIdle(d, status)
	delete(m.rates, d.ID)
}

// Completion and failure are real even when their journal write fails.
// Keep the old queue readable during the write. Publish the outcome and
// schedule its successor in the same lock hold on both paths.
func (m *Manager) publishOutcomeLocked(d *Download, next Download) {
	if err := m.replaceAndPersistLocked(d, next); err != nil {
		*d = next
		slog.Error("persist download outcome", "download_id", d.ID, "status", d.Status, "error", err)
	}
	delete(m.rates, d.ID)
}

func (m *Manager) markFailed(id, message string, cause error) {
	m.lockQueue()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil || d.Status == StatusFailed {
		return
	}
	if eng := m.engines[id]; eng != nil {
		eng.disallowDownload()
		// A failed download is not downloading, so upload-while-downloading
		// no longer covers it; leaving upload on would keep serving data
		// from a torrent the user sees as stopped.
		eng.disallowUpload()
	}
	next := *d
	prepareIdle(&next, StatusFailed)
	next.Error = message
	m.publishOutcomeLocked(d, next)
	m.notifyGoneLocked(id)
	errorCode := usagestats.Classify(cause)
	if cause == nil {
		errorCode = usagestats.CodeUnknown
	}
	m.recordUsage(usagestats.Event{
		Type:      usagestats.TypeDownloadFailed,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID:          d.Origin.GameID,
			DurationSeconds: int64(time.Since(d.AddedAt).Seconds()),
			BytesTotal:      d.Total,
			ErrorCode:       errorCode,
		},
	})
	emit(EventFailed, snapshot(d))
	emit(EventUpdated, snapshot(d))
	m.notifyOutcomeLocked(d)
	m.schedule()
}

func (m *Manager) tick() {
	defer m.wg.Done()
	ctx := m.ctx
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.sample(ctx, now)
		}
	}
}

func (m *Manager) sample(ctx context.Context, now time.Time) {
	m.lockQueue()
	defer m.mu.Unlock()
	m.sampleScheduleLocked(now)
	changed := false
	for _, d := range m.items {
		eng := m.engines[d.ID]
		if eng == nil {
			continue
		}
		if d.Status != StatusDownloading && !seedingCompleted(d) {
			continue
		}
		before := *d
		m.updateLocked(d, eng, now)
		if d.Status == StatusDownloading && d.Total > 0 && d.Downloaded >= d.Total && m.jobs[d.ID] == nil && selectedHashed(d, eng) {
			m.idleLocked(d, StatusVerifying)
			id, dest := d.ID, d.Destination
			files := append([]FileState(nil), d.Files...)
			emit(EventUpdated, snapshot(d))
			m.spawnVerifyLocked(ctx, id, eng, dest, files)
			changed = true
			continue
		}
		if differs(&before, d) {
			emit(EventProgress, progressOf(d))
			changed = true
		}
	}
	if changed && now.Sub(m.lastPersist) >= persistInterval {
		m.lastPersist = now
		if err := m.persistLocked(); err != nil {
			// Every field this tick touched (Downloaded, speeds, Status) is
			// re-derived from the live engines on the very next tick, 250ms
			// later, regardless of whether this write lands, so there is
			// nothing meaningful to roll back; persistLocked has already
			// raised EventDegraded for the frontend to act on.
			slog.Error("persist download progress", "error", err)
		}
	}
}

func seedingCompleted(d *Download) bool {
	return d.Status == StatusCompleted && d.Seeding
}

func selectedHashed(d *Download, eng engineTorrent) bool {
	hashed := eng.filesHashed()
	for i := range d.Files {
		if !d.Files[i].Selected {
			continue
		}
		if i >= len(hashed) || !hashed[i] {
			return false
		}
	}
	return true
}

func (m *Manager) spawnVerifyLocked(ctx context.Context, id string, eng engineTorrent, dest string, files []FileState) {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.verifyCompletion(ctx, id, eng, dest, files)
	}()
}

func (m *Manager) verifyCompletion(ctx context.Context, id string, eng engineTorrent, dest string, files []FileState) {
	jobCtx, started := m.beginJob(ctx, id)
	if !started {
		return
	}
	defer m.endJob(id)

	paths := eng.filePaths(dest)
	err := m.promoter.promoteComplete(jobCtx, files, paths, eng.filesHashed())
	if err == nil {
		err = verifyFilesOnDisk(jobCtx, files, paths)
	}
	if err != nil {
		if jobCtx.Err() != nil {
			return
		}
		m.markFailed(id, err.Error(), err)
		return
	}

	m.lockQueue()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return
	}
	m.completeLocked(d)
}

func (m *Manager) updateLocked(d *Download, eng engineTorrent, now time.Time) {
	bytes := eng.fileBytes()
	var done int64
	for i := range d.Files {
		if i < len(bytes) {
			d.Files[i].BytesDone = bytes[i]
		}
		if d.Files[i].Selected {
			done += d.Files[i].BytesDone
		}
	}
	st := eng.stats()
	r := m.rates[d.ID]
	if r == nil {
		r = newRateState()
		m.rates[d.ID] = r
	}
	r.down.add(now, st.downloaded)
	r.up.add(now, st.uploaded)

	d.Downloaded = done
	d.DownloadSpeed = r.down.rate()
	d.UploadSpeed = r.up.rate()
	d.Seeders = st.seeders
	d.Peers = st.peers
	d.Progress = ratio(done, d.Total)
	d.ETASeconds = etaSeconds(d.Total-done, d.DownloadSpeed)

	updateStallLocked(d, r, done, now, m.pausedLocked(d))
}

func updateStallLocked(d *Download, r *rateState, done int64, now time.Time, gated bool) {
	if gated || r.lastChange.IsZero() || done > r.lastDownloaded {
		r.lastDownloaded = done
		r.lastChange = now
		d.Stalled = false
		d.StalledSince = nil
		return
	}
	if d.Status != StatusDownloading || d.Stalled || now.Sub(r.lastChange) < stallAfter {
		return
	}
	since := r.lastChange
	d.Stalled = true
	d.StalledSince = &since
}

func (m *Manager) completeLocked(d *Download) {
	now := time.Now()
	next := *d
	prepareIdle(&next, StatusCompleted)
	next.IgnoreSchedule = false
	next.CompletedAt = &now
	next.Progress = 1
	next.ETASeconds = 0
	next.Seeding = m.config().SeedAfterDownload
	m.publishOutcomeLocked(d, next)
	m.markVerifiedLocked(d.ID)
	if eng := m.engines[d.ID]; eng != nil {
		eng.disallowDownload()
		if d.Seeding {
			m.allowUploadLocked(d, eng)
		} else {
			m.detachEngineLocked(d.ID, eng)
		}
	}
	slog.Info("download completed", "download_id", d.ID, "name", d.Name)
	duration := int64(now.Sub(d.AddedAt).Seconds())
	var avgSpeed int64
	if duration > 0 {
		avgSpeed = d.Downloaded / duration
	}
	m.recordUsage(usagestats.Event{
		Type:      usagestats.TypeDownloadCompleted,
		Timestamp: now,
		Properties: usagestats.Properties{
			GameID:            d.Origin.GameID,
			DurationSeconds:   duration,
			BytesTotal:        d.Total,
			AverageSpeedBytes: avgSpeed,
		},
	})
	emit(EventCompleted, snapshot(d))
	emit(EventUpdated, snapshot(d))
	if m.historyRecorder != nil {
		if err := m.historyRecorder(history.Record{
			Kind:       history.KindDownloaded,
			GameID:     d.Origin.GameID,
			Title:      d.Name,
			Bytes:      d.Total,
			BytesKnown: true,
			RefID:      d.ID,
		}); err != nil {
			// completeLocked runs at the end of a background job with no
			// caller to return the error to; Record already flipped the
			// journal into a degraded state and emitted history:degraded,
			// so the user still learns about it, without failing a download
			// that actually completed.
			slog.Error("record download history", "download_id", d.ID, "error", err)
		}
	}
	if m.onCompleted != nil {
		notify, done := m.onCompleted, snapshot(d)
		m.spawnTrackedLocked(func() { notify(done) })
	}
	m.notifyOutcomeLocked(d)
	m.schedule()
}

func differs(a, b *Download) bool {
	return a.Status != b.Status ||
		a.Downloaded != b.Downloaded ||
		a.DownloadSpeed != b.DownloadSpeed ||
		a.UploadSpeed != b.UploadSpeed ||
		a.Seeders != b.Seeders ||
		a.Peers != b.Peers ||
		a.Progress != b.Progress ||
		a.Stalled != b.Stalled
}

func (m *Manager) applySettings(next settings.Settings) {
	if err := m.settlePending(next.ProxyUsername); err != nil {
		// No caller to return this to. The password stays queued and every check
		// of the proxy retries it, so the monitor is woken to put the failure
		// into the network state, where the window shows it.
		slog.Error("store the proxy password", "error", err)
		m.kickNetwork()
	}
	m.lockQueue()
	defer m.mu.Unlock()
	if key := netKeyOf(next); key != m.netKey {
		m.netKey = key
		m.clearPasswordCache()
		m.kickNetwork()
	}
	wasPaused := m.playPausedLocked()
	m.rateCfg = next
	scheduleChanged := m.refreshScheduleLocked(m.scheduleTime(time.Now()))
	m.applyRatesLocked()
	if wasPaused != m.playPausedLocked() || scheduleChanged {
		m.syncPlayLocked()
	}
	m.emitPlayStateLocked()
	m.max = maxActive(next)
	for _, d := range m.items {
		eng := m.engines[d.ID]
		if d.Status != StatusCompleted {
			// Only a running download is covered by upload-while-downloading;
			// anything queued, paused or failed keeps its engine attached and
			// must be gated off, or the toggle would never reach it.
			if eng != nil {
				m.applyUploadLocked(d, eng, next.UploadWhileDownloading && d.Status == StatusDownloading)
			}
			continue
		}
		switch {
		case !next.SeedAfterDownload:
			if d.Seeding {
				d.Seeding = false
				emit(EventUpdated, snapshot(d))
			}
			if eng == nil {
				continue
			}
			// A job in flight owns this engine; gate it off now and let
			// settleRestored detach it when the job lands, rather than
			// dropping the torrent out from under it.
			if m.jobs[d.ID] != nil {
				eng.disallowUpload()
				continue
			}
			m.detachEngineLocked(d.ID, eng)
		case eng != nil:
			if !d.Seeding {
				d.Seeding = true
				m.allowUploadLocked(d, eng)
				emit(EventUpdated, snapshot(d))
			}
		default:
			if m.client == nil && m.offlineLocked() {
				// Nothing can seed until the network is back; the download
				// keeps the wish and is restored with the client.
				if !d.Seeding {
					d.Seeding = true
					emit(EventUpdated, snapshot(d))
				}
				m.markResumeLocked(d.ID, false, false)
				continue
			}
			if d.Seeding {
				d.Seeding = false
				emit(EventUpdated, snapshot(d))
			}
			m.reseedLocked(d)
		}
	}
	if err := m.persistLocked(); err != nil {
		// This flushes Seeding flips already applied to the live engines
		// above (and already emitted individually); a settings change has
		// no caller to report a persist failure to, and re-deriving which
		// of possibly many items to roll back is not worth it when
		// persistLocked already raised EventDegraded.
		slog.Error("persist settings-driven seeding change", "error", err)
	}
	m.schedule()
}

// setStatus is false when the client the caller works for is gone: the
// teardown has parked the download by then, and a status set now would stay.
func (m *Manager) setStatus(id string, status Status, gen uint64) bool {
	m.lockQueue()
	defer m.mu.Unlock()
	if gen != m.gen {
		return false
	}
	d := m.findLocked(id)
	if d == nil {
		return true
	}
	d.restorePaused = d.restorePaused || d.Status == StatusPaused
	d.Status = status
	emit(EventUpdated, snapshot(d))
	return true
}

func (m *Manager) setSeeding(id string, seeding bool) {
	m.lockQueue()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil || d.Seeding == seeding {
		return
	}
	d.Seeding = seeding
	emit(EventUpdated, snapshot(d))
}

func newID() string {
	return storage.NewID("d")
}

// StopAndWait stops an in-place writer before its caller restores a backup.
//
//wails:ignore
func (m *Manager) StopAndWait(id string) error {
	m.lockQueue()
	if m.movingLocked() {
		m.mu.Unlock()
		return errLibraryMoving
	}
	if m.closing {
		m.mu.Unlock()
		return errUnavailable
	}
	d := m.findLocked(id)
	previous := m.teardowns[id].done
	if d == nil {
		m.mu.Unlock()
		if previous != nil {
			<-previous
		}
		return nil
	}
	if err := m.dropLocked(id); err != nil {
		m.mu.Unlock()
		return err
	}
	job := m.jobs[id]
	if job != nil {
		job.cancel()
	}
	eng := m.engines[id]
	delete(m.engines, id)
	done := m.trackTeardownLocked(d)
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer m.finishTeardown(id, done)
	if previous != nil {
		<-previous
	}
	if job != nil {
		<-job.done
	}
	if eng != nil {
		eng.drop()
	}
	emit(EventRemoved, RemovedEvent{ID: id})
	return nil
}

// StopSeeding takes one completed download out of the swarm and keeps its
// record and files, so a caller that is about to touch the files can do so
// and, if it backs out, leave the download as it was apart from the seeding.
// A seed that sync or a restart brings back later is expected.
//
//wails:ignore
func (m *Manager) StopSeeding(id string) error {
	m.lockQueue()
	var d *Download
	for {
		if m.closing {
			m.mu.Unlock()
			return errUnavailable
		}
		d = m.findLocked(id)
		if d == nil {
			m.mu.Unlock()
			return errNotFound
		}
		if d.Status != StatusCompleted {
			m.mu.Unlock()
			return nil
		}
		if done := m.teardowns[id].done; done != nil {
			m.mu.Unlock()
			<-done
			m.lockQueue()
			continue
		}
		// A restore job in flight attaches its engine when it lands, whatever
		// it was cancelled for, so the stop is decided only after it is gone.
		job := m.jobs[id]
		if job == nil {
			break
		}
		job.cancel()
		m.mu.Unlock()
		<-job.done
		m.lockQueue()
	}
	eng := m.engines[id]
	if !d.Seeding && eng == nil {
		m.mu.Unlock()
		return nil
	}
	next := *d
	next.Seeding = false
	if err := m.replaceAndPersistLocked(d, next); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("остановить раздачу: %w", err)
	}
	// Publish before unlocking: a removal during the drop must stay final.
	emit(EventUpdated, snapshot(d))
	if eng == nil {
		m.mu.Unlock()
		return nil
	}
	eng.disallowUpload()
	delete(m.engines, id)
	delete(m.rates, id)
	done := m.trackTeardownLocked(d)
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer m.finishTeardown(id, done)
	eng.drop()
	return nil
}
