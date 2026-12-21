package updates

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"typhon/internal/settings"
)

func writeFileAt(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCarryOverExtrasCopiesUserFiles(t *testing.T) {
	previous := t.TempDir()
	current := t.TempDir()
	writeFileAt(t, filepath.Join(previous, "saves", "slot1.sav"), "save")
	writeFileAt(t, filepath.Join(previous, "game.exe"), "old binary")
	writeFileAt(t, filepath.Join(current, "game.exe"), "new binary")

	report, err := carryOverExtras(context.Background(), previous, current)
	if err != nil {
		t.Fatalf("carryOverExtras: %v", err)
	}
	if report.skipped != 0 {
		t.Fatalf("skipped = %d, want 0", report.skipped)
	}
	if report.carried != 4 {
		t.Fatalf("carried = %d, want 4", report.carried)
	}
	if _, err := os.Stat(filepath.Join(current, "saves", "slot1.sav")); err != nil {
		t.Fatalf("save not carried over: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(current, "game.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new binary" {
		t.Fatalf("binary overwritten: %q", data)
	}
}

func TestCarryOverExtrasReportsFailures(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name     string
		ctx      context.Context
		previous func(t *testing.T) string
		current  func(t *testing.T) string
	}{
		{
			name: "missing previous",
			ctx:  context.Background(),
			previous: func(t *testing.T) string {
				return filepath.Join(t.TempDir(), "gone")
			},
			current: func(t *testing.T) string { return t.TempDir() },
		},
		{
			name:     "empty paths",
			ctx:      context.Background(),
			previous: func(t *testing.T) string { return "" },
			current:  func(t *testing.T) string { return t.TempDir() },
		},
		{
			name: "previous is a file",
			ctx:  context.Background(),
			previous: func(t *testing.T) string {
				path := filepath.Join(t.TempDir(), "file.txt")
				writeFileAt(t, path, "data")
				return filepath.Join(path, "sub")
			},
			current: func(t *testing.T) string { return t.TempDir() },
		},
		{
			name: "target path blocked by a file",
			ctx:  context.Background(),
			previous: func(t *testing.T) string {
				dir := t.TempDir()
				writeFileAt(t, filepath.Join(dir, "saves", "slot1.sav"), "save")
				return dir
			},
			current: func(t *testing.T) string {
				dir := t.TempDir()
				writeFileAt(t, filepath.Join(dir, "saves"), "not a directory")
				return dir
			},
		},
		{
			name: "cancelled context",
			ctx:  cancelled,
			previous: func(t *testing.T) string {
				dir := t.TempDir()
				writeFileAt(t, filepath.Join(dir, "config.cfg"), "cfg")
				return dir
			},
			current: func(t *testing.T) string { return t.TempDir() },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previous := tc.previous(t)
			current := tc.current(t)
			if _, err := carryOverExtras(tc.ctx, previous, current); err == nil {
				t.Fatal("carryOverExtras must report the failure instead of silently skipping files")
			}
		})
	}
}

func TestCarryOverExtrasReportsSkippedOverLimit(t *testing.T) {
	previous := t.TempDir()
	current := t.TempDir()
	big := make([]byte, 1024)
	writeFileAt(t, filepath.Join(previous, "huge.sav"), string(big))

	report, err := carryOverLimited(context.Background(), previous, current, 512)
	if err != nil {
		t.Fatalf("carryOverExtras: %v", err)
	}
	if report.carried != 0 {
		t.Fatalf("carried = %d, want 0", report.carried)
	}
	if report.skipped != int64(len(big)) {
		t.Fatalf("skipped = %d, want %d", report.skipped, len(big))
	}
}

func TestCarryOverExtrasKeepsSymlinks(t *testing.T) {
	previous := t.TempDir()
	current := t.TempDir()
	target := filepath.Join(previous, "real.cfg")
	writeFileAt(t, target, "cfg")
	link := filepath.Join(previous, "link.cfg")
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("создание симлинка на Windows требует прав разработчика или администратора:", err)
		}
		t.Fatal(err)
	}

	if _, err := carryOverExtras(context.Background(), previous, current); err != nil {
		t.Fatalf("carryOverExtras: %v", err)
	}
	info, err := os.Lstat(filepath.Join(current, "link.cfg"))
	if err != nil {
		t.Fatalf("symlink not carried over: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("mode = %s, want a symlink", info.Mode())
	}
}

func TestResolveExecutableReportsScanErrors(t *testing.T) {
	if _, err := resolveExecutable(context.Background(), "", "", "", ""); !errors.Is(err, errEmptyInstallDir) {
		t.Fatalf("err = %v, want %v", err, errEmptyInstallDir)
	}
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := resolveExecutable(context.Background(), missing, "", "", ""); err == nil {
		t.Fatal("scan of a missing install dir must fail")
	}
}

