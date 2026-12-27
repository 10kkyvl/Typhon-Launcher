package cloudsaves

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"time"

	"typhon/internal/storage"
)

const stateVersion = 2

var migrations = map[int]storage.Migration{1: migrateTurnOnToEntries}

type gameState struct {
	LocalDigest  string    `json:"localDigest"`
	RemoteDigest string    `json:"remoteDigest"`
	SyncedAt     time.Time `json:"syncedAt"`
	Conflict     *Conflict `json:"conflict,omitempty"`
	// Excluded marks a game whose cloud copy the player deleted: passes leave
	// it alone until the player syncs it again by hand.
	Excluded bool `json:"excluded,omitempty"`
	// A lost DELETE reply leaves the previous digests and conflict intact
	// until a listing tells whether the archive is still there.
	DeletePending bool `json:"deletePending,omitempty"`
}

// syncState keeps the records by the catalog game id, the key the cloud uses,
// so the same game on another device meets the same record.
type syncState struct {
	DeviceID string               `json:"deviceId"`
	Games    map[string]gameState `json:"games"`
	// SteamOn maps a library entry the player turned sync on for (steamOff)
	// to the catalog id it was turned on with: the choice is the player's for
	// that entry and that cloud copy, not for every entry of the game.
	SteamOn map[string]string `json:"steamOn,omitempty"`
	// SteamHandOver holds the catalog ids version 1 recorded a turn-on for,
	// per catalog game, until the one Steam entry of the game takes it over
	// (handOver).
	SteamHandOver map[string]bool `json:"steamHandOver,omitempty"`
}

func (st syncState) clone() syncState {
	st.Games = maps.Clone(st.Games)
	st.SteamOn = maps.Clone(st.SteamOn)
	st.SteamHandOver = maps.Clone(st.SteamHandOver)
	return st
}

// migrateTurnOnToEntries moves version 1's steamOptIn out of the game records
// into SteamHandOver. The library is not at hand here, so the entry that
// takes a turn-on over is chosen once the service sees the library.
func migrateTurnOnToEntries(raw json.RawMessage) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc == nil || doc["games"] == nil {
		return raw, nil
	}
	var games map[string]map[string]json.RawMessage
	if err := json.Unmarshal(doc["games"], &games); err != nil {
		return nil, fmt.Errorf("games: %w", err)
	}
	handOver := map[string]bool{}
	for key, record := range games {
		flag, ok := record["steamOptIn"]
		if !ok {
			continue
		}
		var on bool
		if err := json.Unmarshal(flag, &on); err != nil {
			return nil, fmt.Errorf("games.%s.steamOptIn: %w", key, err)
		}
		if on {
			handOver[key] = true
		}
		delete(record, "steamOptIn")
	}
	encoded, err := json.Marshal(games)
	if err != nil {
		return nil, err
	}
	doc["games"] = encoded
	if len(handOver) > 0 {
		if doc["steamHandOver"], err = json.Marshal(handOver); err != nil {
			return nil, err
		}
	}
	return json.Marshal(doc)
}

type store struct {
	dir   string
	write func(path string, version int, data any) error
}

func (s store) path(owner string) string {
	return filepath.Join(s.dir, fmt.Sprintf("cloud-saves-%x.json", sha256.Sum256([]byte(owner))))
}

func (s store) tmpDir() string {
	return filepath.Join(s.dir, "cloud-saves-tmp")
}

// load treats only a missing file as an empty state: any other failure means
// the recorded digests are unknown, and syncing on a guess could overwrite
// the only good copy of a save.
func (s store) load(owner string) (syncState, error) {
	var st syncState
	err := storage.Load(s.path(owner), stateVersion, migrations, &st)
	if errors.Is(err, fs.ErrNotExist) {
		return syncState{Games: map[string]gameState{}}, nil
	}
	if err != nil {
		return syncState{}, fmt.Errorf("load cloud saves state: %w", err)
	}
	if st.Games == nil {
		st.Games = map[string]gameState{}
	}
	return st, nil
}

func (s store) save(owner string, st syncState) error {
	return s.write(s.path(owner), stateVersion, st)
}
