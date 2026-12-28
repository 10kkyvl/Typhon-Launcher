package cloudsaves

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"time"

	"typhon/internal/account"
	"typhon/internal/library"
	"typhon/internal/savebackup"
	"typhon/internal/uierr"
)

const (
	downloadSlack      = 1 << 20
	transferTimeout    = 15 * time.Minute
	codeRotationFailed = "savebackup.rotation_failed"
	codeBackupRunning  = "savebackup.game_running"
)

type mode int

const (
	modeAuto mode = iota
	modeKeepLocal
	modeKeepRemote
)

type actionKind int

const (
	actSynced actionKind = iota
	actSkip
	actUpload
	actDownload
	actConflict
)

type action struct {
	kind    actionKind
	ifMatch string
	resolve bool
	err     error
}

// decide compares three digests: what is on disk now (local), what this device
// last saw agree with the cloud (st), and what the cloud holds now (remote).
// An empty local digest means the saves folder has no files.
func decide(m mode, local string, st gameState, remote account.Save, hasRemote bool) action {
	if c := st.Conflict; m != modeAuto && c != nil && hasRemote && local != "" {
		if local == remote.Digest {
			return action{kind: actSynced}
		}
		if local != c.LocalDigest || remote.Digest != c.RemoteDigest {
			return action{kind: actConflict}
		}
	}
	switch m {
	case modeKeepLocal:
		if local == "" {
			return action{kind: actSkip, err: errEmpty}
		}
		return action{kind: actUpload, ifMatch: remote.Digest, resolve: true}
	case modeKeepRemote:
		if !hasRemote {
			return action{kind: actSkip, err: errRemoteMissing}
		}
		// A previous pull may have restored the files but failed to save
		// its record. Importing them again can evict the only safety copy.
		if local != "" && local == remote.Digest {
			return action{kind: actSynced}
		}
		return action{kind: actDownload}
	}
	if !hasRemote {
		if local == "" {
			return action{kind: actSkip, err: errEmpty}
		}
		return action{kind: actUpload}
	}
	if local == "" {
		return action{kind: actDownload}
	}
	if remote.Digest == local {
		return action{kind: actSynced}
	}
	if remote.Digest == st.RemoteDigest {
		if local == st.LocalDigest {
			return action{kind: actSynced}
		}
		return action{kind: actUpload, ifMatch: remote.Digest}
	}
	if local == st.LocalDigest {
		return action{kind: actDownload}
	}
	return action{kind: actConflict}
}

// skippable names the outcomes a pass leaves the game out with instead of
// failing it. Saves over the cloud limit are among them: the player cannot
// change the limit, and a failure would stay on the status for ever.
func skippable(err error) bool {
	for _, target := range []error{errSavesMissing, errSavesAmbig, errSavesCache, errGameRunning, errEmpty, errRemoteMissing, errExcluded, errSteamOff, errDuplicate, errTooLarge} {
		if errors.Is(err, target) {
			return true
		}
	}
	var api *account.Error
	return errors.As(err, &api) && api.Code == account.CodeSaveTooLarge
}

func fromSteam(g library.Game) bool {
	return g.External != nil && g.External.Provider == library.ProviderSteam
}

// steamOff says whether a Steam game waits for the player to turn sync on:
// Steam keeps its own cloud for most of its games, and a second copy here
// would fight it. on is the player's turn-on of this very entry
// (syncState.steamOn); a sync of the game through another entry is not one.
func steamOff(g library.Game, on bool) bool {
	return fromSteam(g) && !on
}

// leftAlone says whether passes and the launch check leave the game alone
// until the player syncs it by hand; skipReason names why.
func leftAlone(g library.Game, st gameState, on bool) bool {
	return skipReason(g, st, on) != nil
}

func skipReason(g library.Game, st gameState, on bool) error {
	switch {
	case steamOff(g, on):
		return errSteamOff
	case st.Excluded:
		return errExcluded
	}
	return nil
}

// steamOn says whether the player turned sync on for the entry g with its
// current catalog id. A turn-on version 1 recorded for the catalog id counts
// for the one Steam entry that carries it (heir), the entry handOver gives it
// to for good.
func (st syncState) steamOn(g library.Game, games []library.Game) bool {
	key := g.CanonicalGameID
	if key == "" {
		return false
	}
	if st.SteamOn[g.ID] == key {
		return true
	}
	return st.SteamHandOver[key] && heir(games, key) == g.ID
}

