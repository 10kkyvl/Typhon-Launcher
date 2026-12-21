package main

import (
	"os"
	"strings"
	"testing"
)

// Read the startup code in call order so the shutdown-order check also
// sees hooks installed before the shell is created.
func launcherWiring(t *testing.T) string {
	t.Helper()
	var code strings.Builder
	for _, file := range []string{"main.go", "bootstrap_modes.go", "wire_core.go", "wire_account.go", "wire_telemetry.go", "wire_shell.go"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		code.Write(body)
	}
	return code.String()
}

func TestWireDownloadOriginBeforeStartup(t *testing.T) {
	code := launcherWiring(t)
	create := strings.Index(code, "install.NewService(")
	check := strings.Index(code, "d.downloadManager.SetOriginCheck(d.installService.CheckDownloadOrigin)")
	if create < 0 || check < create || strings.Count(code, ".SetOriginCheck(") != 1 {
		t.Fatal("wire the installer's origin check once after constructing the installer")
	}
}
