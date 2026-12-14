package stream

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/vars"
	"github.com/coder/websocket"
)

func testResolver() *vars.Resolver {
	return vars.New(&model.Envs{Current: "default"}, "default", nil, nil)
}

func TestSSEStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "id: 1\nevent: token\ndata: {\"chunk\":\"hello\"}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "id: 2\ndata: world\n\n")
		flusher.Flush()
	}))
	defer srv.Close()

	var mu sync.Mutex
	var events []Event
	sess, err := Start(context.Background(), Options{
		SessionID: "sse-1",
		API: model.API{
			Protocol: model.ProtocolSSE,
			Method:   "GET",
			URL:      srv.URL,
		},
		Resolver: testResolver(),
		OnEvent: func(e Event) {
			mu.Lock()
			events = append(events, e)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("Start SSE: %v", err)
	}
	sess.Wait()

	mu.Lock()
	defer mu.Unlock()
	var gotData []string
	for _, e := range events {
		if e.Kind == "event" {
			gotData = append(gotData, e.EventType+":"+e.Data)
		}
	}
	if len(gotData) != 2 || gotData[0] != `token:{"chunk":"hello"}` || gotData[1] != "message:world" {
		t.Fatalf("unexpected SSE events: %+v", gotData)
	}
}

func TestWebSocketStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), typ, append([]byte("echo:"), msg...))
		_ = c.Close(websocket.StatusNormalClosure, "done")
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	var mu sync.Mutex
	var recv string
	sess, err := Start(context.Background(), Options{
		SessionID: "ws-1",
		API: model.API{
			Protocol: model.ProtocolWS,
			URL:      wsURL,
		},
		Resolver: testResolver(),
		OnEvent: func(e Event) {
			if e.Kind == "recv" {
				mu.Lock()
				recv = e.Data
				mu.Unlock()
			}
		},
	})
	if err != nil {
		t.Fatalf("Start WS: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := sess.Send(ctx, "ping"); err != nil {
		t.Fatalf("Send WS: %v", err)
	}
	sess.Wait()

	mu.Lock()
	defer mu.Unlock()
	if recv != "echo:ping" {
		t.Fatalf("expected echo:ping, got %q", recv)
	}
}

func TestGRPCServerStream(t *testing.T) {
	var protocols http.Protocols
	protocols.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(body) < 5 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/grpc+json")
		w.Header().Set("Trailer", "Grpc-Status")
		w.WriteHeader(http.StatusOK)

		for _, msg := range []string{`{"seq":1}`, `{"seq":2}`} {
			frame := make([]byte, 5+len(msg))
			binary.BigEndian.PutUint32(frame[1:5], uint32(len(msg)))
			copy(frame[5:], msg)
			_, _ = w.Write(frame)
		}
		w.Header().Set("Grpc-Status", "0")
	}))
	srv.Config.Protocols = &protocols
	srv.Start()
	defer srv.Close()

	grpcURL := "grpc://" + strings.TrimPrefix(srv.URL, "http://") + "/demo.Echo/Stream"
	var mu sync.Mutex
	var msgs []string
	sess, err := Start(context.Background(), Options{
		SessionID: "grpc-1",
		API: model.API{
			Protocol: model.ProtocolGRPC,
			URL:      grpcURL,
			Body:     model.Body{Type: model.BodyJSON, Content: `{"hello":"hark"}`},
		},
		Resolver: testResolver(),
		OnEvent: func(e Event) {
			if e.Kind == "recv" {
				mu.Lock()
				msgs = append(msgs, e.Data)
				mu.Unlock()
			}
		},
	})
	if err != nil {
		t.Fatalf("Start gRPC: %v", err)
	}
	sess.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(msgs) != 2 || msgs[0] != `{"seq":1}` || msgs[1] != `{"seq":2}` {
		t.Fatalf("unexpected gRPC frames: %+v", msgs)
	}
}
