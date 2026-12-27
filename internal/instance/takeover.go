package instance

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNotFirst means another launcher became the first instance between the
// old process exiting and the successor claiming the role.
var ErrNotFirst = errors.New("another launcher took the single instance first")

type listenFunc func(ctx context.Context, id string, sink func(args []string)) (Listener, error)

// takeover is the Windows claim: the early mutex first, then the receiver
// window second launches are forwarded to. It is the same pair a first
// launcher takes in forward and Listen, so a later launch finds the successor.
func takeover(ctx context.Context, sys api, listen listenFunc, id string, sink func(args []string)) (Listener, error) {
	if id == "" {
		return nil, ErrNoID
	}
	// The parent has exited, but a temporary handle can still keep the
	// named mutex alive. Only a fresh claim permits opening the receiver.
	const grace = 500 * time.Millisecond
	name := earlyPrefix + id + earlySuffix
	for waited := time.Duration(0); ; waited += pollEvery {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		first, err := sys.Claim(name)
		if err != nil {
			return nil, fmt.Errorf("claim the first instance: %w", err)
		}
		if first {
			break
		}
		if waited >= grace {
			return nil, ErrNotFirst
		}
		if err := sleep(ctx, pollEvery); err != nil {
			return nil, err
		}
	}
	l, err := listen(ctx, id, sink)
	if err != nil {
		return nil, fmt.Errorf("listen for second launches: %w", err)
	}
	return l, nil
}
