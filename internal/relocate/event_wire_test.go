package relocate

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
