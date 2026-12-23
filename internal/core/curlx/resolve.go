package curlx

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// ResolveRule is one parsed cURL --resolve entry.
type ResolveRule struct {
	Host  string   // lower-cased host name, or "*" for any host
	Port  string   // decimal port
	Addrs []string // numeric IP addresses, tried in order
}

// ParseResolve parses "[+]host:port:addr[,addr]..." the way cURL does.
// IPv6 hosts and addresses may be wrapped in brackets. Removal entries
// ("-host:port") are rejected because there is no DNS cache to remove from.
func ParseResolve(entry string) (ResolveRule, error) {
	s := strings.TrimSpace(entry)
	if strings.HasPrefix(s, "-") {
		return ResolveRule{}, fmt.Errorf("removal entries are not supported")
	}
	s = strings.TrimPrefix(s, "+")

	var host string
	if strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s, ']')
		if end < 0 || end+1 >= len(s) || s[end+1] != ':' {
			return ResolveRule{}, fmt.Errorf("want host:port:addr")
		}
		host, s = s[1:end], s[end+2:]
	} else {
		var ok bool
		host, s, ok = strings.Cut(s, ":")
		if !ok {
			return ResolveRule{}, fmt.Errorf("want host:port:addr")
		}
	}
	port, addrs, ok := strings.Cut(s, ":")
	if host == "" || !ok {
		return ResolveRule{}, fmt.Errorf("want host:port:addr")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return ResolveRule{}, fmt.Errorf("bad port %q", port)
	}

	rule := ResolveRule{Host: strings.ToLower(host), Port: port}
	for _, a := range strings.Split(addrs, ",") {
		a = strings.TrimSpace(a)
		a = strings.TrimSuffix(strings.TrimPrefix(a, "["), "]")
		if a == "" {
			continue
		}
		if net.ParseIP(a) == nil {
			return ResolveRule{}, fmt.Errorf("address %q is not a numeric IP", a)
		}
		rule.Addrs = append(rule.Addrs, a)
	}
	if len(rule.Addrs) == 0 {
		return ResolveRule{}, fmt.Errorf("no address given")
	}
	return rule, nil
}
