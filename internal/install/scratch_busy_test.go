package install

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestScratchChecksConcretePathsAfterAnExternalInstallerExited(t *testing.T) {
	for _, kind := range []string{"waiting elsewhere", "completed elsewhere", "running without a destination", "candidate", "extra setup", "completed executable", "source"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t)
			dest := filepath.Join(r.games, "Game")
			scratch := dest + partialSuffix
			file := filepath.Join(scratch, "game.exe")
			mkFile(t, file, 64)
			owner := Installation{ID: "old", Type: TypePortable, Destination: dest, Status: StatusInterrupted}
			other := Installation{ID: "other", Type: TypeExeInstaller, Status: StatusWaitingForUser}
			want := errBusy
			switch kind {
			case "waiting elsewhere":
				other.Executable = filepath.Join(r.games, "Other", "game.exe")
				want = nil
			case "completed elsewhere":
				other.Status = StatusCompleted
				want = nil
			case "running without a destination":
				other.Status = StatusInstalling
			case "candidate":
				other.Candidates = []Candidate{{Path: file}}
			case "extra setup":
				other.ExtraInstallers = []string{file}
			case "completed executable":
				other.Status = StatusCompleted
				other.Executable = file
			case "source":
				other.InstallerPath = file
			}
			r.add(other)
			if err := r.s.checkScratch(owner, scratch); !errors.Is(err, want) {
				t.Fatalf("scratch check = %v, want %v", err, want)
			}
		})
	}
}
