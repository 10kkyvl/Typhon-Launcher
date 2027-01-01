package account

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"typhon/internal/dialogtext"
	"typhon/internal/handoffgate"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const requestTimeout = 30 * time.Second

const (
	StatusAuthenticated   = "authenticated"
	StatusUnauthenticated = "unauthenticated"
	StatusUnavailable     = "unavailable"
	StatusGuest           = "guest"
	StatusOffline         = "offline"
)

var errNotStarted = errors.New("account service is not started")

var errNoApplication = errors.New("application is not running")

type State struct {
	Status string      `json:"status"`
	User   CurrentUser `json:"user"`
	Reason string      `json:"reason"`
}

type Service struct {
	client      *Client
	store       CredentialStore
	statePath   string
	profilePath string

	mu           sync.Mutex
	stateErr     error
	guest        bool
	profile      cachedProfile
	profileEpoch profileRevision
	syncToken    string
	syncUserID   string
	ctx          context.Context
	cancel       context.CancelFunc

	useProfile         func(string, func() error) error
	profileMu          sync.Mutex
	nextProfileRequest uint64
	onSessionRejected  func()

	wg               sync.WaitGroup
	accepted         func() string
	termsConfirmedID string
	termsRun         *termsRun
	termsTimer       func(time.Duration) (<-chan time.Time, func())

	language func() string
	openURL  func(string) error
}

func NewService() (*Service, error) {
	store, err := NewCredentialStore()
	if err != nil {
		return nil, err
	}
	path, err := statePath()
	if err != nil {
		return nil, err
	}
	return newService(store, BaseURL(), path)
}

func newService(store CredentialStore, baseURL, path string) (*Service, error) {
	if path == "" {
		return nil, errors.New("account state path is empty")
	}
	profPath := profilePathFrom(path)
	if profPath == "" {
		return nil, errors.New("account profile cache path is empty")
	}

	s := &Service{store: store, statePath: path, profilePath: profPath, openURL: openSystemBrowser, termsTimer: newTermsTimer}
	if handoffgate.Armed() {
		s.stateErr = errNotStarted
	} else if err := s.loadAccount(); err != nil {
		return nil, err
	}
	client, err := NewClient(baseURL, SessionAccess{Token: s.token, Rejected: s.rejectSession})
	if err != nil {
		return nil, err
	}
	s.client = client
	return s, nil
}

// ReloadBeforeGateOpens loads both files after the old launcher exits,
// before other services can associate a token with an offline profile.
//
//wails:ignore
func (s *Service) ReloadBeforeGateOpens(_ context.Context) error {
	if !errors.Is(s.stateError(), errNotStarted) {
		return nil
	}
	return s.loadAccount()
}

func (s *Service) loadAccount() error {
	loaded, err := loadState(s.statePath)
	var profile cachedProfile
	if err == nil {
		profile, err = loadProfile(s.profilePath)
		if err != nil {
			err = fmt.Errorf("load cached profile: %w", err)
		}
	}
	// During a handoff the initial files were only a preview. Activate the
	// final library before making the session available to sync workers.
	if err == nil && s.useProfile != nil {
		owner := profile.User.ID
		if loaded.Guest {
			owner = ""
		}
		err = s.withLocalProfile(owner, func() error { return nil })
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stateErr = err
	if err == nil {
		s.guest, s.profile = loaded.Guest, profile
	}
	return err
}

func (s *Service) stateError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateErr
}

func (s *Service) token() (string, error) {
	cred, err := s.store.Load()
	if err != nil {
		return "", err
	}
	return cred.Token, nil
}

//wails:ignore
func (s *Service) SessionToken() (string, error) {
	if err := s.stateError(); err != nil {
		return "", err
	}
	token, err := s.token()
	if errors.Is(err, ErrNoCredential) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return token, nil
}

// BetaToken returns the session token only for a signed-in tester. The flag is
// the one /me reported last: the backend still decides what a token may fetch.
//
//wails:ignore
func (s *Service) BetaToken() (string, bool, error) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if !s.currentProfile().User.Tester {
		return "", false, nil
	}
	token, err := s.SessionToken()
	if err != nil {
		return "", false, err
	}
	return token, token != "", nil
}

