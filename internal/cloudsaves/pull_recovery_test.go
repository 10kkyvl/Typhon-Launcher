package cloudsaves

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/library"
	"typhon/internal/savebackup"
	"typhon/internal/settings"
)

func TestRetryPullAfterStateWriteFailureKeepsTheOnlySafetyCopy(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), changedBase)
	digest := h.seedRemote(otherDevice, "other-device")

	data, err := json.Marshal([]library.Game{{ID: gameLocal, CanonicalGameID: gameCloud, SavesDir: h.saves()}})
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, h.dir, map[string]string{"library.json": string(data)})
	lib, err := library.NewServiceAt(filepath.Join(h.dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := h.config()
	cfg.SaveBackupLimit = 1
	config := func() settings.Settings { return cfg }
	backups, err := savebackup.NewServiceAt(h.dir, config, lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := backups.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := backups.ServiceShutdown(); err != nil {
			t.Error(err)
		}
	})
	open := func() {
		t.Helper()
		svc, err := NewService(h.dir, config, h.tokenFn, h.accountFn, h.storedFn, h.client, lib, backups)
		if err != nil {
			t.Fatal(err)
		}
		h.svc = svc
		h.open()
	}

	open()
	full := errors.New("disk full")
	h.failStateWrites(full)
	if err := h.svc.PullRemote(gameLocal); !errors.Is(err, full) {
		t.Fatalf("first pull = %v", err)
	}
	if !mapsEqual(readTree(t, h.saves()), otherDevice) {
		t.Fatal("expected the restore to commit before the state write failed")
	}
	if err := h.svc.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	open()
	if err := h.svc.PullRemote(gameLocal); err != nil {
		t.Fatal(err)
	}
	if st := h.persisted(gameCloud); st.LocalDigest != digest || st.RemoteDigest != digest {
		t.Fatalf("retry did not record the restored saves: %+v", st)
	}
	list, err := backups.List(t.Context(), gameLocal)
	if err != nil {
		t.Fatal(err)
	}
	for _, snap := range list {
		if snap.Kind == savebackup.KindPreRestore {
			if err := backups.Restore(t.Context(), gameLocal, snap.ID); err != nil {
				t.Fatal(err)
			}
			if !mapsEqual(readTree(t, h.saves()), changedBase) {
				t.Fatal("safety copy did not recover the previous local saves")
			}
			return
		}
	}
	t.Fatal("retry discarded the only backup of the previous local saves")
}
