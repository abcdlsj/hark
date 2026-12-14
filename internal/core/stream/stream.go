// Package stream implements real-time SSE, WebSocket, and HTTP/2 gRPC
// streaming sessions for Hark.
package stream

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/vars"
	"github.com/coder/websocket"
)

// Event is one emitted timeline frame for SSE, WebSocket, or gRPC sessions.
type Event struct {
	SessionID string    `json:"session_id"`
	Seq       int64     `json:"seq"`
	Kind      string    `json:"kind"`                 // connected | event | recv | sent | closed | error
	EventType string    `json:"event_type,omitempty"` // SSE event name, WS text/binary, gRPC message/trailer
	EventID   string    `json:"event_id,omitempty"`   // SSE id:
	Data      string    `json:"data"`
	Size      int       `json:"size"`
	ElapsedMS float64   `json:"elapsed_ms"`
	Timestamp time.Time `json:"timestamp"`
}

// Options configures a streaming session.
type Options struct {
	SessionID string
	API       model.API
	Resolver  *vars.Resolver
	Insecure  bool
	OnEvent   func(Event)
}

// Session is an active streaming connection.
type Session struct {
	ID       string
	Protocol string

	cancel context.CancelFunc
	start  time.Time
	seq    atomic.Int64
	onEvt  func(Event)

	mu     sync.Mutex
	wsConn *websocket.Conn
	closed bool
	done   chan struct{}
}

func (s *Session) emit(kind, evtType, evtID, data string) {
	if s.onEvt == nil {
		return
	}
	s.onEvt(Event{
		SessionID: s.ID,
		Seq:       s.seq.Add(1),
		Kind:      kind,
		EventType: evtType,
		EventID:   evtID,
		Data:      data,
		Size:      len(data),
		ElapsedMS: float64(time.Since(s.start).Microseconds()) / 1000.0,
		Timestamp: time.Now(),
	})
}

// Send writes a frame over an active WebSocket session.
func (s *Session) Send(ctx context.Context, payload string) error {
	s.mu.Lock()
	conn := s.wsConn
	closed := s.closed
	s.mu.Unlock()
	if closed || conn == nil {
		return fmt.Errorf("session %s does not accept outgoing frames", s.ID)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte(payload)); err != nil {
		return err
	}
	s.emit("sent", "text", "", payload)
	return nil
}

// Close terminates the stream cleanly.
func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	conn := s.wsConn
	s.mu.Unlock()

	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "closed by client")
	}
	if s.cancel != nil {
		s.cancel()
	}
}

// Wait blocks until the stream finishes.
func (s *Session) Wait() {
	<-s.done
}

// Start opens a streaming session according to opts.API.EffectiveProtocol().
func Start(parent context.Context, opts Options) (*Session, error) {
	if opts.Resolver == nil {
		return nil, fmt.Errorf("variable resolver is required")
	}
	proto := opts.API.EffectiveProtocol()
	if proto == model.ProtocolHTTP {
		proto = model.ProtocolSSE
	}

	resolvedURL, headers, body, err := resolveRequest(opts.API, opts.Resolver)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(parent)
	sess := &Session{
		ID:       opts.SessionID,
		Protocol: proto,
		cancel:   cancel,
		start:    time.Now(),
		onEvt:    opts.OnEvent,
		done:     make(chan struct{}),
	}

	switch proto {
	case model.ProtocolSSE:
		go sess.runSSE(ctx, opts.API.Method, resolvedURL, headers, body, opts.Insecure)
		return sess, nil
	case model.ProtocolWS:
		if err := sess.startWS(ctx, resolvedURL, headers, opts.Insecure); err != nil {
			cancel()
			close(sess.done)
			return nil, err
		}
		return sess, nil
	case model.ProtocolGRPC:
		go sess.runGRPC(ctx, resolvedURL, headers, body, opts.Insecure)
		return sess, nil
	default:
		cancel()
		close(sess.done)
		return nil, fmt.Errorf("unsupported stream protocol %q", proto)
	}
}

