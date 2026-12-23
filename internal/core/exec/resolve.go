package exec

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/abcdlsj/hark/internal/core/curlx"
)

// DialFunc matches http.Transport.DialContext.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// ResolveDialer wraps base so connections to a host:port listed in a cURL
// --resolve entry go to the pinned addresses instead of DNS. Only the TCP
// target changes: the transport still derives TLS SNI and the Host header from
// the request URL. A later entry for the same host:port wins, as in cURL.
func ResolveDialer(entries []string, base DialFunc) (DialFunc, error) {
	if base == nil {
		base = (&net.Dialer{}).DialContext
	}
	rules := map[string][]string{}
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			continue
		}
		rule, err := curlx.ParseResolve(e)
		if err != nil {
			return nil, fmt.Errorf("--resolve %q: %w", e, err)
		}
		rules[net.JoinHostPort(rule.Host, rule.Port)] = rule.Addrs
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return base(ctx, network, addr)
		}
		addrs, ok := rules[net.JoinHostPort(strings.ToLower(host), port)]
		if !ok {
			addrs, ok = rules[net.JoinHostPort("*", port)]
		}
		if !ok {
			return base(ctx, network, addr)
		}
		var errs []error
		for _, ip := range addrs {
			conn, err := base(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				return conn, nil
			}
			errs = append(errs, err)
			if ctx.Err() != nil {
				break
			}
		}
		return nil, errors.Join(errs...)
	}, nil
}
