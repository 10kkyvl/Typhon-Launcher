package download

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"typhon/internal/account"
	"typhon/internal/dialogtext"
	"typhon/internal/handoffgate"

	// classicio must be initialized before anacrolix storage reads
	// TORRENT_STORAGE_DEFAULT_FILE_IO: mmap file IO never releases mappings,
	// which keeps files locked on Windows.
	_ "typhon/internal/download/classicio"
	"typhon/internal/history"
	"typhon/internal/platform"
	"typhon/internal/redact"
	"typhon/internal/settings"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventAdded     = "download:added"
	eventUpdated   = "download:updated"
	eventProgress  = "download:progress"
	eventCompleted = "download:completed"
	eventFailed    = "download:failed"
	eventRemoved   = "download:removed"
	eventDegraded  = "download:degraded"
	eventReordered = "download:reordered"

	tickInterval    = 250 * time.Millisecond
	persistInterval = 5 * time.Second
)

// metadataTimeout is a var so tests can shrink the wait instead of sleeping
// through it.
var metadataTimeout = 90 * time.Second

// DegradedStatus is the eventDegraded payload, the same shape as the other
// services' degraded events: the frontend learns about a refused or failed
// write of the list only through it. Code is the uierr code the window words
// the notice by; Message is the technical cause.
type DegradedStatus struct {
	Degraded bool   `json:"degraded"`
	Message  string `json:"message"`
	Code     string `json:"code"`
}

// stallAfter is a var so tests can shrink the grace period instead of
// sleeping for it.
var stallAfter = 2 * time.Minute

const restoreFailedMessage = "не удалось восстановить загрузку"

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

type pending struct {
	torrent *liveTorrent
	source  string
}

// reservation holds an infohash between a busy check and the act that depends
// on it. discarded records a DiscardMetadata that came while a Start held the
// hash: what that Start would have left waiting is dropped instead.
type reservation struct {
	discarded bool
}

type jobState struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// fetchEntry tracks the cancel func for one in-flight FetchMetadata call,
// keyed by the source string the frontend already has (see fetching on
// Manager). id disambiguates two overlapping calls for the same exact source
// string, since context.CancelFunc values cannot be compared for equality:
// a call's own cleanup must remove only its own entry, never a newer one
// that a second, unrelated call for the same source has since registered.
type fetchEntry struct {
	id     int64
	cancel context.CancelFunc
}