func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "account", func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.stateErr != nil {
			return s.stateErr
		}
		s.ctx, s.cancel = context.WithCancel(ctx)
		return nil
	})
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("account") {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	if cancel != nil {
		// Under the lock so that startTermsSync, which registers in wg under the same
		// lock after checking ctx, cannot Add concurrently with the Wait below.
		cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

func (s *Service) requestContext() (context.Context, context.CancelFunc, error) {
	s.mu.Lock()
	base := s.ctx
	s.mu.Unlock()
	if base == nil {
		return nil, nil, errNotStarted
	}
	ctx, cancel := context.WithTimeout(base, requestTimeout)
	return ctx, cancel, nil
}

func (s *Service) Bootstrap() (State, error) {
	cred, epoch, err := s.sessionSnapshot()
	if errors.Is(err, ErrNoCredential) {
		return s.signedOutState(), nil
	}
	if err != nil {
		return State{}, fmt.Errorf("load stored credential: %w", err)
	}
	if cred.Token == "" {
		return s.signedOutState(), nil
	}

	ctx, cancel, err := s.requestContext()
	if err != nil {
		return State{}, err
	}
	defer cancel()

	client := *s.client
	client.token = func() (string, error) { return cred.Token, nil }
	// Bootstrap reports a failed credential deletion to its caller.
	client.rejected = nil
	user, err := client.Me(ctx)
	if err == nil {
		if err := s.activateSession(cred.Token, user.ID, epoch); err != nil {
			return State{}, err
		}
		user, rememberErr := s.profileResult(ctx, user, epoch)
		if rememberErr != nil {
			return State{}, rememberErr
		}
		s.syncTermsOf(cred.Token, user)
		return State{Status: StatusAuthenticated, User: user}, nil
	}

	var apiErr *Error
	if !errors.As(err, &apiErr) {
		return State{}, err
	}

	if apiErr.Code == CodeUnauthenticated && apiErr.Status == http.StatusUnauthorized {
		if err := s.discardRejected(cred.Token, &epoch.session); err != nil {
			return State{}, err
		}
		return s.signedOutState(), nil
	}

	if isOfflineError(apiErr) {
		if state, ok := s.offlineState(apiErr.Code); ok {
			return state, nil
		}
	}

	return State{Status: StatusUnavailable, Reason: apiErr.Code}, nil
}

func isOfflineError(apiErr *Error) bool {
	if apiErr.Code == CodeNetwork {
		return true
	}
	return apiErr.Code == CodeServer && (apiErr.Status == 0 || apiErr.Status >= 500)
}

func (s *Service) offlineState(reason string) (State, bool) {
	profile := s.currentProfile()
	if profile.User.ID == "" {
		return State{}, false
	}
	user := profile.User
	if profile.Avatar.Data != "" {
		user.AvatarURL = fmt.Sprintf("data:%s;base64,%s", profile.Avatar.MIME, profile.Avatar.Data)
	} else {
		user.AvatarURL = ""
	}
	return State{Status: StatusOffline, User: user, Reason: reason}, true
}

func (s *Service) signedOutState() State {
	if s.isGuest() {
		return State{Status: StatusGuest}
	}
	return State{Status: StatusUnauthenticated}
}

//wails:ignore
func (s *Service) SetLanguage(language func() string) {
	s.mu.Lock()
	s.language = language
	s.mu.Unlock()
}

func (s *Service) uiLanguage() string {
	s.mu.Lock()
	language := s.language
	s.mu.Unlock()
	if language == nil {
		return ""
	}
	return language()
}

func openSystemBrowser(link string) error {
	app := application.Get()
	if app == nil {
		return errNoApplication
	}
	return app.Browser.OpenURL(link)
}

func (s *Service) OpenForgotPassword() error {
	if err := s.openURL(ForgotPasswordURL(s.uiLanguage())); err != nil {
		return fmt.Errorf("open password reset page: %w", err)
	}
	return nil
}

func (s *Service) OpenStatusPage() error {
	if err := s.openURL(StatusPageURL); err != nil {
		return fmt.Errorf("open status page: %w", err)
	}
	return nil
}

func (s *Service) OpenSupportSite() error {
	if err := s.openURL(SupportURL(s.uiLanguage())); err != nil {
		return fmt.Errorf("open support page: %w", err)
	}
	return nil
}

func (s *Service) Register(input RegisterInput) (CurrentUser, error) {
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CurrentUser{}, err
	}
	defer cancel()

	input.Lang = s.uiLanguage()
	input.TermsVersion = s.registerTermsVersion()

	session, err := s.client.Register(ctx, input)
	if err != nil {
		return CurrentUser{}, err
	}
	return s.adopt(ctx, session)
}

func (s *Service) Login(input LoginInput) (CurrentUser, error) {
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CurrentUser{}, err
	}
	defer cancel()

	session, err := s.client.Login(ctx, input)
	if err != nil {
		return CurrentUser{}, err
	}
	return s.adopt(ctx, session)
}

