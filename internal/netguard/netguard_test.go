package netguard

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// fakeDNS answers with addrs[name], or with the error "no such name".
type fakeDNS struct {
	mu      sync.Mutex
	addrs   map[string][]string // the names end with a dot
	queries []string
}

func (d *fakeDNS) set(name string, addrs ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.addrs[name] = addrs
}

func (d *fakeDNS) answer(query []byte) ([]byte, error) {
	var m dnsmessage.Message
	if err := m.Unpack(query); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	q := m.Questions[0]
	d.queries = append(d.queries, q.Name.String())
	addrs, found := d.addrs[q.Name.String()]
	m.Response, m.RecursionAvailable, m.Additionals = true, true, nil
	if !found {
		m.RCode = dnsmessage.RCodeNameError
	}
	for _, s := range addrs {
		a := netip.MustParseAddr(s)
		h := dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 0}
		switch {
		case a.Is4() && q.Type == dnsmessage.TypeA:
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AResource{A: a.As4()}})
		case a.Is6() && q.Type == dnsmessage.TypeAAAA:
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AAAAResource{AAAA: a.As16()}})
		}
	}
	return m.Pack()
}

func (d *fakeDNS) start(t *testing.T) *net.Resolver {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if out, err := d.answer(buf[:n]); err == nil {
				_, _ = pc.WriteTo(out, from)
			}
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var nd net.Dialer
		return nd.DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
}

// errWouldConnect stands for a connection to a public address, which
// tests must not make.
var errWouldConnect = errors.New("would connect")

type fixture struct {
	*Guard
	dns     *fakeDNS
	mu      sync.Mutex
	allowed []string // addresses that passed the check
}

