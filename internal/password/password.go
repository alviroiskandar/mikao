// Package password hashes passwords with Argon2id. It limits how many
// hashes are computed at once, since each takes much memory.
package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"mikao/internal/config"
)

const (
	saltLength = 16
	keyLength  = 32
)

// Params say how much work a hash is.
type Params struct {
	Memory  uint32 // in KiB
	Time    uint32
	Threads uint8
}

// Hasher makes and checks hashes. It is safe for concurrent use.
type Hasher struct {
	params Params
	slots  chan struct{}
	decoy  string
}

// Default returns a Hasher for production. The parameters are the ones
// RFC 9106 recommends where 2 GiB per hash are too much. Two hashes at
// once take 128 MiB, and as much again until the garbage collector has
// freed the memory of the previous ones.
func Default() *Hasher {
	return New(Params{Memory: 64 * 1024, Time: 3, Threads: 4}, 2)
}

// New returns a Hasher that computes at most concurrent hashes at once;
// further ones wait.
func New(params Params, concurrent int) *Hasher {
	return &Hasher{
		params: params,
		slots:  make(chan struct{}, concurrent),
		decoy:  encode(params, random(saltLength), random(keyLength)),
	}
}

// Hash returns a hash of the password that contains its salt and
// parameters. The error is ctx's, if that ends while waiting.
func (h *Hasher) Hash(ctx context.Context, password config.Secret) (string, error) {
	salt := random(saltLength)
	key, err := h.derive(ctx, h.params, password, salt, keyLength)
	if err != nil {
		return "", err
	}
	return encode(h.params, salt, key), nil
}

// Verify reports whether the hash is one of the password. A password
// that does not match is not an error; a malformed hash is.
func (h *Hasher) Verify(ctx context.Context, hash string, password config.Secret) (bool, error) {
	params, salt, want, err := decode(hash)
	if err != nil {
		return false, err
	}
	got, err := h.derive(ctx, params, password, salt, uint32(len(want))) //nolint:gosec // decode limits the length.
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// Outdated reports whether the hash was made with other parameters than
// Hash uses now.
func (h *Hasher) Outdated(hash string) bool {
	params, _, _, err := decode(hash)
	return err != nil || params != h.params
}

// Decoy returns a hash that no known password matches. Verifying it when
// there is no real one takes as long as verifying a new hash.
func (h *Hasher) Decoy() string { return h.decoy }

func (h *Hasher) derive(ctx context.Context, p Params, password config.Secret, salt []byte, length uint32) ([]byte, error) {
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// Systems differ in how they encode an accented letter.
	normal := norm.NFC.Bytes([]byte(password.Reveal()))
	return argon2.IDKey(normal, salt, p.Time, p.Memory, p.Threads, length), nil
}

func random(length int) []byte {
	b := make([]byte, length)
	_, _ = rand.Read(b) // It never fails.
	return b
}

// The usual text form of Argon2 hashes, which other programs read too.
const format = "$argon2id$v=%d$m=%d,t=%d,p=%d$"

func encode(p Params, salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf(format, argon2.Version, p.Memory, p.Time, p.Threads) +
		b64.EncodeToString(salt) + "$" + b64.EncodeToString(key)
}

func decode(hash string) (p Params, salt, key []byte, err error) {
	// Never quotes the hash.
	malformed := errors.New("malformed password hash")
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return Params{}, nil, nil, malformed
	}
	var version int
	head := strings.Join(parts[:4], "$") + "$"
	if _, err := fmt.Sscanf(head, format, &version, &p.Memory, &p.Time, &p.Threads); err != nil {
		return Params{}, nil, nil, malformed
	}
	salt, saltErr := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	key, keyErr := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	// argon2 panics if time or threads are 0, and an empty key would
	// match every password.
	if fmt.Sprintf(format, argon2.Version, p.Memory, p.Time, p.Threads) != head ||
		p.Time == 0 || p.Threads == 0 || saltErr != nil || keyErr != nil ||
		len(key) < 16 || len(key) > 64 {
		return Params{}, nil, nil, malformed
	}
	return p, salt, key, nil
}
