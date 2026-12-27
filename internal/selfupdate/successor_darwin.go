//go:build darwin && !devmock

package selfupdate

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
#include "successor_darwin.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"typhon/internal/settings"
)

// LaunchServices owns this process so that macOS can retire the outgoing
// application. It is not a child we can wait for or signal by PID.
type workspaceProc struct {
	app    unsafe.Pointer
	pid    int
	done   chan struct{}
	stop   chan struct{}
	joined chan struct{}
}

func (p *workspaceProc) Pid() int              { return p.pid }
func (p *workspaceProc) Done() <-chan struct{} { return p.done }

func (p *workspaceProc) Kill() error {
	if C.typhonStopSuccessor(p.app) == 0 {
		return errors.New("selfupdate: macOS could not stop the successor")
	}
	return nil
}

func (p *workspaceProc) Release() {
	close(p.stop)
	<-p.joined
	C.typhonReleaseSuccessor(p.app)
}

func (p *workspaceProc) watch() {
	defer close(p.joined)
	ticker := time.NewTicker(handoffPollInterval)
	defer ticker.Stop()
	for {
		if C.typhonSuccessorExited(p.app) != 0 {
			close(p.done)
			return
		}
		select {
		case <-p.stop:
			return
		case <-ticker.C:
		}
	}
}

func startHandoffProcess(exe string, args []string) (handoffProc, error) {
	bundle, err := bundleOf(exe)
	if err != nil {
		return nil, err
	}
	if len(args) != 2 || args[0] != handoffFlag || args[1] == "" {
		return nil, errHandoffBadSpec
	}
	env, err := successorEnvironment()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(struct {
		Bundle      string
		Executable  string
		Arguments   []string
		Environment map[string]string
	}{bundle, exe, args, env})
	if err != nil {
		return nil, fmt.Errorf("selfupdate: encode the successor launch: %w", err)
	}
	options := C.CString(string(data))
	defer C.free(unsafe.Pointer(options))
	var pid C.int
	var message *C.char
	app := C.typhonLaunchSuccessor(options, &pid, &message)
	if app == nil {
		defer C.free(unsafe.Pointer(message))
		return nil, fmt.Errorf("selfupdate: launch the new application: %s", C.GoString(message))
	}
	p := &workspaceProc{
		app: app, pid: int(pid), done: make(chan struct{}),
		stop: make(chan struct{}), joined: make(chan struct{}),
	}
	go p.watch()
	return p, nil
}

// LaunchServices supplies its own process environment. Keep the launcher's
// overrides without copying the outgoing app's launch session or XPC identity.
func successorEnvironment() (map[string]string, error) {
	env := make(map[string]string)
	for _, key := range []string{
		"TYPHON_API_URL", "TYPHON_API_TOKEN", "TYPHON_STEAM_BOTTLE",
		"TYPHON_RECOMMENDATION_CONFIG", "TYPHON_INSTALLGUARD_TRACE",
	} {
		if value, ok := os.LookupEnv(key); ok {
			env[key] = value
		}
	}
	dir, ok, err := settings.PortableDir()
	if err != nil {
		return nil, fmt.Errorf("selfupdate: portable data directory: %w", err)
	}
	if ok {
		env[settings.PortableEnv] = dir
	}
	return env, nil
}
