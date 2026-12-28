package download

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"typhon/internal/dialogtext"

	"typhon/internal/redact"
	"typhon/internal/usagestats"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// metadataTimeout is a var so tests can shrink the wait instead of sleeping
// through it.
var metadataTimeout = 90 * time.Second

type pending struct {
	torrent *liveTorrent
	source  string
}

// reservation holds an infohash between a busy check and the act that depends
// on it. Discard can cancel a fetch, but a Start that succeeds owns its
// cached metadata even if the window has meanwhile closed.
type reservation struct {
	discarded   bool
	cancelFetch context.CancelFunc
}

// Requests for one source may overlap before its infohash is known. A
// duplicate that returns early must not unregister the original request.
type fetchEntry struct {
	source string
	cancel context.CancelFunc
	done   chan struct{}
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

	m.lockQueue()
	cl := m.client
	if cl == nil || m.ctx == nil || m.closing {
		err := m.noClientLocked()
		m.mu.Unlock()
		return TorrentInfo{}, err
	}
	ctx, cancel := context.WithCancel(m.ctx)
	fetch := &fetchEntry{source: source, cancel: cancel, done: make(chan struct{})}
	m.fetching[fetch] = struct{}{}
	m.wg.Add(1)
	m.mu.Unlock()
	defer func() {
		cancel()
		m.lockQueue()
		delete(m.fetching, fetch)
		close(fetch.done)
		m.mu.Unlock()
		m.wg.Done()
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
	m.lockQueue()
	for done := m.hashTeardownLocked(infoHash); done != nil; done = m.hashTeardownLocked(infoHash) {
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return TorrentInfo{}, m.fetchCancelled(cl)
		case <-done:
		}
		m.lockQueue()
	}
	if m.client != cl || ctx.Err() != nil {
		m.mu.Unlock()
		return TorrentInfo{}, m.fetchCancelled(cl)
	}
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
	m.reserved[infoHash] = reservation{cancelFetch: cancel}
	m.mu.Unlock()
	reserved := true
	defer func() {
		if reserved {
			m.releaseHash(infoHash)
		}
	}()

	lt, err := cl.add(spec, cl.metaDir, storageOpts{})
	if err != nil {
		if ctx.Err() != nil {
			return TorrentInfo{}, m.fetchCancelled(cl)
		}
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

	m.lockQueue()
	if m.client != cl || ctx.Err() != nil || m.reserved[infoHash].discarded {
		m.mu.Unlock()
		lt.drop()
		// The reservation excludes the next fetch until this stale write
		// is gone. A pending or listed download never reached this point.
		m.store.removeMetainfo(infoHash)
		return TorrentInfo{}, m.fetchCancelled(cl)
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

func kindOfRoot(info *metainfo.Info) payloadKind {
	if info.IsDir() {
		return payloadDirectory
	}
	return payloadFile
}

// Restore the deletion scope only when the saved name and the torrent
// agree. A cached folder torrent says nothing about a different path.
func (d *Download) restoreRoot(info *metainfo.Info) {
	if d.root == "" {
		d.root = info.BestName()
	}
	if d.root != info.BestName() {
		d.rootKind = ""
		return
	}
	d.rootKind = kindOfRoot(info)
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

// CancelFetchMetadata cancels all calls still reading this source.
// Each call drops its own torrent and releases its own reservation.
func (m *Manager) CancelFetchMetadata(source string) {
	source = strings.TrimSpace(source)
	m.mu.Lock()
	defer m.mu.Unlock()
	for fetch := range m.fetching {
		if fetch.source == source {
			fetch.cancel()
		}
	}
}

// DiscardMetadata lets go of a fetched torrent the window no longer wants. A
// Start that has taken it and still holds the hash learns of the discard
// through its reservation: whatever that Start would leave waiting after a
// failure is dropped. A Start that succeeds keeps its download.
func (m *Manager) DiscardMetadata(infoHash string) {
	m.lockQueue()
	p := m.pending[infoHash]
	delete(m.pending, infoHash)
	if r, held := m.reserved[infoHash]; held && p == nil {
		r.discarded = true
		m.reserved[infoHash] = r
		if r.cancelFetch != nil {
			r.cancelFetch()
		}
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if p != nil {
		p.torrent.drop()
	}
	m.discardMetainfo(infoHash)
}

func (m *Manager) discardMetainfo(infoHash string) {
	m.lockQueue()
	defer m.mu.Unlock()
	m.discardMetainfoLocked(infoHash)
}

func (m *Manager) discardMetainfoLocked(infoHash string) {
	if _, held := m.reserved[infoHash]; held || m.findByHashLocked(infoHash) != nil || m.pending[infoHash] != nil {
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
func (m *Manager) returnPending(cl *client, infoHash string, p *pending) {
	m.lockQueue()
	discarded := m.releaseStartLocked(infoHash)
	if _, taken := m.pending[infoHash]; !taken && !discarded && m.client == cl && !m.closing {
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
	m.lockQueue()
	if m.client != cl || m.closing {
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
	m.lockQueue()
	if m.client != cl || m.closing {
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
	return r.discarded
}

func (m *Manager) giveUp(infoHash string, cause error) error {
	m.lockQueue()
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
	m.lockQueue()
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
		m.returnPending(cl, infoHash, p)
		return Download{}, errNoClient
	}

	destination = strings.TrimSpace(destination)
	if destination == "" {
		m.returnPending(cl, infoHash, p)
		return Download{}, errEmptyDestination
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		slog.Error("create destination", "path", destination, "error", err)
		m.returnPending(cl, infoHash, p)
		if errors.Is(err, fs.ErrPermission) {
			return Download{}, errDestPermission
		}
		return Download{}, errDestUnavailable
	}

	info := p.torrent.t.Info()
	folder := filepath.Join(destination, info.BestName())
	if m.folderTaken(folder) {
		m.returnPending(cl, infoHash, p)
		return Download{}, errFolderTaken
	}
	files := fileStates(info, selectedIndices)
	needed, err := requiredBytes(files)
	if err != nil {
		m.returnPending(cl, infoHash, p)
		return Download{}, err
	}
	if needed == 0 {
		m.returnPending(cl, infoHash, p)
		return Download{}, errNoFilesSelected
	}
	if err := checkFreeSpace(destination, needed); err != nil {
		m.returnPending(cl, infoHash, p)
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
		rootKind:    kindOfRoot(info),
		Origin:      snapshotOrigin(origin),
		AddedAt:     time.Now(),
	}
	lt.setPriorities(selectionOf(d))
	m.watchWriteErrors(d.ID, lt)

	if err := m.keepMetainfo(infoHash, &mi, p.source, d.ID); err != nil {
		lt.drop()
		return Download{}, m.handBack(cl, infoHash, &mi, p.source, err)
	}
	m.lockQueue()
	if m.client != cl || m.closing {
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
	if err := m.appendAndPersistLocked(d); err != nil {
		m.mu.Unlock()
		lt.drop()
		return Download{}, m.handBack(cl, infoHash, &mi, p.source, fmt.Errorf("добавить загрузку: %w", err))
	}
	m.engines[d.ID] = lt
	m.markVerifiedLocked(d.ID)
	delete(m.reserved, infoHash)
	slog.Info("download added", "download_id", d.ID, "name", d.Name)
	emit(EventAdded, snapshot(d))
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
// download could not be restored, so the add is refused. The caller owns
// the hash reservation and writes without holding the manager lock.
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
