package shortcut

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestFileName сравнивает базовое имя (без расширения) с shortcutExt,
// а не с литеральным ".lnk": расширение платформенное (.lnk на Windows и в
// devmock-сборках, .app на настоящем macOS), и тест обязан проходить на
// всех платформах, где собирается пакет.
func TestFileName(t *testing.T) {
	cases := []struct {
		name     string
		title    string
		wantBase string
		wantErr  bool
	}{
		{
			name:     "normal title",
			title:    "Half-Life 2",
			wantBase: "Half-Life 2",
		},
		{
			name:     "slashes and colon stripped",
			title:    `Half-Life 2: Episode/One\Two`,
			wantBase: "Half-Life 2 EpisodeOneTwo",
		},
		{
			name:    "only forbidden characters",
			title:   `<>:"/\|?*`,
			wantErr: true,
		},
		{
			name:    "empty string",
			title:   "",
			wantErr: true,
		},
		{
			name:    "whitespace only",
			title:   "   \t\n  ",
			wantErr: true,
		},
		{
			name:     "reserved device name",
			title:    "CON",
			wantBase: "CON_",
		},
		{
			name:     "reserved device name with extension, lowercase",
			title:    "com1.exe",
			wantBase: "com1.exe_",
		},
		{
			name:     "trailing dot trimmed",
			title:    "Game.",
			wantBase: "Game",
		},
		{
			name:     "control characters stripped",
			title:    "Game\x00Name\x1f",
			wantBase: "GameName",
		},
		{
			name:     "repeated spaces collapsed",
			title:    "Half   Life   2",
			wantBase: "Half Life 2",
		},
		{
			name:     "tabs are control characters, stripped not collapsed",
			title:    "Half\tLife\t2",
			wantBase: "HalfLife2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FileName(tc.title)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FileName(%q) = %q, want error", tc.title, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("FileName(%q) unexpected error: %v", tc.title, err)
			}
			want := tc.wantBase + shortcutExt
			if got != want {
				t.Fatalf("FileName(%q) = %q, want %q", tc.title, got, want)
			}
		})
	}
}

func TestFileNameLongMultibyteTitle(t *testing.T) {
	title := strings.Repeat("日本語ゲーム😀", 30) + ".exe"
	if utf8.RuneCountInString(title) <= maxNameRunes {
		t.Fatalf("test title too short: %d runes", utf8.RuneCountInString(title))
	}

	got, err := FileName(title)
	if err != nil {
		t.Fatalf("FileName unexpected error: %v", err)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("FileName(%q) = %q is not valid UTF-8", title, got)
	}
	base := strings.TrimSuffix(got, shortcutExt)
	if n := utf8.RuneCountInString(base); n > maxNameRunes {
		t.Fatalf("base name has %d runes, want <= %d", n, maxNameRunes)
	}
	if !strings.HasSuffix(got, shortcutExt) {
		t.Fatalf("FileName(%q) = %q, want suffix %q", title, got, shortcutExt)
	}
}

func TestRemoveMissingFileIsNotError(t *testing.T) {
	dir := t.TempDir()
	if err := Remove(filepath.Join(dir, "does-not-exist"+shortcutExt), Link{Target: "launcher"}); err != nil {
		t.Fatalf("Remove of missing file: %v", err)
	}
}

func TestReplacementSurvivesShortcutChanges(t *testing.T) {
	for _, kind := range []string{"file", "directory", "link"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "Game"+shortcutExt)
			keep := path
			if kind != "file" {
				target := path
				if kind == "link" {
					target = filepath.Join(dir, "user folder")
				}
				if err := os.Mkdir(target, 0o755); err != nil {
					t.Fatal(err)
				}
				if kind == "link" {
					linkDir(t, target, path)
				}
				keep = filepath.Join(target, "keep")
			}
			if err := os.WriteFile(keep, []byte("user data"), 0o600); err != nil {
				t.Fatal(err)
			}
			link := Link{Target: "launcher", Args: "--play one"}
			if err := Create(path, link); err == nil {
				t.Error("overwrote a replacement")
			}
			if err := Remove(path, link); err == nil {
				t.Error("removed a replacement")
			}
			if _, err := os.Lstat(path); err != nil {
				t.Error(err)
			}
			if data, err := os.ReadFile(keep); err != nil || string(data) != "user data" {
				t.Fatalf("user data changed: %q, %v", data, err)
			}
		})
	}
}

func TestShortcutRequiresSameGameAndProfile(t *testing.T) {
	if !Supported() {
		t.Skip("shortcuts unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Game"+shortcutExt)
	owner := Link{Target: exe, Args: "--play one --profile alpha"}
	if err := Create(path, owner); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{"--play one", "--play one --profile beta", "--play two --profile alpha"} {
		other := Link{Target: exe, Args: args}
		if err := Create(path, other); !errors.Is(err, ErrOccupied) {
			t.Fatalf("Create %q = %v", args, err)
		}
		if err := Remove(path, other); !errors.Is(err, ErrOccupied) {
			t.Fatalf("Remove %q = %v", args, err)
		}
	}
	if err := Create(path, owner); err != nil {
		t.Fatalf("refresh own: %v", err)
	}
	if err := Remove(path, owner); err != nil {
		t.Fatalf("remove own: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat after remove: %v", err)
	}
}

func TestPlayArgs(t *testing.T) {
	cases := []struct {
		name    string
		game    string
		profile string
		want    string
		err     error
	}{
		{"game", "g1", "", "--play g1", nil},
		{"game with profile", "g-1_x", "ab12cd34", "--play g-1_x --profile ab12cd34", nil},
		{"empty game", "", "", "", ErrBadGameID},
		{"game with a space", "a b", "", "", ErrBadGameID},
		{"game with a quote", `a"b`, "", "", ErrBadGameID},
		{"game that looks like a flag", "-x", "", "", ErrBadGameID},
		{"game with a dot", "a.b", "", "", ErrBadGameID},
		{"profile with a space", "g1", "a b", "", ErrBadProfileID},
		{"profile that looks like a flag", "g1", "--play", "", ErrBadProfileID},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlayArgs(tc.game, tc.profile)
			if !errors.Is(err, tc.err) || got != tc.want {
				t.Fatalf("PlayArgs(%q, %q) = %q, %v; want %q, %v", tc.game, tc.profile, got, err, tc.want, tc.err)
			}
		})
	}
}