func resolveRequest(api model.API, resolver *vars.Resolver) (string, http.Header, string, error) {
	render := func(s string) (string, error) {
		out, missing := resolver.Render(s)
		if len(missing) > 0 {
			return "", fmt.Errorf("undefined variable(s): %s", strings.Join(missing, ", "))
		}
		return out, nil
	}
	rawURL, err := render(api.URL)
	if err != nil {
		return "", nil, "", err
	}
	if !strings.Contains(rawURL, "://") {
		if api.EffectiveProtocol() == model.ProtocolGRPC {
			rawURL = "http://" + rawURL
		} else {
			return "", nil, "", fmt.Errorf("url %q needs a scheme", rawURL)
		}
	}
	if len(api.Query) > 0 {
		q := url.Values{}
		for _, kv := range api.Query {
			if !kv.IsEnabled() || kv.Key == "" {
				continue
			}
			k, err := render(kv.Key)
			if err != nil {
				return "", nil, "", err
			}
			v, err := render(kv.Value)
			if err != nil {
				return "", nil, "", err
			}
			q.Add(k, v)
		}
		if enc := q.Encode(); enc != "" {
			if strings.Contains(rawURL, "?") {
				rawURL += "&" + enc
			} else {
				rawURL += "?" + enc
			}
		}
	}

	hdr := http.Header{}
	for _, kv := range api.Headers {
		if !kv.IsEnabled() || kv.Key == "" {
			continue
		}
		v, err := render(kv.Value)
		if err != nil {
			return "", nil, "", err
		}
		hdr.Add(kv.Key, v)
	}
	if hdr.Get("Authorization") == "" {
		switch api.Auth.Type {
		case model.AuthBearer:
			if api.Auth.Token != "" {
				if tok, err := render(api.Auth.Token); err == nil {
					hdr.Set("Authorization", "Bearer "+tok)
				}
			}
		case model.AuthBasic:
			u, _ := render(api.Auth.Username)
			p, _ := render(api.Auth.Password)
			if u != "" || p != "" {
				hdr.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u+":"+p)))
			}
		}
	}

	var body string
	if api.Body.Type != "" && api.Body.Type != model.BodyNone && api.Body.Content != "" {
		body, err = render(api.Body.Content)
		if err != nil {
			return "", nil, "", err
		}
		if hdr.Get("Content-Type") == "" {
			if api.Body.Type == model.BodyJSON {
				hdr.Set("Content-Type", "application/json")
			} else if api.Body.Type == model.BodyURLEncoded {
				hdr.Set("Content-Type", "application/x-www-form-urlencoded")
			}
		}
	}
	return rawURL, hdr, body, nil
}

func (s *Session) runSSE(ctx context.Context, method, targetURL string, headers http.Header, body string, insecure bool) {
	defer close(s.done)

	if method == "" {
		method = http.MethodGet
	}
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		s.emit("error", "sse", "", err.Error())
		return
	}
	req.Header = headers.Clone()
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "text/event-stream")
	}
	req.Header.Set("Cache-Control", "no-cache")

	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	client := &http.Client{Transport: tr}

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			s.emit("error", "sse", "", err.Error())
		} else {
			s.emit("closed", "sse", "", "disconnected")
		}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		s.emit("error", "http", "", fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody))))
		return
	}
	s.emit("connected", "sse", "", fmt.Sprintf("HTTP %d · %s", resp.StatusCode, targetURL))

	reader := bufio.NewReaderSize(resp.Body, 64*1024)
	var (
		evtType   string
		evtID     string
		dataLines []string
	)
	flushEvent := func() {
		if len(dataLines) == 0 && evtType == "" && evtID == "" {
			return
		}
		et := evtType
		if et == "" {
			et = "message"
		}
		s.emit("event", et, evtID, strings.Join(dataLines, "\n"))
		evtType = ""
		evtID = ""
		dataLines = dataLines[:0]
	}

	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				flushEvent()
			} else if !strings.HasPrefix(line, ":") {
				field, value, _ := strings.Cut(line, ":")
				value = strings.TrimPrefix(value, " ")
				switch field {
				case "event":
					evtType = value
				case "id":
					evtID = value
				case "data":
					dataLines = append(dataLines, value)
				}
			}
		}
		if err != nil {
			flushEvent()
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				s.emit("closed", "sse", "", "stream ended")
			} else {
				s.emit("error", "sse", "", err.Error())
			}
			return
		}
	}
}

