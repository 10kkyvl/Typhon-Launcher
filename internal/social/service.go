package social

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"typhon/internal/account"
	"typhon/internal/handoffgate"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventFriends  = "social:friends"
	EventRequests = "social:requests"

	defaultPollInterval = 60 * time.Second
	feedPageSize        = 30
	MaxNote             = 1000
)

var (
	ErrNotRunning   = errors.New("social: service is not running")
	ErrSyncDisabled = errors.New("sync_disabled")
	ErrBadEmoji     = errors.New("reaction_invalid")
	ErrNoteTooLong  = errors.New("note_too_long")

	errEmptyUserID   = errors.New("social: user id is empty")
	errEmptyQuery    = errors.New("social: query is empty")
	errEmptyUsername = errors.New("social: username is empty")
	errEmptyCode     = errors.New("social: friend code is empty")
	errUnknownGame   = errors.New("unknown_game")
	errBadCursor     = errors.New("social: cursor is invalid")
	errBadEventID    = errors.New("social: event id is invalid")
)

// uiError carries an account-contract code to the UI (services/account.ts
// accepts the message as the code) and keeps the cause for errors.Is.
type uiError struct {
	code string
	err  error
}

func (e *uiError) Error() string { return e.code }

func (e *uiError) Unwrap() error { return e.err }

// toUI gives an error of an exported method the account contract's code. A
// server's own code (APIError) and the sentinels named by a code keep it.
func toUI(err error) error {
	var api *APIError
	var acc *account.Error
	var network *NetworkError
	var server *ServerError
	code := account.CodeInternal
	switch {
	case err == nil:
		return nil
	case errors.As(err, &api):
		code = api.Code
	case errors.Is(err, ErrSyncDisabled):
		code = ErrSyncDisabled.Error()
	case errors.Is(err, errUnknownGame):
		code = errUnknownGame.Error()
	case errors.Is(err, ErrUnauthorized):
		code = account.CodeUnauthenticated
	case errors.As(err, &acc) && acc.Code != "":
		code = acc.Code
	case errors.As(err, &network):
		code = account.CodeNetwork
	case errors.As(err, &server), errors.Is(err, ErrUnsupported), errors.Is(err, errBadResponse):
		code = account.CodeServer
	case errors.Is(err, errEmptyUserID), errors.Is(err, errEmptyQuery), errors.Is(err, errEmptyUsername),
		errors.Is(err, errEmptyCode), errors.Is(err, errBadCursor), errors.Is(err, errBadEventID),
		errors.Is(err, ErrBadEmoji), errors.Is(err, ErrNoteTooLong):
		code = account.CodeBadRequest
	}
	return &uiError{code: code, err: err}
}

var igdbIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

var reactionPack = map[string]struct{}{
	"fire":   {},
	"salute": {},
	"heart":  {},
	"clap":   {},
	"skull":  {},
	"party":  {},
	"eyes":   {},
	"joy":    {},
}

func validEmoji(emoji string) bool {
	_, ok := reactionPack[emoji]
	return ok
}

func emit(name string, data any) {
	if a := application.Get(); a != nil {
		a.Event.Emit(name, data)
	}
}

func realTicker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}

type SettingsPort interface {
	AccountSync() bool
	Subscribe(fn func(accountSync bool)) func()
}

type Service struct {
	client        *client
	settings      SettingsPort
	resolveIGDBID func(canonicalGameID string) string

	interval  time.Duration
	newTicker func(time.Duration) (<-chan time.Time, func())
	emitFn    func(name string, data any)
	polled    chan struct{}

	mu           sync.Mutex
	page         FriendsPage
	loaded       bool
	incoming     int
	paused       bool
	kicks        uint64
	healthy      bool
	healthyKnown bool
	syncOn       bool
	unsubscribe  func()
	ctx          context.Context
	cancel       context.CancelFunc

	wg   sync.WaitGroup
	kick chan struct{}
}

