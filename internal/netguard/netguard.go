// Package netguard makes connections to hosts named by users without
// letting them reach services inside the network mikao runs in.
//
// Parse turns what a user typed into an Origin. Client gives the HTTP
// client for it, which also serves WebSocket libraries that accept one.
//
// Tell users about a failure in words chosen with errors.Is. The text of
// an error is for logs: once connected, the standard library's errors
// may name mikao's own address.
package netguard

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/proxy"
)

var (
	// ErrInvalidURL means that the text is not the address of a server.
	ErrInvalidURL = errors.New("not a valid server address")
	// ErrNotHTTPS means that the URL's scheme is not https.
	ErrNotHTTPS = errors.New("server address does not use HTTPS")
	// ErrAddressNotAllowed means that the host is, or resolves to,
	// something other than a public address.
	ErrAddressNotAllowed = errors.New("server address not allowed")
	// ErrNotFound means that the host name does not exist.
	ErrNotFound = errors.New("server name not found")
	// ErrUnreachable means that no connection could be made.
	ErrUnreachable = errors.New("server not reachable")
	// ErrRedirect means that the server answered with a redirect.
	ErrRedirect = errors.New("server answered with a redirect")
	// ErrTooLarge means that the answer exceeded Limits.Body.
	ErrTooLarge = errors.New("answer from server too large")
)

// DialError is a failure to connect; nothing was sent. Its text leaves
// out the addresses involved, which could describe the internal network.
type DialError struct {
	// Kind is ErrAddressNotAllowed, ErrNotFound or ErrUnreachable.
	Kind error
	// Cause has the details. It is for logs only and therefore not part
	// of the error's text or chain.
	Cause error
}

func (e *DialError) Error() string { return e.Kind.Error() }

func (e *DialError) Unwrap() error { return e.Kind }

// Timeout reports whether the attempt took too long.
func (e *DialError) Timeout() bool {
	var t interface{ Timeout() bool }
	return errors.As(e.Cause, &t) && t.Timeout()
}

// Limits bounds what one request may take. The time to connect and to
// receive the header is always limited.
type Limits struct {
	// Total is the time until the body is read, or 0 for no limit.
	Total time.Duration
	// Body is the size of the answer's body after decompression.
	Body int64
}

// The usual limits.
var (
	// API suits calls answered with JSON, but for lists.
	API = Limits{Total: 30 * time.Second, Body: 1 << 20}
	// List suits calls answered with a list. The largest are the emoji
	// of big servers: 15000 take 4 MB.
	List = Limits{Total: 30 * time.Second, Body: 8 << 20}
	// Streaming suits WebSockets, which stay open. Body applies only to
	// an answer refusing the upgrade: the caller must limit the size of
	// messages and notice a silent peer.
	Streaming = Limits{Body: 64 << 10}
)

const (
	connectTimeout = 10 * time.Second // includes name resolution
	tlsTimeout     = 10 * time.Second
	headerTimeout  = 20 * time.Second
	maxHeaderBytes = 64 << 10
)

// Guard makes connections according to the package's rules.
type Guard struct {
	exempt    map[string]bool // canonical host:port
	guarded   net.Dialer
	plain     net.Dialer      // for exempt hosts, and for the proxy
	proxied   map[string]bool // canonical host:port, see UseProxy
	proxy     proxy.ContextDialer
	transport *http.Transport
}

// New returns a Guard. The hosts in exempt, a comma-separated list of
// host:port, may use plain HTTP and have any address.
func New(exempt string) (*Guard, error) {
	g := &Guard{exempt: map[string]bool{}}
	for entry := range strings.SplitSeq(exempt, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		o, err := parse(entry)
		// The canonical form omits the default port, so look for the
		// port in the entry itself.
		if err != nil || strings.Contains(entry, "/") || !hasPort(entry) {
			return nil, fmt.Errorf("%q is not host:port", entry)
		}
		g.exempt[o.address()] = true
	}

	// Go's own resolver does not depend on the C library's idea of what
	// an address looks like.
	resolver := &net.Resolver{PreferGo: true}
	g.plain = net.Dialer{Timeout: connectTimeout, Resolver: resolver}
	g.guarded = net.Dialer{Timeout: connectTimeout, Resolver: resolver, Control: control}
	// No Proxy from the environment: it would resolve the name itself, out
	// of reach of the address check. See UseProxy. HTTP/2 stays off, as WebSockets need HTTP/1.1.
	g.transport = &http.Transport{
		DialContext:            g.DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  headerTimeout,
		MaxResponseHeaderBytes: maxHeaderBytes,
		MaxIdleConnsPerHost:    4,
		MaxIdleConns:           100,
		IdleConnTimeout:        90 * time.Second,
	}
	return g, nil
}

