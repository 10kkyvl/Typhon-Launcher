package install

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"typhon/internal/download"
	"typhon/internal/platform"
)

func imageOptions(origin download.Origin) StartOptions {
	return StartOptions{Platform: origin.Platform, Title: origin.Title, Cover: origin.Cover}
}

// withImageOrigin makes the console of a download binding: a caller that does not
// name it must not install a console image as a PC game. What the caller did say
// stays, and the checks that follow refuse what does not fit an image.
func withImageOrigin(opts StartOptions, origin download.Origin) StartOptions {
	if opts.Platform != "" || origin.Platform == "" {
		return opts
	}
	opts.Platform = origin.Platform
	if opts.Title == "" {
		opts.Title = origin.Title
	}
	if opts.Cover == "" {
		opts.Cover = origin.Cover
	}
	return opts
}

// checkImageOrigin refuses at the start of a download what checkImageOptions
// would refuse at its end.
func checkImageOrigin(origin download.Origin) error {
	if origin.Platform == "" && origin.Title == "" && origin.Cover == "" {
		return nil
	}
	if origin.Purpose != download.PurposeRelease {
		return fmt.Errorf("%w: образ не обновляется и не чинится загрузкой", errImageOptions)
	}
	return checkImageOptions(imageOptions(origin))
}

// ReleaseIdentity is what the sources hold about a release on their own
// authority, as opposed to what a page sent along with it.
type ReleaseIdentity struct {
	SourceID string
	GameID   string // empty for a release matched to no game
	Platform string // empty for a PC release
}

// SetReleaseIdentity names who answers what a release is and which catalog ids
// are one game. Until it is called nothing is known about any release.
//
//wails:ignore
func (s *Service) SetReleaseIdentity(find func(releaseID string) (ReleaseIdentity, bool), sameGame func(a, b string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.release, s.sameGame = find, sameGame
}

// CheckDownloadOrigin rejects invalid console images before the manager
// accepts a download or consumes its pending metadata.
//
//wails:ignore
func (s *Service) CheckDownloadOrigin(origin download.Origin) error {
	if err := checkImageOrigin(origin); err != nil {
		return err
	}
	return s.checkImageRelease(origin)
}

// checkImageRelease refuses a console image that a request puts under a game or
// console its release does not belong to: the page fills those in, and the card
// would carry them. A release the sources do not list, or list under another
// source, is not known here, and neither is the game of an unmatched release:
// those requests go through as they came.
func (s *Service) checkImageRelease(origin download.Origin) error {
	if origin.Platform == "" || origin.ReleaseID == "" {
		return nil
	}
	s.mu.Lock()
	find, same := s.release, s.sameGame
	s.mu.Unlock()
	if find == nil {
		return nil
	}
	known, ok := find(origin.ReleaseID)
	if !ok || known.SourceID != origin.SourceID {
		return nil
	}
	if known.Platform != origin.Platform {
		return fmt.Errorf("%w: release %s is for %q, the request names %q", errImageReleaseMismatch, origin.ReleaseID, known.Platform, origin.Platform)
	}
	if known.GameID == "" || origin.GameID == "" || known.GameID == origin.GameID {
		return nil
	}
	if same != nil && same(known.GameID, origin.GameID) {
		return nil
	}
	return fmt.Errorf("%w: release %s is of game %s, the request names %s", errImageReleaseMismatch, origin.ReleaseID, known.GameID, origin.GameID)
}

// checkImageInstall is checkImageRelease for an install of a finished download:
// the download may have started before anything checked it, and the console is
// the one the install will use.
func (s *Service) checkImageInstall(origin download.Origin, platform string) error {
	if platform == "" {
		return nil
	}
	origin.Platform = platform
	return s.checkImageRelease(origin)
}

// Startup recovery and the completion callback can both hold the same
// unmarked download before either has recorded an install or refusal.
func (s *Service) beginImageAttempt(id string) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.closing || s.loadErr != nil || s.ctx.Err() != nil || s.imageAttempts[id] {
		return nil, false
	}
	s.imageAttempts[id] = true
	s.wg.Add(1)
	return func() {
		s.mu.Lock()
		delete(s.imageAttempts, id)
		s.mu.Unlock()
		s.wg.Done()
	}, true
}

