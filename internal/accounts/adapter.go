package accounts

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/ops"
)

const secretScopeGlobal = "global"

// UIPrefs stores Hark desktop visual & layout preferences synchronized across devices.
type UIPrefs struct {
	Theme        string   `json:"theme,omitempty"`
	Layout       string   `json:"layout,omitempty"`
	SplitRatio   *float64 `json:"splitRatio,omitempty"`
	StackRatio   *float64 `json:"stackRatio,omitempty"`
	ResponseWrap *bool    `json:"responseWrap,omitempty"`
	SidebarOpen  *bool    `json:"sidebarOpen,omitempty"`
}

// WorkspaceSnapshot holds the durable configuration of one Hark workspace.
type WorkspaceSnapshot struct {
	Envs         model.Envs                   `json:"envs"`
	APIs         map[string]model.API         `json:"apis,omitempty"`
	SecretValues map[string]map[string]string `json:"secretValues,omitempty"`
}

// Provider returns the active *ops.Ops instance and emits UI reload notices.
type Provider interface {
	CurrentOps() *ops.Ops
	NotifySynced(uiPrefs UIPrefs, workspaceChanged bool)
}

// Adapter bridges Hark's UI preferences, environments, collections, and optional
// secret variables into the E2EE Account KV payload (`hark/default`).
type Adapter struct {
	configDir string
	provider  Provider

	mu         sync.Mutex
	knownCache map[string]WorkspaceSnapshot
}

// NewAdapter creates a Hark SyncAdapter storing UI preferences in configDir.
func NewAdapter(configDir string, provider Provider) *Adapter {
	return &Adapter{
		configDir:  configDir,
		provider:   provider,
		knownCache: make(map[string]WorkspaceSnapshot),
	}
}

func (a *Adapter) uiPrefsPath() string {
	return filepath.Join(a.configDir, "ui-prefs.json")
}

// LoadUIPrefs reads persisted desktop UI preferences (returns zero struct if absent).
func (a *Adapter) LoadUIPrefs() UIPrefs {
	raw, err := os.ReadFile(a.uiPrefsPath())
	if err != nil {
		return UIPrefs{}
	}
	var p UIPrefs
	if err := json.Unmarshal(raw, &p); err != nil {
		return UIPrefs{}
	}
	return p
}

// SaveUIPrefs atomically writes desktop UI preferences.
func (a *Adapter) SaveUIPrefs(p UIPrefs) error {
	if a.configDir == "" {
		return nil
	}
	if err := os.MkdirAll(a.configDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.uiPrefsPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.uiPrefsPath())
}

// BuildPayload serializes Hark UI preferences + active workspace (envs & collections).
func (a *Adapter) BuildPayload(_ context.Context, includeSecrets bool) (map[string]any, map[string]any, error) {
	ui := a.LoadUIPrefs()
	var o *ops.Ops
	if a.provider != nil {
		o = a.provider.CurrentOps()
	}

	a.mu.Lock()
	workspaces := make(map[string]WorkspaceSnapshot, len(a.knownCache)+1)
	for name, snap := range a.knownCache {
		if !includeSecrets {
			snap.SecretValues = nil
		}
		workspaces[name] = snap
	}
	a.mu.Unlock()

	var activeName string
	apiCount := 0
	if o != nil && o.Store != nil {
		activeName = o.WorkspaceName()
		snap, err := buildWorkspaceSnapshot(o, includeSecrets)
		if err != nil {
			return nil, nil, err
		}
		workspaces[activeName] = snap
		apiCount = len(snap.APIs)
	}

	doc := map[string]any{
		"version":    1,
		"uiPrefs":    ui,
		"workspaces": workspaces,
	}
	if activeName != "" {
		doc["activeWorkspace"] = activeName
	}

	// Re-roundtrip via JSON so map[string]any matches decoded remote payloads identically.
	normalized, err := toGenericMap(doc)
	if err != nil {
		return nil, nil, err
	}
	summary := map[string]any{
		"workspaces":     len(workspaces),
		"activeApis":     apiCount,
		"includeSecrets": includeSecrets,
	}
	return normalized, summary, nil
}

