package sources

import (
	"encoding/json"
	"testing"
)

// The frontend's degraded store reads these keys (stores/degraded.ts).
func TestDegradedEventWireFormat(t *testing.T) {
	body, err := json.Marshal(DegradedStatus{Degraded: true, Message: "disk full"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(body), `{"degraded":true,"message":"disk full"}`; got != want {
		t.Fatalf("payload = %s, want %s", got, want)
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
