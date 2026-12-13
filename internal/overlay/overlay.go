package overlay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/handoffgate"
	"typhon/internal/settings"
	"typhon/internal/uierr"
)

const (
	EventShown  = "overlay:shown"
	EventHidden = "overlay:hidden"
	EventStatus = "overlay:status"
	EventHide   = "overlay:hide"

	EventBrowserClosed = "overlay:browser-closed"

	WindowName = "overlay"
	WindowURL  = "/?overlay=1"

	ErrCodeHotkeyUnavailable = "overlay.hotkey_unavailable"

	overlayHotkeyID    = 1
	screenshotHotkeyID = 2
)

var errClosed = errors.New("overlay service is shut down")

// Status is what the settings say about the hotkeys. Error is the overlay
// key's registration failure; ScreenshotError the screenshot key's, with
// ScreenshotHotkey naming that key while it is set.
type Status struct {
	Supported        bool   `json:"supported"`
	Enabled          bool   `json:"enabled"`
	Hotkey           string `json:"hotkey"`
	Error            string `json:"error"`
	ScreenshotHotkey string `json:"screenshotHotkey"`
	ScreenshotError  string `json:"screenshotError"`
}

type Signal struct{}

const qunsRunningD3DFullScreen = 3

type rect struct {
	x, y, w, h int32
}

type platform interface {
	supported() bool
	register(ctx context.Context, wg *sync.WaitGroup, id int, key hotkey, onPress func()) (stop func(), err error)
	foreground() uintptr
	monitorRect(hwnd uintptr) (rect, error)
	setForeground(hwnd uintptr) error
	isWindow(hwnd uintptr) bool
	exclusiveOwnership() (bool, error)
	notificationState() (int, error)
	isIconic(hwnd uintptr) bool
	restore(hwnd uintptr)
}

type window interface {
	handle() uintptr
	show(r rect) error
	hide()
	isVisible() bool
}

type registration struct {
	name string
	stop func()
}

type config struct {
	enabled bool
	hotkey  string

	shots   bool
	shotKey string
}

type Service struct {
	plat     platform
	dispatch func(func())
	call     func(func() error) error
	emit     func(name string, payload any)

	regMu   sync.Mutex
	reg     *registration
	shotReg *registration

	mu      sync.Mutex
	ctx     context.Context
	wg      sync.WaitGroup
	cfg     config
	errText string
	shotErr string
	onShot  func(hwnd uintptr)
	armed   bool
	win     window
	makeWin func() window
	visible bool
	prev    uintptr
	area    rect
	closed  bool

	browser     browserWindow
	makeBrowser func() (browserWindow, error)
	browserOpen bool
}

//wails:ignore
func NewService(enabled bool, hotkeyName string) (*Service, error) {
	s, err := newService(newPlatform(), application.InvokeAsync, emitToApp, enabled, hotkeyName)
	if err != nil {
		return nil, err
	}
	s.call = application.InvokeSyncWithError
	return s, nil
}

func emitToApp(name string, payload any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, payload)
	}
}

func newService(plat platform, dispatch func(func()), emit func(string, any), enabled bool, hotkeyName string) (*Service, error) {
	if _, err := parseHotkey(hotkeyName); err != nil {
		return nil, err
	}
	call := func(f func() error) error {
		var err error
		dispatch(func() { err = f() })
		return err
	}
	return &Service{plat: plat, dispatch: dispatch, call: call, emit: emit, cfg: config{enabled: enabled, hotkey: hotkeyName}}, nil
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *Service) statusLocked() Status {
	st := Status{Supported: s.plat.supported(), Enabled: s.cfg.enabled, Hotkey: s.cfg.hotkey, Error: s.errText}
	if s.shotErr != "" {
		st.ScreenshotHotkey, st.ScreenshotError = s.cfg.shotKey, s.shotErr
	}
	return st
}

//wails:ignore
func (s *Service) SetScreenshotHandler(onShot func(hwnd uintptr)) {
	s.mu.Lock()
	s.onShot = onShot
	s.mu.Unlock()
}

