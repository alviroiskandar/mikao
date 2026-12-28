package service

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"mikao/internal/db"
	"mikao/internal/secret"
)

// The actions on the keys that encrypt access tokens.
const (
	ActionKeyRotate  Action = "encryption_key.rotate"
	ActionKeyAbandon Action = "encryption_key.abandon"
)

// EncryptionKey is a key in the key file, or one that the file lacks but
// stored access tokens are encrypted with.
type EncryptionKey struct {
	ID string
	// Current is the key for new values.
	Current bool
	InFile  bool
	// Connections counts those whose access token is encrypted with it.
	Connections int64
	// Usable leaves out those whose access token Misskey has refused.
	Usable int64
}

// ErrKeyInFile means that a key cannot be given up, since the key file
// has it.
var ErrKeyInFile = errors.New("the key file has this key")

// MissingKeyError means that access tokens are encrypted with keys that
// the key file lacks.
type MissingKeyError struct{ Keys []EncryptionKey }

func (e *MissingKeyError) Error() string {
	text := "the key file does not fit the database:"
	for i, key := range e.Keys {
		if i > 0 {
			text += ","
		}
		text += fmt.Sprintf(" it lacks the key %s of %d connections", key.ID, key.Usable)
	}
	return text
}

// CheckEncryptionKeys returns an error unless the key file can be read
// and decrypts every access token that may still work. It has no actor,
// since it runs when mikao starts and tells nothing to users.
func (s *Service) CheckEncryptionKeys(ctx context.Context) error {
	keys, err := s.encryptionKeys(ctx, db.New(s.pool))
	if err != nil {
		return err
	}
	missing := slices.DeleteFunc(keys, func(key EncryptionKey) bool { return key.InFile || key.Usable == 0 })
	if len(missing) > 0 {
		return &MissingKeyError{missing}
	}
	return nil
}

// ListEncryptionKeys returns the keys in the key file in its order, and
// then those it lacks. Only the command line may.
func (s *Service) ListEncryptionKeys(ctx context.Context, actor Actor) (keys []EncryptionKey, err error) {
	if actor.kind != KindCommandLine {
		return nil, ErrNotAllowed
	}
	err = s.read(ctx, actor, func(op *operation) error {
		keys, err = s.encryptionKeys(ctx, op.Queries)
		return err
	})
	return keys, err
}

func (s *Service) encryptionKeys(ctx context.Context, queries *db.Queries) ([]EncryptionKey, error) {
	ids, err := s.keys.KeyIDs()
	if err != nil {
		return nil, err
	}
	counts, err := queries.CountEncryptionKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("count the encryption keys: %w", err)
	}
	var keys []EncryptionKey
	for i, id := range ids {
		keys = append(keys, EncryptionKey{ID: id, Current: i == 0, InFile: true})
	}
	for _, count := range counts {
		i := slices.Index(ids, count.EncryptionKeyID)
		if i < 0 {
			i = len(keys)
			keys = append(keys, EncryptionKey{ID: count.EncryptionKeyID})
		}
		keys[i].Connections, keys[i].Usable = count.Connections, count.Usable
	}
	return keys, nil
}

// RotateEncryptionKeys encrypts every access token with the current key
// and returns the keys as they are used afterwards. What it cannot
// decrypt, because the key file lacks the key, stays as it is.
func (s *Service) RotateEncryptionKeys(ctx context.Context, actor Actor) (keys []EncryptionKey, err error) {
	if actor.kind != KindCommandLine {
		return nil, ErrNotAllowed
	}
	err = s.change(ctx, actor, func(op *operation) error {
		ids, err := s.keys.KeyIDs()
		if err != nil {
			return err
		}
		current := ids[0]
		rows, err := op.ListConnectionsToEncrypt(ctx, current)
		if err != nil {
			return fmt.Errorf("read the encrypted keys: %w", err)
		}
		changed := 0
		for _, row := range rows {
			plain, err := s.keys.Decrypt(secret.Value{KeyID: row.EncryptionKeyID, Data: row.EncryptedKey}, row.ID[:])
			var unknown *secret.UnknownKeyError
			if errors.As(err, &unknown) {
				continue
			}
			if err != nil {
				return fmt.Errorf("connection %s: %w", row.ID, err)
			}
			value, err := s.keys.Encrypt(plain, row.ID[:])
			if err != nil {
				return err
			}
			err = op.EncryptConnection(ctx, db.EncryptConnectionParams{
				ID: row.ID, EncryptedKey: value.Data, EncryptionKeyID: value.KeyID,
			})
			if err != nil {
				return connectionWriteError(err)
			}
			changed++
		}
		if changed > 0 {
			err := op.record(ctx, ActionKeyRotate, nil, current, Details{"connections": fmt.Sprint(changed)})
			if err != nil {
				return err
			}
		}
		keys, err = s.encryptionKeys(ctx, op.Queries)
		return err
	})
	return keys, err
}

// AbandonEncryptionKey gives up a key that is lost. The connections that
// need it become invalid until their owners supply new access tokens. It
// returns how many there are.
func (s *Service) AbandonEncryptionKey(ctx context.Context, actor Actor, id string) (connections int64, err error) {
	if actor.kind != KindCommandLine {
		return 0, ErrNotAllowed
	}
	err = s.change(ctx, actor, func(op *operation) error {
		keys, err := s.encryptionKeys(ctx, op.Queries)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(keys, func(key EncryptionKey) bool { return key.ID == id })
		switch {
		case i < 0:
			return ErrNotFound
		case keys[i].InFile:
			return ErrKeyInFile
		}
		connections, err = op.AbandonEncryptionKey(ctx, id)
		if err != nil {
			return connectionWriteError(err)
		}
		if connections == 0 {
			return nil
		}
		op.endsAccess(everybody)
		return op.record(ctx, ActionKeyAbandon, nil, id, Details{"connections": fmt.Sprint(connections)})
	})
	return connections, err
}