func NewService(baseURL string, token func() (string, error), settingsPort SettingsPort, resolveIGDBID func(canonicalGameID string) string) (*Service, error) {
	if resolveIGDBID == nil {
		return nil, errors.New("social: resolveIGDBID callback is nil")
	}
	if settingsPort == nil {
		return nil, errors.New("social: settings port is nil")
	}
	cl, err := newClient(baseURL, token)
	if err != nil {
		return nil, err
	}
	return &Service{
		client:        cl,
		settings:      settingsPort,
		resolveIGDBID: resolveIGDBID,
		interval:      defaultPollInterval,
		newTicker:     realTicker,
		emitFn:        emit,
		kick:          make(chan struct{}, 1),
	}, nil
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "social", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.ctx = runCtx
	s.cancel = cancel
	s.syncOn = s.settings.AccountSync()
	s.mu.Unlock()

	unsubscribe := s.settings.Subscribe(s.onAccountSync)
	s.mu.Lock()
	s.unsubscribe = unsubscribe
	s.mu.Unlock()

	s.wg.Add(1)
	go s.loop(runCtx)
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("social") {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	unsubscribe := s.unsubscribe
	s.unsubscribe = nil
	s.mu.Unlock()
	if unsubscribe != nil {
		unsubscribe()
	}
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	return nil
}

func (s *Service) onAccountSync(accountSync bool) {
	s.mu.Lock()
	was := s.syncOn
	s.syncOn = accountSync
	s.mu.Unlock()
	if accountSync && !was {
		s.Kick()
	}
}

func (s *Service) enabled() bool {
	return s.settings.AccountSync()
}

func (s *Service) loop(ctx context.Context) {
	defer s.wg.Done()

	ticks, stop := s.newTicker(s.interval)
	defer stop()

	s.poll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			s.poll(ctx)
		case <-s.kick:
			s.poll(ctx)
		}
	}
}

func (s *Service) poll(ctx context.Context) {
	if s.enabled() && !s.isPaused() {
		s.health(s.refresh(ctx))
	}
	if s.polled == nil {
		return
	}
	select {
	case s.polled <- struct{}{}:
	case <-ctx.Done():
	}
}

func (s *Service) refresh(ctx context.Context) error {
	s.mu.Lock()
	started := s.kicks
	s.mu.Unlock()
	page, err := s.client.friendsPage(ctx)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrUnsupported) {
			s.mu.Lock()
			if s.kicks == started {
				s.paused = true
			}
			s.mu.Unlock()
		}
		return err
	}

	s.mu.Lock()
	if s.kicks != started {
		s.mu.Unlock()
		return nil
	}
	s.page = page
	s.loaded = true
	s.paused = false
	changed := len(page.Incoming) != s.incoming
	s.incoming = len(page.Incoming)
	s.mu.Unlock()

	s.emitFn(EventFriends, page)
	if changed {
		s.emitFn(EventRequests, RequestsSignal{Incoming: len(page.Incoming)})
	}
	return nil
}

func (s *Service) health(err error) {
	s.mu.Lock()
	wasHealthy := s.healthy
	known := s.healthyKnown
	nowHealthy := err == nil
	s.healthy = nowHealthy
	s.healthyKnown = true
	s.mu.Unlock()

	switch {
	case !known:
		if !nowHealthy {
			logRefreshFailure(err)
		}
	case nowHealthy && !wasHealthy:
		slog.Info("social refresh recovered")
	case !nowHealthy && wasHealthy:
		logRefreshFailure(err)
	case !nowHealthy:
		slog.Debug("social refresh failed", "error", err)
	}
}

func logRefreshFailure(err error) {
	if errors.Is(err, ErrUnsupported) {
		slog.Warn("social not supported by this server")
		return
	}
	slog.Warn("social refresh failing", "error", err)
}

func (s *Service) isPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

