package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"typhon/internal/instance"
)

func TestSecondLaunchesQueueUntilReady(t *testing.T) {
	var s secondLaunches
	s.Receive([]string{"a"})
	s.Receive([]string{"b"})
	var got [][]string
	s.Ready(func(args []string) { got = append(got, args) })
	s.Receive([]string{"c"})
	want := [][]string{{"a"}, {"b"}, {"c"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSecondLaunchesPanicDoesNotStopTheHandler(t *testing.T) {
	var s secondLaunches
	s.Receive([]string{"boom"})
	calls := 0
	s.Ready(func(args []string) {
		calls++
		if args[0] == "boom" {
			panic("handler failed")
		}
	})
	s.Receive([]string{"after"})
	if calls != 2 {
		t.Fatalf("handler ran %d times, want 2", calls)
	}
}

func TestSecondLaunchesConcurrentReceiveLosesNothing(t *testing.T) {
	var s secondLaunches
	var mu sync.Mutex
	count := 0
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Receive([]string{"x"})
		}()
	}
	s.Ready(func([]string) {
		mu.Lock()
		count++
		mu.Unlock()
	})
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if count != 50 {
		t.Fatalf("delivered %d of 50", count)
	}
}

type recordedPlayer struct {
	id, profile string
	err         error
}

func (p *recordedPlayer) PlayGameProfile(id, profile string) error {
	p.id, p.profile = id, profile
	return p.err
}

type countOpener struct{ n int }

func (o *countOpener) Open() { o.n++ }

func TestHandleSecondLaunch(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		playErr   error
		wantOpens int
		wantID    string
		wantRoute string
	}{
		{name: "plain launch opens the window", args: []string{"typhon.exe"}, wantOpens: 1},
		{name: "open route navigates", args: []string{"typhon.exe", "--open", "downloads"}, wantOpens: 1, wantRoute: "downloads"},
		{name: "play starts the game without opening", args: []string{"typhon.exe", "--play", "g1"}, wantID: "g1"},
		{name: "failed play reveals the window", args: []string{"typhon.exe", "--play", "g1"}, playErr: errNoPlayTarget, wantID: "g1", wantOpens: 1},
		{name: "broken play argument reveals the window", args: []string{"typhon.exe", "--play"}, wantOpens: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			player := &recordedPlayer{err: tc.playErr}
			opener := &countOpener{}
			nav := &NavigationService{}
			route := ""
			handleSecondLaunch(tc.args, player, opener, nav, func(r string) { route = r })
			if opener.n != tc.wantOpens || player.id != tc.wantID || route != tc.wantRoute {
				t.Fatalf("opens=%d id=%q route=%q", opener.n, player.id, route)
			}
		})
	}
}

func TestHandleSecondLaunchLink(t *testing.T) {
	tests := []struct {
		name string
		args []string
		link PendingLink
	}{
		{"link opens the window and waits for the page", []string{"typhon.exe", "typhon://game?steam=440"}, PendingLink{Provider: "steam", ID: "440"}},
		{"bad link is reported to the page", []string{"typhon.exe", "typhon://game?steam=x"}, PendingLink{Invalid: true}},
		{"injected play never plays", []string{"typhon.exe", "typhon://game?steam=1", "--play", "g1"}, PendingLink{Invalid: true}},
		{"search link opens the window and waits for the page", []string{"typhon.exe", "typhon://search?q=Half%20Life"}, PendingLink{Query: "Half Life"}},
		{"play flag in a query stays text", []string{"typhon.exe", "typhon://search?q=--play%20g1"}, PendingLink{Query: "--play g1"}},
		{"search with injected play never plays", []string{"typhon.exe", "typhon://search?q=a", "--play", "g1"}, PendingLink{Invalid: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			player := &recordedPlayer{}
			opener := &countOpener{}
			nav := &NavigationService{}
			emitted := []string{}
			handleSecondLaunch(tc.args, player, opener, nav, func(r string) { emitted = append(emitted, r) })
			if opener.n != 1 || player.id != "" {
				t.Fatalf("opens=%d played=%q", opener.n, player.id)
			}
			if !reflect.DeepEqual(emitted, []string{""}) {
				t.Fatalf("emitted %q, want one event without a route", emitted)
			}
			if got := nav.TakePendingLink(); got != tc.link {
				t.Fatalf("pending = %+v, want %+v", got, tc.link)
			}
		})
	}
}

func TestSearchLinkFromURLEventTakesTheSameQueue(t *testing.T) {
	var s secondLaunches
	s.Receive(launchFromURL("typhon://search?q=Hades"))
	nav := &NavigationService{}
	player := &recordedPlayer{}
	opener := &countOpener{}
	events := 0
	s.Ready(func(args []string) {
		handleSecondLaunch(args, player, opener, nav, func(string) { events++ })
	})
	if opener.n != 1 || events != 1 || player.id != "" {
		t.Fatalf("opens=%d events=%d played=%q", opener.n, events, player.id)
	}
	if got := nav.TakePendingLink(); got != (PendingLink{Query: "Hades"}) {
		t.Fatalf("pending = %+v", got)
	}
}

