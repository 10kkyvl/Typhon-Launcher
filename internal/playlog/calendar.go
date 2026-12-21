package playlog

import "time"

// calendarDate uses UTC only for date arithmetic. A local midnight may be
// missing, which would shift a chart label onto the preceding day.
func calendarDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DayStart returns the first instant of a local date, or the next valid
// instant if a clock change skipped the entire date.
func DayStart(year int, month time.Month, day int, loc *time.Location) time.Time {
	date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	// Start before the earliest possible midnight so a repeated hour
	// belongs to the date from its first occurrence.
	return reachDate(date.Add(-24*time.Hour).In(loc), date)
}

// reachDate advances to a calendar date in the cursor's zone. If the offset
// changes before midnight, recompute there. Asking time.Date for a missing
// midnight directly can send the cursor backwards and stall the split.
func reachDate(cursor, date time.Time) time.Time {
	for {
		_, offset := cursor.Zone()
		midnight := date.Add(-time.Duration(offset) * time.Second).In(cursor.Location())
		if !midnight.After(cursor) {
			return cursor
		}
		_, change := cursor.ZoneBounds()
		if !change.After(cursor) || midnight.Before(change) {
			return midnight
		}
		cursor = change
	}
}
