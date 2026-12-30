package netguard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/proxy"
)

// Proxy is a proxy for servers that refuse mikao's own address.
type Proxy struct {
	// Scheme is how to speak to it: "socks5", or "http" or "https" for the
	// method CONNECT, without or with TLS as far as the proxy.
	Scheme   string
	Address  string // host:port, which may be internal
	Username string // empty if the proxy asks for none
	Password string
	// Hosts lists the servers to reach through it, as host or host:port,
	// separated by commas. All others are reached directly.
	Hosts string
}

// proxyTries is how many addresses of a server are tried.
const proxyTries = 3

// UseProxy has the Guard reach some servers through a proxy. It must be
// called before anything else uses the Guard.
//
// The rules stay the same. In particular the name is resolved and its
// addresses are checked here, and the proxy is only told an address: it
// may stand in a network with services of its own.
func (g *Guard) UseProxy(p Proxy) error {
	proxied := map[string]bool{}
	for entry := range strings.SplitSeq(p.Hosts, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		o, err := g.Parse(entry)
		if err != nil {
			return fmt.Errorf("%q is not a server: %w", entry, err)
		}
		proxied[o.address()] = true
	}
	if len(proxied) == 0 {
		return errors.New("no servers to use the proxy for")
	}
	through, err := g.dialerOf(p)
	if err != nil {
		return err
	}
	g.proxied, g.proxy = proxied, through
	return nil
}

func (g *Guard) dialerOf(p Proxy) (proxy.ContextDialer, error) {
	switch p.Scheme {
	case "http", "https":
		return newConnectDialer(p, &g.plain, g.transport.TLSClientConfig)
	case "socks5":
	default:
		return nil, fmt.Errorf("unknown kind of proxy %q", p.Scheme)
	}
	var auth *proxy.Auth
	if p.Username != "" {
		auth = &proxy.Auth{User: p.Username, Password: p.Password}
	}
	dialer, err := proxy.SOCKS5("tcp", p.Address, auth, &g.plain)
	if err != nil {
		return nil, err
	}
	through, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, errors.New("the proxy cannot be used with a time limit")
	}
	return through, nil
}

type serverKey struct{}

// For returns a context for requests that go to another host on behalf of a
// server, such as to where it has its streams. They go through the proxy if
// those to the server do. All other rules are about the host itself.
func For(ctx context.Context, server Origin) context.Context {
	return context.WithValue(ctx, serverKey{}, server.address())
}

func (g *Guard) isProxied(ctx context.Context, address string) bool {
	server, _ := ctx.Value(serverKey{}).(string)
	return g.proxied[address] || g.proxied[server]
}

// dialThrough connects to a public name through the proxy.
func (g *Guard) dialThrough(ctx context.Context, host, port string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	found, err := g.guarded.Resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, dialError(err)
	}
	var allowed []netip.Addr
	for _, a := range found {
		if a = a.Unmap(); publicAddr(a) {
			allowed = append(allowed, a)
		}
	}
	if len(allowed) == 0 {
		return nil, &DialError{Kind: ErrAddressNotAllowed}
	}
	// Whether the proxy has IPv6 is not known.
	slices.SortStableFunc(allowed, func(a, b netip.Addr) int { return cmp.Compare(a.BitLen(), b.BitLen()) })
	var failed error
	for _, a := range allowed[:min(len(allowed), proxyTries)] {
		conn, err := g.proxy.DialContext(ctx, "tcp", net.JoinHostPort(a.String(), port))
		if err == nil {
			return conn, nil
		}
		failed = errors.Join(failed, fmt.Errorf("through the proxy: %w", err))
	}
	return nil, dialError(failed)
}
