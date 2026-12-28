// This package gives the Wails event bus its own test process. Other
// library tests can run without registering a global application.
package profileevents_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"typhon/internal/library"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestProfileChangesPublishCollections(t *testing.T) {
	original := filepath.Join(t.TempDir(), "library.json")
	guest := filepath.Join(t.TempDir(), "library.json")
	svc, err := library.NewServiceAt(original)
	if err != nil {
		t.Fatal(err)
	}
	app := application.Get()
	if app == nil {
		app = application.New(application.Options{})
	}
	changes := make(chan any, 3)
	defer app.Event.On(library.EventCollections, func(event *application.CustomEvent) { changes <- event.Data })()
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
	if _, err := svc.SaveCollection(library.Collection{Name: "Favorites"}); err != nil {
		t.Fatal(err)
	}
	check()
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