//wails:ignore
func (s *Service) ConfigureScreenshots(enabled bool, hotkeyName string) error {
	if _, err := parseScreenshotHotkey(hotkeyName); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil {
		return errors.New("screenshots are configured after the service has started")
	}
	s.cfg.shots = enabled
	s.cfg.shotKey = hotkeyName
	return nil
}

func (s *Service) emitStatus() {
	s.emit(EventStatus, s.Status())
}

//wails:ignore
func (s *Service) Visible() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visible
}

func (s *Service) Hide() {
	s.dispatch(func() { s.hideOnUI(true) })
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "overlay", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.regMu.Lock()
	s.mu.Lock()
	s.ctx = ctx
	cfg := s.cfg
	armed := s.armed
	s.mu.Unlock()
	if !s.plat.supported() {
		s.regMu.Unlock()
		return nil
	}
	var overlayErr, shotErr string
	if cfg.enabled {
		reg, err := s.registerLocked(cfg.hotkey)
		if err == nil {
			s.reg = reg
		} else {
			slog.Warn("register overlay hotkey", "hotkey", cfg.hotkey, "error", err)
			overlayErr = err.Error()
		}
	}
	if cfg.shots && armed {
		reg, err := s.registerShotLocked(cfg.shotKey)
		if err == nil {
			s.shotReg = reg
		} else {
			slog.Warn("register screenshot hotkey", "hotkey", cfg.shotKey, "error", err)
			shotErr = err.Error()
		}
	}
	s.regMu.Unlock()
	if overlayErr != "" || shotErr != "" {
		s.mu.Lock()
		s.errText = overlayErr
		s.shotErr = shotErr
		s.mu.Unlock()
		s.emitStatus()
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("overlay") {
		return nil
	}
	s.regMu.Lock()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	reg, shotReg := s.reg, s.shotReg
	s.reg, s.shotReg = nil, nil
	s.regMu.Unlock()
	if reg != nil {
		reg.stop()
	}
	if shotReg != nil {
		shotReg.stop()
	}
	s.wg.Wait()
	return nil
}

//wails:ignore
func (s *Service) Apply(prev, next settings.Settings) error {
	var errs []error
	if prev.OverlayEnabled != next.OverlayEnabled || prev.OverlayHotkey != next.OverlayHotkey {
		if err := s.reconfigure(config{enabled: next.OverlayEnabled, hotkey: next.OverlayHotkey}); err != nil {
			errs = append(errs, err)
		}
	}
	if prev.ScreenshotsEnabled != next.ScreenshotsEnabled || prev.ScreenshotHotkey != next.ScreenshotHotkey {
		if err := s.reconfigureShots(next.ScreenshotsEnabled, next.ScreenshotHotkey); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}

// SetScreenshotsArmed keeps the screenshot key registered only while a game
// session is running: a key held all the time would take F12 away from every
// other program.
//
//wails:ignore
func (s *Service) SetScreenshotsArmed(armed bool) {
	s.regMu.Lock()
	defer s.regMu.Unlock()

	s.mu.Lock()
	s.armed = armed
	skip := s.closed || s.ctx == nil
	cfg := s.cfg
	s.mu.Unlock()
	if skip || !s.plat.supported() {
		return
	}

	if !armed || !cfg.shots {
		old := s.shotReg
		s.shotReg = nil
		if old != nil {
			old.stop()
		}
		return
	}
	if s.shotReg != nil {
		return
	}
	reg, err := s.registerShotLocked(cfg.shotKey)
	if err != nil {
		slog.Warn("register screenshot hotkey", "hotkey", cfg.shotKey, "error", err)
		s.mu.Lock()
		s.shotErr = err.Error()
		s.mu.Unlock()
		s.emitStatus()
		return
	}
	s.shotReg = reg
	s.mu.Lock()
	hadError := s.shotErr != ""
	s.shotErr = ""
	s.mu.Unlock()
	if hadError {
		s.emitStatus()
	}
}

func (s *Service) reconfigureShots(enabled bool, name string) error {
	if _, err := parseScreenshotHotkey(name); err != nil {
		return err
	}
	s.regMu.Lock()
	defer s.regMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errClosed
	}
	started := s.ctx != nil
	armed := s.armed
	s.mu.Unlock()

	if !s.plat.supported() || !started {
		s.setShotConfig(enabled, name)
		return nil
	}

	if !enabled || !armed {
		old := s.shotReg
		s.shotReg = nil
		if old != nil {
			old.stop()
		}
		s.setShotConfig(enabled, name)
		s.emitStatus()
		return nil
	}

	if s.shotReg != nil && s.shotReg.name == name {
		s.setShotConfig(enabled, name)
		s.emitStatus()
		return nil
	}

	fresh, err := s.registerShotLocked(name)
	if err != nil {
		return err
	}
	old := s.shotReg
	s.shotReg = fresh
	if old != nil {
		old.stop()
	}
	s.setShotConfig(enabled, name)
	s.emitStatus()
	return nil
}

func (s *Service) reconfigure(next config) error {
	if _, err := parseHotkey(next.hotkey); err != nil {
		return err
	}
	s.regMu.Lock()
	defer s.regMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errClosed
	}
	started := s.ctx != nil
	s.mu.Unlock()

	if !s.plat.supported() || !started {
		s.setOverlayConfig(next)
		return nil
	}

	if !next.enabled {
		old := s.reg
		s.reg = nil
		if old != nil {
			old.stop()
		}
		s.setOverlayConfig(next)
		s.dispatch(func() {
			s.hideOnUI(true)
			s.closeBrowserOnUI()
		})
		s.emitStatus()
		return nil
	}

	if s.reg != nil && s.reg.name == next.hotkey {
		s.setOverlayConfig(next)
		s.emitStatus()
		return nil
	}

	fresh, err := s.registerLocked(next.hotkey)
	if err != nil {
		return err
	}
	old := s.reg
	s.reg = fresh
	if old != nil {
		old.stop()
	}
	s.setOverlayConfig(next)
	s.emitStatus()
	return nil
}