// ApplyPayload applies synchronized UI preferences and matching workspace envs/APIs.
func (a *Adapter) ApplyPayload(_ context.Context, remote map[string]any, includeSecrets bool) error {
	if len(remote) == 0 {
		return nil
	}
	ui, workspaces, err := decodePayload(remote)
	if err != nil {
		return err
	}

	if hasUIPrefs(ui) {
		mergedUI := mergeUIPrefs(a.LoadUIPrefs(), ui)
		_ = a.SaveUIPrefs(mergedUI)
		ui = mergedUI
	} else {
		ui = a.LoadUIPrefs()
	}

	a.mu.Lock()
	for name, ws := range workspaces {
		if !includeSecrets {
			ws.SecretValues = nil
		}
		a.knownCache[name] = ws
	}
	a.mu.Unlock()

	var o *ops.Ops
	if a.provider != nil {
		o = a.provider.CurrentOps()
	}
	workspaceChanged := false
	if o != nil && o.Store != nil {
		if ws, ok := workspaces[o.WorkspaceName()]; ok {
			changed, err := applyWorkspaceSnapshot(o, ws, includeSecrets)
			if err != nil {
				return err
			}
			workspaceChanged = changed
		}
	}

	if a.provider != nil {
		a.provider.NotifySynced(ui, workspaceChanged)
	}
	return nil
}

// MergePayload merges local and remote Hark states by workspace name and API/env keys.
func (a *Adapter) MergePayload(_ context.Context, local, remote map[string]any, includeSecrets bool) (map[string]any, map[string]any, error) {
	localUI, localWS, err := decodePayload(local)
	if err != nil {
		return nil, nil, fmt.Errorf("decode local payload: %w", err)
	}
	remoteUI, remoteWS, err := decodePayload(remote)
	if err != nil {
		return nil, nil, fmt.Errorf("decode remote payload: %w", err)
	}

	mergedUI := mergeUIPrefs(remoteUI, localUI)
	mergedWS := make(map[string]WorkspaceSnapshot, len(remoteWS)+len(localWS))
	for name, rws := range remoteWS {
		if !includeSecrets {
			rws.SecretValues = nil
		}
		mergedWS[name] = rws
	}
	for name, lws := range localWS {
		if !includeSecrets {
			lws.SecretValues = nil
		}
		if rws, ok := mergedWS[name]; ok {
			mergedWS[name] = mergeWorkspaceSnapshots(lws, rws, includeSecrets)
		} else {
			mergedWS[name] = lws
		}
	}

	activeName, _ := local["activeWorkspace"].(string)
	if activeName == "" {
		activeName, _ = remote["activeWorkspace"].(string)
	}

	doc := map[string]any{
		"version":    1,
		"uiPrefs":    mergedUI,
		"workspaces": mergedWS,
	}
	if activeName != "" {
		doc["activeWorkspace"] = activeName
	}
	normalized, err := toGenericMap(doc)
	if err != nil {
		return nil, nil, err
	}
	summary := map[string]any{
		"workspaces":     len(mergedWS),
		"includeSecrets": includeSecrets,
		"merged":         true,
	}
	return normalized, summary, nil
}

