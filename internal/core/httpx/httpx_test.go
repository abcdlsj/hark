package httpx

import (
	"strings"
	"testing"

	"github.com/abcdlsj/hark/internal/core/model"
)

func TestParseAndExportRoundTrip(t *testing.T) {
	doc := `
### List Users (users/list)
GET {{base_url}}/v1/users?limit=20&role=admin
Accept: application/json

### Create User
POST {{base_url}}/v1/users
Content-Type: application/json

{"name": "Ada"}

### Live Events
# @protocol: sse
GET {{base_url}}/v1/events
Accept: text/event-stream

### Echo Socket
WS wss://echo.example.com/ws
`
	apis, err := Parse(doc, "demo")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(apis) != 4 {
		t.Fatalf("expected 4 requests, got %d", len(apis))
	}
	if apis[0].ID != "users/list" || len(apis[0].Query) != 2 {
		t.Fatalf("unexpected first api: %+v", apis[0])
	}
	if apis[1].ID != "demo/create-user" || apis[1].Body.Type != model.BodyJSON || !strings.Contains(apis[1].Body.Content, "Ada") {
		t.Fatalf("unexpected second api: %+v", apis[1])
	}
	if apis[2].EffectiveProtocol() != model.ProtocolSSE {
		t.Fatalf("expected SSE protocol, got %q", apis[2].EffectiveProtocol())
	}
	if apis[3].EffectiveProtocol() != model.ProtocolWS || apis[3].URL != "wss://echo.example.com/ws" {
		t.Fatalf("expected WS protocol, got %+v", apis[3])
	}

	exported := Export(apis)
	reparsed, err := Parse(exported, "demo")
	if err != nil {
		t.Fatalf("re-parse exported: %v", err)
	}
	if len(reparsed) != 4 {
		t.Fatalf("expected 4 reparsed requests, got %d", len(reparsed))
	}
	if reparsed[2].EffectiveProtocol() != model.ProtocolSSE || reparsed[3].EffectiveProtocol() != model.ProtocolWS {
		t.Fatalf("protocols did not survive round-trip: %+v %+v", reparsed[2], reparsed[3])
	}
}
