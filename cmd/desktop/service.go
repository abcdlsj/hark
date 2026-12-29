package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/abcdlsj/hark/internal/accounts"
	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/exec"
	"github.com/abcdlsj/hark/internal/core/history"
	"github.com/abcdlsj/hark/internal/core/httpx"
	"github.com/abcdlsj/hark/internal/core/ipc"
	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/ops"
	"github.com/abcdlsj/hark/internal/core/store"
	"github.com/abcdlsj/hark/internal/core/stream"
	"github.com/abcdlsj/hark/internal/core/workspace"
	"github.com/abcdlsj/hark/internal/idclient"
	"github.com/abcdlsj/hark/internal/updater"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// AppService is the only bridge between the webview and the core. Every method
// that mutates the workspace or sends a request goes through ops, so the
// desktop stays the single writer while it runs.
type AppService struct {
	app    *application.App
	window *application.WebviewWindow

	mu        sync.Mutex
	o         *ops.Ops
	srv       *ipc.Server
	root      string
	watchStop chan struct{}
	upd       *updater.Manager
	updCancel context.CancelFunc

	cancelMu sync.Mutex
	cancel   context.CancelFunc
	runID    uint64

	streamMu     sync.Mutex
	activeStream *stream.Session
	streamSeq    uint64

	accMu      sync.Mutex
	acc        *idclient.Manager
	accAdapter *accounts.Adapter
}

// Bootstrap is everything the first paint needs.
type Bootstrap struct {
	Workspace    string         `json:"workspace"`
	Root         string         `json:"root"`
	Env          string         `json:"env"`
	Environments []string       `json:"environments"`
	APIs         []ops.ListItem `json:"apis"`
	Vars         []ops.VarItem  `json:"vars"`
	History      []history.Log  `json:"history"`
	Guide        string         `json:"guide"`
	Platform     string         `json:"platform"`
}

// SaveOut reports the side effects of a save.
type SaveOut struct {
	ID       string   `json:"id"`
	Replaced []string `json:"replaced,omitempty"`
	NewToken string   `json:"new_token,omitempty"`
}

// RunRequest runs the editor buffer as-is.
type RunRequest struct {
	API   model.API `json:"api"`
	Env   string    `json:"env,omitempty"`
	Actor string    `json:"actor,omitempty"`
}

// RunView is one completed execution, shaped for the inspector.
type RunView struct {
	LogID           int64                `json:"log_id"`
	APIID           string               `json:"api_id"`
	DerivedFrom     string               `json:"derived_from,omitempty"`
	RequestDiff     *history.RequestDiff `json:"request_diff,omitempty"`
	HasSecrets      bool                 `json:"has_secrets,omitempty"`
	Method          string               `json:"method"`
	URL             string               `json:"url"`
	Env             string               `json:"env"`
	Actor           string               `json:"actor"`
	Status          int                  `json:"status"`
	StatusText      string               `json:"status_text"`
	DurationMS      float64              `json:"duration_ms"`
	Size            int64                `json:"size"`
	Timings         exec.Timings         `json:"timings"`
	RequestHeaders  map[string][]string  `json:"request_headers"`
	ResponseHeaders map[string][]string  `json:"response_headers"`
	Body            string               `json:"body"`
	Truncated       bool                 `json:"truncated"`
	Error           string               `json:"error,omitempty"`
	StartedAt       time.Time            `json:"started_at"`
}

// ParseOut is a cURL import, ready for the editor.
type ParseOut struct {
	API      model.API `json:"api"`
	Warnings []string  `json:"warnings,omitempty"`
	Replaced []string  `json:"replaced,omitempty"`
	NewToken string    `json:"new_token,omitempty"`
}

// ImportHTTPOut reports how many requests were imported from a .http document.
type ImportHTTPOut struct {
	Imported []string `json:"imported"`
}

