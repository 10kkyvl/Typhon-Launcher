package lan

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
	"unicode/utf8"

	"typhon/internal/history"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/storage"
	"typhon/internal/uierr"

	"github.com/anacrolix/torrent"
)

// receivingPrefix hides a transfer from "Find games", which skips dot folders:
// a process killed mid-transfer leaves the sender's marker in there, and a
// visible folder would be adopted with that marker's uninstall command.
const receivingPrefix = ".typhon-receiving-"

func receivingName(name string) bool {
	id, ok := strings.CutPrefix(name, receivingPrefix)
	return ok && idRe.MatchString(id)
}

// removeReceiving refuses anything but a real directory with a transfer ID, so a
// wrong path or a planted link cannot turn this into a delete elsewhere.
func removeReceiving(dir string) error {
	if !receivingName(filepath.Base(dir)) {
		return fmt.Errorf("lan: %s is not a receiving folder", dir)
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("lan: %s is not a directory", dir)
	}
	return os.RemoveAll(dir)
}

// discardReceiving is for a transfer headed to a failed or cancelled status:
// that status is what the user must see, and sweepReceiving retries on the next
// start, so a folder that would not go can only be logged.
func discardReceiving(dir string) {
	if err := removeReceiving(dir); err != nil {
		slog.Warn("remove receiving folder", "dir", dir, "error", err)
	}
}

// sweepReceiving deletes what a killed process left behind. Transfers do not
// resume, so such a folder is garbage. Everything here is logged only: leftovers
// are hidden from "Find games" and cannot stop sharing from starting.
func sweepReceiving(ctx context.Context, gamesPath string) {
	if strings.TrimSpace(gamesPath) == "" {
		return
	}
	entries, err := os.ReadDir(gamesPath)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		slog.Warn("scan games folder for receiving leftovers", "dir", gamesPath, "error", err)
		return
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if !receivingName(entry.Name()) {
			continue
		}
		path := filepath.Join(gamesPath, entry.Name())
		// Windows reports a junction as irregular, not as a link.
		if entry.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !entry.IsDir() {
			slog.Warn("refuse to sweep a receiving leftover that is not a folder", "path", path)
			continue
		}
		discardReceiving(path)
	}
}

// placeReceived moves a finished transfer to its visible folder. It never
// overwrites: a taken name gets the usual numbered fallback.
func placeReceived(run *runState, staging string, offer Offer) (string, error) {
	run.placeMu.Lock()
	defer run.placeMu.Unlock()

	base := filepath.Join(filepath.Dir(staging), sanitizeFolderName(offer.Title, offer.GameID))
	dest, err := reserveReceiveDirectory(base, offer.InfoHash)
	if err != nil {
		return "", err
	}
	// Windows refuses to rename onto a directory, even an empty one.
	if err := storage.Remove(dest); err != nil {
		return "", fmt.Errorf("lan: release reserved folder: %w", err)
	}
	if err := renameReceived(staging, dest); err != nil {
		return "", fmt.Errorf("lan: move received game: %w", err)
	}
	return dest, nil
}

// renameReceived is a variable so a test can make the final move fail.
var renameReceived = storage.Rename

func reserveReceiveDirectory(base, infoHash string) (string, error) {
	dest := base
	for suffix := 0; ; suffix++ {
		if suffix > 0 {
			dest = fmt.Sprintf("%s-%s-%d", base, infoHash[:8], suffix)
		}
		if err := os.Mkdir(dest, 0o755); err == nil {
			break
		} else if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("lan: create destination: %w", err)
		}
	}

	return dest, nil
}

var makeWritable = storage.MakeWritable

// clearReadOnly is a variable so a test can observe what the engine left behind.
var clearReadOnly = makeWritable