func (s *Service) poke() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) runContext() (context.Context, error) {
	if !s.enabled() {
		return nil, ErrSyncDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil {
		return nil, ErrNotRunning
	}
	return s.ctx, nil
}

func (s *Service) Kick() {
	s.mu.Lock()
	s.paused = false
	s.kicks++
	s.page = FriendsPage{}
	s.loaded = false
	s.incoming = 0
	s.mu.Unlock()
	s.poke()
}

func (s *Service) Friends() (FriendsPage, error) {
	if !s.enabled() {
		return FriendsPage{}, nil
	}
	ctx, err := s.runContext()
	if err != nil {
		return FriendsPage{}, toUI(err)
	}

	s.mu.Lock()
	loaded := s.loaded
	page := s.page
	s.mu.Unlock()
	if loaded {
		return page, nil
	}

	if err := s.refresh(ctx); err != nil {
		return FriendsPage{}, toUI(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.page, nil
}

func (s *Service) Refresh() error {
	ctx, err := s.runContext()
	if err != nil {
		return toUI(err)
	}
	return toUI(s.refresh(ctx))
}

func (s *Service) SendRequest(query string) (SendResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return SendResult{}, toUI(errEmptyQuery)
	}
	ctx, err := s.runContext()
	if err != nil {
		return SendResult{}, toUI(err)
	}
	result, err := s.client.sendRequest(ctx, trimmed)
	if err != nil {
		return SendResult{}, toUI(err)
	}
	s.poke()
	return result, nil
}

func (s *Service) Accept(userID string) error {
	return s.mutate(userID, s.client.accept)
}

func (s *Service) Decline(userID string) error {
	return s.mutate(userID, s.client.decline)
}

func (s *Service) Unfriend(userID string) error {
	return s.mutate(userID, s.client.unfriend)
}

func (s *Service) Block(userID string) error {
	return s.mutate(userID, s.client.block)
}

func (s *Service) Unblock(userID string) error {
	return s.mutate(userID, s.client.unblock)
}

func (s *Service) mutate(userID string, call func(context.Context, string) error) error {
	trimmed := strings.TrimSpace(userID)
	if trimmed == "" {
		return toUI(errEmptyUserID)
	}
	ctx, err := s.runContext()
	if err != nil {
		return toUI(err)
	}
	if err := call(ctx, trimmed); err != nil {
		return toUI(err)
	}
	s.poke()
	return nil
}

func (s *Service) Blocks() ([]UserCard, error) {
	ctx, err := s.runContext()
	if err != nil {
		return nil, toUI(err)
	}
	v, err := s.client.blocks(ctx)
	return v, toUI(err)
}

func (s *Service) FriendCode() (string, error) {
	ctx, err := s.runContext()
	if err != nil {
		return "", toUI(err)
	}
	v, err := s.client.friendCode(ctx)
	return v, toUI(err)
}

func (s *Service) RotateFriendCode() (string, error) {
	ctx, err := s.runContext()
	if err != nil {
		return "", toUI(err)
	}
	v, err := s.client.rotateFriendCode(ctx)
	return v, toUI(err)
}

func (s *Service) Profile(username string) (PublicProfile, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if trimmed == "" {
		return PublicProfile{}, toUI(errEmptyUsername)
	}
	ctx, err := s.runContext()
	if err != nil {
		return PublicProfile{}, toUI(err)
	}
	v, err := s.client.profile(ctx, trimmed)
	return v, toUI(err)
}

func (s *Service) ProfileByCode(code string) (PublicProfile, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return PublicProfile{}, toUI(errEmptyCode)
	}
	ctx, err := s.runContext()
	if err != nil {
		return PublicProfile{}, toUI(err)
	}
	v, err := s.client.profileByCode(ctx, trimmed)
	return v, toUI(err)
}

func (s *Service) UserGames(username, cursor string) (GamesPage, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if trimmed == "" {
		return GamesPage{}, toUI(errEmptyUsername)
	}
	ctx, err := s.runContext()
	if err != nil {
		return GamesPage{}, toUI(err)
	}
	v, err := s.client.userGames(ctx, trimmed, strings.TrimSpace(cursor))
	return v, toUI(err)
}

func (s *Service) UserCommon(username, cursor string) (CommonPage, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if trimmed == "" {
		return CommonPage{}, toUI(errEmptyUsername)
	}
	ctx, err := s.runContext()
	if err != nil {
		return CommonPage{}, toUI(err)
	}
	v, err := s.client.userCommon(ctx, trimmed, strings.TrimSpace(cursor))
	return v, toUI(err)
}

func (s *Service) Feed(cursor string) (FeedPage, error) {
	trimmed := strings.TrimSpace(cursor)
	var cur int64
	if trimmed != "" {
		parsed, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil || parsed < 0 {
			return FeedPage{}, toUI(errBadCursor)
		}
		cur = parsed
	}
	ctx, err := s.runContext()
	if err != nil {
		return FeedPage{}, toUI(err)
	}
	v, err := s.client.feed(ctx, cur, feedPageSize)
	return v, toUI(err)
}

func (s *Service) React(id, emoji string) error {
	return s.reaction(id, emoji, s.client.react)
}

func (s *Service) Unreact(id, emoji string) error {
	return s.reaction(id, emoji, s.client.unreact)
}

func (s *Service) reaction(id, emoji string, call func(context.Context, int64, string) error) error {
	eventID, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil {
		return toUI(errBadEventID)
	}
	if !validEmoji(emoji) {
		return toUI(ErrBadEmoji)
	}
	ctx, err := s.runContext()
	if err != nil {
		return toUI(err)
	}
	return toUI(call(ctx, eventID, emoji))
}

func (s *Service) SetNote(id string, note string) error {
	eventID, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil {
		return toUI(errBadEventID)
	}
	trimmed := strings.TrimSpace(note)
	if utf8.RuneCountInString(trimmed) > MaxNote {
		return toUI(ErrNoteTooLong)
	}
	ctx, err := s.runContext()
	if err != nil {
		return toUI(err)
	}
	return toUI(s.client.setNote(ctx, eventID, trimmed))
}

func (s *Service) GameFriends(canonicalGameID string) (GameFriends, error) {
	if strings.TrimSpace(canonicalGameID) == "" {
		return GameFriends{}, toUI(errUnknownGame)
	}
	ctx, err := s.runContext()
	if err != nil {
		return GameFriends{}, toUI(err)
	}
	igdbID := s.resolveIGDBID(canonicalGameID)
	if !igdbIDPattern.MatchString(igdbID) {
		return GameFriends{}, toUI(errUnknownGame)
	}
	v, err := s.client.gameFriends(ctx, igdbID)
	return v, toUI(err)
}
