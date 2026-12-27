package windowhandoff

import (
	"fmt"
	"math"
	"reflect"
	"testing"
	"testing/synctest"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The rows are work areas in logical units: the screen less a 48-unit
// Windows 11 taskbar unless the row says otherwise. The interface scale is the
// saved setting (0.9 to 1.25 there); 1.5 and 1.6 check the rule beyond it.
func TestStartSizeFitsTheWorkArea(t *testing.T) {
	floor := Size{FloorWidth, FloorHeight}
	tests := []struct {
		name        string
		work        Size
		scale       float64
		size, least Size
	}{
		{"2560x1440 at 100 %", Size{2560, 1392}, 1, Size{1440, 900}, floor},
		{"1920x1080 at 100 %", Size{1920, 1032}, 1, Size{1440, 900}, floor},
		{"1920x1080 at 125 % (1536x864)", Size{1536, 816}, 1, Size{1440, 784}, floor},
		{"1366x768 at 100 %", Size{1366, 720}, 1, Size{1334, 688}, floor},
		{"1920x1080 at 150 % (1280x720)", Size{1280, 672}, 1, Size{1248, 640}, floor},
		{"1366x768 at 150 % (911x512)", Size{911, 464}, 1, Size{911, 464}, Size{911, 464}},
		{"MacBook Air 13, menu bar, hidden Dock", Size{1440, 875}, 1, Size{1408, 843}, floor},
		{"just above the floor, short of the margin", Size{980, 620}, 1, Size{960, 600}, floor},
		{"exactly the start size plus the margin", Size{1472, 932}, 1, Size{1440, 900}, floor},
		{"portrait 1080x1920", Size{1080, 1872}, 1, Size{1048, 900}, floor},
		{"narrow but tall", Size{800, 1200}, 1, Size{800, 900}, Size{800, 600}},
		{"zero work area", Size{}, 1, Size{1440, 900}, floor},
		{"negative work area", Size{-1, 900}, 1, Size{1440, 900}, floor},
		{"1280x672 at interface scale 1.25", Size{1280, 672}, 1.25, Size{1248, 672}, Size{1200, 672}},
		{"1280x672 at interface scale 1.5", Size{1280, 672}, 1.5, Size{1280, 672}, Size{1280, 672}},
		{"1920x1032 at interface scale 1.5", Size{1920, 1032}, 1.5, Size{1440, 900}, Size{1440, 900}},
		{"911x464 at interface scale 1.5", Size{911, 464}, 1.5, Size{911, 464}, Size{911, 464}},
		{"1920x1032 at interface scale 0.9", Size{1920, 1032}, 0.9, Size{1440, 900}, Size{864, 540}},
		{"2560x1392 at interface scale 1.6", Size{2560, 1392}, 1.6, Size{1536, 960}, Size{1536, 960}},
		{"interface scale 1.1 rounds in whole percent", Size{1920, 1032}, 1.1, Size{1440, 900}, Size{1056, 660}},
		{"interface scale 0 is scale 1", Size{1280, 672}, 0, Size{1248, 640}, floor},
		{"interface scale unset (NaN) is scale 1", Size{1280, 672}, math.NaN(), Size{1248, 640}, floor},
		{"zero work area at interface scale 1.25", Size{}, 1.25, Size{1440, 900}, Size{1200, 750}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			size, least := StartSize(tt.work, tt.scale)
			if size != tt.size || least != tt.least {
				t.Fatalf("StartSize(%v, %v) = %v, least %v; want %v, least %v", tt.work, tt.scale, size, least, tt.size, tt.least)
			}
			if least.Width > size.Width || least.Height > size.Height {
				t.Fatalf("least %v is larger than the size %v", least, size)
			}
			if tt.work.Width > 0 && tt.work.Height > 0 && (size.Width > tt.work.Width || size.Height > tt.work.Height) {
				t.Fatalf("size %v is larger than the work area %v", size, tt.work)
			}
		})
	}
}

// fakeStartWindow models what Wails' setters do (webview_window.go): before
// the native window exists Size reports 0x0 and the setters write only the
// options, SetMinSize then raising the options' size to the minimum, and
// SetSize re-applying the current minimum through SetMinSize.
type fakeStartWindow struct {
	native     bool
	x, y, w, h int
	minW, minH int
	calls      []string
	onSetSize  func()
}

var nativeHandle byte

func (f *fakeStartWindow) NativeWindow() unsafe.Pointer {
	if !f.native {
		return nil
	}
	//nolint:gosec // G103: a stand-in handle the fit only compares with nil, never dereferenced.
	return unsafe.Pointer(&nativeHandle)
}

func (f *fakeStartWindow) Position() (int, int) { return f.x, f.y }

func (f *fakeStartWindow) Size() (int, int) {
	if !f.native {
		return 0, 0
	}
	return f.w, f.h
}

