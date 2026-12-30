package netguard

import (
	"bufio"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// connectProxy is an HTTP proxy that connects to nothing, like fakeProxy.
type connectProxy struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
	login string // what it was given last
}

func startConnectProxy(t *testing.T, secure bool) *connectProxy {
	t.Helper()
	p := &connectProxy{}
	p.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, r.Method+" "+r.RequestURI+" "+r.Host)
		p.login = r.Header.Get("Proxy-Authorization")
		check := http.Request{Header: http.Header{"Authorization": {p.login}}}
		if user, password, _ := check.BasicAuth(); user != "mikao" || password != "hunter2" {
			http.Error(w, "who?", http.StatusProxyAuthRequired)
			return
		}
		if strings.HasPrefix(r.RequestURI, "8.8.8.8:") {
			http.Error(w, "cannot reach it", http.StatusBadGateway)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		// In one piece, so that the greeting comes with the header.
		_, _ = conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\nhello, "))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		_, _ = conn.Write([]byte(line))
	}))
	if secure {
		p.StartTLS()
	} else {
		p.Start()
	}
	t.Cleanup(p.Close)
	return p
}

// trust has a Guard accept the certificate of a test server.
func (p *connectProxy) trust(g *Guard) {
	if cert := p.Certificate(); cert != nil {
		roots := x509.NewCertPool()
		roots.AddCert(cert)
		g.transport.TLSClientConfig.RootCAs = roots
	}
}

func TestConnectProxy(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			p := startConnectProxy(t, scheme == "https")
			f := newFixture(t, "")
			p.trust(f.Guard)
			err := f.UseProxy(Proxy{Scheme: scheme, Address: p.Listener.Addr().String(), Username: "mikao", Password: "hunter2", Hosts: "blocked.example.com, inside.example.com"})
			if err != nil {
				t.Fatal(err)
			}
			f.dns.set("blocked.example.com.", "2606:4700::1111", "10.0.0.1", "8.8.8.8")
			f.dns.set("inside.example.com.", "127.0.0.1", "192.168.1.1")

			conn, err := f.DialContext(t.Context(), "tcp", "blocked.example.com:443")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if _, err := conn.Write([]byte("world\n")); err != nil {
				t.Fatal(err)
			}
			if got, err := io.ReadAll(conn); string(got) != "hello, world\n" {
				t.Errorf("got %q, %v", got, err)
			}
			if _, err := f.DialContext(t.Context(), "tcp", "inside.example.com:443"); !errors.Is(err, ErrAddressNotAllowed) {
				t.Errorf("an internal address: got %v", err)
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			want := []string{"CONNECT 8.8.8.8:443 8.8.8.8:443", "CONNECT [2606:4700::1111]:443 [2606:4700::1111]:443"}
			if !slices.Equal(p.asked, want) {
				t.Errorf("the proxy was asked for %v, want %v", p.asked, want)
			}
		})
	}
}

// A server is reached with TLS inside the connection that the proxy made, and
// with its own certificate.
func TestConnectProxyCarriesTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Error("the server got the password of the proxy")
		}
		_, _ = io.WriteString(w, r.Host)
	}))
	t.Cleanup(server.Close)
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var d net.Dialer
		to, err := d.DialContext(t.Context(), "tcp", server.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = to.Close() }()
		w.WriteHeader(http.StatusOK)
		from, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = from.Close() }()
		go func() { _, _ = io.Copy(to, from) }()
		_, _ = io.Copy(from, to)
	}))
	t.Cleanup(proxy.Close)
	f := newFixture(t, "")
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate()) // for example.com, and that of the proxy
	f.transport.TLSClientConfig.RootCAs = roots
	f.dns.set("example.com.", "8.8.8.8")
	if err := f.UseProxy(Proxy{Scheme: "https", Address: proxy.Listener.Addr().String(), Username: "mikao", Password: "hunter2", Hosts: "example.com"}); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.Client(API).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if got, err := io.ReadAll(resp.Body); string(got) != "example.com" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestConnectProxyErrors(t *testing.T) {
	plain, secure := startConnectProxy(t, false), startConnectProxy(t, true)
	// Answers with a header that does not end.
	endless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\n"))
		for err == nil {
			_, err = conn.Write([]byte("X-More: " + strings.Repeat("x", 1000) + "\r\n"))
		}
	}))
	t.Cleanup(endless.Close)
	for name, c := range map[string]struct {
		scheme, address, cause string
	}{
		"wrong password":          {"http", plain.Listener.Addr().String(), "status 407"},
		"no proxy":                {"http", "127.0.0.1:1", "refused"},
		"unknown certificate":     {"https", secure.Listener.Addr().String(), "certificate"},
		"TLS where there is none": {"https", plain.Listener.Addr().String(), "tls"},
		"none where there is TLS": {"http", secure.Listener.Addr().String(), "its answer"},
		"a header without end":    {"http", endless.Listener.Addr().String(), "its answer"},
	} {
		f := newFixture(t, "")
		f.dns.set("blocked.example.com.", "9.9.9.9")
		if err := f.UseProxy(Proxy{Scheme: c.scheme, Address: c.address, Username: "mikao", Password: "wrong-secret", Hosts: "blocked.example.com"}); err != nil {
			t.Fatal(err)
		}
		_, err := f.DialContext(t.Context(), "tcp", "blocked.example.com:443")
		var de *DialError
		if !errors.Is(err, ErrUnreachable) || !errors.As(err, &de) {
			t.Errorf("%s: got %v", name, err)
			continue
		}
		if cause := de.Cause.Error(); !strings.Contains(cause, c.cause) || strings.Contains(cause, "wrong-secret") {
			t.Errorf("%s: got the cause %v", name, cause)
		}
	}
	if err := newGuard(t, "").UseProxy(Proxy{Scheme: "ftp", Address: "127.0.0.1:1", Hosts: "a.example.com"}); err == nil {
		t.Error("another kind of proxy: accepted")
	}
}

// A proxy that accepts connections and says nothing must not hold up a
// request for longer than its context lasts.
func TestConnectProxyIsSilent(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	for _, scheme := range []string{"http", "https"} {
		f := newFixture(t, "")
		f.dns.set("blocked.example.com.", "9.9.9.9")
		if err := f.UseProxy(Proxy{Scheme: scheme, Address: ln.Addr().String(), Hosts: "blocked.example.com"}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		began := time.Now()
		_, err := f.DialContext(ctx, "tcp", "blocked.example.com:443")
		cancel()
		var de *DialError
		if !errors.As(err, &de) || !de.Timeout() {
			t.Errorf("%s: got %v", scheme, err)
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%s: it took %v", scheme, took)
		}
	}
}