type Manager struct {
	teardowns map[string]chan struct{}

	mu              sync.Mutex
	settings        *settings.Service
	store           *store
	metaDir         string
	pieceCompletion storage.PieceCompletion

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
	fetching map[string]fetchEntry
	fetchSeq int64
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

func NewManager(settingsService *settings.Service) (*Manager, error) {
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

func newManagerAt(dir string, settingsService *settings.Service) (*Manager, error) {
	if dir == "" {
		return nil, errors.New("downloads path unavailable")
	}
	m := &Manager{
		settings: settingsService,
		store:    newStore(dir),
		engines:  map[string]engineTorrent{},
		rates:    map[string]*rateState{},
		pending:  map[string]*pending{},
		jobs:     map[string]*jobState{},
		reserved: map[string]reservation{},
		fetching: map[string]fetchEntry{},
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
	m.mu.Lock()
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

	m.mu.Lock()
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
	m.mu.Lock()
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

	m.mu.Lock()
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
		d := &Download{
			ID:          r.ID,
			Name:        r.Name,
			Type:        r.Type,
			Source:      r.Source,
			InfoHash:    r.InfoHash,
			Destination: r.Destination,
			Status:      r.Status,
			Downloaded:  r.Downloaded,
			Total:       r.Total,
			ETASeconds:  -1,
			Seeding:     r.Seeding,
			Flat:        r.Flat,
			InPlace:     r.InPlace,
			root:        r.Root,
			Origin:      r.Origin,
			AddedAt:     r.AddedAt,
			CompletedAt: r.CompletedAt,
			Error:       r.Error,

			IgnoreSchedule: r.IgnoreSchedule,
			ImageAttempted: r.ImageAttempted,
		}
		if d.Type == "" {
			d.Type = TypeTorrent
		}
		m.loadFilesLocked(d, r.Selected)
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
func (m *Manager) loadFilesLocked(d *Download, selected []int) {
	d.heldSelection = slices.Clone(selected)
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
	if d.root == "" {
		d.root = info.BestName()
	}
	files, err := applySelection(&info, selected)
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

// persistLocked writes the current in-memory queue to disk. On failure it
// flips the manager into a degraded state and emits eventDegraded so the
// frontend learns about it even from call sites that have no error to return
// to (see the callers below); on success it clears that state, mirroring
// history.Service.Record. The caller decides, based on what it just mutated,
// whether to also roll that change back — persistLocked only knows about
// records, not about which Download field motivated this call.
func (m *Manager) persistLocked() error {
	if m.ctx == nil {
		// Not started (a successor's start held back): the list was never
		// read, so whatever is in memory is not the user's list.
		return errNoClient
	}
	if m.loadErr != nil {
		m.degraded = DegradedStatus{Degraded: true, Message: m.loadErr.Error(), Code: uierr.Code(errStateUnread)}
		emit(eventDegraded, m.degraded)
		return fmt.Errorf("%w: %w", errStateUnread, m.loadErr)
	}
	records := make([]record, 0, len(m.items))
	for _, d := range m.items {
		records = append(records, record{
			ID:          d.ID,
			Name:        d.Name,
			Type:        d.Type,
			Source:      d.Source,
			InfoHash:    d.InfoHash,
			Destination: d.Destination,
			Status:      d.Status,
			Selected:    selectionRecord(d),
			Downloaded:  d.Downloaded,
			Total:       d.Total,
			Seeding:     d.Seeding,
			Flat:        d.Flat,
			InPlace:     d.InPlace,
			Root:        d.root,
			Origin:      d.Origin,
			AddedAt:     d.AddedAt,
			CompletedAt: d.CompletedAt,
			Error:       d.Error,

			IgnoreSchedule: d.IgnoreSchedule,
			ImageAttempted: d.ImageAttempted,
		})
	}
	if err := m.store.save(records); err != nil {
		m.degraded = DegradedStatus{Degraded: true, Message: err.Error(), Code: uierr.Code(errSaveFailed)}
		emit(eventDegraded, m.degraded)
		return fmt.Errorf("%w: persist downloads: %w", errSaveFailed, err)
	}
	if m.degraded.Degraded {
		m.degraded = DegradedStatus{}
		emit(eventDegraded, m.degraded)
	}
	return nil
}

// emit is a var, not a plain func, so tests can swap it for a recorder:
// application.Get() returns nil outside a live wails app, which would
// otherwise make every payload the manager sends to the window
// unobservable from a unit test (in particular, that a periodic tick
// never carries Files).
var emit = func(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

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

func (m *Manager) AddTorrentSelectFile(language string) (string, error) {
	labels := dialogtext.For(language)
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(labels.TorrentTitle).
		SetMessage(labels.TorrentTitle).
		CanChooseFiles(true).
		AddFilter(labels.Torrents, "*.torrent").
		AddFilter(labels.AllFiles, "*.*")
	path, err := dialogtext.Selection(dialog.PromptForSingleSelection())
	if err != nil {
		slog.Warn("select torrent file", "error", err)
		return "", err
	}
	return path, nil
}

func (m *Manager) FetchMetadata(source string) (TorrentInfo, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return TorrentInfo{}, errEmptySource
	}

	m.mu.Lock()
	cl := m.client
	parent := m.ctx
	noClient := m.noClientLocked()
	m.mu.Unlock()
	if cl == nil || parent == nil {
		return TorrentInfo{}, noClient
	}

	// ctx is derived per call, not m.ctx (the manager's whole-lifetime
	// context), so CancelFetchMetadata can end this one fetch without
	// touching any other in-flight call or waiting for the app to shut down.
	// See CancelFetchMetadata: the frontend calls it when the add-download
	// window closes before metadata arrives, which otherwise left the
	// torrent added and the infohash reserved for the full metadataTimeout.
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.fetchSeq++
	fetchID := m.fetchSeq
	m.fetching[source] = fetchEntry{id: fetchID, cancel: cancel}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if e, ok := m.fetching[source]; ok && e.id == fetchID {
			delete(m.fetching, source)
		}
		m.mu.Unlock()
		cancel()
	}()

	spec, err := buildSpec(source)
	if err != nil {
		slog.Error("parse torrent source", "operation", "fetch_metadata", "source", redact.Source(source), "error", err)
		return TorrentInfo{}, err
	}
	infoHash := spec.InfoHash.HexString()

	// The busy check and the reservation that closes the gap until
	// m.pending[infoHash] is set below happen under the same lock
	// (invariant 17): a second FetchMetadata for the same hash must see
	// either the duplicate-download, the already-pending, or the reserved
	// outcome, never a false "free" in between.
	m.mu.Lock()
	if m.findByHashLocked(infoHash) != nil {
		m.mu.Unlock()
		return TorrentInfo{}, errDuplicateDownload
	}
	if existing, ok := m.pending[infoHash]; ok {
		m.mu.Unlock()
		info := existing.torrent.t.Info()
		if info != nil {
			return torrentInfoOf(infoHash, info), nil
		}
		return TorrentInfo{}, errNoMetadata
	}
	if m.hashBusyLocked(infoHash) {
		m.mu.Unlock()
		return TorrentInfo{}, errHashBusy
	}
	m.reserved[infoHash] = reservation{}
	m.mu.Unlock()
	reserved := true
	defer func() {
		if reserved {
			m.releaseHash(infoHash)
		}
	}()

	lt, err := cl.add(spec, cl.metaDir, storageOpts{})
	if err != nil {
		slog.Error("add torrent for metadata", "operation", "fetch_metadata", "source", redact.Source(source), "error", err)
		return TorrentInfo{}, fmt.Errorf("%w: %w", errAddTorrentFailed, err)
	}

	select {
	case <-lt.t.GotInfo():
	case <-ctx.Done():
		lt.drop()
		return TorrentInfo{}, m.fetchCancelled(cl)
	case <-time.After(metadataTimeout):
		lt.drop()
		slog.Warn("metadata timeout", "operation", "fetch_metadata", "source", redact.Source(source))
		if cl.httpTrackersOnly {
			return TorrentInfo{}, errNoMetadataProxy
		}
		return TorrentInfo{}, errNoMetadata
	}

	info := lt.t.Info()
	if err := validateInfo(info); err != nil {
		lt.drop()
		slog.Warn("unsafe torrent paths", "operation", "fetch_metadata")
		return TorrentInfo{}, err
	}

	mi := lt.metainfo()
	if err := m.store.saveMetainfo(infoHash, &mi); err != nil {
		slog.Warn("save metainfo", "operation", "fetch_metadata", "error", err)
	}

	m.mu.Lock()
	if m.client != cl {
		m.mu.Unlock()
		lt.drop()
		return TorrentInfo{}, errNetworkDown
	}
	m.pending[infoHash] = &pending{torrent: lt, source: source}
	delete(m.reserved, infoHash)
	m.mu.Unlock()
	reserved = false

	return torrentInfoOf(infoHash, info), nil
}

func (m *Manager) fetchCancelled(cl *client) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != cl {
		if m.offlineLocked() {
			return m.offlineErrLocked()
		}
		return errNetworkDown
	}
	return errNoMetadata
}

func buildSpec(source string) (*torrent.TorrentSpec, error) {
	if strings.HasPrefix(source, "magnet:") {
		spec, err := magnetSpec(source)
		if err != nil {
			return nil, errInvalidMagnet
		}
		return spec, nil
	}
	mi, err := loadMetainfoFile(source)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errTorrentReadFailed, err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil || spec.InfoHash.IsZero() {
		return nil, errTorrentReadFailed
	}
	return spec, nil
}

func torrentInfoOf(infoHash string, info *metainfo.Info) TorrentInfo {
	files := fileStates(info, nil)
	return TorrentInfo{
		InfoHash:   infoHash,
		Name:       info.BestName(),
		TotalBytes: selectedTotal(files),
		Files:      files,
	}
}

func fileStates(info *metainfo.Info, selected []int) []FileState {
	all := selected == nil
	chosen := make(map[int]bool, len(selected))
	for _, i := range selected {
		chosen[i] = true
	}
	upverted := info.UpvertedFiles()
	states := make([]FileState, 0, len(upverted))
	for i := range upverted {
		fi := upverted[i]
		states = append(states, FileState{
			Path:     fi.DisplayPath(info),
			Size:     fi.Length,
			Selected: all || chosen[i],
		})
	}
	return states
}

// CancelFetchMetadata abandons an in-flight FetchMetadata call for source,
// so the frontend can call it when the add-download window closes before
// metadata has arrived instead of leaving the call to run until
// metadataTimeout. FetchMetadata's own deferred cleanup — not this method —
// releases the infohash reservation and drops the added torrent under m.mu,
// once the cancelled select actually returns (invariant 17: the same lock
// that made the reservation also releases it, no unlocked gap in between).
// A source with nothing in flight is a no-op.
func (m *Manager) CancelFetchMetadata(source string) {
	source = strings.TrimSpace(source)
	m.mu.Lock()
	e, ok := m.fetching[source]
	m.mu.Unlock()
	if ok {
		e.cancel()
	}
}

// DiscardMetadata lets go of a fetched torrent the window no longer wants. A
// Start that has taken it and still holds the hash learns of the discard
// through its reservation: whatever that Start would leave waiting after a
// failure is dropped. A Start that succeeds keeps its download.
func (m *Manager) DiscardMetadata(infoHash string) {
	m.mu.Lock()
	p := m.pending[infoHash]
	delete(m.pending, infoHash)
	if r, held := m.reserved[infoHash]; held && p == nil {
		r.discarded = true
		m.reserved[infoHash] = r
	}
	m.mu.Unlock()
	if p != nil {
		p.torrent.drop()
	}
	m.discardMetainfo(infoHash)
}

func (m *Manager) discardMetainfo(infoHash string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.discardMetainfoLocked(infoHash)
}

func (m *Manager) discardMetainfoLocked(infoHash string) {
	if m.findByHashLocked(infoHash) != nil || m.pending[infoHash] != nil {
		return
	}
	m.store.removeMetainfo(infoHash)
}

// returnPending hands a fetched-metadata torrent back to m.pending after a
// failed StartDownloadFrom attempt, so the caller can retry without
// re-fetching. It also releases the infohash reservation that
// StartDownloadFrom took when it pulled p out of m.pending: once p is back in
// m.pending (or dropped because someone else raced in and left a different
// entry there), hashBusyLocked's own pending check covers the hash again. A
// discard that came meanwhile drops p instead.
func (m *Manager) returnPending(infoHash string, p *pending) {
	m.mu.Lock()
	discarded := m.releaseStartLocked(infoHash)
	if _, taken := m.pending[infoHash]; !taken && !discarded {
		m.pending[infoHash] = p
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	p.torrent.drop()
}

// handBack lets the fetched torrent wait for the next Start after a failed one
// and returns the error to report. StartDownloadFrom has dropped the probe to
// add the torrent at its destination, so the probe is added again from the
// metainfo already in hand, without a fetch. A client that changed since has
// dropped every waiting torrent of the old one, and a client that refuses the
// probe would refuse the next Start too: then nothing waits, and the error
// carries errMetadataRequired so the window fetches again. After a discard
// nothing waits either, and the error is the one the Start would report
// without it. The hash reservation StartDownloadFrom took is released here on
// every path.
func (m *Manager) handBack(cl *client, infoHash string, mi *metainfo.MetaInfo, source string, cause error) error {
	m.mu.Lock()
	if m.client != cl {
		err := m.giveUpLocked(infoHash, cause)
		m.mu.Unlock()
		return err
	}
	if m.reserved[infoHash].discarded {
		m.releaseStartLocked(infoHash)
		m.mu.Unlock()
		return cause
	}
	m.mu.Unlock()
	probe, err := cl.addMetainfo(mi, cl.metaDir, storageOpts{})
	if err != nil {
		slog.Warn("hand back fetched torrent", "operation", "start_download", "error", err)
		return m.giveUp(infoHash, cause)
	}
	m.mu.Lock()
	if m.client != cl {
		err := m.giveUpLocked(infoHash, cause)
		m.mu.Unlock()
		probe.drop()
		return err
	}
	discarded := m.releaseStartLocked(infoHash)
	if _, taken := m.pending[infoHash]; taken || discarded {
		m.mu.Unlock()
		probe.drop()
		return cause
	}
	m.pending[infoHash] = &pending{torrent: probe, source: source}
	m.mu.Unlock()
	return cause
}

// giveUpLocked ends a failed Start that leaves nothing waiting for the next
// one: the hash it reserved is released and the error asks the window to
// fetch again. A list that was not read refuses every Start, so there the
// refusal stays the first code: a new fetch would end the same way.
func (m *Manager) giveUpLocked(infoHash string, cause error) error {
	m.releaseStartLocked(infoHash)
	if errors.Is(cause, errStateUnread) {
		return cause
	}
	return fmt.Errorf("%w: %w", errMetadataRequired, cause)
}

// releaseStartLocked releases the hash a Start reserved and reports whether a
// discard came while it was held. The discarded torrent's cached file goes in
// the same hold: the Start may have written it again after the discard
// removed it, and no new fetch of the hash can start before the release.
func (m *Manager) releaseStartLocked(infoHash string) bool {
	r := m.reserved[infoHash]
	m.releaseHashLocked(infoHash)
	if r.discarded {
		m.discardMetainfoLocked(infoHash)
	}
	return r.discarded
}

func (m *Manager) giveUp(infoHash string, cause error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.giveUpLocked(infoHash, cause)
}

func (m *Manager) StartDownload(infoHash, destination string, selectedIndices []int) (Download, error) {
	return m.StartDownloadFrom(infoHash, destination, selectedIndices, Origin{})
}

// StartDownloadFrom takes over a torrent that FetchMetadata already fetched
// and turns it into a live download. Taking p out of m.pending removes the
// signal hashBusyLocked used to see this hash as busy, so the window until
// the new download is either committed to m.items/m.engines or handed back
// through returnPending or handBack is covered by reserving the hash here (invariant 17:
// this is not one of the four windows the audit named, but the same TOCTOU
// applies to it and anacrolix/torrent's own dedup cannot be relied on either).
func (m *Manager) StartDownloadFrom(infoHash, destination string, selectedIndices []int, origin Origin) (Download, error) {
	if err := m.beginAdmission(destination); err != nil {
		return Download{}, err
	}
	defer m.endAdmission()
	if err := m.checkOrigin(origin); err != nil {
		return Download{}, err
	}
	m.mu.Lock()
	if m.offlineLocked() {
		err := m.offlineErrLocked()
		m.mu.Unlock()
		return Download{}, err
	}
	p := m.pending[infoHash]
	if p != nil {
		delete(m.pending, infoHash)
		m.reserved[infoHash] = reservation{}
	}
	cl := m.client
	m.mu.Unlock()
	if p == nil {
		return Download{}, errMetadataRequired
	}
	if cl == nil {
		m.returnPending(infoHash, p)
		return Download{}, errNoClient
	}

	destination = strings.TrimSpace(destination)
	if destination == "" {
		m.returnPending(infoHash, p)
		return Download{}, errEmptyDestination
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		slog.Error("create destination", "path", destination, "error", err)
		m.returnPending(infoHash, p)
		if errors.Is(err, fs.ErrPermission) {
			return Download{}, errDestPermission
		}
		return Download{}, errDestUnavailable
	}

	info := p.torrent.t.Info()
	folder := filepath.Join(destination, info.BestName())
	if m.folderTaken(folder) {
		m.returnPending(infoHash, p)
		return Download{}, errFolderTaken
	}
	files := fileStates(info, selectedIndices)
	needed, err := requiredBytes(files)
	if err != nil {
		m.returnPending(infoHash, p)
		return Download{}, err
	}
	if needed == 0 {
		m.returnPending(infoHash, p)
		return Download{}, errNoFilesSelected
	}
	if err := checkFreeSpace(destination, needed); err != nil {
		m.returnPending(infoHash, p)
		return Download{}, err
	}

	mi := p.torrent.metainfo()
	p.torrent.drop()

	lt, err := cl.addMetainfo(&mi, destination, storageOpts{})
	if err != nil {
		slog.Error("add torrent", "operation", "start_download", "error", err)
		return Download{}, m.handBack(cl, infoHash, &mi, p.source, fmt.Errorf("%w: %w", errAddTorrentFailed, err))
	}

	d := &Download{
		ID:          newID(),
		Name:        info.BestName(),
		Type:        TypeTorrent,
		Source:      p.source,
		InfoHash:    infoHash,
		Destination: destination,
		Status:      StatusQueued,
		Total:       needed,
		ETASeconds:  -1,
		Files:       files,
		root:        info.BestName(),
		Origin:      origin,
		AddedAt:     time.Now(),
	}
	lt.setPriorities(selectionOf(d))
	m.watchWriteErrors(d.ID, lt)

	m.mu.Lock()
	if m.client != cl {
		err := m.giveUpLocked(infoHash, errNetworkDown)
		m.mu.Unlock()
		lt.drop()
		return Download{}, err
	}
	if m.folderTakenLocked(folder, "") {
		m.mu.Unlock()
		lt.drop()
		return Download{}, m.handBack(cl, infoHash, &mi, p.source, errFolderTaken)
	}
	if err := m.keepMetainfo(infoHash, &mi, p.source, d.ID); err != nil {
		m.mu.Unlock()
		lt.drop()
		return Download{}, m.handBack(cl, infoHash, &mi, p.source, err)
	}
	m.items = append(m.items, d)
	m.engines[d.ID] = lt
	m.markVerifiedLocked(d.ID)
	if err := m.persistLocked(); err != nil {
		m.items = m.items[:len(m.items)-1]
		delete(m.engines, d.ID)
		delete(m.verified, d.ID)
		m.mu.Unlock()
		lt.drop()
		return Download{}, m.handBack(cl, infoHash, &mi, p.source, fmt.Errorf("добавить загрузку: %w", err))
	}
	delete(m.reserved, infoHash)
	slog.Info("download added", "download_id", d.ID, "name", d.Name)
	emit(eventAdded, snapshot(d))
	if m.onStarted != nil {
		notify, started := m.onStarted, snapshot(d)
		m.spawnTrackedLocked(func() { notify(started) })
	}
	m.recordUsage(usagestats.Event{
		Type:      usagestats.TypeDownloadStarted,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID: origin.GameID,
		},
	})
	m.schedule()
	m.mu.Unlock()
	return snapshot(d), nil
}

// keepMetainfo caches the torrent for the restore after a restart. A magnet
// link can be resolved again from the swarm and the selection no longer depends
// on the cache, so for it a failed write costs only a wait and is logged. A
// torrent file is never read again after it is added: without the cache the
// download could not be restored, so the add is refused. The caller holds m.mu.
func (m *Manager) keepMetainfo(infoHash string, mi *metainfo.MetaInfo, source, id string) error {
	err := m.store.saveMetainfo(infoHash, mi)
	if err == nil {
		return nil
	}
	if strings.HasPrefix(source, "magnet:") {
		slog.Warn("save metainfo", "download_id", id, "error", err)
		return nil
	}
	return fmt.Errorf("%w: %w", errMetainfoNotSaved, err)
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
		if errors.Is(err, errStorageClosed) {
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

func (m *Manager) Pause(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.Status != StatusDownloading && d.Status != StatusQueued {
		return errUnavailable
	}
	before := *d
	m.idleLocked(d, StatusPaused)
	if err := m.persistLocked(); err != nil {
		*d = before
		emit(eventUpdated, snapshot(d))
		return fmt.Errorf("поставить загрузку на паузу: %w", err)
	}
	// Gating the engine only after a successful persist keeps the two in
	// sync: if the write had failed, the download would still be
	// downloading on disk, and nothing here would have told the engine
	// otherwise.
	if eng := m.engines[id]; eng != nil {
		eng.disallowDownload()
		eng.disallowUpload()
	}
	emit(eventUpdated, snapshot(d))
	m.schedule()
	return nil
}

func (m *Manager) Resume(id string) error {
	m.mu.Lock()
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
	before := *d
	d.Status = StatusQueued
	d.Error = ""
	if err := m.persistLocked(); err != nil {
		*d = before
		emit(eventUpdated, snapshot(d))
		return fmt.Errorf("возобновить загрузку: %w", err)
	}
	emit(eventUpdated, snapshot(d))
	m.schedule()
	return nil
}

func (m *Manager) ForceStart(id string) error {
	m.mu.Lock()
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
	if m.engines[id] == nil {
		if m.offlineLocked() {
			return m.queueWhileDownLocked(d, "запустить загрузку", true)
		}
		return m.reattachLocked(d, true)
	}
	before := *d
	d.Status = StatusQueued
	d.Error = ""
	started := m.startLocked(d)
	if err := m.persistLocked(); err != nil {
		// startLocked may have already gated the engine on and emitted an
		// optimistic eventUpdated; there is no clean way to un-gate it from
		// here (schedule() shares startLocked without persisting at all), so
		// the best this can do is restore the Download record and correct
		// the frontend with a second, accurate event.
		*d = before
		emit(eventUpdated, snapshot(d))
		return fmt.Errorf("запустить загрузку: %w", err)
	}
	if !started {
		emit(eventUpdated, snapshot(d))
	}
	return nil
}

func (m *Manager) reattachLocked(d *Download, force bool) error {
	if m.jobs[d.ID] != nil {
		return errUnavailable
	}
	if !m.store.hasMetainfo(d.InfoHash) && !strings.HasPrefix(d.Source, "magnet:") {
		slog.Warn("cannot reattach download", "download_id", d.ID)
		return errNoRestore
	}
	if m.client == nil || m.ctx == nil || m.closing {
		return m.noClientLocked()
	}

	job := restoreJob{
		id:       d.ID,
		infoHash: d.InfoHash,
		source:   d.Source,
		dest:     d.Destination,
		flat:     d.Flat,
		inPlace:  d.InPlace,
		force:    force,
	}
	before := *d
	d.Status = StatusVerifying
	d.Error = ""
	if err := m.persistLocked(); err != nil {
		*d = before
		emit(eventUpdated, snapshot(d))
		return fmt.Errorf("восстановить загрузку: %w", err)
	}
	emit(eventUpdated, snapshot(d))

	m.spawnRestoreLocked(job)
	return nil
}

func (m *Manager) spawnRestoreLocked(job restoreJob) {
	cl, ctx := m.client, m.ctx
	job.gen = m.gen
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.restoreOne(ctx, cl, job)
	}()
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
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil {
		return errNotFound
	}
	if d.ImageAttempted {
		return nil
	}
	d.ImageAttempted = true
	if err := m.persistLocked(); err != nil {
		d.ImageAttempted = false
		return err
	}
	return nil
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

//wails:ignore
func (m *Manager) SetUsageRecorder(rec func(usagestats.Event)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usageRecorder = rec
}

// recordUsage assumes the caller already holds m.mu, same as the other
// *Locked helpers; every call site below records the event before
// releasing the lock it took for the surrounding state change.
func (m *Manager) recordUsage(ev usagestats.Event) {
	if m.usageRecorder == nil {
		return
	}
	m.usageRecorder(ev)
}

func (m *Manager) Cancel(id string) error { return m.discard(id, true) }

func (m *Manager) Remove(id string) error { return m.discard(id, false) }

// SetDeleteGuard installs the check DeleteData runs before it touches
// anything: the owner of the installations knows which download folders are
// in use, the manager does not.
//
//wails:ignore
func (m *Manager) SetDeleteGuard(fn func(Download) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteGuard = fn
}

// WithRoot returns the download with the folder name its torrent writes into,
// for values built outside the manager.
func (d Download) WithRoot(root string) Download {
	d.root = root
	return d
}

// WithDeleting returns the download marked as claimed by DeleteData, for
// values built outside the manager.
func (d Download) WithDeleting(deleting bool) Download {
	d.deleting = deleting
	return d
}

// DataRoot is the folder the download's files live in. A flat or in-place
// download writes into a folder that is not its own, so it has none.
func (d Download) DataRoot() (string, bool) {
	root, ok := removalRoot(&d)
	if !ok || d.Destination == "" || d.InPlace {
		return "", false
	}
	return filepath.Join(d.Destination, root), true
}

// Deleting reports that DeleteData has claimed the download's data. Whoever
// is about to start using the download (an install job) must refuse it.
func (d Download) Deleting() bool { return d.deleting }

func deleteChecks(d *Download, id string) error {
	switch {
	case d == nil:
		return errNotFound
	case d.Status != StatusCompleted:
		return errUnavailable
	case d.InPlace || (d.Flat && len(d.Files) == 0):
		return errUnavailable
	}
	if _, haveRoot := removalRoot(d); !d.Flat && !haveRoot {
		slog.Warn("download folder unknown, data kept", "download_id", id, "root", d.root)
		return errRootUnknown
	}
	return nil
}

func (m *Manager) clearDeleting(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.findLocked(id); d != nil {
		d.deleting = false
	}
}

func (m *Manager) DeleteData(id string) error {
	// The claim is made under mu before the guard runs: an install that
	// registers itself afterwards sees the claim, one that registered before
	// is seen by the guard.
	m.mu.Lock()
	if m.movingLocked() {
		m.mu.Unlock()
		return errLibraryMoving
	}
	d := m.findLocked(id)
	if err := deleteChecks(d, id); err != nil {
		m.mu.Unlock()
		return err
	}
	if d.deleting {
		m.mu.Unlock()
		return errDeleting
	}
	guard := m.deleteGuard
	d.deleting = true
	snap := snapshot(d)
	var closing <-chan struct{}
	if m.ctx != nil {
		closing = m.ctx.Done()
	}
	m.mu.Unlock()
	// Whatever way this function ends, the claim goes with it; once the
	// record is dropped there is nothing left to clear.
	defer m.clearDeleting(id)
	if guard != nil {
		if err := guard(snap); err != nil {
			return err
		}
	}

	m.mu.Lock()
	d = m.findLocked(id)
	if err := deleteChecks(d, id); err != nil {
		m.mu.Unlock()
		return err
	}
	root, _ := removalRoot(d)
	infoHash := d.InfoHash
	destination, name := d.Destination, d.Name
	flat := d.Flat
	files := append([]FileState(nil), d.Files...)
	paths := cleanupPaths(destination, root, flat, files)
	if slices.ContainsFunc(paths, func(p string) bool { return m.folderTakenLocked(p, id) }) {
		m.mu.Unlock()
		return errFolderTaken
	}

	// The paths are written down before the record goes: a record that is
	// gone while its files are not would leave them untracked for good.
	// A seeding download is stopped by this very removal: once the record is
	// durably gone the engine is silenced and dropped below, and nothing can
	// seed it again because every restore path looks the record up first.
	seeding := d.Seeding || m.engines[id] != nil
	failed := func(err error) error {
		if seeding {
			return fmt.Errorf("%w: %w", errSeeding, err)
		}
		return fmt.Errorf("удалить данные загрузки: %w", err)
	}
	if err := m.addCleanupLocked(id, paths); err != nil {
		m.mu.Unlock()
		return failed(err)
	}
	if err := m.dropLocked(id); err != nil {
		rollback := m.removeCleanupLocked(paths)
		m.mu.Unlock()
		return errors.Join(failed(err), rollback)
	}

	eng := m.engines[id]
	delete(m.engines, id)
	if eng != nil {
		eng.disallowUpload()
	}
	job := m.jobs[id]
	if job != nil {
		job.cancel()
	}

	slog.Info("download data deleted", "download_id", id, "name", name)
	emit(eventRemoved, RemovedEvent{ID: id})
	m.schedule()
	// With a job still winding down the teardown finishes after DeleteData
	// returns, so its failure can only be logged; without one it is the engine
	// drop and a file removal, and the result is the caller's.
	waitable := job == nil
	result := make(chan error, 1)
	started := m.startTeardownLocked(id, job, eng, infoHash, func() {
		remove := func() error {
			if flat {
				return removeFlatFiles(destination, files)
			}
			return deleteContent(destination, root)
		}
		var err error
		if eng != nil {
			// Windows keeps a dropped torrent's files busy for a moment.
			err = retryBusy(closing, remove)
		} else {
			err = remove()
		}
		if err == nil {
			err = m.dropCleanup(paths)
		}
		if err != nil && !waitable {
			slog.Warn("download data left on disk", "download_id", id, "error", err)
		}
		result <- err
	})
	m.mu.Unlock()
	if !started {
		slog.Warn("skipped download data teardown, manager is shutting down", "download_id", id)
		return nil
	}
	if waitable {
		var err error
		select {
		case err = <-result:
		case <-closing:
			select {
			case err = <-result:
			default:
				slog.Warn("download data removal continues in the background, manager is shutting down", "download_id", id)
				return fmt.Errorf("лаунчер закрывается, удаление не завершено: %w", errUnavailable)
			}
		}
		if err != nil {
			slog.Warn("download data left on disk", "download_id", id, "error", err)
			return fmt.Errorf("%w: %w", errDataLeft, err)
		}
	}
	return nil
}

func removeFlatFiles(destination string, files []FileState) error {
	root, err := os.OpenRoot(destination)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open flat download: %w", err)
	}
	var errs []error
	for _, file := range files {
		if !isSafeTorrentPath(file.Path) {
			continue
		}
		if err := root.Remove(filepath.FromSlash(file.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := root.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close flat download: %w", err))
	}
	return errors.Join(errs...)
}

func (m *Manager) discard(id string, deleteData bool) error {
	m.mu.Lock()
	if m.movingLocked() {
		m.mu.Unlock()
		return errLibraryMoving
	}
	d := m.findLocked(id)
	if d == nil {
		m.mu.Unlock()
		return errNotFound
	}
	infoHash := d.InfoHash
	destination, name := d.Destination, d.Name
	purge := deleteData && d.Status != StatusCompleted && !d.InPlace
	root, haveRoot := removalRoot(d)
	flat := d.Flat
	shared := purge && haveRoot && destination != "" && m.folderTakenLocked(filepath.Join(destination, root), id)

	// What an interrupted DeleteData wrote down for this record must not
	// outlive it: the user keeps the files, so they are not leftovers.
	if err := m.pruneCleanupIDLocked(id); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("удалить загрузку: %w", err)
	}
	if err := m.dropLocked(id); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("удалить загрузку: %w", err)
	}

	eng := m.engines[id]
	delete(m.engines, id)
	job := m.jobs[id]
	if job != nil {
		job.cancel()
	}

	// Cancelling a finished download only deletes its data: it already reported
	// download_completed, and a second terminal event would double-count it.
	if purge {
		m.recordUsage(usagestats.Event{
			Type:      usagestats.TypeDownloadCancelled,
			Timestamp: time.Now(),
			Properties: usagestats.Properties{
				GameID:          d.Origin.GameID,
				DurationSeconds: int64(time.Since(d.AddedAt).Seconds()),
				BytesTotal:      d.Total,
			},
		})
	}

	if deleteData {
		slog.Info("download cancelled", "download_id", id, "name", name)
	} else {
		slog.Info("download removed", "download_id", id, "name", name)
	}
	emit(eventRemoved, RemovedEvent{ID: id})
	m.schedule()
	started := m.startTeardownLocked(id, job, eng, infoHash, func() {
		switch {
		case !purge:
		case shared:
			slog.Warn("download folder owned by another download, data kept", "download_id", id)
		case haveRoot:
			removeContent(destination, root)
		default:
			// Cancel has to stop the download whatever it finds; what it cannot
			// do is guess which folder is the download's, so the data stays.
			slog.Warn("download folder unknown, data kept", "download_id", id, "flat", flat)
		}
	})
	m.mu.Unlock()
	if !started {
		slog.Warn("skipped download teardown, manager is shutting down", "download_id", id)
	}
	return nil
}

// startTeardownLocked runs the disk/engine cleanup that follows a removal in
// a tracked goroutine, so ServiceShutdown's wg.Wait sees it (invariant 19).
// It refuses to start once the manager is closing: a teardown that outlives
// Shutdown could still be deleting a game's files, or dropping a torrent,
// after the process has decided to exit, and on Windows a half-finished
// RemoveAll leaves a locked directory behind that blocks reinstalling.
// Skipping it here is safe because dropLocked already removed the record
// from m.items before this is reached; nothing keeps referring to the
// engine or the files that would otherwise be cleaned up.
func (m *Manager) startTeardownLocked(id string, job *jobState, eng engineTorrent, infoHash string, cleanup func()) bool {
	if m.closing {
		return false
	}
	done := m.trackTeardownLocked(id)
	return m.spawnTrackedLocked(func() {
		defer m.finishTeardown(id, done)
		if job != nil {
			<-job.done
		}
		if eng != nil {
			eng.drop()
		}
		m.discardMetainfo(infoHash)
		cleanup()
	})
}

func (m *Manager) beginJob(ctx context.Context, id string) (context.Context, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.beginJobLocked(ctx, id)
}

// beginRestoreJob is beginJob for a job made for one client. The check and the
// registration are one step under mu, the same lock teardownClient takes to
// bump the generation and collect the running jobs, so a job either is seen
// and cancelled by the teardown or sees the new generation and never starts.
func (m *Manager) beginRestoreJob(ctx context.Context, j restoreJob) (context.Context, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.findLocked(j.id)
	if j.gen != m.gen || m.repointing || d == nil || d.Destination != j.dest {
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
	m.mu.Lock()
	job := m.jobs[id]
	delete(m.jobs, id)
	m.mu.Unlock()
	if job == nil {
		return
	}
	job.cancel()
	close(job.done)
}

// detachEngineLocked gates a torrent off and removes it from the client
// altogether. Leaving it attached with upload merely disallowed would send no
// data, but the torrent keeps announcing itself to the tracker (wantPeers
// counts peers, not seeding), so the user stays listed in the swarm of
// something they turned off. Dropping is the only way out of the swarm.
// detachEngineLocked отпускает движок завершённой загрузки. Дроп идёт
// отдельной горутиной (он ждёт остановки торрента), но учтённой в m.wg:
// иначе ServiceShutdown вернулся бы раньше, чем закрылось хранилище торрента,
// и на Windows остался бы заблокированный каталог. При закрытии менеджера
// дроп не запускается — движок всё равно закроется через cl.close().
func (m *Manager) detachEngineLocked(id string, eng engineTorrent) {
	eng.disallowUpload()
	delete(m.engines, id)
	delete(m.rates, id)
	m.spawnTrackedLocked(eng.drop)
}

// dropLocked removes id from the queue and persists that. On a persist
// failure it re-inserts the item at its original index and returns the
// error, so the caller can decide whether to still tear down the engine/job
// side effects that go with a removal (it must not: those are irreversible).
func (m *Manager) dropLocked(id string) error {
	index := -1
	var removed *Download
	for i, d := range m.items {
		if d.ID == id {
			index, removed = i, d
			break
		}
	}
	if index < 0 {
		return nil
	}
	m.items = append(m.items[:index], m.items[index+1:]...)
	delete(m.rates, id)
	delete(m.verified, id)
	if err := m.persistLocked(); err != nil {
		restored := make([]*Download, 0, len(m.items)+1)
		restored = append(restored, m.items[:index]...)
		restored = append(restored, removed)
		restored = append(restored, m.items[index:]...)
		m.items = restored
		return err
	}
	m.notifyGoneLocked(id)
	return nil
}

func (m *Manager) MoveUp(id string) error   { return m.move(id, -1) }
func (m *Manager) MoveDown(id string) error { return m.move(id, 1) }

func (m *Manager) move(id string, step int) error {
	m.mu.Lock()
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
	m.items[index], m.items[target] = m.items[target], m.items[index]
	if err := m.persistLocked(); err != nil {
		m.items[index], m.items[target] = m.items[target], m.items[index]
		return fmt.Errorf("изменить порядок загрузок: %w", err)
	}
	emit(eventUpdated, snapshot(m.items[index]))
	emit(eventUpdated, snapshot(m.items[target]))
	// Under m.mu for the same reason as in MoveTo: the last order event to
	// leave carries the final order.
	emit(eventReordered, m.orderLocked())
	return nil
}

// MoveTo puts a queued download at position among the queued downloads in one
// write. Downloads in other states keep their places in the list: the queue is
// the order of the queued ones among themselves, which MoveUp and MoveDown step
// through as well. A position past either end goes to that end, and a move to
// the place the download already holds writes and emits nothing.
func (m *Manager) MoveTo(id string, position int) error {
	m.mu.Lock()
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
	before := slices.Clone(m.items)
	queued = slices.Insert(slices.Delete(queued, from, from+1), to, d)
	for k, i := range slots {
		m.items[i] = queued[k]
	}
	if err := m.persistLocked(); err != nil {
		m.items = before
		return fmt.Errorf("изменить порядок загрузок: %w", err)
	}
	// Emitted under m.mu: the hold orders two concurrent reorders, so the last
	// event to leave carries the final order.
	emit(eventReordered, m.orderLocked())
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
	eng.setPriorities(selectionOf(d))
	m.allowDownloadLocked(d, eng)
	m.applyUploadLocked(d, eng, m.config().UploadWhileDownloading)
	d.Status = StatusDownloading
	d.Error = ""
	d.ETASeconds = -1
	d.Stalled = false
	d.StalledSince = nil
	m.rates[d.ID] = newRateState()
	slog.Info("download started", "download_id", d.ID, "name", d.Name)
	emit(eventUpdated, snapshot(d))
	return true
}

func applyUpload(eng engineTorrent, allow bool) {
	if allow {
		eng.allowUpload()
		return
	}
	eng.disallowUpload()
}

func (m *Manager) idleLocked(d *Download, status Status) {
	d.Status = status
	d.DownloadSpeed = 0
	d.UploadSpeed = 0
	d.ETASeconds = -1
	d.Stalled = false
	d.StalledSince = nil
	delete(m.rates, d.ID)
}

func (m *Manager) markFailed(id, message string, cause error) {
	m.mu.Lock()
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
	m.idleLocked(d, StatusFailed)
	d.Error = message
	m.notifyGoneLocked(id)
	if err := m.persistLocked(); err != nil {
		// Failed is itself the durable, user-actionable landing state (both
		// Resume and ForceStart accept it); markFailed is reached from
		// several backgrounds paths with no caller of its own, so there is
		// nothing to roll this back to that would be safer than Failed, and
		// persistLocked has already surfaced the write failure through the
		// degraded state and eventDegraded.
		slog.Error("persist failed download", "download_id", id, "error", err)
	}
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
	emit(eventFailed, snapshot(d))
	emit(eventUpdated, snapshot(d))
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
	m.mu.Lock()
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
			emit(eventUpdated, snapshot(d))
			m.spawnVerifyLocked(ctx, id, eng, dest, files)
			changed = true
			continue
		}
		if differs(&before, d) {
			emit(eventProgress, progressOf(d))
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
			// raised eventDegraded for the frontend to act on.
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

	m.mu.Lock()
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
	m.markVerifiedLocked(d.ID)
	m.idleLocked(d, StatusCompleted)
	d.IgnoreSchedule = false
	d.CompletedAt = &now
	d.Progress = 1
	d.ETASeconds = 0

	seed := m.config().SeedAfterDownload
	d.Seeding = seed
	if eng := m.engines[d.ID]; eng != nil {
		eng.disallowDownload()
		if seed {
			m.allowUploadLocked(d, eng)
		} else {
			m.detachEngineLocked(d.ID, eng)
		}
	}
	if err := m.persistLocked(); err != nil {
		// The files are genuinely downloaded and verified by the time this
		// runs (verifyCompletion only calls completeLocked after a clean
		// verify), and the engine above may already have been irreversibly
		// dropped (detachEngineLocked), so rolling d back to Verifying would
		// describe a torrent that no longer exists and strand it with no
		// job left to move it forward. Recording the real outcome and
		// relying on persistLocked's degraded state/event is the honest
		// choice here.
		slog.Error("persist completed download", "download_id", d.ID, "error", err)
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
	emit(eventCompleted, snapshot(d))
	emit(eventUpdated, snapshot(d))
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
	m.mu.Lock()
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
				emit(eventUpdated, snapshot(d))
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
				emit(eventUpdated, snapshot(d))
			}
		default:
			if m.client == nil && m.offlineLocked() {
				// Nothing can seed until the network is back; the download
				// keeps the wish and is restored with the client.
				if !d.Seeding {
					d.Seeding = true
					emit(eventUpdated, snapshot(d))
				}
				m.markResumeLocked(d.ID, false, false)
				continue
			}
			if d.Seeding {
				d.Seeding = false
				emit(eventUpdated, snapshot(d))
			}
			m.reseedLocked(d)
		}
	}
	if err := m.persistLocked(); err != nil {
		// This flushes Seeding flips already applied to the live engines
		// above (and already emitted individually); a settings change has
		// no caller to report a persist failure to, and re-deriving which
		// of possibly many items to roll back is not worth it when
		// persistLocked already raised eventDegraded.
		slog.Error("persist settings-driven seeding change", "error", err)
	}
	m.schedule()
}

func (m *Manager) reseedLocked(d *Download) {
	if m.client == nil || m.ctx == nil || m.closing || m.jobs[d.ID] != nil {
		return
	}
	if !m.store.hasMetainfo(d.InfoHash) && !strings.HasPrefix(d.Source, "magnet:") {
		slog.Warn("cannot reseed download", "download_id", d.ID)
		return
	}
	m.spawnRestoreLocked(restoreJob{
		id:       d.ID,
		infoHash: d.InfoHash,
		source:   d.Source,
		dest:     d.Destination,
		flat:     d.Flat,
		inPlace:  d.InPlace,
		complete: true,
	})
}

type restoreJob struct {
	id       string
	infoHash string
	source   string
	dest     string
	flat     bool
	inPlace  bool
	paused   bool
	complete bool
	seeding  bool
	force    bool
	// gen is the client generation the job was made for; trusted says its data
	// was checked in this process, so the full recheck can be skipped.
	gen     uint64
	trusted bool
}

func keepsSeeding(j restoreJob, seed bool) bool {
	return j.seeding && seed
}

func (m *Manager) restore() {
	defer m.wg.Done()
	m.restoreNow()
}

// restoreNow is the restore pass without the WaitGroup bookkeeping, for
// callers that already run inside a tracked goroutine (spawnTrackedLocked).
func (m *Manager) restoreNow() {
	m.mu.Lock()
	ctx := m.ctx
	cl := m.client
	seed := m.config().SeedAfterDownload
	jobs := m.jobsLocked(nil)
	if cl == nil && m.offlineLocked() {
		m.resume = &resumeSet{all: true, ids: map[string]resumeEntry{}}
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if cl == nil {
		m.failWithoutClient()
		return
	}
	m.restorePass(ctx, cl, jobs, seed)
}

func (m *Manager) failWithoutClient() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.items {
		if d.Status == StatusCompleted {
			if d.Seeding {
				d.Seeding = false
				emit(eventUpdated, snapshot(d))
			}
			continue
		}
		if d.Status == StatusFailed || d.Status == StatusPaused {
			continue
		}
		m.idleLocked(d, StatusFailed)
		d.Error = errNoClient.Error()
		m.recordUsage(usagestats.Event{
			Type:      usagestats.TypeDownloadFailed,
			Timestamp: time.Now(),
			Properties: usagestats.Properties{
				GameID:          d.Origin.GameID,
				DurationSeconds: int64(time.Since(d.AddedAt).Seconds()),
				BytesTotal:      d.Total,
				ErrorCode:       usagestats.Classify(errNoClient),
			},
		})
		emit(eventFailed, snapshot(d))
		emit(eventUpdated, snapshot(d))
	}
	if err := m.persistLocked(); err != nil {
		// Same reasoning as markFailed: Failed is the safe landing state for
		// every item this loop touched, and this runs once at startup with
		// no caller to hand the error to.
		slog.Error("persist no-client failure pass", "error", err)
	}
}

func (m *Manager) restoreOne(ctx context.Context, cl *client, j restoreJob) {
	if ctx.Err() != nil {
		return
	}
	jobCtx, started := m.beginRestoreJob(ctx, j)
	if !started {
		return
	}
	defer m.endJob(j.id)

	if !m.reserveHashExcept(j.infoHash, j.id) {
		slog.Warn("torrent already attached elsewhere", "download_id", j.id)
		if j.complete {
			m.setSeeding(j.id, false)
			return
		}
		m.markFailed(j.id, errHashBusy.Error(), errHashBusy)
		return
	}
	// settleRestored releases this once it records the engine in m.engines;
	// this defer is only a safety net for the early-return paths below.
	defer m.releaseHash(j.infoHash)

	lt, err := m.reattach(jobCtx, cl, j)
	if err != nil {
		if jobCtx.Err() != nil || m.replaced(j.gen) {
			return
		}
		slog.Error("restore download", "download_id", j.id, "error", err)
		if j.complete {
			m.setSeeding(j.id, false)
			return
		}
		m.markFailed(j.id, errNoRestore.Error(), err)
		return
	}
	m.watchWriteErrors(j.id, lt)
	m.settleRestored(jobCtx, j, lt, lt.t.Info())
}

func (m *Manager) replaced(gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return gen != m.gen
}

func (m *Manager) settleRestored(ctx context.Context, j restoreJob, eng engineTorrent, info *metainfo.Info) {
	m.mu.Lock()
	d := m.findLocked(j.id)
	if d == nil || j.gen != m.gen {
		m.mu.Unlock()
		eng.drop()
		return
	}
	if d.root == "" && info != nil {
		d.root = info.BestName()
	}
	if len(d.Files) == 0 && info != nil {
		files, err := applySelection(info, d.heldSelection)
		switch {
		case err == nil:
			d.Files = files
			d.Total = selectedTotal(files)
			d.heldSelection = nil
		case j.complete:
			// The data is all there; only its list of files is unusable, which
			// is no reason to fail a finished download.
			slog.Warn("stored selection does not apply to a finished download", "download_id", j.id, "error", err)
		default:
			m.mu.Unlock()
			eng.drop()
			m.markFailed(j.id, err.Error(), err)
			return
		}
	}
	m.engines[j.id] = eng
	// The engine is now recorded, which is itself enough for
	// hashBusyLocked/hashInUseLocked to see this hash as taken, so the
	// reservation restoreOne (or AddTask's spawnSettleLocked) took can be
	// released here; j.infoHash is empty for the AddTask path, and deleting
	// an absent map key is a no-op.
	m.releaseHashLocked(j.infoHash)
	eng.setPriorities(selectionOf(d))
	if j.complete {
		m.markVerifiedLocked(j.id)
		// The setting can have been turned off while this job was running,
		// which is exactly the window applySettings hands over to us.
		seed := m.config().SeedAfterDownload
		d.Seeding = seed
		if seed {
			m.allowUploadLocked(d, eng)
		} else {
			m.detachEngineLocked(j.id, eng)
		}
		emit(eventUpdated, snapshot(d))
		if err := m.persistLocked(); err != nil {
			// This branch only flips the Seeding flag to match the engine
			// state and config that were already applied above; there is no
			// earlier, still-actionable status to roll back to, and no
			// caller to return the error to. persistLocked already flipped
			// the manager into a degraded state and emitted eventDegraded.
			slog.Error("persist restored seeding state", "download_id", j.id, "error", err)
		}
		m.mu.Unlock()
		return
	}
	if !j.trusted {
		d.Status = StatusVerifying
		emit(eventUpdated, snapshot(d))
		m.mu.Unlock()

		if err := eng.verify(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("verify download", "download_id", j.id, "error", err)
		}
		m.mu.Lock()
	}
	defer m.mu.Unlock()
	d = m.findLocked(j.id)
	if d == nil || j.gen != m.gen {
		return
	}
	m.markVerifiedLocked(j.id)
	m.updateLocked(d, eng, time.Now())
	switch {
	case j.paused:
		eng.disallowDownload()
		eng.disallowUpload()
		m.idleLocked(d, StatusPaused)
		emit(eventUpdated, snapshot(d))
	case j.force:
		d.Status = StatusQueued
		if !m.startLocked(d) {
			emit(eventUpdated, snapshot(d))
		}
	default:
		d.Status = StatusQueued
		emit(eventUpdated, snapshot(d))
	}
	if err := m.persistLocked(); err != nil {
		// Paused/Queued/Downloading are all stable, user-actionable states,
		// unlike the StatusVerifying this job started from; rolling back to
		// Verifying here would strand the download in a status neither
		// Resume nor ForceStart accept, with no job left to move it forward
		// until the next restart. persistLocked has already surfaced the
		// failure via the degraded state and eventDegraded.
		slog.Error("persist restored download", "download_id", j.id, "error", err)
	}
	m.schedule()
}

func (m *Manager) reattach(ctx context.Context, cl *client, j restoreJob) (*liveTorrent, error) {
	opts := storageOpts{flat: j.flat, inPlace: j.inPlace}
	if mi, err := m.store.loadMetainfo(j.infoHash); err == nil {
		return cl.addMetainfo(mi, j.dest, opts)
	}
	if !strings.HasPrefix(j.source, "magnet:") {
		return nil, errors.New("metainfo unavailable")
	}

	if !m.setStatus(j.id, StatusMetadata, j.gen) {
		return nil, errClientGone
	}
	lt, err := cl.addMagnet(j.source, j.dest, opts)
	if err != nil {
		return nil, err
	}
	select {
	case <-lt.t.GotInfo():
	case <-ctx.Done():
		lt.drop()
		return nil, ctx.Err()
	case <-time.After(metadataTimeout):
		lt.drop()
		return nil, errNoMetadata
	}
	if err := validateInfo(lt.t.Info()); err != nil {
		lt.drop()
		return nil, err
	}

	m.mu.Lock()
	stillTracked := m.findLocked(j.id) != nil
	m.mu.Unlock()
	if !stillTracked {
		lt.drop()
		return nil, errNotFound
	}

	mi := lt.metainfo()
	if err := m.store.saveMetainfo(j.infoHash, &mi); err != nil {
		slog.Warn("save metainfo", "download_id", j.id, "error", err)
	}
	return lt, nil
}

// setStatus is false when the client the caller works for is gone: the
// teardown has parked the download by then, and a status set now would stay.
func (m *Manager) setStatus(id string, status Status, gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen != m.gen {
		return false
	}
	d := m.findLocked(id)
	if d == nil {
		return true
	}
	d.Status = status
	emit(eventUpdated, snapshot(d))
	return true
}

func (m *Manager) setSeeding(id string, seeding bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.findLocked(id)
	if d == nil || d.Seeding == seeding {
		return
	}
	d.Seeding = seeding
	emit(eventUpdated, snapshot(d))
}

// removalRoot is the folder a download's files are deleted from: the name the
// torrent carries, recorded when its metadata became known, never the title
// the download is shown under. A flat download writes into the destination
// itself and has no folder of its own to delete, and a stored value that is
// not a plain name is not trusted.
func removalRoot(d *Download) (string, bool) {
	if d.Flat || !isSafeTorrentPath(d.root) {
		return "", false
	}
	return d.root, true
}

func removeContent(destination, name string) {
	if err := deleteContent(destination, name); err != nil {
		slog.Warn("remove download data", "error", err)
	}
}

var removeAll = os.RemoveAll

var (
	busyRetryDelays = promoteDelays
	fileBusy        = isSharingViolation
)

func retryBusy(done <-chan struct{}, remove func() error) error {
	err := remove()
	for _, delay := range busyRetryDelays {
		if err == nil || !fileBusy(err) {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-done:
			timer.Stop()
			return err
		case <-timer.C:
		}
		err = remove()
	}
	return err
}

func deleteContent(destination, name string) error {
	if destination == "" || !isSafeTorrentPath(name) {
		return nil
	}
	root := filepath.Join(destination, name)
	var errs []error
	for _, path := range []string{root, root + PartFileSuffix} {
		if err := removeAll(path); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func requiredBytes(files []FileState) (int64, error) {
	var total int64
	for _, f := range files {
		if !f.Selected {
			continue
		}
		if f.Size < 0 || total > math.MaxInt64-f.Size {
			return 0, errBadSizes
		}
		total += f.Size
	}
	return total, nil
}

func checkFreeSpace(destination string, needed int64) error {
	if needed < 0 {
		return errBadSizes
	}
	st, err := platform.GetStorageInfo(destination)
	if err != nil {
		slog.Error("storage info", "path", destination, "error", err)
		return fmt.Errorf("%w: %w", errNoFreeSpace, err)
	}
	//nolint:gosec // G115: needed >= 0 проверено выше, конверсия int64 -> uint64 точная
	if st.FreeBytes >= uint64(needed) {
		return nil
	}
	//nolint:gosec // G115: в этой ветке FreeBytes < needed <= MaxInt64
	return fmt.Errorf("%w: нужно %s, свободно %s",
		errNotEnoughSpace, humanSize(needed), humanSize(int64(st.FreeBytes)))
}

func humanSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f ГБ", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f КБ", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d Б", bytes)
	}
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("d%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// StopAndWait stops an in-place writer before its caller restores a backup.
//
//wails:ignore
func (m *Manager) StopAndWait(id string) error {
	m.mu.Lock()
	if m.movingLocked() {
		m.mu.Unlock()
		return errLibraryMoving
	}
	if m.closing {
		m.mu.Unlock()
		return errUnavailable
	}
	if m.findLocked(id) == nil {
		done := m.teardowns[id]
		m.mu.Unlock()
		if done != nil {
			<-done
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
	done := m.trackTeardownLocked(id)
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer m.finishTeardown(id, done)
	if job != nil {
		<-job.done
	}
	if eng != nil {
		eng.drop()
	}
	emit(eventRemoved, RemovedEvent{ID: id})
	return nil
}

// StopSeeding takes one completed download out of the swarm and keeps its
// record and files, so a caller that is about to touch the files can do so
// and, if it backs out, leave the download as it was apart from the seeding.
// A seed that sync or a restart brings back later is expected.
//
//wails:ignore
func (m *Manager) StopSeeding(id string) error {
	m.mu.Lock()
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
		// A restore job in flight attaches its engine when it lands, whatever
		// it was cancelled for, so the stop is decided only after it is gone.
		job := m.jobs[id]
		if job == nil {
			break
		}
		job.cancel()
		m.mu.Unlock()
		<-job.done
		m.mu.Lock()
	}
	eng := m.engines[id]
	if !d.Seeding && eng == nil {
		m.mu.Unlock()
		return nil
	}
	was := d.Seeding
	d.Seeding = false
	if err := m.persistLocked(); err != nil {
		d.Seeding = was
		m.mu.Unlock()
		return fmt.Errorf("остановить раздачу: %w", err)
	}
	snap := snapshot(d)
	if eng == nil {
		m.mu.Unlock()
		emit(eventUpdated, snap)
		return nil
	}
	eng.disallowUpload()
	delete(m.engines, id)
	delete(m.rates, id)
	done := m.trackTeardownLocked(id)
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer m.finishTeardown(id, done)
	eng.drop()
	emit(eventUpdated, snap)
	return nil
}

func (m *Manager) trackTeardownLocked(id string) chan struct{} {
	if m.teardowns == nil {
		m.teardowns = map[string]chan struct{}{}
	}
	done := make(chan struct{})
	m.teardowns[id] = done
	return done
}
func (m *Manager) finishTeardown(id string, done chan struct{}) {
	m.mu.Lock()
	delete(m.teardowns, id)
	close(done)
	m.mu.Unlock()
}
