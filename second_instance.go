package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"typhon/internal/deeplink"
	"typhon/internal/instance"
	"typhon/internal/platform"
	"typhon/internal/settings"
)

func launcherInstanceID() (string, error) {
	if !settings.IsPortable() {
		return singleInstanceID, nil
	}
	dir, err := settings.ConfigDir()
	if err != nil {
		return "", err
	}
	return portableInstanceID(dir), nil
}

func isWorkerLaunch(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch args[1] {
	// --handoff is the successor of a seamless update: the launcher it starts
	// beside is meant to be running, so it must not be forwarded to it.
	case "--install-worker", "--install-broker", "--selfupdate-worker", "--handoff":
		return true
	}
	return false
}

// launchHandOff is what the start learned from the single-instance check.
type launchHandOff struct {
	// handedOver: the running launcher took this launch; the process ends.
	handedOver bool
	listener   instance.Listener
	// waited is how long the launch waited for a launcher that was quitting.
	waited time.Duration
	err    error
}

// log runs once logging is up: the check runs before it is.
func (h launchHandOff) log() {
	switch {
	case h.err != nil:
		slog.Warn("hand over the launch to the running instance", "component", "app", "operation", "forward_launch", "waited", h.waited, "error", h.err)
	case h.waited > 0:
		slog.Info("second launch waited for the quitting launcher to exit", "component", "app", "operation", "forward_launch", "waited", h.waited)
	}
}

// Runs before logging, recovery and the services: past that point a second
// launch writes to the first one's state files.
func handOffLaunch(ctx context.Context, args []string, launches *secondLaunches) launchHandOff {
	if isWorkerLaunch(args) {
		return launchHandOff{}
	}
	id, err := launcherInstanceID()
	if err != nil {
		return launchHandOff{err: fmt.Errorf("resolve single instance id: %w", err)}
	}
	// The regular start repeats the call and logs its failure.
	_ = platform.AllowForegroundHandoff() //nolint:errcheck // Главный принцип: ошибка не теряется, обычный старт повторяет вызов и пишет её в лог
	// Wails sends an empty directory when this fails, and so does the hand-off.
	workDir, _ := os.Getwd() //nolint:errcheck // Главный принцип: пустой каталог — то, что отправляет и сам Wails; запуск от этого не отменяется
	return handOff(ctx, id, args, workDir, launches.Receive, instance.Forward, instance.Listen, os.Stderr)
}

type (
	forwardFunc func(ctx context.Context, id string, args []string, workDir string) (instance.Handover, error)
	listenFunc  func(ctx context.Context, id string, sink func(args []string)) (instance.Listener, error)
)

// A launch that waited for a quitting launcher takes the first launch's road:
// by the time forward returns, that process is gone. One whose wait ran out
// ends here as if handed over: starting would load and rewrite state files the
// old process may still be saving. Logging is not up yet, so stderr carries
// the one line it leaves.
func handOff(ctx context.Context, id string, args []string, workDir string, sink func(args []string), forward forwardFunc, listen listenFunc, stderr io.Writer) launchHandOff {
	handover, forwardErr := forward(ctx, id, args, workDir)
	if handover.Delivered {
		return launchHandOff{handedOver: true}
	}
	if errors.Is(forwardErr, instance.ErrQuitTimeout) {
		//nolint:errcheck // Главный принцип: stderr — единственный след до запуска логов, о сбое записи в него сообщить некуда
		fmt.Fprintf(stderr, "Typhon: launch not opened, the previous launcher is still quitting: %v\n", forwardErr)
		return launchHandOff{handedOver: true}
	}
	if forwardErr != nil {
		forwardErr = fmt.Errorf("hand the launch to the running instance: %w", forwardErr)
	}
	listener, listenErr := listen(ctx, id, sink)
	if listenErr != nil {
		listenErr = fmt.Errorf("listen for second launches: %w", listenErr)
	}
	return launchHandOff{listener: listener, waited: handover.Waited, err: errors.Join(forwardErr, listenErr)}
}

// restartOwner is the self-update service as the quit sees it.
type restartOwner interface {
	HandoffInProgress() bool
	RestartPending() bool
}

// refuseLaunchesOnQuit runs as shutdown begins. A quit the player asked for
// makes later launches wait for this process to exit and start anew. A quit
// that a self-update of this run started keeps today's road: its successor
// (the hand-off's new launcher, the worker's relaunch) takes the launches, and
// a launcher that started on its own beside the worker would hold the files
// the worker replaces.
func refuseLaunchesOnQuit(update restartOwner, refuse func()) {
	if update.HandoffInProgress() || update.RestartPending() {
		return
	}
	refuse()
}

// Wails delivers second launches from its own goroutine as soon as
// application.New returns, long before the tray controller exists.
type secondLaunches struct {
	mu    sync.Mutex
	run   func(args []string)
	queue [][]string
}

func (s *secondLaunches) Receive(args []string) {
	s.mu.Lock()
	if s.run == nil {
		s.queue = append(s.queue, args)
		s.mu.Unlock()
		return
	}
	run := s.run
	s.mu.Unlock()
	run(args)
}

func (s *secondLaunches) Ready(run func(args []string)) {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.run = run
			s.mu.Unlock()
			return
		}
		args := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		runRecovered(run, args)
	}
}

func runRecovered(run func(args []string), args []string) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("second launch handler panicked", "args", argsForLog(args), "panic", r, "stack", string(debug.Stack()))
		}
	}()
	run(args)
}

// A link carries text from an untrusted page, and a search link carries what
// the user looked at; neither belongs in a log. A quote inside a link splits it
// across arguments, so one mention hides everything after the program name.
func argsForLog(args []string) []string {
	if len(args) < 2 {
		return args
	}
	marker := deeplink.Scheme + ":"
	for _, arg := range args[1:] {
		if strings.Contains(strings.ToLower(arg), marker) {
			return []string{args[0], "<typhon link>"}
		}
	}
	return args
}

type windowOpener interface {
	Open()
}

func handleSecondLaunch(args []string, player gamePlayer, window windowOpener, nav *NavigationService, emit func(route string)) {
	link, linked, err := linkTarget(args)
	if linked {
		window.Open()
		nav.setPendingLink(pendingLink(link, err))
		emit("")
		return
	}
	req, requested, err := playTarget(args)
	if err != nil {
		slog.Error("parse play argument", "args", argsForLog(args), "error", err)
		window.Open()
		return
	}
	if !requested {
		window.Open()
		navigateFromArgs(args, nav, emit)
		return
	}
	playFromShortcut(player, req, window.Open)
}

// A failed takeover and a click on Close can coincide. Wails Quit waits
// for the main thread, which may already be exiting and waiting for the
// takeover goroutine. Post once and recheck from inside the event loop.
func successorQuit(ctx context.Context, post func(func()), quit func()) func() {
	return sync.OnceFunc(func() {
		if ctx.Err() == nil {
			post(func() {
				if ctx.Err() == nil {
					quit()
				}
			})
		}
	})
}
