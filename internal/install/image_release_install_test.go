package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"typhon/internal/download"
	"typhon/internal/emulators"
)

var oneImage = imageTree{"Game/game.iso": "big"}

func (r *rig) imageFile(downloadID string) string {
	r.t.Helper()
	dir, err := sourceDir(r.current(downloadID))
	if err != nil {
		r.t.Fatal(err)
	}
	return filepath.Join(dir, "game.iso")
}

func (r *rig) wantNothingInstalled(downloadID string) {
	r.t.Helper()
	r.reg.mu.Lock()
	cards := len(r.reg.images)
	r.reg.mu.Unlock()
	if cards != 0 {
		r.t.Fatalf("a card was recorded: %+v", r.reg.images)
	}
	if _, err := os.Stat(r.imageFile(downloadID)); err != nil {
		r.t.Fatalf("the downloaded image is gone: %v", err)
	}
}

// A download queued by 1.4.x under the game page it was listed on, finished in
// 2.0: its stored origin names game A for a release of game B.
func TestFinishedImageOfAnotherGameIsRefusedByStart(t *testing.T) {
	cases := []struct {
		name   string
		origin download.Origin
		opts   StartOptions
	}{
		{
			name:   "an image download",
			origin: consoleRequest("r-b", "game-a", emulators.PS2, "Game A"),
			opts:   StartOptions{Platform: emulators.PS2, Title: "Game A", Cover: imageCover},
		},
		{
			name:   "a download without a console started as an image",
			origin: download.Origin{ReleaseID: "r-b", SourceID: "s1", GameID: "game-a"},
			opts:   StartOptions{Platform: emulators.PS2, Title: "Game A"},
		},
		{
			name:   "another console",
			origin: consoleRequest("r-b", "game-b", emulators.PS1, "Game B"),
			opts:   StartOptions{Platform: emulators.PS1, Title: "Game B"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.s.SetReleaseIdentity(releases, aliases)
			r.imageDownload("d1", oneImage, tc.origin)

			if _, err := r.s.Start("d1", tc.opts); !errors.Is(err, errImageReleaseMismatch) {
				t.Fatalf("Start = %v, want %v", err, errImageReleaseMismatch)
			}

			if items := r.s.List(); len(items) != 0 {
				t.Fatalf("installs = %+v", items)
			}
			r.wantNothingInstalled("d1")
		})
	}
}

func TestFinishedImageOfAnotherGameIsNotAutoInstalled(t *testing.T) {
	r := newRig(t)
	r.s.SetReleaseIdentity(releases, aliases)
	d := r.imageDownload("d1", oneImage, consoleRequest("r-b", "game-a", emulators.PS2, "Game A"))

	r.s.HandleDownloadCompleted(d)
	r.s.HandleDownloadCompleted(r.current("d1"))
	r.s.resumeImageInstalls(t.Context())

	items := r.s.List()
	if len(items) != 1 {
		t.Fatalf("records = %+v, want the one refusal the player sees", items)
	}
	if got := items[0]; got.Status != StatusFailed || got.Destination != "" || !strings.Contains(got.Error, "install.image_release_mismatch") {
		t.Fatalf("record = %+v", viewOf(got))
	}
	if got := items[0]; got.Name != "Game" || got.Cover != "" {
		t.Fatalf("the refusal is shown as %q with cover %q, the name and cover of the game it does not belong to", got.Name, got.Cover)
	}
	if !r.current("d1").ImageAttempted {
		t.Fatal("the refusal would repeat at every start")
	}
	r.wantNothingInstalled("d1")
}

func TestRetryOfAnImageOfAnotherGameIsRefused(t *testing.T) {
	r := newRig(t)
	r.freeSpace(16, nil)
	r.s.HandleDownloadCompleted(r.imageDownload("d1", oneImage, consoleRequest("r-b", "game-a", emulators.PS2, "Game A")))
	item := r.s.List()[0]
	r.freeSpace(1<<40, nil)
	r.s.SetReleaseIdentity(releases, aliases)

	if err := r.s.Retry(item.ID); !errors.Is(err, errImageReleaseMismatch) {
		t.Fatalf("Retry = %v, want %v", err, errImageReleaseMismatch)
	}

	if got := r.get(item.ID); got.Status != StatusFailed || got.Destination != "" {
		t.Fatalf("record after a refused retry = %+v", viewOf(got))
	}
	r.wantNothingInstalled("d1")
}

func TestFinishedImageOfItsOwnGameInstallsAsBefore(t *testing.T) {
	cases := []struct {
		name   string
		origin download.Origin
	}{
		{"its own game", consoleRequest("r-b", "game-b", emulators.PS2, "Console Game")},
		{"an alias of its game", consoleRequest("r-b", "game-b-alias", emulators.PS2, "Console Game")},
		{"a release the sources no longer list", consoleRequest("r-gone", "game-a", emulators.PS2, "Console Game")},
		{"a release matched to no game", consoleRequest("r-loose", "game-a", emulators.PS2, "Console Game")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.s.SetReleaseIdentity(releases, aliases)

			r.s.HandleDownloadCompleted(r.imageDownload("d1", oneImage, tc.origin))

			items := r.s.List()
			if len(items) != 1 {
				t.Fatalf("records = %+v", items)
			}
			r.wantOneImageCard(items[0])
		})
	}
}

// A pre-2.0 request can name the wrong game even after its files have
// been copied. Both startup and Retry resume at registration in that case.
func TestCommittedImageRecoveryChecksTheStoredRelease(t *testing.T) {
	for _, tc := range []struct {
		name, release, game string
		refuse              bool
	}{
		{"another game", "r-b", "game-a", true},
		{"another platform", "r-pc", "game-b", true},
		{"same game", "r-b", "game-b", false},
		{"alias", "r-b", "game-b-alias", false},
		{"unknown release", "r-gone", "game-a", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origin := consoleRequest(tc.release, tc.game, emulators.PS2, "Game")
			origin.Platform = "" // Recovery uses the platform of the installed image.
			r, item := crashedImageOf(t, func(dest string) {
				mkFile(t, filepath.Join(dest, "game.iso"), 4096)
			}, ModeMove, origin)
			if !tc.refuse {
				done := r.s.waitStatus(t, item.ID, StatusCompleted)
				if game := r.card(t, done.GameID); game.Emulation == nil {
					t.Fatal("missing emulated game")
				}
				return
			}
			assertRefused := func() {
				t.Helper()
				waitFor(t, "registration to settle", func() bool {
					after, ok := r.s.snapshot(item.ID)
					return ok && (after.Status == StatusFailed || after.Status == StatusCompleted)
				})
				after, ok := r.s.snapshot(item.ID)
				if !ok || after.Status != StatusFailed || !strings.Contains(after.Error, "install.image_release_mismatch") {
					t.Fatalf("recovery status = %s, error = %q", after.Status, after.Error)
				}
				if games := r.lib.GetGames(); len(games) != 0 {
					t.Fatalf("registered a different game: %+v", games)
				}
			}
			assertRefused()
			if err := r.s.Retry(item.ID); err != nil {
				t.Fatal(err)
			}
			assertRefused()
			if err := r.s.Dismiss(item.ID); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(filepath.Join(item.Destination, "game.iso")); err != nil || info.Size() != 4096 {
				t.Fatalf("lost the committed copy: %v, %v", info, err)
			}
		})
	}
}
