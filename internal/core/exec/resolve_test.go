package exec

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/model"
)

// TestImportedQueryIsEncodedOnce sends an imported cURL command and checks the
// server receives the original percent-encoding, not %257B.
func TestImportedQueryIsEncodedOnce(t *testing.T) {
	var gotRaw, gotStats string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRaw = r.URL.RawQuery
		gotStats = r.URL.Query().Get("statistics")
	}))
	defer srv.Close()

	rawQuery := `appkey=0000&enter_statistics=%5B%7B%22tab_id%22%3A%22%E6%8E%A8%E8%8D%90tab%22%7D%5D` +
		`&statistics=%7B%22appId%22%3A1%2C%22version%22%3A%229.26.0%22%7D&ts=1798007355`
	p, err := curlx.Parse(`curl '` + srv.URL + `/x/resource/patch/tab/v2?` + rawQuery + `'`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Do(context.Background(), Options{
		Request: &p.Request, Resolver: resolver(t, &model.Envs{}, nil, nil), Timeout: 5 * time.Second,
	}); err != nil {
		t.Fatal(err)
	}
	if gotRaw != rawQuery {
		t.Fatalf("server raw query:\n got %s\nwant %s", gotRaw, rawQuery)
	}
	if gotStats != `{"appId":1,"version":"9.26.0"}` {
		t.Fatalf("statistics = %q", gotStats)
	}
}

// TestResolvePinsAddressKeepingHostAndSNI dials an unresolvable host name via
// --resolve and checks the server sees the original Host header and SNI.
func TestResolvePinsAddressKeepingHostAndSNI(t *testing.T) {
	var gotHost, gotSNI string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		w.WriteHeader(200)
	}))
	srv.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		gotSNI = h.ServerName
		return nil, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())

	host := "pinned.hark.invalid"
	p, err := curlx.Parse(`curl -k --resolve ` + host + `:` + port + `:127.0.0.1 https://` + host + `:` + port + `/ping`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Do(context.Background(), Options{
		Request: &p.Request, Resolver: resolver(t, &model.Envs{}, nil, nil), Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 {
		t.Fatalf("status = %d", res.Status)
	}
	if gotHost != host+":"+port {
		t.Fatalf("Host = %q", gotHost)
	}
	if gotSNI != host {
		t.Fatalf("SNI = %q", gotSNI)
	}
}

func TestResolveDialerMatching(t *testing.T) {
	var dialed []string
	base := func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, &net.OpError{Op: "dial", Err: errFake}
	}
	dial, err := ResolveDialer([]string{"A.dev:443:10.0.0.1,10.0.0.2", "*:8443:10.9.9.9", "a.dev:443:10.0.0.3"}, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"a.dev:443", "b.dev:8443", "b.dev:443"} {
		_, _ = dial(context.Background(), "tcp", addr)
	}
	want := "10.0.0.3:443,10.9.9.9:8443,b.dev:443"
	if got := strings.Join(dialed, ","); got != want {
		t.Fatalf("dialed %s, want %s", got, want)
	}

	if _, err := ResolveDialer([]string{"broken"}, base); err == nil {
		t.Fatal("expected error for malformed entry")
	}
}

type fakeErr struct{}

func (fakeErr) Error() string { return "fake dial failure" }

var errFake = fakeErr{}
