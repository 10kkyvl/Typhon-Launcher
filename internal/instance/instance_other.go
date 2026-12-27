//go:build !windows

package instance

import "context"

func systemAPI() api { return nil }

type noListener struct{}

func (noListener) Close() error { return nil }

func Listen(context.Context, string, func(args []string)) (Listener, error) {
	return noListener{}, nil
}

// Quitting has nothing to refuse here: Wails' notification of a second launch
// is one way, so no answer can reach the sender.
func Quitting() {}
