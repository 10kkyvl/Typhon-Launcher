//go:build darwin || linux

package storage

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// After the rename the write is committed. A failed directory sync is
// diagnostic only. A pipe has a descriptor that opens but rejects fsync.
func TestSyncDirDiagnostics(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var log bytes.Buffer
	before := slog.Default()
	defer slog.SetDefault(before)
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))

	syncDir(filepath.Join(t.TempDir(), "missing"))
	if !strings.Contains(log.String(), "open dir for sync") {
		t.Fatalf("missing directory: %s", log.String())
	}
	log.Reset()
	syncDir(fmt.Sprintf("/dev/fd/%d", r.Fd()))
	if !strings.Contains(log.String(), "msg=\"sync dir\"") || !strings.Contains(log.String(), "err=") {
		t.Fatalf("sync failure: %s", log.String())
	}
}