// StreamStartOut identifies a newly opened SSE, WebSocket, or gRPC stream.
type StreamStartOut struct {
	SessionID string `json:"session_id"`
	Protocol  string `json:"protocol"`
}

// Platform reports the OS so the header can draw the right window controls.
func (s *AppService) Platform() string { return runtime.GOOS }

// initUpdater constructs the Seamless Auto-Update manager and consumes any
// pending startup handoff file once before the window is created.
func (s *AppService) initUpdater() {
	dataDir, _ := workspace.ConfigDir()
	mgr := updater.New(updater.Config{
		CurrentVersion: resolveAppVersion(),
		DataDir:        dataDir,
		InitialDelay:   updater.DefaultInitialDelay,
		CheckInterval:  updater.DefaultCheckInterval,
		EnableApply:    true,
		Logger:         log.New(os.Stderr, "", log.LstdFlags),
		OnStatusChange: func(st updater.Status) {
			if s.app != nil {
				s.app.Event.Emit("update:status", st)
			}
		},
		OnQuit: func() {
			s.stop()
			if s.app != nil {
				s.app.Quit()
			}
		},
	})
	s.mu.Lock()
	s.upd = mgr
	s.mu.Unlock()
}

func (s *AppService) startUpdater() {
	s.mu.Lock()
	mgr := s.upd
	if mgr == nil || s.updCancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.updCancel = cancel
	s.mu.Unlock()
	mgr.Start(ctx)
}

func (s *AppService) peekUpdateHandoff() *updater.HandoffPayload {
	s.mu.Lock()
	mgr := s.upd
	s.mu.Unlock()
	if mgr == nil {
		return nil
	}
	return mgr.PeekStartupHandoff()
}

// UpdateStatus returns the current auto-update state snapshot.
func (s *AppService) UpdateStatus() updater.Status {
	s.mu.Lock()
	mgr := s.upd
	s.mu.Unlock()
	if mgr == nil {
		return updater.Status{Current: resolveAppVersion(), State: updater.StateIdle}
	}
	return mgr.Status()
}

