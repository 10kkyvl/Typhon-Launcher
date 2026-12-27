package library

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRegisterInstalledClearsStaleReleaseMetadataAfterUninstall(t *testing.T) {
	s, err := NewServiceAt(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "game.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := s.RegisterInstalled(t.Context(), InstalledGame{
		Title:      "Game",
		Executable: exe, InstallDir: dir,
		Provenance: Provenance{ReleaseID: "r1", SourceID: "s1", DistributionID: "d1"},
		Repacker:   "Old",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkUninstalled(g.ID); err != nil {
		t.Fatal(err)
	}
	g, err = s.RegisterInstalled(t.Context(), InstalledGame{Title: "Game", Executable: exe, InstallDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if g.ReleaseID != "" || g.DistributionID != "" || g.Repacker != "" {
		t.Fatalf("stale metadata kept: release=%s distribution=%s repacker=%s", g.ReleaseID, g.DistributionID, g.Repacker)
	}
}

func TestPlayGameDoesNotHoldLibraryLockDuringPreparation(t *testing.T) {
	s, err := NewServiceAt(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "game.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := s.AddGame(t.Context(), exe, "Game")
	if err != nil {
		t.Fatal(err)
	}
	held := false
	s.ctx = context.Background()
	s.prepare = func(context.Context, launch) error {
		held = !s.mu.TryLock()
		if !held {
			s.mu.Unlock()
		}
		return errors.New("stop before real launch")
	}
	if err := s.PlayGame(g.ID); err == nil {
		t.Fatal("expected injected preparation failure")
	}
	if held {
		t.Fatal("library mutex held during runtime preparation")
	}
}

func TestMeasuresInstallOutsideLibraryLock(t *testing.T) {
	s := mustServiceAt(t, filepath.Join(t.TempDir(), "library.json"))
	dir := t.TempDir()
	exe := filepath.Join(dir, "game.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	old := measureInstall
	defer func() { measureInstall = old }()
	calls := 0
	measureInstall = func(ctx context.Context, id, dir string) (int64, bool) {
		calls++
		if !s.mu.TryLock() {
			t.Fatal("measurement holds library mutex")
		}
		s.mu.Unlock()
		return old(ctx, id, dir)
	}
	g, err := s.RegisterInstalled(t.Context(), InstalledGame{Title: "Game", InstallDir: dir, Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterInstalled(t.Context(), InstalledGame{Title: "Game", InstallDir: dir, Executable: exe}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyInstalledUpdate(t.Context(), InstalledUpdate{ID: g.ID, Version: "2"}); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("measured %d times", calls)
	}
}

func TestLegacyCloudOwnershipIsNotRestoredOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	s := mustServiceAt(t, path)
	dir := t.TempDir()
	exe := filepath.Join(dir, "game.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := s.AddGame(t.Context(), exe, "Manual")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.games[0].Owned = true
	err = s.persist()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Find(g.ID)
	if err != nil || after.Owned {
		t.Fatalf("cloud ownership retained: %+v %v", after, err)
	}
}

type stubProcess struct{ done chan struct{} }

func (p *stubProcess) pid() int    { return 1234 }
func (p *stubProcess) wait() error { <-p.done; return nil }
func (p *stubProcess) kill() error { close(p.done); return nil }

func TestLaunchContextOutlivesCall(t *testing.T) {
	s := mustServiceAt(t, filepath.Join(t.TempDir(), "library.json"))
	exe := filepath.Join(t.TempDir(), "game.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := s.AddGame(t.Context(), exe, "Game")
	if err != nil {
		t.Fatal(err)
	}
	var launchCtx context.Context
	s.start = func(ctx context.Context, _ launch) (gameProcess, error) {
		launchCtx = ctx
		return &stubProcess{done: make(chan struct{})}, nil
	}
	if err := s.PlayGame(g.ID); err != nil {
		t.Fatal(err)
	}
	if launchCtx.Err() != nil {
		t.Fatal("launch return canceled process monitoring")
	}
	if err := s.StopGame(g.ID); err != nil {
		t.Fatal(err)
	}
	s.sessionWG.Wait()
	if launchCtx.Err() == nil {
		t.Fatal("process completion leaked launch context")
	}
}

func TestPreparingGameStaysResponsiveAndReserved(t *testing.T) {
	s := mustServiceAt(t, filepath.Join(t.TempDir(), "library.json"))
	exe := filepath.Join(t.TempDir(), "game.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := s.AddGame(t.Context(), exe, "Game")
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	done := make(chan error, 1)
	s.prepare = func(ctx context.Context, _ launch) error { close(entered); <-ctx.Done(); return ctx.Err() }
	go func() { done <- s.PlayGame(g.ID) }()
	<-entered
	if _, err := s.Find(g.ID); err != nil {
		t.Fatal(err)
	}
	if !s.IsRunning(g.ID) {
		t.Fatal("starting game was not reserved")
	}
	if err := s.PlayGame(g.ID); err == nil {
		t.Fatal("duplicate launch accepted")
	}
	if err := s.StopGame(g.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if s.IsRunning(g.ID) {
		t.Fatal("canceled launch kept reservation")
	}
}

func TestReleaseProvenanceRemainsFlat(t *testing.T) {
	const legacy = `{"releaseId":"release","sourceId":"source","distributionId":"dist","releaseUploadedAt":"2026-01-02T00:00:00Z"}`
	for _, model := range []any{&Game{}, &Marker{}, &InstalledGame{}, &InstalledUpdate{}, &InstalledImage{}} {
		if err := json.Unmarshal([]byte(legacy), model); err != nil {
			t.Fatalf("read old %T: %v", model, err)
		}
		data, err := json.Marshal(model)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{
			"releaseId": `"release"`, "sourceId": `"source"`, "distributionId": `"dist"`,
			"releaseUploadedAt": `"2026-01-02T00:00:00Z"`,
		} {
			if got := string(fields[key]); got != want {
				t.Errorf("%T.%s = %s, want %s", model, key, got, want)
			}
		}
	}
}
