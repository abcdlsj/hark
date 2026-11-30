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

static const CGFloat harkHeaderHeight = 41.0;
static const CGFloat harkTrafficLightLeft = 14.0;

// Aligns native traffic lights vertically on Hark's 41px TopBar axis without attaching
// an NSToolbar (which inflates window corner radius on macOS 26).
static int harkAlignTrafficLights(NSWindow *window, CGFloat headerHeight, CGFloat leftInset) {
	if (!window) {
		return 0;
	}
	if (([window styleMask] & NSWindowStyleMaskFullScreen) != 0) {
		return 0;
	}
	NSButton *closeBtn = [window standardWindowButton:NSWindowCloseButton];
	NSButton *miniBtn = [window standardWindowButton:NSWindowMiniaturizeButton];
	NSButton *zoomBtn = [window standardWindowButton:NSWindowZoomButton];
	if (!closeBtn || !miniBtn || !zoomBtn) {
		return 0;
	}
	NSView *titlebarView = [closeBtn superview];
	NSView *container = [titlebarView superview];
	NSView *themeFrame = [container superview];
	if (!titlebarView || !container || !themeFrame) {
		return 0;
	}

	NSRect cFrame = [container frame];
	NSRect tfBounds = [themeFrame bounds];
	NSRect closeFrame = [closeBtn frame];
	if (cFrame.size.height <= 0 || closeFrame.size.height <= 0) {
		return 0;
	}

	CGFloat targetH = headerHeight;
	CGFloat targetOriginY = tfBounds.size.height - targetH;
	if (fabs(cFrame.origin.y - targetOriginY) > 0.5 || fabs(cFrame.size.height - targetH) > 0.5) {
		cFrame.origin.y = targetOriginY;
		cFrame.size.height = targetH;
		[container setFrame:cFrame];
	}

	NSRect tbBounds = [titlebarView bounds];
	CGFloat topInset = floor((headerHeight - closeFrame.size.height) / 2.0 + 0.5);
	CGFloat targetY = round(tbBounds.size.height - topInset - closeFrame.size.height);
	CGFloat pitch = [miniBtn frame].origin.x - closeFrame.origin.x;
	if (pitch <= 0) {
		pitch = 20.0;
	}
	NSButton *buttons[3] = { closeBtn, miniBtn, zoomBtn };
	for (int i = 0; i < 3; i++) {
		NSRect bf = [buttons[i] frame];
		CGFloat targetX = leftInset + pitch * i;
		if (fabs(bf.origin.x - targetX) > 0.5 || fabs(bf.origin.y - targetY) > 0.5) {
			bf.origin.x = targetX;
			bf.origin.y = targetY;
			[buttons[i] setFrame:bf];
		}
	}
	return 1;
}

@interface HarkTrafficLightKeeper : NSObject {
	NSWindow *_window; // non-owning; retained via associated object until window deallocates
	BOOL _applying;
}
- (instancetype)initWithWindow:(NSWindow *)window;
@end

@implementation HarkTrafficLightKeeper
- (instancetype)initWithWindow:(NSWindow *)window {
	self = [super init];
	if (self) {
		_window = window;
		NSNotificationCenter *nc = [NSNotificationCenter defaultCenter];
		NSArray<NSNotificationName> *names = @[
			NSWindowDidResizeNotification,
			NSWindowDidEndLiveResizeNotification,
			NSWindowDidBecomeKeyNotification,
			NSWindowDidResignKeyNotification,
			NSWindowDidExitFullScreenNotification,
			NSWindowDidDeminiaturizeNotification,
		];
		for (NSNotificationName name in names) {
			[nc addObserver:self selector:@selector(realign:) name:name object:window];
		}
		NSView *container = [[[window standardWindowButton:NSWindowCloseButton] superview] superview];
		if (container) {
			[container setPostsFrameChangedNotifications:YES];
			[nc addObserver:self selector:@selector(realign:) name:NSViewFrameDidChangeNotification object:container];
		}
		[self realign:nil];
	}
	return self;
}

- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
	[super dealloc];
}

- (void)realign:(NSNotification *)note {
	(void)note;
	if (_applying) {
		return;
	}
	NSWindow *win = _window;
	if (!win) {
		return;
	}
	_applying = YES;
	harkAlignTrafficLights(win, harkHeaderHeight, harkTrafficLightLeft);
	_applying = NO;
}
@end

static char harkTrafficLightKeeperKey;

