package settings

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"typhon/internal/uierr"
)

const (
	maxScheduleWindows = 32
)

var (
	ErrScheduleInvalid = uierr.New("settings.schedule_invalid", "расписание загрузок задано неверно")
)

// ScheduleWindow is a stretch of the week in which downloads may run. Days
// are time.Weekday values (0 is Sunday). A window whose To is earlier than
// From runs past midnight and belongs to the day it starts on.
type ScheduleWindow struct {
	Days []int  `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

func parseClock(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	digits := [4]byte{s[0], s[1], s[3], s[4]}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	h := int(digits[0]-'0')*10 + int(digits[1]-'0')
	m := int(digits[2]-'0')*10 + int(digits[3]-'0')
	if h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func (w ScheduleWindow) bounds() (from, to int, ok bool) {
	from, okFrom := parseClock(w.From)
	to, okTo := parseClock(w.To)
	return from, to, okFrom && okTo
}

func (w ScheduleWindow) onDay(day int) bool {
	return slices.Contains(w.Days, day)
}

// A window that does not parse never matches: sanitize refuses such a window
// before it can be stored, so only a hand-edited file could carry one.
func (w ScheduleWindow) contains(now time.Time) bool {
	from, to, ok := w.bounds()
	if !ok {
		return false
	}
	minute := now.Hour()*60 + now.Minute()
	day := int(now.Weekday())
	if from < to {
		return w.onDay(day) && minute >= from && minute < to
	}
	if minute >= from && w.onDay(day) {
		return true
	}
	return minute < to && w.onDay((day+6)%7)
}

// ScheduleAllows reports whether downloads may run at now. An empty schedule
// allows every moment.
func (s Settings) ScheduleAllows(now time.Time) bool {
	if len(s.DownloadSchedule) == 0 {
		return true
	}
	for _, w := range s.DownloadSchedule {
		if w.contains(now) {
			return true
		}
	}
	return false
}

// NextScheduleOpen returns the first start of a window after now. It reports
// false when there is no schedule or no window that can ever start.
func (s Settings) NextScheduleOpen(now time.Time) (time.Time, bool) {
	// Work in stretches of constant UTC offset. time.Date can silently
	// pick the wrong occurrence of a repeated hour or skip a missing one.
	for {
		wait, ok := s.minutesToStart(now)
		if !ok {
			return time.Time{}, false
		}
		next := now.Truncate(time.Minute).Add(time.Duration(wait) * time.Minute)
		_, change := now.ZoneBounds()
		if change.IsZero() || !change.After(now) || next.Before(change) {
			return next, true
		}
		// The clock can jump straight into the middle of a window.
		if s.ScheduleAllows(change) && !s.ScheduleAllows(change.Add(-time.Nanosecond)) {
			return change, true
		}
		now = change
	}
}

func (s Settings) minutesToStart(now time.Time) (int, bool) {
	const dayMinutes = 24 * 60
	minute := now.Hour()*60 + now.Minute()
	best := 0
	for _, w := range s.DownloadSchedule {
		from, _, ok := w.bounds()
		if !ok {
			continue
		}
		for _, day := range w.Days {
			if day < 0 || day > 6 {
				continue
			}
			wait := (day-int(now.Weekday()))*dayMinutes + from - minute
			if wait <= 0 {
				wait += 7 * dayMinutes
			}
			if best == 0 || wait < best {
				best = wait
			}
		}
	}
	return best, best != 0
}

func sanitizeSchedule(s *Settings) error {
	if len(s.DownloadSchedule) > maxScheduleWindows {
		return fmt.Errorf("%w: слишком много окон (%d, не больше %d)", ErrScheduleInvalid, len(s.DownloadSchedule), maxScheduleWindows)
	}
	for i, w := range s.DownloadSchedule {
		if err := validateWindow(w); err != nil {
			return fmt.Errorf("%w: окно %d: %w", ErrScheduleInvalid, i+1, err)
		}
	}
	return nil
}

func validateWindow(w ScheduleWindow) error {
	if len(w.Days) == 0 {
		return errors.New("не выбран ни один день")
	}
	var seen [7]bool
	for _, d := range w.Days {
		if d < 0 || d > 6 {
			return fmt.Errorf("день %d вне диапазона 0-6", d)
		}
		if seen[d] {
			return fmt.Errorf("день %d указан дважды", d)
		}
		seen[d] = true
	}
	from, okFrom := parseClock(w.From)
	if !okFrom {
		return fmt.Errorf("начало %q не в формате ЧЧ:ММ", w.From)
	}
	to, okTo := parseClock(w.To)
	if !okTo {
		return fmt.Errorf("конец %q не в формате ЧЧ:ММ", w.To)
	}
	if from == to {
		return errors.New("начало и конец совпадают")
	}
	return nil
}
