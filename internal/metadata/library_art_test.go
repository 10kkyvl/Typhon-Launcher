package metadata

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"typhon/internal/catalog"
)

func libraryLogoServer(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 300, 100))
	for y := 20; y < 80; y++ {
		for x := 45; x < 255; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 218, G: 187, B: 96, A: 255})
		}
	}
	var body bytes.Buffer
	if err := png.Encode(&body, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logo.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if _, err := w.Write(body.Bytes()); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/logo.png"
}

func libraryMetadata(base, logo string) GameMetadata {
	meta := fullMetadata(base)
	meta.Cover = &ImageRef{URL: base + "/270x380-portrait.png"}
	meta.Screenshots = refs(base, "/1280x720-shot.png")
	meta.SteamAppID = "480"
	meta.LibraryHero = &ImageRef{URL: base + "/1920x620-wide.png"}
	meta.Logo = &ImageRef{URL: logo}
	return meta
}

func TestSteamLibraryArtIsLocalAndSeparateFromGallery(t *testing.T) {
	srv, _ := sizedImageServer(t)
	logo := libraryLogoServer(t)
	meta := libraryMetadata(srv.URL, logo)
	p := &fakeProvider{meta: map[string]GameMetadata{"2657": meta}}
	s, c, _ := newTestService(t, p)
	game := addGame(t, c, catalog.Game{Title: "Prey"})
	v, err := s.ApplyMatch(game.ID, "2657")
	if err != nil {
		t.Fatal(err)
	}
	if v.HeroIsPoster || sourceOf(t, s, game.ID, v.Hero) != srv.URL+"/1920x620-wide.png" || len(v.Screenshots) != 1 || v.Screenshots[0].SourceURL != meta.Screenshots[0].URL {
		t.Fatalf("expected library hero with one separate screenshot, got %q %v %v", v.Hero, v.HeroIsPoster, v.Screenshots)
	}
	local := v.Logo
	if !strings.HasPrefix(local, "/media/") || sourceOf(t, s, game.ID, local) != logo {
		t.Fatalf("logo %q", local)
	}
	art, err := s.GetArt([]string{game.ID})
	if err != nil || art[game.ID].Hero != v.Hero || art[game.ID].Logo != local {
		t.Fatalf("inconsistent library art: %+v %v", art, err)
	}
	files, err := s.ArtFiles(game.ID)
	if err != nil || files.Hero == "" {
		t.Fatalf("missing local art: %+v %v", files, err)
	}
	if _, err := os.Stat(files.Hero); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	// Changed URLs cannot be fetched. Keep the two previous images on
	// transient errors, but never carry them to a different Steam app.
	next := libraryMetadata(srv.URL+"/obsolete", srv.URL+"/unavailable.png")
	p.setMeta("2657", next)
	v, err = s.ApplyMatch(game.ID, "2657")
	if err != nil || v.Logo != local || v.Hero != art[game.ID].Hero {
		t.Fatalf("outage: %v %v", v, err)
	}
	next.SteamAppID = "481"
	p.setMeta("2657", next)
	v, err = s.ApplyMatch(game.ID, "2657")
	if err != nil || v.Logo != "" || v.Hero == art[game.ID].Hero {
		t.Fatalf("app change retained other game's art: %v %v", v, err)
	}
}

