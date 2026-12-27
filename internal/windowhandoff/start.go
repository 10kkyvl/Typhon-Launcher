package windowhandoff

import (
	"math"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Size is a width and height in logical units.
type Size struct{ Width, Height int }

// The main window's start size and the least size the page lays out in at the
// default interface scale (WINDOW_FLOOR in frontend/src/lib/utils/windowFloor.ts),
// in logical units.
const (
	StartWidth  = 1440
	StartHeight = 900
	FloorWidth  = 960
	FloorHeight = 600
)

// startMargin is the room, per axis, a start window that does not get its
// full size leaves on the work area. The work area already excludes the
// taskbar, the Dock and the menu bar, and the frameless window draws its own
// title bar inside its rectangle, so nothing of the window needs it: it only
// keeps the start window from looking maximised, leaves its shadow on the
// screen and absorbs Wails rounding a scaled work area up to the next unit.
const startMargin = 32

// StartSize returns the size the main window opens with on a screen whose work
// area is work, at the interface scale scale, and the least size it may be
// resized to. The least size is the floor at that scale capped by the work
// area, as windowFloorAt computes the minimum the frontend gives the window;
// a scale that is not positive is the default scale. Each axis of the start
// size is the start size, or what the work area leaves after the margin when
// that is less, and never less than the least size: a window under the
// frontend's minimum would be grown by it in place, past the work area's edge.
// A work area that is not known gives the start size.
func StartSize(work Size, scale float64) (size, least Size) {
	least = scaledFloor(scale)
	if work.Width <= 0 || work.Height <= 0 {
		return Size{max(StartWidth, least.Width), max(StartHeight, least.Height)}, least
	}
	least = Size{min(least.Width, work.Width), min(least.Height, work.Height)}
	size = Size{
		Width:  max(least.Width, min(StartWidth, work.Width-startMargin)),
		Height: max(least.Height, min(StartHeight, work.Height-startMargin)),
	}
	return size, least
}

func scaledFloor(scale float64) Size {
	percent := 100
	if scale > 0 && !math.IsInf(scale, 1) {
		// In whole percent first, as windowFloorAt does: 960 * 1.1 is not 1056 in floating point.
		percent = max(1, int(math.Round(scale*100)))
	}
	return Size{ceilDiv(FloorWidth*percent, 100), ceilDiv(FloorHeight*percent, 100)}
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

// startWindow is the part of the main window the start fit reads and moves.
type startWindow interface {
	NativeWindow() unsafe.Pointer
	Position() (int, int)
	Size() (int, int)
	SetMinSize(minWidth, minHeight int) application.Window
	SetSize(width, height int) application.Window
	Center()
	Hide() application.Window
	Show() application.Window
}

// StartFit is what one step of the start fit found and did.
type StartFit struct {
	Screen   string
	Work     Size
	From, To Size
	Least    Size
	Resized  bool
}

// StartFitter fits the main window to the screen it opens on. main.go creates
// the window before Wails knows the screens; the native window is made inside
// the application's run, from the window's options.
//
// BeforeNative sizes those options while the native window does not exist yet,
// where the screens are already known then (Windows). Try measures the native
// window once, from the first call that finds it and the screens (on macOS the
// only step, elsewhere the check after BeforeNative), and shrinks and centres
// it only if it is larger than StartSize allows. A hand-off successor is not
// fitted: its geometry comes from the outgoing window (Preparer).
type StartFitter struct {
	// lock is held through a whole step, so a second trigger waits for the
	// running fit instead of returning while the window is between sizes. A
	// channel rather than a sync.Mutex: a waiting caller is then visibly blocked
	// to testing/synctest.
	lock        chan struct{}
	done        bool
	minHeld     bool
	showPending atomic.Bool
	scale       float64
	w           startWindow
}

// NewStartFitter fits w at the interface scale scale (settings.Settings.UIScale).
func NewStartFitter(w *application.WebviewWindow, scale float64) *StartFitter {
	return newStartFitter(w, scale)
}

func newStartFitter(w startWindow, scale float64) *StartFitter {
	return &StartFitter{lock: make(chan struct{}, 1), scale: scale, w: w}
}

// BeforeNative sizes the window's options for the primary screen if the
// screens are known and the native window does not exist yet. done tells
// whether it measured the screen. A normal Windows start can defer the
// automatic show to ShowAfterFit when the system may pick a smaller screen.
func (f *StartFitter) BeforeNative(canDeferShow bool) (fit StartFit, done bool) {
	return f.beforeNative(screensFromApp(application.Get()), canDeferShow)
}

func (f *StartFitter) beforeNative(screens []screenInfo, canDeferShow bool) (StartFit, bool) {
	f.lock <- struct{}{}
	defer func() { <-f.lock }()
	if f.done || f.minHeld || len(screens) == 0 || f.w.NativeWindow() != nil {
		return StartFit{}, false
	}
	// Wails converts the options to pixels with the primary screen and creates
	// the window on the screen the system picks for a default position.
	screen, _ := primaryOf(screens) // screens is not empty
	work := Size{screen.Work.W, screen.Work.H}
	size, least := StartSize(work, f.scale)
	from := Size{StartWidth, StartHeight}
	fit := StartFit{Screen: screen.ID, Work: work, From: from, To: from, Least: least}
	if from.Width > size.Width || from.Height > size.Height {
		// Before the native window Wails' SetMinSize raises the options' size to
		// the minimum, and SetSize re-applies the minimum it holds. Try gives
		// the window its minimum back once the native window exists.
		f.w.SetMinSize(0, 0)
		f.w.SetSize(size.Width, size.Height)
		f.minHeld = true
		fit.To, fit.Resized = size, true
	}
	if canDeferShow {
		for _, other := range screens {
			limit, _ := StartSize(Size{other.Work.W, other.Work.H}, f.scale)
			if fit.To.Width > limit.Width || fit.To.Height > limit.Height {
				// With no native window yet Hide only sets the Hidden option.
				f.w.Hide()
				f.showPending.Store(true)
				break
			}
		}
	}
	return fit, true
}

// ShowAfterFit runs on the UI thread after navigation and Try. Even if
// the screen list disappeared, the window must still be reachable.
func (f *StartFitter) ShowAfterFit() {
	if f.showPending.Swap(false) {
		f.w.Show()
	}
}

// CancelShow lets an explicit open or close take precedence over startup.
func (f *StartFitter) CancelShow() { f.showPending.Store(false) }

// Try fits the window if its native window exists, the screens are known and
// no earlier call has fitted it. done tells whether this call did the work.
func (f *StartFitter) Try() (fit StartFit, done bool) {
	return f.try(screensFromApp(application.Get()))
}

func (f *StartFitter) try(screens []screenInfo) (StartFit, bool) {
	f.lock <- struct{}{}
	defer func() { <-f.lock }()
	if f.done || len(screens) == 0 || f.w.NativeWindow() == nil {
		return StartFit{}, false
	}
	f.done = true
	x, y := f.w.Position()
	w, h := f.w.Size()
	screen := screenOf(rect{x, y, w, h}, screens)
	work := Size{screen.Work.W, screen.Work.H}
	size, least := StartSize(work, f.scale)
	fit := StartFit{Screen: screen.ID, Work: work, From: Size{w, h}, To: Size{w, h}, Least: least}
	if w <= size.Width && h <= size.Height {
		if f.minHeld {
			f.w.SetMinSize(least.Width, least.Height)
		}
		return fit, true
	}
	f.w.SetMinSize(least.Width, least.Height)
	f.w.SetSize(size.Width, size.Height)
	f.w.Center()
	fit.To, fit.Resized = size, true
	return fit, true
}

// screenOf is the screen holding the largest part of r, or the primary screen
// when r is on none of them. screens is not empty.
func screenOf(r rect, screens []screenInfo) screenInfo {
	best, bestArea := screenInfo{}, 0
	for _, s := range screens {
		w, h := overlap(r, s.Work)
		if w*h > bestArea {
			best, bestArea = s, w*h
		}
	}
	if bestArea > 0 {
		return best
	}
	primary, _ := primaryOf(screens) // screens is not empty, so a screen is always found
	return primary
}
