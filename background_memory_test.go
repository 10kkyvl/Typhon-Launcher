package main

import (
	"runtime/metrics"
	"testing"
	"testing/synctest"
	"time"

	"typhon/internal/library"

	"github.com/wailsapp/wails/v3/pkg/events"
)

// Count forced collections only. Ordinary allocations may trigger automatic
// collections and the amount of free memory depends on the test machine.
func forcedCollections() uint64 {
	s := []metrics.Sample{{Name: "/gc/cycles/forced:gc-cycles"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

func TestBackgroundMemory(t *testing.T) {
	for _, tc := range []struct {
		name        string
		start, stop func(*backgroundMemory)
	}{
		{"minimise", func(m *backgroundMemory) { m.windowEvent(events.Common.WindowMinimise) }, func(m *backgroundMemory) { m.windowEvent(events.Common.WindowUnMinimise) }},
		{"tray", func(m *backgroundMemory) { m.windowEvent(events.Common.WindowHide) }, func(m *backgroundMemory) { m.windowEvent(events.Common.WindowShow) }},
		{"play", func(m *backgroundMemory) { m.SessionStarted(library.Game{ID: "one"}) }, func(m *backgroundMemory) { m.SessionStopped("one") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := new(backgroundMemory)
				defer m.close()
				before := forcedCollections()
				tc.start(m)
				<-time.After(time.Second)
				tc.stop(m)
				<-time.After(5 * time.Second)
				if got := forcedCollections() - before; got != 0 {
					t.Fatalf("quick return caused %d forced collections", got)
				}
				tc.start(m)
				<-time.After(5 * time.Second)
				synctest.Wait()
				if got := forcedCollections() - before; got != 1 {
					t.Fatalf("sustained background use caused %d forced collections, want one", got)
				}
				tc.stop(m)
				tc.start(m)
				<-time.After(time.Minute)
				if got := forcedCollections() - before; got != 1 {
					t.Fatalf("rapid repeat or idle timer caused %d forced collections, want one", got)
				}
				tc.stop(m)
				tc.start(m)
				<-time.After(5 * time.Second)
				synctest.Wait()
				if got := forcedCollections() - before; got != 2 {
					t.Fatalf("later background use caused %d total forced collections, want two", got)
				}
			})
		})
	}
}

func TestBackgroundMemoryOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := new(backgroundMemory)
		before := forcedCollections()
		m.SessionStarted(library.Game{ID: "one"})
		m.windowEvent(events.Common.WindowHide)
		m.SessionStarted(library.Game{ID: "two"})
		m.SessionStopped("one")
		m.windowEvent(events.Common.WindowShow)
		<-time.After(5 * time.Second)
		synctest.Wait()
		if got := forcedCollections() - before; got != 1 {
			t.Fatalf("second game still running, forced collections = %d, want one", got)
		}
		m.SessionStopped("two")
		<-time.After(time.Minute)
		m.windowEvent(events.Common.WindowMinimise)
		m.close()
		m.SessionStarted(library.Game{ID: "three"})
		<-time.After(5 * time.Second)
		if got := forcedCollections() - before; got != 1 {
			t.Fatalf("shutdown did not cancel pending work, total collections = %d", got)
		}
	})
}