func (s *Session) startWS(ctx context.Context, targetURL string, headers http.Header, insecure bool) error {
	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure},
		},
	}
	conn, resp, err := websocket.Dial(ctx, targetURL, &websocket.DialOptions{
		HTTPHeader: headers,
		HTTPClient: httpClient,
	})
	if err != nil {
		if resp != nil {
			return fmt.Errorf("websocket dial HTTP %d: %w", resp.StatusCode, err)
		}
		return err
	}
	conn.SetReadLimit(8 << 20)

	s.mu.Lock()
	s.wsConn = conn
	s.mu.Unlock()

	s.emit("connected", "ws", "", targetURL)

	go func() {
		defer close(s.done)
		defer conn.CloseNow()
		for {
			msgType, data, err := conn.Read(ctx)
			if err != nil {
				if ctx.Err() != nil || websocket.CloseStatus(err) == websocket.StatusNormalClosure {
					s.emit("closed", "ws", "", "connection closed")
				} else {
					s.emit("error", "ws", "", err.Error())
				}
				return
			}
			kind := "text"
			if msgType == websocket.MessageBinary {
				kind = "binary"
			}
			s.emit("recv", kind, "", string(data))
		}
	}()
	return nil
}

// runGRPC invokes a unary or server-streaming gRPC endpoint over HTTP/2 using
// standard 5-byte gRPC length-prefixed framing (application/grpc+json).
func (s *Session) runGRPC(ctx context.Context, targetURL string, headers http.Header, body string, insecure bool) {
	defer close(s.done)

	httpURL := targetURL
	useH2C := false
	switch {
	case strings.HasPrefix(httpURL, "grpc://"):
		httpURL = "http://" + strings.TrimPrefix(httpURL, "grpc://")
		useH2C = true
	case strings.HasPrefix(httpURL, "grpcs://"):
		httpURL = "https://" + strings.TrimPrefix(httpURL, "grpcs://")
	case strings.HasPrefix(httpURL, "http://"):
		useH2C = true
	}

	payload := []byte(strings.TrimSpace(body))
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	frame := make([]byte, 5+len(payload))
	frame[0] = 0 // uncompressed
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(payload)))
	copy(frame[5:], payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpURL, bytes.NewReader(frame))
	if err != nil {
		s.emit("error", "grpc", "", err.Error())
		return
	}
	req.Header = headers.Clone()
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/grpc+json")
	}
	req.Header.Set("TE", "trailers")

	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure},
	}
	var protocols http.Protocols
	if useH2C {
		protocols.SetUnencryptedHTTP2(true)
	} else {
		protocols.SetHTTP2(true)
	}
	tr.Protocols = &protocols

	client := &http.Client{Transport: tr}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			s.emit("closed", "grpc", "", "cancelled")
		} else {
			s.emit("error", "grpc", "", err.Error())
		}
		return
	}
	defer resp.Body.Close()

	s.emit("connected", "grpc", "", fmt.Sprintf("HTTP/2 %d · %s", resp.StatusCode, httpURL))
	s.emit("sent", "message", "", string(payload))

	hdrBuf := make([]byte, 5)
	for {
		if _, err := io.ReadFull(resp.Body, hdrBuf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			if ctx.Err() != nil {
				s.emit("closed", "grpc", "", "cancelled")
				return
			}
			s.emit("error", "grpc", "", err.Error())
			return
		}
		msgLen := binary.BigEndian.Uint32(hdrBuf[1:5])
		if msgLen > 8<<20 {
			s.emit("error", "grpc", "", fmt.Sprintf("gRPC frame too large (%d bytes)", msgLen))
			return
		}
		msgBuf := make([]byte, msgLen)
		if _, err := io.ReadFull(resp.Body, msgBuf); err != nil {
			s.emit("error", "grpc", "", err.Error())
			return
		}
		s.emit("recv", "message", "", string(msgBuf))
	}

	grpcStatus := resp.Trailer.Get("Grpc-Status")
	if grpcStatus == "" {
		grpcStatus = resp.Header.Get("Grpc-Status")
	}
	grpcMsg := resp.Trailer.Get("Grpc-Message")
	if grpcMsg == "" {
		grpcMsg = resp.Header.Get("Grpc-Message")
	}
	if grpcStatus != "" && grpcStatus != "0" {
		s.emit("error", "trailer", "", fmt.Sprintf("grpc-status=%s %s", grpcStatus, grpcMsg))
		return
	}
	s.emit("closed", "trailer", "", fmt.Sprintf("grpc-status=%s", fallback(grpcStatus, "0 (OK)")))
}

func fallback(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