// heir names the Steam entry of key that takes over a turn-on recorded per
// catalog game: the only one installed, or else the only one in the library;
// "" when that does not name one entry, since such a turn-on cannot tell
// which of two entries it was given for.
func heir(games []library.Game, key string) string {
	var live, all []string
	for _, g := range games {
		if g.CanonicalGameID != key || !fromSteam(g) {
			continue
		}
		all = append(all, g.ID)
		if eligible(g) {
			live = append(live, g.ID)
		}
	}
	switch {
	case len(live) == 1:
		return live[0]
	case len(live) == 0 && len(all) == 1:
		return all[0]
	}
	return ""
}

// handOver gives each turn-on version 1 recorded per catalog game to its
// heir and reports whether it gave any. One with no heir waits: an empty or
// not yet loaded library must not take a turn-on away.
func (st *syncState) handOver(games []library.Game) bool {
	changed := false
	for key := range st.SteamHandOver {
		id := heir(games, key)
		if id == "" {
			continue
		}
		st.turnOn(id, key)
		changed = true
	}
	return changed
}

// turnOn records the player's turn-on of entry id with key; it also settles
// a turn-on of key still waiting for its entry, so no later entry takes it.
func (st *syncState) turnOn(id, key string) {
	if st.SteamOn == nil {
		st.SteamOn = map[string]string{}
	}
	st.SteamOn[id] = key
	delete(st.SteamHandOver, key)
}

// turnOff forgets every turn-on given with key, as its record is replaced or
// dropped.
func (st *syncState) turnOff(key string) {
	maps.DeleteFunc(st.SteamOn, func(_, k string) bool { return k == key })
	delete(st.SteamHandOver, key)
}

func fail(err error) outcome {
	var api *account.Error
	if errors.As(err, &api) && api.Code == account.CodeSaveBusy {
		return outcome{state: StatePending, err: err}
	}
	if skippable(err) {
		return outcome{state: StateSkipped, err: err}
	}
	return outcome{state: StateFailed, err: err}
}

// resolveRoot picks the one folder both hashing and the restore use. A saves
// folder the player set takes precedence exactly as in savebackup: when it is
// gone the tree is empty (missing) and the restore creates it, instead of
// hashing whatever detection finds elsewhere.
func (s *Service) resolveRoot(ctx context.Context, g library.Game) (root string, missing bool, err error) {
	if g.SavesDir == "" {
		root, err = s.locate(ctx, g.ID)
		return root, false, err
	}
	info, err := os.Stat(g.SavesDir)
	switch {
	case err == nil && info.IsDir():
		return g.SavesDir, false, nil
	case err == nil:
		return "", false, fmt.Errorf("%w: %s", errSavesNotDir, g.SavesDir)
	case errors.Is(err, fs.ErrNotExist):
		return g.SavesDir, true, nil
	}
	return "", false, fmt.Errorf("%w: %w", errSavesUnread, err)
}

func (s *Service) isRunning(id string) bool {
	for _, running := range s.lib.GetRunningGames() {
		if running == id {
			return true
		}
	}
	return false
}

func (s *Service) locate(ctx context.Context, id string) (string, error) {
	res, err := s.lib.LocateSaves(ctx, id)
	if err != nil {
		return "", err
	}
	switch {
	case res.Path != "":
		return res.Path, nil
	case len(res.Candidates) > 0:
		return "", fmt.Errorf("%w: вариантов %d", errSavesAmbig, len(res.Candidates))
	case len(res.Rejected) > 0:
		return "", fmt.Errorf("%w: %s; укажите папку сохранений вручную", errSavesCache, res.Rejected[0].Path)
	case res.Unreadable > 0:
		return "", fmt.Errorf("%w: каталогов %d", errSavesUnread, res.Unreadable)
	}
	return "", errSavesMissing
}

func (s *Service) localTree(ctx context.Context, g library.Game) (tree, error) {
	root, missing, err := s.resolveRoot(ctx, g)
	if err != nil || missing {
		return tree{}, err
	}
	return hashTree(ctx, root)
}

