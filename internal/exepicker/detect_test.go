package exepicker

import "testing"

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