// installImageDownload starts the install of a finished console image. An image
// has no step that needs the player, so the auto-install setting does not apply
// and nothing asks before the copy. With no one waiting for an answer, a refusal
// goes into the list of installs, where the player sees it and can retry.
func (s *Service) installImageDownload(d download.Download) {
	if d.ImageAttempted {
		return
	}
	finish, ok := s.beginImageAttempt(d.ID)
	if !ok {
		return
	}
	defer finish()
	if s.hasInstall(d.ID) {
		s.markImageAttempted(d.ID)
		return
	}
	// A delayed notification may outlive a refusal the player dismissed.
	current, err := s.completedDownload(d.ID)
	var item Installation
	if err == nil {
		if current.ImageAttempted || current.Origin.Platform == "" || current.Origin.Purpose != download.PurposeRelease {
			return
		}
		d = current
		item, err = s.startCompleted(d, imageOptions(d.Origin))
	}
	switch {
	case err == nil:
		slog.Info("image install started", "id", item.ID, "download", d.ID, "name", item.Name)
	case errors.Is(err, errBusy) && s.hasInstall(d.ID):
		slog.Info("image install skipped, already taken care of", "download", d.ID, "error", err)
	case imageAttemptLater(err):
		// The attempt did not take place: the next start of the launcher repeats it.
		slog.Warn("image install put off", "download", d.ID, "error", err)
		return
	default:
		if err := s.recordImageRefusal(d, err); err != nil {
			slog.Error("record refused image install", "download", d.ID, "error", err)
			return
		}
	}
	s.markImageAttempted(d.ID)
}

func imageAttemptLater(err error) bool {
	for _, later := range []error{errNotStarted, errUnavailable, errDownloadDeleting, errNotCompleted, download.ErrNotFound, context.Canceled} {
		if errors.Is(err, later) {
			return true
		}
	}
	return false
}

func (s *Service) hasInstall(downloadID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasInstallLocked(downloadID)
}

func (s *Service) hasInstallLocked(downloadID string) bool {
	for _, item := range s.items {
		if item.DownloadID == downloadID {
			return true
		}
	}
	return false
}

// markImageAttempted failing costs nothing but a look at the download on the
// next start: the install record that exists by now stops it there.
func (s *Service) markImageAttempted(downloadID string) {
	// A finished move takes the download away, possibly before this line.
	if err := s.downloads.MarkImageAttempted(downloadID); err != nil && !errors.Is(err, download.ErrNotFound) {
		slog.Error("mark image install attempted", "download", downloadID, "error", err)
	}
}

// recordImageRefusal leaves the record empty of a destination: nothing was
// chosen yet, and Retry chooses it. A release sent under another game is shown
// by the download's own name: the title and cover of the request are that
// other game's.
func (s *Service) recordImageRefusal(d download.Download, cause error) error {
	name, cover := strings.TrimSpace(d.Origin.Title), d.Origin.Cover
	if checkImageOptions(imageOptions(d.Origin)) != nil {
		name, cover = "", ""
	}
	if errors.Is(cause, errImageReleaseMismatch) {
		name, cover = gameTitle(d.Name), ""
	}
	if name == "" {
		name = s.nameFor(d)
	}
	source, err := sourceDir(d)
	if err != nil {
		cause = errors.Join(cause, err)
	}
	item := &Installation{
		ID:         newID(),
		DownloadID: d.ID,
		Name:       name,
		Type:       TypeImage,
		Status:     StatusFailed,
		SourcePath: source,
		Origin:     d.Origin,
		Platform:   d.Origin.Platform,
		Cover:      cover,
		StartedAt:  time.Now(),
		Error:      cause.Error(),
	}
	s.mu.Lock()
	if s.hasInstallLocked(d.ID) {
		s.mu.Unlock()
		return nil
	}
	s.items = append(s.items, item)
	if err := s.persistLocked(); err != nil {
		s.items = s.items[:len(s.items)-1]
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	snap := snapshotOf(item)
	s.mu.Unlock()

	slog.Warn("image install refused", "id", snap.ID, "download", d.ID, "error", cause)
	platform.Emit(EventFailed, snap)
	platform.Emit(EventUpdated, snap)
	return nil
}

// placeRefusedImage is what Start would have done for a record that never got
// that far.
func (s *Service) placeRefusedImage(item Installation, plan Plan, mode string) (string, error) {
	if err := s.checkImageNew(item); err != nil {
		return "", err
	}
	dest, err := s.imageDestination(s.config(), "", item.Platform, item.Name)
	if err != nil {
		return "", err
	}
	if s.insideGame(dest) {
		return "", fmt.Errorf("%w: %s", errDestInsideGame, dest)
	}
	if err := s.checkSpace(dest, spaceNeeded(plan, mode, s.sameVolume(plan.ContentRoot, dest))); err != nil {
		return "", err
	}
	if err := s.prepareDestination(dest, item.Name); err != nil {
		return "", err
	}
	return dest, nil
}

// resumeImageInstalls closes the gap between a download recorded as finished and
// its install recorded as started: the launcher can die there, and a completion
// can also arrive before this service is up. Downloads start first (see the
// order of Services in main.go), so the list is already read.
func (s *Service) resumeImageInstalls(ctx context.Context) {
	if s.downloads == nil {
		return
	}
	for _, d := range s.downloads.List() {
		if ctx.Err() != nil {
			return
		}
		if d.Origin.Platform != "" && d.Origin.Purpose == download.PurposeRelease && d.Status == download.StatusCompleted {
			//nolint:contextcheck // инварианты 19-20: Start берёт контекст жизни сервиса из s.ctx, его сигнатура задана биндингом и ctx не принимает
			s.installImageDownload(d)
		}
	}
}
