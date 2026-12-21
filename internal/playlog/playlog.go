package playlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"typhon/internal/settings"
	"typhon/internal/storage"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	playlogVersion = 2
	Retention      = 90 * 24 * time.Hour
	daysRetention  = 400
	eventRecorded  = "playlog:recorded"
	eventDegraded  = "playlog:degraded"
	dayLayout      = "2006-01-02"
)

type DayEntry struct {
	Date     string `json:"date"`
	GameID   string `json:"gameId"`
	Seconds  int64  `json:"seconds"`
	Longest  int64  `json:"longest"`
	Sessions int    `json:"sessions"`
}

type document struct {
	Sessions []Session  `json:"sessions"`
	Days     []DayEntry `json:"days"`
}

type Session struct {
	GameID    string    `json:"gameId"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
}

type DegradedStatus struct {
	Degraded bool   `json:"degraded"`
	Message  string `json:"message"`
}

type Service struct {
	mu       sync.Mutex
	path     string
	sessions []Session
	days     []DayEntry
	now      func() time.Time
	status   DegradedStatus
	titleOf  func(gameIDs []string) map[string]string
	// loadErr is set when the file could not be read again before the gate
	// opened; memory keeps the constructor's copy and nothing is saved over
	// the file until the next start.
	loadErr error
}

func NewService() (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	if dir == "" {
		return nil, errors.New("config dir unavailable")
	}
	return NewServiceAt(filepath.Join(dir, "playlog.json"))
}

//wails:ignore
func NewServiceAt(path string) (*Service, error) {
	return newServiceAt(path, time.Now)
}

func newServiceAt(path string, now func() time.Time) (*Service, error) {
	if path == "" {
		return nil, errors.New("playlog path unavailable")
	}
	s := &Service{path: path, now: now}
	sessions, days, err := readLog(path, now)
	if err != nil {
		return nil, err
	}
	s.sessions, s.days = sessions, days
	return s, nil
}

// readLog is the constructor's reading of the log: the file migrated to the
// current version, then pruned to the retention.
func readLog(path string, now func() time.Time) ([]Session, []DayEntry, error) {
	doc, err := load(path, now().Location())
	if err != nil {
		return nil, nil, err
	}
	at := now()
	return prune(doc.Sessions, at), pruneDays(doc.Days, at), nil
}

// ReloadBeforeGateOpens reads the log again in a successor of a seamless
// update whose old launcher has exited, before the held-back starts run: the
// old launcher records the sessions that end in its last moments, and a save
// from what the constructor read would drop them. A missing file is an empty
// log. A file that cannot be read leaves the constructor's copy in memory,
// the service degraded and every later save refused until the next start: the
// file stays the only copy of the player's play time.
//
//wails:ignore
func (s *Service) ReloadBeforeGateOpens(_ context.Context) error {
	s.mu.Lock()
	path, now := s.path, s.now
	s.mu.Unlock()
	sessions, days, err := readLog(path, now)

	if err != nil {
		status := DegradedStatus{Degraded: true, Message: err.Error()}
		s.mu.Lock()
		s.loadErr = err
		s.status = status
		s.mu.Unlock()
		slog.Error("playlog: read the play log again after the hand-over", "path", path, "error", err)
		emit(eventDegraded, status)
		return fmt.Errorf("playlog: read the play log again after the hand-over: %w", err)
	}
	s.mu.Lock()
	s.loadErr = nil
	s.sessions, s.days = sessions, days
	s.mu.Unlock()
	return nil
}

//wails:ignore
func (s *Service) SetTitleResolver(titleOf func(gameIDs []string) map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.titleOf = titleOf
}

func load(path string, loc *time.Location) (document, error) {
	var doc document
	migrations := map[int]storage.Migration{1: func(raw json.RawMessage) (json.RawMessage, error) {
		return migrateV1(raw, loc)
	}}
	err := storage.Load(path, playlogVersion, migrations, &doc)
	if errors.Is(err, fs.ErrNotExist) {
		return document{}, nil
	}
	if err != nil {
		return document{}, fmt.Errorf("load playlog %s: %w", path, err)
	}
	return doc, nil
}

func migrateV1(raw json.RawMessage, loc *time.Location) (json.RawMessage, error) {
	var sessions []Session
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &sessions); err != nil {
			return nil, fmt.Errorf("parse v1 sessions: %w", err)
		}
	}
	var days []DayEntry
	for _, session := range sessions {
		days = addToDays(days, session, loc)
	}
	return json.Marshal(document{Sessions: sessions, Days: days})
}

func addToDays(days []DayEntry, session Session, loc *time.Location) []DayEntry {
	total := int64(session.EndedAt.Round(0).Sub(session.StartedAt.Round(0)) / time.Second)
	first := true
	session.EachDay(loc, func(date string, seconds int64) {
		days = addDay(days, date, session.GameID, seconds, total, first)
		first = false
	})
	return days
}

// EachDay splits a session at local midnights. In drops the monotonic
// reading, so the segments use the same clock as a session read from disk.
func (session Session) EachDay(loc *time.Location, visit func(date string, seconds int64)) {
	cursor := session.StartedAt.In(loc)
	end := session.EndedAt.In(loc)
	for cursor.Before(end) {
		y, m, d := cursor.Date()
		next := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
		segmentEnd := end
		if next.Before(end) {
			segmentEnd = next
		}
		seconds := int64(segmentEnd.Sub(cursor) / time.Second)
		visit(cursor.Format(dayLayout), seconds)
		cursor = segmentEnd
	}
}

func addDay(days []DayEntry, date, gameID string, seconds, longest int64, countSession bool) []DayEntry {
	for i := range days {
		if days[i].Date != date || days[i].GameID != gameID {
			continue
		}
		days[i].Seconds += seconds
		if countSession {
			days[i].Sessions++
			if longest > days[i].Longest {
				days[i].Longest = longest
			}
		}
		return days
	}
	entry := DayEntry{Date: date, GameID: gameID, Seconds: seconds}
	if countSession {
		entry.Sessions = 1
		entry.Longest = longest
	}
	return append(days, entry)
}

func pruneDays(days []DayEntry, now time.Time) []DayEntry {
	cutoff := now.AddDate(0, 0, -daysRetention).Format(dayLayout)
	kept := days[:0]
	for _, day := range days {
		if day.Date >= cutoff {
			kept = append(kept, day)
		}
	}
	return kept
}

// Record appends a session, then persists the log. On a persist failure the
// in-memory sessions are rolled back to their state before the call, the
// service enters a degraded state (surfaced by playlog:degraded), and the
// failure is logged: SetPlayRecorder wires this method into
// library.Service's fixed, error-less callback signature, so there is no
// synchronous caller left to hand the error back to.
//
//wails:ignore
func (s *Service) Record(gameID string, startedAt, endedAt time.Time) {
	if gameID == "" || !endedAt.After(startedAt) {
		return
	}
	session := Session{GameID: gameID, StartedAt: startedAt, EndedAt: endedAt}

	s.mu.Lock()
	defer s.mu.Unlock()
	previous := append([]Session(nil), s.sessions...)
	previousDays := append([]DayEntry(nil), s.days...)
	now := s.now()
	s.sessions = prune(append(s.sessions, session), now)
	s.days = pruneDays(addToDays(append([]DayEntry(nil), s.days...), session, now.Location()), now)
	if err := s.persistLocked(); err != nil {
		s.sessions = previous
		s.days = previousDays
		s.status = DegradedStatus{Degraded: true, Message: err.Error()}
		slog.Error("persist playlog", "path", s.path, "error", err)
		emit(eventDegraded, s.status)
		return
	}
	s.status = DegradedStatus{}
	emit(eventRecorded, session)
}

func (s *Service) persistLocked() error {
	if s.loadErr != nil {
		return fmt.Errorf("playlog: the file could not be read, not saving over it: %w", s.loadErr)
	}
	return storage.Save(s.path, playlogVersion, document{Sessions: s.sessions, Days: s.days})
}

//wails:ignore
func (s *Service) Degraded() DegradedStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

//wails:ignore
func (s *Service) Since(t time.Time) []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Session, 0, len(s.sessions))
	for _, session := range s.sessions {
		if session.EndedAt.After(t) {
			out = append(out, session)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

func prune(sessions []Session, now time.Time) []Session {
	cutoff := now.Add(-Retention)
	kept := sessions[:0]
	for _, session := range sessions {
		if !session.EndedAt.Before(cutoff) {
			kept = append(kept, session)
		}
	}
	return kept
}

func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}
