package misskey

import (
	"fmt"
	"io"
	"log/slog"
)

const redacted = "[redacted]"

// Key is an access token. Printing, logging or marshalling it gives a
// placeholder; only Reveal returns the token. The zero Key is none.
type Key struct {
	// fmt does not call the methods of a value in an unexported field,
	// but prints what it holds. Of a function it prints the address.
	reveal func() string
}

// NewKey returns the Key for a token.
func NewKey(token string) Key {
	if token == "" {
		return Key{}
	}
	return Key{reveal: func() string { return token }}
}

// Reveal returns the token, for storing it encrypted.
func (k Key) Reveal() string {
	if k.reveal == nil {
		return ""
	}
	return k.reveal()
}

// IsZero reports whether there is no key.
func (k Key) IsZero() bool { return k.reveal == nil }

// Format implements fmt.Formatter for all verbs.
func (k Key) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, redacted) }

// MarshalText implements encoding.TextMarshaler, which JSON uses too.
func (k Key) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// LogValue implements slog.LogValuer.
func (k Key) LogValue() slog.Value { return slog.StringValue(redacted) }

// usable reports whether the token can stand in a header. A pasted one
// may contain anything.
func (k Key) usable() bool {
	for _, c := range []byte(k.Reveal()) {
		if c <= ' ' || c >= 0x7f {
			return false
		}
	}
	return true
}