func buildWorkspaceSnapshot(o *ops.Ops, includeSecrets bool) (WorkspaceSnapshot, error) {
	var envs model.Envs
	if loaded, err := o.Store.Envs(); err == nil && loaded != nil {
		envs = *loaded
	}
	if envs.Global == nil {
		envs.Global = map[string]model.EnvVar{}
	}
	if envs.Environments == nil {
		envs.Environments = map[string]map[string]model.EnvVar{}
	}

	secrets := map[string]map[string]string{}
	sanitizedGlobal := make(map[string]model.EnvVar, len(envs.Global))
	for k, v := range envs.Global {
		if v.Secret {
			if includeSecrets && o.Secrets != nil {
				if val, err := o.Secrets.Get(secretScopeGlobal, k); err == nil && val != "" {
					if secrets[secretScopeGlobal] == nil {
						secrets[secretScopeGlobal] = map[string]string{}
					}
					secrets[secretScopeGlobal][k] = val
				}
			}
			sanitizedGlobal[k] = model.EnvVar{Secret: true}
		} else {
			sanitizedGlobal[k] = v
		}
	}
	envs.Global = sanitizedGlobal

	sanitizedEnvs := make(map[string]map[string]model.EnvVar, len(envs.Environments))
	for envName, varsMap := range envs.Environments {
		dst := make(map[string]model.EnvVar, len(varsMap))
		for k, v := range varsMap {
			if v.Secret {
				if includeSecrets && o.Secrets != nil {
					if val, err := o.Secrets.Get(envName, k); err == nil && val != "" {
						if secrets[envName] == nil {
							secrets[envName] = map[string]string{}
						}
						secrets[envName][k] = val
					}
				}
				dst[k] = model.EnvVar{Secret: true}
			} else {
				dst[k] = v
			}
		}
		sanitizedEnvs[envName] = dst
	}
	envs.Environments = sanitizedEnvs

	list, err := o.Store.List()
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	apis := make(map[string]model.API, len(list))
	for _, api := range list {
		apis[api.ID] = api
	}

	snap := WorkspaceSnapshot{
		Envs: envs,
		APIs: apis,
	}
	if includeSecrets && len(secrets) > 0 {
		snap.SecretValues = secrets
	}
	return snap, nil
}

func applyWorkspaceSnapshot(o *ops.Ops, ws WorkspaceSnapshot, includeSecrets bool) (bool, error) {
	changed := false

	// Merge remote envs gently with local envs while updating variables & current env.
	if ws.Envs.Current != "" || len(ws.Envs.Global) > 0 || len(ws.Envs.Environments) > 0 {
		curEnvs, err := o.Store.Envs()
		if err != nil || curEnvs == nil {
			curEnvs = &model.Envs{}
		}
		if curEnvs.Global == nil {
			curEnvs.Global = map[string]model.EnvVar{}
		}
		if curEnvs.Environments == nil {
			curEnvs.Environments = map[string]map[string]model.EnvVar{}
		}
		if ws.Envs.Current != "" {
			curEnvs.Current = ws.Envs.Current
		}
		for k, v := range ws.Envs.Global {
			if v.Secret {
				v.Value = ""
			}
			curEnvs.Global[k] = v
		}
		for envName, envVars := range ws.Envs.Environments {
			if curEnvs.Environments[envName] == nil {
				curEnvs.Environments[envName] = map[string]model.EnvVar{}
			}
			for k, v := range envVars {
				if v.Secret {
					v.Value = ""
				}
				curEnvs.Environments[envName][k] = v
			}
		}
		if err := o.Store.SaveEnvs(curEnvs); err != nil {
			return false, err
		}
		changed = true
	}

	if includeSecrets && len(ws.SecretValues) > 0 && o.Secrets != nil {
		for scope, kv := range ws.SecretValues {
			for k, val := range kv {
				if strings.TrimSpace(val) == "" {
					continue
				}
				if err := o.Secrets.Set(scope, k, val); err == nil {
					changed = true
				}
			}
		}
	}

	for id, remoteAPI := range ws.APIs {
		if remoteAPI.ID == "" {
			remoteAPI.ID = id
		}
		existing, err := o.Store.Load(remoteAPI.ID)
		if err == nil && existing != nil {
			// Keep newer timestamp if local API is strictly fresher than remote snapshot.
			if existing.Meta.UpdatedAt > remoteAPI.Meta.UpdatedAt && existing.Meta.UpdatedAt != "" && remoteAPI.Meta.UpdatedAt != "" {
				continue
			}
		}
		apiCopy := remoteAPI
		actor := apiCopy.Meta.UpdatedBy
		if actor == "" {
			actor = ops.ActorHuman
		}
		if err := o.Store.Save(&apiCopy, actor); err == nil {
			changed = true
		}
	}

	return changed, nil
}

