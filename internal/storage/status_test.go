package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"typhon/internal/uierr"
)

func TestDegradedStatusClearsOnlyOnceAndKeepsTheReportedSnapshot(t *testing.T) {
	var status DegradedStatus
	if status.Clear() {
		t.Fatal("healthy state reported recovery")
	}
	status.Mark(fmt.Errorf("write: %w", uierr.New("disk.failed", "full")))
	sent := status
	status.Mark(errors.New("read only"))
	if status.Code != "" || status.Message != "read only" || !status.Degraded {
		t.Fatalf("subsequent failure: %+v", status)
	}
	if !status.Clear() || status.Clear() || status != (DegradedStatus{}) {
		t.Fatalf("recovery: %+v", status)
	}
	if !sent.Degraded || sent.Message != "write: typhon:disk.failed: full" || sent.Code != "disk.failed" {
		t.Fatalf("sent snapshot changed: %+v", sent)
	}
}

func TestUncodedDegradedEventsKeepOnlyMessageAndFlag(t *testing.T) {
	var status FailureStatus
	status.Mark(errors.New("read only"))
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"degraded":true,"message":"read only"}` {
		t.Fatalf("event: %s", body)
	}
	if !status.Clear() || status != (FailureStatus{}) {
		t.Fatalf("recovery: %+v", status)
	}
}
