package online

import (
	"encoding/json"
	"testing"
)

// The frontend's presence store reads these keys (stores/presence.ts).
func TestStatusEventWireFormat(t *testing.T) {
	body, err := json.Marshal(StatusEvent{Status: "away", Chosen: "online", Auto: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(body), `{"status":"away","chosen":"online","auto":true}`; got != want {
		t.Fatalf("payload = %s, want %s", got, want)
	}
}