func newFixture(t *testing.T, exempt string) *fixture {
	t.Helper()
	f := &fixture{Guard: newGuard(t, exempt), dns: &fakeDNS{addrs: map[string][]string{}}}
	f.plain.Resolver = f.dns.start(t)
	f.guarded.Resolver = f.plain.Resolver
	check := f.guarded.Control
	f.guarded.Control = func(network, address string, c syscall.RawConn) error {
		if err := check(network, address, c); err != nil {
			return err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.allowed = append(f.allowed, address)
		return errWouldConnect
	}
	t.Cleanup(f.transport.CloseIdleConnections)
	return f
}

func listen(t *testing.T) (port string, accepted *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted = new(atomic.Int32)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, accepted
}

// get returns the body, and the error of the request or of reading it.
func get(t *testing.T, c *http.Client, url string) (string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func TestDialRefusesSpecialRanges(t *testing.T) {
	f := newFixture(t, "")
	for _, p := range special {
		a := p.Addr()
		f.dns.set("evil.example.com.", a.String())
		for _, host := range []string{a.String(), "evil.example.com"} {
			_, err := f.DialContext(t.Context(), "tcp", net.JoinHostPort(host, "443"))
			if !errors.Is(err, ErrAddressNotAllowed) {
				t.Errorf("%s as %s: got %v", a, host, err)
			} else if err.Error() != ErrAddressNotAllowed.Error() {
				t.Errorf("%s as %s: error text says more: %v", a, host, err)
			}
		}
	}
	if len(f.allowed) > 0 {
		t.Errorf("allowed %v", f.allowed)
	}
}

func TestDialRefusesReboundName(t *testing.T) {
	port, accepted := listen(t)
	f := newFixture(t, "")
	address := net.JoinHostPort("evil.example.com", port)

	f.dns.set("evil.example.com.", "8.8.8.8")
	if _, err := f.DialContext(t.Context(), "tcp", address); !errors.Is(err, ErrUnreachable) {
		t.Errorf("public: got %v", err)
	}
	f.dns.set("evil.example.com.", "127.0.0.1")
	if _, err := f.DialContext(t.Context(), "tcp", address); !errors.Is(err, ErrAddressNotAllowed) {
		t.Errorf("rebound: got %v", err)
	}
	if want := []string{"8.8.8.8:" + port}; !slices.Equal(f.allowed, want) {
		t.Errorf("allowed %v, want %v", f.allowed, want)
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("%d connections reached the internal service", n)
	}
}

func TestDialUsesOnlyPublicAddressesOfMixedAnswer(t *testing.T) {
	port, accepted := listen(t)
	f := newFixture(t, "")
	f.dns.set("mixed.example.com.", "127.0.0.1", "8.8.8.8", "::1", "10.0.0.1", "2606:4700::1111", "::ffff:127.0.0.1")
	if _, err := f.DialContext(t.Context(), "tcp", net.JoinHostPort("mixed.example.com", port)); err == nil {
		t.Error("connected")
	}
	slices.Sort(f.allowed)
	if want := []string{"8.8.8.8:" + port, "[2606:4700::1111]:" + port}; !slices.Equal(f.allowed, want) {
		t.Errorf("allowed %v, want %v", f.allowed, want)
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("%d connections reached the internal service", n)
	}
}

// The net package connects to the IPv4 address in a mapped one, so that
// is the address to judge.
func TestDialJudgesMappedAddressAsIPv4(t *testing.T) {
	f := newFixture(t, "")
	f.dns.set("mapped.example.com.", "::ffff:10.0.0.1", "::ffff:8.8.8.8", "::ffff:169.254.169.254")
	for _, host := range []string{"mapped.example.com", "::ffff:8.8.8.8", "::ffff:10.0.0.1"} {
		_, _ = f.DialContext(t.Context(), "tcp", net.JoinHostPort(host, "443"))
	}
	if want := []string{"8.8.8.8:443", "8.8.8.8:443"}; !slices.Equal(f.allowed, want) {
		t.Errorf("allowed %v, want %v", f.allowed, want)
	}
}

func TestDialErrors(t *testing.T) {
	f := newFixture(t, "gone.example.com:1")
	f.dns.set("gone.example.com.", "127.0.0.1")
	for address, want := range map[string]error{
		"missing.example.com:443": ErrNotFound,
		"gone.example.com:1":      ErrUnreachable,
		"postgres:5432":           ErrAddressNotAllowed,
		"127.1:443":               ErrNotFound,
		"nonsense":                ErrUnreachable,
	} {
		_, err := f.DialContext(t.Context(), "tcp", address)
		var de *DialError
		if !errors.Is(err, want) || !errors.As(err, &de) || err.Error() != want.Error() {
			t.Errorf("%s: got %v, want %v", address, err, want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.DialContext(ctx, "tcp", "missing.example.com:443"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: got %v", err)
	}

	// Neither internal names nor search domains may reach the DNS.
	f.dns.mu.Lock()
	defer f.dns.mu.Unlock()
	for _, q := range f.dns.queries {
		if !slices.Contains([]string{"missing.example.com.", "gone.example.com.", "127.1."}, q) {
			t.Errorf("looked up %q", q)
		}
	}
}

func TestDialErrorTimeout(t *testing.T) {
	if !(&DialError{Kind: ErrUnreachable, Cause: &net.OpError{Err: os.ErrDeadlineExceeded}}).Timeout() {
		t.Error("a timeout is not reported")
	}
	if (&DialError{Kind: ErrUnreachable}).Timeout() {
		t.Error("a missing cause is reported as a timeout")
	}
}

// exemptServer starts a server and a guard that allows it by name.
func exemptServer(t *testing.T, https bool, h http.HandlerFunc) (*fixture, string) {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	scheme := "http"
	if https {
		srv.StartTLS()
		scheme = "https"
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	// example.com is a name in httptest's certificate.
	f := newFixture(t, "example.com:"+port)
	f.dns.set("example.com.", "127.0.0.1")
	if https {
		pool := x509.NewCertPool()
		pool.AddCert(srv.Certificate())
		f.transport.TLSClientConfig.RootCAs = pool
	}
	return f, scheme + "://example.com:" + port
}

func TestClientExemptHost(t *testing.T) {
	for _, https := range []bool{false, true} {
		f, url := exemptServer(t, https, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
		if b, err := get(t, f.Client(API), url); err != nil || b != "ok" {
			t.Errorf("got %q, %v", b, err)
		}
		// Another name for the same address is not exempt.
		f.dns.set("other.example.com.", "127.0.0.1")
		if _, err := get(t, f.Client(API), strings.Replace(url, "example.com", "other.example.com", 1)); err == nil {
			t.Error("reached the server under a name that is not exempt")
		}
	}
}

func TestClientVerifiesCertificates(t *testing.T) {
	f, url := exemptServer(t, true, func(http.ResponseWriter, *http.Request) { t.Error("request was sent") })
	f.transport.TLSClientConfig.RootCAs = x509.NewCertPool()
	_, err := get(t, f.Client(API), url)
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Errorf("got %v", err)
	}
}

func TestClientRefusesPlainHTTP(t *testing.T) {
	port, accepted := listen(t)
	f := newFixture(t, "example.com:1")
	f.dns.set("example.com.", "127.0.0.1")
	for _, url := range []string{"http://example.com:" + port, "http://example.com", "ftp://example.com:1"} {
		if _, err := get(t, f.Client(API), url); !errors.Is(err, ErrNotHTTPS) {
			t.Errorf("%s: got %v", url, err)
		}
	}
	if accepted.Load() != 0 {
		t.Error("connected")
	}
}

func TestClientRefusesInternalAddress(t *testing.T) {
	port, accepted := listen(t)
	f := newFixture(t, "")
	f.dns.set("evil.example.com.", "127.0.0.1")
	_, err := get(t, f.Client(API), "https://evil.example.com:"+port)
	if !errors.Is(err, ErrAddressNotAllowed) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("error names the address: %v", err)
	}
	if accepted.Load() != 0 {
		t.Error("connected")
	}
}

func TestClientRefusesRedirects(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		var requests atomic.Int32
		f, url := exemptServer(t, false, func(w http.ResponseWriter, r *http.Request) {
			if requests.Add(1) == 1 {
				http.Redirect(w, r, "/elsewhere", code)
			}
		})
		c := f.Client(API)
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
		if _, err := get(t, c, url); !errors.Is(err, ErrRedirect) {
			t.Errorf("%d: got %v", code, err)
		}
		if n := requests.Load(); n != 1 {
			t.Errorf("%d: %d requests", code, n)
		}
	}
}

func TestClientLimitsBody(t *testing.T) {
	f, url := exemptServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		var size int
		_, _ = fmt.Sscanf(r.URL.Path, "/%d", &size)
		body := bytes.Repeat([]byte("a"), size)
		if r.URL.Query().Has("gzip") {
			if r.Header.Get("Accept-Encoding") != "gzip" {
				t.Errorf("Accept-Encoding is %q", r.Header.Get("Accept-Encoding"))
			}
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			_, _ = z.Write(body)
			_ = z.Close()
			return
		}
		_, _ = w.Write(body)
	})
	const limit = 100_000
	c := f.Client(Limits{Total: 10 * time.Second, Body: limit})
	for path, want := range map[string]error{
		"/0": nil, "/100000": nil, "/100001": ErrTooLarge, "/5000000": ErrTooLarge,
		"/100000?gzip": nil, "/100001?gzip": ErrTooLarge, "/5000000?gzip": ErrTooLarge,
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", "gzip, br")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !errors.Is(err, want) || len(b) > limit {
			t.Errorf("%s: read %d bytes, %v, want %v", path, len(b), err, want)
		}
		if req.Header.Get("Accept-Encoding") != "gzip, br" {
			t.Error("the caller's request was changed")
		}
	}
}

func TestClientLimitsHeader(t *testing.T) {
	f, url := exemptServer(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Long", strings.Repeat("a", 2*maxHeaderBytes))
	})
	if _, err := get(t, f.Client(API), url); err == nil {
		t.Error("accepted an oversized header")
	}
}

