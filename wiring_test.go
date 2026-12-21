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
