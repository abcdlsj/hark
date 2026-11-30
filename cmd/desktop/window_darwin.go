//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/message.h>
#import <objc/runtime.h>

static WKWebView *harkFindWebViewInView(NSView *view) {
	if (!view) {
		return nil;
	}
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView *)view;
	}
	for (NSView *sub in [view subviews]) {
		WKWebView *found = harkFindWebViewInView(sub);
		if (found) {
			return found;
		}
	}
	return nil;
}

static WKWebView *harkFindWebView(NSWindow *window) {
	if (!window) {
		return nil;
	}
	SEL webViewSel = NSSelectorFromString(@"webView");
	if ([window respondsToSelector:webViewSel]) {
		id candidate = ((id (*)(id, SEL))objc_msgSend)(window, webViewSel);
		if ([candidate isKindOfClass:[WKWebView class]]) {
			return (WKWebView *)candidate;
		}
	}
	return harkFindWebViewInView([window contentView]);
}

// Disables WebKit's default 60fps cap on ProMotion displays so scrolling and editor
// interactions run at native 120Hz. Missing SPI degrades cleanly to a no-op.
static int harkDisable60FPSCapOnPreferences(WKPreferences *prefs) {
	if (!prefs) {
		return 0;
	}
	NSString *targetKey = @"PreferPageRenderingUpdatesNear60FPSEnabled";
	SEL keySel = NSSelectorFromString(@"key");

	struct {
		NSString *listSelName;
		NSString *setSelName;
	} variants[2] = {
		{ @"_features", @"_setEnabled:forFeature:" },
		{ @"_experimentalFeatures", @"_setEnabled:forExperimentalFeature:" },
	};

	Class prefsClass = [WKPreferences class];
	for (int i = 0; i < 2; i++) {
		SEL listSel = NSSelectorFromString(variants[i].listSelName);
		SEL setSel = NSSelectorFromString(variants[i].setSelName);
		if (![prefsClass respondsToSelector:listSel] || ![prefs respondsToSelector:setSel]) {
			continue;
		}
		NSArray *features = ((id (*)(id, SEL))objc_msgSend)(prefsClass, listSel);
		if (![features isKindOfClass:[NSArray class]]) {
			continue;
		}
		for (id feature in features) {
			if (![feature respondsToSelector:keySel]) {
				continue;
			}
			id key = ((id (*)(id, SEL))objc_msgSend)(feature, keySel);
			if ([key isKindOfClass:[NSString class]] && [(NSString *)key isEqualToString:targetKey]) {
				((void (*)(id, SEL, BOOL, id))objc_msgSend)(prefs, setSel, NO, feature);
				return 1;
			}
		}
	}
	return 0;
}

// Hark is a full-viewport workbench shell with internal scroll panes, so disable
// browser swipe navigation, pinch magnification, and rubber-band overscroll.
static int harkDisableWebViewOverscroll(WKWebView *webView) {
	if (!webView) {
		return 0;
	}
	webView.allowsBackForwardNavigationGestures = NO;
	webView.allowsMagnification = NO;

	int applied = 0;
	NSString *selectors[3] = {
		@"_setRubberBandingEnabled:",
		@"_setAlwaysBounceVertical:",
		@"_setAlwaysBounceHorizontal:",
	};
	for (int i = 0; i < 3; i++) {
		SEL sel = NSSelectorFromString(selectors[i]);
		if ([webView respondsToSelector:sel]) {
			((void (*)(id, SEL, BOOL))objc_msgSend)(webView, sel, NO);
			applied++;
		}
	}
	return applied;
}

