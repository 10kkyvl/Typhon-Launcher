package typhonapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/app"
	"typhon/internal/catalog"
	"typhon/internal/metadata"
)

func newTestClient(t *testing.T, handler http.Handler, token TokenFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	if token == nil {
		token = func() (string, error) { return "", nil }
	}
	client, err := New(srv.URL, account.SessionAccess{Token: token})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write body: %v", err)
	}
}

func TestNewValidatesInput(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		token   TokenFunc
	}{
		{"empty url", "", func() (string, error) { return "", nil }},
		{"plain http outside loopback", "http://example.com", func() (string, error) { return "", nil }},
		{"unsupported scheme", "ftp://example.com", func() (string, error) { return "", nil }},
		{"no token source", "https://api.example.com", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.baseURL, account.SessionAccess{Token: tc.token}); err == nil {
				t.Fatal("client accepted invalid configuration")
			}
		})
	}
}

func TestSearchMapsCandidates(t *testing.T) {
	var gotPath, gotQuery, gotAuth string
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		writeJSON(t, w, http.StatusOK, `{"candidates":[
			{"providerId":"2657","title":"Prey","releaseYear":2017,"developer":"Arkane Studios","thumbUrl":"https://images.igdb.com/a.jpg"},
			{"providerId":"7","title":" Prey ","releaseYear":2006},
			{"providerId":"","title":"без id"},
			{"providerId":"9","title":"   "}
		]}`)
	}), func() (string, error) { return "session-token", nil })

	got, err := client.Search(context.Background(), "Prey", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotPath != account.APIPrefix+"/metadata/search" {
		t.Fatalf("path = %q", gotPath)
	}
	if !strings.Contains(gotQuery, "q=Prey") || !strings.Contains(gotQuery, "limit=5") {
		t.Fatalf("query = %q", gotQuery)
	}
	if gotAuth != "Bearer session-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if len(got) != 2 {
		t.Fatalf("candidates = %d, want the two valid ones: %+v", len(got), got)
	}
	if got[0].ProviderID != "2657" || got[0].ReleaseYear != 2017 || got[0].Developer != "Arkane Studios" {
		t.Fatalf("candidate = %+v", got[0])
	}
	if got[0].ThumbURL != "https://images.igdb.com/a.jpg" {
		t.Fatalf("thumb = %q", got[0].ThumbURL)
	}
	if got[1].Title != "Prey" {
		t.Fatalf("title not trimmed: %q", got[1].Title)
	}
}

func TestBrowseUsesPOSTForPersonalQueriesAndSendsHeaders(t *testing.T) {
	var gotMethod, gotPath, gotAuth, gotVersion string
	var body catalog.GameQuery
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotAuth, gotVersion = r.Header.Get("Authorization"), r.Header.Get("X-Typhon-Version")
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode POST body: %v", err)
		}
		writeJSON(t, w, http.StatusOK, `{"protocolVersion":1,"items":[],"page":1,"pageSize":60}`)
	}), func() (string, error) { return "session-token", nil })

	_, err := client.Browse(context.Background(), catalog.GameQuery{
		Sort: "for-you", Page: 1, PageSize: 60,
		Profile: `{"genres":{"Action":1}}`, ExcludeLibrary: "library-id", ExcludeNotInterested: "dismissed-id",
	})
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != account.APIPrefix+"/catalog/games" {
		t.Fatalf("request = %s %s, want POST catalog games", gotMethod, gotPath)
	}
	if gotAuth != "Bearer session-token" || gotVersion != app.Version {
		t.Fatalf("headers auth=%q version=%q", gotAuth, gotVersion)
	}
	if body.Sort != "for-you" || body.Profile == "" || body.ExcludeLibrary != "library-id" || body.ExcludeNotInterested != "dismissed-id" {
		t.Fatalf("POST body = %+v", body)
	}
}