// CheckForUpdates manually checks for a newer signed release.
func (s *AppService) CheckForUpdates() updater.Status {
	s.mu.Lock()
	mgr := s.upd
	s.mu.Unlock()
	if mgr == nil {
		return updater.Status{Current: resolveAppVersion(), State: updater.StateIdle}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return mgr.CheckManual(ctx)
}

// ApplyUpdate downloads, verifies, and stages the available release in the background.
func (s *AppService) ApplyUpdate() (updater.Status, error) {
	s.mu.Lock()
	mgr := s.upd
	s.mu.Unlock()
	if mgr == nil {
		return updater.Status{Current: resolveAppVersion(), State: updater.StateIdle}, errors.New("updater unavailable")
	}
	if err := mgr.Apply(); err != nil {
		return mgr.Status(), err
	}
	return mgr.Status(), nil
}

// CommitUpdateRestart checkpoints SQLite WAL, persists window geometry plus
// frontend handoff state, launches the detached swap helper, and quits cleanly.
func (s *AppService) CommitUpdateRestart(appState map[string]any) error {
	s.mu.Lock()
	mgr := s.upd
	win := s.window
	o := s.o
	s.mu.Unlock()
	if mgr == nil {
		return errors.New("updater unavailable")
	}

	if appState == nil {
		appState = map[string]any{}
	}
	if win != nil {
		w, h := win.Size()
		x, y := win.Position()
		if w > 0 && h > 0 {
			appState["window"] = map[string]any{
				"x":      x,
				"y":      y,
				"width":  w,
				"height": h,
			}
		}
	}
	if o != nil && o.DB != nil {
		_ = o.DB.Checkpoint()
	}
	return mgr.CommitRestart(appState)
}

// TakeUpdateHandoff returns and clears the one-shot startup handoff payload.
func (s *AppService) TakeUpdateHandoff() *updater.HandoffPayload {
	s.mu.Lock()
	mgr := s.upd
	s.mu.Unlock()
	if mgr == nil {
		return nil
	}
	return mgr.TakeStartupHandoff()
}

// start opens the workspace and starts the IPC socket.
func (s *AppService) start() error {
	var handoffRoot string
	if h := s.peekUpdateHandoff(); h != nil {
		if r, ok := h.AppState["workspace_root"].(string); ok && r != "" {
			if info, err := os.Stat(r); err == nil && info.IsDir() {
				handoffRoot = r
			}
		}
	}
	root, err := workspace.Resolve(handoffRoot)
	if err != nil {
		return err
	}
	if err := s.open(root); err != nil {
		return err
	}
	socket, err := ipc.SocketPath()
	if err != nil {
		return err
	}
	srv, err := ipc.Serve(socket, func(req ipc.Request) ipc.Response {
		o := s.ops()
		if o == nil {
			return ipc.Response{Error: "workspace not ready"}
		}
		return ipc.NewHandler(o)(req)
	})
	if err != nil {
		// A second instance must not stop the app from opening.
		fmt.Fprintln(os.Stderr, "ipc:", err)
	}
	s.mu.Lock()
	s.srv = srv
	s.mu.Unlock()
	s.initAccount()
	return nil
}

func (s *AppService) stop() {
	s.closeAccount()
	s.CancelRun()
	s.mu.Lock()
	srv, o, stop, updCancel := s.srv, s.o, s.watchStop, s.updCancel
	s.srv, s.o, s.watchStop, s.updCancel = nil, nil, nil, nil
	s.mu.Unlock()
	if updCancel != nil {
		updCancel()
	}
	if stop != nil {
		close(stop)
	}
	if srv != nil {
		srv.Close()
	}
	if o != nil {
		o.Close()
	}
}

// open replaces the current workspace.
func (s *AppService) open(root string) error {
	s.CancelRun()
	o, err := ops.New(root, nil, func(name string, data any) {
		if s.app != nil {
			// All payloads are objects; the frontend treats them as untyped maps.
			if m, ok := data.(map[string]any); ok {
				s.app.Event.Emit(name, m)
				return
			}
			s.app.Event.Emit(name, map[string]any{"value": data})
		}
	})
	if err != nil {
		return err
	}
	o.Actor = ops.ActorHuman

	s.mu.Lock()
	prev, prevStop := s.o, s.watchStop
	s.o, s.root = o, root
	stop := make(chan struct{})
	s.watchStop = stop
	s.mu.Unlock()
	if prevStop != nil {
		close(prevStop)
	}
	if prev != nil {
		prev.Close()
	}
	s.watch(root, o.Store, stop)
	s.remember(root)
	return nil
}

// watch turns writes made outside the app — an agent editing YAML, an import
// script, a hand edit — into the same event the app emits for its own saves.
// Without it the window would show whatever it loaded at start.
func (s *AppService) watch(root string, st *store.Store, stop chan struct{}) {
	go watchChanges(st, stop, func() {
		if s.app == nil {
			return
		}
		// A full reload keeps the selected request and the editor buffer, and
		// picks up new APIs, variables and environments.
		s.app.Event.Emit("workspace:changed", map[string]any{"root": root})
	}, time.Second)
}

// watchChanges polls the workspace fingerprint and reports each change. It is
// one goroutine per open workspace and stops when stop is closed.
func watchChanges(st *store.Store, stop <-chan struct{}, onChange func(), every time.Duration) {
	last, err := st.Fingerprint()
	if err != nil {
		last = ""
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			now, err := st.Fingerprint()
			if err != nil || now == last {
				continue
			}
			last = now
			onChange()
		}
	}
}

func (s *AppService) ops() *ops.Ops {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o
}

