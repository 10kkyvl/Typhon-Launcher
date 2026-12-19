package selfupdate

import (
	"context"
	"errors"
	"os"
	"runtime"
	"testing"
	"time"

	"typhon/internal/handoffgate"
	"typhon/internal/storage"
	"typhon/internal/windowhandoff"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// strangerStart is a start time no live process has: the record of an old
// launcher whose pid now belongs to someone else.
const strangerStart int64 = 1

// identityPlatform skips where the launcher cannot read a process's start
// time and so names the old one by its pid alone.
func identityPlatform(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("no process start time on this platform")
	}
}

// journalWithStart is the journal as a launcher that records its start time
// writes it.
type journalWithStart struct {
	handoffJournal
	ParentStarted int64 `json:"parentStarted"`
}

// The test binary's parent (go test) is alive and is not the old launcher: a
// journal that names its pid with another start time describes a launcher
// that is gone, and recovery puts the parked launcher back instead of
// waiting for a stranger.
func TestRecoverHandoffSettlesAJournalWhosePidNowBelongsToAnotherProcess(t *testing.T) {
	identityPlatform(t)
	d := newHandoffDisk(t)
	plan := d.plan(t, newBody, sha256Hex(t, []byte(newBody)))
	j := plan.journalFor(os.Getppid())
	if _, err := performSwap(t.Context(), plan, j); err != nil {
		t.Fatal(err)
	}
	j.Stage = stageSwapped
	path, err := handoffJournalPath(d.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Save(path, handoffJournalVersion, journalWithStart{handoffJournal: j, ParentStarted: strangerStart}); err != nil {
		t.Fatal(err)
	}

	if err := RecoverHandoff(d.cfg, "1.4.0"); err != nil {
		t.Fatalf("RecoverHandoff() error = %v", err)
	}
	if exists(t, path) {
		t.Fatal("the journal was left for a process that only shares the old launcher's pid")
	}
	if got := readFileString(t, d.exe); got != oldBody {
		t.Errorf("launcher = %q, want the previous build put back", got)
	}
}

// The successor waits for the process the spec names, not for whoever has
// its pid now: a stranger that took the pid does not hold the hand-over.
func TestSuccessorDoesNotWaitForAProcessThatOnlySharesTheOldPid(t *testing.T) {
	identityPlatform(t)
	silenceSeams(t)
	cfg := t.TempDir()
	ready, err := HandoffReadyPath(cfg, "abc")
	if err != nil {
		t.Fatal(err)
	}
	arg, err := windowhandoff.Encode(map[string]any{
		"nonce": "abc", "parentPid": os.Getppid(), "parentStarted": strangerStart,
		"readyPath": ready, "configDir": cfg, "version": "1.5.0",
		"geometry": windowhandoff.Geometry{Width: 1, Height: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, found, err := ParseHandoffArgs([]string{"typhon", handoffFlag, arg})
	if err != nil || !found {
		t.Fatalf("ParseHandoffArgs() = %v, %v", found, err)
	}
	svc := &Service{dir: cfg, store: mustStore(t, cfg), currentVersion: "1.5.0", ctx: t.Context()}
	svc.SetHandoff(spec)
	svc.SetHandoffWindow(&application.WebviewWindow{})
	prevReveal, prevPoll := revealWindow, parentPollInterval
	revealWindow = func(*application.WebviewWindow, bool) error { return nil }
	parentPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { revealWindow, parentPollInterval = prevReveal, prevPoll })
	handoffgate.Arm()
	t.Cleanup(handoffgate.Open)

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := svc.CompleteHandoff(ctx, func() error { return nil }); err != nil {
		t.Fatalf("CompleteHandoff() = %v, want the hand-over finished without the stranger exiting", err)
	}
	if svc.HandoffInfo().Active {
		t.Fatal("the hand-over is still active")
	}
}

// A live old launcher is still waited for: the journal names the parent's pid
// with its real start time, or, written by a launcher that did not record a
// start time, the pid alone.
func TestRecoverHandoffLeavesTheJournalOfALiveOldLauncher(t *testing.T) {
	identityPlatform(t)
	parentStart, err := processStartTime(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	for name, started := range map[string]int64{"recorded start": parentStart, "previous version, no start": 0} {
		t.Run(name, func(t *testing.T) {
			d := newHandoffDisk(t)
			plan := d.plan(t, newBody, sha256Hex(t, []byte(newBody)))
			j := plan.journalFor(os.Getppid())
			if _, err := performSwap(t.Context(), plan, j); err != nil {
				t.Fatal(err)
			}
			j.Stage = stageSwapped
			j.ParentStarted = started
			if err := saveJournal(d.cfg, j); err != nil {
				t.Fatal(err)
			}

			if err := RecoverHandoff(d.cfg, "1.4.0"); err != nil {
				t.Fatalf("RecoverHandoff() error = %v", err)
			}
			if !exists(t, j.OldPath) {
				t.Fatal("recovery put the parked launcher back while the old launcher was alive")
			}
			path, err := handoffJournalPath(d.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !exists(t, path) {
				t.Fatal("recovery removed the journal of a live hand-off")
			}
		})
	}
}

// The successor still waits for the old launcher it was started by.
func TestSuccessorWaitsForTheOldLauncherItNames(t *testing.T) {
	identityPlatform(t)
	parentStart, err := processStartTime(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	ready, err := HandoffReadyPath(cfg, "abc")
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{dir: cfg, store: mustStore(t, cfg), currentVersion: "1.5.0", ctx: t.Context()}
	svc.SetHandoff(HandoffSpec{Nonce: "abc", ParentPID: os.Getppid(), ParentStarted: parentStart, ReadyPath: ready, ConfigDir: cfg, Version: "1.5.0"})
	prevPoll := parentPollInterval
	parentPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { parentPollInterval = prevPoll })

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	tookOver := false
	err = svc.CompleteHandoff(ctx, func() error { tookOver = true; return nil })
	if !errors.Is(err, errParentStillRunning) {
		t.Fatalf("CompleteHandoff() = %v, want it still waiting for the old launcher", err)
	}
	if tookOver {
		t.Fatal("the successor took over while the old launcher was alive")
	}
}

// The old launcher names itself by pid and start time in the journal it
// writes before the swap and in the argument its successor gets.
func TestHandoffRecordsTheOldLaunchersStartTime(t *testing.T) {
	identityPlatform(t)
	own, err := processStartTime(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	var journalStart int64
	r := newHandoffRig(t, func(spec HandoffSpec, _ *fakeSuccessor) {
		if spec.ParentPID != os.Getpid() || spec.ParentStarted != own {
			t.Errorf("spec names pid %d started %d, want %d started %d", spec.ParentPID, spec.ParentStarted, os.Getpid(), own)
		}
		j, err := loadJournal(spec.ConfigDir)
		if err != nil {
			t.Errorf("loadJournal() = %v", err)
		}
		journalStart = j.ParentStarted
		if err := os.WriteFile(spec.ReadyPath, []byte(spec.Nonce), 0o600); err != nil { //nolint:forbidigo // test double for the successor's marker
			t.Errorf("write the marker: %v", err)
		}
	})
	r.svc.runHandoff(t.Context(), r.plan, 1234)
	r.waitQuit(t)
	if journalStart != own {
		t.Fatalf("journal records start %d, want %d", journalStart, own)
	}
}
