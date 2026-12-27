//go:build darwin && !devmock

package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBundleHandoffSwapKeepsTheOldBundleParkedAndUndoes(t *testing.T) {
	parent := t.TempDir()
	bundle := filepath.Join(parent, "Typhon.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "typhon")
	writeTestFile(t, exe, []byte("old build"))

	plan := handoffPlan{
		Method: methodBundle, Exe: exe, Target: bundle, ArtifactPath: appZip(t, "new build"),
		Nonce: "n0nce", Version: "1.5.0", FromVersion: "1.4.0",
	}
	j := plan.journalFor(os.Getpid())

	undo, err := performSwap(t.Context(), plan, j)
	if err != nil {
		t.Fatalf("performSwap() error = %v", err)
	}
	if got := readFileString(t, exe); got != "new build" {
		t.Fatalf("bundle executable = %q, want the new build", got)
	}
	parked := filepath.Join(j.OldPath, "Contents", "MacOS", "typhon")
	if got := readFileString(t, parked); got != "old build" {
		t.Fatalf("parked executable = %q, want the old build", got)
	}
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("the new executable is not runnable: %v %v", info, err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("parent holds %d entries, want the bundle and the parked one", len(entries))
	}

	// The journal alone cannot say which bundle is parked.
	if err := undoSwap(j); err == nil {
		t.Fatal("undoSwap() undid a bundle swap from its journal alone")
	}
	if err := undo(); err != nil {
		t.Fatalf("undo() error = %v", err)
	}
	if got := readFileString(t, exe); got != "old build" {
		t.Fatalf("after undo executable = %q, want the old build", got)
	}
	if exists(t, j.OldPath) {
		t.Fatal("the parked bundle was left after undo")
	}
	if err := undo(); err != nil {
		t.Fatalf("a repeated undo must be harmless: %v", err)
	}
}

// Killed after the new bundle was moved to the parked name and before the
// exchange: the journal says prepared and the old bundle is still in place.
// The old launcher starts again and must keep its own bundle.
func TestBundleKilledBeforeTheExchangeRecoversToTheOldBuild(t *testing.T) {
	parent := t.TempDir()
	bundle := filepath.Join(parent, "Typhon.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "typhon")
	writeTestFile(t, exe, []byte("old build"))
	cfg := t.TempDir()
	plan := handoffPlan{Method: methodBundle, Exe: exe, Target: bundle, Nonce: "n0nce", Version: "1.5.0", FromVersion: "1.4.0"}
	j := plan.journalFor(1 << 22)
	writeTestFile(t, filepath.Join(j.OldPath, "Contents", "MacOS", "typhon"), []byte("new build"))
	if err := saveJournal(cfg, j); err != nil {
		t.Fatal(err)
	}
	prevExe, prevAlive := currentExecutable, parentAlive
	currentExecutable = func() (string, error) { return exe, nil }
	parentAlive = func(int) (bool, error) { return false, nil }
	t.Cleanup(func() { currentExecutable, parentAlive = prevExe, prevAlive })

	if err := RecoverHandoff(cfg, "1.4.0"); err != nil {
		t.Fatalf("RecoverHandoff() error = %v", err)
	}
	if got := readFileString(t, exe); got != "old build" {
		t.Fatalf("after recovery in the old launcher the bundle holds %q, want the old build", got)
	}
	if exists(t, j.OldPath) {
		t.Fatal("the parked new bundle was left")
	}
}

// Killed between the in-process undo's exchange back and the removal of the
// new bundle: the old build is at the target again, the new one parked.
func TestBundleKilledInsideTheUndoKeepsTheOldBuild(t *testing.T) {
	parent := t.TempDir()
	bundle := filepath.Join(parent, "Typhon.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "typhon")
	writeTestFile(t, exe, []byte("old build"))
	cfg := t.TempDir()
	plan := handoffPlan{Method: methodBundle, Exe: exe, Target: bundle, Nonce: "n0nce", Version: "1.5.0", FromVersion: "1.4.0"}
	j := plan.journalFor(1 << 22)
	j.Stage = stageSwapped
	writeTestFile(t, filepath.Join(j.OldPath, "Contents", "MacOS", "typhon"), []byte("new build"))
	if err := saveJournal(cfg, j); err != nil {
		t.Fatal(err)
	}
	prevExe, prevAlive := currentExecutable, parentAlive
	currentExecutable = func() (string, error) { return exe, nil }
	parentAlive = func(int) (bool, error) { return false, nil }
	t.Cleanup(func() { currentExecutable, parentAlive = prevExe, prevAlive })

	if err := RecoverHandoff(cfg, "1.4.0"); err != nil {
		t.Fatalf("RecoverHandoff() error = %v", err)
	}
	if got := readFileString(t, exe); got != "old build" {
		t.Fatalf("bundle holds %q, want the old build", got)
	}
}

// A start that does not run from the target cannot tell which bundle is
// parked: nothing is removed and the journal stays.
func TestBundleRecoveryWithoutProofRemovesNothing(t *testing.T) {
	parent := t.TempDir()
	bundle := filepath.Join(parent, "Typhon.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "typhon")
	writeTestFile(t, exe, []byte("old build"))
	cfg := t.TempDir()
	plan := handoffPlan{Method: methodBundle, Exe: exe, Target: bundle, Nonce: "n0nce", Version: "1.5.0", FromVersion: "1.4.0"}
	j := plan.journalFor(1 << 22)
	writeTestFile(t, filepath.Join(j.OldPath, "Contents", "MacOS", "typhon"), []byte("new build"))
	if err := saveJournal(cfg, j); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "Copy.app", "Contents", "MacOS", "typhon")
	prevExe, prevAlive := currentExecutable, parentAlive
	currentExecutable = func() (string, error) { return elsewhere, nil }
	parentAlive = func(int) (bool, error) { return false, nil }
	t.Cleanup(func() { currentExecutable, parentAlive = prevExe, prevAlive })

	if err := RecoverHandoff(cfg, "1.4.0"); err == nil {
		t.Fatal("RecoverHandoff() = nil, want a refusal without proof")
	}
	if readFileString(t, exe) != "old build" || !exists(t, j.OldPath) {
		t.Fatal("recovery touched a bundle it could not identify")
	}
	path, err := handoffJournalPath(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(t, path) {
		t.Fatal("the journal was removed")
	}
}

func TestBundleHandoffRecoveryFinishesWhenTheNewVersionRuns(t *testing.T) {
	parent := t.TempDir()
	bundle := filepath.Join(parent, "Typhon.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "typhon")
	writeTestFile(t, exe, []byte("old build"))
	cfg := t.TempDir()
	plan := handoffPlan{Method: methodBundle, Exe: exe, Target: bundle, ArtifactPath: appZip(t, "new build"), Nonce: "n0nce", Version: "1.5.0", FromVersion: "1.4.0"}
	j := plan.journalFor(1 << 22)
	if _, err := performSwap(t.Context(), plan, j); err != nil {
		t.Fatal(err)
	}
	j.Stage = stageSwapped
	if err := saveJournal(cfg, j); err != nil {
		t.Fatal(err)
	}
	prevExe, prevAlive := currentExecutable, parentAlive
	currentExecutable = func() (string, error) { return exe, nil }
	parentAlive = func(int) (bool, error) { return false, nil }
	t.Cleanup(func() { currentExecutable, parentAlive = prevExe, prevAlive })

	if err := RecoverHandoff(cfg, "1.5.0"); err != nil {
		t.Fatalf("RecoverHandoff() error = %v", err)
	}
	if got := readFileString(t, exe); got != "new build" {
		t.Fatalf("executable = %q, want the new build kept", got)
	}
	if exists(t, j.OldPath) {
		t.Fatal("the parked bundle was not removed")
	}
}

func TestHandoffStartsOnlyTheDeclaredBundleExecutable(t *testing.T) {
	for _, name := range []string{"standalone", "Typhon.app/Contents/MacOS/other"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			exe := filepath.Join(root, name)
			writeTestFile(t, exe, []byte("#!/bin/sh\nexit 0\n"))
			//nolint:gosec // G302: a direct exec would run this harmless script
			if err := os.Chmod(exe, 0o700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(root, "Typhon.app", "Contents", "Info.plist"),
				[]byte("<plist version=\"1.0\"><dict><key>CFBundleExecutable</key><string>typhon</string></dict></plist>"))
			proc, err := startHandoffProcess(exe, []string{handoffFlag, "test"})
			if err == nil {
				defer proc.Release()
				select {
				case <-proc.Done():
				case <-time.After(3 * time.Second):
					if err := proc.Kill(); err != nil {
						t.Errorf("stop unexpected successor: %v", err)
					}
				}
				t.Fatal("started a raw executable instead of the application's declared launcher")
			}
		})
	}
}
