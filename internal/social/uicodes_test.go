package social

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"typhon/internal/account"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// accountKnownCodes reads the codes the account error contract of the
// frontend accepts (KNOWN_CODES in services/account.ts): toAccountError turns
// any other message into an "outside the error contract" failure.
func accountKnownCodes(t *testing.T) map[string]bool {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "services", "account.ts"))
	if err != nil {
		t.Fatalf("read account.ts: %v", err)
	}
	block := regexp.MustCompile(`(?s)const KNOWN_CODES = new Set\(\[(.*?)\]\);`).FindSubmatch(body)
	if block == nil {
		t.Fatal("KNOWN_CODES not found in account.ts")
	}
	codes := map[string]bool{}
	for _, m := range regexp.MustCompile(`'([a-z0-9_]+)'`).FindAllSubmatch(block[1], -1) {
		codes[string(m[1])] = true
	}
	if len(codes) < 20 {
		t.Fatalf("read %d codes from KNOWN_CODES, want the whole table", len(codes))
	}
	return codes
}

type uiCall func(s *Service) error

// validCalls calls every exported method that can fail with arguments it
// accepts, so that what fails is the state of the service or the server.
var validCalls = map[string]uiCall{
	"Friends":          func(s *Service) error { _, err := s.Friends(); return err },
	"Refresh":          func(s *Service) error { return s.Refresh() },
	"SendRequest":      func(s *Service) error { _, err := s.SendRequest("alex"); return err },
	"Accept":           func(s *Service) error { return s.Accept("u1") },
	"Decline":          func(s *Service) error { return s.Decline("u1") },
	"Unfriend":         func(s *Service) error { return s.Unfriend("u1") },
	"Block":            func(s *Service) error { return s.Block("u1") },
	"Unblock":          func(s *Service) error { return s.Unblock("u1") },
	"Blocks":           func(s *Service) error { _, err := s.Blocks(); return err },
	"FriendCode":       func(s *Service) error { _, err := s.FriendCode(); return err },
	"RotateFriendCode": func(s *Service) error { _, err := s.RotateFriendCode(); return err },
	"Profile":          func(s *Service) error { _, err := s.Profile("alex"); return err },
	"ProfileByCode":    func(s *Service) error { _, err := s.ProfileByCode("ABCD"); return err },
	"UserGames":        func(s *Service) error { _, err := s.UserGames("alex", ""); return err },
	"UserCommon":       func(s *Service) error { _, err := s.UserCommon("alex", ""); return err },
	"Feed":             func(s *Service) error { _, err := s.Feed(""); return err },
	"React":            func(s *Service) error { return s.React("7", "fire") },
	"Unreact":          func(s *Service) error { return s.Unreact("7", "fire") },
	"SetNote":          func(s *Service) error { return s.SetNote("7", "gg") },
	"GameFriends":      func(s *Service) error { _, err := s.GameFriends("game-1"); return err },
}

// badInputCalls give each method that checks its arguments one it refuses.
var badInputCalls = map[string]uiCall{
	"SendRequest":   func(s *Service) error { _, err := s.SendRequest("  "); return err },
	"Accept":        func(s *Service) error { return s.Accept("") },
	"Decline":       func(s *Service) error { return s.Decline("") },
	"Unfriend":      func(s *Service) error { return s.Unfriend("") },
	"Block":         func(s *Service) error { return s.Block("") },
	"Unblock":       func(s *Service) error { return s.Unblock("") },
	"Profile":       func(s *Service) error { _, err := s.Profile("@"); return err },
	"ProfileByCode": func(s *Service) error { _, err := s.ProfileByCode(""); return err },
	"UserGames":     func(s *Service) error { _, err := s.UserGames("", ""); return err },
	"UserCommon":    func(s *Service) error { _, err := s.UserCommon("", ""); return err },
	"Feed":          func(s *Service) error { _, err := s.Feed("-1"); return err },
	"React":         func(s *Service) error { return s.React("x", "fire") },
	"Unreact":       func(s *Service) error { return s.Unreact("7", "banana") },
	"SetNote":       func(s *Service) error { return s.SetNote("7", strings.Repeat("a", MaxNote+1)) },
	"GameFriends":   func(s *Service) error { _, err := s.GameFriends(""); return err },
}

// uiService is a service against handler with the given token, started
// unless started is false.
func uiService(t *testing.T, token func() (string, error), syncOn, started bool, handler http.HandlerFunc) *Service {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return uiServiceAt(t, srv.URL, token, syncOn, started)
}

