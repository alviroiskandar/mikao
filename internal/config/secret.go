package config

import (
	"fmt"
	"io"
)

const hidden = "[hidden]"

// Secret is a string that hides itself when it is printed, logged or
// marshaled, on its own or as part of another value.
type Secret struct{ value string }

// NewSecret returns value as a Secret.
func NewSecret(value string) Secret { return Secret{value} }

// Reveal returns the string itself.
func (s Secret) Reveal() string { return s.value }

// Format implements fmt.Formatter, which covers every verb.
func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, hidden) }

// MarshalText implements encoding.TextMarshaler, which JSON and slog use.
func (Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }
