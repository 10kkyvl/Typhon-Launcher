package playlog

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"typhon/internal/uierr"
)

func titlesExceptGone(ids []string) map[string]string {
	titles := map[string]string{}
	for _, id := range ids {
		if id != "gone" {
			titles[id] = "Game " + id
		}
	}
	return titles
}

// recordAgo records a session of `hours` that ended an hour before the
// clock's time `daysAgo` days back.
func recordAgo(s *Service, id string, daysAgo, hours int) {
	end := fixedNow().AddDate(0, 0, -daysAgo).Add(-time.Hour)
	s.Record(id, end.Add(-time.Duration(hours)*time.Hour), end)
}

func TestSessionsUseTheBoundsAndCountOfStats(t *testing.T) {
	s := newTestService(t)
	s.SetTitleResolver(titlesExceptGone)
	recordAgo(s, "a", 0, 2)
	recordAgo(s, "a", 6, 1)
	recordAgo(s, "b", 7, 4)
	recordAgo(s, "gone", 29, 1)
	recordAgo(s, "b", 30, 5)
	recordAgo(s, "b", 80, 4)
	// Starts the evening before the week's first day and ends inside it:
	// Stats counts a session on the day it started, so neither side has it.
	weekStart := time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC)
	s.Record("c", weekStart.Add(-time.Hour), weekStart.Add(time.Hour))

	for _, period := range []string{"week", "month", "year"} {
		t.Run(period, func(t *testing.T) {
			stats, err := s.Stats(period)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Sessions(period)
			if err != nil {
				t.Fatal(err)
			}
			if got.Period != period || got.From != stats.From || got.To != stats.To {
				t.Fatalf("window %s %s..%s, Stats %s..%s", got.Period, got.From, got.To, stats.From, stats.To)
			}
			if got.Count != stats.Sessions {
				t.Fatalf("count %d, Stats counts %d", got.Count, stats.Sessions)
			}
			for _, row := range got.Sessions {
				if row.Date < got.From || row.Date > got.To {
					t.Fatalf("row %+v outside %s..%s", row, got.From, got.To)
				}
			}
			if !got.OlderNotKept && len(got.Sessions) != got.Count {
				t.Fatalf("%d rows for %d sessions with the whole period kept", len(got.Sessions), got.Count)
			}
		})
	}
}

func TestSessionsNewestFirstWithTitlesAndSeconds(t *testing.T) {
	s := newTestService(t)
	s.SetTitleResolver(titlesExceptGone)
	recordAgo(s, "a", 3, 1)
	recordAgo(s, "gone", 1, 2)
	recordAgo(s, "b", 0, 3)

	got, err := s.Sessions("week")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id, title string
		seconds   int64
		daysAgo   int
	}{{"b", "Game b", 3 * 3600, 0}, {"gone", "", 2 * 3600, 1}, {"a", "Game a", 3600, 3}}
	if len(got.Sessions) != len(want) || got.Count != len(want) {
		t.Fatalf("sessions %+v count %d", got.Sessions, got.Count)
	}
	for i, w := range want {
		row := got.Sessions[i]
		end := fixedNow().AddDate(0, 0, -w.daysAgo).Add(-time.Hour)
		if row.GameID != w.id || row.Title != w.title || row.Seconds != w.seconds {
			t.Fatalf("row %d = %+v, want %s %q %ds", i, row, w.id, w.title, w.seconds)
		}
		if !row.EndedAt.Equal(end) || !row.StartedAt.Equal(end.Add(-time.Duration(w.seconds)*time.Second)) {
			t.Fatalf("row %d = %s..%s", i, row.StartedAt, row.EndedAt)
		}
		if row.Date != row.StartedAt.Format(dayLayout) {
			t.Fatalf("row %d dated %s, started %s", i, row.Date, row.StartedAt)
		}
	}
}

func TestSessionsSayWhenThePeriodReachesPastTheKeptSessions(t *testing.T) {
	s := newTestService(t)
	now := fixedNow()
	kept := now.Add(-Retention + time.Minute)
	dropped := now.Add(-Retention - time.Minute)
	s.Record("kept", kept.Add(-time.Hour), kept)
	s.Record("dropped", dropped.Add(-time.Hour), dropped)

	year, err := s.Sessions("year")
	if err != nil {
		t.Fatal(err)
	}
	if !year.OlderNotKept {
		t.Fatal("a year reaches past the 90 kept days and must say so")
	}
	if len(year.Sessions) != 1 || year.Sessions[0].GameID != "kept" {
		t.Fatalf("rows = %+v, want the session inside the 90 days only", year.Sessions)
	}
	if year.Count != 2 {
		t.Fatalf("count = %d, want both sessions as Stats counts them", year.Count)
	}
	for _, period := range []string{"week", "month"} {
		got, err := s.Sessions(period)
		if err != nil {
			t.Fatal(err)
		}
		if got.OlderNotKept {
			t.Fatalf("%s lies within the kept sessions", period)
		}
	}
}

func TestSessionsKeptEdge(t *testing.T) {
	now := fixedNow()
	if reachesPastKept(now.Add(-Retention), now) {
		t.Fatal("a window starting exactly at the retention edge is whole")
	}
	if !reachesPastKept(now.Add(-Retention-time.Second), now) {
		t.Fatal("a window starting a second before the retention edge is not whole")
	}
}

func TestSessionsRefuseAnUnknownPeriod(t *testing.T) {
	s := newTestService(t)
	for _, period := range []string{"", "decade", "Week"} {
		_, err := s.Sessions(period)
		if uierr.Code(err) != "playlog.bad_period" {
			t.Fatalf("%q: err = %v", period, err)
		}
	}
}

func TestSessionsNeverWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	s, err := newServiceAt(path, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sessions("week"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("reading an empty log created the file: %v", err)
	}
	recordAgo(s, "a", 0, 1)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sessions("year"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("reading the sessions changed the file")
	}
}

// The resolver asks the library, which may call back into the log: it runs
// after the lock is released, so a resolver that reads the log does not hang.
func TestSessionsResolveTitlesOutsideTheLock(t *testing.T) {
	s := newTestService(t)
	s.SetTitleResolver(func(ids []string) map[string]string {
		s.Since(time.Time{})
		return titlesExceptGone(ids)
	})
	recordAgo(s, "a", 0, 1)
	done := make(chan PeriodSessions, 1)
	go func() {
		got, err := s.Sessions("week")
		if err != nil {
			t.Error(err)
		}
		done <- got
	}()
	select {
	case got := <-done:
		if len(got.Sessions) != 1 || got.Sessions[0].Title != "Game a" {
			t.Fatalf("got %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Sessions held the lock while resolving titles")
	}
}

func TestSessionsWhileRecording(t *testing.T) {
	s := newTestService(t)
	s.SetTitleResolver(titlesExceptGone)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 50 {
			end := fixedNow().Add(-time.Duration(i+1) * time.Minute)
			s.Record("a", end.Add(-30*time.Second), end)
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			if _, err := s.Sessions("month"); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
	got, err := s.Sessions("month")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sessions) != 50 || got.Count != 50 {
		t.Fatalf("rows %d count %d, want 50", len(got.Sessions), got.Count)
	}
}
