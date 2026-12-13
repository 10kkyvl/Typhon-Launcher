package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// beforeWindow runs run while Wails starts its services: after it has read the
// screens on Windows and before it makes the pending windows (application.go
// in Wails 3.0.0: newPlatformApp at 668, the services at 686, the pending
// windows at 754). It has no methods to bind, so it adds nothing to the
// frontend bindings.
type beforeWindow struct{ run func() }

func (b *beforeWindow) ServiceStartup(context.Context, application.ServiceOptions) error {
	b.run()
	return nil
}
