package selfupdate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mockInstallDir = "Typhon Test"

func TestMockNSISWritesOnlyTheVacantTestInstallation(t *testing.T) {
	root := t.TempDir()
	install := filepath.Join(root, mockInstallDir)
	if err := os.Mkdir(install, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(install, "typhon.exe")
	head := `"setup.exe" /S /D=`
	for _, cmd := range []string{head + t.TempDir(), head + `"` + install + `"`, head + install + " /S", `"setup.exe" /D=` + install} {
		if err := mockNSIS(root, cmd); err == nil {
			t.Errorf("accepted %q", cmd)
		}
	}
	if err := mockNSIS(root, head+install); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, target); got != newBody {
		t.Fatalf("installed %q", got)
	}
	if err := mockNSIS(root, head+install); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("occupied target: %v", err)
	}
}

// NSIS consumes the rest of the command line after /D=, including spaces.
// Write a marker only in the helper's fixture, never at an arbitrary /D=.
func mockNSIS(dir, cmd string) error {
	_, destination, ok := strings.Cut(cmd, `" /S /D=`)
	if !ok || destination != filepath.Join(dir, mockInstallDir) {
		return errors.New("expected a silent install to the test directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	f, err := root.OpenFile(filepath.Join(mockInstallDir, "typhon.exe"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.Join(err, root.Close())
	}
	_, err = f.WriteString(newBody)
	return errors.Join(err, f.Close(), root.Close())
}
