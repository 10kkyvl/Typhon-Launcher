package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"typhon/internal/account"
	"typhon/internal/app"
	"typhon/internal/clientid"
	"typhon/internal/handoffgate"
	"typhon/internal/settings"
	"typhon/internal/usagestats"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	defaultMaxQueue       = 100
	defaultRatePerMinute  = 20
	defaultRateWindow     = time.Minute
	defaultDedupWindow    = 5 * time.Minute
	defaultFlushThreshold = 10
	defaultFlushInterval  = 20 * time.Second
	defaultFlushTimeout   = 3 * time.Second
)

type Service struct {
	consentEpoch uint64

	identity   clientid.Identity
	client     *client
	enabled    func() bool
	pendingDir string

	maxQueue       int
	ratePerMinute  int
	rateWindow     time.Duration
	dedupWindow    time.Duration
	flushThreshold int
	flushInterval  time.Duration
	flushTimeout   time.Duration
	clock          func() time.Time

	mu sync.Mutex
	// logUploadMu is deliberately separate from mu: a manual upload can spend
	// time reading/compressing logs and waiting on the network, and must never
	// hold the diagnostics queue lock while it does so. It also makes the
	// single-flight guarantee true for callers outside the frontend.
	logUploadMu         sync.Mutex
	lastDeliveryWarning time.Time
	queue               []reportPayload
	breadcrumbs         []Breadcrumb
	disabled            bool
	rateWindowStart     time.Time
	rateCount           int
	seen                map[string]time.Time
	sentPending         map[string]bool
	ctx                 context.Context

	cancel    context.CancelFunc
	wg        sync.WaitGroup
	kick      chan struct{}
	logEvents chan capturedLog
}

func NewService(id clientid.Identity, enabled func() bool) (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	return newServiceAt(dir, id, enabled)
}