static int harkConfigureNativeWindowWebView(void *nsWindowPtr, int *refreshUnlockedOut, int *overscrollAppliedOut) {
	if (refreshUnlockedOut) *refreshUnlockedOut = 0;
	if (overscrollAppliedOut) *overscrollAppliedOut = 0;
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		WKWebView *webView = harkFindWebView(window);
		if (!webView) {
			return 0;
		}
		int unlocked = harkDisable60FPSCapOnPreferences(webView.configuration.preferences);
		int overscroll = harkDisableWebViewOverscroll(webView);
		if (refreshUnlockedOut) *refreshUnlockedOut = unlocked;
		if (overscrollAppliedOut) *overscrollAppliedOut = overscroll;
		return 1;
	}
}

static void harkActivateApp(void) {
	if ([NSApp respondsToSelector:@selector(activate)]) {
		[NSApp activate];
	} else {
		[NSApp activateIgnoringOtherApps:YES];
	}
}

static int harkActivateWindow(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		harkActivateApp();
		[window makeKeyAndOrderFront:nil];
		return 1;
	}
}

static int harkActivateWindowIfVisible(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		if (![window isVisible]) {
			return 0;
		}
		harkActivateApp();
		[window makeKeyAndOrderFront:nil];
		return 1;
	}
}

static int harkReadBoolSelector(id obj, NSString *selName) {
	if (!obj) {
		return -1;
	}
	SEL sel = NSSelectorFromString(selName);
	if (![obj respondsToSelector:sel]) {
		return -1;
	}
	return ((BOOL (*)(id, SEL))objc_msgSend)(obj, sel) ? 1 : 0;
}

static int harkRead60FPSCapOnPreferences(WKPreferences *prefs) {
	if (!prefs) {
		return -1;
	}
	NSString *targetKey = @"PreferPageRenderingUpdatesNear60FPSEnabled";
	SEL keySel = NSSelectorFromString(@"key");
	struct {
		NSString *listSelName;
		NSString *isSelName;
	} variants[2] = {
		{ @"_features", @"_isEnabledForFeature:" },
		{ @"_experimentalFeatures", @"_isEnabledForExperimentalFeature:" },
	};
	Class prefsClass = [WKPreferences class];
	for (int i = 0; i < 2; i++) {
		SEL listSel = NSSelectorFromString(variants[i].listSelName);
		SEL isSel = NSSelectorFromString(variants[i].isSelName);
		if (![prefsClass respondsToSelector:listSel] || ![prefs respondsToSelector:isSel]) {
			continue;
		}
		NSArray *features = ((id (*)(id, SEL))objc_msgSend)(prefsClass, listSel);
		if (![features isKindOfClass:[NSArray class]]) {
			continue;
		}
		for (id feature in features) {
			if (![feature respondsToSelector:keySel]) {
				continue;
			}
			id key = ((id (*)(id, SEL))objc_msgSend)(feature, keySel);
			if ([key isKindOfClass:[NSString class]] && [(NSString *)key isEqualToString:targetKey]) {
				return ((BOOL (*)(id, SEL, id))objc_msgSend)(prefs, isSel, feature) ? 1 : 0;
			}
		}
	}
	return -1;
}

static void harkProbe60FPSCapToggle(int *beforeOut, int *afterOut, int *okOut) {
	@autoreleasepool {
		WKPreferences *prefs = [[WKPreferences alloc] init];
		*beforeOut = harkRead60FPSCapOnPreferences(prefs);
		*okOut = harkDisable60FPSCapOnPreferences(prefs);
		*afterOut = harkRead60FPSCapOnPreferences(prefs);
		[prefs release];
	}
}

static void harkProbeWebViewOverscrollDisable(
	int *rbBefore, int *rbAfter,
	int *bvBefore, int *bvAfter,
	int *bhBefore, int *bhAfter,
	int *appliedOut
) {
	@autoreleasepool {
		WKWebView *webView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 320, 240)];
		*rbBefore = harkReadBoolSelector(webView, @"_rubberBandingEnabled");
		*bvBefore = harkReadBoolSelector(webView, @"_alwaysBounceVertical");
		*bhBefore = harkReadBoolSelector(webView, @"_alwaysBounceHorizontal");
		*appliedOut = harkDisableWebViewOverscroll(webView);
		*rbAfter = harkReadBoolSelector(webView, @"_rubberBandingEnabled");
		*bvAfter = harkReadBoolSelector(webView, @"_alwaysBounceVertical");
		*bhAfter = harkReadBoolSelector(webView, @"_alwaysBounceHorizontal");
		[webView release];
	}
}

