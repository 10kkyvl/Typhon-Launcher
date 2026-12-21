package playlog

import (
	"path/filepath"
	"testing"
	"time"
)

func TestEachDayAcrossClockChanges(t *testing.T) {
	for _, tc := range []struct {
		zone, start, end string
		first, last      int64
	}{
		{"America/Santiago", "2024-09-07 23:30", "2024-09-08 01:30", 1800, 1800},
		{"America/Havana", "2020-10-31 23:30", "2020-11-01 01:30", 1800, 9000},
		{"Pacific/Apia", "2011-12-29 23:30", "2011-12-31 00:30", 1800, 1800},
		{"Europe/Berlin", "2024-03-31 00:00", "2024-04-01 01:00", 23 * 3600, 3600},
		{"Europe/Berlin", "2024-10-27 00:00", "2024-10-28 01:00", 25 * 3600, 3600},
	} {
		t.Run(tc.zone+"/"+tc.start[:10], func(t *testing.T) {
			loc, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			parse := func(value string) time.Time {
				t.Helper()
				at, err := time.ParseInLocation("2006-01-02 15:04", value, loc)
				if err != nil {
					t.Fatal(err)
				}
				return at
			}
			session := Session{StartedAt: parse(tc.start), EndedAt: parse(tc.end)}
			var got []DayTotal
			session.EachDay(loc, func(date string, seconds int64) {
				if len(got) >= 2 {
					t.Fatalf("date repeated after %+v", got)
				}
				got = append(got, DayTotal{Date: date, Seconds: seconds})
			})
			if len(got) != 2 || got[0] != (DayTotal{tc.start[:10], tc.first}) || got[1] != (DayTotal{tc.end[:10], tc.last}) {
				t.Fatalf("split = %+v, want %d and %d seconds", got, tc.first, tc.last)
			}
		})
	}
}

func TestWeekIncludesTheDateThatSkippedMidnight(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2024, 9, 8, 12, 0, 0, 0, loc)
	now := day
	s, err := newServiceAt(filepath.Join(t.TempDir(), "playlog.json"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	s.Record("a", day.Add(-time.Hour), day)
	for _, offset := range []int{0, 2, 6} {
		now = day.AddDate(0, 0, offset)
		stats, err := s.Stats("week")
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.Sessions("week")
		if err != nil {
			t.Fatal(err)
		}
		want := now.AddDate(0, 0, -6).Format(time.DateOnly)
		if stats.From != want || stats.To != now.Format(time.DateOnly) || rows.From != stats.From || rows.To != stats.To ||
			len(rows.Sessions) != 1 || stats.TotalSeconds != 3600 {
			t.Fatalf("week ending %s: stats = %+v, sessions = %+v", now, stats, rows)
		}
		for i, d := range stats.Days {
			if d.Date != now.AddDate(0, 0, i-6).Format(time.DateOnly) {
				t.Fatalf("day %d of week ending %s = %s", i, now, d.Date)
			}
		}
	}
}