func newServiceAt(configDir string, id clientid.Identity, enabled func() bool) (*Service, error) {
	if configDir == "" {
		return nil, errors.New("diagnostics config dir is empty")
	}
	if enabled == nil {
		return nil, errors.New("enabled callback is nil")
	}
	if id.InstallationID == "" || id.SessionID == "" {
		return nil, errors.New("client identity is empty")
	}
	cl, err := newClient(account.BaseURL())
	if err != nil {
		return nil, err
	}
	return &Service{
		identity:       id,
		client:         cl,
		enabled:        enabled,
		pendingDir:     pendingDirFrom(configDir),
		maxQueue:       defaultMaxQueue,
		ratePerMinute:  defaultRatePerMinute,
		rateWindow:     defaultRateWindow,
		dedupWindow:    defaultDedupWindow,
		flushThreshold: defaultFlushThreshold,
		flushInterval:  defaultFlushInterval,
		flushTimeout:   defaultFlushTimeout,
		clock:          time.Now,
		seen:           map[string]time.Time{},
		kick:           make(chan struct{}, 1),
		logEvents:      make(chan capturedLog, 32),
	}, nil
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "diagnostics", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.ctx = runCtx
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(2)
	go s.loop(runCtx)
	go s.captureLogs(runCtx)
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("diagnostics") {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	// The worker can select cancellation while errors are still buffered.
	// Preserve those final errors before flushing the shutdown batch.
	for remaining := len(s.logEvents); remaining > 0; remaining-- {
		select {
		case e := <-s.logEvents:
			s.captureEvent(e, false)
		default:
		}
	}

	// ctx сервиса уже отменён; финальный флаш — best-effort с коротким
	// собственным таймаутом, чтобы не блокировать остановку приложения.
	fctx, fcancel := context.WithTimeout(context.Background(), s.flushTimeout) //nolint:forbidigo // инвариант 20: сервисный ctx уже отменён, финальный флаш — best-effort хвост завершения
	defer fcancel()
	s.flush(fctx)
	return nil
}

//wails:ignore
func (s *Service) SetEnabled(on bool) {
	s.mu.Lock()
	s.disabled = !on
	if !on {
		s.consentEpoch++
	}
	dir := s.pendingDir
	if !on {
		s.queue = nil
		s.breadcrumbs = nil
		s.seen = map[string]time.Time{}
		s.rateCount = 0
	}
	s.mu.Unlock()

	if !on {
		if err := removePendingDir(dir); err != nil {
			slog.Warn("diagnostics: remove pending dir on opt-out", "error", err)
		}
	}
}

// Capture builds a Report from an error and enqueues it for send. The
// message is derived from err.Error(); callers do not assemble error text
// by hand. A nil err is a no-op.
//
//wails:ignore
func (s *Service) Capture(component, operation string, err error, fatal bool) {
	if err == nil {
		return
	}
	s.captureWithFields(component, operation, err.Error(), string(debug.Stack()), diagnosticCode(err), fatal, errorContext(err))
}

// CapturePanic builds a Fatal report from a recovered panic value and its
// stack. Callers must re-panic after calling this so process crash
// semantics are unchanged; CapturePanic only reports, it never recovers on
// the caller's behalf.
//
//wails:ignore
func (s *Service) CapturePanic(component string, recovered any, stack []byte) {
	s.capture(component, "panic", fmt.Sprint(recovered), string(stack), usagestats.CodeUnknown, true)
}

// ReportClientError is the Wails-exposed endpoint the frontend calls to
// submit a captured browser error. Every field is sanitized on the Go side
// regardless of what the frontend sent; a report that fails sanitization is
// dropped, not surfaced as an error, because there is nothing the caller
// can do about a scrub failure other than not send raw data.
func (s *Service) ReportClientError(component, operation, message, stack string, fatal bool) error {
	s.capture(component, operation, message, stack, "frontend_error", fatal)
	return nil
}

func (s *Service) capture(component, operation, message, stack, errorCode string, fatal bool) {
	s.captureWithFields(component, operation, message, stack, errorCode, fatal, nil)
}

func (s *Service) captureWithFields(component, operation, message, stack, errorCode string, fatal bool, fields map[string]string) {
	at := time.Now().Round(0)
	s.mu.Lock()
	epoch := s.consentEpoch
	details := s.detailsLocked(component, at, fields)
	s.mu.Unlock()
	s.captureEvent(capturedLog{epoch: epoch, component: component, operation: operation, message: message, stack: stack, code: errorCode, at: at, details: details}, fatal)
}

func (s *Service) captureEvent(e capturedLog, fatal bool) {
	if !s.enabled() {
		return
	}
	s.mu.Lock()
	disabled := s.disabled || s.consentEpoch != e.epoch
	s.mu.Unlock()
	if disabled {
		return
	}

	id, err := uuid.NewRandom()
	if err != nil {
		slog.Warn("diagnostics: generate error id", "error", err)
		return
	}

	report := Report{
		ErrorID:    id.String(),
		AppVersion: app.Version,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Component:  e.component,
		Operation:  e.operation,
		ErrorCode:  e.code,
		Message:    e.message,
		Stack:      e.stack,
		Timestamp:  e.at.Round(0),
		Details:    e.details,
		Fatal:      fatal,
	}

	sanitized, err := sanitizeReport(report)
	if err != nil {
		slog.Warn("diagnostics: report dropped", "component", e.component, "operation", e.operation, "error", err)
		return
	}

	fingerprint := Fingerprint(sanitized.ErrorCode, sanitized.Component, sanitized.Stack)
	s.enqueueEpoch(toPayload(sanitized), fingerprint, e.epoch)
}

func (s *Service) enqueue(rp reportPayload, fingerprint string) {
	s.mu.Lock()
	epoch := s.consentEpoch
	s.mu.Unlock()
	s.enqueueEpoch(rp, fingerprint, epoch)
}

func (s *Service) enqueueEpoch(rp reportPayload, fingerprint string, epoch uint64) {
	s.mu.Lock()
	// capture() read the flag before sanitizing, which takes long enough for
	// an opt-out to land in between. Re-check it now that the lock is held
	// for the write itself.
	if s.disabled || s.consentEpoch != epoch {
		s.mu.Unlock()
		return
	}
	now := s.clock()

	if now.Sub(s.rateWindowStart) >= s.rateWindow {
		s.rateWindowStart = now
		s.rateCount = 0
	}
	if s.rateCount >= s.ratePerMinute {
		s.mu.Unlock()
		return
	}

	s.pruneSeenLocked(now)
	if last, ok := s.seen[fingerprint]; ok && now.Sub(last) < s.dedupWindow {
		s.mu.Unlock()
		return
	}
	s.seen[fingerprint] = now
	s.rateCount++

	if len(s.queue) >= s.maxQueue {
		s.queue = s.queue[1:]
	}
	s.queue = append(s.queue, rp)
	shouldKick := len(s.queue) >= s.flushThreshold
	s.mu.Unlock()

	if shouldKick {
		s.poke()
	}
}

func (s *Service) pruneSeenLocked(now time.Time) {
	for fp, last := range s.seen {
		if now.Sub(last) >= s.dedupWindow {
			delete(s.seen, fp)
		}
	}
}

func (s *Service) poke() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) loop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flush(ctx)
		case <-s.kick:
			s.flush(ctx)
		}
	}
}

