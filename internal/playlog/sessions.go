package playlog

import (
	"sort"
	"time"
)

// PlayedSession is one session of a period. Date is the local day it started
// on, the day Stats counts it under.
type PlayedSession struct {
	GameID    string    `json:"gameId"`
	Title     string    `json:"title"`
	Date      string    `json:"date"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Seconds   int64     `json:"seconds"`
}

// PeriodSessions lists the kept sessions of a period, newest first. Count is
// the number of sessions Stats counts in the same window; it exceeds the rows
// when OlderNotKept says the window starts before the kept sessions do.
type PeriodSessions struct {
	Period       string          `json:"period"`
	From         string          `json:"from"`
	To           string          `json:"to"`
	Count        int             `json:"count"`
	Sessions     []PlayedSession `json:"sessions"`
	OlderNotKept bool            `json:"olderNotKept"`
}

// reachesPastKept tells whether a window starting at first may hold sessions
// prune has already dropped: prune keeps a session while it ended within
// Retention of now.
func reachesPastKept(first, now time.Time) bool {
	return first.Before(now.Add(-Retention))
}

// Sessions lists the sessions of a period by the bounds Stats uses.
func (s *Service) Sessions(period string) (PeriodSessions, error) {
	length, ok := periodDays[period]
	if !ok {
		return PeriodSessions{}, errBadPeriod
	}

	s.mu.Lock()
	now := s.now()
	titleOf, epoch := s.titleOf, s.profileEpoch
	first, today := window(length, now)
	from, to := first.Format(dayLayout), today.Format(dayLayout)
	y, m, d := first.Date()
	start := DayStart(y, m, d, now.Location())
	result := PeriodSessions{Period: period, From: from, To: to, Sessions: []PlayedSession{}, OlderNotKept: reachesPastKept(start, now)}
	for _, day := range s.days {
		if day.Date >= from && day.Date <= to {
			result.Count += day.Sessions
		}
	}
	for _, session := range s.sessions {
		date := session.StartedAt.In(now.Location()).Format(dayLayout)
		if date < from || date > to {
			continue
		}
		result.Sessions = append(result.Sessions, PlayedSession{
			GameID:    session.GameID,
			Date:      date,
			StartedAt: session.StartedAt,
			EndedAt:   session.EndedAt,
			// Round(0) drops the monotonic reading of times recorded in this run: a
			// session that spanned a system sleep is as long as its clock times say.
			Seconds: int64(session.EndedAt.Round(0).Sub(session.StartedAt.Round(0)) / time.Second),
		})
	}
	s.mu.Unlock()

	sort.SliceStable(result.Sessions, func(i, j int) bool {
		return result.Sessions[i].StartedAt.After(result.Sessions[j].StartedAt)
	})
	result.resolveTitles(titleOf)
	if err := s.checkProfile(epoch); err != nil {
		return PeriodSessions{}, err
	}
	return result, nil
}

func (result *PeriodSessions) resolveTitles(titleOf func([]string) map[string]string) {
	if titleOf == nil || len(result.Sessions) == 0 {
		return
	}
	ids := make([]string, 0, len(result.Sessions))
	seen := make(map[string]bool, len(result.Sessions))
	for _, row := range result.Sessions {
		if !seen[row.GameID] {
			seen[row.GameID] = true
			ids = append(ids, row.GameID)
		}
	}
	titles := titleOf(ids)
	for i := range result.Sessions {
		result.Sessions[i].Title = titles[result.Sessions[i].GameID]
	}
}
