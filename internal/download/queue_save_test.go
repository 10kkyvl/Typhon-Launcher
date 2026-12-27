package download

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestQueueSnapshotsOwnMutableFields(t *testing.T) {
	t.Parallel()
	at, uploaded, auto := time.Now(), time.Now(), true
	d := &Download{
		ID: "game", CompletedAt: &at, heldSelection: []int{1, 3},
		Origin: Origin{ReleaseUploadedAt: &uploaded, AutoInstall: &auto},
	}
	m := &Manager{items: []*Download{d}}
	view, err := m.Get(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	*view.Origin.AutoInstall = false
	*view.Origin.ReleaseUploadedAt = time.Time{}
	if !auto || uploaded.IsZero() {
		t.Error("reader can change the manager's install choice or release timestamp")
	}
	auto, uploaded = true, time.Now()
	batch := toRecord(d)
	d.heldSelection[0] = 4
	*d.Origin.AutoInstall = false
	*d.Origin.ReleaseUploadedAt = time.Time{}
	*d.CompletedAt = time.Time{}
	if batch.Selected[0] != 1 || !*batch.Origin.AutoInstall || batch.Origin.ReleaseUploadedAt.IsZero() || batch.CompletedAt.IsZero() {
		t.Error("save shares a mutable field with the live queue")
	}
}

func TestQueueSaveAllowsReadsAndSerializesWriters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &Manager{
			ctx: t.Context(), store: newStore(t.TempDir()),
			items: []*Download{{ID: "a", Status: StatusQueued}, {ID: "b", Status: StatusQueued}},
		}
		m.lockQueue()
		finish := m.beginQueueSaveLocked()
		moved := make(chan error, 1)
		marked := make(chan error, 1)
		go func() { moved <- m.MoveDown("a") }()
		go func() { marked <- m.MarkImageAttempted("a") }()
		synctest.Wait()
		if len(moved) != 0 || len(marked) != 0 {
			t.Error("a second writer bypassed the outstanding save")
		}
		if list := m.List(); len(list) != 2 || list[0].ID != "a" || list[0].ImageAttempted {
			t.Errorf("exposed speculative state: %+v", list)
		}
		finish()
		m.mu.Unlock()
		if err := <-moved; err != nil {
			t.Fatal(err)
		}
		if err := <-marked; err != nil {
			t.Fatal(err)
		}
		batch, err := m.store.load()
		if err != nil || len(batch) != 2 || batch[0].ID != "b" || batch[1].ID != "a" || !batch[1].ImageAttempted {
			t.Fatalf("concurrent changes lost on disk: %v, %v", batch, err)
		}
	})
}

func TestGoneObserverSeesTheNewQueueOnFailure(t *testing.T) {
	for _, broken := range []bool{false, true} {
		name := "saved"
		if broken {
			name = "degraded"
		}
		t.Run(name, func(t *testing.T) {
			m := newTestManager(t, 1)
			m.addTestDownload("a")
			m.addTestDownload("b")
			observed := make(chan []Download, 1)
			m.SetOnGone(func(id string) {
				if id == "a" {
					observed <- m.List()
				}
			})
			if broken {
				breakStore(t, m)
			}
			m.markFailed("a", "stopped", errors.New("failure"))
			m.wg.Wait()
			select {
			case list := <-observed:
				if len(list) != 2 || list[0].Status != StatusFailed || list[1].Status != StatusDownloading {
					t.Fatalf("failure and queue promotion reached observers separately: %v", list)
				}
			default:
				t.Fatal("missing removal notification")
			}
			if m.DegradedStatus().Degraded != broken {
				t.Fatalf("wrong persistence state, broken=%t", broken)
			}
		})
	}
}
