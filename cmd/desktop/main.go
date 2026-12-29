// Command desktop is the hark window: a Wails v3 shell around internal/core.
//
// The desktop process is the single writer for the workspace while it runs. It
// listens on a Unix socket and answers `hark` CLI commands, forwarding each
// mutation to the webview as an event.
package main

import (
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/abcdlsj/hark/frontend"
	"github.com/abcdlsj/hark/internal/accounts"
	"github.com/abcdlsj/hark/internal/idclient"
	"github.com/abcdlsj/hark/internal/updater"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func init() {
	// Registered events get typed bindings on the frontend.
	application.RegisterEvent[map[string]any]("api:saved")
	application.RegisterEvent[map[string]any]("api:deleted")
	application.RegisterEvent[map[string]any]("run:completed")
	application.RegisterEvent[map[string]any]("env:changed")
	application.RegisterEvent[map[string]any]("workspace:changed")
	application.RegisterEvent[updater.Status]("update:status")
	application.RegisterEvent[idclient.Status]("account:status")
	application.RegisterEvent[accounts.UIPrefs]("account:uiprefs")
}

func main() {
	svc := &AppService{}
	app := application.New(application.Options{
		Name:        "Hark",
		Description: "Local-first API workbench",
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(frontend.Dist),
		},
		Mac: application.MacOptions{
			// Resident-window behavior on macOS: Cmd+W hides immediately for instant warm
			// reopen from Beck/Spotlight/Dock; Cmd+Q still quits cleanly.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.abcdlsj.hark",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				for _, arg := range data.Args {
					if strings.HasPrefix(strings.ToLower(arg), "hark://") {
						svc.HandleDeepLink(arg)
					}
				}
			},
		},
	})
	svc.app = app
	svc.initUpdater()

	if err := svc.start(); err != nil {
		log.Fatal(err)
	}
	defer svc.stop()

	winOpts := application.WebviewWindowOptions{
		Title:            "Hark",
		Width:            1280,
		Height:           800,
		MinWidth:         960,
		MinHeight:        640,
		Hidden:           true,
		BackgroundColour: application.NewRGB(0xFA, 0xFA, 0xFA),
		URL:              "/",
		Mac: application.MacWindow{
			// Hidden titlebar (no NSToolbar) keeps native macOS 26 window corners compact;
			// window_darwin.go centers traffic lights on the 41px TopBar axis while CSS
			// --wails-draggable drives drag without intercepting interactive controls.
			TitleBar: application.MacTitleBarHidden,
			Backdrop: application.MacBackdropNormal,
		},
	}
	applyHandoffWindowGeometry(&winOpts, svc.peekUpdateHandoff())

	window := app.Window.NewWithOptions(winOpts)
	if runtime.GOOS == "darwin" {
		window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
			window.Hide()
			e.Cancel()
		})
	}
	svc.window = window
	svc.startUpdater()

	ensureConfigured := attachNativeWebViewConfig(app, window)
	revealer := newWindowRevealer(func() {
		showAndActivateWindow(window, ensureConfigured, 120*time.Millisecond)
	})
	defer revealer.stop()

	app.Event.On("window:ready", func(*application.CustomEvent) {
		revealer.reveal()
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		revealer.scheduleFallback(400 * time.Millisecond)
	})
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		if !revealer.reveal() {
			showAndActivateWindow(window, ensureConfigured, 100*time.Millisecond)
		}
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(e *application.ApplicationEvent) {
		if e != nil && e.Context() != nil {
			svc.HandleDeepLink(e.Context().URL())
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func applyHandoffWindowGeometry(opts *application.WebviewWindowOptions, handoff *updater.HandoffPayload) {
	if opts == nil || handoff == nil || handoff.AppState == nil {
		return
	}
	raw, ok := handoff.AppState["window"].(map[string]any)
	if !ok {
		return
	}
	toInt := func(v any) (int, bool) {
		switch n := v.(type) {
		case float64:
			return int(n), true
		case int:
			return n, true
		case int64:
			return int(n), true
		default:
			return 0, false
		}
	}
	if w, ok := toInt(raw["width"]); ok && w >= opts.MinWidth {
		opts.Width = w
	}
	if h, ok := toInt(raw["height"]); ok && h >= opts.MinHeight {
		opts.Height = h
	}
	x, hasX := toInt(raw["x"])
	y, hasY := toInt(raw["y"])
	if hasX && hasY {
		opts.InitialPosition = application.WindowXY
		opts.X = x
		opts.Y = y
	}
}
