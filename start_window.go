package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// beforeWindow runs run while Wails starts its services: after it has read the
// screens on Windows and before it creates the pending windows. In App.Run,
// makePlatformApp precedes startupService and the pendingRun loop.
// It has no methods to bind, so it adds nothing to the frontend bindings.
type beforeWindow struct{ run func() }

func (b *beforeWindow) ServiceStartup(context.Context, application.ServiceOptions) error {
	b.run()
	return nil
}
