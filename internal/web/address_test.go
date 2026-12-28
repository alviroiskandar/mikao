package web

import (
	"bytes"
	"log/slog"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientAddress(t *testing.T) {
	a := &addresses{
		proxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::1/128")},
		log:     slog.New(slog.DiscardHandler),
	}
	for _, test := range []struct {
		name, remote string
		forwarded    []string
		want         string
	}{
		{"direct", "192.0.2.1:99", nil, "192.0.2.1"},
		{"direct, IPv6", "[2001:db8::1]:99", nil, "2001:db8::1"},
		{"direct, with a claim", "192.0.2.1:99", []string{"198.51.100.1"}, "192.0.2.1"},
		{"direct, in IPv6 notation", "[::ffff:192.0.2.1]:99", nil, "192.0.2.1"},
		{"proxy", "10.0.0.1:99", []string{"192.0.2.1"}, "192.0.2.1"},
		{"IPv6 proxy", "[fd00::1]:99", []string{"2001:db8::1"}, "2001:db8::1"},
		{"proxy in IPv6 notation", "[::ffff:10.0.0.1]:99", []string{"192.0.2.1"}, "192.0.2.1"},
		{"a claim passed on", "10.0.0.1:99", []string{"198.51.100.1, 192.0.2.1"}, "192.0.2.1"},
		{"a claim in its own line", "10.0.0.1:99", []string{"198.51.100.1", "192.0.2.1"}, "192.0.2.1"},
		{"a claim to be a proxy", "10.0.0.1:99", []string{"10.0.0.5, 192.0.2.1"}, "192.0.2.1"},
		{"two proxies", "10.0.0.1:99", []string{"198.51.100.1, 192.0.2.1,10.0.0.2"}, "192.0.2.1"},
		{"only proxies", "10.0.0.1:99", []string{"10.0.0.3, 10.0.0.2"}, "10.0.0.3"},
		{"with ports", "10.0.0.1:99", []string{"[2001:db8::1]:5"}, "2001:db8::1"},
		{"no header", "10.0.0.1:99", nil, "10.0.0.1"},
		{"empty header", "10.0.0.1:99", []string{""}, "10.0.0.1"},
		{"garbage", "10.0.0.1:99", []string{"192.0.2.1, unknown"}, "10.0.0.1"},
		{"garbage behind a proxy", "10.0.0.1:99", []string{"192.0.2.1, <x>, 10.0.0.2"}, "10.0.0.2"},
		{"no network", "@", []string{"192.0.2.1"}, "::"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = test.remote
		for _, line := range test.forwarded {
			r.Header.Add("X-Forwarded-For", line)
		}
		r.Header.Set("X-Real-IP", "203.0.113.9")
		r.Header.Set("Forwarded", "for=203.0.113.9")
		if got := a.client(r).String(); got != test.want {
			t.Errorf("%s: got %s, want %s", test.name, got, test.want)
		}
	}
}

func TestUnknownProxyIsReportedOnce(t *testing.T) {
	var log bytes.Buffer
	a := &addresses{log: slog.New(slog.NewTextHandler(&log, nil))}
	r := httptest.NewRequest("GET", "/", nil)
	a.client(r)
	if log.Len() != 0 {
		t.Errorf("logged %s", &log)
	}
	r.Header.Set("X-Forwarded-For", "198.51.100.1")
	a.client(r)
	a.client(r)
	if n := strings.Count(log.String(), "MIKAO_TRUSTED_PROXIES"); n != 1 {
		t.Errorf("logged %d times", n)
	}
}