// Exempt returns the hosts given to New, as host:port in canonical form.
func (g *Guard) Exempt() []string { return slices.Sorted(maps.Keys(g.exempt)) }

func hasPort(hostport string) bool {
	_, port, err := net.SplitHostPort(hostport)
	return err == nil && port != ""
}

// Client returns an HTTP client that connects only to allowed servers,
// over HTTPS, and returns ErrRedirect instead of following a redirect.
// All clients of a Guard share their connections.
func (g *Guard) Client(l Limits) *http.Client {
	return &http.Client{
		Transport: &roundTripper{guard: g, maxBody: l.Body},
		Timeout:   l.Total,
	}
}

// DialContext connects to a host:port, checking the address. It is for
// libraries that cannot use Client. It knows nothing of TLS: the caller
// must insist on it, by using only addresses that Parse returned.
func (g *Guard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, &DialError{Kind: ErrUnreachable, Cause: err}
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	dialer := &g.guarded
	if g.exempt[net.JoinHostPort(host, port)] {
		dialer = &g.plain
	} else if _, err := netip.ParseAddr(host); err != nil {
		if !publicName(host) {
			return nil, &DialError{Kind: ErrAddressNotAllowed}
		}
		// The final dot keeps the resolver from trying the search
		// domains of the internal network.
		host += "."
		if g.isProxied(ctx, net.JoinHostPort(strings.TrimSuffix(host, "."), port)) {
			return g.dialThrough(ctx, host, port)
		}
	}
	conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(host, port))
	if err != nil {
		return nil, dialError(err)
	}
	return conn, nil
}

func dialError(err error) error {
	var dns *net.DNSError
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, ErrAddressNotAllowed):
		return &DialError{Kind: ErrAddressNotAllowed, Cause: err}
	case errors.As(err, &dns) && dns.IsNotFound:
		return &DialError{Kind: ErrNotFound, Cause: err}
	default:
		return &DialError{Kind: ErrUnreachable, Cause: err}
	}
}

// control runs for each address of a name, between creating the socket
// and connecting it, so it sees the very address that is used.
func control(network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || (network != "tcp4" && network != "tcp6") || !publicAddr(ap.Addr()) {
		return ErrAddressNotAllowed
	}
	return nil
}

// roundTripper holds the rules that must not depend on fields of
// http.Client, which a WebSocket library may replace.
type roundTripper struct {
	guard   *Guard
	maxBody int64
}

func (rt *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" && !rt.guard.plainAllowed(req) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, ErrNotHTTPS
	}
	if req.Header.Get("Accept-Encoding") != "" {
		// Setting it turns off the transport's decompression, and with
		// it the limit on the decompressed size.
		req = req.Clone(req.Context())
		req.Header.Del("Accept-Encoding")
	}
	resp, err := rt.guard.transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusSwitchingProtocols:
		// The body is the connection, which the caller also writes to.
		return resp, nil
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		_ = resp.Body.Close()
		return nil, ErrRedirect
	}
	resp.Body = &limitedBody{http.MaxBytesReader(nil, resp.Body, rt.maxBody)}
	return resp, nil
}

func (g *Guard) plainAllowed(req *http.Request) bool {
	port := req.URL.Port()
	if port == "" {
		port = "80"
	}
	return req.URL.Scheme == "http" &&
		g.exempt[net.JoinHostPort(strings.ToLower(req.URL.Hostname()), port)]
}

// limitedBody fails with ErrTooLarge at the limit. Ending there instead
// would pass off the beginning of an answer as all of it.
type limitedBody struct{ io.ReadCloser }

func (b *limitedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		err = ErrTooLarge
	}
	return n, err
}
