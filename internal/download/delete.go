package download

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"typhon/internal/storage"
	"typhon/internal/usagestats"
)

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
	if _, haveRoot := removalRoot(d); !d.Flat && (!haveRoot || !d.rootKind.known()) {
		slog.Warn("download folder unknown, data kept", "download_id", id, "root", d.root)
		return errRootUnknown
	}
	return nil
}

func (m *Manager) clearDeleting(id string) {
	m.lockQueue()
	defer m.mu.Unlock()
	if d := m.findLocked(id); d != nil {
		d.deleting = false
	}
}

func (m *Manager) DeleteData(id string) error {
	// The claim is made under mu before the guard runs: an install that
	// registers itself afterwards sees the claim, one that registered before
	// is seen by the guard.
	m.lockQueue()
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

	m.lockQueue()
	d = m.findLocked(id)
	if err := deleteChecks(d, id); err != nil {
		m.mu.Unlock()
		return err
	}
	root, _ := removalRoot(d)
	destination, name := d.Destination, d.Name
	flat, singleFile := d.Flat, d.rootKind == payloadFile
	files := append([]FileState(nil), d.Files...)
	paths := cleanupPaths(destination, root, flat, singleFile, files)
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
	kind := d.rootKind
	if flat {
		kind = payloadFile
	}
	if err := m.addCleanupLocked(id, paths, kind); err != nil {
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
	emit(EventRemoved, RemovedEvent{ID: id})
	m.schedule()
	// With a job still winding down the teardown finishes after DeleteData
	// returns, so its failure can only be logged; without one it is the engine
	// drop and a file removal, and the result is the caller's.
	waitable := job == nil
	result := make(chan error, 1)
	started := m.startTeardownLocked(d, job, eng, func() {
		remove := func() error {
			if flat {
				return removeFlatFiles(destination, files)
			}
			return deleteContent(destination, root, singleFile)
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
	m.lockQueue()
	if m.movingLocked() {
		m.mu.Unlock()
		return errLibraryMoving
	}
	d := m.findLocked(id)
	if d == nil {
		m.mu.Unlock()
		return errNotFound
	}
	destination, name := d.Destination, d.Name
	purge := deleteData && d.Status != StatusCompleted && !d.InPlace
	root, haveRoot := removalRoot(d)
	haveRoot = haveRoot && d.rootKind.known()
	flat, singleFile := d.Flat, d.rootKind == payloadFile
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
	emit(EventRemoved, RemovedEvent{ID: id})
	m.schedule()
	started := m.startTeardownLocked(d, job, eng, func() {
		switch {
		case !purge:
		case shared:
			slog.Warn("download folder owned by another download, data kept", "download_id", id)
		case haveRoot:
			removeContent(destination, root, singleFile)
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
func (m *Manager) startTeardownLocked(d *Download, job *jobState, eng engineTorrent, cleanup func()) bool {
	if m.closing {
		return false
	}
	id, infoHash := d.ID, d.InfoHash
	// A seed may already be detaching. Its storage still owns the files.
	previous := m.teardowns[id].done
	done := m.trackTeardownLocked(d)
	return m.spawnTrackedLocked(func() {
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
		m.discardMetainfo(infoHash)
		cleanup()
	})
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
	if m.closing {
		return
	}
	d := m.findLocked(id)
	if d == nil {
		m.spawnTrackedLocked(eng.drop)
		return
	}
	done := m.trackTeardownLocked(d)
	m.spawnTrackedLocked(func() {
		defer m.finishTeardown(id, done)
		eng.drop()
	})
}

// Drop the rate sampler and verification claim only after the record
// is durably gone. The caller then tears down the engine and job.
func (m *Manager) dropLocked(id string) error {
	index := slices.IndexFunc(m.items, func(d *Download) bool { return d.ID == id })
	if index < 0 {
		return nil
	}
	next := slices.Delete(slices.Clone(m.items), index, index+1)
	if err := m.commitQueueLocked(next); err != nil {
		return err
	}
	delete(m.rates, id)
	delete(m.verified, id)
	m.notifyGoneLocked(id)
	return nil
}

// removalRoot is the folder a download's files are deleted from: the name the
// torrent carries, recorded when its metadata became known, never the title
// the download is shown under. A flat download writes into the destination
// itself and has no folder of its own to delete, and a stored value that is
// not a plain name is not trusted.
func removalRoot(d *Download) (string, bool) {
	if d.Flat || strings.Contains(d.root, "/") || !isSafeTorrentPath(d.root) {
		return "", false
	}
	return d.root, true
}

func removeContent(destination, name string, singleFile bool) {
	if err := deleteContent(destination, name, singleFile); err != nil {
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

func deleteContent(destination, name string, singleFile bool) error {
	if destination == "" || !isSafeTorrentPath(name) {
		return nil
	}
	root := filepath.Join(destination, name)
	if !singleFile {
		// A moved torrent folder may have been replaced by an unrelated
		// file or link. Its old name does not make that entry ours.
		info, err := os.Lstat(root)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		return removeAll(root)
	}
	var errs []error
	for _, path := range []string{root, root + PartFileSuffix} {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := storage.RemoveIfExists(path); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// A removed record leaves the list immediately, but its hash and files
// belong to the old engine until the last write and cleanup have finished.
type teardown struct {
	done chan struct{}
	hash string
	area string
}

func (m *Manager) trackTeardownLocked(d *Download) chan struct{} {
	if m.teardowns == nil {
		m.teardowns = make(map[string]teardown)
	}
	done := make(chan struct{})
	area, _ := areaOf(d)
	m.teardowns[d.ID] = teardown{done: done, hash: d.InfoHash, area: area}
	return done
}

func (m *Manager) finishTeardown(id string, done chan struct{}) {
	m.lockQueue()
	if m.teardowns[id].done == done {
		delete(m.teardowns, id)
	}
	close(done)
	m.mu.Unlock()
}

func (m *Manager) hashTeardownLocked(hash string) <-chan struct{} {
	for _, pending := range m.teardowns {
		if strings.EqualFold(pending.hash, hash) {
			return pending.done
		}
	}
	return nil
}
