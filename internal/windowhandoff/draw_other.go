//go:build !darwin

package windowhandoff

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// DrawHidden is unavailable here. Wait for the webview's animation frames.
func DrawHidden(context.Context, *application.WebviewWindow) bool { return false }
