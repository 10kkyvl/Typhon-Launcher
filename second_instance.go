package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"sync"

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

// Runs before logging, recovery and the services: past that point a second
// launch writes to the first one's state files.
func handOffLaunch(ctx context.Context, args []string, launches *secondLaunches) (bool, instance.Listener, error) {
	if isWorkerLaunch(args) {
		return false, nil, nil
	}
	id, err := launcherInstanceID()
	if err != nil {
		return false, nil, fmt.Errorf("resolve single instance id: %w", err)
	}
	// The regular start repeats the call and logs its failure.
	_ = platform.AllowForegroundHandoff() //nolint:errcheck // Главный принцип: ошибка не теряется, обычный старт повторяет вызов и пишет её в лог
	// Wails sends an empty directory when this fails, and so does the hand-off.
	workDir, _ := os.Getwd() //nolint:errcheck // Главный принцип: пустой каталог — то, что отправляет и сам Wails; запуск от этого не отменяется
	return handOff(ctx, id, args, workDir, launches.Receive, instance.Forward, instance.Listen)
}

type (
	forwardFunc func(ctx context.Context, id string, args []string, workDir string) (bool, error)
	listenFunc  func(ctx context.Context, id string, sink func(args []string)) (instance.Listener, error)
)

func handOff(ctx context.Context, id string, args []string, workDir string, sink func(args []string), forward forwardFunc, listen listenFunc) (bool, instance.Listener, error) {
	forwarded, forwardErr := forward(ctx, id, args, workDir)
	if forwarded {
		return true, nil, nil
	}
	if forwardErr != nil {
		forwardErr = fmt.Errorf("hand the launch to the running instance: %w", forwardErr)
	}
	listener, listenErr := listen(ctx, id, sink)
	if listenErr != nil {
		listenErr = fmt.Errorf("listen for second launches: %w", listenErr)
	}
	return false, listener, errors.Join(forwardErr, listenErr)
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
