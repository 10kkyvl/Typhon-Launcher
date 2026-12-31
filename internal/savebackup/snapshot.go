package savebackup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"typhon/internal/hashdir"
	"typhon/internal/platform"

	"typhon/internal/storage"
	"typhon/internal/uierr"
)

const (
	filesDirName    = "files"
	snapshotFile    = "snapshot.json"
	partialSuffix   = ".partial"
	idTimeLayout    = "20060102-150405"
	maxIDAttempts   = 1000
	maxMetadataSize = 1 << 20
	maxNameLen      = 128
)

type dedupMode int

const (
	dedupNone dedupMode = iota
	dedupLatest
	dedupAny
)

// dedupFor keeps automatic copies from crowding out useful ones: a session or
// a pre-restore copy identical to the newest snapshot adds nothing, while a
// manual or update copy is something the player or the update asked for.
func dedupFor(kind Kind) dedupMode {
	if kind == KindSession || kind == KindPreRestore || kind == KindCloud || kind == KindLaunch {
		return dedupLatest
	}
	return dedupNone
}

// storedSnapshot is what snapshot.json keeps: the fields that describe the
// copy itself, not the ones derived on every read.
type storedSnapshot struct {
	ID         string    `json:"id"`
	GameID     string    `json:"gameId"`
	Kind       Kind      `json:"kind"`
	CreatedAt  time.Time `json:"createdAt"`
	SourcePath string    `json:"sourcePath"`
	SizeBytes  int64     `json:"sizeBytes"`
	Files      int       `json:"files"`
	Digest     string    `json:"digest"`
}

type captureOpts struct {
	dedup   dedupMode
	at      time.Time
	protect string
	rotate  bool
	// cheap lets an unchanged tree (same files, sizes, times as the newest
	// snapshot recorded) skip hashing altogether.
	cheap bool
}

