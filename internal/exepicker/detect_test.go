package exepicker

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestExcludedExe(t *testing.T) {
	excluded := []string{
		"unins000", "uninstall", "UnityCrashHandler64", "CrashReportClient",
		"vc_redist.x64", "vcredist_x86", "DXSETUP", "dxwebsetup", "oalinst",
		"dotNetFx45_Full_setup", "setup", "Install", "Updater", "cleanup",
		"UE4PrereqSetup_x64", "launcher-helper", "activation",
		"crashpad_handler", "UnrealCEFSubProcess", "EasyAntiCheat_Setup", "BEService",
		"vcruntime140", "GameSetup",
	}
	for _, name := range excluded {
		if !excludedExe(name) {
			t.Fatalf("%s should be excluded", name)
		}
	}
	allowed := []string{"Game", "Witcher3", "eldenring", "GTA5", "Cyberpunk2077", "bin_win64"}
	for _, name := range allowed {
		if excludedExe(name) {
			t.Fatalf("%s should not be excluded", name)
		}
	}
}

func TestTrimArch(t *testing.T) {
	cases := map[string]string{
		"shooterwin64shipping": "shooter",
		"gamex64":              "game",
		"game":                 "game",
		"gta5":                 "gta5",
	}
	for in, want := range cases {
		if got := trimArch(in); got != want {
			t.Fatalf("trimArch(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindExecutablesSkipsDanglingLinks(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Game_Data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing.exe", filepath.Join(root, "Game.exe")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a symlink: %v", err)
		}
		t.Fatal(err)
	}

	candidates, installed, err := LooksInstalled(t.Context(), root, "Game")
	if err != nil {
		t.Fatal(err)
	}
	if installed || len(candidates) != 0 {
		t.Errorf("dangling link reported as an installed game: %v", candidates)
	}

	client := filepath.Join(root, "Client.exe")
	if err := os.WriteFile(client, []byte("client"), 0o600); err != nil {
		t.Fatal(err)
	}
	candidates, installed, err = LooksInstalled(t.Context(), root, "Game")
	if err != nil {
		t.Fatal(err)
	}
	if !installed || len(candidates) != 1 || candidates[0].Path != client {
		t.Errorf("candidates = %v, want only the real client", candidates)
	}
}
