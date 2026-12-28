package mastodon

import (
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

const redacted = "[redacted]"

// Secret is an access token, the secret of an application, the code of an
// approval or what proves that the code is one's own. Printing, logging or
// marshalling it gives a placeholder; only Reveal returns the text. The zero
// Secret is none.
type Secret struct {
	// fmt does not call the methods of a value in an unexported field,
	// but prints what it holds. Of a function it prints the address.
	reveal func() string
}

// NewSecret returns the Secret for a text.
func NewSecret(text string) Secret {
	if text == "" {
		return Secret{}
	}
	return Secret{reveal: func() string { return text }}
}

// RandomSecret makes up a Secret of 52 letters and digits, which nobody can
// guess. It suits as the state and as the verifier of an approval.
func RandomSecret() Secret { return NewSecret(rand.Text() + rand.Text()) }

// Reveal returns the text, for storing it encrypted.
func (s Secret) Reveal() string {
	if s.reveal == nil {
		return ""
	}
	return s.reveal()
}

// IsZero reports whether there is no secret.
func (s Secret) IsZero() bool { return s.reveal == nil }

// Format implements fmt.Formatter for all verbs.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalText implements encoding.TextMarshaler, which JSON uses too.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// LogValue implements slog.LogValuer.
func (s Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// usable reports whether the secret can stand in a header.
func (s Secret) usable() bool {
	return !strings.ContainsFunc(s.Reveal(), func(r rune) bool { return r <= ' ' || r >= 0x7f })
}
