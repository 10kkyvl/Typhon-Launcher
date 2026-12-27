package cloudsaves

import (
	"errors"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/library"
	"typhon/internal/uierr"
)

func TestDeleteWithoutReplyDoesNotRecreateTheArchive(t *testing.T) {
	for _, steam := range []bool{false, true} {
		name := "native"
		if steam {
			name = "steam"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			if steam {
				h.markExternal(gameLocal, library.ProviderSteam)
			}
			writeTree(t, h.saves(), baseFiles)
			h.open()
			if err := h.svc.SyncNow(gameLocal); err != nil {
				t.Fatal(err)
			}
			lost := &account.Error{Code: account.CodeNetwork}
			h.client.deleteErr[gameCloud] = lost
			if err := h.svc.DeleteRemote(gameLocal); !errors.Is(err, lost) || uierr.Code(err) != codeNetwork {
				t.Fatalf("delete = %v", err)
			}
			// The server committed the deletion, but its reply never reached the client.
			h.client.completeDelete(gameCloud)
			writeTree(t, h.saves(), changedBase)
			h.restart()
			h.client.listErr = lost
			h.pass()
			h.advance(30 * 24 * time.Hour)
			h.restart()
			h.client.listErr = nil
			h.pass()
			h.restart()
			h.pass()
			if _, ok := h.client.remoteOf(gameCloud); ok {
				t.Fatal("a background pass republished the deleted archive")
			}
			if !mapsEqual(readTree(t, h.saves()), changedBase) {
				t.Fatal("lost offline progress")
			}
			want := codeExcluded
			if steam {
				want = codeSteamOff
			}
			if got := h.status(gameLocal); got.State != StateSkipped || got.Code != want {
				t.Fatalf("status after restart = %+v", got)
			}
			if err := h.svc.SyncNow(gameLocal); err != nil {
				t.Fatal(err)
			}
			if r, ok := h.client.remoteOf(gameCloud); !ok || !mapsEqual(unzip(t, r.zip), changedBase) {
				t.Fatal("manual sync did not publish offline progress")
			}
		})
	}
}

func TestDeleteDoesNotReachTheServerIfItsIntentCannotBeSaved(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	h.open()
	before := h.stateBytes()
	full := errors.New("disk full")
	h.failStateWrites(full)
	if err := h.svc.DeleteRemote(gameLocal); !errors.Is(err, full) {
		t.Fatalf("delete = %v", err)
	}
	if _, ok := h.client.remoteOf(gameCloud); !ok {
		t.Fatal("deleted the archive without a durable record")
	}
	if string(h.stateBytes()) != string(before) {
		t.Fatal("failed write changed state")
	}
}

func TestDeleteCompletesAfterTheRecoveryListing(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	h.open()
	lost := &account.Error{Code: account.CodeNetwork}
	h.client.deleteErr[gameCloud] = lost
	if err := h.svc.DeleteRemote(gameLocal); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	h.restart()
	writeTree(t, h.saves(), changedBase)
	h.client.beforeSend = func() {
		h.client.completeDelete(gameCloud)
		h.client.beforeSend = nil
	}
	h.pass()
	h.restart()
	h.pass()
	if _, ok := h.client.remoteOf(gameCloud); ok {
		t.Fatal("an upload retried without If-Match after the pending deletion completed")
	}
	if !mapsEqual(readTree(t, h.saves()), changedBase) || !h.persisted(gameCloud).Excluded {
		t.Fatal("the local changes and the exclusion must survive restart")
	}
}

func TestDeleteCanFinishAfterAnUnchangedListing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		conflict bool
	}{
		{"synced", false},
		{"conflict", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.conflict {
				h.recordConflict()
			} else {
				writeTree(t, h.saves(), baseFiles)
				h.pass()
			}
			h.open()
			lost := &account.Error{Code: account.CodeNetwork}
			h.client.deleteErr[gameCloud] = lost
			if err := h.svc.DeleteRemote(gameLocal); !errors.Is(err, lost) {
				t.Fatal(err)
			}
			// The first list raced ahead of the server committing DELETE.
			h.restart()
			h.pass()
			h.client.completeDelete(gameCloud)
			h.restart()
			h.pass()
			if _, ok := h.client.remoteOf(gameCloud); ok || !h.persisted(gameCloud).Excluded {
				t.Fatal("an unchanged listing caused the deleted archive to be re-uploaded")
			}
		})
	}
}