func (f *fakeStartWindow) SetMinSize(w, h int) application.Window {
	f.calls = append(f.calls, fmt.Sprintf("min %dx%d", w, h))
	f.setMinSize(w, h)
	return nil
}

func (f *fakeStartWindow) setMinSize(minW, minH int) {
	w, h := f.Size()
	grow := false
	if minH != 0 && h < minH {
		h, grow = minH, true
	}
	if minW != 0 && w < minW {
		w, grow = minW, true
	}
	f.minW, f.minH = minW, minH
	if grow {
		f.w, f.h = w, h
	}
}

func (f *fakeStartWindow) SetSize(w, h int) application.Window {
	f.calls = append(f.calls, fmt.Sprintf("size %dx%d", w, h))
	if f.onSetSize != nil {
		f.onSetSize()
	}
	if !f.native {
		f.w, f.h = w, h
	}
	minW, minH := f.minW, f.minH
	if w < minW {
		minW = w
	}
	if h < minH {
		minH = h
	}
	if minW != 0 || minH != 0 {
		f.setMinSize(minW, minH)
	}
	if f.native {
		f.w, f.h = w, h
	}
	return nil
}

func (f *fakeStartWindow) Hide() application.Window {
	f.calls = append(f.calls, "hide")
	return nil
}

func (f *fakeStartWindow) Show() application.Window {
	f.calls = append(f.calls, "show")
	return nil
}

func (f *fakeStartWindow) Center() { f.calls = append(f.calls, "center") }

// createdWindow is the main window as main.go creates it.
func createdWindow() *fakeStartWindow {
	return &fakeStartWindow{w: StartWidth, h: StartHeight, minW: FloorWidth, minH: FloorHeight}
}

var laptop = screenInfo{ID: "laptop", Work: rect{0, 0, 911, 464}, IsPrimary: true}

func TestStartFitShrinksAnOversizedWindowOnceAndCentresIt(t *testing.T) {
	win := createdWindow()
	win.native, win.x, win.y = true, -264, -218
	fitter := newStartFitter(win, 1)

	fit, done := fitter.try([]screenInfo{laptop})
	if !done {
		t.Fatal("try with the native window and the screens known did nothing")
	}
	if want := []string{"min 911x464", "size 911x464", "center"}; !reflect.DeepEqual(win.calls, want) {
		t.Fatalf("calls = %v, want %v", win.calls, want)
	}
	if win.w != 911 || win.h != 464 || win.minW != 911 || win.minH != 464 {
		t.Fatalf("window %dx%d, minimum %dx%d; want 911x464 with the same minimum", win.w, win.h, win.minW, win.minH)
	}
	want := StartFit{Screen: "laptop", Work: Size{911, 464}, From: Size{1440, 900}, To: Size{911, 464}, Least: Size{911, 464}, Resized: true}
	if fit != want {
		t.Fatalf("fit = %+v, want %+v", fit, want)
	}

	if _, again := fitter.try([]screenInfo{laptop}); again || len(win.calls) != 3 {
		t.Fatalf("second try = %v with calls %v; want nothing done twice", again, win.calls)
	}
}

func TestStartFitLeavesAFittingWindowAlone(t *testing.T) {
	desktop := screenInfo{ID: "desktop", Work: rect{0, 0, 1920, 1032}, IsPrimary: true}
	// AppKit makes the frame one point short of the options (contentRect is width-1, height-1).
	win := &fakeStartWindow{native: true, x: 240, y: 66, w: 1439, h: 899, minW: FloorWidth, minH: FloorHeight}
	fitter := newStartFitter(win, 1)

	fit, done := fitter.try([]screenInfo{desktop})
	if !done || fit.Resized || len(win.calls) != 0 {
		t.Fatalf("try = %+v, %v with calls %v; want the fitting window left alone", fit, done, win.calls)
	}
	if fit.To != (Size{1439, 899}) || fit.Screen != "desktop" {
		t.Fatalf("fit = %+v; want the window's own size reported on the desktop screen", fit)
	}
}

func TestStartFitWaitsForTheNativeWindowAndTheScreens(t *testing.T) {
	win := createdWindow()
	fitter := newStartFitter(win, 1)

	if _, done := fitter.try([]screenInfo{laptop}); done || len(win.calls) != 0 {
		t.Fatalf("try before the native window exists = %v with calls %v; want it left for later", done, win.calls)
	}
	win.native = true
	if _, done := fitter.try(nil); done || len(win.calls) != 0 {
		t.Fatalf("try before the screens are known = %v with calls %v; want it left for later", done, win.calls)
	}
	if _, done := fitter.try([]screenInfo{laptop}); !done || len(win.calls) != 3 {
		t.Fatalf("try once both are known = %v with calls %v; want the window fitted", done, win.calls)
	}
}