// syncGame brings one game's saves and its cloud copy together. It never
// writes to either side unless the three digests prove the other side did not
// change, and a change on both sides becomes a recorded conflict.
func (s *Service) syncGame(ctx context.Context, r *run, g library.Game, m mode) outcome {
	gameID, key := g.ID, g.CanonicalGameID
	if key == "" {
		return fail(errNoCanonicalID)
	}
	if !account.ValidSaveGameID(key) {
		return fail(errInvalidID)
	}
	st := s.gameState(key)
	remote, hasRemote := r.remote[key]
	// Never replay a delete: another device may have put a new save here.
	if st.DeletePending && !hasRemote {
		if err := s.excludeDeleted(key); err != nil {
			return fail(err)
		}
		return fail(skipReason(g, gameState{Excluded: true}, false))
	}
	if m == modeAuto {
		if err := skipReason(g, st, s.steamOn(g)); err != nil {
			return fail(err)
		}
	}
	if s.isRunning(gameID) {
		return fail(errGameRunning)
	}
	t, err := s.localTree(ctx, g)
	if err != nil {
		return fail(err)
	}
	act := decide(m, t.digest, st, remote, hasRemote)
	switch act.kind {
	case actSynced:
		return s.markSynced(key, t.digest, remote.Digest, st)
	case actSkip:
		return fail(act.err)
	case actUpload:
		return s.upload(ctx, r, key, t, act)
	case actDownload:
		return s.download(ctx, r, g, t.digest, remote, nil)
	}
	if m != modeAuto {
		return s.changedCopies(key, t, remote)
	}
	return s.conflict(key, t, st, remote)
}

// A stale choice or a change during transfer needs a fresh decision. Even
// if recording it fails, a launch must stay blocked on the conflict.
func (s *Service) changedCopies(key string, t tree, remote account.Save) outcome {
	out := s.conflict(key, t, s.gameState(key), remote)
	out.err = errors.Join(ErrConflictUnresolved, out.err)
	return out
}

func (s *Service) markSynced(key, local, remote string, st gameState) outcome {
	now := s.now()
	// An unchanged listing can precede the completion of a pending DELETE.
	// Only new evidence or an explicit sync can retire that intent.
	if st.LocalDigest == local && st.RemoteDigest == remote && st.Conflict == nil {
		return outcome{state: StateSynced, syncedAt: now}
	}
	err := s.commit(key, func(g *gameState) {
		g.LocalDigest, g.RemoteDigest, g.SyncedAt, g.Conflict = local, remote, now, nil
		g.DeletePending = false
	})
	if err != nil {
		return fail(err)
	}
	return outcome{state: StateSynced, syncedAt: now, changed: true}
}

func (s *Service) conflict(key string, t tree, st gameState, remote account.Save) outcome {
	c := &Conflict{
		LocalDigest:     t.digest,
		LocalUpdatedAt:  t.newest,
		LocalSize:       t.size,
		RemoteDigest:    remote.Digest,
		RemoteUpdatedAt: remote.UpdatedAt,
		RemoteSize:      remote.SizeBytes,
		RemoteDevice:    remote.DeviceID,
	}
	same := st.Conflict != nil && st.Conflict.LocalDigest == c.LocalDigest && st.Conflict.RemoteDigest == c.RemoteDigest
	if !same {
		if err := s.commit(key, func(g *gameState) {
			if g.Conflict == nil || g.Conflict.RemoteDigest != remote.Digest {
				g.DeletePending = false
			}
			g.Conflict = c
		}); err != nil {
			return fail(err)
		}
	}
	return outcome{state: StateConflict, conflict: c, changed: !same}
}

