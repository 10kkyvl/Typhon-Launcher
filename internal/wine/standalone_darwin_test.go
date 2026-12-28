package wine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func standaloneFixture(t *testing.T) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Wine Stable.app")
	bin := filepath.Join(root, "Contents", "Resources", "wine", "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
set -eu
if [ "$1" = wineboot.exe ]; then
  mkdir -p "$WINEPREFIX/dosdevices" "$WINEPREFIX/drive_c"
  ln -s ../drive_c "$WINEPREFIX/dosdevices/c:"
  ln -s / "$WINEPREFIX/dosdevices/z:"
  exit 0
fi
printf '%s\n' "$WINEPREFIX" "$PWD" "$WINEDLLOVERRIDES" "$WINEDEBUG" "$@" > "$WINEPREFIX/call"
exit 37
`
	for name, body := range map[string]string{"wine": script, "wineserver": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return root, bin
}

func TestStandaloneDetectionAndPriority(t *testing.T) {
	root, bin := standaloneFixture(t)
	cx := fakeCrossOver(t, "26")
	if rt, err := detectAt(root, cx); err != nil || rt.Root != cx {
		t.Fatalf("existing CrossOver changed: %+v %v", rt, err)
	}
	if rt, err := detectAt(root); err != nil || rt.Root != root {
		t.Fatalf("Wine app missing: %+v %v", rt, err)
	}
	if err := os.Rename(filepath.Join(bin, "wine"), filepath.Join(bin, "wine64")); err != nil {
		t.Fatal(err)
	}
	if _, err := detectAt(bin); err != nil {
		t.Fatalf("wine64 in bin: %v", err)
	}
	if err := os.Chmod(filepath.Join(bin, "wineserver"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := detectAt(root, bin); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("incomplete installation: %v", err)
	}
}

func TestStandalonePrefixLifecycle(t *testing.T) {
	root, _ := standaloneFixture(t)
	t.Setenv("HOME", t.TempDir())
	unrelated := filepath.Join(t.TempDir(), "unrelated")
	t.Setenv("WINEPREFIX", unrelated)
	rt, err := detectAt(root)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(rt)
	games := filepath.Join(t.TempDir(), "Game collection")
	dest := filepath.Join(games, "My Game")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	b, err := m.EnsureContext(t.Context(), dest, games)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.Path, filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Typhon", "Wine", "Bottles")+"/") {
		t.Fatal(b.Path)
	}
	if again, err := m.EnsureContext(t.Context(), dest, games); err != nil || again != b {
		t.Fatalf("reuse: %+v %v", again, err)
	}
	if _, err := b.ToWindows(filepath.Join(b.Path, "drive_c", "guard.exe")); err != nil {
		t.Fatal(err)
	}
	c := Cmd{Path: "T:\\My Game\\Game.exe", WorkDir: "T:\\My Game", Args: []string{"a b", "$(ignored)"}, DLLOverrides: "version=n,b", DebugMessages: "-all"}
	if code, err := m.Run(t.Context(), b, c); err != nil || code != 37 {
		t.Fatalf("exit %d %v", code, err)
	}
	log := filepath.Join(b.Path, "call")
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{b.Path, dest, c.DLLOverrides, c.DebugMessages, c.Path, c.Args[0], c.Args[1]}
	if string(data) != strings.Join(want, "\n")+"\n" {
		t.Fatalf("wrong invocation %q", data)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := m.StartDetached(t.Context(), b, c); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		if out, err := os.ReadFile(log); err == nil && string(out) == string(data) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("no detached launch")
		case <-poll.C:
		}
	}
	if err := m.Remove(dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.Path); !os.IsNotExist(err) {
		t.Fatalf("prefix remains: %v", err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(unrelated); !os.IsNotExist(err) {
		t.Fatal("touched unrelated prefix")
	}
}

func TestExplicitWineSelectionWithCrossOverInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TYPHON_WINE_RUNTIME", "wine")
	dir := filepath.Join(home, "Applications")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	root, _ := standaloneFixture(t)
	for _, from := range []string{root, fakeCrossOver(t, "26")} {
		if err := os.Rename(from, filepath.Join(dir, filepath.Base(from))); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := Detect()
	if err != nil || rt.Wine == "" || rt.CxStart != "" {
		t.Fatalf("expected standalone runtime: %+v %v", rt, err)
	}
}

func TestWineBootFailureAllowsRetry(t *testing.T) {
	root, bin := standaloneFixture(t)
	t.Setenv("HOME", t.TempDir())
	rt, err := detectAt(root)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(rt)
	games := t.TempDir()
	dest := filepath.Join(games, "Space Game")
	original := filepath.Join(bin, "original")
	if err := os.Rename(rt.Wine, original); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rt.Wine, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureContext(t.Context(), dest, games); err == nil {
		t.Fatal("failed boot accepted")
	}
	if _, ok := m.Lookup(dest); ok {
		t.Fatal("failed boot published")
	}
	if err := os.Rename(original, rt.Wine); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureContext(t.Context(), dest, games); err != nil {
		t.Fatal(err)
	}
}
