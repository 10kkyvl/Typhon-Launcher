package library

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestProfileChangesPublishCollections(t *testing.T) {
	// The Wails event bus is a process singleton. Leave other tests windowless
	// and without a registered application, even when tests are shuffled.
	const child = "TYPHON_TEST_PROFILE_EVENTS"
	if os.Getenv(child) == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestProfileChangesPublishCollections$")
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("profile events: %v\n%s", err, output)
		}
		return
	}

	original := filepath.Join(t.TempDir(), "library.json")
	guest := filepath.Join(t.TempDir(), "library.json")
	svc := mustServiceAt(t, original)
	if _, err := svc.SaveCollection(Collection{Name: "Favorites"}); err != nil {
		t.Fatal(err)
	}
	app := application.New(application.Options{})
	changes := make(chan any, 3)
	defer app.Event.On(EventCollections, func(event *application.CustomEvent) { changes <- event.Data })()
	check := func() {
		t.Helper()
		select {
		case payload := <-changes:
			if want := svc.GetCollections(); !reflect.DeepEqual(payload, want) {
				t.Fatalf("collections = %#v, want %#v", payload, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no collections event after switching profiles")
		}
	}
	for _, path := range []string{guest, original} {
		if err := svc.UseProfile(path, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		check()
	}
	if err := svc.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatal(err)
	}
	check()
}