func TestPanicLogDoesNotCarryTheLink(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"whole link", []string{"typhon", "typhon://search?q=secret-payload"}},
		{"link split by a quote", []string{"typhon.exe", "typhon://search?q=Baldur", "secret-payload"}},
		{"tail before the link", []string{"typhon.exe", "secret-payload", "typhon://search?q=a"}},
		{"link inside an argument", []string{"typhon.exe", "--x=TYPHON://search?q=secret-payload"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logged bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			runRecovered(func([]string) { panic("boom") }, tc.args)

			if !strings.Contains(logged.String(), "second launch handler panicked") {
				t.Fatalf("panic was not logged: %q", logged.String())
			}
			if strings.Contains(logged.String(), "secret-payload") {
				t.Fatalf("log carries the link: %q", logged.String())
			}
		})
	}
}

func TestParseErrorLogsDoNotCarryALinkInsideAnArgument(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	handleSecondLaunch([]string{"typhon.exe", "--play", "--open", "x=typhon://search?q=secret-payload"}, &recordedPlayer{}, &countOpener{}, &NavigationService{}, func(string) {})
	firstLaunch([]string{"typhon.exe", "--open", "x=typhon://search?q=secret-payload"}, &NavigationService{})

	if !strings.Contains(logged.String(), "parse open argument") {
		t.Fatalf("parse failure was not logged: %q", logged.String())
	}
	if strings.Contains(logged.String(), "secret-payload") {
		t.Fatalf("log carries the link: %q", logged.String())
	}
}

func TestArgsForLogKeepsArgumentsWithoutALink(t *testing.T) {
	args := []string{"typhon.exe", "--play", "g1"}
	if got := argsForLog(args); !reflect.DeepEqual(got, args) {
		t.Fatalf("argsForLog = %q", got)
	}
	if got := argsForLog(nil); len(got) != 0 {
		t.Fatalf("argsForLog(nil) = %q", got)
	}
}

func TestLinkDeliveredOnceThroughTheQueue(t *testing.T) {
	var s secondLaunches
	s.Receive(launchFromURL("typhon://game?igdb=7"))
	nav := &NavigationService{}
	opener := &countOpener{}
	events := 0
	s.Ready(func(args []string) {
		handleSecondLaunch(args, &recordedPlayer{}, opener, nav, func(string) { events++ })
	})
	if opener.n != 1 || events != 1 {
		t.Fatalf("opens=%d events=%d", opener.n, events)
	}
	if got := nav.TakePendingLink(); got != (PendingLink{Provider: "igdb", ID: "7"}) {
		t.Fatalf("pending = %+v", got)
	}
}

func TestIsWorkerLaunch(t *testing.T) {
	for args, want := range map[string]bool{"--install-worker": true, "--install-broker": true, "--selfupdate-worker": true, "--handoff": true, "--play": false} {
		if got := isWorkerLaunch([]string{"typhon.exe", args}); got != want {
			t.Errorf("%s = %v", args, got)
		}
	}
	if isWorkerLaunch([]string{"typhon.exe"}) {
		t.Error("no arguments is not a worker")
	}
}

// The successor of a seamless update starts beside the running launcher on
// purpose; forwarding it to that launcher would make it quit at once.
func TestHandoffLaunchIsNotForwarded(t *testing.T) {
	got := handOffLaunch(t.Context(), []string{"typhon.exe", "--handoff", "abc"}, &secondLaunches{})
	if got.handedOver || got.listener != nil || got.err != nil || got.waited != 0 {
		t.Fatalf("handOffLaunch() = %+v; want it to step aside", got)
	}
}

type stubListener struct{}

func (stubListener) Close() error { return nil }

