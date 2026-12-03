package ops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/history"
	"github.com/abcdlsj/hark/internal/core/model"
)

// FormatList renders list rows one per line, token-frugal by design:
//
//	orders/refund  POST  {{base_url}}/v1/orders/refund  [last: 200]
func FormatList(items []ListItem) string {
	if len(items) == 0 {
		return "no apis\n"
	}
	var b strings.Builder
	width := 0
	for _, it := range items {
		if len(it.ID) > width {
			width = len(it.ID)
		}
	}
	for _, it := range items {
		fmt.Fprintf(&b, "%-*s  %-6s  %s", width, it.ID, it.Method, it.URL)
		if it.LastStatus != 0 {
			fmt.Fprintf(&b, "  [last: %d]", it.LastStatus)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// FormatShow renders one API as a compact summary.
func FormatShow(api *model.API) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", api.ID, strings.ToUpper(api.Method))
	fmt.Fprintf(&b, "name: %s\n", api.Name)
	fmt.Fprintf(&b, "url: %s\n", api.URL)
	if q := enabledPairs(api.Query); len(q) > 0 {
		fmt.Fprintf(&b, "query: %s\n", strings.Join(q, "&"))
	}
	hasAuthHeader := false
	for _, kv := range api.Headers {
		if kv.IsEnabled() && strings.EqualFold(kv.Key, "Authorization") {
			hasAuthHeader = true
		}
	}
	if h := enabledPairs(api.Headers); len(h) > 0 {
		b.WriteString("headers:\n")
		for _, kv := range api.Headers {
			if kv.IsEnabled() {
				fmt.Fprintf(&b, "  %s: %s\n", kv.Key, kv.Value)
			}
		}
	}
	if api.Auth.Type != model.AuthNone && !hasAuthHeader {
		fmt.Fprintf(&b, "auth: %s", api.Auth.Type)
		if api.Auth.Type == model.AuthBearer {
			fmt.Fprintf(&b, " (%s)", api.Auth.Token)
		}
		b.WriteByte('\n')
	}
	if api.Body.Type != model.BodyNone {
		fmt.Fprintf(&b, "body: %s (%d B)\n", api.Body.Type, len(api.Body.Content))
	}
	if api.Meta.UpdatedBy != "" {
		fmt.Fprintf(&b, "updated: %s by %s\n", api.Meta.UpdatedAt, api.Meta.UpdatedBy)
	}
	return b.String()
}

// RunSummary is the text form of a completed execution.
func RunSummary(out *RunOutput) string {
	res := out.Result
	var b strings.Builder
	status := fmt.Sprintf("%d %s", res.Status, res.StatusText)
	parts := []string{
		fmt.Sprintf("#%d", out.LogID),
		status,
		humanMS(res.DurationMS),
		humanBytes(res.Size),
	}
	if res.Env != "" {
		parts = append(parts, res.Env)
	}
	if res.Actor != "" {
		parts = append(parts, "caller="+res.Actor)
	}
	if out.Log != nil && out.Log.DerivedFrom != "" {
		tag := "from=" + out.Log.DerivedFrom
		if labels := out.Log.RequestDiff.Labels(); len(labels) > 0 {
			tag += " (" + strings.Join(labels, ", ") + ")"
		}
		parts = append(parts, tag)
	}
	b.WriteString(strings.Join(parts, "  ·  "))
	b.WriteByte('\n')
	b.WriteString(strings.TrimRight(res.BodyText, "\n"))
	b.WriteByte('\n')
	if res.Truncated {
		b.WriteString("(body truncated at 8MB)\n")
	}
	return b.String()
}

// RunJSON is the structured form printed by `hark run --json`. The body is
// capped so a large response cannot flood an agent's context.
func RunJSON(out *RunOutput, fullBodyPath string, truncated bool) ([]byte, error) {
	res := out.Result
	const previewLimit = 4 << 10
	body := res.BodyText
	previewTruncated := false
	if len(body) > previewLimit {
		body = body[:previewLimit]
		previewTruncated = true
	}
	m := map[string]any{
		"run_id":       out.LogID,
		"api_id":       res.APIID,
		"caller":       res.Actor,
		"status":       res.Status,
		"status_text":  res.StatusText,
		"duration_ms":  round2(res.DurationMS),
		"env":          res.Env,
		"size":         res.Size,
		"headers":      pickHeaders(res.ResponseHeader),
		"body_preview": body,
		"truncated":    truncated || previewTruncated,
		"timings":      res.Timings,
	}
	if out.Log != nil {
		if out.Log.DerivedFrom != "" {
			m["derived_from"] = out.Log.DerivedFrom
		}
		if out.Log.RequestDiff != nil && !out.Log.RequestDiff.IsEmpty() {
			m["request_diff"] = out.Log.RequestDiff
		}
		if out.Log.HasSecrets {
			m["has_secrets"] = true
		}
	}
	if fullBodyPath != "" {
		m["body_file"] = fullBodyPath
	}
	if res.Error != "" {
		m["error"] = res.Error
	}
	return marshalPretty(m)
}

// FormatHistoryList renders history rows one per line, token-frugal for agents.
func FormatHistoryList(logs []history.Log) string {
	if len(logs) == 0 {
		return "no history\n"
	}
	var b strings.Builder
	for _, l := range logs {
		ts := l.TS.Local().Format("2006-01-02 15:04:05")
		status := fmt.Sprintf("%3d", l.Status)
		if l.Status == 0 && l.Error != "" {
			status = "ERR"
		}
		origin := l.APIID
		if origin == "" || origin == AdhocID {
			origin = "adhoc"
		}
		if l.DerivedFrom != "" {
			if origin == "adhoc" {
				origin = "adhoc <- " + l.DerivedFrom
			} else if origin != l.DerivedFrom {
				origin += " <- " + l.DerivedFrom
			} else {
				origin += " (modified)"
			}
			if labels := l.RequestDiff.Labels(); len(labels) > 0 {
				origin += ": " + strings.Join(labels, ",")
			}
		}
		fmt.Fprintf(&b, "#%-4d  %s  %s  %6s  %-6s  %s  [%s]  caller=%s",
			l.ID, ts, status, humanMS(l.DurationMS), l.Method, l.URL, origin, l.Actor)
		if l.HasSecrets {
			b.WriteString("  [secrets]")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// FormatHistoryShow renders a detailed view of one history run.
func FormatHistoryShow(l *history.Log, req *curlx.Request, revealed bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "run: #%d\n", l.ID)
	fmt.Fprintf(&b, "time: %s\n", l.TS.Local().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "caller: %s\n", l.Actor)
	if l.Env != "" {
		fmt.Fprintf(&b, "env: %s\n", l.Env)
	}
	origin := l.APIID
	if origin == "" || origin == AdhocID {
		origin = "adhoc"
	}
	fmt.Fprintf(&b, "api: %s\n", origin)
	if l.DerivedFrom != "" {
		fmt.Fprintf(&b, "derived_from: %s\n", l.DerivedFrom)
		if summary := l.RequestDiff.Summary(); len(summary) > 0 {
			b.WriteString("diff:\n")
			for _, line := range summary {
				fmt.Fprintf(&b, "  - %s\n", line)
			}
		}
	}
	fmt.Fprintf(&b, "status: %d  (%s, %s)\n", l.Status, humanMS(l.DurationMS), humanBytes(l.Size))
	if l.Error != "" {
		fmt.Fprintf(&b, "error: %s\n", l.Error)
	}
	if l.HasSecrets && !revealed {
		b.WriteString("secrets: masked (pass --reveal to unmask)\n")
	}
	if req != nil {
		fmt.Fprintf(&b, "\nrequest:\n  %s %s\n", strings.ToUpper(req.Method), req.URL)
		if q := enabledPairs(req.Query); len(q) > 0 {
			fmt.Fprintf(&b, "  query: %s\n", strings.Join(q, "&"))
		}
		if h := enabledPairs(req.Headers); len(h) > 0 {
			b.WriteString("  headers:\n")
			for _, kv := range req.Headers {
				if kv.IsEnabled() {
					fmt.Fprintf(&b, "    %s: %s\n", kv.Key, kv.Value)
				}
			}
		}
		if req.Auth.Type != "" && req.Auth.Type != model.AuthNone {
			fmt.Fprintf(&b, "  auth: %s", req.Auth.Type)
			if req.Auth.Type == model.AuthBearer && req.Auth.Token != "" {
				fmt.Fprintf(&b, " (%s)", req.Auth.Token)
			}
			b.WriteByte('\n')
		}
		if req.Body.Type != "" && req.Body.Type != model.BodyNone && req.Body.Content != "" {
			preview := req.Body.Content
			if len(preview) > 1024 {
				preview = preview[:1024] + "...(truncated)"
			}
			fmt.Fprintf(&b, "  body (%s, %d B):\n    %s\n", req.Body.Type, len(req.Body.Content), preview)
		}
	}
	if l.ResponsePreview != "" {
		preview := strings.TrimRight(l.ResponsePreview, "\n")
		if len(preview) > 2048 {
			preview = preview[:2048] + "\n...(truncated)"
		}
		fmt.Fprintf(&b, "\nresponse:\n%s\n", preview)
	}
	return b.String()
}

func marshalPretty(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pickHeaders keeps the headers agents actually reason about.
func pickHeaders(h map[string][]string) map[string]string {
	want := []string{"Content-Type", "Content-Length", "Location", "X-Request-Id", "Retry-After", "Date", "Server"}
	out := map[string]string{}
	for _, k := range want {
		for hk, hv := range h {
			if strings.EqualFold(hk, k) && len(hv) > 0 {
				out[k] = hv[0]
			}
		}
	}
	return out
}

func enabledPairs(rows []model.KV) []string {
	var out []string
	for _, kv := range rows {
		if kv.IsEnabled() && kv.Key != "" {
			if kv.Value == "" {
				out = append(out, kv.Key)
				continue
			}
			out = append(out, kv.Key+"="+kv.Value)
		}
	}
	return out
}

func humanMS(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.2fs", v/1000)
	}
	return fmt.Sprintf("%.0fms", v)
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.2f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