func TestStartFitUsesTheScreenTheWindowIsOn(t *testing.T) {
	big := screenInfo{ID: "big", Work: rect{0, 0, 2560, 1392}, IsPrimary: true}
	small := screenInfo{ID: "small", Work: rect{2560, 0, 1280, 672}}
	win := createdWindow()
	win.native, win.x, win.y = true, 2480, -114
	fit, done := newStartFitter(win, 1).try([]screenInfo{big, small})
	if !done || fit.Screen != "small" || fit.To != (Size{1248, 640}) {
		t.Fatalf("try = %+v, %v; want the window fitted to the screen holding most of it", fit, done)
	}

	off := createdWindow()
	off.native, off.x, off.y = true, 9000, 9000
	fit, done = newStartFitter(off, 1).try([]screenInfo{small, big})
	if !done || fit.Screen != "big" || fit.Resized {
		t.Fatalf("try = %+v, %v; want a window on no screen measured against the primary one", fit, done)
	}
}

func TestStartFitAtALargerInterfaceScaleFillsTheWorkArea(t *testing.T) {
	work := screenInfo{ID: "1", Work: rect{0, 0, 1280, 672}, IsPrimary: true}
	win := createdWindow()
	win.native, win.x, win.y = true, -80, -114
	fit, done := newStartFitter(win, 1.5).try([]screenInfo{work})
	if !done || fit.To != (Size{1280, 672}) || fit.Least != (Size{1280, 672}) {
		t.Fatalf("try = %+v, %v; want the whole work area, the scaled floor capped by it", fit, done)
	}
	// What the frontend then asks (windowFloorAt(1.5, 1280x672)) must not grow the window off its place.
	win.SetMinSize(1280, 672)
	if win.w != 1280 || win.h != 672 {
		t.Fatalf("the frontend's minimum grew the window to %dx%d", win.w, win.h)
	}
}

func TestStartFitSizesTheOptionsBeforeTheNativeWindow(t *testing.T) {
	primary := screenInfo{ID: "1", Work: rect{0, 0, 1280, 672}, IsPrimary: true}
	win := createdWindow()
	fitter := newStartFitter(win, 1)

	fit, done := fitter.beforeNative([]screenInfo{primary}, true)
	if !done || !fit.Resized || fit.To != (Size{1248, 640}) {
		t.Fatalf("beforeNative = %+v, %v; want the options sized for the primary screen", fit, done)
	}
	if win.w != 1248 || win.h != 640 {
		t.Fatalf("the window would be created %dx%d; want 1248x640", win.w, win.h)
	}
	if want := []string{"min 0x0", "size 1248x640"}; !reflect.DeepEqual(win.calls, want) {
		t.Fatalf("calls = %v, want %v (no Center: the window is created centred)", win.calls, want)
	}

	// Wails creates the native window from those options.
	win.native, win.x, win.y = true, 16, 16
	fit, done = fitter.try([]screenInfo{primary})
	if !done || fit.Resized {
		t.Fatalf("try = %+v, %v; want the sized window measured and left in place", fit, done)
	}
	if want := []string{"min 0x0", "size 1248x640", "min 960x600"}; !reflect.DeepEqual(win.calls, want) {
		t.Fatalf("calls = %v, want %v (only the minimum given back)", win.calls, want)
	}
	if win.w != 1248 || win.h != 640 || win.minW != 960 || win.minH != 600 {
		t.Fatalf("window %dx%d, minimum %dx%d; want 1248x640 with 960x600", win.w, win.h, win.minW, win.minH)
	}
	if _, again := fitter.try([]screenInfo{primary}); again || len(win.calls) != 3 {
		t.Fatalf("second try = %v with calls %v; want nothing done twice", again, win.calls)
	}
}

func TestStartFitBeforeTheNativeWindowLeavesItAloneWhenItCannotHelp(t *testing.T) {
	desktop := screenInfo{ID: "desktop", Work: rect{0, 0, 1920, 1032}, IsPrimary: true}

	unknown := createdWindow()
	if _, done := newStartFitter(unknown, 1).beforeNative(nil, true); done || len(unknown.calls) != 0 {
		t.Fatalf("beforeNative with the screens unknown = %v with calls %v; want nothing written", done, unknown.calls)
	}

	created := createdWindow()
	created.native = true
	if _, done := newStartFitter(created, 1).beforeNative([]screenInfo{laptop}, true); done || len(created.calls) != 0 {
		t.Fatalf("beforeNative after the native window = %v with calls %v; want it left to try", done, created.calls)
	}

	fits := createdWindow()
	fitter := newStartFitter(fits, 1)
	fit, done := fitter.beforeNative([]screenInfo{desktop}, true)
	if !done || fit.Resized || len(fits.calls) != 0 {
		t.Fatalf("beforeNative on a screen the start size fits = %+v, %v with calls %v; want nothing written", fit, done, fits.calls)
	}
	fits.native = true
	if _, done := fitter.try([]screenInfo{desktop}); !done || len(fits.calls) != 0 {
		t.Fatalf("try = %v with calls %v; want the fitting window left alone", done, fits.calls)
	}
}