func TestHandOffTakesTheRoadOfEachAnswer(t *testing.T) {
	tests := []struct {
		name           string
		handover       instance.Handover
		forwardErr     error
		wantHandedOver bool
		wantListen     bool
		wantErr        error
		wantLog        string
		wantLevel      string
		wantStderr     string
	}{
		{name: "the running launcher took it", handover: instance.Handover{Delivered: true}, wantHandedOver: true},
		{name: "no launcher runs", wantListen: true},
		{name: "the running launcher never answered", forwardErr: instance.ErrNotTaken, wantListen: true, wantErr: instance.ErrNotTaken, wantLog: "hand over the launch to the running instance", wantLevel: "WARN"},
		{name: "the quitting launcher exited", handover: instance.Handover{Waited: 3 * time.Second}, wantListen: true, wantLog: "second launch waited for the quitting launcher to exit", wantLevel: "INFO"},
		{name: "the quitting launcher did not exit in time", handover: instance.Handover{Waited: 30 * time.Second}, forwardErr: fmt.Errorf("%w: waited 30s", instance.ErrQuitTimeout), wantHandedOver: true, wantStderr: "Typhon: launch not opened, the previous launcher is still quitting: the quitting instance did not exit in time: waited 30s\n"},
		{name: "a launcher that became first after the quit took it", handover: instance.Handover{Delivered: true, Waited: time.Second}, wantHandedOver: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"typhon.exe", "--play", "g1"}
			var forwarded []string
			forward := func(_ context.Context, id string, a []string, _ string) (instance.Handover, error) {
				if id != "id" {
					t.Errorf("forward id = %q", id)
				}
				forwarded = a
				return tc.handover, tc.forwardErr
			}
			listened := false
			listen := func(context.Context, string, func([]string)) (instance.Listener, error) {
				listened = true
				return stubListener{}, nil
			}
			var stderr bytes.Buffer
			got := handOff(t.Context(), "id", args, "", func([]string) {}, forward, listen, &stderr)

			if !reflect.DeepEqual(forwarded, args) {
				t.Fatalf("forwarded %v, want the launch's own %v", forwarded, args)
			}
			if got.handedOver != tc.wantHandedOver || listened != tc.wantListen || (got.listener != nil) != tc.wantListen {
				t.Fatalf("handOff = %+v, listened %v; want handed over %v, listen %v", got, listened, tc.wantHandedOver, tc.wantListen)
			}
			if tc.wantErr != nil && !errors.Is(got.err, tc.wantErr) || tc.wantErr == nil && got.err != nil {
				t.Fatalf("err = %v, want %v", got.err, tc.wantErr)
			}
			if stderr.String() != tc.wantStderr {
				t.Fatalf("stderr = %q, want %q", stderr.String(), tc.wantStderr)
			}
			if !got.handedOver && got.waited != tc.handover.Waited {
				t.Fatalf("waited = %v, want %v", got.waited, tc.handover.Waited)
			}

			var logged bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			got.log()
			lines := strings.Split(strings.TrimSpace(logged.String()), "\n")
			if tc.wantLog == "" {
				if logged.Len() != 0 {
					t.Fatalf("logged %q, want nothing", logged.String())
				}
				return
			}
			if len(lines) != 1 || !strings.Contains(lines[0], tc.wantLog) || !strings.Contains(lines[0], "level="+tc.wantLevel) {
				t.Fatalf("logged %q, want one %s line %q", logged.String(), tc.wantLevel, tc.wantLog)
			}
			if tc.handover.Waited > 0 && !strings.Contains(lines[0], "waited="+tc.handover.Waited.String()) {
				t.Fatalf("logged %q, want the time waited", lines[0])
			}
		})
	}
}

// Tripwire, not proof: Wails runs the shutdown hooks in the order they were
// added, and a launch the launcher takes while an earlier hook runs is dropped.
// The refusal itself is proved by TestQuitRefusesSecondLaunchesOnlyWhenNoUpdateOwnsIt.
func TestTripwireMainRefusesLaunchesInItsFirstShutdownHook(t *testing.T) {
	body, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(body)
	refusal := strings.Index(src, "wails.OnShutdown(func() { refuseLaunchesOnQuit(")
	if refusal < 0 || strings.Index(src, "wails.OnShutdown(") != refusal {
		t.Fatal("tripwire: main.go does not refuse second launches in its first shutdown hook")
	}
}

type fakeRestartOwner struct{ handoff, restart bool }

func (f fakeRestartOwner) HandoffInProgress() bool { return f.handoff }
func (f fakeRestartOwner) RestartPending() bool    { return f.restart }

func TestQuitRefusesSecondLaunchesOnlyWhenNoUpdateOwnsIt(t *testing.T) {
	tests := []struct {
		name  string
		owner fakeRestartOwner
		want  bool
	}{
		{name: "the player quits", want: true},
		{name: "the launcher hands itself over", owner: fakeRestartOwner{handoff: true}},
		{name: "an update or a rollback of this run relaunches it", owner: fakeRestartOwner{restart: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			refused := false
			refuseLaunchesOnQuit(tc.owner, func() { refused = true })
			if refused != tc.want {
				t.Fatalf("refused = %v, want %v", refused, tc.want)
			}
		})
	}
}

func TestSuccessorQuitDoesNotWaitForAClosingEventLoop(t *testing.T) {
	for _, shutdown := range []string{"before", "queued", "later"} {
		t.Run(shutdown, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			queued := make(chan func(), 2)
			var quits int
			request := successorQuit(ctx, func(f func()) { queued <- f }, func() { quits++ })
			if shutdown == "before" {
				cancel()
			}
			var requests sync.WaitGroup
			requests.Go(request)
			requests.Go(request)
			requests.Wait()
			if quits != 0 {
				t.Fatal("quit ran outside the event loop")
			}
			if shutdown == "before" {
				if len(queued) != 0 {
					t.Fatal("queued after shutdown")
				}
				return
			}
			if len(queued) != 1 {
				t.Fatalf("queued %d exits", len(queued))
			}
			if shutdown == "queued" {
				cancel()
			}
			(<-queued)()
			if shutdown == "queued" && quits != 0 || shutdown == "later" && quits != 1 {
				t.Fatalf("quit called %d times", quits)
			}
		})
	}
}