func (s *Service) flush(ctx context.Context) {
	s.mu.Lock()
	if s.disabled {
		s.mu.Unlock()
		return
	}
	epoch := s.consentEpoch
	batch := s.queue
	s.queue = nil
	dir := s.pendingDir
	s.mu.Unlock()

	s.drainPendingEpoch(ctx, dir, epoch)

	if len(batch) == 0 || !s.consentCurrent(epoch) {
		return
	}
	if err := s.sendBatch(ctx, batch, epoch); err != nil {
		if !s.consentCurrent(epoch) {
			return
		}
		// Батч не возвращается в живую очередь: иначе при недоступном
		// бэкенде очередь росла бы вечно и пережила бы последующий
		// opt-out. Он спиливается на диск и подхватывается следующим
		// flush через drainPending.
		s.logDeliveryFailure(err, len(batch))
		if permanentDeliveryError(err) {
			dir = filepath.Join(dir, "rejected")
		}
		if spillErr := savePending(dir, s.clock(), batch); spillErr != nil {
			slog.Warn("diagnostics: spill failed batch to disk", "error", spillErr)
		} else if !s.consentCurrent(epoch) {
			// The user revoked consent while this batch was in flight. The
			// spill recreated the directory opt-out had already removed
			// (storage.Save does its own MkdirAll), so the last writer here
			// has to clear it again -- otherwise the report waits on disk
			// for the next opt-in.
			if rmErr := removePendingDir(s.pendingDir); rmErr != nil {
				slog.Warn("diagnostics: remove pending dir after opt-out race", "error", rmErr)
			}
		}
	}
}

func (s *Service) sendBatch(ctx context.Context, batch []reportPayload, epoch uint64) error {
	return s.client.sendVersion(ctx, s.identity, batch, true, func() bool {
		return s.consentCurrent(epoch)
	})
}

func (s *Service) consentCurrent(epoch uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.disabled && s.consentEpoch == epoch
}
func (s *Service) drainPendingEpoch(ctx context.Context, dir string, epoch uint64) {
	names, err := listPendingFiles(dir)
	if err != nil {
		slog.Warn("diagnostics: list pending files", "error", err)
		return
	}
	s.keepSentOnly(names)
	for _, name := range names {
		if !s.consentCurrent(epoch) {
			return
		}
		path := filepath.Join(dir, name)
		if s.isSent(name) {
			continue
		}
		batch, err := loadPending(path)
		if err != nil {
			// A file that could not be read at all is not a corrupt one: a
			// lock, a permission or a failing disk hides a perfectly good
			// report behind an OS error, and deleting it there destroys the
			// only copy. Keep it and try again on the next flush.
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) {
				slog.Warn("diagnostics: keep unreadable pending file", "path", name, "error", err)
				continue
			}
			slog.Warn("diagnostics: drop corrupt pending file", "path", name, "error", err)
			if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
				slog.Warn("diagnostics: remove corrupt pending file", "path", name, "error", rmErr)
			}
			continue
		}
		batch, dropped := sendablePending(batch, s.clock())
		if dropped > 0 {
			slog.Warn("diagnostics: drop pending reports the server would refuse", "path", name, "count", dropped)
		}
		if len(batch) == 0 {
			s.discardPending(path, name)
			continue
		}
		if err := s.sendBatch(ctx, batch, epoch); err != nil {
			if !s.consentCurrent(epoch) {
				return
			}
			s.logDeliveryFailure(err, len(batch))
			if !permanentDeliveryError(err) {
				return
			}
			// Keep bounded evidence locally, but let subsequent valid files through.
			if saveErr := savePending(filepath.Join(dir, "rejected"), s.clock(), batch); saveErr != nil {
				slog.Warn("diagnostics: quarantine failed", "error", saveErr)
				continue
			}
			if !s.consentCurrent(epoch) {
				if err := removePendingDir(dir); err != nil {
					slog.Warn("diagnostics: remove pending after opt-out", "error", err)
				}
				return
			}
			if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
				slog.Warn("diagnostics: remove rejected pending file", "error", rmErr)
			}
			continue
		}
		if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			// The batch is on the server and the file is still on disk.
			// Remember it: without this the next tick reads it again and
			// duplicates the same report every twenty seconds for as long
			// as the directory stays unwritable.
			slog.Warn("diagnostics: remove sent pending file", "path", name, "error", rmErr)
			s.markSent(name)
		}
	}
}

func (s *Service) discardPending(path, name string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("diagnostics: remove dropped pending file", "path", name, "error", err)
		s.markSent(name)
	}
}

// The sent set only guards against re-reading a file this process already
// delivered, so it is pruned down to what is still on disk on every drain and
// never outlives the process.
func (s *Service) keepSentOnly(names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sentPending) == 0 {
		return
	}
	live := make(map[string]bool, len(names))
	for _, name := range names {
		live[name] = true
	}
	for name := range s.sentPending {
		if !live[name] {
			delete(s.sentPending, name)
		}
	}
}

func (s *Service) isSent(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sentPending[name]
}

func (s *Service) markSent(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sentPending == nil {
		s.sentPending = make(map[string]bool)
	}
	s.sentPending[name] = true
}

func (s *Service) logDeliveryFailure(err error, count int) {
	s.mu.Lock()
	now := s.clock()
	emit := s.lastDeliveryWarning.IsZero() || now.Sub(s.lastDeliveryWarning) >= time.Minute
	if emit {
		s.lastDeliveryWarning = now
	}
	s.mu.Unlock()
	if emit {
		slog.Warn("diagnostics delivery failed", "component", "diagnostics", "count", count, "permanent", permanentDeliveryError(err), "error", err)
	}
}