func TestBrowseUsesGETForGeneralQueries(t *testing.T) {
	var gotMethod string
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.Query().Get("sort") != "popular" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		writeJSON(t, w, http.StatusOK, `{"protocolVersion":1,"items":[]}`)
	}), nil)
	if _, err := client.Browse(context.Background(), catalog.GameQuery{Sort: "popular"}); err != nil {
		t.Fatalf("browse: %v", err)
	}
	if gotMethod != http.MethodGet {
		t.Fatalf("method = %q, want GET", gotMethod)
	}
}

func TestBrowseFallsBackToShortGETWhenPOSTIsUnsupported(t *testing.T) {
	var methods []string
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method == http.MethodPost {
			writeJSON(t, w, http.StatusMethodNotAllowed, `{"error":{"code":"method_not_allowed"}}`)
			return
		}
		writeJSON(t, w, http.StatusOK, `{"protocolVersion":1,"items":[]}`)
	}), nil)
	if _, err := client.Browse(context.Background(), catalog.GameQuery{Profile: `{"genres":{"Action":1}}`}); err != nil {
		t.Fatalf("browse fallback: %v", err)
	}
	if len(methods) != 2 || methods[0] != http.MethodPost || methods[1] != http.MethodGet {
		t.Fatalf("methods = %v, want POST then GET", methods)
	}
}

func TestBrowseDoesNotFallbackToOversizedGET(t *testing.T) {
	requests := 0
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost {
			t.Error("oversized personal query unexpectedly fell back to GET")
		}
		writeJSON(t, w, http.StatusNotFound, `{"error":{"code":"not_found"}}`)
	}), nil)
	if _, err := client.Browse(context.Background(), catalog.GameQuery{Profile: `{"genres":{"Action":1}}`, ExcludeLibrary: strings.Repeat("x", 7000)}); err == nil {
		t.Fatal("browse unexpectedly succeeded")
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want only POST", requests)
	}
}

