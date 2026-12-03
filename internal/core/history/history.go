// Package history keeps an append-only execution log in a local SQLite file.
// The log is disposable: deleting history.db loses nothing but the trail.
package history

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/exec"
	_ "modernc.org/sqlite"
)

// PreviewLimit caps the response snapshot stored per row.
const PreviewLimit = 64 << 10

// FieldChange describes one difference between a derived execution and its
// base saved API. Sensitive values are always redacted before storage.
type FieldChange struct {
	Key  string `json:"key,omitempty"`
	Kind string `json:"kind"` // "added" | "removed" | "changed"
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// RequestDiff captures structured differences against a base saved API.
type RequestDiff struct {
	Method  *FieldChange  `json:"method,omitempty"`
	Host    *FieldChange  `json:"host,omitempty"`
	Path    *FieldChange  `json:"path,omitempty"`
	Query   []FieldChange `json:"query,omitempty"`
	Headers []FieldChange `json:"headers,omitempty"`
	Body    *FieldChange  `json:"body,omitempty"`
	Auth    *FieldChange  `json:"auth,omitempty"`
}

// IsEmpty reports whether no differences were recorded.
func (d *RequestDiff) IsEmpty() bool {
	if d == nil {
		return true
	}
	return d.Method == nil &&
		d.Host == nil &&
		d.Path == nil &&
		len(d.Query) == 0 &&
		len(d.Headers) == 0 &&
		d.Body == nil &&
		d.Auth == nil
}

// Labels returns short category names (e.g. "host", "query", "header") for
// compact summaries in CLI tables and UI badges.
func (d *RequestDiff) Labels() []string {
	if d.IsEmpty() {
		return nil
	}
	var out []string
	if d.Method != nil {
		out = append(out, "method")
	}
	if d.Host != nil {
		out = append(out, "host")
	}
	if d.Path != nil {
		out = append(out, "path")
	}
	if len(d.Query) > 0 {
		out = append(out, "query")
	}
	if len(d.Headers) > 0 {
		out = append(out, "header")
	}
	if d.Body != nil {
		out = append(out, "body")
	}
	if d.Auth != nil {
		out = append(out, "auth")
	}
	return out
}

// Summary returns human-readable one-line descriptions of each change.
func (d *RequestDiff) Summary() []string {
	if d.IsEmpty() {
		return nil
	}
	var out []string
	if d.Method != nil {
		out = append(out, fmt.Sprintf("method: %s -> %s", d.Method.From, d.Method.To))
	}
	if d.Host != nil {
		out = append(out, fmt.Sprintf("host: %s -> %s", d.Host.From, d.Host.To))
	}
	if d.Path != nil {
		out = append(out, fmt.Sprintf("path: %s -> %s", d.Path.From, d.Path.To))
	}
	for _, q := range d.Query {
		out = append(out, formatKVChange("query", q))
	}
	for _, h := range d.Headers {
		out = append(out, formatKVChange("header", h))
	}
	if d.Body != nil {
		out = append(out, formatScalarChange("body", d.Body))
	}
	if d.Auth != nil {
		out = append(out, formatScalarChange("auth", d.Auth))
	}
	return out
}

func formatKVChange(scope string, c FieldChange) string {
	switch c.Kind {
	case "added":
		if c.To != "" {
			return fmt.Sprintf("%s +%s=%s", scope, c.Key, c.To)
		}
		return fmt.Sprintf("%s +%s", scope, c.Key)
	case "removed":
		return fmt.Sprintf("%s -%s", scope, c.Key)
	default:
		if c.From != "" || c.To != "" {
			return fmt.Sprintf("%s ~%s (%s -> %s)", scope, c.Key, c.From, c.To)
		}
		return fmt.Sprintf("%s ~%s", scope, c.Key)
	}
}

func formatScalarChange(scope string, c *FieldChange) string {
	switch c.Kind {
	case "added":
		return fmt.Sprintf("%s added (%s)", scope, c.To)
	case "removed":
		return fmt.Sprintf("%s removed", scope)
	default:
		if c.From != "" && c.To != "" {
			return fmt.Sprintf("%s: %s -> %s", scope, c.From, c.To)
		}
		return scope + " changed"
	}
}

// Log is one execution record.
type Log struct {
	ID              int64               `json:"id"`
	TS              time.Time           `json:"ts"`
	Actor           string              `json:"actor"`
	Env             string              `json:"env"`
	APIID           string              `json:"api_id"`
	DerivedFrom     string              `json:"derived_from,omitempty"`
	RequestDiff     *RequestDiff        `json:"request_diff,omitempty"`
	RequestSnapshot *curlx.Request      `json:"request_snapshot,omitempty"`
	RequestSealed   []byte              `json:"-"`
	HasSecrets      bool                `json:"has_secrets,omitempty"`
	Method          string              `json:"method"`
	URL             string              `json:"url"`
	Status          int                 `json:"status"`
	DurationMS      float64             `json:"duration_ms"`
	Size            int64               `json:"size"`
	Timings         exec.Timings        `json:"timings"`
	RequestHeaders  map[string][]string `json:"request_headers,omitempty"`
	ResponseHeaders map[string][]string `json:"response_headers,omitempty"`
	ResponsePreview string              `json:"response_preview,omitempty"`
	Error           string              `json:"error,omitempty"`
}

// Filter narrows history queries.
type Filter struct {
	Limit     int
	Actor     string
	APIID     string
	AdhocOnly bool
}

// DB is the execution log store.
type DB struct {
	path string
	sql  *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS execution_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts TEXT NOT NULL,
  actor TEXT NOT NULL,
  env TEXT NOT NULL DEFAULT '',
  api_id TEXT NOT NULL DEFAULT '',
  derived_from TEXT NOT NULL DEFAULT '',
  request_diff TEXT NOT NULL DEFAULT '',
  request_snapshot TEXT NOT NULL DEFAULT '',
  request_sealed BLOB,
  has_secrets INTEGER NOT NULL DEFAULT 0,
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
CREATE INDEX IF NOT EXISTS idx_execution_logs_ts ON execution_logs(ts);
`

var migrations = []struct {
	col string
	ddl string
}{
	{"derived_from", `ALTER TABLE execution_logs ADD COLUMN derived_from TEXT NOT NULL DEFAULT ''`},
	{"request_diff", `ALTER TABLE execution_logs ADD COLUMN request_diff TEXT NOT NULL DEFAULT ''`},
	{"request_snapshot", `ALTER TABLE execution_logs ADD COLUMN request_snapshot TEXT NOT NULL DEFAULT ''`},
	{"request_sealed", `ALTER TABLE execution_logs ADD COLUMN request_sealed BLOB`},
	{"has_secrets", `ALTER TABLE execution_logs ADD COLUMN has_secrets INTEGER NOT NULL DEFAULT 0`},
}

// Open creates or opens history.db with owner-only permissions (0600).
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Pre-create with 0600 if missing so the file is never briefly world-readable.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	// SQLite has a single writer; keeping one connection avoids lock churn.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	d := &DB{path: path, sql: db}
	d.tightenPermissions()
	return d, nil
}

func migrate(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(execution_logs)`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var (
			cid      int
			name     string
			colType  string
			notNull  int
			defVal   sql.NullString
			pk       int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defVal, &pk); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, m := range migrations {
		if existing[m.col] {
			continue
		}
		if _, err := db.Exec(m.ddl); err != nil {
			return fmt.Errorf("migrate %s: %w", m.col, err)
		}
	}
	return nil
}

// tightenPermissions restricts history.db and its SQLite sidecar files to 0600.
func (d *DB) tightenPermissions() {
	if d == nil || d.path == "" {
		return
	}
	for _, p := range []string{d.path, d.path + "-wal", d.path + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			_ = os.Chmod(p, 0o600)
		}
	}
}

