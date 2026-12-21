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

	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

// errDuplicateTask is its own sentinel for the callers here; the player reads
// the same words as for a second add from the dialog.
var errDuplicateTask = uierr.New("download.duplicate_download", "a download with this infohash is already added")

type AddRequest struct {
	Source      string `json:"source"`
	InfoHash    string `json:"infoHash"`
	Destination string `json:"destination"`
	Name        string `json:"name"`
	Origin      Origin `json:"origin"`
	Flat        bool   `json:"flat"`
	InPlace     bool   `json:"inPlace"`
	Verify      bool   `json:"verify"`
}

// AddTask registers a download without going through the interactive metadata
// step. Updates and repairs reuse the regular queue through it.
//
//wails:ignore
func (m *Manager) AddTask(ctx context.Context, req AddRequest) (Download, error) {
	if err := m.beginAdmission(req.Destination); err != nil {
		return Download{}, err
	}
	defer m.endAdmission()
	if err := m.checkOrigin(req.Origin); err != nil {
		return Download{}, err
	}
	cl, lifetime, err := m.engine()
	if err != nil {
		return Download{}, err
	}
	destination := strings.TrimSpace(req.Destination)
	if destination == "" {
		return Download{}, errEmptyDestination
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		slog.Error("create destination", "path", destination, "error", err)
		if errors.Is(err, fs.ErrPermission) {
			return Download{}, errDestPermission
		}
		return Download{}, errDestUnavailable
	}

	// Shutdown waits for admission. It must also wake a metadata wait
	// whose caller remains alive longer than the manager.
	fetchCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(lifetime, cancel)
	mi, err := m.metainfoFor(fetchCtx, cl, req.Source, req.InfoHash)
	stop()
	cancel()
	if err != nil {
		return Download{}, err
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return Download{}, errNoMetadata
	}
	if err := validateInfo(&info); err != nil {
		return Download{}, err
	}
	infoHash := mi.HashInfoBytes().HexString()
	if !m.reserveHash(infoHash) {
		return Download{}, errDuplicateTask
	}
	// Ownership of the reservation moves to spawnSettleLocked's goroutine
	// when req.Verify is set (its engine is not recorded in m.engines until
	// settleRestored runs); every other exit below releases it directly.
	transferred := false
	defer func() {
		if !transferred {
			m.releaseHash(infoHash)
		}
	}()

	// An in-place or flat task writes into a game's folder on purpose (an
	// update or a repair); only a download with a folder of its own may not
	// share it with another one, but for its own game's earlier download.
	ownFolder := !req.InPlace && !req.Flat
	folder := filepath.Join(destination, info.BestName())
	if ownFolder && m.folderTakenForTask(folder, req.Origin) {
		return Download{}, errFolderTaken
	}

	files := fileStates(&info, nil)
	needed, err := requiredBytes(files)
	if err != nil {
		return Download{}, err
	}
	if !req.InPlace {
		if err := checkFreeSpace(destination, needed); err != nil {
			return Download{}, err
		}
	}

	opts := storageOpts{flat: req.Flat, inPlace: req.InPlace}
	lt, err := cl.addMetainfo(mi, destination, opts)
	if err != nil {
		slog.Error("add torrent", "operation", "start_task", "error", err)
		return Download{}, fmt.Errorf("%w: %w", errAddTorrentFailed, err)
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = info.BestName()
	}
	d := &Download{
		ID:          newID(),
		Name:        name,
		Type:        TypeTorrent,
		Source:      req.Source,
		InfoHash:    infoHash,
		Destination: destination,
		Status:      StatusQueued,
		Total:       needed,
		ETASeconds:  -1,
		Files:       files,
		Flat:        req.Flat,
		InPlace:     req.InPlace,
		root:        info.BestName(),
		Origin:      req.Origin,
		AddedAt:     time.Now(),
	}
	lt.setPriorities(selectionOf(d))
	m.watchWriteErrors(d.ID, lt)

	if err := m.keepMetainfo(infoHash, mi, req.Source, d.ID); err != nil {
		lt.drop()
		return Download{}, err
	}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		lt.drop()
		return Download{}, errNoClient
	}
	if m.client != cl {
		m.mu.Unlock()
		lt.drop()
		return Download{}, errNetworkDown
	}
	if area, ok := areaOf(d); ok && m.claimedLocked(area) {
		m.mu.Unlock()
		lt.drop()
		return Download{}, errCleanupClaimed
	}
	if ownFolder && m.folderTakenForTaskLocked(folder, req.Origin) {
		m.mu.Unlock()
		lt.drop()
		return Download{}, errFolderTaken
	}
	m.items = append(m.items, d)
	if !req.Verify {
		m.engines[d.ID] = lt
		m.markVerifiedLocked(d.ID)
	}
	if err := m.persistLocked(); err != nil {
		m.items = m.items[:len(m.items)-1]
		if !req.Verify {
			delete(m.engines, d.ID)
		}
		m.mu.Unlock()
		lt.drop()
		return Download{}, err
	}
	m.recordUsage(usagestats.Event{
		Type:      usagestats.TypeDownloadStarted,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID: d.Origin.GameID,
		},
	})
	snap := snapshot(d)
	if req.Verify {
		if err := m.spawnSettleLocked(d.ID, infoHash, lt); err != nil { //nolint:contextcheck // инвариант 19: verify-джоба живёт под wg/ctx владельца-Manager, а не под ctx запроса AddTask, который может завершиться раньше неё
			m.items = m.items[:len(m.items)-1]
			if perr := m.persistLocked(); perr != nil {
				slog.Error("persist download rollback", "download_id", d.ID, "error", perr)
			}
			m.mu.Unlock()
			lt.drop()
			return Download{}, err
		}
		transferred = true
	} else {
		transferred = true
		delete(m.reserved, infoHash)
		m.schedule()
	}
	m.mu.Unlock()

	slog.Info("download task added", "download_id", d.ID, "name", d.Name,
		"purpose", req.Origin.Purpose, "inPlace", req.InPlace)
	emit(eventAdded, snap)
	return snap, nil
}

// spawnSettleLocked hands a freshly added torrent to a background job that
// verifies it before the download joins the schedule. It takes over the
// infohash reservation the caller holds (released once beginJob resolves,
// since m.jobs[id] or the item's removal then covers hashBusyLocked on its
// own) and returns an error instead of starting the goroutine if the manager
// has no live ctx to run it under (invariant 20: no context.Background
// fallback in a service).
func (m *Manager) spawnSettleLocked(id, infoHash string, lt *liveTorrent) error {
	ctx := m.ctx
	if ctx == nil {
		return errNoClient
	}
	gen := m.gen
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer m.releaseHash(infoHash)
		jobCtx, started := m.beginJob(ctx, id)
		if !started {
			lt.drop()
			return
		}
		defer m.endJob(id)
		m.settleRestored(jobCtx, restoreJob{id: id, infoHash: infoHash, gen: gen}, lt, lt.t.Info())
	}()
	return nil
}

// ByOrigin returns the downloads started for a given game and purpose.
//
//wails:ignore
func (m *Manager) ByOrigin(gameID string, purpose Purpose) []Download {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Download, 0, 2)
	for _, d := range m.items {
		if d.Origin.Purpose == purpose && (d.Origin.LibraryID == gameID || d.Origin.GameID == gameID) {
			out = append(out, snapshot(d))
		}
	}
	return out
}