func (s *Service) adopt(ctx context.Context, session Session) (CurrentUser, error) {
	epoch, saveErr := s.saveSession(session)
	if saveErr == nil {
		user, err := s.profileResult(ctx, session.User, epoch)
		if err != nil {
			// The credential is already stored, so the session is real: a cache failure only
			// costs offline mode on the next launch and must not read as a failed sign-in.
			slog.Warn("cache profile after sign-in", "error", err)
			user = session.User
		}
		//nolint:contextcheck // инвариант 19: синхронизация живёт дольше запроса входа, поэтому привязана к ctx сервиса и учтена в wg, а не к ctx вызова
		s.syncTermsOf(session.Token, session.User)
		return user, nil
	}

	slog.Error("store session credential", "error", saveErr)
	//nolint:contextcheck // инвариант 19: отзыв обязан дойти до сервера и тогда, когда ctx входа уже отменён — иначе на бэкенде останется живая сессия, токен которой мы только что не смогли сохранить; requestContext строит контекст от s.ctx со своим таймаутом
	if err := s.revoke(session.Token); err != nil {
		slog.Error("revoke session after failed credential write", "error", err)
	}
	return CurrentUser{}, fmt.Errorf("store session credential: %w", saveErr)
}

func (s *Service) revoke(token string) error {
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return err
	}
	defer cancel()
	return s.client.Logout(ctx, token)
}

func (s *Service) Logout() error {
	cred, epoch, err := s.sessionSnapshot()
	if err != nil && !errors.Is(err, ErrNoCredential) {
		return fmt.Errorf("load stored credential: %w", err)
	}

	var revokeErr error
	if cred.Token != "" {
		revokeErr = s.revoke(cred.Token)
		var apiErr *Error
		if errors.As(revokeErr, &apiErr) && apiErr.Code == CodeUnauthenticated {
			revokeErr = nil
		}
	}

	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if epoch.session != s.profileEpoch.session {
		return revokeErr
	}
	guestErr := s.setGuest(false)
	deleteErr := s.store.Delete()
	if deleteErr != nil {
		deleteErr = fmt.Errorf("delete stored credential: %w", deleteErr)
	}

	forgetErr := s.forgetProfileLocked()
	if forgetErr != nil {
		forgetErr = fmt.Errorf("delete cached profile: %w", forgetErr)
	}

	return errors.Join(revokeErr, guestErr, deleteErr, forgetErr)
}

