package curlx

import (
	"strings"
	"testing"

	"github.com/abcdlsj/hark/internal/core/model"
)

// biliQuery is the query string of the Bilibili patch/tab/v2 command that
// exposed the double-encoding bug. access_key, sign and the ticket are fake.
const biliQuery = `access_key=FAKEACCESSKEY0123456789abcdef-_xyz` +
	`&actionKey=appkey&appkey=0000000000000000&build=92600001&c_locale=zh-Hans_CN&device=phone&disable_rcmd=0` +
	`&enter_statistics=%5B%7B%22enter_time%22%3A%221796895874%22%2C%22tab_id%22%3A%22CNY2027%22%7D%2C` +
	`%7B%22enter_time%22%3A%221796895879%22%2C%22tab_id%22%3A%22%E6%8E%A8%E8%8D%90tab%22%7D%2C` +
	`%7B%22enter_time%22%3A%221797233607%22%2C%22tab_id%22%3A%22%E7%9B%B4%E6%92%ADtab%22%7D%5D` +
	`&first_launch_after_install=false&mobi_app=iphone&platform=ios&s_locale=zh-Hans_CN` +
	`&sign=00000000000000000000000000000000` +
	`&statistics=%7B%22appId%22%3A1%2C%22version%22%3A%229.26.0%22%2C%22abtest%22%3A%22%22%2C%22platform%22%3A1%7D` +
	`&teenagers_age=16&ts=1798007355`

const biliURL = `https://pre-app.bilibili.com/x/resource/patch/tab/v2?` + biliQuery

const biliCurl = `curl -X GET '` + biliURL + `' \
  -H 'accept: */*' \
  -H 'app-key: iphone' \
  -H 'x-bili-ticket: fake.ticket.value' \
  -H 'x1-bilispy-color: cny27' \
  --resolve 'pre-app.bilibili.com:443:10.154.200.48'`

func queryValue(q []model.KV, key string) string {
	for _, kv := range q {
		if kv.Key == key {
			return kv.Value
		}
	}
	return "<missing>"
}

func TestParseDecodesQueryOnce(t *testing.T) {
	p, err := Parse(biliCurl)
	if err != nil {
		t.Fatal(err)
	}
	if p.URL != "https://pre-app.bilibili.com/x/resource/patch/tab/v2" {
		t.Fatalf("url = %q", p.URL)
	}
	wantEnter := `[{"enter_time":"1796895874","tab_id":"CNY2027"},` +
		`{"enter_time":"1796895879","tab_id":"推荐tab"},` +
		`{"enter_time":"1797233607","tab_id":"直播tab"}]`
	if got := queryValue(p.Query, "enter_statistics"); got != wantEnter {
		t.Fatalf("enter_statistics = %q, want %q", got, wantEnter)
	}
	wantStats := `{"appId":1,"version":"9.26.0","abtest":"","platform":1}`
	if got := queryValue(p.Query, "statistics"); got != wantStats {
		t.Fatalf("statistics = %q, want %q", got, wantStats)
	}
	if got := queryValue(p.Query, "c_locale"); got != "zh-Hans_CN" {
		t.Fatalf("c_locale = %q", got)
	}
}

func TestExportRoundTripsEncodedQuery(t *testing.T) {
	p, err := Parse(biliCurl)
	if err != nil {
		t.Fatal(err)
	}
	out := Export(&p.Request, ExportOptions{})
	if !strings.Contains(out, "'"+biliURL+"'") {
		t.Fatalf("exported URL differs from the original:\n%s", out)
	}
	if strings.Contains(out, "%25") {
		t.Fatalf("export double-encoded the query:\n%s", out)
	}
	again, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Query) != len(p.Query) {
		t.Fatalf("query rows %d -> %d", len(p.Query), len(again.Query))
	}
	for i := range p.Query {
		if again.Query[i] != p.Query[i] {
			t.Fatalf("row %d: %+v -> %+v", i, p.Query[i], again.Query[i])
		}
	}
}

func TestParseQueryEdgeCases(t *testing.T) {
	p, err := Parse(`curl 'https://x.dev/s?q=a+b&bad=%zz&flag&t={{token}}&sp=%20'`)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.KV{
		{Key: "q", Value: "a b"},
		{Key: "bad", Value: "%zz"}, // invalid escape kept verbatim
		{Key: "flag", Value: ""},
		{Key: "t", Value: "{{token}}"},
		{Key: "sp", Value: " "},
	}
	if len(p.Query) != len(want) {
		t.Fatalf("query = %+v", p.Query)
	}
	for i := range want {
		if p.Query[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, p.Query[i], want[i])
		}
	}
	out := Export(&p.Request, ExportOptions{})
	if !strings.Contains(out, "q=a+b&bad=%25zz&flag&t={{token}}&sp=+") {
		t.Fatalf("export = %s", out)
	}
}

func TestParseAndExportResolve(t *testing.T) {
	p, err := Parse(biliCurl)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Resolve) != 1 || p.Resolve[0] != "pre-app.bilibili.com:443:10.154.200.48" {
		t.Fatalf("resolve = %v", p.Resolve)
	}
	if len(p.Warnings) != 0 {
		t.Fatalf("warnings = %v", p.Warnings)
	}
	out := Export(&p.Request, ExportOptions{})
	if !strings.Contains(out, "--resolve 'pre-app.bilibili.com:443:10.154.200.48'") {
		t.Fatalf("export lost --resolve:\n%s", out)
	}

	bad, err := Parse(`curl --resolve nope https://x.dev`)
	if err != nil {
		t.Fatal(err)
	}
	if len(bad.Resolve) != 0 || len(bad.Warnings) != 1 || bad.URL != "https://x.dev" {
		t.Fatalf("bad entry: resolve=%v warnings=%v url=%q", bad.Resolve, bad.Warnings, bad.URL)
	}
}

func TestParseResolveForms(t *testing.T) {
	ok := map[string]ResolveRule{
		"Example.com:443:1.2.3.4":         {Host: "example.com", Port: "443", Addrs: []string{"1.2.3.4"}},
		"+a.dev:80:1.1.1.1,[::1]":         {Host: "a.dev", Port: "80", Addrs: []string{"1.1.1.1", "::1"}},
		"*:8443:10.0.0.1":                 {Host: "*", Port: "8443", Addrs: []string{"10.0.0.1"}},
		"[2001:db8::1]:443:[2001:db8::2]": {Host: "2001:db8::1", Port: "443", Addrs: []string{"2001:db8::2"}},
	}
	for in, want := range ok {
		got, err := ParseResolve(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got.Host != want.Host || got.Port != want.Port || strings.Join(got.Addrs, ",") != strings.Join(want.Addrs, ",") {
			t.Fatalf("%s: got %+v, want %+v", in, got, want)
		}
	}
	for _, in := range []string{"", "host", "host:443", "host:443:", "host:0:1.2.3.4", "host:abc:1.2.3.4", "host:443:not-an-ip", "-host:443"} {
		if _, err := ParseResolve(in); err == nil {
			t.Fatalf("%q: expected error", in)
		}
	}
}