func TestSearchKeepsGameTypeAndParent(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"candidates":[{"providerId":"7","title":"Prey","gameType":" DLC ","parentId":" 2657 "}]}`)
	}), func() (string, error) { return "", nil })

	got, err := client.Search(context.Background(), "Prey", 5)
	if err != nil || len(got) != 1 || got[0].GameType != "DLC" || got[0].ParentID != "2657" {
		t.Fatalf("search = %+v, %v", got, err)
	}
}

func TestSearchSendsNoAuthorizationForGuest(t *testing.T) {
	var hadAuth bool
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hadAuth = r.Header["Authorization"]
		writeJSON(t, w, http.StatusOK, `{"candidates":[]}`)
	}), func() (string, error) { return "", nil })

	if _, err := client.Search(context.Background(), "Prey", 0); err != nil {
		t.Fatalf("search: %v", err)
	}
	if hadAuth {
		t.Fatal("guest request carried an Authorization header")
	}
}

func TestSearchClampsLimit(t *testing.T) {
	var gotLimit string
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLimit = r.URL.Query().Get("limit")
		writeJSON(t, w, http.StatusOK, `{"candidates":[]}`)
	}), nil)

	if _, err := client.Search(context.Background(), "Prey", 500); err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotLimit != "25" {
		t.Fatalf("limit = %q, want it clamped to 25", gotLimit)
	}
}

func TestSearchRejectsEmptyQuery(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("empty query reached the server")
	}), nil)

	if _, err := client.Search(context.Background(), "   ", 5); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("err = %v, want ErrBadRequest", err)
	}
}

func TestGetMapsGame(t *testing.T) {
	var gotPath string
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeJSON(t, w, http.StatusOK, `{
			"providerId":"2657",
			"title":"Prey",
			"summary":"Первый абзац.\n\nВторой абзац.",
			"releaseDate":"2017-05-05T00:00:00Z",
			"developer":"Arkane Studios",
			"publisher":"Bethesda Softworks",
			"genres":["Shooter","Adventure"],
			"themes":["Science fiction"],
			"platforms":["PC (Microsoft Windows)"],
			"cover":{"url":"https://images.igdb.com/cover.jpg","width":264,"height":374},
			"screenshots":[
				{"url":"https://images.igdb.com/1.jpg","width":1920,"height":1080},
				{"url":"","width":1,"height":1}
			]
		}`)
	}), nil)

	meta, err := client.Get(context.Background(), "2657")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if gotPath != account.APIPrefix+"/metadata/games/2657" {
		t.Fatalf("path = %q", gotPath)
	}
	if meta.ProviderID != "2657" || meta.Title != "Prey" {
		t.Fatalf("meta = %+v", meta)
	}
	if !strings.Contains(meta.Summary, "\n\n") {
		t.Fatalf("summary paragraphs lost: %q", meta.Summary)
	}
	if meta.ReleaseDate == nil || meta.ReleaseDate.Year() != 2017 {
		t.Fatalf("release date = %v", meta.ReleaseDate)
	}
	if meta.Developer != "Arkane Studios" || meta.Publisher != "Bethesda Softworks" {
		t.Fatalf("companies = %q / %q", meta.Developer, meta.Publisher)
	}
	if len(meta.Genres) != 2 || len(meta.Themes) != 1 || len(meta.Platforms) != 1 {
		t.Fatalf("lists = %+v", meta)
	}
	if meta.Cover == nil || meta.Cover.Width != 264 {
		t.Fatalf("cover = %+v", meta.Cover)
	}
	if len(meta.Screenshots) != 1 {
		t.Fatalf("screenshots = %d, want the one with a url", len(meta.Screenshots))
	}
}

func TestGetMapsArtworksLikeScreenshots(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []metadata.ImageRef
	}{
		{
			name: "with artworks",
			body: `{"providerId":"2657","title":"Prey",
				"artworks":[
					{"url":"https://typhon.example/api/v1/metadata/images/t_screenshot_huge/ar1.jpg","width":1280,"height":720},
					{"url":"","width":1920,"height":1080},
					{"url":"https://typhon.example/api/v1/metadata/images/t_screenshot_huge/ar2.jpg","width":600,"height":900}
				]}`,
			want: []metadata.ImageRef{
				{URL: "https://typhon.example/api/v1/metadata/images/t_screenshot_huge/ar1.jpg", Width: 1280, Height: 720},
				{URL: "https://typhon.example/api/v1/metadata/images/t_screenshot_huge/ar2.jpg", Width: 600, Height: 900},
			},
		},
		{
			name: "without artworks",
			body: `{"providerId":"2657","title":"Prey","screenshots":[{"url":"https://images.igdb.com/1.jpg","width":1280,"height":720}]}`,
		},
		{
			name: "artworks of the wrong shape",
			body: `{"providerId":"2657","title":"Prey","artworks":[{"width":1280,"height":720}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(t, w, http.StatusOK, tc.body)
			}), nil)
			meta, err := client.Get(context.Background(), "2657")
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if !slices.Equal(meta.Artworks, tc.want) {
				t.Fatalf("artworks = %+v, want %+v", meta.Artworks, tc.want)
			}
		})
	}
}

func TestGetWithoutDeveloperStaysEmpty(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"providerId":"1","title":"Игра"}`)
	}), nil)

	meta, err := client.Get(context.Background(), "1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if meta.Developer != "" || meta.Publisher != "" {
		t.Fatalf("invented studio: %q / %q", meta.Developer, meta.Publisher)
	}
}

func TestGetRejectsNonNumericID(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid id reached the server")
	}), nil)

	for _, id := range []string{"", "  ", "abc", "12a", "../../secret", "1 2"} {
		if _, err := client.Get(context.Background(), id); !errors.Is(err, ErrBadRequest) {
			t.Fatalf("id %q: err = %v, want ErrBadRequest", id, err)
		}
	}
}

func TestGetRejectsIncompleteResponse(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"providerId":"1","title":"   "}`)
	}), nil)

	if _, err := client.Get(context.Background(), "1"); !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream", err)
	}
}

func TestStatusErrorsMapToDomainErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"provider not configured", http.StatusServiceUnavailable, `{"error":{"code":"metadata_unavailable","message":"x"}}`, metadata.ErrNotConfigured},
		{"game not found", http.StatusNotFound, `{"error":{"code":"not_found","message":"x"}}`, metadata.ErrNoMatch},
		{"rate limited", http.StatusTooManyRequests, `{"error":{"code":"rate_limited","message":"x"}}`, metadata.ErrRateLimited},
		{"bad request", http.StatusBadRequest, `{"error":{"code":"bad_request","message":"x"}}`, ErrBadRequest},
		{"server error", http.StatusInternalServerError, `{"error":{"code":"internal","message":"x"}}`, ErrUpstream},
		{"upstream error", http.StatusBadGateway, `{"error":{"code":"upstream_unavailable","message":"x"}}`, ErrUpstream},
		{"unavailable without code", http.StatusServiceUnavailable, `nonsense`, ErrUpstream},
		{"client outdated", http.StatusUpgradeRequired, `{"error":{"code":"client_outdated","message":"x"}}`, ErrOutdated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(t, w, tc.status, tc.body)
			}), nil)

			_, err := client.Get(context.Background(), "1")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestOutdatedClientDoesNotMatchErrUpstream(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusUpgradeRequired, `{"error":{"code":"client_outdated","message":"x"}}`)
	}), nil)

	_, err := client.Get(context.Background(), "1")
	if !errors.Is(err, ErrOutdated) {
		t.Fatalf("err = %v, want ErrOutdated", err)
	}
	if errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, must not match ErrUpstream", err)
	}
}

func TestRequestsCarryVersionHeaders(t *testing.T) {
	cases := []struct {
		name string
		call func(t *testing.T, client *Client)
	}{
		{"search", func(t *testing.T, client *Client) {
			if _, err := client.Search(context.Background(), "Prey", 5); err != nil {
				t.Fatalf("search: %v", err)
			}
		}},
		{"get", func(t *testing.T, client *Client) {
			if _, err := client.Get(context.Background(), "1"); err != nil {
				t.Fatalf("get: %v", err)
			}
		}},
		{"resolve", func(t *testing.T, client *Client) {
			if _, err := client.Resolve(context.Background(), []string{"Prey"}); err != nil {
				t.Fatalf("resolve: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotUserAgent, gotVersion string
			client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotUserAgent = r.Header.Get("User-Agent")
				gotVersion = r.Header.Get("X-Typhon-Version")
				switch {
				case strings.HasSuffix(r.URL.Path, "/metadata/search"):
					writeJSON(t, w, http.StatusOK, `{"candidates":[]}`)
				case strings.HasPrefix(r.URL.Path, account.APIPrefix+"/metadata/games/"):
					writeJSON(t, w, http.StatusOK, `{"providerId":"1","title":"Игра"}`)
				default:
					writeJSON(t, w, http.StatusOK, `{"games":[]}`)
				}
			}), nil)

			tc.call(t, client)

			if gotUserAgent != account.UserAgent {
				t.Fatalf("user-agent = %q, want %q", gotUserAgent, account.UserAgent)
			}
			if gotVersion != app.Version {
				t.Fatalf("x-typhon-version = %q, want %q", gotVersion, app.Version)
			}
		})
	}
}

func TestBrokenBodyIsAnError(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"providerId":`)
	}), nil)

	if _, err := client.Get(context.Background(), "1"); !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream", err)
	}
}

func TestTokenFailurePropagates(t *testing.T) {
	broken := errors.New("нет доступа к хранилищу")
	client := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request sent despite a token failure")
	}), func() (string, error) { return "", broken })

	if _, err := client.Get(context.Background(), "1"); !errors.Is(err, broken) {
		t.Fatalf("err = %v, want the token error", err)
	}
}

func TestCancelledContext(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"candidates":[]}`)
	}), nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Search(ctx, "Prey", 5); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestNameIsProvider(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil)
	if client.Name() != "igdb" {
		t.Fatalf("name = %q", client.Name())
	}
}

func TestRateLimitCarriesRetryAfter(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		writeJSON(t, w, http.StatusTooManyRequests, `{"error":{"code":"rate_limited","message":"x"}}`)
	}), nil)

	_, err := client.Get(context.Background(), "1")
	var reply *account.StatusError
	if !errors.As(err, &reply) || reply.RetryAfter != 30*time.Second {
		t.Errorf("lost metadata response: %v", err)
	}
	var limit *metadata.RateLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("err = %v, want a RateLimitError", err)
	}
	if limit.RetryAfter != 30*time.Second {
		t.Fatalf("retry after = %v, want 30s", limit.RetryAfter)
	}
	if !errors.Is(err, metadata.ErrRateLimited) {
		t.Fatalf("err = %v, does not match the sentinel", err)
	}
}

