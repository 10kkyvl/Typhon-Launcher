package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"typhon/internal/uierr"
)

// The frontend's degraded store reads these keys (stores/degraded.ts) and
// words a notice by its code; an uncoded failure keeps the code empty.
func TestDegradedEventWireFormat(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"coded", fmt.Errorf("persist: %w", uierr.New("library.state_unreadable", "disk full")), `{"degraded":true,"message":"persist: typhon:library.state_unreadable: disk full","code":"library.state_unreadable"}`},
		{"uncoded", errors.New("disk full"), `{"degraded":true,"message":"disk full","code":""}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var status DegradedStatus
			status.Mark(c.err)
			body, err := json.Marshal(status)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(body); got != c.want {
				t.Fatalf("payload = %s, want %s", got, c.want)
			}
		})
	}
}

// The frontend's refresh progress store reads these keys (stores/sourceProgress.ts).
func TestRefreshProgressWireFormat(t *testing.T) {
	body, err := json.Marshal(RefreshProgress{SourceID: "src", Stage: stageParse, Done: 500, Total: 1200})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(body), `{"sourceId":"src","stage":"parse","done":500,"total":1200}`; got != want {
		t.Fatalf("payload = %s, want %s", got, want)
	}
}
