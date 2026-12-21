package platform

import "github.com/wailsapp/wails/v3/pkg/application"

// Emit delivers a registered event when the application exists. Services
// can also run before window setup or without a desktop in tests.
func Emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}
