package netguard

import (
	"errors"
	"strings"
	"testing"
)

func newGuard(t testing.TB, exempt string) *Guard {
	t.Helper()
	g, err := New(exempt)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestParse(t *testing.T) {
	g := newGuard(t, "misskey-a:3000, LOCALHOST:80,127.0.0.1:3001,[::1]:3002")
	for in, want := range map[string]string{
		"misskey.example.com":                    "https://misskey.example.com",
		"  https://Misskey.Example.COM/ \n":      "https://misskey.example.com",
		"HTTPS://misskey.example.com.":           "https://misskey.example.com",
		"https://misskey.example.com:443":        "https://misskey.example.com",
		"https://misskey.example.com:":           "https://misskey.example.com",
		"misskey.example.com:0443":               "https://misskey.example.com",
		"misskey.example.com:8443":               "https://misskey.example.com:8443",
		"https://misskey.example.com:80":         "https://misskey.example.com:80",
		"https://みすきー.example.com":               "https://xn--w8jxa7itv.example.com",
		"https://xn--W8JXA7ITV.example.com":      "https://xn--w8jxa7itv.example.com",
		"misskey。example。com":                    "https://misskey.example.com",
		"misskey.example.com。":                   "https://misskey.example.com",
		"4.example.com":                          "https://4.example.com",
		"http://misskey-a:3000":                  "http://misskey-a:3000",
		"misskey-a:3000":                         "https://misskey-a:3000",
		"http://localhost":                       "http://localhost",
		"http://127.0.0.1:3001/":                 "http://127.0.0.1:3001",
		"http://[0:0::1]:3002":                   "http://[::1]:3002",
		strings.Repeat("a", 63) + ".example.com": "https://" + strings.Repeat("a", 63) + ".example.com",
	} {
		o, err := g.Parse(in)
		if err != nil || o.String() != want {
			t.Errorf("Parse(%q) = %q, %v, want %q", in, o, err, want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	g := newGuard(t, "misskey-a:3000")
	for want, inputs := range map[error][]string{
		ErrInvalidURL: {
			"", " ", "https://", "https:///", "//example.com", ".", "..",
			"user@example.com", "https://user:secret@example.com", "https://@example.com",
			"https://example.com/@name", "https://example.com/a", "https://example.com//",
			"https://example.com?", "https://example.com/?a=b", "https://example.com#", "https://example.com/#a",
			`https://example.com\a`, `https:\\example.com`, "https:example.com", "https:/example.com",
			"https://example.com:0", "https://example.com:65536", "https://example.com:-1",
			"https://example.com:+443", "https://example.com:https", "javascript:alert(1)",
			"https://ex ample.com", "https://example.com\r\nX: y", "https://example.com\x00",
			"https://%31%32%37.0.0.1", "https://[fe80::1%25eth0]", "https://[::1", "https://[example.com]",
			"https://a..example.com", "https://example.com..", "https://-a.example.com",
			"https://a_b.example.com", "https://xn--a.example.com",
			strings.Repeat("a", 64) + ".example.com", strings.Repeat("a.", 126) + "com",
		},
		ErrNotHTTPS: {
			"http://example.com", "http://example.com:443", "ftp://example.com",
			"file:///etc/passwd", "wss://example.com", "gopher://example.com",
			"http://a.misskey-a:3000", // only the host itself is exempt
		},
		ErrAddressNotAllowed: {
			// Addresses, however written
			"127.0.0.1", "https://8.8.8.8", "https://[::1]", "https://[::ffff:127.0.0.1]",
			"https://[2606:4700::1111]", "127.0.0.1.", "127.1", "2130706433", "0x7f000001",
			"0x7f.1", "0x7f.0.0.0x1", "0177.0.0.1", "127.0.0.01", "0x", "1.2.3.4.5", "example.0x1",
			"https://１２７.０.０.１", "127。0。0。1", "https://①②⑦.0.0.1", "99999999999999999999999",
			// Names outside the public DNS
			"localhost", "https://postgres", "postgres:5432", "localhost.", "a.localhost",
			"metadata.google.internal", "printer.local", "router.home.arpa", "a.test", "a.onion",
			// An exemption is for one port
			"http://misskey-a:3001", "misskey-a",
		},
	} {
		for _, in := range inputs {
			if o, err := g.Parse(in); !errors.Is(err, want) || o != (Origin{}) {
				t.Errorf("Parse(%q) = %q, %v, want %v", in, o, err, want)
			}
		}
	}
}

func TestParseErrorOmitsInput(t *testing.T) {
	_, err := newGuard(t, "").Parse("https://user:secret@example.com")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
}

func TestOriginHost(t *testing.T) {
	g := newGuard(t, "[::1]:443")
	for in, want := range map[string]string{
		"https://example.com": "example.com", "example.com:8443": "example.com:8443", "https://[::1]": "[::1]",
	} {
		if o, err := g.Parse(in); err != nil || o.Host() != want {
			t.Errorf("Parse(%q).Host() = %q, %v, want %q", in, o.Host(), err, want)
		}
	}
}

func TestNewRefusesMalformedExemptions(t *testing.T) {
	for _, s := range []string{"localhost", "localhost:", ":3000", "http://localhost:3000", "a:1,b", "a:99999", "a:3000/", "*:3000", "::1"} {
		if _, err := New(s); err == nil {
			t.Errorf("New(%q) succeeded", s)
		}
	}
	for _, s := range []string{"", " ", ",", "a:1, b:2,"} {
		if _, err := New(s); err != nil {
			t.Errorf("New(%q): %v", s, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"example.com", "https://Example.com:8443/", "http://misskey-a:3000", "127。1", "https://[::1]:3000",
		"https://みすきー.example.com", "0x7f.1", "a.b.", "https://u@h.example.com", "http://127.0.0.1:3000",
	} {
		f.Add(s)
	}
	g := newGuard(f, "misskey-a:3000,127.0.0.1:3000,[::1]:3000")
	f.Fuzz(func(t *testing.T, in string) {
		o, err := g.Parse(in)
		if err != nil {
			return
		}
		again, err := g.Parse(o.String())
		if err != nil || again != o {
			t.Errorf("Parse(%q) = %q, which parses to %q, %v", in, o, again, err)
		}
		if g.exempt[o.address()] {
			return
		}
		if o.scheme != "https" || !publicName(o.host) || strings.ContainsAny(o.host, ":[]/@%\\ \r\n") {
			t.Errorf("Parse(%q) = %q", in, o)
		}
	})
}

func TestNormalizeHost(t *testing.T) {
	for text, want := range map[string]string{
		"Misskey.Example": "misskey.example", "a.example:443": "a.example", "a.example:80": "a.example:80",
		"localhost:3000": "localhost:3000", "bücher.example": "xn--bcher-kva.example",
	} {
		if got, err := NormalizeHost(text); err != nil || got != want {
			t.Errorf("%s: got %q, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "a/", "a/b", "http://a", "a@b", "a b", "a?b", "a:x", "a_b.example", "127.1"} {
		if got, err := NormalizeHost(text); err == nil {
			t.Errorf("%s: got %q", text, got)
		}
	}
}
