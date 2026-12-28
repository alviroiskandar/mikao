// Package redistest gives tests the Redis that "make test" starts. All
// tests share it, so each uses keys of its own.
package redistest

import (
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/redis/go-redis/v9"

	"mikao/internal/config"
	"mikao/internal/redisconn"
)

// URL returns where Redis is.
func URL(t testing.TB) string {
	t.Helper()
	url := os.Getenv("MIKAO_TEST_REDIS_URL")
	if url == "" {
		t.Fatal(`MIKAO_TEST_REDIS_URL is not set; run the tests with "make test"`)
	}
	return url
}

// New returns a client for it.
func New(t testing.TB) *redis.Client {
	t.Helper()
	return At(t, URL(t))
}

// At returns a client like mikao's for another URL.
func At(t testing.TB, url string) *redis.Client {
	t.Helper()
	client, err := redisconn.New(config.Redis{URL: url}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// Silent returns the URL of a server that accepts connections and never
// answers.
func Silent(t testing.TB) string {
	t.Helper()
	return "redis://" + listen(t, "127.0.0.1:0").Addr().String()
}

func listen(t testing.TB, address string) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// Switch is a way to Redis that can be cut, as if it had stopped.
type Switch struct {
	t       testing.TB
	target  string
	address string

	mu    sync.Mutex
	ln    net.Listener
	conns []net.Conn
}

// NewSwitch returns a Switch that is on.
func NewSwitch(t testing.TB) *Switch {
	t.Helper()
	s := &Switch{t: t, target: strings.TrimPrefix(URL(t), "redis://"), address: "127.0.0.1:0"}
	s.On()
	t.Cleanup(s.Off)
	return s
}

// URL returns where the Switch is.
func (s *Switch) URL() string { return "redis://" + s.address }

// On lets connections through again.
func (s *Switch) On() {
	s.t.Helper()
	ln := listen(s.t, s.address)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ln, s.address = ln, ln.Addr().String()
	go s.serve(ln)
}

// Off closes all connections and refuses new ones.
func (s *Switch) Off() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.ln.Close()
	for _, conn := range s.conns {
		_ = conn.Close()
	}
	s.conns = nil
}

func (s *Switch) serve(ln net.Listener) {
	for {
		from, err := ln.Accept()
		if err != nil {
			return
		}
		to, err := net.Dial("tcp", s.target)
		if err != nil {
			_ = from.Close()
			continue
		}
		s.mu.Lock()
		if s.ln != ln {
			_ = from.Close()
			_ = to.Close()
		}
		s.conns = append(s.conns, from, to)
		s.mu.Unlock()
		for _, pair := range [][2]net.Conn{{from, to}, {to, from}} {
			go func() {
				_, _ = io.Copy(pair[0], pair[1])
				_ = pair[0].Close()
			}()
		}
	}
}
