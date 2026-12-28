package download

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"typhon/internal/usagestats"

	"github.com/anacrolix/torrent/metainfo"
)

const restoreFailedMessage = "не удалось восстановить загрузку"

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
	if err := m.mutateAndPersistLocked(d, "восстановить загрузку", func(d *Download) {
		d.Status = StatusVerifying
		d.Error = ""
	}); err != nil {
		return err
	}
	emit(EventUpdated, snapshot(d))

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
	m.lockQueue()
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
	m.lockQueue()
	defer m.mu.Unlock()
	for _, d := range m.items {
		if d.Status == StatusCompleted {
			if d.Seeding {
				d.Seeding = false
				emit(EventUpdated, snapshot(d))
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
		emit(EventFailed, snapshot(d))
		emit(EventUpdated, snapshot(d))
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

	var before pieceSet
	if j.trusted && !j.inPlace && !j.complete {
		m.mu.Lock()
		fc, ok := m.pieceCompletion.(*fileCompletion)
		m.mu.Unlock()
		var hash metainfo.Hash
		if err := hash.FromHexString(j.infoHash); err != nil || !ok {
			j.trusted = false
		} else {
			before = fc.snapshotPieces(hash)
		}
	}
	lt, err := m.reattach(jobCtx, cl, j)
	if err == nil && before.n > 0 {
		err = m.recoverPartPieces(jobCtx, j, lt, before)
		if err != nil {
			lt.drop()
		}
	}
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

// Reopening file storage clears the completion bits for every .part file.
// Recheck only pieces that lost their bit, since a file can change offline.
func (m *Manager) recoverPartPieces(ctx context.Context, j restoreJob, lt *liveTorrent, before pieceSet) error {
	checking := false
	for i := range min(before.n, lt.t.NumPieces()) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !before.get(i) || lt.t.Piece(i).State().Complete {
			continue
		}
		if !checking {
			if !m.setStatus(j.id, StatusVerifying, j.gen) {
				return errClientGone
			}
			checking = true
		}
		if err := lt.t.Piece(i).VerifyDataContext(ctx); err != nil {
			return fmt.Errorf("verify restored piece %d: %w", i, err)
		}
	}
	if checking {
		return lt.settlePieces(ctx)
	}
	return nil
}

func (m *Manager) replaced(gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return gen != m.gen
}

func (m *Manager) settleRestored(ctx context.Context, j restoreJob, eng engineTorrent, info *metainfo.Info) {
	m.lockQueue()
	d := m.findLocked(j.id)
	if d == nil || j.gen != m.gen {
		m.mu.Unlock()
		eng.drop()
		return
	}
	if info != nil {
		if d.root == "" {
			d.root = info.BestName()
		}
		d.singleFile = !info.IsDir()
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
		emit(EventUpdated, snapshot(d))
		if err := m.persistLocked(); err != nil {
			// This branch only flips the Seeding flag to match the engine
			// state and config that were already applied above; there is no
			// earlier, still-actionable status to roll back to, and no
			// caller to return the error to. persistLocked already flipped
			// the manager into a degraded state and emitted EventDegraded.
			slog.Error("persist restored seeding state", "download_id", j.id, "error", err)
		}
		m.mu.Unlock()
		return
	}
	// The user can pause a queued item while earlier jobs in the pass run.
	d.restorePaused = d.restorePaused || d.Status == StatusPaused
	if !j.trusted {
		d.Status = StatusVerifying
		emit(EventUpdated, snapshot(d))
		m.mu.Unlock()

		if err := eng.verify(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("verify download", "download_id", j.id, "error", err)
		}
		m.lockQueue()
	}
	defer m.mu.Unlock()
	d = m.findLocked(j.id)
	if d == nil || j.gen != m.gen {
		return
	}
	m.markVerifiedLocked(j.id)
	m.updateLocked(d, eng, time.Now())
	switch {
	case j.paused || d.restorePaused:
		eng.disallowDownload()
		eng.disallowUpload()
		m.idleLocked(d, StatusPaused)
		emit(EventUpdated, snapshot(d))
	case j.force:
		d.Status = StatusQueued
		if !m.startLocked(d) {
			emit(EventUpdated, snapshot(d))
		}
	default:
		d.Status = StatusQueued
		emit(EventUpdated, snapshot(d))
	}
	if err := m.persistLocked(); err != nil {
		// Paused/Queued/Downloading are all stable, user-actionable states,
		// unlike the StatusVerifying this job started from; rolling back to
		// Verifying here would strand the download in a status neither
		// Resume nor ForceStart accept, with no job left to move it forward
		// until the next restart. persistLocked has already surfaced the
		// failure via the degraded state and EventDegraded.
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

	m.lockQueue()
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
