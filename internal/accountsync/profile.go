package accountsync

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"typhon/internal/storage"
)

const rootOwnerFile = "library-owner.json"

func profileKey(owner string) string {
	if owner == "" {
		return "guest"
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(owner)))
}

// ProfileDir fixes the original files to one identity without moving them.
// A second account starts with its own empty library AND a fresh sync ledger.
// Reusing an old ledger against an empty library would publish deletions.
func ProfileDir(root, owner string) (string, error) {
	key := profileKey(owner)
	path := filepath.Join(root, rootOwnerFile)
	var original string
	err := storage.Load(path, 1, nil, &original)
	if errors.Is(err, fs.ErrNotExist) {
		original, err = originalProfile(root, key)
		if err == nil {
			err = storage.Save(path, 1, original)
		}
	}
	if err != nil {
		return "", fmt.Errorf("read or record original library owner: %w", err)
	}
	if original != "guest" && original != "unclaimed" && !validKey(original) {
		return "", errors.New("invalid original library owner")
	}
	if key == original {
		return root, nil
	}
	return filepath.Join(root, "profiles", key), nil
}

func validKey(key string) bool {
	_, err := hex.DecodeString(key)
	return err == nil && len(key) == sha256.Size*2
}

func originalProfile(root, current string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	var previous string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "sync-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		key := strings.TrimSuffix(strings.TrimPrefix(name, "sync-"), ".json")
		if !validKey(key) {
			continue
		}
		if previous != "" {
			// Several accounts have already shared the old layout. Do not
			// guess which cards were whose or overwrite the original files.
			return "unclaimed", nil
		}
		previous = key
	}
	legacy, err := newStore(root).load()
	if err != nil {
		return "", err
	}
	if legacy.Owner != "" {
		key := profileKey(legacy.Owner)
		if previous != "" && previous != key {
			return "unclaimed", nil
		}
		return key, nil
	}
	if previous != "" {
		return previous, nil
	}
	return current, nil
}

// SelectProfile runs during sign-in, before the new session can be used by
// background work. It also runs when synchronization is turned off.
//
//wails:ignore
func (s *Service) SelectProfile(owner string, commit func() error) error {
	s.mu.Lock()
	if s.syncing {
		s.mu.Unlock()
		return ErrSyncInProgress
	}
	s.syncing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.syncing = false
		s.mu.Unlock()
	}()
	return s.selectProfile(owner, commit)
}

func (s *Service) selectProfile(owner string, commit func() error) error {
	if s.selected && s.store.owner == owner {
		return commit()
	}
	dir := s.root
	cfg, ok := s.settings.(interface {
		UseProfile(string, func() error) error
	})
	lib, hasLibrary := s.library.(interface {
		UseProfile(string, func() error) error
	})
	if ok != hasLibrary {
		return errors.New("incomplete account profile adapters")
	}
	if ok && s.accountID != nil {
		var err error
		dir, err = ProfileDir(s.root, owner)
		if err != nil {
			return err
		}
	}
	scoped := &store{dir: dir, owner: owner}
	loaded, err := scoped.loadProfile()
	if err != nil {
		return err
	}
	if loaded.Owner != "" && loaded.Owner != owner {
		return errors.New("account sync ledger has a different owner")
	}
	if ok && s.accountID != nil {
		if err := cfg.UseProfile(dir, func() error { return lib.UseProfile(dir, commit) }); err != nil {
			return fmt.Errorf("switch local profile: %w", err)
		}
	} else if err := commit(); err != nil {
		return err
	}
	s.store = scoped
	s.selected = true
	s.mu.Lock()
	s.state = loaded
	s.mu.Unlock()
	return nil
}

// Reuse the original device counters once, without modifying sync.json.
// Even an intentionally emptied per-account file takes precedence.
func (s *store) loadProfile() (syncState, error) {
	if s.owner == "" {
		return emptyState(), nil
	}
	if _, err := os.Stat(s.path()); !errors.Is(err, fs.ErrNotExist) {
		return s.load()
	}
	legacy, err := newStore(s.dir).load()
	if err != nil {
		return syncState{}, err
	}
	if legacy.Owner != "" && legacy.Owner != s.owner {
		return emptyState(), nil
	}
	return legacy, nil
}