// Append writes one record and returns its ID.
func (d *DB) Append(l *Log) (int64, error) {
	if l.TS.IsZero() {
		l.TS = time.Now()
	}
	preview := l.ResponsePreview
	if len(preview) > PreviewLimit {
		preview = preview[:PreviewLimit]
	}
	timings := mustJSON(l.Timings)
	reqH := mustJSON(l.RequestHeaders)
	resH := mustJSON(l.ResponseHeaders)
	var diffJSON, snapJSON string
	if l.RequestDiff != nil && !l.RequestDiff.IsEmpty() {
		diffJSON = mustJSON(l.RequestDiff)
	}
	if l.RequestSnapshot != nil {
		snapJSON = mustJSON(l.RequestSnapshot)
	}
	hasSecrets := 0
	if l.HasSecrets {
		hasSecrets = 1
	}

	res, err := d.sql.Exec(
		`INSERT INTO execution_logs
		 (ts, actor, env, api_id, derived_from, request_diff, request_snapshot, request_sealed, has_secrets,
		  method, url, status, duration_ms, size, timings, request_headers, response_headers, response_preview, error)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		l.TS.UTC().Format(time.RFC3339Nano), l.Actor, l.Env, l.APIID, l.DerivedFrom, diffJSON, snapJSON, l.RequestSealed, hasSecrets,
		l.Method, l.URL, l.Status, l.DurationMS, l.Size, timings, reqH, resH, preview, l.Error,
	)
	if err != nil {
		return 0, err
	}
	d.tightenPermissions()
	id, err := res.LastInsertId()
	l.ID = id
	return id, nil
}

const selectCols = `id, ts, actor, env, api_id, derived_from, request_diff, request_snapshot, request_sealed, has_secrets,
	method, url, status, duration_ms, size, timings, request_headers, response_headers, response_preview, error`

// Recent returns the newest records, newest first.
func (d *DB) Recent(limit int) ([]Log, error) {
	return d.List(Filter{Limit: limit})
}

// List returns records matching f, newest first.
func (d *DB) List(f Filter) ([]Log, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	var where []string
	var args []any
	if actor := strings.TrimSpace(f.Actor); actor != "" {
		where = append(where, "LOWER(actor) = LOWER(?)")
		args = append(args, actor)
	}
	if apiID := strings.TrimSpace(f.APIID); apiID != "" {
		where = append(where, "(api_id = ? OR derived_from = ?)")
		args = append(args, apiID, apiID)
	}
	if f.AdhocOnly {
		where = append(where, "api_id = '_adhoc'")
	}
	query := "SELECT " + selectCols + " FROM execution_logs"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scan(rows)
}

// Get loads one record by ID.
func (d *DB) Get(id int64) (*Log, error) {
	rows, err := d.sql.Query("SELECT "+selectCols+" FROM execution_logs WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	logs, err := scan(rows)
	if err != nil {
		return nil, err
	}
	if len(logs) == 0 {
		return nil, fmt.Errorf("no history run #%d", id)
	}
	return &logs[0], nil
}

// Prune keeps only the newest keep rows.
func (d *DB) Prune(keep int) error {
	if keep < 0 {
		return nil
	}
	if keep == 0 {
		_, err := d.sql.Exec(`DELETE FROM execution_logs`)
		return err
	}
	_, err := d.sql.Exec(
		`DELETE FROM execution_logs WHERE id NOT IN (SELECT id FROM execution_logs ORDER BY id DESC LIMIT ?)`, keep)
	return err
}

// LastStatuses maps api_id to the status code of its most recent execution.
func (d *DB) LastStatuses() (map[string]int, error) {
	rows, err := d.sql.Query(
		`SELECT api_id, status FROM execution_logs
		 WHERE id IN (SELECT MAX(id) FROM execution_logs GROUP BY api_id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var status int
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		out[id] = status
	}
	return out, rows.Err()
}

// Checkpoint flushes the SQLite WAL file back into the main database so an
// upcoming restart or bundle swap cannot leave uncheckpointed frames behind.
func (d *DB) Checkpoint() error {
	if d == nil || d.sql == nil {
		return nil
	}
	_, err := d.sql.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// Close checkpoints the WAL and closes the database.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	_ = d.Checkpoint()
	return d.sql.Close()
}

func scan(rows *sql.Rows) ([]Log, error) {
	var out []Log
	for rows.Next() {
		var (
			l                                          Log
			ts, diffJSON, snapJSON, timings, reqH, resH string
			prev, errText                              string
			sealed                                     []byte
			hasSecrets                                 int
		)
		if err := rows.Scan(
			&l.ID, &ts, &l.Actor, &l.Env, &l.APIID, &l.DerivedFrom, &diffJSON, &snapJSON, &sealed, &hasSecrets,
			&l.Method, &l.URL, &l.Status, &l.DurationMS, &l.Size, &timings, &reqH, &resH, &prev, &errText,
		); err != nil {
			return nil, err
		}
		l.TS, _ = time.Parse(time.RFC3339Nano, ts)
		if diffJSON != "" && diffJSON != "{}" {
			var diff RequestDiff
			if err := json.Unmarshal([]byte(diffJSON), &diff); err == nil && !diff.IsEmpty() {
				l.RequestDiff = &diff
			}
		}
		if snapJSON != "" && snapJSON != "{}" {
			var snap curlx.Request
			if err := json.Unmarshal([]byte(snapJSON), &snap); err == nil {
				l.RequestSnapshot = &snap
			}
		}
		if len(sealed) > 0 {
			l.RequestSealed = append([]byte(nil), sealed...)
		}
		l.HasSecrets = hasSecrets != 0
		_ = json.Unmarshal([]byte(timings), &l.Timings)
		_ = json.Unmarshal([]byte(reqH), &l.RequestHeaders)
		_ = json.Unmarshal([]byte(resH), &l.ResponseHeaders)
		l.ResponsePreview = prev
		l.Error = errText
		out = append(out, l)
	}
	return out, rows.Err()
}

func mustJSON(v any) string {
	if v == nil {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Record converts an execution result into a log row.
func Record(res *exec.Result) *Log {
	return &Log{
		TS:              res.StartedAt,
		Actor:           res.Actor,
		Env:             res.Env,
		APIID:           res.APIID,
		Method:          res.Method,
		URL:             res.URL,
		Status:          res.Status,
		DurationMS:      res.DurationMS,
		Size:            res.Size,
		Timings:         res.Timings,
		RequestHeaders:  res.RequestHeaders,
		ResponseHeaders: res.ResponseHeader,
		ResponsePreview: res.BodyText,
		Error:           res.Error,
	}
}