func (s *Service) setOverlayConfig(next config) {
	s.mu.Lock()
	s.cfg.enabled = next.enabled
	s.cfg.hotkey = next.hotkey
	s.errText = ""
	s.mu.Unlock()
}

func (s *Service) setShotConfig(enabled bool, name string) {
	s.mu.Lock()
	s.cfg.shots = enabled
	s.cfg.shotKey = name
	s.shotErr = ""
	s.mu.Unlock()
}

func (s *Service) registerLocked(name string) (*registration, error) {
	key, err := parseHotkey(name)
	if err != nil {
		return nil, err
	}
	return s.registerKeyLocked(overlayHotkeyID, name, key, s.toggle)
}

func (s *Service) registerShotLocked(name string) (*registration, error) {
	key, err := parseScreenshotHotkey(name)
	if err != nil {
		return nil, err
	}
	return s.registerKeyLocked(screenshotHotkeyID, name, key, s.shotPressed)
}

func (s *Service) registerKeyLocked(id int, name string, key hotkey, onPress func()) (*registration, error) {
	s.mu.Lock()
	ctx := s.ctx
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil, errClosed
	}
	stop, err := s.plat.register(ctx, &s.wg, id, key, onPress)
	if err != nil {
		return nil, uierr.Wrap(ErrCodeHotkeyUnavailable, fmt.Errorf("register %s: %w", name, err))
	}
	return &registration{name: name, stop: stop}, nil
}

func (s *Service) shotPressed() {
	s.mu.Lock()
	handler := s.onShot
	usable := s.cfg.shots && s.armed && !s.closed
	s.mu.Unlock()
	if handler == nil || !usable {
		return
	}
	handler(s.plat.foreground())
}

func (s *Service) toggle() {
	s.dispatch(s.toggleOnUI)
}

func (s *Service) lostFocus() {
	s.dispatch(s.lostFocusOnUI)
}

