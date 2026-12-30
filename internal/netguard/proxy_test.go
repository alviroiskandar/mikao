package netguard

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeProxy speaks as much SOCKS5 as is needed. It connects to nothing: it
// notes where it should, and greets.
type fakeProxy struct {
	address string
	mu      sync.Mutex
	asked   []string
	refuse  string // the address that it cannot reach
}

func startProxy(t *testing.T, username, password string) *fakeProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	p := &fakeProxy{address: ln.Addr().String()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				p.serve(c, username, password)
			}()
		}
	}()
	return p
}

func (p *fakeProxy) serve(c net.Conn, username, password string) {
	read := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return make([]byte, n)
		}
		return b
	}
	read(int(read(2)[1])) // the methods
	_, _ = c.Write([]byte{5, 2})
	user := string(read(int(read(2)[1])))
	given := string(read(int(read(1)[0])))
	if user != username || given != password {
		_, _ = c.Write([]byte{1, 1})
		return
	}
	_, _ = c.Write([]byte{1, 0})
	var target string
	switch head := read(4); head[3] {
	case 1:
		a, _ := netip.AddrFromSlice(read(4))
		target = a.String()
	case 4:
		a, _ := netip.AddrFromSlice(read(16))
		target = a.String()
	default:
		target = "a name"
	}
	read(2)
	p.mu.Lock()
	p.asked = append(p.asked, target)
	reply := byte(0)
	if target == p.refuse {
		reply = 4
	}
	p.mu.Unlock()
	_, _ = c.Write([]byte{5, reply, 0, 1, 0, 0, 0, 0, 0, 0})
	_, _ = c.Write([]byte("hello"))
}

func TestProxy(t *testing.T) {
	p := startProxy(t, "mikao", "hunter2")
	f := newFixture(t, "")
	err := f.UseProxy(Proxy{Scheme: "socks5", Address: p.address, Username: "mikao", Password: "hunter2", Hosts: "Blocked.example.com, inside.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	f.dns.set("blocked.example.com.", "2606:4700::1111", "10.0.0.1", "8.8.8.8", "9.9.9.9")
	f.dns.set("inside.example.com.", "127.0.0.1", "192.168.1.1", "::ffff:10.0.0.1")
	f.dns.set("other.example.com.", "1.1.1.1")
	p.refuse = "8.8.8.8"

	conn, err := f.DialContext(t.Context(), "tcp", "blocked.example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if got, err := io.ReadAll(conn); string(got) != "hello" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := f.DialContext(t.Context(), "tcp", "inside.example.com:443"); !errors.Is(err, ErrAddressNotAllowed) {
		t.Errorf("an internal address: got %v", err)
	}
	// Another port is another server.
	for _, direct := range []string{"other.example.com:443", "blocked.example.com:8443"} {
		if _, err := f.DialContext(t.Context(), "tcp", direct); err == nil {
			t.Errorf("%s: connected", direct)
		}
	}
	// Streams of a server go where its other requests do, but only of that one.
	for _, name := range []string{"https://blocked.example.com", "https://another.example.com"} {
		server, err := f.Parse(name)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(For(t.Context(), server), http.MethodGet, "https://other.example.com/", nil)
		if err != nil {
			t.Fatal(err)
		}
		// The proxy does not speak TLS.
		resp, err := f.Client(Streaming).Do(req)
		if err == nil {
			_ = resp.Body.Close()
			t.Errorf("the stream of %s: connected", name)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if want := []string{"8.8.8.8", "9.9.9.9", "1.1.1.1"}; !slices.Equal(p.asked, want) {
		t.Errorf("the proxy was asked for %v, want %v", p.asked, want)
	}
	if !slices.Contains(f.allowed, "1.1.1.1:443") || !slices.Contains(f.allowed, "8.8.8.8:8443") {
		t.Errorf("reached directly: %v", f.allowed)
	}
}

func TestProxyErrors(t *testing.T) {
	p := startProxy(t, "mikao", "hunter2")
	for name, c := range map[string]struct {
		address, host string
		want          error
	}{
		"wrong password": {p.address, "blocked.example.com", ErrUnreachable},
		"no proxy":       {"127.0.0.1:1", "blocked.example.com", ErrUnreachable},
		"no such name":   {p.address, "missing.example.com", ErrNotFound},
	} {
		f := newFixture(t, "")
		f.dns.set("blocked.example.com.", "8.8.8.8")
		if err := f.UseProxy(Proxy{Scheme: "socks5", Address: c.address, Username: "mikao", Password: "wrong-secret", Hosts: c.host}); err != nil {
			t.Fatal(err)
		}
		_, err := f.DialContext(t.Context(), "tcp", c.host+":443")
		var de *DialError
		if !errors.Is(err, c.want) || !errors.As(err, &de) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
			continue
		}
		if strings.Contains(err.Error()+de.Cause.Error(), "wrong-secret") {
			t.Errorf("%s: the error has the password: %v", name, de.Cause)
		}
	}
	for _, hosts := range []string{"", " , ", "postgres", "http://a.example.com", "10.0.0.1"} {
		if err := newGuard(t, "").UseProxy(Proxy{Scheme: "socks5", Address: p.address, Hosts: hosts}); err == nil {
			t.Errorf("%q: accepted", hosts)
		}
	}
}