// Bootstrap loads the window state in one round trip.
func (s *AppService) Bootstrap() (Bootstrap, error) {
	o := s.ops()
	if o == nil {
		return Bootstrap{}, errors.New("workspace not ready")
	}
	envs, err := o.Store.Envs()
	if err != nil {
		return Bootstrap{}, err
	}
	apis, err := o.List("")
	if err != nil {
		return Bootstrap{}, err
	}
	vars, err := o.Vars("")
	if err != nil {
		return Bootstrap{}, err
	}
	logs, err := o.History(40)
	if err != nil {
		return Bootstrap{}, err
	}
	guide, err := o.Guide()
	if err != nil {
		return Bootstrap{}, err
	}
	return Bootstrap{
		Workspace:    o.WorkspaceName(),
		Root:         o.Root(),
		Env:          envs.Current,
		Environments: envs.EnvNames(),
		APIs:         apis,
		Vars:         vars,
		History:      logs,
		Guide:        guide,
		Platform:     runtime.GOOS,
	}, nil
}

// Reload re-reads the workspace from disk, for changes made while the app was
// closed or by another process.
func (s *AppService) Reload() (Bootstrap, error) { return s.Bootstrap() }

// ListAPIs returns collection rows.
func (s *AppService) ListAPIs(prefix string) ([]ops.ListItem, error) {
	o := s.ops()
	if o == nil {
		return nil, errors.New("workspace not ready")
	}
	return o.List(prefix)
}

// GetAPI loads one API for the editor.
func (s *AppService) GetAPI(id string) (model.API, error) {
	o := s.ops()
	if o == nil {
		return model.API{}, errors.New("workspace not ready")
	}
	api, err := o.Show(id)
	if err != nil {
		return model.API{}, err
	}
	return *api, nil
}

// SaveAPI persists an editor buffer.
func (s *AppService) SaveAPI(api model.API, autoVar bool) (SaveOut, error) {
	o := s.ops()
	if o == nil {
		return SaveOut{}, errors.New("workspace not ready")
	}
	res, err := o.Save(ops.SaveParams{ID: api.ID, API: &api, AutoVar: autoVar})
	if err != nil {
		return SaveOut{}, err
	}
	s.notifyAccountLocalChange()
	return SaveOut{ID: res.API.ID, Replaced: res.Replaced, NewToken: res.NewToken}, nil
}

// DeleteAPI removes one API.
func (s *AppService) DeleteAPI(id string) error {
	o := s.ops()
	if o == nil {
		return errors.New("workspace not ready")
	}
	if err := o.Delete(id); err != nil {
		return err
	}
	s.notifyAccountLocalChange()
	return nil
}