func mergeWorkspaceSnapshots(local, remote WorkspaceSnapshot, includeSecrets bool) WorkspaceSnapshot {
	merged := WorkspaceSnapshot{
		Envs: model.Envs{
			Current:      firstNonEmpty(local.Envs.Current, remote.Envs.Current),
			Global:       make(map[string]model.EnvVar),
			Environments: make(map[string]map[string]model.EnvVar),
		},
		APIs: make(map[string]model.API),
	}

	for k, v := range remote.Envs.Global {
		merged.Envs.Global[k] = v
	}
	for k, v := range local.Envs.Global {
		merged.Envs.Global[k] = v
	}

	for envName, varsMap := range remote.Envs.Environments {
		dst := make(map[string]model.EnvVar, len(varsMap))
		for k, v := range varsMap {
			dst[k] = v
		}
		merged.Envs.Environments[envName] = dst
	}
	for envName, varsMap := range local.Envs.Environments {
		dst := merged.Envs.Environments[envName]
		if dst == nil {
			dst = make(map[string]model.EnvVar, len(varsMap))
		}
		for k, v := range varsMap {
			dst[k] = v
		}
		merged.Envs.Environments[envName] = dst
	}

	for id, r := range remote.APIs {
		merged.APIs[id] = r
	}
	for id, l := range local.APIs {
		if r, ok := merged.APIs[id]; ok {
			if r.Meta.UpdatedAt > l.Meta.UpdatedAt && l.Meta.UpdatedAt != "" {
				continue
			}
		}
		merged.APIs[id] = l
	}

	if includeSecrets {
		secrets := make(map[string]map[string]string)
		for scope, kv := range remote.SecretValues {
			dst := make(map[string]string, len(kv))
			for k, v := range kv {
				dst[k] = v
			}
			secrets[scope] = dst
		}
		for scope, kv := range local.SecretValues {
			dst := secrets[scope]
			if dst == nil {
				dst = make(map[string]string, len(kv))
			}
			for k, v := range kv {
				dst[k] = v
			}
			secrets[scope] = dst
		}
		if len(secrets) > 0 {
			merged.SecretValues = secrets
		}
	}
	return merged
}

func mergeUIPrefs(base, override UIPrefs) UIPrefs {
	out := base
	if override.Theme != "" {
		out.Theme = override.Theme
	}
	if override.Layout != "" {
		out.Layout = override.Layout
	}
	if override.SplitRatio != nil {
		out.SplitRatio = override.SplitRatio
	}
	if override.StackRatio != nil {
		out.StackRatio = override.StackRatio
	}
	if override.ResponseWrap != nil {
		out.ResponseWrap = override.ResponseWrap
	}
	if override.SidebarOpen != nil {
		out.SidebarOpen = override.SidebarOpen
	}
	return out
}

func hasUIPrefs(p UIPrefs) bool {
	return p.Theme != "" || p.Layout != "" || p.SplitRatio != nil || p.StackRatio != nil || p.ResponseWrap != nil || p.SidebarOpen != nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func decodePayload(raw map[string]any) (UIPrefs, map[string]WorkspaceSnapshot, error) {
	if len(raw) == 0 {
		return UIPrefs{}, map[string]WorkspaceSnapshot{}, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return UIPrefs{}, nil, err
	}
	var parsed struct {
		UIPrefs    UIPrefs                      `json:"uiPrefs"`
		Workspaces map[string]WorkspaceSnapshot `json:"workspaces"`
	}
	if err := json.Unmarshal(b, &parsed); err != nil {
		return UIPrefs{}, nil, err
	}
	if parsed.Workspaces == nil {
		parsed.Workspaces = map[string]WorkspaceSnapshot{}
	}
	return parsed.UIPrefs, parsed.Workspaces, nil
}

func toGenericMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}
