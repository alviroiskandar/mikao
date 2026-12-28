package totp

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// known is the secret of the test vectors.
var known = Secret([]byte("12345678901234567890"))

// The vectors of RFC 6238, appendix B, for SHA-1. They have eight digits,
// of which a code of six is the end.
func TestVectors(t *testing.T) {
	for seconds, want := range map[int64]string{
		59:          "94287082",
		1111111109:  "07081804",
		1111111111:  "14050471",
		1234567890:  "89005924",
		2000000000:  "69279037",
		20000000000: "65353130",
	} {
		at := time.Unix(seconds, 0)
		code := known.Code(Step(at))
		if code != want[2:] {
			t.Errorf("at %d: got %s, want %s", seconds, code, want[2:])
		}
		if step, ok := known.Match(code, at, 0); !ok || step != seconds/30 {
			t.Errorf("at %d: got %d, %v", seconds, step, ok)
		}
	}
}

func TestMatch(t *testing.T) {
	now := time.Unix(1234567890, 0)
	current := Step(now)
	for offset := int64(-3); offset <= 3; offset++ {
		step, ok := known.Match(known.Code(current+offset), now, 0)
		if want := offset >= -1 && offset <= 1; ok != want || ok && step != current+offset {
			t.Errorf("%d steps off: got %d, %v", offset, step, ok)
		}
	}
	for last, want := range map[int64]bool{current - 1: true, current: false, current + 1: false} {
		if _, ok := known.Match(known.Code(current), now, last); ok != want {
			t.Errorf("after the step %d: got %v", last-current, ok)
		}
	}
	for _, code := range []string{"", "0", known.Code(current) + "0", " " + known.Code(current), known.Code(current)[:5], "abcdef"} {
		if _, ok := known.Match(code, now, 0); ok {
			t.Errorf("%q was accepted", code)
		}
	}
	other := NewSecret()
	if _, ok := other.Match(known.Code(current), now, 0); ok && other.Code(current) != known.Code(current) &&
		other.Code(current-1) != known.Code(current) && other.Code(current+1) != known.Code(current) {
		t.Error("the code of another secret was accepted")
	}
}

func TestSecretText(t *testing.T) {
	s := NewSecret()
	if s == NewSecret() {
		t.Error("two secrets are equal")
	}
	if got, err := ParseSecret(s.Text()); err != nil || got != s {
		t.Errorf("got %v, %v", got, err)
	}
	if got := known.Text(); got != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
		t.Errorf("got %s", got)
	}
	for _, text := range []string{"", "GEZDGNBV", known.Text() + "GEZDGNBV", strings.ToLower(known.Text()), "0" + known.Text()[1:]} {
		if _, err := ParseSecret(text); err == nil || text != "" && strings.Contains(err.Error(), text) {
			t.Errorf("%q: got %v", text, err)
		}
	}
}

func TestURI(t *testing.T) {
	const secret = "?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer="
	for _, test := range []struct{ issuer, account, want string }{
		{"mikao.example", "alice", "otpauth://totp/mikao.example:alice" + secret + "mikao.example"},
		{"localhost:8080", "a b&c", "otpauth://totp/localhost-8080:a%20b%26c" + secret + "localhost-8080"},
	} {
		got := known.URI(test.issuer, test.account)
		if got != test.want {
			t.Errorf("got %s, want %s", got, test.want)
		}
		if u, err := url.Parse(got); err != nil || u.Query().Get("secret") != known.Text() {
			t.Errorf("%s: %v", got, err)
		}
	}
}
