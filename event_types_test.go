package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/diagnostics"
	"typhon/internal/download"
	"typhon/internal/gamemode"
	"typhon/internal/online"
	"typhon/internal/relocate"
	"typhon/internal/selfupdate"
	"typhon/internal/sources"
	"typhon/internal/updates"
	"typhon/internal/wrappers"
)

// Wails drops an emit whose data is not exactly the registered type, and the
// emitters do not read its answer: a pointer on either side silences the event.
// The values here are what each emitter sends; its package pins that side.
func TestEventsAreRegisteredWithTheTypeTheirEmitterSends(t *testing.T) {
	sent := map[string]any{
		"download:degraded":              download.DegradedStatus{},
		"downloads:play-throttle":        download.PlayThrottleState{},
		"update:degraded":                updates.DegradedStatus{},
		"source:degraded":                sources.DegradedStatus{},
		"sources:progress":               sources.RefreshProgress{},
		"move:degraded":                  relocate.DegradedStatus{},
		"launcher:release_notes":         selfupdate.ReleaseNotes{},
		diagnostics.LogUploadStatusEvent: diagnostics.LogUploadStatus{},
		gamemode.ErrorEvent:              gamemode.ErrorInfo{},
		online.EventStatus:               online.StatusEvent{},
		wrappers.ProgressEvent:           wrappers.Progress{},
	}
	for name, value := range sent {
		got, err := registeredEventType(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if want := reflect.TypeOf(value).String(); got != want {
			t.Errorf("%s is registered with %s, its emitter sends %s", name, got, want)
		}
	}
}

// registeredEventType reads the type from the refusal of a second registration:
// Wails keeps its table private and names the type only there.
func registeredEventType(name string) (typ string, err error) {
	defer func() {
		refusal, ok := recover().(error)
		if !ok {
			err = fmt.Errorf("not registered in main.go")
			return
		}
		const marker = "is already registered with data type "
		_, after, found := strings.Cut(refusal.Error(), marker)
		if !found {
			err = fmt.Errorf("unexpected refusal from Wails: %w", refusal)
			return
		}
		typ = after
	}()
	application.RegisterEvent[struct{}](name)
	return "", nil
}
