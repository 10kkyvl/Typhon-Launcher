package heartbeat

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"runtime"
	"sync"
	"time"

	"typhon/internal/account"
	"typhon/internal/app"
	"typhon/internal/clientid"
	"typhon/internal/handoffgate"
	"typhon/internal/library"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	stateIdle             = "idle"
	statePlaying          = "playing"
	defaultInterval       = 30 * time.Second
	defaultDisconnectWait = 2 * time.Second
)

var gameIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

func validGameID(id string) bool {
	return gameIDPattern.MatchString(id)
}

type runningGame struct {
	gameID string
	seq    int64
	hidden bool
}

type Policy struct {
	Enabled    bool
	Identified bool
}

type Service struct {
	identity      clientid.Identity
	resolveGameID func(catalogGameID string) string
	client        *client

	interval time.Duration

	mu      sync.Mutex
	policy  Policy
	running map[string]runningGame
	seq     int64

	healthy      bool
	healthyKnown bool

	backoff account.PollBackoff

	cancel context.CancelFunc
	wg     sync.WaitGroup
	kick   chan struct{}
}

func NewService(id clientid.Identity, resolveGameID func(catalogGameID string) string) (*Service, error) {
	if id.InstallationID == "" || id.SessionID == "" {
		return nil, errors.New("client identity is empty")
	}
	if resolveGameID == nil {
		return nil, errors.New("resolveGameID callback is nil")
	}
	cl, err := newClient(account.BaseURL())
	if err != nil {
		return nil, err
	}
	return &Service{
		identity:      id,
		resolveGameID: resolveGameID,
		client:        cl,
		interval:      defaultInterval,
		running:       map[string]runningGame{},
		kick:          make(chan struct{}, 1),
	}, nil
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "heartbeat", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(1)
	go s.loop(runCtx)
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("heartbeat") {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()

	s.mu.Lock()
	policy := s.policy
	s.mu.Unlock()
	if !policy.Enabled {
		return nil
	}

	// ctx сервиса уже отменён; disconnect — best-effort с собственным
	// коротким таймаутом, чтобы не блокировать остановку приложения.
	dctx, dcancel := context.WithTimeout(context.Background(), defaultDisconnectWait) //nolint:forbidigo // инвариант 20: сервисный ctx уже отменён, disconnect — best-effort хвост завершения
	defer dcancel()
	payload := disconnectPayload{SessionID: s.identity.SessionID}
	if policy.Identified {
		payload.InstallationID = s.identity.InstallationID
	}
	if err := s.client.disconnect(dctx, payload); err != nil {
		slog.Debug("presence disconnect", "error", err)
	}
	return nil
}

//wails:ignore
func (s *Service) SessionStarted(game library.Game) {
	s.updateSession(game, true)
}

//wails:ignore
func (s *Service) SessionChanged(game library.Game, _ time.Time) {
	s.updateSession(game, false)
}

func (s *Service) updateSession(game library.Game, start bool) {
	hidden := game.Hidden || game.HidePresence
	var resolved string
	if !hidden {
		if id := s.resolveGameID(game.CanonicalGameID); validGameID(id) {
			resolved = id
		}
	}

	s.mu.Lock()
	g, running := s.running[game.ID]
	if start {
		// Retain launch order even when a game starts hidden and becomes visible later.
		s.seq++
		g.seq = s.seq
	} else if !running {
		s.mu.Unlock()
		return
	}
	changed := g.hidden != hidden || g.gameID != resolved
	g.hidden, g.gameID = hidden, resolved
	s.running[game.ID] = g
	s.mu.Unlock()
	if (start && !hidden) || (running && changed) {
		account.WakePoll(s.kick)
	}
}

//wails:ignore
func (s *Service) SessionStopped(gameID string) {
	s.mu.Lock()
	delete(s.running, gameID)
	s.mu.Unlock()
	account.WakePoll(s.kick)
}

//wails:ignore
func (s *Service) SetPolicy(p Policy) {
	s.mu.Lock()
	changed := s.policy != p
	s.policy = p
	started := s.cancel != nil
	s.mu.Unlock()
	// До старта цикл сам отправит первый heartbeat; kick увёл бы за ним лишний дубль.
	if changed && p.Enabled && started {
		account.WakePoll(s.kick)
	}
}

func (s *Service) loop(ctx context.Context) {
	defer s.wg.Done()
	loop := account.PollLoop{Interval: s.interval, Kick: s.kick, Immediate: true}
	loop.Run(ctx, s.send)
}

func (s *Service) snapshot() (policy Policy, state string, gameID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.backoff.Ready(time.Now()) {
		return Policy{}, stateIdle, ""
	}
	var latest runningGame
	for _, g := range s.running {
		if !g.hidden && g.seq > latest.seq {
			latest = g
		}
	}
	if latest.seq == 0 {
		return s.policy, stateIdle, ""
	}
	return s.policy, statePlaying, latest.gameID
}

func (s *Service) send(ctx context.Context) {
	policy, state, gameID := s.snapshot()
	if !policy.Enabled {
		return
	}
	payload := heartbeatPayload{
		SessionID:  s.identity.SessionID,
		State:      state,
		AppVersion: app.Version,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
	}
	if policy.Identified {
		payload.InstallationID = s.identity.InstallationID
		if gameID != "" {
			payload.GameID = &gameID
		}
	}
	err := s.client.heartbeat(ctx, payload)

	s.mu.Lock()
	s.backoff.Record(time.Now(), s.interval, err)
	wasHealthy := s.healthy
	known := s.healthyKnown
	nowHealthy := err == nil
	s.healthy = nowHealthy
	s.healthyKnown = true
	s.mu.Unlock()

	switch {
	case !known:
		if !nowHealthy {
			slog.Warn("presence heartbeat failing", "error", err)
		}
	case nowHealthy && !wasHealthy:
		slog.Info("presence heartbeat recovered")
	case !nowHealthy && wasHealthy:
		slog.Warn("presence heartbeat failing", "error", err)
	case !nowHealthy:
		slog.Debug("presence heartbeat failed", "error", err)
	}
}