func TestClientLimitsTime(t *testing.T) {
	f, url := exemptServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/body" {
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
		}
		<-r.Context().Done()
	})
	c := f.Client(Limits{Total: 200 * time.Millisecond, Body: 100})
	if _, err := get(t, c, url+"/header"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("header: got %v", err)
	}
	if _, err := get(t, c, url+"/body"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("body: got %v", err)
	}

	// Without a total time a silent server is still given up on.
	f.transport.ResponseHeaderTimeout = 100 * time.Millisecond
	if _, err := get(t, f.Client(Streaming), url+"/header"); err == nil {
		t.Error("streaming: no error")
	}
}

func TestClientLimitsTLSHandshake(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }() // never accepts, so never answers
	f := newFixture(t, ln.Addr().String())
	f.transport.TLSHandshakeTimeout = 100 * time.Millisecond
	_, err = get(t, f.Client(Streaming), "https://"+ln.Addr().String())
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Errorf("got %v", err)
	}
}

// A WebSocket library sends an upgrade request through the client and
// then uses the body as the connection.
func TestClientUpgrade(t *testing.T) {
	f, url := exemptServer(t, true, func(w http.ResponseWriter, _ *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_ = rw.Flush()
		_, _ = io.Copy(conn, rw)
	})
	f.transport.ResponseHeaderTimeout = 200 * time.Millisecond
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	resp, err := f.Client(Limits{Body: 10}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	conn, ok := resp.Body.(io.ReadWriteCloser)
	if !ok || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d, body %T", resp.StatusCode, resp.Body)
	}
	// Outlive the header's time limit and exceed the body's size limit.
	time.Sleep(300 * time.Millisecond)
	r := bufio.NewReader(conn)
	for range 10 {
		if _, err := io.WriteString(conn, "hello, server\n"); err != nil {
			t.Fatal(err)
		}
		if line, err := r.ReadString('\n'); err != nil || line != "hello, server\n" {
			t.Fatalf("got %q, %v", line, err)
		}
	}
}

// The standard library reads the proxy variables once per process, so
// the test runs itself again with them set.
func TestClientIgnoresProxy(t *testing.T) {
	if os.Getenv("NETGUARD_TEST_PROXY") == "" {
		port, accepted := listen(t)
		proxy := "http://127.0.0.1:" + port
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestClientIgnoresProxy$")
		cmd.Env = append(os.Environ(), "NETGUARD_TEST_PROXY=1", "NO_PROXY=", "no_proxy=",
			"HTTP_PROXY="+proxy, "HTTPS_PROXY="+proxy, "ALL_PROXY="+proxy)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		if accepted.Load() != 0 {
			t.Error("the proxy was used")
		}
		return
	}
	for _, https := range []bool{false, true} {
		f, url := exemptServer(t, https, func(http.ResponseWriter, *http.Request) {})
		if _, err := get(t, f.Client(API), url); err != nil {
			t.Error(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if p, err := http.ProxyFromEnvironment(req); err != nil || p == nil {
			t.Errorf("the environment names no proxy for %s, so this tests nothing: %v", url, err)
		}
	}
}
