package accounts

import (
	"context"
	"testing"

	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/ops"
	"github.com/abcdlsj/hark/internal/core/secret"
)

type testProvider struct {
	o          *ops.Ops
	lastUI     UIPrefs
	notifiedWS bool
}

func (p *testProvider) CurrentOps() *ops.Ops { return p.o }
func (p *testProvider) NotifySynced(ui UIPrefs, wsChanged bool) {
	p.lastUI = ui
	p.notifiedWS = wsChanged
}

func TestHarkAdapterBuildApplyMergeRespectsIncludeSecrets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARK_NO_KEYCHAIN", "1")

	wsDir := t.TempDir()
	cfgDir := t.TempDir()

	o, err := ops.New(wsDir, nil, nil)
	if err != nil {
		t.Fatalf("ops.New: %v", err)
	}
	o.Secrets = secret.NewMemory(wsDir)
	defer o.Close()

	if err := o.SetVar("global", "BASE_URL", "https://api.example.com", false); err != nil {
		t.Fatal(err)
	}
	if err := o.SetVar("global", "API_TOKEN", "super-secret-value", true); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Save(ops.SaveParams{
		ID: "users/list",
		API: &model.API{
			ID:     "users/list",
			Name:   "List users",
			Method: "GET",
			URL:    "{{BASE_URL}}/users",
		},
	}); err != nil {
		t.Fatal(err)
	}

	prov := &testProvider{o: o}
	adapter := NewAdapter(cfgDir, prov)
	if err := adapter.SaveUIPrefs(UIPrefs{Theme: "dark", Layout: "stack"}); err != nil {
		t.Fatal(err)
	}

	// Default includeSecrets=false must never leak secret values into payload.
	noSecPayload, _, err := adapter.BuildPayload(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	wsMap := noSecPayload["workspaces"].(map[string]any)[o.WorkspaceName()].(map[string]any)
	if _, hasSecrets := wsMap["secretValues"]; hasSecrets {
		t.Fatalf("secretValues leaked when includeSecrets=false: %#v", wsMap)
	}

	// Opt-in includeSecrets=true captures secret value explicitly.
	secPayload, _, err := adapter.BuildPayload(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	wsSecMap := secPayload["workspaces"].(map[string]any)[o.WorkspaceName()].(map[string]any)
	secVals := wsSecMap["secretValues"].(map[string]any)["global"].(map[string]any)
	if secVals["API_TOKEN"] != "super-secret-value" {
		t.Fatalf("expected secret value in payload when includeSecrets=true, got %#v", secVals)
	}

	// Applying a remote workspace update onto another workspace instance with the same workspace name.
	remote := map[string]any{
		"version": 1,
		"uiPrefs": map[string]any{
			"theme": "light",
		},
		"workspaces": map[string]any{
			o.WorkspaceName(): map[string]any{
				"envs": map[string]any{
					"current": "prod",
					"global": map[string]any{
						"REMOTE_FLAG": map[string]any{"value": "enabled"},
					},
				},
				"apis": map[string]any{
					"health/check": map[string]any{
						"id":     "health/check",
						"name":   "Health Check",
						"method": "GET",
						"url":    "https://api.example.com/health",
					},
				},
				"secretValues": map[string]any{
					"global": map[string]any{
						"API_TOKEN": "rotated-secret",
					},
				},
			},
		},
	}

	if err := adapter.ApplyPayload(context.Background(), remote, true); err != nil {
		t.Fatal(err)
	}
	if prov.lastUI.Theme != "light" || prov.lastUI.Layout != "stack" || !prov.notifiedWS {
		t.Fatalf("unexpected NotifySynced state: ui=%+v ws=%v", prov.lastUI, prov.notifiedWS)
	}
	loadedAPI, err := o.Show("health/check")
	if err != nil || loadedAPI.URL != "https://api.example.com/health" {
		t.Fatalf("remote API not applied: %+v err=%v", loadedAPI, err)
	}
	secretGot, err := o.Secrets.Get("global", "API_TOKEN")
	if err != nil || secretGot != "rotated-secret" {
		t.Fatalf("expected rotated secret applied, got (%q, %v)", secretGot, err)
	}

	// Conflict merge keeps both local and remote APIs without dropping either.
	merged, _, err := adapter.MergePayload(context.Background(), noSecPayload, remote, false)
	if err != nil {
		t.Fatal(err)
	}
	mergedWS := merged["workspaces"].(map[string]any)[o.WorkspaceName()].(map[string]any)
	mergedAPIs := mergedWS["apis"].(map[string]any)
	if _, ok := mergedAPIs["users/list"]; !ok {
		t.Fatalf("merge dropped local API users/list")
	}
	if _, ok := mergedAPIs["health/check"]; !ok {
		t.Fatalf("merge dropped remote API health/check")
	}
}
