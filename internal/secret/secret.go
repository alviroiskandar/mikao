// Package secret encrypts values for the database with keys that are not
// in it.
//
// A value is encrypted with AES-256-GCM and bound to something that
// identifies its place, such as the id of its row, so that it does not
// decrypt anywhere else. Beside it stands the id of the key.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// ErrDamaged means that a value was altered or belongs to another place.
var ErrDamaged = errors.New("the encrypted value is damaged or belongs elsewhere")

// UnknownKeyError means that the key file lacks the key of a value.
type UnknownKeyError struct{ KeyID string }

func (e *UnknownKeyError) Error() string {
	return "the key file lacks the key " + e.KeyID
}

// Value is an encrypted value.
type Value struct {
	KeyID string
	Data  []byte // the nonce, then what GCM makes
}

// Keyring encrypts and decrypts with the keys in a file. It may be used
// concurrently.
//
// The file can change while mikao runs: another process may add a key and
// encrypt everything anew. So the file is read for each value to encrypt,
// which is rare, and again if the key of a value is not known. Otherwise
// a running server would go on using a key that seems to be out of use.
type Keyring struct {
	path string
	mu   sync.Mutex
	keys []key // as last read
}

// NewKeyring returns a Keyring for the file. It does not read the file
// yet, since much can be done without.
func NewKeyring(path string) *Keyring { return &Keyring{path: path} }

// KeyIDs reads the file and returns the ids of its keys. The first is
// that of the key for new values.
func (r *Keyring) KeyIDs() ([]string, error) {
	keys, err := r.reload()
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i] = k.id
	}
	return ids, nil
}

// Encrypt encrypts a value for the place that bound identifies.
func (r *Keyring) Encrypt(plain, bound []byte) (Value, error) {
	keys, err := r.reload()
	if err != nil {
		return Value{}, err
	}
	aead, err := keys[0].aead()
	if err != nil {
		return Value{}, err
	}
	data := aead.Seal(nil, nil, plain, bound) //nolint:gosec // It makes the nonce itself.
	return Value{KeyID: keys[0].id, Data: data}, nil
}

// Decrypt returns what Encrypt was given. The error is ErrDamaged, an
// *UnknownKeyError or about the key file.
func (r *Keyring) Decrypt(v Value, bound []byte) ([]byte, error) {
	k, err := r.find(v.KeyID)
	if err != nil {
		return nil, err
	}
	aead, err := k.aead()
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nil, v.Data, bound)
	if err != nil {
		return nil, ErrDamaged
	}
	return plain, nil
}

func (r *Keyring) find(id string) (key, error) {
	r.mu.Lock()
	keys := r.keys
	r.mu.Unlock()
	hasID := func(k key) bool { return k.id == id }
	if i := slices.IndexFunc(keys, hasID); i >= 0 {
		return keys[i], nil
	}
	keys, err := r.reload()
	if err != nil {
		return key{}, err
	}
	if i := slices.IndexFunc(keys, hasID); i >= 0 {
		return keys[i], nil
	}
	return key{}, &UnknownKeyError{id}
}

func (r *Keyring) reload() ([]key, error) {
	_, keys, err := readFile(r.path)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keys = keys
	return keys, nil
}

func (k key) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.bytes[:])
	if err != nil {
		return nil, fmt.Errorf("use the key %s: %w", k.id, err)
	}
	return cipher.NewGCMWithRandomNonce(block)
}
