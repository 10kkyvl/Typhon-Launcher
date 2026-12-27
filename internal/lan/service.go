package lan

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"typhon/internal/handoffgate"
	"typhon/internal/history"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/uierr"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventPeers    = "lan:peers"
	EventShares   = "lan:shares"
	EventHashing  = "lan:hashing"
	EventTransfer = "lan:transfer"
	EventStats    = "lan:stats"
)

const transferSampleInterval = 500 * time.Millisecond

var (
	errEmptyGameID          = uierr.New("lan.empty_game_id", "lan: empty game id")
	errUnsafeTorrentPaths   = uierr.New("lan.unsafe_paths", "lan: the peer's torrent lists paths outside the game folder")
	errLibraryUnavailable   = uierr.New("lan.library_unavailable", "lan: library service unavailable")
	errNoInstallDir         = uierr.New("lan.no_install_dir", "lan: game has no install directory")
	errExeOutsideInstall    = uierr.New("lan.exe_outside_install", "lan: executable is outside the install directory")
	errSharingDisabled      = uierr.New("lan.sharing_disabled", "lan: sharing is disabled")
	errGamesPathUnavailable = uierr.New("lan.games_path_unavailable", "lan: games path unavailable")
	errOfferNotFound        = uierr.New("lan.offer_not_found", "lan: offer not found or expired")
	errUnknownTransfer      = uierr.New("lan.unknown_transfer", "lan: unknown transfer")
	errAlreadyHave          = uierr.New("lan.already_have", "lan: this game is already shared or being received")
)

// transferState is one in-flight or finished Receive, guarded by runState.mu.
type transferState struct {
	transfer Transfer
	t        *receivingTorrent
	cancel   context.CancelFunc
}

// runState holds everything that exists only while LAN sharing is enabled.
// It is swapped in and out of Service.run as settings.LANSharing toggles.
type runState struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	cl        *lanClient
	transport transport
	table     *peerTable
	limiter   *sourceLimiter
	stats     *statCounters
	changed   chan struct{}

	// seedMu serializes startSeeding, so a second Share of one game finds the
	// first one's seed instead of racing it to the client.
	seedMu sync.Mutex
	// placeMu keeps two finishing transfers of one title from claiming the
	// same final folder between its reservation and the rename.
	placeMu sync.Mutex

	mu        sync.Mutex
	seeded    map[string]*torrent.Torrent
	transfers map[string]*transferState
}

// hashHeldLocked tells whether a seed or a running transfer owns the infohash.
// The client hands back the existing torrent for a known infohash, so a second
// owner would share it and drop it from under the first. A seed being added
// right now is not visible here: lanClient refuses that one by itself.
func (r *runState) hashHeldLocked(infoHash string) bool {
	for _, t := range r.seeded {
		if t.InfoHash().HexString() == infoHash {
			return true
		}
	}
	for _, ts := range r.transfers {
		if ts.transfer.InfoHash == infoHash && ts.transfer.Status == TransferReceiving {
			return true
		}
	}
	return false
}

