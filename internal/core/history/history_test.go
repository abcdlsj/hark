package history

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abcdlsj/hark/internal/core/exec"
)

func open(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAppendRecentGetPrune(t *testing.T) {
	db := open(t)

	first := &Log{
		TS: time.Now().Add(-time.Minute), Actor: "agent", Env: "staging",
		APIID: "orders/refund", Method: "POST", URL: "https://x.dev/refund",
		Status: 200, DurationMS: 118, Size: 12,
		Timings:         exec.Timings{DNS: 1, TCP: 2, TLS: 3, TTFB: 100, Download: 12},
		ResponsePreview: `{"ok":true}`,
	}
	id, err := db.Append(first)
	if err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatal("expected an id")
	}

	if _, err := db.Append(&Log{TS: time.Now(), Actor: "human", APIID: "orders/list", Method: "GET", Status: 500}); err != nil {
		t.Fatal(err)
	}

	recent, err := db.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 {
		t.Fatalf("rows = %d", len(recent))
	}
	if recent[0].Actor != "human" {
		t.Fatalf("newest first broken: %#v", recent)
	}

	got, err := db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.APIID != "orders/refund" || got.Timings.TTFB != 100 {
		t.Fatalf("round trip lost data: %#v", got)
	}
	if got.TS.IsZero() {
		t.Fatal("timestamp not parsed")
	}

	statuses, err := db.LastStatuses()
	if err != nil {
		t.Fatal(err)
	}
	if statuses["orders/refund"] != 200 || statuses["orders/list"] != 500 {
		t.Fatalf("statuses = %#v", statuses)
	}

	if err := db.Prune(1); err != nil {
		t.Fatal(err)
	}
	recent, _ = db.Recent(10)
	if len(recent) != 1 {
		t.Fatalf("prune kept %d rows", len(recent))
	}
}

func TestPreviewIsCapped(t *testing.T) {
	db := open(t)
	big := strings.Repeat("a", PreviewLimit+100)
	if _, err := db.Append(&Log{ResponsePreview: big, APIID: "x"}); err != nil {
		t.Fatal(err)
	}
	recent, err := db.Recent(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent[0].ResponsePreview) != PreviewLimit {
		t.Fatalf("preview length = %d", len(recent[0].ResponsePreview))
	}
}

func TestGetMissing(t *testing.T) {
	db := open(t)
	if _, err := db.Get(42); err == nil {
		t.Fatal("expected an error")
	}
}

func TestPermissionsAndLegacyMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	// Simulate a legacy v0.2.5 database without the new columns.
	rawDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE execution_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts TEXT NOT NULL,
			actor TEXT NOT NULL,
			env TEXT NOT NULL DEFAULT '',
			api_id TEXT NOT NULL DEFAULT '',
			method TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			status INTEGER NOT NULL DEFAULT 0,
			duration_ms REAL NOT NULL DEFAULT 0,
			size INTEGER NOT NULL DEFAULT 0,
			timings TEXT NOT NULL DEFAULT '{}',
			request_headers TEXT NOT NULL DEFAULT '{}',
			response_headers TEXT NOT NULL DEFAULT '{}',
			response_preview TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO execution_logs (ts, actor, api_id, method, url, status)
		VALUES ('2026-01-01T00:00:00Z', 'agent', 'legacy/op', 'GET', 'https://example.com', 200);
	`)
	rawDB.Close()
	if err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open migrated db: %v", err)
	}
	defer db.Close()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions on history.db, got %o", perm)
	}

	// Legacy row still readable.
	legacy, err := db.Get(1)
	if err != nil {
		t.Fatalf("Get legacy row: %v", err)
	}
	if legacy.APIID != "legacy/op" {
		t.Fatalf("legacy api_id = %q", legacy.APIID)
	}

	// New row with derived_from + diff + filter works.
	_, err = db.Append(&Log{
		Actor:       "codex",
		APIID:       "_adhoc",
		DerivedFrom: "tab/v2",
		RequestDiff: &RequestDiff{Host: &FieldChange{Kind: "changed", From: "a.dev", To: "b.dev"}},
		HasSecrets:  true,
		Method:      "POST",
		URL:         "https://b.dev/v2",
		Status:      201,
	})
	if err != nil {
		t.Fatalf("Append new row: %v", err)
	}

	byCaller, err := db.List(Filter{Actor: "codex"})
	if err != nil || len(byCaller) != 1 || byCaller[0].DerivedFrom != "tab/v2" {
		t.Fatalf("List by caller = %#v, err=%v", byCaller, err)
	}
	byAPI, err := db.List(Filter{APIID: "tab/v2"})
	if err != nil || len(byAPI) != 1 {
		t.Fatalf("List by derived_from api = %#v, err=%v", byAPI, err)
	}
	adhoc, err := db.List(Filter{AdhocOnly: true})
	if err != nil || len(adhoc) != 1 {
		t.Fatalf("List adhoc = %#v, err=%v", adhoc, err)
	}
}
