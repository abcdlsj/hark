package exec

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/vars"
)

func basicAuth(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}

// RedactedPlaceholder replaces literal sensitive values in masked snapshots.
const RedactedPlaceholder = "[REDACTED]"

// redactionMarker is what a leaked keychain variable becomes.
const redactionMarker = "[REDACTED:"

func redactString(s string, r *vars.Resolver) string {
	return string(redactBytes([]byte(s), r))
}

func redactBytes(b []byte, r *vars.Resolver) []byte {
	if r == nil {
		return b
	}
	secrets := r.UsedSecrets()
	if len(secrets) == 0 {
		return b
	}
	// Longest first so an overlapping shorter secret cannot break a longer one.
	values := make([]string, 0, len(secrets))
	for v := range secrets {
		if v != "" {
			values = append(values, v)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	out := b
	for _, v := range values {
		out = []byte(strings.ReplaceAll(string(out), v, redactionMarker+secrets[v]+"]"))
	}
	return out
}

// collectLiteralSecrets extracts raw sensitive values from headers, query
// params, and auth so response previews from echo servers cannot leak them.
func collectLiteralSecrets(req *curlx.Request, resolvedHeaders http.Header, resolvedURL *url.URL) []string {
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if len(v) < 4 || isPurePlaceholder(v) {
			return
		}
		seen[v] = true
	}
	for k, vals := range resolvedHeaders {
		if !IsSensitiveHeader(k) {
			continue
		}
		lower := strings.ToLower(strings.TrimSpace(k))
		for _, v := range vals {
			if lower == "authorization" || lower == "proxy-authorization" {
				if _, rest, ok := strings.Cut(strings.TrimSpace(v), " "); ok {
					add(rest)
					continue
				}
			}
			add(v)
		}
	}
	if resolvedURL != nil {
		for k, vals := range resolvedURL.Query() {
			if !IsSensitiveQueryKey(k) {
				continue
			}
			for _, v := range vals {
				add(v)
			}
		}
	}
	if req != nil {
		switch req.Auth.Type {
		case model.AuthBearer:
			add(req.Auth.Token)
		case model.AuthBasic:
			add(req.Auth.Password)
		}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func redactLiterals(b []byte, literals []string) []byte {
	if len(literals) == 0 || len(b) == 0 {
		return b
	}
	s := string(b)
	for _, lit := range literals {
		s = strings.ReplaceAll(s, lit, RedactedPlaceholder)
	}
	return []byte(s)
}

func redactHeaders(h http.Header, r *vars.Resolver) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, values := range h {
		clean := make([]string, len(values))
		for i, v := range values {
			val := redactString(v, r)
			if IsSensitiveHeader(k) {
				val, _ = MaskHeaderValue(k, val)
			}
			clean[i] = val
		}
		out[k] = clean
	}
	return out
}

// IsSensitiveHeader reports whether a header name commonly carries credentials.
func IsSensitiveHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "authorization", "proxy-authorization", "cookie", "set-cookie",
		"x-api-key", "api-key", "apikey", "x-auth-token", "x-access-token",
		"x-secret-key", "x-csrf-token", "x-xsrf-token", "x-session-token":
		return true
	}
	for _, needle := range []string{"token", "secret", "api-key", "apikey", "password", "credential", "cookie"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// IsSensitiveQueryKey reports whether a query parameter key commonly carries credentials.
func IsSensitiveQueryKey(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "token", "access_token", "refresh_token", "id_token", "api_key", "apikey",
		"key", "secret", "client_secret", "password", "passwd", "auth", "signature", "sig":
		return true
	}
	for _, needle := range []string{"token", "secret", "api_key", "apikey", "password", "passwd"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// isPurePlaceholder reports whether val is already a {{placeholder}} or redacted marker.
func isPurePlaceholder(val string) bool {
	s := strings.TrimSpace(val)
	if s == "" {
		return true
	}
	if strings.Contains(s, redactionMarker) || s == RedactedPlaceholder {
		return true
	}
	return strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}")
}

// MaskHeaderValue masks a sensitive header value while preserving auth schemes
// such as "Bearer" or "Basic" and {{placeholder}} references.
func MaskHeaderValue(name, val string) (string, bool) {
	if !IsSensitiveHeader(name) {
		return val, false
	}
	trimmed := strings.TrimSpace(val)
	if trimmed == "" || isPurePlaceholder(trimmed) {
		return val, false
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "authorization" || lower == "proxy-authorization" {
		if scheme, rest, ok := strings.Cut(trimmed, " "); ok && scheme != "" {
			if isPurePlaceholder(rest) {
				return val, false
			}
			return scheme + " " + RedactedPlaceholder, true
		}
	}
	return RedactedPlaceholder, true
}

// MaskQueryValue masks a sensitive query parameter value unless it is a placeholder.
func MaskQueryValue(key, val string) (string, bool) {
	if !IsSensitiveQueryKey(key) {
		return val, false
	}
	if isPurePlaceholder(val) {
		return val, false
	}
	return RedactedPlaceholder, true
}

// MaskURL redacts sensitive query parameters embedded in a URL string.
func MaskURL(raw string) (string, bool) {
	if !strings.Contains(raw, "?") {
		return raw, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw, false
	}
	parts := strings.Split(u.RawQuery, "&")
	changed := false
	for i, p := range parts {
		if p == "" {
			continue
		}
		k, v, hasEq := strings.Cut(p, "=")
		if !hasEq {
			continue
		}
		unescKey, err := url.QueryUnescape(k)
		if err != nil {
			unescKey = k
		}
		unescVal, err := url.QueryUnescape(v)
		if err != nil {
			unescVal = v
		}
		if masked, ok := MaskQueryValue(unescKey, unescVal); ok {
			parts[i] = k + "=" + masked
			changed = true
		}
	}
	if !changed {
		return raw, false
	}
	u.RawQuery = strings.Join(parts, "&")
	return u.String(), true
}

// MaskRequest returns a deep copy of req with all resolved secrets and literal
// sensitive headers, query parameters, and auth credentials redacted. The bool
// reports whether any sensitive value was detected or redacted.
func MaskRequest(req *curlx.Request, r *vars.Resolver) (*curlx.Request, bool) {
	if req == nil {
		return nil, false
	}
	hasSecrets := r != nil && len(r.UsedSecrets()) > 0
	out := &curlx.Request{
		Method:   strings.ToUpper(strings.TrimSpace(req.Method)),
		URL:      redactString(req.URL, r),
		Body:     model.Body{Type: req.Body.Type, Content: redactString(req.Body.Content, r)},
		Auth:     req.Auth,
		Insecure: req.Insecure,
		Resolve:  req.Resolve,
	}
	if out.Method == "" {
		out.Method = "GET"
	}
	if maskedURL, ok := MaskURL(out.URL); ok {
		out.URL = maskedURL
		hasSecrets = true
	}
	if len(req.Query) > 0 {
		out.Query = make([]model.KV, len(req.Query))
		for i, kv := range req.Query {
			v := redactString(kv.Value, r)
			if mv, ok := MaskQueryValue(kv.Key, v); ok {
				v = mv
				hasSecrets = true
			}
			var en *bool
			if kv.Enabled != nil {
				b := *kv.Enabled
				en = &b
			}
			out.Query[i] = model.KV{Key: kv.Key, Value: v, Enabled: en}
		}
	}
	if len(req.Headers) > 0 {
		out.Headers = make([]model.KV, len(req.Headers))
		for i, kv := range req.Headers {
			v := redactString(kv.Value, r)
			if mv, ok := MaskHeaderValue(kv.Key, v); ok {
				v = mv
				hasSecrets = true
			}
			var en *bool
			if kv.Enabled != nil {
				b := *kv.Enabled
				en = &b
			}
			out.Headers[i] = model.KV{Key: kv.Key, Value: v, Enabled: en}
		}
	}
	switch out.Auth.Type {
	case model.AuthBearer:
		tok := redactString(out.Auth.Token, r)
		if !isPurePlaceholder(tok) {
			tok = RedactedPlaceholder
			hasSecrets = true
		}
		out.Auth.Token = tok
	case model.AuthBasic:
		pass := redactString(out.Auth.Password, r)
		if !isPurePlaceholder(pass) {
			pass = RedactedPlaceholder
			hasSecrets = true
		}
		out.Auth.Password = pass
	}
	return out, hasSecrets
}
