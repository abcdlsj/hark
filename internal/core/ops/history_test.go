package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abcdlsj/hark/internal/core/history"
	"github.com/abcdlsj/hark/internal/core/secret"
)

func TestAdhocHistorySecretsMaskRevealRerunAndSave(t *testing.T) {
	var seenAuth atomic.Value
	var seenAPIKey atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		seenAPIKey.Store(r.URL.Query().Get("api_key"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	root := t.TempDir()
	o, err := New(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	o.Secrets = secret.NewMemory(root)

	curlCmd := "curl -X POST '" + srv.URL + "/v1/me?api_key=raw-query-secret&page=1' -H 'Authorization: Bearer sk-live-9999' -H 'X-Trace: abc' -d '{\"hello\":\"world\"}'"
	out, err := o.Run(context.Background(), RunParams{
		Curl:  curlCmd,
		Actor: "codex",
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.LogID <= 0 {
		t.Fatalf("expected positive LogID, got %d", out.LogID)
	}
	if out.Log.Actor != "codex" {
		t.Fatalf("expected caller codex, got %q", out.Log.Actor)
	}
	if !out.Log.HasSecrets {
		t.Fatal("expected HasSecrets=true for hardcoded Bearer + api_key")
	}

	// Saved APIs list must remain clean (unpolluted by adhoc run).
	apis, err := o.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(apis) != 0 {
		t.Fatalf("adhoc run polluted saved APIs: %#v", apis)
	}

	// Default HistoryGet masks secrets everywhere.
	logRow, maskedReq, err := o.HistoryGet(out.LogID, false)
	if err != nil {
		t.Fatalf("HistoryGet masked: %v", err)
	}
	if strings.Contains(logRow.URL, "raw-query-secret") {
		t.Fatalf("log URL leaked secret: %s", logRow.URL)
	}
	maskedCurl, err := o.HistoryExportCurl(out.LogID, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(maskedCurl, "sk-live-9999") || strings.Contains(maskedCurl, "raw-query-secret") {
		t.Fatalf("masked cURL leaked secret:\n%s", maskedCurl)
	}
	if !strings.Contains(maskedCurl, "Bearer [REDACTED]") {
		t.Fatalf("expected Bearer [REDACTED] in masked cURL:\n%s", maskedCurl)
	}
	if maskedReq == nil || maskedReq.Body.Content == "" {
		t.Fatalf("masked request lost body: %#v", maskedReq)
	}

	// Explicit reveal unseals original secrets.
	_, revealedReq, err := o.HistoryGet(out.LogID, true)
	if err != nil {
		t.Fatalf("HistoryGet reveal: %v", err)
	}
	revealedCurl, err := o.HistoryExportCurl(out.LogID, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(revealedCurl, "sk-live-9999") || !strings.Contains(revealedCurl, "raw-query-secret") {
		t.Fatalf("revealed cURL missing secrets:\n%s", revealedCurl)
	}
	if revealedReq.Body.Content != `{"hello":"world"}` {
		t.Fatalf("revealed body mismatch: %q", revealedReq.Body.Content)
	}

	// Rerun sends real unmasked secrets and creates a second history row.
	seenAuth.Store("")
	seenAPIKey.Store("")
	rerunOut, err := o.HistoryRerun(context.Background(), RerunParams{
		RunID: out.LogID,
		Actor: "claude",
	})
	if err != nil {
		t.Fatalf("HistoryRerun: %v", err)
	}
	if rerunOut.LogID == out.LogID {
		t.Fatal("rerun should create a new history row")
	}
	if got := seenAuth.Load().(string); got != "Bearer sk-live-9999" {
		t.Fatalf("rerun Authorization = %q, want Bearer sk-live-9999", got)
	}
	if got := seenAPIKey.Load().(string); got != "raw-query-secret" {
		t.Fatalf("rerun api_key = %q, want raw-query-secret", got)
	}

	// Promote run to a saved API via HistorySave.
	saveRes, err := o.HistorySave(HistorySaveParams{
		RunID:   out.LogID,
		APIID:   "users/me",
		Name:    "Current User",
		AutoVar: true,
		Actor:   "human",
	})
	if err != nil {
		t.Fatalf("HistorySave: %v", err)
	}
	if saveRes.API.ID != "users/me" || saveRes.API.Method != "POST" {
		t.Fatalf("saved API = %#v", saveRes.API)
	}
	if saveRes.NewToken == "" {
		t.Fatal("expected plaintext token warning on HistorySave")
	}
}

func TestDerivedFromAndDiffTracking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tabs":[]}`))
	}))
	defer srv.Close()

	root := t.TempDir()
	o, err := New(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	o.Secrets = secret.NewMemory(root)

	// Save base API tab/v2.
	_, err = o.Save(SaveParams{
		ID:    "tab/v2",
		Curl:  "curl -X GET 'https://prod.example.com/v2/tabs?limit=10' -H 'X-Region: us' -H 'Authorization: Bearer old-token'",
		Actor: "human",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Agent runs a modified one-off curl derived from tab/v2.
	out, err := o.Run(context.Background(), RunParams{
		Curl:        "curl -X GET '" + srv.URL + "/v2/tabs?limit=25&debug=1' -H 'X-Region: eu' -H 'Authorization: Bearer new-secret' -H 'X-Test: 1'",
		DerivedFrom: "tab/v2",
		Actor:       "codex",
	})
	if err != nil {
		t.Fatalf("Run derived: %v", err)
	}
	if out.Log.DerivedFrom != "tab/v2" {
		t.Fatalf("derived_from = %q, want tab/v2", out.Log.DerivedFrom)
	}
	diff := out.Log.RequestDiff
	if diff == nil || diff.Host == nil {
		t.Fatalf("expected host diff, got %#v", diff)
	}
	if len(diff.Query) < 2 {
		t.Fatalf("expected query diffs (limit changed, debug added), got %#v", diff.Query)
	}
	// Ensure sensitive Authorization header diff is masked.
	for _, h := range diff.Headers {
		if strings.EqualFold(h.Key, "Authorization") {
			if strings.Contains(h.From, "old-token") || strings.Contains(h.To, "new-secret") {
				t.Fatalf("diff leaked secret token: %#v", h)
			}
		}
	}

	// Filter by api_id finds derived runs too.
	logs, err := o.HistoryList(history.Filter{APIID: "tab/v2"})
	if err != nil || len(logs) != 1 {
		t.Fatalf("HistoryList(tab/v2) = %d, err=%v", len(logs), err)
	}
}

type panicSecretBackend struct{ t *testing.T }

func (p panicSecretBackend) Get(service, account string) (string, error) {
	p.t.Fatalf("unexpected keychain Get(%q, %q) for non-secret request", service, account)
	return "", nil
}
func (p panicSecretBackend) Set(service, account, value string) error {
	p.t.Fatalf("unexpected keychain Set(%q, %q) for non-secret request", service, account)
	return nil
}
func (p panicSecretBackend) Delete(service, account string) error {
	p.t.Fatalf("unexpected keychain Delete(%q, %q) for non-secret request", service, account)
	return nil
}

func TestRunWithoutSecretsDoesNotTouchKeychain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	root := t.TempDir()
	o, err := New(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	o.Secrets = secret.NewWithBackend(root, panicSecretBackend{t: t})

	out, err := o.Run(context.Background(), RunParams{
		Curl:  "curl -X GET '" + srv.URL + "/v1/ping?page=1' -H 'X-Trace: abc'",
		Actor: "human",
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Log.HasSecrets {
		t.Fatal("expected HasSecrets=false")
	}
	if len(out.Log.RequestSealed) != 0 {
		t.Fatalf("expected empty RequestSealed for non-secret run, got %d bytes", len(out.Log.RequestSealed))
	}
	_, req, err := o.HistoryGet(out.LogID, true)
	if err != nil || req == nil || req.URL == "" {
		t.Fatalf("HistoryGet(reveal=true) for non-secret run failed: req=%#v err=%v", req, err)
	}
	rerunOut, err := o.HistoryRerun(context.Background(), RerunParams{
		RunID: out.LogID,
		Actor: "human",
	})
	if err != nil || rerunOut.LogID <= out.LogID {
		t.Fatalf("HistoryRerun for non-secret run failed: out=%#v err=%v", rerunOut, err)
	}
}
