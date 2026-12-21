package sources

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"typhon/internal/catalog"
	"typhon/internal/storage"
)

const identityVersion = 1

// An installed game refers to its feed by source ID. Keep the association
// after removal without retaining the URL (possibly with tokens) or path.
// ValidateURL already folds the host. Paths and queries can be case sensitive.
func locationKey(kind Type, location string) string {
	if kind == TypeFile && runtime.GOOS == "windows" {
		location = strings.ToLower(location)
	}
	sum := sha256.Sum256([]byte(string(kind) + "\x00" + location))
	return hex.EncodeToString(sum[:])
}

var sourceIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func safeSourceID(id string) bool {
	return sourceIDPattern.MatchString(id) && filepath.IsLocal(id+".json")
}

func (st *store) identitiesPath() string {
	return filepath.Join(st.dir, "removed-source-ids.json")
}

func (st *store) identities() (map[string]string, error) {
	var ids map[string]string
	err := storage.Load(st.identitiesPath(), identityVersion, nil, &ids)
	if errors.Is(err, fs.ErrNotExist) {
		return make(map[string]string), nil
	}
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return nil, errors.New("empty source identity index")
	}
	seen := make(map[string]bool, len(ids))
	for key, id := range ids {
		if _, err := hex.DecodeString(key); err != nil || len(key) != sha256.Size*2 ||
			!safeSourceID(id) || seen[id] {
			return nil, errors.New("invalid source identity index")
		}
		seen[id] = true
	}
	return ids, nil
}

// Save first: if the subsequent removal fails, the still-listed source
// retains exactly the same ID and remains authoritative on restart.
func (st *store) rememberSource(src *Source) error {
	ids, err := st.identities()
	if err != nil {
		return err
	}
	if !safeSourceID(src.ID) {
		return errors.New("invalid source ID")
	}
	key := locationKey(src.Type, locationOf(src))
	if ids[key] == src.ID {
		return nil
	}
	for k, id := range ids {
		if id == src.ID && k != key {
			return errors.New("conflicting source identity")
		}
	}
	ids[key] = src.ID
	return storage.Save(st.identitiesPath(), identityVersion, ids)
}

func (s *Service) sourceIDLocked(kind Type, location string) (string, error) {
	ids, err := s.store.identities()
	if err != nil {
		return "", err
	}
	id, known := ids[locationKey(kind, location)]
	if !known {
		return catalog.NewID(), nil
	}
	if s.findLocked(id) != nil {
		return "", errors.New("source ID already in use")
	}
	// A crash between saving the shorter list and unlinking the releases
	// can leave the old cache. Never adopt it, even on a failed first fetch.
	left, err := s.store.loadReleases(id)
	if err != nil {
		return "", err
	}
	for _, item := range left {
		if item == nil || item.SourceID != id {
			return "", fmt.Errorf("foreign releases for removed source %s", id)
		}
	}
	if left != nil {
		if err := s.store.removeReleases(id); err != nil {
			return "", err
		}
	}
	return id, nil
}
