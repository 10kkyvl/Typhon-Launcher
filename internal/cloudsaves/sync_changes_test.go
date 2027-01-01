package cloudsaves

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"typhon/internal/account"
)

func TestUploadRefusesFilesChangedDuringArchiving(t *testing.T) {
	h := newHarness(t)
	h.open()
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	writeTree(t, h.saves(), changedBase)
	h.writeBeforeArchive(otherDevice)

	err := h.svc.SyncNow(gameLocal)
	saved, ok := h.client.remoteOf(gameCloud)
	if !ok || saved.save.Digest != contractDigest(baseFiles) {
		t.Fatal("archive assembled from a changing folder replaced the previous cloud copy")
	}
	if !errors.Is(err, errDigest) || h.persisted(gameCloud).LocalDigest != saved.save.Digest {
		t.Fatalf("err = %v, record = %+v", err, h.persisted(gameCloud))
	}
	h.restart()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatal(err)
	}
	if saved, ok := h.client.remoteOf(gameCloud); !ok || saved.save.Digest != contractDigest(otherDevice) {
		t.Fatal("retry missed the completed save")
	}
}

func TestResolveConflictRejectsAChangedCopy(t *testing.T) {
	for _, tc := range []struct {
		name         string
		keepLocal    bool
		duringUpload bool
	}{
		{"local changed before choosing cloud", false, false},
		{"cloud changed before choosing local", true, false},
		{"cloud changed during upload", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.recordConflict()
			h.open()
			newer := map[string]string{"slot1.sav": "played again", "profile/slot2.sav": "two"}
			local, remote := changedBase, otherDevice
			var err error
			if tc.duringUpload {
				remote = newer
				release := h.client.hold(gameCloud)
				defer release()
				done := make(chan error, 1)
				go func() { done <- h.svc.ResolveConflict(gameLocal, true) }()
				h.client.waitHeld(t, gameCloud)
				h.seedRemote(newer, "third-device")
				release()
				err = await(t, done, "ResolveConflict")
			} else if tc.keepLocal {
				remote = newer
				h.seedRemote(newer, "third-device")
				err = h.svc.ResolveConflict(gameLocal, true)
			} else {
				local = newer
				writeTree(t, h.saves(), newer)
				err = h.svc.ResolveConflict(gameLocal, false)
			}

			if got := readTree(t, h.saves()); !mapsEqual(got, local) {
				t.Fatalf("stale choice overwrote local progress: %v", got)
			}
			if saved, ok := h.client.remoteOf(gameCloud); !ok || !mapsEqual(unzip(t, saved.zip), remote) {
				t.Fatal("stale choice overwrote the newer cloud copy")
			}
			if !errors.Is(err, ErrConflictUnresolved) {
				t.Fatalf("ResolveConflict = %v, want unresolved conflict", err)
			}
			if tc.duringUpload {
				var clash *account.ErrSaveConflict
				if !errors.As(err, &clash) {
					t.Fatalf("lost server conflict: %v", err)
				}
			}
			if c := h.status(gameLocal).Conflict; c == nil || c.LocalDigest != contractDigest(local) || c.RemoteDigest != contractDigest(remote) {
				t.Fatalf("conflict not refreshed: %+v", c)
			}
			h.restart()
			if err := h.svc.ResolveConflict(gameLocal, tc.keepLocal); err != nil {
				t.Fatalf("retry: %v", err)
			}
			want := remote
			if tc.keepLocal {
				want = local
			}
			if got := h.persisted(gameCloud); got.Conflict != nil || got.LocalDigest != contractDigest(want) || got.RemoteDigest != got.LocalDigest {
				t.Fatalf("retry recorded %+v", got)
			}
		})
	}
}

func TestDownloadPreservesProgressMadeWhileWaiting(t *testing.T) {
	for _, path := range []string{"launch", "sync", "pull"} {
		t.Run(path, func(t *testing.T) {
			h := newHarness(t)
			remote := h.newerInCloud()
			h.open()
			release := h.client.hold(gameCloud)
			defer release()
			var done <-chan error
			if path == "launch" {
				done = h.startingAsync(context.Background(), gameLocal)
			} else {
				run := h.svc.SyncNow
				if path == "pull" {
					run = h.svc.PullRemote
				}
				result := make(chan error, 1)
				go func() { result <- run(gameLocal) }()
				done = result
			}
			h.client.waitHeld(t, gameCloud)
			writeTree(t, h.saves(), changedBase)
			release()
			err := await(t, done, path)
			if got := readTree(t, h.saves()); !mapsEqual(got, changedBase) {
				t.Fatalf("download replaced new local progress with %v", got)
			}
			if path == "launch" {
				wantBlock(t, err, codeConflictUnresolved)
			} else if !errors.Is(err, ErrConflictUnresolved) {
				t.Fatalf("operation reported %v instead of the conflict", err)
			}
			c := h.persisted(gameCloud).Conflict
			if c == nil || c.LocalDigest != contractDigest(changedBase) || c.RemoteDigest != remote {
				t.Fatalf("persisted conflict = %+v", c)
			}
			h.restart()
			wantBlock(t, h.starting(gameLocal), codeConflictUnresolved)
			if err := h.svc.ResolveConflict(gameLocal, true); err != nil {
				t.Fatal(err)
			}
			if saved, ok := h.client.remoteOf(gameCloud); !ok || saved.save.Digest != c.LocalDigest {
				t.Fatal("retry did not keep local progress")
			}
		})
	}
}

