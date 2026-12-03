package ops

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/exec"
	"github.com/abcdlsj/hark/internal/core/history"
	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/vars"
)

// DiffRequest compares an executed request against its base saved API and
// returns a structured, redacted RequestDiff (or nil if identical).
func DiffRequest(base *model.API, actual *curlx.Request, r *vars.Resolver) *history.RequestDiff {
	if base == nil || actual == nil {
		return nil
	}
	diff := &history.RequestDiff{}

	baseMethod := strings.ToUpper(strings.TrimSpace(base.Method))
	if baseMethod == "" {
		baseMethod = "GET"
	}
	actualMethod := strings.ToUpper(strings.TrimSpace(actual.Method))
	if actualMethod == "" {
		actualMethod = "GET"
	}
	if baseMethod != actualMethod {
		diff.Method = &history.FieldChange{Kind: "changed", From: baseMethod, To: actualMethod}
	}

	resolveStr := func(s string) string {
		if r == nil {
			return s
		}
		out, _ := r.Render(s)
		return out
	}

	// Compare URL host, path, and embedded query parameters.
	baseURLStr := resolveStr(base.URL)
	actualURLStr := resolveStr(actual.URL)
	baseU, baseErr := url.Parse(baseURLStr)
	actualU, actualErr := url.Parse(actualURLStr)

	if baseErr == nil && actualErr == nil && baseU.Host != "" && actualU.Host != "" {
		if !strings.EqualFold(baseU.Host, actualU.Host) || !strings.EqualFold(baseU.Scheme, actualU.Scheme) {
			diff.Host = &history.FieldChange{
				Kind: "changed",
				From: baseU.Host,
				To:   actualU.Host,
			}
		}
		bp := baseU.Path
		ap := actualU.Path
		if bp == "" {
			bp = "/"
		}
		if ap == "" {
			ap = "/"
		}
		if bp != ap {
			diff.Path = &history.FieldChange{Kind: "changed", From: bp, To: ap}
		}
	} else if base.URL != actual.URL {
		diff.Path = &history.FieldChange{Kind: "changed", From: maskURLSafe(base.URL), To: maskURLSafe(actual.URL)}
	}

	// Merge query params from URL + explicit Query table on both sides.
	baseQuery := collectQuery(baseU, base.Query, resolveStr)
	actualQuery := collectQuery(actualU, actual.Query, resolveStr)
	diff.Query = diffKVMap(baseQuery, actualQuery, false, func(k, v string) string {
		if mv, ok := exec.MaskQueryValue(k, v); ok {
			return mv
		}
		return v
	})

	// Compare headers (case-insensitive keys).
	baseHeaders := collectHeaders(base.Headers, resolveStr)
	actualHeaders := collectHeaders(actual.Headers, resolveStr)
	diff.Headers = diffKVMap(baseHeaders, actualHeaders, true, func(k, v string) string {
		if mv, ok := exec.MaskHeaderValue(k, v); ok {
			return mv
		}
		return v
	})

	// Compare body.
	bType := normalizeBodyType(base.Body.Type)
	aType := normalizeBodyType(actual.Body.Type)
	bContent := strings.TrimSpace(resolveStr(base.Body.Content))
	aContent := strings.TrimSpace(resolveStr(actual.Body.Content))
	if bType != aType || bContent != aContent {
		switch {
		case bType == model.BodyNone && aType != model.BodyNone:
			diff.Body = &history.FieldChange{Kind: "added", To: fmt.Sprintf("%s (%d B)", aType, len(aContent))}
		case bType != model.BodyNone && aType == model.BodyNone:
			diff.Body = &history.FieldChange{Kind: "removed", From: fmt.Sprintf("%s (%d B)", bType, len(bContent))}
		default:
			diff.Body = &history.FieldChange{
				Kind: "changed",
				From: fmt.Sprintf("%s (%d B)", bType, len(bContent)),
				To:   fmt.Sprintf("%s (%d B)", aType, len(aContent)),
			}
		}
	}

	// Compare auth (never store raw tokens).
	bAuth := normalizeAuthType(base.Auth.Type)
	aAuth := normalizeAuthType(actual.Auth.Type)
	if bAuth != aAuth || !authEqual(base.Auth, actual.Auth, resolveStr) {
		switch {
		case bAuth == model.AuthNone && aAuth != model.AuthNone:
			diff.Auth = &history.FieldChange{Kind: "added", To: aAuth}
		case bAuth != model.AuthNone && aAuth == model.AuthNone:
			diff.Auth = &history.FieldChange{Kind: "removed", From: bAuth}
		default:
			diff.Auth = &history.FieldChange{Kind: "changed", From: bAuth, To: aAuth}
		}
	}

	if diff.IsEmpty() {
		return nil
	}
	return diff
}

func maskURLSafe(raw string) string {
	m, _ := exec.MaskURL(raw)
	return m
}

func collectQuery(u *url.URL, rows []model.KV, resolve func(string) string) map[string]kvEntry {
	out := map[string]kvEntry{}
	if u != nil && u.RawQuery != "" {
		for k, vals := range u.Query() {
			out[k] = kvEntry{key: k, val: strings.Join(vals, ",")}
		}
	}
	for _, kv := range rows {
		if !kv.IsEnabled() || strings.TrimSpace(kv.Key) == "" {
			continue
		}
		k := strings.TrimSpace(kv.Key)
		out[k] = kvEntry{key: k, val: resolve(kv.Value)}
	}
	return out
}

func collectHeaders(rows []model.KV, resolve func(string) string) map[string]kvEntry {
	out := map[string]kvEntry{}
	for _, kv := range rows {
		if !kv.IsEnabled() || strings.TrimSpace(kv.Key) == "" {
			continue
		}
		k := strings.TrimSpace(kv.Key)
		out[strings.ToLower(k)] = kvEntry{key: k, val: resolve(kv.Value)}
	}
	return out
}

type kvEntry struct {
	key string
	val string
}

func diffKVMap(base, actual map[string]kvEntry, caseInsensitive bool, mask func(k, v string) string) []history.FieldChange {
	keys := make([]string, 0, len(base)+len(actual))
	seen := map[string]bool{}
	for k := range base {
		seen[k] = true
		keys = append(keys, k)
	}
	for k := range actual {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var changes []history.FieldChange
	for _, k := range keys {
		b, inB := base[k]
		a, inA := actual[k]
		switch {
		case !inB && inA:
			changes = append(changes, history.FieldChange{
				Key:  a.key,
				Kind: "added",
				To:   mask(a.key, a.val),
			})
		case inB && !inA:
			changes = append(changes, history.FieldChange{
				Key:  b.key,
				Kind: "removed",
				From: mask(b.key, b.val),
			})
		case inB && inA:
			if b.val != a.val {
				changes = append(changes, history.FieldChange{
					Key:  a.key,
					Kind: "changed",
					From: mask(b.key, b.val),
					To:   mask(a.key, a.val),
				})
			}
		}
	}
	return changes
}

func normalizeBodyType(t string) string {
	if t == "" {
		return model.BodyNone
	}
	return t
}

func normalizeAuthType(t string) string {
	if t == "" {
		return model.AuthNone
	}
	return t
}

func authEqual(a, b model.Auth, resolve func(string) string) bool {
	if normalizeAuthType(a.Type) != normalizeAuthType(b.Type) {
		return false
	}
	switch normalizeAuthType(a.Type) {
	case model.AuthBearer:
		return resolve(a.Token) == resolve(b.Token)
	case model.AuthBasic:
		return resolve(a.Username) == resolve(b.Username) && resolve(a.Password) == resolve(b.Password)
	default:
		return true
	}
}