func (s *Service) DeleteAccount(password string) error {
	if password == "" {
		return &Error{Code: CodeBadRequest, Field: "password"}
	}
	cred, epoch, err := s.sessionSnapshot()
	if errors.Is(err, ErrNoCredential) || (err == nil && cred.Token == "") {
		return &Error{Code: CodeUnauthenticated, Status: http.StatusUnauthorized}
	}
	if err != nil {
		return fmt.Errorf("load stored credential: %w", err)
	}

	ctx, cancel, err := s.requestContext()
	if err != nil {
		return err
	}
	defer cancel()

	client := *s.client
	client.token = func() (string, error) { return cred.Token, nil }
	if err := client.DeleteAccount(ctx, password); err != nil {
		return err
	}

	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if epoch.session != s.profileEpoch.session {
		return nil
	}
	// The account is gone on the server: every step below runs even if an earlier one fails.
	guestErr := s.setGuest(false)
	deleteErr := s.store.Delete()
	if deleteErr != nil {
		deleteErr = fmt.Errorf("delete stored credential: %w", deleteErr)
	}
	forgetErr := s.forgetProfileLocked()
	if forgetErr != nil {
		forgetErr = fmt.Errorf("delete cached profile: %w", forgetErr)
	}
	return errors.Join(guestErr, deleteErr, forgetErr)
}

func (s *Service) GetCurrentUser() (CurrentUser, error) {
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CurrentUser{}, err
	}
	defer cancel()
	return s.client.Me(ctx)
}

//wails:ignore
func (s *Service) CurrentProfileSettings() ProfileSettings {
	profile := s.currentProfile()
	if profile.User.ID == "" {
		return DefaultProfileSettings()
	}
	settings := profile.User.Profile
	settings.Showcase = slices.Clone(settings.Showcase)
	settings.FeedHidden = slices.Clone(settings.FeedHidden)
	return settings
}

func (s *Service) UpdateProfile(patch Patch) (CurrentUser, error) {
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CurrentUser{}, err
	}
	defer cancel()
	client, epoch := s.profileClient()
	user, err := client.UpdateProfile(ctx, patch)
	if err != nil {
		return CurrentUser{}, err
	}
	return s.profileResult(ctx, user, epoch)
}

func (s *Service) PickAvatar(language string) (AvatarImage, error) {
	labels := dialogtext.For(language)
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(labels.AvatarTitle).
		SetMessage(labels.AvatarTitle).
		CanChooseFiles(true).
		AddFilter(labels.AvatarImages, "*.png;*.jpg;*.jpeg;*.webp;*.gif").
		AddFilter(labels.AllFiles, "*.*")
	path, err := dialogtext.Selection(dialog.PromptForSingleSelection())
	if err != nil {
		slog.Warn("select avatar file", "error", err)
		return AvatarImage{}, err
	}
	if path == "" {
		return AvatarImage{}, nil
	}
	return readAvatarImage(path)
}

func (s *Service) UploadAvatar(encoded string, crop AvatarCrop) (CurrentUser, error) {
	data, err := decodeAvatar(encoded)
	if err != nil {
		return CurrentUser{}, err
	}

	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CurrentUser{}, err
	}
	defer cancel()
	client, epoch := s.profileClient()
	user, err := client.UploadAvatar(ctx, data, crop)
	if err != nil {
		return CurrentUser{}, err
	}
	return s.profileResult(ctx, user, epoch)
}

func (s *Service) PickCover(language string) (AvatarImage, error) {
	labels := dialogtext.For(language)
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(labels.CoverTitle).
		SetMessage(labels.CoverTitle).
		CanChooseFiles(true).
		AddFilter(labels.CoverImages, "*.png;*.jpg;*.jpeg;*.webp").
		AddFilter(labels.AllFiles, "*.*")
	path, err := dialogtext.Selection(dialog.PromptForSingleSelection())
	if err != nil {
		return AvatarImage{}, err
	}
	if path == "" {
		return AvatarImage{}, nil
	}
	return readCoverImage(path)
}

func (s *Service) UploadCover(encoded string) (CoverUpload, error) {
	data, err := decodeCover(encoded)
	if err != nil {
		return CoverUpload{}, err
	}
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CoverUpload{}, err
	}
	defer cancel()
	return s.client.UploadCover(ctx, data)
}

func (s *Service) RemoveAvatar() (CurrentUser, error) {
	ctx, cancel, err := s.requestContext()
	if err != nil {
		return CurrentUser{}, err
	}
	defer cancel()
	client, epoch := s.profileClient()
	user, err := client.RemoveAvatar(ctx)
	if err != nil {
		return CurrentUser{}, err
	}
	return s.profileResult(ctx, user, epoch)
}
