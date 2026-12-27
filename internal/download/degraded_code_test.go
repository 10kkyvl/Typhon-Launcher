package download

import (
	"encoding/json"
	"strings"
	"testing"
)

func (l *emitLog) degraded() []DegradedStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []DegradedStatus
	for _, e := range l.events {
		if st, ok := e.data.(DegradedStatus); ok && e.name == EventDegraded {
			out = append(out, st)
		}
	}
	return out
}

// The window words the degraded notice by its code; the message is the
// technical cause, with no prose from Go.
func TestDegradedNoticeCarriesTheCodeOfItsCause(t *testing.T) {
	cases := []struct {
		name  string
		code  string
		cause func(t *testing.T, m *Manager) string
	}{
		{"list not read", "download.state_unread", func(t *testing.T, m *Manager) string {
			return loseTheList(t, m).Error()
		}},
		{"list not saved", "download.save_failed", func(t *testing.T, m *Manager) string {
			breakStore(t, m)
			return ""
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log := recordEmits(t)
			m := newTestManager(t, 2)
			m.addTestItem("a", StatusQueued)
			m.addTestItem("b", StatusQueued)
			cause := c.cause(t, m)

			if err := m.MoveTo("b", 0); err == nil {
				t.Fatal("the move was written over a list that cannot be written")
			}

			notices := log.degraded()
			if len(notices) != 1 {
				t.Fatalf("degraded notices = %+v, want one", notices)
			}
			st := notices[0]
			body, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), `"code":"`+c.code+`"`) {
				t.Fatalf("payload = %s, want code %s", body, c.code)
			}
			if st.Message == "" || strings.Contains(st.Message, "typhon:") || hasCyrillic(st.Message) {
				t.Fatalf("message = %q, want the technical cause alone", st.Message)
			}
			if cause != "" && st.Message != cause {
				t.Fatalf("message = %q, want the cause %q", st.Message, cause)
			}
		})
	}
}

func TestSuccessfulSaveClearsTheWindowNoticeOnlyOnce(t *testing.T) {
	log := recordEmits(t)
	m := newTestManager(t, 2)
	m.addTestItem("a", StatusQueued)
	m.addTestItem("b", StatusQueued)
	m.mu.Lock()
	dir := m.store.dir
	m.mu.Unlock()
	breakStore(t, m)
	if err := m.MoveTo("b", 0); err == nil {
		t.Fatal("expected a failed save")
	}
	m.lockQueue()
	m.store.dir = dir
	m.mu.Unlock()
	for _, id := range []string{"b", "a"} {
		if err := m.MoveTo(id, 0); err != nil {
			t.Fatal(err)
		}
	}
	notices := log.degraded()
	if len(notices) != 2 || !notices[0].Degraded || notices[1] != (DegradedStatus{}) {
		t.Fatalf("want one failed save and one recovery, got %+v", notices)
	}
}
