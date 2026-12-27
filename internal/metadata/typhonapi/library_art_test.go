package typhonapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"typhon/internal/metadata"
)

func TestSteamLibraryArtFromGetAndResolve(t *testing.T) {
	const hero = "https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/480/hash/library_hero.jpg?t=6"
	const logo = "https://cdn.akamai.steamstatic.com/steam/apps/480/logo.png"
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		game := fmt.Sprintf(`{"providerId":"2657","title":"Artwork","steamAppId":480,"libraryHero":{"url":%q},"logo":{"url":%q}}`, hero, logo)
		if r.Method == http.MethodPost {
			game = `{"games":[{"title":"Artwork","game":` + game + `}]}`
		}
		if _, err := w.Write([]byte(game)); err != nil {
			t.Error(err)
		}
	}), nil)
	ctx := context.Background()
	got, err := client.Get(ctx, "2657")
	if err != nil {
		t.Fatal(err)
	}
	matches, err := client.Resolve(ctx, []string{"Artwork"})
	if err != nil || len(matches) != 1 {
		t.Fatalf("resolve: %v %v", matches, err)
	}
	for _, g := range []metadata.GameMetadata{got, matches[0].Meta} {
		if g.LibraryHero == nil || g.LibraryHero.URL != hero || g.Logo == nil || g.Logo.URL != logo || g.SteamAppID != "480" {
			t.Fatalf("missing Steam library art: %+v", g)
		}
	}
}

func TestSteamLibraryArtRequiresMatchingAppAndCDN(t *testing.T) {
	const base = "https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/"
	const logo = "https://cdn.akamai.steamstatic.com/steam/apps/480/logo.png"
	for _, tc := range []struct {
		id         string
		steam      int64
		hero, logo string
		ok         bool
	}{
		{"steam:480", 0, base + "480/hd/library_hero_2x.jpg", logo, true},
		{"steam:481", 480, base + "480/hero.jpg", logo, false},
		{"2657", 0, base + "480/hero.jpg", logo, false},
		{"2657", 481, base + "480/hero.jpg", logo, false},
		{"2657", 480, base + "480/../481/hero.jpg", logo + "?other", false},
		{"2657", 480, "https://example.org/hero.jpg", "https://example.org/logo.png", false},
		{"2657", 480, "", "", false},
	} {
		g, err := gameMetadata(gameResponse{ProviderID: tc.id, Title: "Art", SteamAppID: tc.steam,
			LibraryHero: &imagePayload{URL: tc.hero}, Logo: &imagePayload{URL: tc.logo}})
		if err != nil || (g.LibraryHero != nil) != tc.ok || (g.Logo != nil) != tc.ok {
			t.Errorf("%+v: hero=%v logo=%v err=%v", tc, g.LibraryHero, g.Logo, err)
		}
	}
}