func (s *Service) toggleOnUI() {
	s.mu.Lock()
	visible := s.visible
	usable := s.cfg.enabled && !s.closed && (s.win != nil || s.makeWin != nil)
	s.mu.Unlock()
	if !visible && s.onScreen() {
		slog.Warn("overlay is on screen while the service has it closed, hiding it")
		s.mu.Lock()
		s.visible = true
		s.prev = 0
		s.mu.Unlock()
		visible = true
	}
	if visible {
		s.hideOnUI(true)
		return
	}
	if usable {
		s.showOnUI()
	}
}

// Taking the foreground from a game in exclusive fullscreen makes it minimise
// behind a black mode switch, so the overlay stays closed then. Both probes run
// before the window exists or focus moves, since either changes their answer.
func (s *Service) exclusiveFullscreen() (blocked, own bool, state int) {
	own, ownErr := s.plat.exclusiveOwnership()
	if ownErr != nil {
		slog.Warn("query exclusive ownership", "error", ownErr)
	}
	state, stateErr := s.plat.notificationState()
	if stateErr != nil {
		slog.Warn("query notification state", "error", stateErr)
	}
	// With no answer from Windows there is no way to know the mode, and an overlay that never opens is worse than the rare risk.
	return own || state == qunsRunningD3DFullScreen, own, state
}

func (s *Service) showOnUI() {
	blocked, ownership, state := s.exclusiveFullscreen()
	if blocked {
		slog.Info("overlay skipped: exclusive fullscreen", "exclusive_ownership", ownership, "notification_state", state)
		return
	}
	s.mu.Lock()
	win, create := s.win, s.makeWin
	s.mu.Unlock()
	if win == nil {
		if create == nil {
			return
		}
		win = create()
		s.mu.Lock()
		s.win = win
		s.mu.Unlock()
	}
	own := win.handle()
	prev := s.plat.foreground()
	if prev == own {
		prev = 0
	}
	area, err := s.plat.monitorRect(prev)
	if err != nil {
		slog.Warn("find monitor for overlay", "error", err)
		return
	}
	s.mu.Lock()
	s.visible = true
	s.prev = prev
	s.area = area
	s.mu.Unlock()
	if err := win.show(area); err != nil {
		slog.Warn("show overlay window", "error", err)
		s.abortShow(win)
		return
	}
	if fg := s.plat.foreground(); fg != win.handle() {
		slog.Warn("overlay window did not take focus, hiding it", "foreground", fg)
		s.abortShow(win)
		return
	}
	slog.Info("overlay shown", "exclusive_ownership", ownership, "notification_state", state)
	s.emit(EventShown, Signal{})
}

func (s *Service) hideOnUI(restore bool) {
	s.mu.Lock()
	if !s.visible {
		s.mu.Unlock()
		return
	}
	prev := s.prev
	win := s.win
	s.mu.Unlock()
	own := win.handle()
	browserGone := s.hideBrowserOnUI()
	overlayGone := hideVerified(win, "overlay window")
	if !browserGone || !overlayGone {
		return
	}
	s.mu.Lock()
	s.visible = false
	s.prev = 0
	s.mu.Unlock()
	if restore && prev != 0 && prev != own {
		s.restoreForeground(prev)
	}
	s.emit(EventHidden, Signal{})
}

func (s *Service) abortShow(win window) {
	if !hideVerified(win, "overlay window") {
		return
	}
	s.mu.Lock()
	s.visible = false
	s.prev = 0
	s.mu.Unlock()
}

func (s *Service) onScreen() bool {
	s.mu.Lock()
	win, browser := s.win, s.browser
	s.mu.Unlock()
	return win != nil && win.isVisible() || browser != nil && browser.isVisible()
}

func (s *Service) restoreForeground(prev uintptr) {
	if !s.plat.isWindow(prev) {
		return
	}
	if s.plat.isIconic(prev) {
		s.plat.restore(prev)
	}
	if err := s.plat.setForeground(prev); err != nil {
		slog.Warn("return focus after overlay", "error", err)
	}
}

func (s *Service) lostFocusOnUI() {
	s.mu.Lock()
	visible := s.visible
	s.mu.Unlock()
	if !visible {
		return
	}
	if fg := s.plat.foreground(); fg != 0 && s.ownWindow(fg) {
		return
	}
	s.hideOnUI(false)
}