func TestStartFitASecondCallerWaitsForTheRunningFit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		win := createdWindow()
		win.native = true
		win.onSetSize = func() {
			close(entered)
			<-release
		}
		fitter := newStartFitter(win, 1)

		firstDone := make(chan struct{})
		go func() {
			defer close(firstDone)
			if _, done := fitter.try([]screenInfo{laptop}); !done {
				t.Error("the first try did not fit the window")
			}
		}()
		<-entered

		secondDone := make(chan bool, 1)
		go func() {
			_, done := fitter.try([]screenInfo{laptop})
			secondDone <- done
		}()
		synctest.Wait()
		returnedEarly := len(secondDone) > 0

		close(release)
		<-firstDone
		if returnedEarly {
			t.Fatal("a second try returned while the first was still sizing the window")
		}
		if done := <-secondDone; done {
			t.Fatal("the second try fitted the window again")
		}
		if want := []string{"min 911x464", "size 911x464", "center"}; !reflect.DeepEqual(win.calls, want) {
			t.Fatalf("calls = %v, want %v", win.calls, want)
		}
	})
}

func TestStartFitShowsOnlyAfterSizingForTheSmallerScreen(t *testing.T) {
	big := screenInfo{ID: "big", Work: rect{0, 0, 2560, 1392}, IsPrimary: true}
	small := screenInfo{ID: "small", Work: rect{-1366, 0, 1366, 720}}
	screens := []screenInfo{small, big}
	win := createdWindow()
	f := newStartFitter(win, 1)
	if _, ok := f.beforeNative(screens, true); !ok || !reflect.DeepEqual(win.calls, []string{"hide"}) {
		t.Fatalf("Windows could show the oversized window before measuring its screen: %v", win.calls)
	}
	win.native, win.x, win.y = true, -1403, -90
	fit, ok := f.try(screens)
	if !ok || fit.Screen != "small" || !fit.Resized {
		t.Fatalf("fit on the screen to the left = %+v, %v", fit, ok)
	}
	if want := []string{"hide", "min 960x600", "size 1334x688", "center"}; !reflect.DeepEqual(win.calls, want) {
		t.Fatalf("before navigation: %v, want %v", win.calls, want)
	}
	f.ShowAfterFit()
	f.ShowAfterFit()
	if want := []string{"hide", "min 960x600", "size 1334x688", "center", "show"}; !reflect.DeepEqual(win.calls, want) {
		t.Fatalf("after two navigations: %v, want %v", win.calls, want)
	}
}

func TestStartFitKeepsTheRequestedVisibility(t *testing.T) {
	big := screenInfo{ID: "1", Work: rect{0, 0, 1920, 1032}, IsPrimary: true}
	small := screenInfo{ID: "2", Work: rect{1920, 0, 1280, 672}}
	for _, tt := range []struct {
		name            string
		other           screenInfo
		visible, cancel bool
		want            []string
	}{
		{"hidden shortcut", small, false, false, nil},
		{"another large screen", screenInfo{ID: "2", Work: rect{1920, 0, 1536, 960}}, true, false, nil},
		{"unknown work area", screenInfo{ID: "2"}, true, false, nil},
		{"only the height is smaller", screenInfo{ID: "2", Work: rect{1920, 0, 1920, 804}}, true, false, []string{"hide", "show"}},
		{"closed to tray before navigation", small, true, true, []string{"hide"}},
		{"screens lost after creation", small, true, false, []string{"hide", "show"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			win := createdWindow()
			f := newStartFitter(win, 1)
			f.beforeNative([]screenInfo{big, tt.other}, tt.visible)
			win.native = true
			if tt.cancel {
				f.CancelShow()
			}
			f.try(nil)
			f.ShowAfterFit()
			if !reflect.DeepEqual(win.calls, tt.want) {
				t.Fatalf("calls = %v, want %v", win.calls, tt.want)
			}
		})
	}
}

func TestStartFitComparesWithTheAlreadyReducedSize(t *testing.T) {
	primary := screenInfo{ID: "1", Work: rect{0, 0, 1280, 672}, IsPrimary: true}
	other := screenInfo{ID: "2", Work: rect{1280, 0, 1366, 720}}
	win := createdWindow()
	f := newStartFitter(win, 1)
	f.beforeNative([]screenInfo{primary, other}, true)
	if want := []string{"min 0x0", "size 1248x640"}; !reflect.DeepEqual(win.calls, want) {
		t.Fatalf("calls = %v, want %v", win.calls, want)
	}
}