func (s *Service) upload(ctx context.Context, r *run, key string, t tree, act action) outcome {
	if r.list.MaxBytes <= 0 {
		return fail(errUnknownLimit)
	}
	sig := signature(t.files)
	if prev, ok := s.refused[key]; ok && prev.sig == sig && prev.limit == r.list.MaxBytes {
		return fail(prev.err)
	}
	if t.size > maxUnpackedBytes {
		return fail(fmt.Errorf("%w: файлы занимают %d байт, допустимо %d", errTooLarge, t.size, int64(maxUnpackedBytes)))
	}
	a, err := s.build(ctx, s.store.tmpDir(), t.files, r.list.MaxBytes)
	if errors.Is(err, errTooLarge) {
		// The same files cannot fit the same limit: remember the refusal until
		// a file or the limit changes, so no pass zips them again.
		s.refused[key] = refusal{sig: sig, limit: r.list.MaxBytes, err: err}
	}
	if err != nil {
		return fail(err)
	}
	delete(s.refused, key)
	defer removeTemp(a.path)
	if a.digest != t.digest {
		return fail(errDigest)
	}

	ctx = account.WithSaveSession(ctx, r.token)
	saved, err := s.send(ctx, key, a, act)
	var clash *account.ErrSaveConflict
	if errors.As(err, &clash) && clash.Current == nil && act.ifMatch != "" {
		// Our own delete may have finished after the listing. Let the next
		// pass confirm the absence instead of recreating the archive.
		if s.gameState(key).DeletePending {
			return fail(errors.Join(errRemoteMissing, err))
		}
		// The server has no record any more (deleted from another device), so the
		// digest we remembered is void: forget it and upload as a first upload.
		if cerr := s.commit(key, func(g *gameState) { g.RemoteDigest = "" }); cerr != nil {
			return fail(cerr)
		}
		act.ifMatch = ""
		saved, err = s.send(ctx, key, a, act)
		clash = nil
		if errors.As(err, &clash) {
			return fail(errConflictRetry)
		}
	}
	if errors.As(err, &clash) {
		if clash.Current == nil {
			return fail(errConflictRetry)
		}
		if act.resolve {
			out := s.changedCopies(key, t, *clash.Current)
			out.err = errors.Join(out.err, err)
			return out
		}
		return s.conflict(key, t, s.gameState(key), *clash.Current)
	}
	if err != nil {
		return fail(err)
	}
	if saved.Digest != a.digest {
		return fail(errDigest)
	}
	now := s.now()
	if err := s.commit(key, func(g *gameState) {
		g.LocalDigest, g.RemoteDigest, g.SyncedAt, g.Conflict = a.digest, saved.Digest, now, nil
		g.DeletePending = false
	}); err != nil {
		return fail(err)
	}
	s.mu.Lock()
	s.usage.UsedBytes += saved.SizeBytes - r.remote[key].SizeBytes
	s.mu.Unlock()
	r.remote[key] = saved
	return outcome{state: StateSynced, syncedAt: now, changed: true}
}

func (s *Service) send(ctx context.Context, key string, a archive, act action) (account.Save, error) {
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	f, err := os.Open(a.path)
	if err != nil {
		return account.Save{}, err
	}
	defer s.startTransfer(key)()
	saved, err := s.client.UploadSave(ctx, key, f, a.size, account.SaveUpload{
		Digest:   a.digest,
		DeviceID: s.deviceID(),
		IfMatch:  act.ifMatch,
	})
	if closeErr := f.Close(); closeErr != nil && err == nil {
		err = closeErr
	}
	return saved, err
}

func downloadLimit(maxBytes, remoteSize int64) (int64, error) {
	limit := max(maxBytes, remoteSize)
	if limit <= 0 {
		return 0, errUnknownLimit
	}
	limit += downloadSlack
	if limit > maxUnpackedBytes+downloadSlack {
		return 0, fmt.Errorf("%w: архив в облаке больше %d байт", errTooLarge, int64(maxUnpackedBytes))
	}
	return limit, nil
}

func removeTemp(path string) {
	// A leftover temporary file costs disk only and is swept at the next start.
	if err := os.RemoveAll(path); err != nil {
		slog.Warn("remove cloud saves temporary files", "path", path, "error", err)
	}
}

// Both the backup history and the restore target belong to the library
// entry. The cloud archive belongs to its catalog game at request time.
func (s *Service) checkDownloadTarget(g library.Game, check *launchCheck) error {
	current, err := s.findGame(g.ID)
	if err != nil {
		return err
	}
	// A launch already holding the game may finish if its catalog link was
	// cleared. A different link would restore another game's saves.
	unlinkedLaunch := check != nil && current.CanonicalGameID == ""
	if !unlinkedLaunch && current.CanonicalGameID != g.CanonicalGameID {
		return errGameNotFound
	}
	if current.SavesDir != g.SavesDir {
		return errSavesMissing
	}
	return nil
}

