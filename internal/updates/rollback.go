package updates

import (
	"context"
	"errors"
	"fmt"
	"os"

	"typhon/internal/library"
	"typhon/internal/storage"
)

// HasRollback is used by relocation: moving only the current directory would
// strand its previous version and its absolute metadata at the old location.
//
//wails:ignore
func (s *Service) HasRollback(gameID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rollbacks[gameID] != nil || s.journals[gameID] != nil
}

// finishRollback is idempotent at every filesystem and metadata boundary.
// The journal survives until both the library and rollback state are saved.
func (s *Service) finishRollback(ctx context.Context, j SwapJournal) error {
	r := j.Rollback
	if r == nil || j.InstallDir == "" || j.Staging == "" || j.Previous == "" {
		return fmt.Errorf("%w: incomplete rollback journal", errSwapFailed)
	}
	backup, err := storage.Exists(j.Staging)
	if err != nil {
		return err
	}
	installed, err := storage.Exists(j.InstallDir)
	if err != nil {
		return err
	}
	if backup {
		if installed {
			replaced, err := storage.Exists(j.Previous)
			if err != nil {
				return err
			}
			if replaced {
				return fmt.Errorf("%w: ambiguous rollback directories", errSwapFailed)
			}
			if err := os.Rename(j.InstallDir, j.Previous); err != nil {
				return err
			}
		}
		if err := os.Rename(j.Staging, j.InstallDir); err != nil {
			return err
		}
	} else if !installed {
		return fmt.Errorf("%w: rollback files missing", errSwapFailed)
	}
	if s.library == nil {
		return errNoLibrary
	}
	// A card that names another folder since is left as it is: the rollback is
	// finished in its own folder and reported as not applied to the card, so
	// no start is left holding a journal it can never finish.
	_, cardErr := s.library.ApplyInstalledUpdate(ctx, library.InstalledUpdate{
		ID: j.GameID, InstallDir: r.InstallDir, Executable: r.Executable,
		Version: r.Version, VersionSource: string(VersionSourceRelease),
		ReleaseID: r.ReleaseID, SourceID: r.SourceID, DistributionID: r.DistributionID,
		ReleaseUploadedAt: r.ReleaseUploadedAt,
	})
	if cardErr != nil && !errors.Is(cardErr, library.ErrFolderChanged) {
		return cardErr
	}
	s.mu.Lock()
	old, had := s.rollbacks[j.GameID]
	delete(s.rollbacks, j.GameID)
	if err := s.persistRollbacksLocked(); err != nil {
		if had {
			s.rollbacks[j.GameID] = old
		}
		s.mu.Unlock()
		return err
	}
	// The replaced version is removed by clearJournal's cleanup phase, not
	// here: a deletion that fails or is interrupted must leave a journal that
	// the next start finishes, otherwise .replaced becomes an orphan and every
	// later Rollback is refused as "recovery is required".
	if cur := s.journals[j.GameID]; cur != nil && cur.RetainedPrevious == "" {
		cur.RetainedPrevious = j.Previous
	}
	s.mu.Unlock()
	if err := s.clearJournal(j.GameID); err != nil {
		return err
	}
	s.updateFieldsBestEffort(j.GameID, func(u *Update) { u.CanRollback = false; u.State = StateIdle; u.Plan = nil; u.Error = "" })
	s.store.removeManifest(j.GameID)
	return cardErr
}

func (s *Service) restoreSwapRollbackMetadata(j SwapJournal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.rollbacks[j.GameID]
	if j.PreviousRollback != nil {
		copyEntry := *j.PreviousRollback
		s.rollbacks[j.GameID] = &copyEntry
	} else {
		delete(s.rollbacks, j.GameID)
	}
	if err := s.persistRollbacksLocked(); err != nil {
		if had {
			s.rollbacks[j.GameID] = old
		} else {
			delete(s.rollbacks, j.GameID)
		}
		return err
	}
	return nil
}