static void harkProbeActivationSelectors(int *appRespondsOut, int *winRespondsOut) {
	BOOL hasActivate = [[NSApplication class] instancesRespondToSelector:@selector(activate)] ||
		[[NSApplication class] instancesRespondToSelector:@selector(activateIgnoringOtherApps:)];
	*appRespondsOut = hasActivate ? 1 : 0;
	*winRespondsOut = [[NSWindow class] instancesRespondToSelector:@selector(makeKeyAndOrderFront:)] ? 1 : 0;
}
*/
import "C"

import (
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func configureNativeWindowWebView(nativeWindow unsafe.Pointer) (found, refreshUnlocked bool, overscrollApplied int) {
	if nativeWindow == nil {
		return false, false, 0
	}
	var unlocked, overscroll C.int
	ok := C.harkConfigureNativeWindowWebView(nativeWindow, &unlocked, &overscroll)
	return ok != 0, unlocked != 0, int(overscroll)
}

func activateNativeWindow(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.harkActivateWindow(nativeWindow) != 0
}

func activateNativeWindowIfVisible(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.harkActivateWindowIfVisible(nativeWindow) != 0
}

func probeHighRefreshRateToggle() (before, after int, ok bool) {
	var b, a, o C.int
	C.harkProbe60FPSCapToggle(&b, &a, &o)
	return int(b), int(a), o != 0
}

type overscrollProbeResult struct {
	rubberBandBefore, rubberBandAfter int
	bounceVBefore, bounceVAfter       int
	bounceHBefore, bounceHAfter       int
	applied                           int
}

func probeWebViewOverscrollDisable() overscrollProbeResult {
	var rbB, rbA, bvB, bvA, bhB, bhA, applied C.int
	C.harkProbeWebViewOverscrollDisable(&rbB, &rbA, &bvB, &bvA, &bhB, &bhA, &applied)
	return overscrollProbeResult{
		rubberBandBefore: int(rbB),
		rubberBandAfter:  int(rbA),
		bounceVBefore:    int(bvB),
		bounceVAfter:     int(bvA),
		bounceHBefore:    int(bhB),
		bounceHAfter:     int(bhA),
		applied:          int(applied),
	}
}

func probeActivationSelectors() (appResponds, winResponds bool) {
	var appOK, winOK C.int
	C.harkProbeActivationSelectors(&appOK, &winOK)
	return appOK != 0, winOK != 0
}

func attachNativeWebViewConfig(app *application.App, window *application.WebviewWindow) func() {
	var done atomic.Bool
	applyNow := func() {
		if done.Load() || window == nil {
			return
		}
		found, _, _ := configureNativeWindowWebView(window.NativeWindow())
		if found {
			done.Store(true)
		}
	}
	tryConfigure := func() {
		if done.Load() {
			return
		}
		application.InvokeAsync(applyNow)
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		tryConfigure()
	})
	window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		tryConfigure()
	})
	return applyNow
}

func showAndActivateWindow(window *application.WebviewWindow, ensureConfigured func(), followUpDelay time.Duration) {
	if window == nil {
		return
	}
	application.InvokeAsync(func() {
		if ensureConfigured != nil {
			ensureConfigured()
		}
		window.UnMinimise()
		window.Show()
		activateNativeWindow(window.NativeWindow())
		window.Focus()
	})
	if followUpDelay > 0 {
		time.AfterFunc(followUpDelay, func() {
			application.InvokeAsync(func() {
				activateNativeWindowIfVisible(window.NativeWindow())
			})
		})
	}
}
