package install

import (
	"errors"
	"path/filepath"
	"testing"

	"typhon/internal/download"
	"typhon/internal/emulators"
	"typhon/internal/library"
)

// releases is what the sources know about the releases these tests send:
// r-b is a PS2 release of game B, r-pc a PC release of game B, r-loose a PS2
// release matched to no game.
func releases(releaseID string) (ReleaseIdentity, bool) {
	known := map[string]ReleaseIdentity{
		"r-b":     {SourceID: "s1", GameID: "game-b", Platform: emulators.PS2},
		"r-pc":    {SourceID: "s1", GameID: "game-b"},
		"r-loose": {SourceID: "s1", Platform: emulators.PS2},
	}
	identity, ok := known[releaseID]
	return identity, ok
}

func aliases(a, b string) bool {
	return a == b || (a == "game-b" && b == "game-b-alias") || (a == "game-b-alias" && b == "game-b")
}

func consoleRequest(releaseID, gameID, platform, title string) download.Origin {
	return download.Origin{ReleaseID: releaseID, SourceID: "s1", GameID: gameID, Platform: platform, Title: title, Cover: imageCover}
}

func releaseCheckedService(t *testing.T) (*Service, *download.Manager, *library.Service) {
	t.Helper()
	for _, key := range []string{"APPDATA", "HOME", "XDG_CONFIG_HOME", "TYPHON_TEST_DATA_DIR"} {
		t.Setenv(key, t.TempDir())
	}
	lib, err := library.NewServiceAt(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	manager := new(download.Manager)
	s, err := NewService(nil, manager, lib)
	if err != nil {
		t.Fatal(err)
	}
	manager.SetOriginCheck(s.CheckDownloadOrigin)
	s.SetReleaseIdentity(releases, aliases)
	return s, manager, lib
}

// The 1.4.x game page sent a console release of a related game B with the id,
// title and cover of the PC game A it was listed on.
func TestConsoleReleaseSentUnderAnotherGameIsRefusedBeforeTheDownload(t *testing.T) {
	cases := []struct {
		name   string
		origin download.Origin
	}{
		{"another game", consoleRequest("r-b", "game-a", emulators.PS2, "Game A")},
		{"another console", consoleRequest("r-b", "game-b", emulators.PS1, "Game B")},
		{"a PC release as a console image", consoleRequest("r-pc", "game-b", emulators.PS2, "Game B")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, manager, lib := releaseCheckedService(t)

			_, started := manager.StartDownloadFrom("hash", t.TempDir(), nil, tc.origin)
			_, added := manager.AddTask(t.Context(), download.AddRequest{Origin: tc.origin})

			for name, err := range map[string]error{"start": started, "add task": added} {
				if !errors.Is(err, errImageReleaseMismatch) {
					t.Fatalf("%s = %v, want %v", name, err, errImageReleaseMismatch)
				}
			}
			if got := manager.List(); len(got) != 0 {
				t.Fatalf("downloads = %+v", got)
			}
			if got := lib.GetGames(); len(got) != 0 {
				t.Fatalf("library = %+v", got)
			}
		})
	}
}

func TestConsoleReleaseOfItsOwnGameIsLetThrough(t *testing.T) {
	cases := []struct {
		name   string
		origin download.Origin
	}{
		{"its own game page", consoleRequest("r-b", "game-b", emulators.PS2, "Game B")},
		{"an alias of its game", consoleRequest("r-b", "game-b-alias", emulators.PS2, "Game B")},
		{"a request that names no game", consoleRequest("r-b", "", emulators.PS2, "Game B")},
		{"a release matched to no game", consoleRequest("r-loose", "game-a", emulators.PS2, "Game A")},
		{"a release the sources no longer list", consoleRequest("r-gone", "game-a", emulators.PS2, "Game A")},
		{"a release of another source under the same id", download.Origin{ReleaseID: "r-b", SourceID: "s2", GameID: "game-a", Platform: emulators.PS2}},
		{"a PC download of a console release", download.Origin{ReleaseID: "r-b", SourceID: "s1", GameID: "game-a"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, manager, _ := releaseCheckedService(t)

			_, started := manager.StartDownloadFrom("hash", t.TempDir(), nil, tc.origin)
			_, added := manager.AddTask(t.Context(), download.AddRequest{Origin: tc.origin})

			for name, err := range map[string]error{"start": started, "add task": added} {
				if errors.Is(err, errImageReleaseMismatch) || errors.Is(err, errImageOptions) {
					t.Fatalf("%s refused a legitimate request: %v", name, err)
				}
			}
		})
	}
}

func TestReleaseCheckWaitsForTheSources(t *testing.T) {
	manager := new(download.Manager)
	manager.SetOriginCheck(new(Service).CheckDownloadOrigin)
	_, err := manager.StartDownloadFrom("hash", t.TempDir(), nil, consoleRequest("r-b", "game-a", emulators.PS2, "Game A"))
	if errors.Is(err, errImageReleaseMismatch) {
		t.Fatalf("refused without anything known about the release: %v", err)
	}
}