// Run sends the editor buffer and records the execution.
func (s *AppService) Run(req RunRequest) (RunView, error) {
	o := s.ops()
	if o == nil {
		return RunView{}, errors.New("workspace not ready")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelMu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.runID++
	myRunID := s.runID
	s.cancel = cancel
	s.cancelMu.Unlock()
	defer func() {
		s.cancelMu.Lock()
		if s.runID == myRunID {
			s.cancel = nil
		}
		s.cancelMu.Unlock()
		cancel()
	}()

	actor := req.Actor
	if actor == "" {
		actor = ops.ActorHuman
	}
	out, err := o.Run(ctx, ops.RunParams{API: &req.API, ID: req.API.ID, Env: req.Env, Actor: actor})
	if err != nil {
		return RunView{}, err
	}
	return runViewFromOutput(out), nil
}

func runViewFromOutput(out *ops.RunOutput) RunView {
	r := out.Result
	view := RunView{
		LogID:           out.LogID,
		APIID:           r.APIID,
		Method:          r.Method,
		URL:             r.URL,
		Env:             r.Env,
		Actor:           r.Actor,
		Status:          r.Status,
		StatusText:      r.StatusText,
		DurationMS:      r.DurationMS,
		Size:            r.Size,
		Timings:         r.Timings,
		RequestHeaders:  r.RequestHeaders,
		ResponseHeaders: r.ResponseHeader,
		Body:            r.BodyText,
		Truncated:       r.Truncated,
		Error:           r.Error,
		StartedAt:       r.StartedAt,
	}
	if out.Log != nil {
		view.DerivedFrom = out.Log.DerivedFrom
		view.RequestDiff = out.Log.RequestDiff
		view.HasSecrets = out.Log.HasSecrets
	}
	return view
}

// CancelRun aborts the in-flight request.
func (s *AppService) CancelRun() {
	s.cancelMu.Lock()
	cancel := s.cancel
	s.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ExportCurl renders a saved API as cURL.
func (s *AppService) ExportCurl(id string, resolve bool) (string, error) {
	o := s.ops()
	if o == nil {
		return "", errors.New("workspace not ready")
	}
	api, err := o.Show(id)
	if err != nil {
		return "", err
	}
	return s.ExportCurlFor(*api, resolve)
}

// ExportCurlFor renders an unsaved editor buffer as cURL.
func (s *AppService) ExportCurlFor(api model.API, resolve bool) (string, error) {
	o := s.ops()
	if o == nil {
		return "", errors.New("workspace not ready")
	}
	return o.ExportCurl(&api, "", resolve)
}

// ParseCurl turns a pasted command into editor content, folding known hosts
// into placeholders.
func (s *AppService) ParseCurl(command string) (ParseOut, error) {
	o := s.ops()
	if o == nil {
		return ParseOut{}, errors.New("workspace not ready")
	}
	parsed, err := curlx.Parse(command)
	if err != nil {
		return ParseOut{}, err
	}
	envs, err := o.Store.Envs()
	if err != nil {
		return ParseOut{}, err
	}
	table := envs.Resolve(envs.Current, nil)
	api := model.API{
		Method:  parsed.Method,
		URL:     parsed.URL,
		Query:   parsed.Query,
		Headers: parsed.Headers,
		Body:    parsed.Body,
		Auth:    parsed.Auth,
		Resolve: parsed.Resolve,
	}
	api.URL = curlx.ReplaceHardcodedValues(api.URL, table).Value
	for i := range api.Headers {
		api.Headers[i].Value = curlx.ReplaceHardcodedValues(api.Headers[i].Value, table).Value
	}
	api.Body.Content = curlx.ReplaceHardcodedValues(api.Body.Content, table).Value
	api.Normalize()
	out := ParseOut{API: api, Warnings: parsed.Warnings}
	if token, _ := curlx.DetectPlaintextToken(api.Headers); token != "" {
		out.NewToken = token
	}
	return out, nil
}

// SetEnv switches the current environment.
func (s *AppService) SetEnv(name string) error {
	o := s.ops()
	if o == nil {
		return errors.New("workspace not ready")
	}
	if err := o.SetEnv(name); err != nil {
		return err
	}
	s.notifyAccountLocalChange()
	return nil
}

// Vars lists placeholders with secrets masked.
func (s *AppService) Vars(env string) ([]ops.VarItem, error) {
	o := s.ops()
	if o == nil {
		return nil, errors.New("workspace not ready")
	}
	return o.Vars(env)
}

// SetVar writes a placeholder.
func (s *AppService) SetVar(scope, key, value string, secret bool) error {
	o := s.ops()
	if o == nil {
		return errors.New("workspace not ready")
	}
	if err := o.SetVar(scope, key, value, secret); err != nil {
		return err
	}
	s.notifyAccountLocalChange()
	return nil
}

// History returns recent executions for the pulse.
func (s *AppService) History(limit int) ([]history.Log, error) {
	o := s.ops()
	if o == nil {
		return nil, errors.New("workspace not ready")
	}
	return o.History(limit)
}

// GetLog loads one execution for snapshot viewing (secrets stay masked).
func (s *AppService) GetLog(id int64) (history.Log, error) {
	o := s.ops()
	if o == nil {
		return history.Log{}, errors.New("workspace not ready")
	}
	log, err := o.GetLog(id)
	if err != nil {
		return history.Log{}, err
	}
	return *log, nil
}

// RevealLogRequest explicitly unseals the sensitive request snapshot for one run.
func (s *AppService) RevealLogRequest(id int64) (curlx.Request, error) {
	o := s.ops()
	if o == nil {
		return curlx.Request{}, errors.New("workspace not ready")
	}
	_, req, err := o.HistoryGet(id, true)
	if err != nil {
		return curlx.Request{}, err
	}
	if req == nil {
		return curlx.Request{}, fmt.Errorf("history run #%d has no request snapshot", id)
	}
	return *req, nil
}

// RerunLog re-executes a recorded history run using its unsealed request.
func (s *AppService) RerunLog(id int64, env string) (RunView, error) {
	o := s.ops()
	if o == nil {
		return RunView{}, errors.New("workspace not ready")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelMu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.runID++
	myRunID := s.runID
	s.cancel = cancel
	s.cancelMu.Unlock()
	defer func() {
		s.cancelMu.Lock()
		if s.runID == myRunID {
			s.cancel = nil
		}
		s.cancelMu.Unlock()
		cancel()
	}()

	out, err := o.HistoryRerun(ctx, ops.RerunParams{
		RunID: id,
		Env:   env,
		Actor: ops.ActorHuman,
	})
	if err != nil {
		return RunView{}, err
	}
	return runViewFromOutput(out), nil
}

// SaveLogAsAPI promotes a recorded history run into a saved collection API.
func (s *AppService) SaveLogAsAPI(logID int64, apiID, name string, autoVar bool) (SaveOut, error) {
	o := s.ops()
	if o == nil {
		return SaveOut{}, errors.New("workspace not ready")
	}
	res, err := o.HistorySave(ops.HistorySaveParams{
		RunID:   logID,
		APIID:   apiID,
		Name:    name,
		AutoVar: autoVar,
		Actor:   ops.ActorHuman,
	})
	if err != nil {
		return SaveOut{}, err
	}
	return SaveOut{ID: res.API.ID, Replaced: res.Replaced, NewToken: res.NewToken}, nil
}

// ExportLogCurl renders a recorded history run as cURL (masked unless reveal is true).
func (s *AppService) ExportLogCurl(id int64, reveal bool) (string, error) {
	o := s.ops()
	if o == nil {
		return "", errors.New("workspace not ready")
	}
	return o.HistoryExportCurl(id, reveal)
}

// PruneHistory trims the execution log.
func (s *AppService) PruneHistory(keep int) error {
	o := s.ops()
	if o == nil {
		return errors.New("workspace not ready")
	}
	return o.DB.Prune(keep)
}

// Guide is the agent briefing, also copied by the command palette.
func (s *AppService) Guide() (string, error) {
	o := s.ops()
	if o == nil {
		return "", errors.New("workspace not ready")
	}
	return o.Guide()
}

// UseWorkspace switches to an explicit directory.
func (s *AppService) UseWorkspace(path string) (Bootstrap, error) {
	if path == "" {
		return Bootstrap{}, errors.New("no workspace path given")
	}
	if err := s.open(path); err != nil {
		return Bootstrap{}, err
	}
	return s.Bootstrap()
}

// PickWorkspace opens a native directory picker.
func (s *AppService) PickWorkspace() (Bootstrap, error) {
	if s.app == nil {
		return Bootstrap{}, errors.New("app not ready")
	}
	dir, err := s.app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Choose an hark workspace").
		PromptForSingleSelection()
	if err != nil || dir == "" {
		return Bootstrap{}, err
	}
	return s.UseWorkspace(dir)
}

// RecentWorkspaces lists recently opened workspaces, newest first.
func (s *AppService) RecentWorkspaces() []string {
	path, err := recentsPath()
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var list []string
	_ = json.Unmarshal(raw, &list)
	out := make([]string, 0, len(list))
	for _, p := range list {
		if info, statErr := os.Stat(p); statErr == nil && info.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func (s *AppService) remember(root string) {
	path, err := recentsPath()
	if err != nil {
		return
	}
	list := s.RecentWorkspaces()
	out := []string{root}
	for _, p := range list {
		if p != root {
			out = append(out, p)
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, raw, 0o644)
}

func recentsPath() (string, error) {
	dir, err := workspace.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "recent.json"), nil
}

// ImportHTTP parses a plain-text .http / .rest document and saves each request
// into the active workspace as Git-friendly YAML under collections/.
func (s *AppService) ImportHTTP(content string, module string) (ImportHTTPOut, error) {
	o := s.ops()
	if o == nil {
		return ImportHTTPOut{}, errors.New("workspace not ready")
	}
	apis, err := httpx.Parse(content, module)
	if err != nil {
		return ImportHTTPOut{}, err
	}
	var ids []string
	for i := range apis {
		res, err := o.Save(ops.SaveParams{
			ID:      apis[i].ID,
			API:     &apis[i],
			AutoVar: false,
		})
		if err != nil {
			return ImportHTTPOut{Imported: ids}, err
		}
		ids = append(ids, res.API.ID)
	}
	s.notifyAccountLocalChange()
	return ImportHTTPOut{Imported: ids}, nil
}

// ExportHTTP renders the workspace's saved requests (optionally filtered by
// prefix) as a single Git-friendly .http plain-text collection.
func (s *AppService) ExportHTTP(prefix string) (string, error) {
	o := s.ops()
	if o == nil {
		return "", errors.New("workspace not ready")
	}
	items, err := o.List(prefix)
	if err != nil {
		return "", err
	}
	apis := make([]model.API, 0, len(items))
	for _, it := range items {
		a, err := o.Show(it.ID)
		if err != nil {
			continue
		}
		apis = append(apis, *a)
	}
	return httpx.Export(apis), nil
}

// StartStream opens a real-time SSE, WebSocket, or gRPC streaming session and
// pushes live frames over the "stream:event" Wails event channel.
func (s *AppService) StartStream(req RunRequest) (StreamStartOut, error) {
	o := s.ops()
	if o == nil {
		return StreamStartOut{}, errors.New("workspace not ready")
	}
	resolver, err := o.Resolver(req.Env, nil)
	if err != nil {
		return StreamStartOut{}, err
	}

	s.streamMu.Lock()
	if s.activeStream != nil {
		s.activeStream.Close()
		s.activeStream = nil
	}
	s.streamSeq++
	sessID := fmt.Sprintf("stream-%d", s.streamSeq)
	s.streamMu.Unlock()

	sess, err := stream.Start(context.Background(), stream.Options{
		SessionID: sessID,
		API:       req.API,
		Resolver:  resolver,
		OnEvent: func(evt stream.Event) {
			if s.app != nil {
				s.app.Event.Emit("stream:event", evt)
			}
		},
	})
	if err != nil {
		return StreamStartOut{}, err
	}

	s.streamMu.Lock()
	s.activeStream = sess
	s.streamMu.Unlock()

	return StreamStartOut{SessionID: sessID, Protocol: sess.Protocol}, nil
}

// SendStreamMessage sends a text/JSON frame over the active WebSocket stream.
func (s *AppService) SendStreamMessage(sessionID string, payload string) error {
	s.streamMu.Lock()
	sess := s.activeStream
	s.streamMu.Unlock()
	if sess == nil || (sessionID != "" && sess.ID != sessionID) {
		return errors.New("no matching active stream session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return sess.Send(ctx, payload)
}

// StopStream closes the active streaming session cleanly.
func (s *AppService) StopStream(sessionID string) {
	s.streamMu.Lock()
	sess := s.activeStream
	if sess != nil && (sessionID == "" || sess.ID == sessionID) {
		s.activeStream = nil
	} else {
		sess = nil
	}
	s.streamMu.Unlock()
	if sess != nil {
		sess.Close()
	}
}