func (r *runState) signalChanged() {
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

type settingsSource interface {
	GetSettings() settings.Settings
	Subscribe(func(settings.Settings)) func()
}

// Service is the LAN game-sharing service. It is only ever networked while
// settings.Settings.LANSharing is true; it otherwise sits idle so that
// constructing and binding it costs nothing for the vast majority of users
// who never turn the feature on.
type Service struct {
	mu sync.Mutex
	// enableMu covers a whole enable or disable: the startup sweep must not
	// run while a stopping instance is still finishing its transfers.
	enableMu sync.Mutex

	settingsSvc settingsSource
	lib         *library.Service

	dir   string
	store *shareStore

	selfID   string
	hostname string

	recorder func(history.Record) error
	hook     func(name string, data any)

	newTransport func() (transport, error)
	// torrentPort overrides listenPort; zero means use the default. Tests
	// set this to avoid two Services in one process racing for the same
	// fixed port and falling through to the OS-assigned-port retry path.
	torrentPort int

	rootCtx     context.Context
	unsubscribe func()
	run         *runState

	// Atomic and limitsMu instead of mu: SetGamesRunning runs under the
	// library mutex and must not wait on mu, which is held while the client starts.
	playing    atomic.Bool
	liveClient atomic.Pointer[lanClient]
	limitsMu   sync.Mutex
}

//wails:ignore
func (s *Service) SetGamesRunning(running bool) {
	s.playing.Store(running)
	s.applyLimits(s.currentSettings())
}

func (s *Service) applyLimits(cfg settings.Settings) {
	s.limitsMu.Lock()
	defer s.limitsMu.Unlock()
	if cl := s.liveClient.Load(); cl != nil {
		cl.applyLimits(cfg.PlayRates(s.playing.Load()))
	}
}

func NewService(settingsSvc settingsSource, lib *library.Service) (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	return NewServiceAt(dir, settingsSvc, lib)
}

// NewServiceAt is NewService with an explicit config directory, so tests can
// point it at a t.TempDir() without a real settings.ConfigDir().
func NewServiceAt(dir string, settingsSvc settingsSource, lib *library.Service) (*Service, error) {
	store, err := newShareStore(dir)
	if err != nil {
		return nil, err
	}
	if err := store.load(); err != nil {
		return nil, err
	}
	selfID, err := randomID()
	if err != nil {
		return nil, fmt.Errorf("generate lan peer id: %w", err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "typhon"
	}
	s := &Service{
		settingsSvc: platform.OptionalService(settingsSvc),
		lib:         lib,
		dir:         dir,
		store:       store,
		selfID:      selfID,
		hostname:    sanitizeText(hostname, 63),
	}
	s.newTransport = func() (transport, error) {
		return newMulticast(multicastGroup, netInterfaces())
	}
	return s, nil
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func netInterfaces() []net.Interface {
	ifaces, err := net.Interfaces()
	if err != nil {
		slog.Warn("list network interfaces", "error", err)
		return nil
	}
	return ifaces
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "lan", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	s.rootCtx = ctx
	s.mu.Unlock()

	if s.settingsSvc != nil {
		s.unsubscribe = s.settingsSvc.Subscribe(s.onSettingsChanged)
	}
	if s.settingsEnabled() {
		if err := s.enable(ctx); err != nil {
			slog.Error("start lan sharing", "error", err)
		}
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("lan") {
		return nil
	}
	s.mu.Lock()
	unsubscribe := s.unsubscribe
	s.mu.Unlock()
	if unsubscribe != nil {
		unsubscribe()
	}
	s.disable()
	return nil
}

func (s *Service) settingsEnabled() bool {
	if s.settingsSvc == nil {
		return false
	}
	return s.settingsSvc.GetSettings().LANSharing
}

func (s *Service) currentSettings() settings.Settings {
	if s.settingsSvc == nil {
		return settings.Defaults()
	}
	return s.settingsSvc.GetSettings()
}

func (s *Service) gamesPath() string {
	return s.currentSettings().GamesPath
}

func (s *Service) onSettingsChanged(next settings.Settings) {
	s.mu.Lock()
	run := s.run
	root := s.rootCtx
	s.mu.Unlock()

	s.applyLimits(next)

	running := run != nil
	if next.LANSharing == running {
		return
	}
	if next.LANSharing {
		if root == nil {
			return
		}
		if err := s.enable(root); err != nil {
			slog.Error("enable lan sharing", "error", err)
			return
		}
		// With no shares nothing announces, so nothing else would send the
		// new session's figures.
		s.emit(EventStats, s.StatsOf())
		return
	}
	s.disable()
	s.emit(EventStats, s.StatsOf())
}

// enable starts the LAN client and its background goroutines. It is a
// no-op if already running, and safe to call directly from tests that skip
// ServiceStartup's settings wiring.
func (s *Service) enable(parent context.Context) error {
	s.enableMu.Lock()
	defer s.enableMu.Unlock()

	s.mu.Lock()
	running := s.run != nil
	s.mu.Unlock()
	if running {
		return nil
	}
	// Before s.run is set, so no Receive of this process can own a folder yet.
	sweepReceiving(parent, s.gamesPath())

	s.mu.Lock()
	if s.run != nil {
		s.mu.Unlock()
		return nil
	}
	cfg := s.currentSettings()
	dataDir := filepath.Join(s.dir, "lan", "data")
	port := listenPort
	if s.torrentPort != 0 {
		port = s.torrentPort
	}
	cfg.DownloadRateLimit, cfg.UploadRateLimit = cfg.PlayRates(s.playing.Load())
	cl, err := newLANClient(cfg, dataDir, port)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	tp, err := s.newTransport()
	if err != nil {
		cl.close()
		s.mu.Unlock()
		return err
	}
	runCtx, cancel := context.WithCancel(parent)
	run := &runState{
		ctx:       runCtx,
		cancel:    cancel,
		cl:        cl,
		transport: tp,
		table:     newPeerTable(),
		limiter:   newSourceLimiter(),
		stats:     newStatCounters(),
		changed:   make(chan struct{}, 1),
		seeded:    map[string]*torrent.Torrent{},
		transfers: map[string]*transferState{},
	}
	s.run = run
	s.liveClient.Store(cl)
	shares := s.store.list()
	s.mu.Unlock()
	s.applyLimits(s.currentSettings())

	for _, sh := range shares {
		if !sh.Enabled {
			continue
		}
		if err := s.startSeeding(run, sh); err != nil {
			slog.Error("resume lan seed", "gameId", sh.GameID, "error", err)
		}
	}

	run.wg.Add(2)
	go s.announceLoop(run)
	go s.receiveLoop(run)
	return nil
}

func (s *Service) disable() {
	s.enableMu.Lock()
	defer s.enableMu.Unlock()

	s.mu.Lock()
	run := s.run
	s.run = nil
	s.liveClient.Store(nil)
	s.mu.Unlock()
	if run == nil {
		return
	}
	run.cancel()
	run.wg.Wait()
	if err := run.transport.Close(); err != nil {
		slog.Warn("close lan transport", "error", err)
	}
	run.cl.close()
}

// setHook installs a test-only observer for every emit call, guarded by the
// same mutex emit reads it under so tests can swap hooks mid-run under -race.
func (s *Service) setHook(fn func(name string, data any)) {
	s.mu.Lock()
	s.hook = fn
	s.mu.Unlock()
}

func (s *Service) emit(name string, data any) {
	platform.Emit(name, data)
	s.mu.Lock()
	hook := s.hook
	s.mu.Unlock()
	if hook != nil {
		hook(name, data)
	}
}

func (s *Service) emitHashProgress(gameID string, p Progress, done bool, errMsg string) {
	s.emit(EventHashing, HashProgress{
		GameID:         gameID,
		ProcessedBytes: p.ProcessedBytes,
		TotalBytes:     p.TotalBytes,
		CurrentFile:    p.CurrentFile,
		Done:           done,
		Error:          errMsg,
	})
}

// SetHistoryRecorder wires the journal entry a completed Receive leaves
// behind. history.Service is owned by another package; a nil fn is a valid
// "don't record" state during startup ordering.
//
//wails:ignore
func (s *Service) SetHistoryRecorder(fn func(history.Record) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorder = fn
}

func (s *Service) Shares() []Share {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.list()
}

func (s *Service) persistShare(sh Share) error {
	s.mu.Lock()
	err := s.store.put(sh)
	list := s.store.list()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.emit(EventShares, list)
	return nil
}

// undoShare puts the store back after a share was saved but could not start:
// a row marked enabled that nothing seeds would be announced as nothing and
// resumed on every start.
func (s *Service) undoShare(gameID string, previous Share, had bool, cause error) error {
	s.mu.Lock()
	var err error
	if had {
		previous.Enabled = false
		err = s.store.put(previous)
	} else {
		err = s.store.remove(gameID)
	}
	list := s.store.list()
	s.mu.Unlock()
	if err != nil {
		return errors.Join(cause, fmt.Errorf("lan: undo share: %w", err))
	}
	s.emit(EventShares, list)
	return cause
}

// Share builds (or reuses a cached build of) the torrent for an installed
// game and starts seeding it. Hashing runs outside Service.mu, tracked in
// the running instance's WaitGroup and cancelled through its ctx, so a
// multi-minute hash of a large install neither blocks Peers()/Unshare() of
// another game nor outlives Shutdown.
func (s *Service) Share(gameID string) (Share, error) {
	gameID = strings.TrimSpace(gameID)
	if gameID == "" {
		return Share{}, errEmptyGameID
	}
	if s.lib == nil {
		return Share{}, errLibraryUnavailable
	}
	game, err := s.lib.FindNative(gameID)
	if err != nil {
		return Share{}, fmt.Errorf("lan: find game: %w", err)
	}
	installDir := strings.TrimSpace(game.InstallDir)
	if installDir == "" {
		return Share{}, errNoInstallDir
	}
	if !platform.Inside(installDir, game.Executable) {
		return Share{}, errExeOutsideInstall
	}
	exeRel, err := filepath.Rel(installDir, game.Executable)
	if err != nil {
		return Share{}, fmt.Errorf("lan: relative executable path: %w", err)
	}

	s.mu.Lock()
	run := s.run
	s.mu.Unlock()
	if run == nil {
		return Share{}, errSharingDisabled
	}

	run.wg.Add(1)
	defer run.wg.Done()
	ctx := run.ctx

	fp, err := fingerprint(ctx, installDir)
	if err != nil {
		return Share{}, fmt.Errorf("lan: fingerprint %s: %w", installDir, err)
	}

	s.mu.Lock()
	cached, had := s.store.shares[gameID]
	s.mu.Unlock()

	if had && cached.Fingerprint == fp && cached.Root == installDir {
		if _, err := s.store.readTorrent(cached.InfoHash); err == nil {
			previous := cached
			cached.Enabled = true
			cached.Exe = filepath.ToSlash(exeRel)
			cached.Title = game.Title
			cached.Version = game.Version
			if err := s.persistShare(cached); err != nil {
				return Share{}, err
			}
			if err := s.startSeeding(run, cached); err != nil {
				return Share{}, s.undoShare(gameID, previous, true, err)
			}
			run.signalChanged()
			return cached, nil
		}
	}

	s.emitHashProgress(gameID, Progress{}, false, "")
	info, err := BuildInfo(ctx, installDir, func(p Progress) {
		s.emitHashProgress(gameID, p, false, "")
	})
	if err != nil {
		s.emitHashProgress(gameID, Progress{}, true, err.Error())
		return Share{}, fmt.Errorf("lan: build torrent info: %w", err)
	}
	infoHashHex, torrentBytes, err := buildTorrent(*info)
	if err != nil {
		s.emitHashProgress(gameID, Progress{}, true, err.Error())
		return Share{}, err
	}
	if err := s.store.writeTorrent(infoHashHex, torrentBytes); err != nil {
		s.emitHashProgress(gameID, Progress{}, true, err.Error())
		return Share{}, err
	}

	share := Share{
		GameID:      gameID,
		Title:       game.Title,
		Version:     game.Version,
		Exe:         filepath.ToSlash(exeRel),
		Root:        installDir,
		InfoHash:    infoHashHex,
		SizeBytes:   info.TotalLength(),
		Fingerprint: fp,
		BuiltAt:     time.Now(),
		Enabled:     true,
	}
	if err := s.persistShare(share); err != nil {
		s.emitHashProgress(gameID, Progress{}, true, err.Error())
		return Share{}, err
	}
	s.emitHashProgress(gameID, Progress{ProcessedBytes: share.SizeBytes, TotalBytes: share.SizeBytes}, true, "")

	if err := s.startSeeding(run, share); err != nil {
		return Share{}, s.undoShare(gameID, cached, had, err)
	}
	run.signalChanged()
	return share, nil
}

func (s *Service) Unshare(gameID string) error {
	gameID = strings.TrimSpace(gameID)
	s.mu.Lock()
	sh, had := s.store.shares[gameID]
	if !had {
		s.mu.Unlock()
		return nil
	}
	sh.Enabled = false
	if err := s.store.put(sh); err != nil {
		s.mu.Unlock()
		return err
	}
	list := s.store.list()
	run := s.run
	s.mu.Unlock()
	s.emit(EventShares, list)

	if run == nil {
		return nil
	}
	run.mu.Lock()
	t, exists := run.seeded[gameID]
	delete(run.seeded, gameID)
	run.mu.Unlock()
	if exists {
		t.Drop()
	}
	run.signalChanged()
	return nil
}

func (s *Service) startSeeding(run *runState, sh Share) error {
	run.seedMu.Lock()
	defer run.seedMu.Unlock()

	run.mu.Lock()
	_, exists := run.seeded[sh.GameID]
	held := run.hashHeldLocked(sh.InfoHash)
	run.mu.Unlock()
	if exists {
		return nil
	}
	if held {
		return errAlreadyHave
	}

	data, err := s.store.readTorrent(sh.InfoHash)
	if err != nil {
		return err
	}
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("lan: parse cached torrent %s: %w", sh.InfoHash, err)
	}
	t, err := run.cl.addForSeeding(mi, sh.Root)
	if err != nil {
		return fmt.Errorf("lan: add seed torrent: %w", err)
	}
	run.mu.Lock()
	run.seeded[sh.GameID] = t
	run.mu.Unlock()
	return nil
}

func (s *Service) Peers() []Peer {
	s.mu.Lock()
	run := s.run
	s.mu.Unlock()
	if run == nil {
		return []Peer{}
	}
	return run.table.list(time.Now())
}

func (s *Service) Available() []Offer {
	s.mu.Lock()
	run := s.run
	s.mu.Unlock()
	if run == nil {
		return []Offer{}
	}
	return run.table.available(time.Now())
}

func (s *Service) StatsOf() Stats {
	s.mu.Lock()
	run := s.run
	shares := s.store.list()
	s.mu.Unlock()

	active := 0
	for _, sh := range shares {
		if sh.Enabled {
			active++
		}
	}
	if run == nil {
		return Stats{Rejected: map[string]int64{}, SharesActive: active}
	}
	sent, received, rejected := run.stats.snapshot()
	now := time.Now()
	return Stats{
		AnnouncesSent:     sent,
		AnnouncesReceived: received,
		Rejected:          rejected,
		PeersKnown:        len(run.table.list(now)),
		OffersKnown:       len(run.table.available(now)),
		SharesActive:      active,
	}
}

// Receive starts downloading the share (infoHash) offered by peerID. The
// peer is added explicitly from the announce's own source address, never
// from the announce content, and the torrent carries no trackers or DHT:
// discovery happens once, over UDP, and the transfer itself is a direct
// BitTorrent connection to that one peer.
func (s *Service) Receive(infoHash, peerID string) (Transfer, error) {
	infoHash = strings.ToLower(strings.TrimSpace(infoHash))
	peerID = strings.ToLower(strings.TrimSpace(peerID))
	if !infoHashRe.MatchString(infoHash) {
		return Transfer{}, errAnnounceInfoHash
	}
	if !idRe.MatchString(peerID) {
		return Transfer{}, errAnnounceID
	}
	if s.lib == nil {
		return Transfer{}, errLibraryUnavailable
	}

	// Add under s.mu: disable clears s.run under it before it waits on wg.
	s.mu.Lock()
	run := s.run
	if run != nil {
		run.wg.Add(1)
	}
	s.mu.Unlock()
	if run == nil {
		return Transfer{}, errSharingDisabled
	}
	defer run.wg.Done()
	if run.ctx.Err() != nil {
		return Transfer{}, errSharingDisabled
	}

	gamesPath := strings.TrimSpace(s.gamesPath())
	if gamesPath == "" {
		return Transfer{}, errGamesPathUnavailable
	}

	offer, ok := run.table.find(peerID, infoHash, time.Now())
	if !ok {
		return Transfer{}, errOfferNotFound
	}

	srcAddr, err := netip.ParseAddr(offer.Addr)
	if err != nil {
		return Transfer{}, fmt.Errorf("lan: peer address: %w", err)
	}
	var hash metainfo.Hash
	if err := hash.FromHexString(offer.InfoHash); err != nil {
		return Transfer{}, fmt.Errorf("lan: infohash: %w", err)
	}

	id, err := randomID()
	if err != nil {
		return Transfer{}, err
	}
	now := time.Now()
	tr := Transfer{
		ID:        id,
		InfoHash:  offer.InfoHash,
		PeerID:    peerID,
		GameID:    offer.GameID,
		Title:     offer.Title,
		Total:     offer.SizeBytes,
		Status:    TransferReceiving,
		StartedAt: now,
		UpdatedAt: now,
	}

	// The slot is taken before the folder and the torrent exist: everything
	// after this point is slow, and the check must hold until it is done.
	run.mu.Lock()
	if run.hashHeldLocked(offer.InfoHash) {
		run.mu.Unlock()
		return Transfer{}, errAlreadyHave
	}
	ts := &transferState{transfer: tr}
	run.transfers[id] = ts
	run.mu.Unlock()

	t, dest, err := s.openTransfer(run, id, offer, hash, gamesPath)
	if err != nil {
		run.mu.Lock()
		delete(run.transfers, id)
		run.mu.Unlock()
		return Transfer{}, err
	}
	peer := torrent.PeerInfo{
		Addr:    &net.TCPAddr{IP: net.IP(srcAddr.AsSlice()), Port: offer.Port},
		Source:  torrent.PeerSourceDirect,
		Trusted: true,
	}
	t.AddPeers([]torrent.PeerInfo{peer})

	transferCtx, cancel := context.WithCancel(run.ctx)

	run.mu.Lock()
	ts.t = t
	ts.cancel = cancel
	run.mu.Unlock()

	run.wg.Add(1)
	go s.watchTransfer(run, transferCtx, id, dest, offer, peer)

	s.emit(EventTransfer, tr)
	return tr, nil
}

func (s *Service) openTransfer(run *runState, id string, offer Offer, hash metainfo.Hash, gamesPath string) (*receivingTorrent, string, error) {
	if err := os.MkdirAll(gamesPath, 0o755); err != nil {
		return nil, "", err
	}
	dest := filepath.Join(gamesPath, receivingPrefix+id)
	if err := os.Mkdir(dest, 0o755); err != nil {
		return nil, "", fmt.Errorf("lan: create destination: %w", err)
	}
	t, err := run.cl.addForReceiving(hash, offer.Title, dest)
	if err != nil {
		err = fmt.Errorf("lan: add receiving torrent: %w", err)
		if rmErr := os.Remove(dest); rmErr != nil {
			return nil, "", errors.Join(err, fmt.Errorf("lan: remove unused destination: %w", rmErr))
		}
		return nil, "", err
	}
	return t, dest, nil
}

func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	run := s.run
	s.mu.Unlock()
	if run == nil {
		return errSharingDisabled
	}
	run.mu.Lock()
	ts, ok := run.transfers[id]
	run.mu.Unlock()
	if !ok {
		return errUnknownTransfer
	}
	ts.cancel()
	return nil
}

func (s *Service) transferTorrent(run *runState, id string) *receivingTorrent {
	run.mu.Lock()
	defer run.mu.Unlock()
	ts, ok := run.transfers[id]
	if !ok {
		return nil
	}
	return ts.t
}

func (s *Service) updateTransfer(run *runState, id string, mutate func(*Transfer)) {
	run.mu.Lock()
	ts, ok := run.transfers[id]
	if !ok {
		run.mu.Unlock()
		return
	}
	mutate(&ts.transfer)
	ts.transfer.UpdatedAt = time.Now()
	out := ts.transfer
	run.mu.Unlock()
	s.emit(EventTransfer, out)
}

func (s *Service) finishTransfer(run *runState, id string, status TransferStatus, err error) {
	run.mu.Lock()
	ts, ok := run.transfers[id]
	if !ok {
		run.mu.Unlock()
		return
	}
	ts.transfer.Status = status
	ts.transfer.UpdatedAt = time.Now()
	if err != nil {
		ts.transfer.Error = err.Error()
	}
	out := ts.transfer
	run.mu.Unlock()
	s.emit(EventTransfer, out)
}

// redialIfAlone hands the sender back to the engine: it dials a peer once and
// forgets it when the dial or the handshake fails, and this transfer has no
// other source, so nothing would ever connect again.
func redialIfAlone(t *torrent.Torrent, peer torrent.PeerInfo) {
	stats := t.Stats()
	if stats.TotalPeers != 0 {
		return
	}
	t.AddPeers([]torrent.PeerInfo{peer})
}

func (s *Service) watchTransfer(run *runState, ctx context.Context, id, dest string, offer Offer, peer torrent.PeerInfo) {
	defer run.wg.Done()
	t := s.transferTorrent(run, id)
	if t == nil {
		return
	}

	stop := func() {
		t.Drop()
		discardReceiving(dest)
		s.finishTransfer(run, id, TransferCancelled, ctx.Err())
	}

	ticker := time.NewTicker(transferSampleInterval)
	defer ticker.Stop()

	for waiting := true; waiting; {
		select {
		case <-t.GotInfo():
			waiting = false
		case <-ctx.Done():
			stop()
			return
		case <-ticker.C:
			if err := run.cl.refusal(dest); err != nil {
				// The peer's metainfo was rejected at storage open: the engine
				// never fires GotInfo for it, so this is the only way out.
				run.cl.forgetRefusal(dest)
				t.Drop()
				discardReceiving(dest)
				s.finishTransfer(run, id, TransferFailed, err)
				return
			}
			redialIfAlone(t.Torrent, peer)
		}
	}
	run.cl.forgetRefusal(dest)

	total := t.Info().TotalLength()
	t.DownloadAll()
	s.updateTransfer(run, id, func(tr *Transfer) { tr.Total = total })

	finish := func() {
		s.updateTransfer(run, id, func(tr *Transfer) { tr.Downloaded = total })
		// A live torrent re-stats its files for piece completion: once the
		// marker is removed it would mark the piece missing and fetch it back.
		t.Drop()
		s.completeTransfer(ctx, run, id, dest, offer, t.Torrent)
	}

	for {
		select {
		case <-ctx.Done():
			// select picks at random when both are ready, and a game that has
			// fully arrived is finished even if the launcher is closing.
			if t.Complete().Bool() {
				finish()
				return
			}
			stop()
			return
		// BytesCompleted counts written but not yet hashed chunks, so it hits
		// total before the last piece's part files are renamed into place;
		// Complete is set only after every piece's MarkComplete returned.
		case <-t.Complete().On():
			finish()
			return
		case <-ticker.C:
			redialIfAlone(t.Torrent, peer)
			completed := t.BytesCompleted()
			s.updateTransfer(run, id, func(tr *Transfer) { tr.Downloaded = completed })
		}
	}
}