// Damage one finished save when the walk advances to the next entry.
// Both copies have the same size so stat alone cannot catch the damage.
type corruptCarriedSave struct {
	context.Context
	mu      sync.Mutex
	games   *os.Root
	game    string
	changed bool
	err     error
}

func (c *corruptCarriedSave) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.changed && c.err == nil {
		if _, err := c.games.Stat(filepath.Join(c.game+previousSuffix, "z.cfg")); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				c.err = err
			}
			return c.Context.Err()
		}
		if _, err := c.games.Stat(filepath.Join(c.game, "z.cfg")); err == nil {
			save := filepath.Join(c.game, "saves", "profile.sav")
			data, err := c.games.ReadFile(save)
			if err != nil {
				c.err = err
			} else if len(data) > 0 {
				data[0] = '!'
				c.err = c.games.WriteFile(save, data, 0o600)
				c.changed = c.err == nil
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			c.err = err
		}
	}
	return c.Context.Err()
}

func TestFullReleaseRejectsCorruptCarryBeforeDroppingPrevious(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(t)
	h.service.settings = settingsWith(t, func(cfg *settings.Settings) { cfg.KeepPreviousVersion = settings.KeepPreviousOff })
	writeFile(t, h.installDir, "z.cfg", "config")
	writeFile(t, h.installDir, "zz.cfg", "config")
	games, err := os.OpenRoot(filepath.Dir(h.installDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := games.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx := &corruptCarriedSave{Context: t.Context(), games: games, game: filepath.Base(h.installDir)}
	err = h.service.applyFullRelease(ctx, plan)
	if ctx.err != nil || !ctx.changed {
		t.Fatalf("damage not injected: %v, update: %v", ctx.err, err)
	}
	if !errors.Is(err, errCarryOver) {
		t.Errorf("update returned %v, want transfer failure", err)
	}
	assertCarryRecovery(t, h)
}

func assertCarryRecovery(t *testing.T, h *harness) {
	t.Helper()
	check := func(dir string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "saves", "profile.sav"))
		if err != nil || string(data) != "player progress" {
			t.Fatalf("original save = %q, %v", data, err)
		}
	}
	check(h.installDir + previousSuffix)
	journals, err := h.service.store.loadJournals()
	if err != nil || len(journals) != 1 || journals[0].Kind != JournalSwap {
		t.Fatalf("saved swap = %+v, %v", journals, err)
	}
	h.service.recoverJournals(t.Context())
	check(h.installDir)
	if readGameFile(t, h.installDir) != "old executable" {
		t.Fatal("recovery lost the old executable")
	}
	if journals, err = h.service.store.loadJournals(); err != nil || len(journals) != 0 {
		t.Fatalf("journal after recovery = %+v, %v", journals, err)
	}
}

func TestCarryOverCannotWriteThroughNewInstallLink(t *testing.T) {
	previous, current, other := t.TempDir(), t.TempDir(), t.TempDir()
	writeFileAt(t, filepath.Join(previous, "saves", "slot.sav"), "profile")
	if err := os.Symlink(other, filepath.Join(current, "saves")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symlink unavailable:", err)
		}
		t.Fatal(err)
	}
	if _, err := carryOverExtras(t.Context(), previous, current); err == nil {
		t.Error("accepted a save folder outside the install")
	}
	if _, err := os.Lstat(filepath.Join(other, "slot.sav")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("escaped save: %v", err)
	}
}

func TestFullReleaseDropsPreviousOnlyAfterCarryingUserFiles(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(t)
	h.service.settings = settingsWith(t, func(cfg *settings.Settings) { cfg.KeepPreviousVersion = settings.KeepPreviousOff })
	writeFile(t, h.installDir, "saves/empty.sav", "")
	writeFile(t, h.installDir, "saves/nested/settings.cfg", "local")
	writeFile(t, h.installDir, "default.cfg", "removed default")
	h.installer.files["default.cfg"] = "new default"
	if err := h.service.applyFullRelease(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"saves/profile.sav":         "player progress",
		"saves/empty.sav":           "",
		"saves/nested/settings.cfg": "local",
		"default.cfg":               "new default",
		"game.exe":                  "new executable",
	} {
		data, err := os.ReadFile(filepath.Join(h.installDir, filepath.FromSlash(name)))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v", name, data, err)
		}
	}
	if exists(t, h.installDir+previousSuffix) {
		t.Error("previous version kept after successful transfer")
	}
}