func TestSteamLibraryArtRefreshDownloadsOneBackgroundAndKeepsGalleryPartial(t *testing.T) {
	for _, tc := range []struct {
		name, path, want string
		hits             int64
		shots            int
	}{
		{"wide", "/1920x620-wide.png", "/1920x620-wide.png", 2, 0},
		{"not found", "/gone.png", "/1280x720-shot.png", 3, 1},
		{"misreported dimensions", "/100x200-vertical.png", "/1280x720-shot.png", 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, hits := sizedImageServer(t)
			m := libraryMetadata(srv.URL, libraryLogoServer(t))
			m.LibraryHero = &ImageRef{URL: srv.URL + tc.path, Width: 1920, Height: 620}
			m.Screenshots = refs(srv.URL, "/1280x720-shot.png", "/1920x1080-other.png")
			p := &fakeProvider{meta: map[string]GameMetadata{"2657": m}}
			s, c, _ := newTestService(t, p)
			game := addGame(t, c, catalog.Game{Title: "Prey"})
			v, err := s.apply(context.Background(), game, m, modeArt)
			if err != nil {
				t.Fatal(err)
			}
			if v.Logo == "" || sourceOf(t, s, game.ID, v.Hero) != srv.URL+tc.want || !v.Game.MetadataPartial || len(v.Screenshots) != tc.shots || hits.Load() != tc.hits {
				t.Fatalf("hero=%q logo=%q shots=%d partial=%v hits=%d", v.Hero, v.Logo, len(v.Screenshots), v.Game.MetadataPartial, hits.Load())
			}
			if tc.shots > 0 {
				return
			}
			// A full refresh completes the gallery without fetching the
			// same library background and wordmark again.
			full, err := s.ApplyMatch(game.ID, "2657")
			if err != nil || full.Hero != v.Hero || full.Logo != v.Logo || len(full.Screenshots) != 2 || full.Game.MetadataPartial || hits.Load() != tc.hits+3 {
				t.Fatalf("full refresh: %v hero=%q logo=%q partial=%t shots=%d hits=%d", err, full.Hero, full.Logo, full.Game.MetadataPartial, len(full.Screenshots), hits.Load())
			}
		})
	}
}

func TestSteamLibraryArtHandlesMissingPlateBlankAndBrokenFiles(t *testing.T) {
	var plate, blank bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	if err := png.Encode(&blank, img); err != nil {
		t.Fatal(err)
	}
	for _, pt := range []image.Point{{0, 0}, {99, 0}, {0, 49}, {99, 49}, {50, 25}} {
		img.SetNRGBA(pt.X, pt.Y, color.NRGBA{A: 200})
	}
	if err := png.Encode(&plate, img); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{blank.Bytes(), plate.Bytes(), plate.Bytes()[:40]} {
		if err := validateLibraryImage(AssetLogo, fetchedImage{Width: 100, Height: 50, Format: "png", Data: data}); !errors.Is(err, errImageFormat) {
			t.Errorf("invalid logo accepted: %v", err)
		}
	}
	if err := validateLibraryImage(AssetLibraryHero, fetchedImage{Width: 1920, Height: 620, Format: "jpeg", Data: []byte("truncated")}); !errors.Is(err, errImageFormat) {
		t.Fatal(err)
	}
	srv, _ := sizedImageServer(t)
	m := libraryMetadata(srv.URL, srv.URL+"/missing.png")
	m.LibraryHero, m.Screenshots = nil, nil
	p := &fakeProvider{meta: map[string]GameMetadata{"2657": m}}
	s, c, _ := newTestService(t, p)
	game := addGame(t, c, catalog.Game{Title: "Prey"})
	v, err := s.ApplyMatch(game.ID, "2657")
	if err != nil || v.Logo != "" || v.Hero != v.Cover || !v.HeroIsPoster {
		t.Fatalf("poster fallback: %+v %v", v, err)
	}
}

func TestSteamLibraryArtRollsBackFilesAfterCatalogError(t *testing.T) {
	srv, _ := sizedImageServer(t)
	m := libraryMetadata(srv.URL, libraryLogoServer(t))
	p := &fakeProvider{meta: map[string]GameMetadata{"2657": m}}
	s, c, _ := newTestService(t, p)
	game := addGame(t, c, catalog.Game{Title: "Prey"})
	first, err := s.ApplyMatch(game.ID, "2657")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(s.store.mediaRoot(), gamesDirName, game.ID)
	before := stateFiles(t, folder)
	m.LibraryHero.URL = srv.URL + "/1920x620-new.png"
	m.Logo.URL = libraryLogoServer(t)
	p.setMeta("2657", m)
	failure := errors.New("rejected metadata update")
	s.applyMetadata = func(string, catalog.MetadataPatch) (catalog.Game, error) { return catalog.Game{}, failure }
	if _, err := s.ApplyMatch(game.ID, "2657"); !errors.Is(err, failure) {
		t.Fatalf("apply error: %v", err)
	}
	after := stateFiles(t, folder)
	if diff := changedFiles(before, after); len(diff) != 0 {
		t.Fatalf("orphaned or lost files: %v", diff)
	}
	art, err := s.GetArt([]string{game.ID})
	if err != nil || art[game.ID].Hero != first.Hero || art[game.ID].Logo != first.Logo {
		t.Fatalf("lost previous files: %+v %v", art, err)
	}
}