func TestResolveSendsOneRequestForTheWholeBatch(t *testing.T) {
	var gotMethod, gotPath, gotBody, gotType string
	var requests int
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		gotMethod, gotPath, gotType = r.Method, r.URL.Path, r.Header.Get("Content-Type")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		gotBody = string(raw)
		writeJSON(t, w, http.StatusOK, `{"games":[
			{"title":"Prey","game":{"providerId":"2657","title":"Prey","developer":"Arkane Studios",
			 "cover":{"url":"https://images.igdb.com/cover.jpg","width":264,"height":374},
			 "screenshots":[{"url":"https://images.igdb.com/shot.jpg","width":1920,"height":1080}]}},
			{"title":"Celeste","game":{"providerId":"26226","title":"Celeste"}}
		]}`)
	}), nil)

	resolved, err := client.Resolve(context.Background(), []string{"Prey", " Celeste ", "   "})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want one batched request", requests)
	}
	if gotMethod != http.MethodPost || gotPath != account.APIPrefix+"/metadata/resolve" {
		t.Fatalf("request = %s %s, want POST %s/metadata/resolve", gotMethod, gotPath, account.APIPrefix)
	}
	if gotType != "application/json" {
		t.Fatalf("content type = %q", gotType)
	}
	if !strings.Contains(gotBody, `"titles":["Prey","Celeste"]`) {
		t.Fatalf("body = %s, want the trimmed titles", gotBody)
	}
	if len(resolved) != 2 {
		t.Fatalf("resolved %d games, want 2", len(resolved))
	}
	if resolved[0].Title != "Prey" || resolved[0].Meta.ProviderID != "2657" {
		t.Fatalf("first resolution = %+v", resolved[0])
	}
	if resolved[0].Meta.Cover == nil || resolved[0].Meta.Cover.URL == "" {
		t.Fatal("cover not mapped")
	}
	if len(resolved[0].Meta.Screenshots) != 1 {
		t.Fatalf("screenshots = %d, want 1", len(resolved[0].Meta.Screenshots))
	}
}

