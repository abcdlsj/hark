// Package httpx parses and exports standard Git-friendly .http / .rest plain-text
// request collections so Hark workspaces interoperate cleanly with VS Code REST
// Client, JetBrains HTTP Client, and version-controlled API folders.
package httpx

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/abcdlsj/hark/internal/core/model"
)

var slugRe = regexp.MustCompile(`[^a-z0-9_-]+`)

// Parse parses a multi-request .http / .rest document into normalized Hark APIs.
func Parse(content string, defaultModule string) ([]model.API, error) {
	module := sanitizeSegment(defaultModule)
	if module == "" {
		module = "imported"
	}

	rawBlocks := splitBlocks(content)
	usedIDs := map[string]int{}
	var out []model.API

	for idx, block := range rawBlocks {
		api, ok := parseBlock(block, module, idx+1, usedIDs)
		if ok {
			out = append(out, api)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no valid HTTP requests found in .http document")
	}
	return out, nil
}

// Export renders a slice of APIs as a clean, Git-diff-friendly .http document.
func Export(apis []model.API) string {
	var b strings.Builder
	for i, api := range apis {
		if i > 0 {
			b.WriteString("\n")
		}
		title := strings.TrimSpace(api.Name)
		if title == "" {
			title = api.ID
		}
		if api.ID != "" && api.ID != title {
			fmt.Fprintf(&b, "### %s (%s)\n", title, api.ID)
		} else {
			fmt.Fprintf(&b, "### %s\n", title)
		}

		proto := api.EffectiveProtocol()
		if proto != model.ProtocolHTTP {
			fmt.Fprintf(&b, "# @protocol: %s\n", proto)
		}

		reqURL := api.URL
		if q := buildQuery(api.Query); q != "" {
			if strings.Contains(reqURL, "?") {
				reqURL += "&" + q
			} else {
				reqURL += "?" + q
			}
		}
		method := strings.ToUpper(strings.TrimSpace(api.Method))
		if method == "" {
			method = "GET"
		}
		fmt.Fprintf(&b, "%s %s\n", method, reqURL)

		hasAuthHeader := false
		for _, h := range api.Headers {
			if !h.IsEnabled() || strings.TrimSpace(h.Key) == "" {
				continue
			}
			if strings.EqualFold(h.Key, "Authorization") {
				hasAuthHeader = true
			}
			fmt.Fprintf(&b, "%s: %s\n", h.Key, h.Value)
		}
		if !hasAuthHeader {
			switch api.Auth.Type {
			case model.AuthBearer:
				if api.Auth.Token != "" {
					fmt.Fprintf(&b, "Authorization: Bearer %s\n", api.Auth.Token)
				}
			case model.AuthBasic:
				if api.Auth.Username != "" || api.Auth.Password != "" {
					fmt.Fprintf(&b, "Authorization: Basic %s:%s\n", api.Auth.Username, api.Auth.Password)
				}
			}
		}

		if api.Body.Type != "" && api.Body.Type != model.BodyNone && strings.TrimSpace(api.Body.Content) != "" {
			hasCT := false
			for _, h := range api.Headers {
				if h.IsEnabled() && strings.EqualFold(h.Key, "Content-Type") {
					hasCT = true
					break
				}
			}
			if !hasCT {
				switch api.Body.Type {
				case model.BodyJSON:
					b.WriteString("Content-Type: application/json\n")
				case model.BodyURLEncoded:
					b.WriteString("Content-Type: application/x-www-form-urlencoded\n")
				}
			}
			b.WriteString("\n")
			b.WriteString(strings.TrimRight(api.Body.Content, "\n"))
			b.WriteString("\n")
		}
	}
	return b.String()
}

type rawBlock struct {
	title string
	lines []string
}

func splitBlocks(content string) []rawBlock {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var blocks []rawBlock
	cur := rawBlock{}
	flush := func() {
		if len(cur.lines) > 0 || cur.title != "" {
			blocks = append(blocks, cur)
			cur = rawBlock{}
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "###") {
			flush()
			cur.title = strings.TrimSpace(strings.TrimPrefix(trimmed, "###"))
			continue
		}
		cur.lines = append(cur.lines, line)
	}
	flush()
	return blocks
}

func parseBlock(block rawBlock, module string, seq int, usedIDs map[string]int) (model.API, bool) {
	var (
		protocol   string
		method     string
		rawURL     string
		headers    []model.KV
		bodyLines  []string
		inBody     bool
		foundReq   bool
	)

	for _, line := range block.lines {
		trimmed := strings.TrimSpace(line)
		if !foundReq {
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
				comment := strings.TrimSpace(strings.TrimLeft(trimmed, "#/"))
				if strings.HasPrefix(strings.ToLower(comment), "@protocol:") {
					protocol = strings.ToLower(strings.TrimSpace(comment[len("@protocol:"):]))
				}
				continue
			}
			// Skip file-level @var = val declarations
			if strings.HasPrefix(trimmed, "@") && strings.Contains(trimmed, "=") {
				continue
			}
			fields := strings.Fields(trimmed)
			if len(fields) == 0 {
				continue
			}
			first := strings.ToUpper(fields[0])
			switch first {
			case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
				if len(fields) < 2 {
					continue
				}
				method = first
				rawURL = fields[1]
				foundReq = true
			case "SSE":
				if len(fields) < 2 {
					continue
				}
				protocol = model.ProtocolSSE
				method = "GET"
				rawURL = fields[1]
				foundReq = true
			case "WS", "WEBSOCKET":
				if len(fields) < 2 {
					continue
				}
				protocol = model.ProtocolWS
				method = "GET"
				rawURL = fields[1]
				foundReq = true
			case "GRPC":
				if len(fields) < 2 {
					continue
				}
				protocol = model.ProtocolGRPC
				method = "POST"
				rawURL = fields[1]
				foundReq = true
			default:
				// Bare URL defaults to GET
				if strings.Contains(fields[0], "://") || strings.HasPrefix(fields[0], "{{") {
					method = "GET"
					rawURL = fields[0]
					foundReq = true
				}
			}
			continue
		}

		if !inBody {
			if trimmed == "" {
				inBody = true
				continue
			}
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
				continue
			}
			if k, v, ok := strings.Cut(line, ":"); ok {
				headers = append(headers, model.KV{
					Key:   strings.TrimSpace(k),
					Value: strings.TrimSpace(v),
				})
			}
			continue
		}

		bodyLines = append(bodyLines, line)
	}

	if !foundReq {
		return model.API{}, false
	}

	// Extract query parameters if URL parses cleanly without breaking {{vars}}
	var query []model.KV
	cleanURL := rawURL
	if qIdx := strings.Index(rawURL, "?"); qIdx >= 0 {
		cleanURL = rawURL[:qIdx]
		rawQuery := rawURL[qIdx+1:]
		for _, pair := range strings.Split(rawQuery, "&") {
			if pair == "" {
				continue
			}
			k, v, _ := strings.Cut(pair, "=")
			dk, err1 := url.QueryUnescape(k)
			if err1 != nil {
				dk = k
			}
			dv, err2 := url.QueryUnescape(v)
			if err2 != nil {
				dv = v
			}
			query = append(query, model.KV{Key: dk, Value: dv})
		}
	}

	bodyText := strings.TrimSpace(strings.Join(bodyLines, "\n"))
	body := model.Body{Type: model.BodyNone}
	if bodyText != "" {
		body.Content = bodyText
		body.Type = detectBodyType(headers, bodyText)
	}

	name := block.title
	explicitID := ""
	if l := strings.LastIndex(name, "("); l > 0 && strings.HasSuffix(name, ")") {
		cand := strings.TrimSpace(name[l+1 : len(name)-1])
		if model.ValidateID(cand) == nil {
			explicitID = cand
			name = strings.TrimSpace(name[:l])
		}
	}
	if name == "" {
		name = fmt.Sprintf("%s %s", method, cleanURL)
	}

	id := explicitID
	if id == "" {
		slug := sanitizeSegment(block.title)
		if slug == "" {
			slug = fmt.Sprintf("req-%d", seq)
		}
		id = module + "/" + slug
	}
	if n := usedIDs[id]; n > 0 {
		id = fmt.Sprintf("%s-%d", id, n+1)
	}
	usedIDs[id]++

	api := model.API{
		ID:       id,
		Name:     name,
		Protocol: protocol,
		Method:   method,
		URL:      cleanURL,
		Headers:  headers,
		Query:    query,
		Body:     body,
	}
	api.Normalize()
	return api, true
}

func detectBodyType(headers []model.KV, bodyText string) string {
	for _, h := range headers {
		if strings.EqualFold(h.Key, "Content-Type") {
			ct := strings.ToLower(h.Value)
			switch {
			case strings.Contains(ct, "json"):
				return model.BodyJSON
			case strings.Contains(ct, "x-www-form-urlencoded"):
				return model.BodyURLEncoded
			case strings.Contains(ct, "multipart/form-data"):
				return model.BodyForm
			}
		}
	}
	if strings.HasPrefix(bodyText, "{") || strings.HasPrefix(bodyText, "[") {
		return model.BodyJSON
	}
	return model.BodyRaw
}

func buildQuery(kvs []model.KV) string {
	var parts []string
	for _, kv := range kvs {
		if !kv.IsEnabled() || kv.Key == "" {
			continue
		}
		parts = append(parts, kv.Key+"="+kv.Value)
	}
	return strings.Join(parts, "&")
}

func sanitizeSegment(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-_")
	}
	return s
}