func uiServiceAt(t *testing.T, baseURL string, token func() (string, error), syncOn, started bool) *Service {
	t.Helper()
	svc, err := NewService(baseURL, account.SessionAccess{Token: token}, &fakeSettings{on: syncOn}, func(string) string { return "1942" })
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	svc.emitFn = func(string, any) {}
	if started {
		if err := svc.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
			t.Fatalf("ServiceStartup: %v", err)
		}
		t.Cleanup(func() {
			if err := svc.ServiceShutdown(); err != nil {
				t.Errorf("ServiceShutdown: %v", err)
			}
		})
	}
	return svc
}

func status(t *testing.T, code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}
}

func assertCode(t *testing.T, name string, err error, want string, known map[string]bool) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error, want %q", name, want)
		return
	}
	if got := err.Error(); got != want {
		t.Errorf("%s: error %q, want the code %q", name, got, want)
	}
	if !known[want] {
		t.Errorf("%s: the code %q is not in the frontend's KNOWN_CODES", name, want)
	}
}

// Every exported method that can fail is in the tables above: a new one
// without a case would reach the UI unchecked.
func TestEveryFailingMethodIsCoveredByTheErrorContract(t *testing.T) {
	errType := reflect.TypeFor[error]()
	lifecycle := map[string]bool{"ServiceStartup": true, "ServiceShutdown": true}
	typ := reflect.TypeFor[*Service]()
	for i := range typ.NumMethod() {
		m := typ.Method(i)
		n := m.Type.NumOut()
		if lifecycle[m.Name] || n == 0 || m.Type.Out(n-1) != errType {
			continue
		}
		if _, ok := validCalls[m.Name]; !ok {
			t.Errorf("%s returns an error but has no case in validCalls", m.Name)
		}
	}
}

// A guest has no session token: every call says "unauthenticated", the
// account contract's own word, instead of the package's sentence.
func TestGuestCallsAnswerUnauthenticated(t *testing.T) {
	known := accountKnownCodes(t)
	svc := uiService(t, staticToken(""), true, true, status(t, http.StatusOK, `{}`))
	for name, call := range validCalls {
		assertCode(t, name, call(svc), account.CodeUnauthenticated, known)
	}
}

func TestServiceErrorsCarryAccountCodes(t *testing.T) {
	known := accountKnownCodes(t)

	t.Run("server error", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), true, true, status(t, http.StatusInternalServerError, `{"error":{"code":"internal"}}`))
		for name, call := range validCalls {
			assertCode(t, name, call(svc), account.CodeServer, known)
		}
	})
	t.Run("server without the social routes", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), true, true, status(t, http.StatusNotFound, ""))
		for name, call := range validCalls {
			assertCode(t, name, call(svc), account.CodeServer, known)
		}
	})
	t.Run("unreadable reply", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), true, true, status(t, http.StatusOK, `not json`))
		assertCode(t, "Blocks", validCalls["Blocks"](svc), account.CodeServer, known)
	})
	t.Run("network", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		svc := uiServiceAt(t, url, staticToken("tok"), true, true)
		for name, call := range validCalls {
			assertCode(t, name, call(svc), account.CodeNetwork, known)
		}
	})
	t.Run("credential store", func(t *testing.T) {
		vault := func() (string, error) { return "", &account.Error{Code: account.CodeVaultError} }
		svc := uiService(t, vault, true, true, status(t, http.StatusOK, `{}`))
		for name, call := range validCalls {
			assertCode(t, name, call(svc), account.CodeVaultError, known)
		}
	})
	t.Run("sync disabled", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), false, true, status(t, http.StatusOK, `{}`))
		for name, call := range validCalls {
			if name == "Friends" {
				continue // an empty page, by design
			}
			assertCode(t, name, call(svc), "sync_disabled", known)
		}
	})
	t.Run("not started", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), true, false, status(t, http.StatusOK, `{}`))
		for name, call := range validCalls {
			assertCode(t, name, call(svc), account.CodeInternal, known)
		}
	})
	t.Run("bad input", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), true, true, status(t, http.StatusOK, `{}`))
		for name, call := range badInputCalls {
			want := account.CodeBadRequest
			if name == "GameFriends" {
				want = "unknown_game"
			}
			assertCode(t, name, call(svc), want, known)
		}
	})
	t.Run("server's own code", func(t *testing.T) {
		svc := uiService(t, staticToken("tok"), true, true, status(t, http.StatusConflict, `{"error":{"code":"already_friends"}}`))
		assertCode(t, "SendRequest", validCalls["SendRequest"](svc), "already_friends", known)
	})
}