static int harkInstallTrafficLightKeeper(NSWindow *window) {
	if (!window) {
		return 0;
	}
	HarkTrafficLightKeeper *existing = objc_getAssociatedObject(window, &harkTrafficLightKeeperKey);
	if (existing) {
		return 1;
	}
	HarkTrafficLightKeeper *keeper = [[HarkTrafficLightKeeper alloc] initWithWindow:window];
	objc_setAssociatedObject(window, &harkTrafficLightKeeperKey, keeper, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
	[keeper release];
	return 1;
}

static int harkConfigureNativeWindowWebView(void *nsWindowPtr, int *refreshUnlockedOut, int *overscrollAppliedOut) {
	if (refreshUnlockedOut) *refreshUnlockedOut = 0;
	if (overscrollAppliedOut) *overscrollAppliedOut = 0;
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		harkInstallTrafficLightKeeper(window);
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

static BOOL harkShouldSkipActivation(BOOL isVisible, BOOL appActive, BOOL winKey) {
	return !isVisible || (appActive && winKey);
}

static int harkActivateWindow(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		harkInstallTrafficLightKeeper(window);
		if ([window isVisible] && [NSApp isActive] && [window isKeyWindow]) {
			return 0;
		}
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
		if (harkShouldSkipActivation([window isVisible], [NSApp isActive], [window isKeyWindow])) {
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

static void harkProbeTrafficLightAlignment(
	double *centerYOut,
	double *leftOut,
	double *containerTopGapOut,
	double *pitchOut,
	double *afterResizeCenterYOut,
	int *alignedOut
) {
	@autoreleasepool {
		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(0, 0, 1280, 800)
			styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable | NSWindowStyleMaskFullSizeContentView)
			backing:NSBackingStoreBuffered
			defer:NO];
		w.titlebarAppearsTransparent = YES;
		w.titleVisibility = NSWindowTitleHidden;
		[w layoutIfNeeded];
		*alignedOut = harkInstallTrafficLightKeeper(w);
		NSButton *closeBtn = [w standardWindowButton:NSWindowCloseButton];
		NSButton *miniBtn = [w standardWindowButton:NSWindowMiniaturizeButton];
		NSView *container = [[closeBtn superview] superview];
		NSView *themeFrame = [container superview];
		NSRect cFrame = [container frame];
		NSRect tfBounds = [themeFrame bounds];
		*containerTopGapOut = (double)(tfBounds.size.height - (cFrame.origin.y + cFrame.size.height));
		NSRect btnInWin = [closeBtn convertRect:[closeBtn bounds] toView:nil];
		*centerYOut = (double)(w.frame.size.height - (btnInWin.origin.y + btnInWin.size.height / 2.0));
		*leftOut = (double)btnInWin.origin.x;
		*pitchOut = (double)([miniBtn frame].origin.x - [closeBtn frame].origin.x);

		// Simulate resize and verify the keeper restores alignment.
		[w setFrame:NSMakeRect(0, 0, 1024, 700) display:NO];
		[w layoutIfNeeded];
		NSRect afterWin = [closeBtn convertRect:[closeBtn bounds] toView:nil];
		*afterResizeCenterYOut = (double)(w.frame.size.height - (afterWin.origin.y + afterWin.size.height / 2.0));
		[w release];
	}
}

static int harkProbeHiddenActivate(void) {
	@autoreleasepool {
		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(0, 0, 640, 480)
			styleMask:NSWindowStyleMaskTitled
			backing:NSBackingStoreBuffered
			defer:NO];
		int res = harkActivateWindowIfVisible((__bridge void *)w);
		[w release];
		return res;
	}
}

static int harkProbeShouldSkipActivation(int isVisible, int appActive, int winKey) {
	return harkShouldSkipActivation(isVisible != 0, appActive != 0, winKey != 0) ? 1 : 0;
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

type trafficLightProbeResult struct {
	centerY            float64
	left               float64
	containerTopGap    float64
	pitch              float64
	afterResizeCenterY float64
	aligned            bool
}

func probeTrafficLightAlignment() trafficLightProbeResult {
	var cy, l, g, p, rcy C.double
	var ok C.int
	C.harkProbeTrafficLightAlignment(&cy, &l, &g, &p, &rcy, &ok)
	return trafficLightProbeResult{
		centerY:            float64(cy),
		left:               float64(l),
		containerTopGap:    float64(g),
		pitch:              float64(p),
		afterResizeCenterY: float64(rcy),
		aligned:            ok != 0,
	}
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

func probeHiddenActivate() bool {
	return C.harkProbeHiddenActivate() != 0
}

func probeShouldSkipActivation(isVisible, appActive, winKey bool) bool {
	b2i := func(v bool) C.int {
		if v {
			return 1
		}
		return 0
	}
	return C.harkProbeShouldSkipActivation(b2i(isVisible), b2i(appActive), b2i(winKey)) != 0
}

var windowActivateGen atomic.Uint64

func showAndActivateWindow(window *application.WebviewWindow, ensureConfigured func(), followUpDelay time.Duration) {
	if window == nil {
		return
	}
	gen := windowActivateGen.Add(1)
	application.InvokeAsync(func() {
		if ensureConfigured != nil {
			ensureConfigured()
		}
		window.UnMinimise()
		window.Show()
		activateNativeWindow(window.NativeWindow())
	})
	if followUpDelay > 0 {
		time.AfterFunc(followUpDelay, func() {
			if windowActivateGen.Load() != gen {
				return
			}
			application.InvokeAsync(func() {
				if windowActivateGen.Load() != gen {
					return
				}
				activateNativeWindowIfVisible(window.NativeWindow())
			})
		})
	}
}
