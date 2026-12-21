//go:build darwin

package windowhandoff

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework WebKit

#import <WebKit/WebKit.h>

extern void typhonHandoffPainted(uintptr_t ticket, int ok);

static WKWebView *hf_webview(NSView *view) {
	if ([view isKindOfClass:[WKWebView class]]) return (WKWebView *)view;
	for (NSView *child in view.subviews) {
		WKWebView *web = hf_webview(child);
		if (web) return web;
	}
	return nil;
}

// Ask WebKit to incorporate the pending changes to this view. No screen
// capture, image data or window content leaves the completion handler.
static void hf_draw(void *window, uintptr_t ticket) {
	WKWebView *web = hf_webview([(NSWindow *)window contentView]);
	if (!web || NSIsEmptyRect(web.bounds)) {
		typhonHandoffPainted(ticket, 0);
		return;
	}
	WKSnapshotConfiguration *config = [WKSnapshotConfiguration new];
	config.afterScreenUpdates = YES;
	config.snapshotWidth = @128;
	[web takeSnapshotWithConfiguration:config completionHandler:^(NSImage *image, NSError *error) {
		typhonHandoffPainted(ticket, !error && image && image.size.width > 0 && image.size.height > 0);
	}];
	[config release];
}
*/
import "C"

import (
	"context"
	"runtime/cgo"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// DrawHidden requests a fresh draw of the update screen. A locked Mac can
// suspend requestAnimationFrame even for a window ordered in at alpha zero.
func DrawHidden(ctx context.Context, w *application.WebviewWindow) bool {
	if w == nil || ctx.Err() != nil {
		return false
	}
	done := make(chan bool, 1)
	application.InvokeAsync(func() {
		if ctx.Err() != nil {
			return
		}
		p, err := nsWindowOf(w)
		if err != nil {
			done <- false
			return
		}
		C.hf_draw(p, C.uintptr_t(cgo.NewHandle(done)))
	})
	select {
	case <-ctx.Done():
		return false
	case ok := <-done:
		return ok
	}
}

// The WebKit callback owns the handle even if the request times out. The
// buffered send never waits on a caller that has gone away.
//
//export typhonHandoffPainted
func typhonHandoffPainted(ticket C.uintptr_t, ok C.int) {
	h := cgo.Handle(ticket)
	defer h.Delete()
	if done, valid := h.Value().(chan bool); valid {
		done <- ok != 0
	}
}