// removeForeignMarker deletes the marker a sender older than this version put
// into the transfer: its game id and uninstall command describe the sender's
// install, and "Find games" would adopt the folder by it.
func removeForeignMarker(dir string) error {
	if _, err := library.MarkerPath(dir); err != nil {
		return fmt.Errorf("lan: foreign install marker: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("lan: read received folder: %w", err)
	}
	// A case-insensitive volume finds the marker under any spelling a torrent
	// carried, and a folder can be moved from a case-sensitive one to such.
	for _, entry := range entries {
		if !strings.EqualFold(entry.Name(), library.MarkerName) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := storage.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("lan: remove foreign install marker: %w", err)
		}
	}
	return nil
}

func receivedExecutable(dest, exe string) (string, error) {
	exePath := filepath.Join(dest, filepath.FromSlash(exe))
	if !platform.Inside(dest, exePath) {
		return "", errExeOutsideInstall
	}
	info, err := os.Stat(exePath)
	if err != nil || info.IsDir() {
		return "", uierr.Wrap("lan.executable_missing", fmt.Errorf("lan: executable missing after transfer: %s", exePath))
	}
	return exePath, nil
}

func (s *Service) completeTransfer(ctx context.Context, run *runState, id, staging string, offer Offer, t *torrent.Torrent) {
	if _, err := receivedExecutable(staging, offer.Exe); err != nil {
		discardReceiving(staging)
		s.finishTransfer(run, id, TransferFailed, err)
		return
	}
	if err := removeForeignMarker(staging); err != nil {
		s.finishTransfer(run, id, TransferFailed, uierr.Wrap("lan.finish_files_failed", err))
		return
	}
	// Every byte is on disk by now: closing the launcher must not lose a fully
	// received game. run.wg still holds Shutdown until this returns.
	if err := clearReadOnly(context.WithoutCancel(ctx), staging); err != nil {
		s.finishTransfer(run, id, TransferFailed, uierr.Wrap("lan.finish_files_failed", fmt.Errorf("lan: make received files writable: %w", err)))
		return
	}
	dest, err := placeReceived(run, staging, offer)
	if err != nil {
		s.finishTransfer(run, id, TransferFailed, uierr.Wrap("lan.finish_files_failed", err))
		return
	}
	exePath, err := receivedExecutable(dest, offer.Exe)
	if err != nil {
		s.finishTransfer(run, id, TransferFailed, err)
		return
	}

	game, err := s.lib.RegisterInstalled(ctx, library.InstalledGame{
		Title:         offer.Title,
		Executable:    exePath,
		InstallDir:    dest,
		VersionSource: "lan",
		InstallType:   "lan",
	})
	if err != nil {
		s.finishTransfer(run, id, TransferFailed, uierr.Wrap("lan.register_game_failed", err))
		return
	}

	run.mu.Lock()
	ts, ok := run.transfers[id]
	var out Transfer
	if ok {
		ts.transfer.Status = TransferCompleted
		ts.transfer.Downloaded = ts.transfer.Total
		ts.transfer.UpdatedAt = time.Now()
		ts.transfer.GameID = game.ID
		out = ts.transfer
	}
	run.mu.Unlock()
	if ok {
		s.emit(EventTransfer, out)
	}

	s.mu.Lock()
	recorder := s.recorder
	s.mu.Unlock()
	if recorder == nil {
		return
	}
	if err := recorder(history.Record{
		Kind:       history.KindLanReceived,
		GameID:     game.ID,
		Title:      game.Title,
		ToVersion:  game.Version,
		Bytes:      offer.SizeBytes,
		BytesKnown: true,
		Detail:     "lan:" + offer.Host,
	}); err != nil {
		slog.Error("record lan transfer history", "error", err)
	}
}

func sanitizeFolderName(title, gameID string) string {
	name := strings.TrimSpace(title)
	if name == "" {
		name = gameID
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20:
			continue
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	// A leading dot would hide the game from "Find games", and a sender's title
	// must not be able to pose as a receiving folder the startup sweep deletes.
	out := strings.Trim(strings.TrimSpace(b.String()), " .")
	if out == "" {
		out = "lan-" + gameID
	}
	const maxBytes = 100
	if len(out) > maxBytes {
		end := maxBytes
		for !utf8.RuneStart(out[end]) {
			end--
		}
		out = strings.TrimRight(out[:end], " .")
	}
	return out
}