func validName(s string) bool {
	if s == "" || len(s) > maxNameLen || s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

var snapshotIDPattern = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-(manual|session|update|pre-restore|cloud|launch)(-[0-9]+)?$`)

// validSnapshotID accepts exactly the shape reserveID generates, so that no
// other file in a game directory (the restore journal, a stray file) can be
// addressed as a snapshot.
func validSnapshotID(s string) bool {
	return snapshotIDPattern.MatchString(s)
}

func digestOf(entries []hashdir.Entry) string {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b hashdir.Entry) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	for _, e := range sorted {
		h.Write([]byte(e.Path))
		h.Write([]byte{0})
		h.Write([]byte(e.Hash))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// capture copies src into a new snapshot. The bool reports whether a snapshot
// was created: false with a nil error means dedup found an identical one and
// returned it. A created snapshot comes back together with the rotation error
// if trimming old copies failed. The caller holds the game lock.
func (s *Service) capture(ctx context.Context, gameID, src string, kind Kind, opts captureOpts) (Snapshot, bool, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, false, err
	}
	info, err := os.Stat(src)
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("папка сохранений %s: %w", src, err)
	}
	if !info.IsDir() {
		return Snapshot{}, false, fmt.Errorf("%w: %s", errSavesNotDir, src)
	}
	existing, err := s.list(ctx, gameID)
	if err != nil {
		return Snapshot{}, false, err
	}
	stats, err := statTree(ctx, src)
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("чтение сохранений %s: %w", src, err)
	}
	if opts.cheap && opts.dedup == dedupLatest {
		for _, snap := range existing {
			if snap.Broken {
				continue
			}
			if unchangedSince(snap, src, stats) {
				return snap, false, nil
			}
			break
		}
	}
	manifest, err := s.build(ctx, src, nil)
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("чтение сохранений %s: %w", src, err)
	}
	digest := digestOf(manifest.Entries)
	// A duplicate used for restore or migration must itself be restorable.
	// In particular, a fresh cloud download can repair a damaged local copy.
	for _, dup := range duplicates(existing, digest, kind, opts) {
		if dup.Files != len(manifest.Entries) || dup.SizeBytes != manifest.TotalSize {
			continue
		}
		if kind != KindPreRestore && kind != KindCloud && opts.dedup != dedupAny {
			if opts.cheap && dup.Path != "" {
				// Same content under new times: record them so the next launch
				// skips hashing. Losing the record only costs that speed-up.
				if err := writeStat(filepath.Dir(dup.Path), src, stats); err != nil {
					slog.Warn("refresh snapshot stat record", "snapshot", dup.ID, "error", err)
				}
			}
			return dup, false, nil
		}
		err := verifyFiles(ctx, dup.Path, manifest)
		if err == nil {
			return dup, false, nil
		}
		if !errors.Is(err, errVerify) {
			return Snapshot{}, false, err
		}
	}

	gameDir := s.gameDir(gameID)
	if err := os.MkdirAll(gameDir, 0o700); err != nil {
		return Snapshot{}, false, err
	}
	if err := platform.CheckFreeSpace(gameDir, manifest.TotalSize); err != nil {
		return Snapshot{}, false, uierr.Wrap(codeNoFreeSpace, err)
	}

	at := opts.at
	if at.IsZero() {
		at = s.now()
	}
	at = at.UTC()
	id, partial, err := reserveID(gameDir, kind, at)
	if err != nil {
		return Snapshot{}, false, err
	}
	fail := func(cause error) (Snapshot, bool, error) {
		return Snapshot{}, false, errors.Join(cause, os.RemoveAll(partial))
	}

	files := filepath.Join(partial, filesDirName)
	// Overlap fsyncs for many small files. Large streams stay sequential.
	if len(manifest.Entries) >= 16 && manifest.TotalSize/int64(len(manifest.Entries)) <= 1<<20 {
		err = platform.CopySnapshotDir(ctx, src, files)
	} else {
		err = platform.CopyDir(ctx, src, files, nil)
	}
	if err != nil {
		return fail(fmt.Errorf("копирование сохранений %s: %w", src, err))
	}
	if err := verifyFiles(ctx, files, manifest); err != nil {
		return fail(err)
	}

	snap := Snapshot{
		ID:         id,
		GameID:     gameID,
		Kind:       kind,
		CreatedAt:  at,
		SourcePath: src,
		SizeBytes:  manifest.TotalSize,
		Files:      len(manifest.Entries),
		Digest:     digest,
	}
	if err := writeStat(partial, src, stats); err != nil {
		return fail(err)
	}
	data, err := json.MarshalIndent(storedSnapshot{
		ID: snap.ID, GameID: snap.GameID, Kind: snap.Kind, CreatedAt: snap.CreatedAt, SourcePath: snap.SourcePath,
		SizeBytes: snap.SizeBytes, Files: snap.Files, Digest: snap.Digest,
	}, "", "  ")
	if err != nil {
		return fail(err)
	}
	if err := storage.WriteAtomicInExistingDir(filepath.Join(partial, snapshotFile), data); err != nil {
		return fail(err)
	}
	final := filepath.Join(gameDir, id)
	if err := os.Rename(partial, final); err != nil {
		return fail(fmt.Errorf("публикация копии %s: %w", id, err))
	}
	snap.Path = filepath.Join(final, filesDirName)
	snap.Large = snap.SizeBytes > s.largeAt

	if !opts.rotate {
		return snap, true, nil
	}
	if err := s.rotate(ctx, gameID, snap.ID, opts.protect); err != nil {
		return snap, true, fmt.Errorf("копия %s создана, но старые копии не удалены: %w", id, err)
	}
	return snap, true, nil
}

func duplicates(existing []Snapshot, digest string, kind Kind, opts captureOpts) []Snapshot {
	var out []Snapshot
	latest := true
	for _, snap := range existing {
		if snap.Broken {
			continue
		}
		switch opts.dedup {
		case dedupLatest:
			// Retrying a committed restore must not rotate out the player's
			// prior saves for a duplicate of the protected restore source.
			if (latest || snap.ID == opts.protect) && snap.Digest == digest {
				out = append(out, snap)
			}
			if opts.protect == "" || snap.ID == opts.protect {
				return out
			}
			latest = false
		case dedupAny:
			if snap.Kind == kind && snap.Digest == digest {
				out = append(out, snap)
			}
		default:
			return nil
		}
	}
	return out
}

func verifyFiles(ctx context.Context, dir string, manifest hashdir.Manifest) error {
	result, err := hashdir.Verify(ctx, dir, manifest, nil)
	if err != nil {
		return err
	}
	if len(result.Issues) > 0 {
		issue := result.Issues[0]
		return fmt.Errorf("%w: %s: %s", errVerify, issue.Path, issue.Kind)
	}
	if len(result.Extra) > 0 {
		return fmt.Errorf("%w: лишний файл %s", errVerify, result.Extra[0])
	}
	return nil
}

func reserveID(gameDir string, kind Kind, at time.Time) (id, partial string, err error) {
	base := at.Format(idTimeLayout) + "-" + string(kind)
	for n := 1; n <= maxIDAttempts; n++ {
		id = base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		final := filepath.Join(gameDir, id)
		if _, err := os.Lstat(final); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", "", err
		}
		partial = final + partialSuffix
		err := os.Mkdir(partial, 0o700)
		if err == nil {
			return id, partial, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", "", err
		}
	}
	return "", "", fmt.Errorf("не удалось подобрать свободный идентификатор копии в %s", gameDir)
}

func (s *Service) list(ctx context.Context, gameID string) ([]Snapshot, error) {
	entries, err := os.ReadDir(s.gameDir(gameID))
	if errors.Is(err, fs.ErrNotExist) {
		return []Snapshot{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("чтение списка копий: %w", err)
	}
	out := make([]Snapshot, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() || !validSnapshotID(entry.Name()) {
			continue
		}
		snap, ok := s.readSnapshot(gameID, entry.Name())
		if ok {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// readSnapshot reports false only for a directory that vanished between the
// listing and the read (a concurrent delete). Anything else that is wrong with
// a snapshot comes back marked Broken.
func (s *Service) readSnapshot(gameID, id string) (Snapshot, bool) {
	dir := filepath.Join(s.gameDir(gameID), id)
	snap, err := inspectSnapshot(gameID, id, dir)
	if err == nil {
		snap.Large = snap.SizeBytes > s.largeAt
		return snap, true
	}
	if _, statErr := os.Stat(dir); errors.Is(statErr, fs.ErrNotExist) {
		return Snapshot{}, false
	}
	return brokenSnapshot(gameID, id, dir, err), true
}

func inspectSnapshot(gameID, id, dir string) (Snapshot, error) {
	data, err := readLimited(filepath.Join(dir, snapshotFile), maxMetadataSize)
	if err != nil {
		return Snapshot{}, fmt.Errorf("snapshot.json: %w", err)
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("snapshot.json: %w", err)
	}
	switch {
	case snap.ID != id:
		return Snapshot{}, fmt.Errorf("идентификатор %q не совпадает с именем папки", snap.ID)
	case snap.GameID != gameID:
		return Snapshot{}, fmt.Errorf("копия принадлежит игре %q", snap.GameID)
	case !snap.Kind.valid():
		return Snapshot{}, fmt.Errorf("неизвестный вид копии %q", snap.Kind)
	}
	files := filepath.Join(dir, filesDirName)
	info, err := os.Stat(files)
	if err != nil {
		return Snapshot{}, fmt.Errorf("каталог files: %w", err)
	}
	if !info.IsDir() {
		return Snapshot{}, errors.New("files не является папкой")
	}
	snap.Path = files
	snap.Broken, snap.Problem = false, ""
	snap.Large, snap.PlayedAfterSeconds, snap.PlayedAfterKnown = false, 0, false
	return snap, nil
}

func brokenSnapshot(gameID, id, dir string, cause error) Snapshot {
	snap := Snapshot{ID: id, GameID: gameID, Path: dir, Broken: true, Problem: cause.Error()}
	if len(id) > len(idTimeLayout) {
		if at, err := time.Parse(idTimeLayout, id[:len(idTimeLayout)]); err == nil {
			snap.CreatedAt = at.UTC()
		}
		rest := strings.TrimPrefix(id[len(idTimeLayout):], "-")
		for _, kind := range []Kind{KindPreRestore, KindManual, KindSession, KindUpdate, KindCloud, KindLaunch} {
			if strings.HasPrefix(rest, string(kind)) {
				snap.Kind = kind
				break
			}
		}
	}
	return snap
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, limit+1))
	closeErr := f.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("файл больше %d байт", limit)
	}
	return data, nil
}

// rotate keeps the newest Limit automatic snapshots (session, update,
// pre-restore) plus every protected one and removes the rest. Manual copies
// belong to the player and are neither counted nor removed. Broken snapshots
// are neither counted nor removed: nothing about them can be trusted, so the
// player decides.
func (s *Service) rotate(ctx context.Context, gameID string, keep ...string) error {
	limit := max(s.config().SaveBackupLimit, 1)
	list, err := s.list(ctx, gameID)
	if err != nil {
		return err
	}
	kept := 0
	var errs []error
	for _, snap := range list {
		if snap.Broken || snap.Kind == KindManual {
			continue
		}
		if slices.Contains(keep, snap.ID) || kept < limit {
			kept++
			continue
		}
		if err := removeSnapshotDir(filepath.Join(s.gameDir(gameID), snap.ID)); err != nil {
			errs = append(errs, fmt.Errorf("удаление копии %s: %w", snap.ID, err))
		}
	}
	if len(errs) > 0 {
		return uierr.Wrap(codeRotationFailed, errors.Join(errs...))
	}
	return nil
}

// removeSnapshotDir hides the snapshot with one rename before deleting it, so
// a deletion that dies halfway leaves a .partial directory (swept on the next
// operation) rather than a snapshot missing half of its files.
func removeSnapshotDir(dir string) error {
	hidden := dir + partialSuffix
	if err := os.Rename(dir, hidden); err != nil {
		return err
	}
	return os.RemoveAll(hidden)
}