// download replaces the local saves with the cloud copy. check is the launch
// check that runs it, nil for every other caller.
func (s *Service) download(ctx context.Context, r *run, g library.Game, local string, remote account.Save, check *launchCheck) outcome {
	gameID, key := g.ID, g.CanonicalGameID
	s.claimFetch(key)
	defer s.releaseFetch(key)
	limit, err := downloadLimit(r.list.MaxBytes, remote.SizeBytes)
	if err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(s.store.tmpDir(), 0o700); err != nil {
		return fail(err)
	}
	work, err := os.MkdirTemp(s.store.tmpDir(), key+"-")
	if err != nil {
		return fail(err)
	}
	defer removeTemp(work)

	zipPath := filepath.Join(work, "save.zip")
	if err := s.fetch(account.WithSaveSession(ctx, r.token), key, zipPath, limit, remote); err != nil {
		return fail(err)
	}
	files := filepath.Join(work, "files")
	if err := os.Mkdir(files, 0o700); err != nil {
		return fail(err)
	}
	if err := extractArchive(ctx, zipPath, files); err != nil {
		return fail(err)
	}
	t, err := hashTree(ctx, files)
	if err != nil {
		return fail(err)
	}
	if t.digest != remote.Digest {
		return fail(errDigest)
	}

	if err := s.checkSession(r); err != nil {
		return fail(err)
	}
	if err := s.checkDownloadTarget(g, check); err != nil {
		return fail(err)
	}
	snap, err := s.backups.SnapshotPath(ctx, gameID, files, savebackup.KindCloud)
	if err != nil {
		rotationOnly := snap.ID != "" && uierr.Code(err) == codeRotationFailed
		if !rotationOnly {
			return fail(backupErr(err))
		}
	}
	restore := s.backups.Restore
	if check != nil {
		// The launch the check holds has the game starting; it cannot get
		// past the hook until this download ends (RestoreBeforeLaunch).
		restore = s.backups.RestoreBeforeLaunch
	}
	latest, err := s.localTree(ctx, g)
	if err != nil {
		return fail(err)
	}
	if err := s.checkSession(r); err != nil {
		return fail(err)
	}
	if err := s.checkDownloadTarget(g, check); err != nil {
		return fail(err)
	}
	if latest.digest != local && latest.digest != "" {
		if latest.digest == remote.Digest {
			return s.markSynced(key, latest.digest, remote.Digest, s.gameState(key))
		}
		return s.changedCopies(key, latest, remote)
	}
	if err := restore(ctx, gameID, snap.ID); err != nil {
		if uierr.Code(err) == codeBackupRunning {
			return fail(errGameRunning)
		}
		return fail(backupErr(err))
	}
	// The saves are in place: a launch from here on hashes them and finds
	// them equal to the cloud copy, whether or not the record below is
	// written yet.
	s.releaseFetch(key)
	now := s.now()
	if err := s.commit(key, func(g *gameState) {
		g.LocalDigest, g.RemoteDigest, g.SyncedAt, g.Conflict = remote.Digest, remote.Digest, now, nil
		g.DeletePending = false
	}); err != nil {
		return fail(err)
	}
	return outcome{state: StateSynced, syncedAt: now, changed: true}
}

func (s *Service) fetch(ctx context.Context, key, zipPath string, limit int64, remote account.Save) error {
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	f, err := os.OpenFile(zipPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer s.startTransfer(key)()
	dl, err := s.client.DownloadSave(ctx, key, f, limit)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if remote.SizeBytes > 0 && dl.Size != remote.SizeBytes {
		return fmt.Errorf("%w: получено %d байт, в облаке %d", errInvalid, dl.Size, remote.SizeBytes)
	}
	if dl.Digest != "" && dl.Digest != remote.Digest {
		return fmt.Errorf("%w: облачная копия изменилась во время загрузки", errDigest)
	}
	return nil
}

func backupErr(err error) error {
	if uierr.Code(err) != "" {
		return err
	}
	return uierr.Wrap(codeBackup, err)
}

func classify(err error) string {
	if code := uierr.Code(err); code != "" {
		return code
	}
	var clash *account.ErrSaveConflict
	if errors.As(err, &clash) {
		return codeConflictHTTP
	}
	var api *account.Error
	if errors.As(err, &api) {
		switch api.Code {
		case account.CodeSaveQuota:
			return codeQuota
		case account.CodeSaveTooLarge:
			return codeTooLarge
		case account.CodeSaveInvalid:
			return codeInvalid
		case account.CodeSaveNotFound:
			return codeRemoteMissing
		case account.CodeUnauthenticated:
			return codeUnauthorized
		case account.CodeRateLimited:
			return codeRateLimited
		case account.CodeNetwork:
			return codeNetwork
		case account.CodeSaveBusy:
			return codeBusy
		case account.CodeBlocked:
			return codeBlocked
		}
		return codeServer
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return codeCancelled
	}
	return codeFailed
}

func isNotFound(err error) bool {
	var api *account.Error
	return errors.As(err, &api) && api.Code == account.CodeSaveNotFound
}