func TestResolveSkipsIncompleteEntries(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"games":[
			{"title":"Broken","game":{"providerId":"","title":""}},
			{"title":"Prey","game":{"providerId":"2657","title":"Prey"}}
		]}`)
	}), nil)

	resolved, err := client.Resolve(context.Background(), []string{"Broken", "Prey"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(resolved) != 1 || resolved[0].Title != "Prey" {
		t.Fatalf("resolved = %+v, want only the complete entry", resolved)
	}
}

func TestResolveRejectsEmptyInput(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("client called the server for an empty batch")
	}), nil)

	for _, titles := range [][]string{nil, {}, {"", "   "}} {
		if _, err := client.Resolve(context.Background(), titles); !errors.Is(err, ErrBadRequest) {
			t.Fatalf("resolve(%v) error = %v, want ErrBadRequest", titles, err)
		}
	}
}

func TestResolveCapsTheBatch(t *testing.T) {
	var gotBody string
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		gotBody = string(raw)
		writeJSON(t, w, http.StatusOK, `{"games":[]}`)
	}), nil)

	titles := make([]string, maxResolve+10)
	for i := range titles {
		titles[i] = "Game " + strconv.Itoa(i)
	}
	if _, err := client.Resolve(context.Background(), titles); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := strings.Count(gotBody, "Game "); got != maxResolve {
		t.Fatalf("sent %d titles, want the cap of %d", got, maxResolve)
	}
}

func TestResolveMapsRateLimit(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		writeJSON(t, w, http.StatusTooManyRequests, `{"error":{"code":"rate_limited"}}`)
	}), nil)

	_, err := client.Resolve(context.Background(), []string{"Prey"})
	var limit *metadata.RateLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("resolve error = %v, want RateLimitError", err)
	}
	if limit.RetryAfter != 7*time.Second {
		t.Fatalf("retry after = %v, want 7s", limit.RetryAfter)
	}
}

func TestSteamCardTransport(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != account.APIPrefix+"/metadata/games/steam:620" {
			t.Errorf("path %q", r.URL.Path)
		}
		if r.Header.Get("X-Typhon-Steam-Metadata") != "1" {
			t.Error("missing capability")
		}
		writeJSON(t, w, 200, `{"providerId":"steam:620","steamAppId":620,"title":"Portal 2","summary":"Steam description"}`)
	}), nil)
	g, e := client.Get(context.Background(), "steam:620")
	if e != nil || g.ProviderID != "steam:620" || g.SteamAppID != "620" {
		t.Fatalf("%+v %v", g, e)
	}
}

func TestBrowseRejectsLegacyAlphabeticalResultsForRankedQueries(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"items":[{"id":"alphabetical","title":" A misleading recommendation"}]}`)
	}), nil)
	for _, q := range []catalog.GameQuery{{Sort: "popular"}, {Sort: "rating"}, {Sort: "for-you"}, {Kind: "game"}, {ExcludeLibrary: "owned"}} {
		if _, err := client.Browse(context.Background(), q); !errors.Is(err, catalog.ErrBackendOutdated) {
			t.Fatalf("query=%+v err=%v", q, err)
		}
	}
	for _, sortName := range []string{"title", "year"} {
		if _, err := client.Browse(context.Background(), catalog.GameQuery{Sort: sortName}); err != nil {
			t.Fatalf("legacy %s: %v", sortName, err)
		}
	}
}

func TestGameMetadataStoreLinks(t *testing.T) {
	cases := []struct {
		name string
		body string
		want map[string]string
	}{
		{"absent", `{"providerId":"1","title":"A"}`, nil},
		{"empty object", `{"providerId":"1","title":"A","storeLinks":{}}`, map[string]string{}},
		{"valid", `{"providerId":"1","title":"A","storeLinks":{"steam":"https://store.steampowered.com/app/1"}}`,
			map[string]string{"steam": "https://store.steampowered.com/app/1"}},
		{"invalid dropped", `{"providerId":"1","title":"A","storeLinks":{"steam":"http://store.steampowered.com/app/1","gog":"https://evil.example/g","epic":"https://store.epicgames.com/p/a","itch":"https://gog.com/x"}}`,
			map[string]string{"epic": "https://store.epicgames.com/p/a"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var payload gameResponse
			if err := json.Unmarshal([]byte(tc.body), &payload); err != nil {
				t.Fatal(err)
			}
			meta, err := gameMetadata(payload)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(meta.StoreLinks, tc.want) {
				t.Fatalf("store links = %#v, want %#v", meta.StoreLinks, tc.want)
			}
		})
	}
}

func TestGetCarriesDetailsPending(t *testing.T) {
	for body, want := range map[string]bool{
		`{"providerId":"1","title":"Игра","detailsPending":true}`: true,
		`{"providerId":"1","title":"Игра"}`:                       false,
	} {
		client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, http.StatusOK, body)
		}), nil)
		meta, err := client.Get(context.Background(), "1")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if meta.DetailsPending != want {
			t.Fatalf("%s: DetailsPending = %v, want %v", body, meta.DetailsPending, want)
		}
	}
}

func TestUnauthorizedReportsOnlyTheSessionUsedForMetadata(t *testing.T) {
	var switched atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switched.Store(true)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	var rejected []string
	c, err := New(srv.URL, account.SessionAccess{
		Token: func() (string, error) {
			if switched.Load() {
				return "new", nil
			}
			return "sent", nil
		},
		Rejected: func(token string) { rejected = append(rejected, token) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(t.Context(), "1"); !errors.Is(err, account.ErrUnauthorized) {
		t.Fatalf("get = %v", err)
	}
	if !slices.Equal(rejected, []string{"sent"}) {
		t.Fatal("401 did not identify the original session")
	}
}