func TestDownloadStopsWhenGameIsRematched(t *testing.T) {
	h := newHarness(t)
	h.newerInCloud()
	h.open()
	release := h.client.hold(gameCloud)
	defer release()
	done := make(chan error, 1)
	go func() { done <- h.svc.SyncNow(gameLocal) }()
	h.client.waitHeld(t, gameCloud)
	h.rematch(gameLocal, "other-game")
	release()
	err := await(t, done, "SyncNow")
	if got := readTree(t, h.saves()); !mapsEqual(got, baseFiles) || err == nil {
		t.Fatalf("saves after rematch = %v, err = %v", got, err)
	}
	if got := h.persisted(gameCloud); got.LocalDigest != contractDigest(baseFiles) {
		t.Fatalf("changed sync record of former game: %+v", got)
	}
	if len(h.backups.snapshots) != 0 {
		t.Fatal("cloud archive entered the new game's backup history")
	}
}

func writeSlot(t *testing.T, root, content string) {
	t.Helper()
	writeTree(t, root, map[string]string{"slot.sav": content})
	stamp := time.Unix(1800000000, 0)
	if err := os.Chtimes(filepath.Join(root, "slot.sav"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestSyncNoticesNewBytesWithSameSizeAndModTime(t *testing.T) {
	t.Run("upload", func(t *testing.T) {
		h := newHarness(t)
		writeSlot(t, h.saves(), "one")
		h.pass()
		writeSlot(t, h.saves(), "two")
		h.pass()

		remote, ok := h.client.remoteOf(gameCloud)
		if !ok || unzip(t, remote.zip)["slot.sav"] != "two" {
			t.Fatalf("cloud missed the second save, status = %+v", h.status(gameLocal))
		}
	})

	t.Run("conflict before launch", func(t *testing.T) {
		h := newHarness(t)
		h.open()
		writeSlot(t, h.saves(), "one")
		h.pass()
		writeSlot(t, h.saves(), "two")
		h.seedRemote(otherDevice, "other-device")

		err := h.starting(gameLocal)
		if got := readTree(t, h.saves()); got["slot.sav"] != "two" {
			t.Fatalf("local progress overwritten with %v", got)
		}
		wantBlock(t, err, codeConflictUnresolved)
		if c := h.persisted(gameCloud).Conflict; c == nil || c.LocalDigest != contractDigest(readTree(t, h.saves())) {
			t.Fatalf("conflict = %+v", c)
		}
	})

	t.Run("a previously refused archive fits", func(t *testing.T) {
		h := newHarness(t)
		h.client.maxBytes = 512
		var data strings.Builder
		for i := range 256 {
			data.WriteString(contractDigest(map[string]string{"x": string(rune(i))}))
		}
		writeSlot(t, h.saves(), data.String())
		h.pass()
		if got := h.status(gameLocal); got.Code != codeTooLarge {
			t.Fatalf("setup: status = %+v", got)
		}
		content := strings.Repeat("x", data.Len())
		writeSlot(t, h.saves(), content)
		h.pass()
		remote, ok := h.client.remoteOf(gameCloud)
		if !ok || unzip(t, remote.zip)["slot.sav"] != content {
			t.Fatalf("cloud still refuses the smaller archive, status = %+v", h.status(gameLocal))
		}
	})
}

func TestUploadPreservesCloudCopyWhenFilenameCannotBeRestored(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("backslash is a path separator")
	}
	h := newHarness(t)
	h.open()
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	name := "slot\\extra.sav"
	writeTree(t, h.saves(), map[string]string{name: "extra"})
	if err := h.svc.SyncNow(gameLocal); !errors.Is(err, errInvalid) {
		t.Errorf("sync of a name refused on extraction: %v", err)
	}
	if saved, ok := h.client.remoteOf(gameCloud); !ok || saved.save.Digest != contractDigest(baseFiles) {
		t.Fatal("replaced working cloud saves with an unrestorable archive")
	}
	if err := os.Rename(filepath.Join(h.saves(), name), filepath.Join(h.saves(), "extra.sav")); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatal(err)
	}
	if saved, ok := h.client.remoteOf(gameCloud); !ok || unzip(t, saved.zip)["extra.sav"] != "extra" {
		t.Fatal("retry missed the renamed save")
	}
}

func TestUploadRejectsNamesThatCollideOnExtraction(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.sav")
	writeTree(t, dir, map[string]string{"source.sav": "data"})
	files := []treeFile{{rel: "A/slot.sav", abs: path}, {rel: "a/SLOT.sav", abs: path}}
	if _, err := buildArchive(t.Context(), dir, files, 1<<20); !errors.Is(err, errInvalid) {
		t.Fatalf("archive with case-insensitive duplicates: %v", err)
	}
}
