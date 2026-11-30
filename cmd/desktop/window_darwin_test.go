//go:build darwin

package main

import (
	"os"
	goruntime "runtime"
	"testing"
)

var mainThreadTasks = make(chan func())

func init() {
	goruntime.LockOSThread()
}

func TestMain(m *testing.M) {
	done := make(chan int, 1)
	go func() {
		done <- m.Run()
	}()
	for {
		select {
		case fn := <-mainThreadTasks:
			fn()
		case code := <-done:
			os.Exit(code)
		}
	}
}

func runOnMainThread(fn func()) {
	done := make(chan struct{})
	mainThreadTasks <- func() {
		defer close(done)
		fn()
	}
	<-done
}

func TestConfigureNativeWindowWebView(t *testing.T) {
	if found, _, _ := configureNativeWindowWebView(nil); found {
		t.Fatal("expected nil window handle to return found=false")
	}

	var before, after int
	var ok bool
	runOnMainThread(func() {
		before, after, ok = probeHighRefreshRateToggle()
	})
	if before == -1 {
		t.Skip("WebKit PreferPageRenderingUpdatesNear60FPSEnabled feature not exposed on this macOS version")
	}
	if before != 1 {
		t.Fatalf("expected 60fps cap enabled by default, got %d", before)
	}
	if !ok {
		t.Fatal("expected 60fps cap disable helper to succeed")
	}
	if after != 0 {
		t.Fatalf("expected 60fps cap disabled after toggle, got %d", after)
	}
}

func TestDisableNativeWebViewOverscroll(t *testing.T) {
	var res overscrollProbeResult
	runOnMainThread(func() {
		res = probeWebViewOverscrollDisable()
	})
	if res.rubberBandBefore == -1 && res.bounceVBefore == -1 && res.bounceHBefore == -1 {
		t.Skip("WKWebView rubber-banding SPI not exposed on this macOS version")
	}
	if res.applied == 0 {
		t.Fatal("expected at least one overscroll flag to be disabled")
	}
	if res.rubberBandBefore != -1 && res.rubberBandAfter != 0 {
		t.Fatalf("expected _rubberBandingEnabled=0 after disable, got %d", res.rubberBandAfter)
	}
	if res.bounceVBefore != -1 && res.bounceVAfter != 0 {
		t.Fatalf("expected _alwaysBounceVertical=0 after disable, got %d", res.bounceVAfter)
	}
	if res.bounceHBefore != -1 && res.bounceHAfter != 0 {
		t.Fatalf("expected _alwaysBounceHorizontal=0 after disable, got %d", res.bounceHAfter)
	}
}

func TestActivateNativeWindowSafetyAndSelectors(t *testing.T) {
	if activateNativeWindow(nil) {
		t.Fatal("expected nil window handle to return false")
	}
	if activateNativeWindowIfVisible(nil) {
		t.Fatal("expected nil window handle to return false")
	}
	var appOK, winOK bool
	runOnMainThread(func() {
		appOK, winOK = probeActivationSelectors()
	})
	if !appOK {
		t.Fatal("expected NSApplication to respond to activateIgnoringOtherApps:")
	}
	if !winOK {
		t.Fatal("expected NSWindow to respond to makeKeyAndOrderFront:")
	}
}

func TestAlignTrafficLightsForCompactCorners(t *testing.T) {
	var res trafficLightProbeResult
	runOnMainThread(func() {
		res = probeTrafficLightAlignment()
	})
	if !res.aligned {
		t.Fatal("expected traffic light keeper installation to succeed")
	}
	if res.containerTopGap < -0.5 || res.containerTopGap > 0.5 {
		t.Fatalf("expected titlebar container flush with window top (gap=0), got %.2f", res.containerTopGap)
	}
	if res.centerY < 19.5 || res.centerY > 21.5 {
		t.Fatalf("expected traffic lights centered on 41px header (~20.5pt), got %.2f", res.centerY)
	}
	if res.left < 13.5 || res.left > 14.5 {
		t.Fatalf("expected traffic lights left inset ~14pt, got %.2f", res.left)
	}
	if res.pitch < 19.0 || res.pitch > 25.0 {
		t.Fatalf("expected native traffic light pitch (20-23pt), got %.2f", res.pitch)
	}
	if res.afterResizeCenterY < 19.5 || res.afterResizeCenterY > 21.5 {
		t.Fatalf("expected keeper to maintain centerY ~20.5pt after resize, got %.2f", res.afterResizeCenterY)
	}
}

func TestActivateNativeWindowShortCircuitAndGeneration(t *testing.T) {
	var hiddenActivated bool
	runOnMainThread(func() {
		hiddenActivated = probeHiddenActivate()
	})
	if hiddenActivated {
		t.Fatal("expected activateNativeWindowIfVisible to short-circuit on hidden window")
	}

	cases := []struct {
		name      string
		isVisible bool
		appActive bool
		winKey    bool
		wantSkip  bool
	}{
		{"hidden", false, false, false, true},
		{"hidden_even_if_active_key", false, true, true, true},
		{"visible_active_and_key", true, true, true, true},
		{"visible_inactive_not_key", true, false, false, false},
		{"visible_inactive_key", true, false, true, false},
		{"visible_active_not_key", true, true, false, false},
	}
	for _, tc := range cases {
		if got := probeShouldSkipActivation(tc.isVisible, tc.appActive, tc.winKey); got != tc.wantSkip {
			t.Fatalf("%s: shouldSkipActivation(%v,%v,%v) = %v, want %v", tc.name, tc.isVisible, tc.appActive, tc.winKey, got, tc.wantSkip)
		}
	}

	g1 := windowActivateGen.Add(1)
	if windowActivateGen.Load() != g1 {
		t.Fatal("expected g1 to match current generation")
	}
	g2 := windowActivateGen.Add(1)
	if windowActivateGen.Load() == g1 || windowActivateGen.Load() != g2 {
		t.Fatal("expected newer reopen generation to supersede previous timer")
	}
}
